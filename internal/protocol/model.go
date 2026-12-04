package protocol

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/coder/websocket"
)

type Mode string

const (
	HTTP Mode = "HTTP"
	TLS  Mode = "TLS"
	SSE  Mode = "SSE"
	WS   Mode = "WebSocket"
)

type Config struct {
	Mode      Mode
	Target    string
	Proxy     string
	Username  string
	Password  string
	Compare   bool
	LocalDNS  bool
	Repeat    bool
	HTTP1Only bool
	HTTP3Only bool
	Message   string
	Timeout   time.Duration
}

const maxBody = 1 << 20
const maxEvents = 20

// Parsed config is intentionally not embedded in a report.
type prepared struct {
	config        Config
	target, proxy *url.URL
}

func endpoint(raw string, schemes ...string) (*url.URL, error) {
	raw = strings.TrimSpace(raw)
	if len(raw) == 0 || len(raw) > 4096 {
		return nil, fmt.Errorf("enter a valid target URL")
	}
	u, e := url.Parse(raw)
	if e != nil || u == nil || u.Hostname() == "" || u.Opaque != "" || u.User != nil || u.Fragment != "" || strings.Contains(u.Host, "%") || strings.HasSuffix(u.Host, ":") {
		return nil, fmt.Errorf("invalid URL; no embedded credentials, fragment or zone ID")
	}
	allowed := false
	for _, scheme := range schemes {
		if u.Scheme == scheme {
			allowed = true
		}
	}
	if !allowed {
		return nil, fmt.Errorf("expected %s URL", strings.Join(schemes, " / "))
	}
	if p := u.Port(); p != "" {
		n, e := strconv.Atoi(p)
		if e != nil || n < 1 || n > 65535 {
			return nil, fmt.Errorf("invalid port")
		}
	}
	return u, nil
}
func prepare(c Config) (prepared, error) {
	var p prepared
	p.config = c
	if c.Mode == TLS {
		raw := strings.TrimSpace(c.Target)
		if !strings.Contains(raw, "://") {
			if ip := net.ParseIP(raw); ip != nil && strings.Contains(raw, ":") {
				raw = "[" + raw + "]"
			}
			raw = "https://" + raw
		}
		u, e := endpoint(raw, "https")
		if e != nil {
			return p, e
		}
		if u.Path != "" && u.Path != "/" || u.RawQuery != "" || u.ForceQuery {
			return p, fmt.Errorf("TLS target must be a host or host:port")
		}
		p.target = u
	} else {
		var schemes []string
		switch c.Mode {
		case HTTP, SSE:
			schemes = []string{"http", "https"}
		case WS:
			schemes = []string{"ws", "wss"}
		default:
			return p, fmt.Errorf("invalid mode")
		}
		u, e := endpoint(c.Target, schemes...)
		if e != nil {
			return p, e
		}
		p.target = u
	}
	if c.HTTP3Only && (c.Mode != HTTP || p.target.Scheme != "https" || c.Proxy != "" || c.Compare || c.LocalDNS || c.Repeat || c.HTTP1Only || c.Username != "" || c.Password != "") {
		return p, fmt.Errorf("HTTP/3 requires direct HTTPS, no proxy, repeat or HTTP/1.1 override")
	}
	if len(c.Username) > 255 || len(c.Password) > 255 || strings.ContainsAny(c.Username+c.Password, "\r\n\x00") {
		return p, fmt.Errorf("invalid proxy credentials")
	}
	if len(c.Message) > 4096 {
		return p, fmt.Errorf("WebSocket message exceeds 4096 bytes")
	}
	if c.Proxy != "" {
		if c.Mode == TLS {
			return p, fmt.Errorf("standalone TLS inspection is direct only")
		}
		u, e := endpoint(c.Proxy, "http", "https", "socks5", "socks5h")
		if e != nil {
			return p, fmt.Errorf("proxy must be http://, https:// or socks5:// host:port (no credentials in URL)")
		}
		if u.Port() == "" || u.Path != "" && u.Path != "/" || u.RawQuery != "" || u.ForceQuery {
			return p, fmt.Errorf("proxy requires an explicit port and no path/query")
		}
		u.Path = ""
		u.RawPath = ""
		if c.Username != "" || c.Password != "" {
			if c.Username == "" {
				return p, fmt.Errorf("proxy username is required")
			}
			u.User = url.UserPassword(c.Username, c.Password)
		}
		if c.LocalDNS && u.Scheme != "socks5" && u.Scheme != "socks5h" {
			return p, fmt.Errorf("local target DNS is supported only with SOCKS5")
		}
		if (u.Scheme == "http" || u.Scheme == "https") && strings.Contains(c.Username, ":") {
			return p, fmt.Errorf("HTTP proxy username cannot contain a colon")
		}
		p.proxy = u
	} else if c.Compare || c.LocalDNS || c.Username != "" || c.Password != "" {
		return p, fmt.Errorf("enter a proxy endpoint first")
	}
	if c.Timeout == 0 {
		p.config.Timeout = 20 * time.Second
	}
	if p.config.Timeout < 50*time.Millisecond || p.config.Timeout > 60*time.Second {
		return p, fmt.Errorf("deadline must be 50 ms to 60 s")
	}
	return p, nil
}
func Validate(c Config) error  { _, e := prepare(c); return e }
func origin(u *url.URL) string { return u.Scheme + "://" + u.Host }
func label(u *url.URL, local bool) string {
	if u == nil {
		return "Direct"
	}
	if local {
		return u.Scheme + "://" + u.Host + " · local DNS"
	}
	return u.Scheme + "://" + u.Host
}
func dnsPosition(p *url.URL, local bool) string {
	if p == nil {
		return "Local resolver (or IP literal); no proxy"
	}
	if local {
		return "Client resolves both target and proxy; SOCKS5 receives the first resolved target IP, not its hostname."
	}
	switch p.Scheme {
	case "socks5", "socks5h":
		return "Client resolves proxy; SOCKS5 receives target hostname (or IP literal). Target resolution delegated, not measured."
	default:
		return "Client resolves proxy; target hostname is sent to proxy. Proxy-side DNS/tunnel timing is not directly observable."
	}
}

type Span struct {
	Name, Detail, State string
	Start, End          time.Duration
}
type Certificate struct {
	Subject, Issuer, Names, Fingerprint string
	NotBefore, NotAfter                 time.Time
}
type TLSInfo struct {
	Version, Cipher, ALPN, SNI string
	Verified                   bool
	Chain                      []Certificate
}
type Event struct {
	Index   int
	At, Gap time.Duration
	Bytes   int
	Kind    string
}

// QUICStats is a snapshot before connection teardown, not packet capture.
type QUICStats struct {
	Version                                                                                          string
	MinRTT, LatestRTT, SmoothedRTT, MeanDeviation                                                    time.Duration
	CongestionWindow, BytesSent, BytesReceived, PacketsSent, PacketsReceived, BytesLost, PacketsLost uint64
}
type Report struct {
	QUIC                                                                       *QUICStats
	Started                                                                    time.Time
	Reads                                                                      ReadTiming
	Mode                                                                       Mode
	Target, Route, DNSPosition, State, Error, HTTPVersion, Remote, ContentType string
	Status                                                                     int
	ProxyCONNECT                                                               int
	Request                                                                    int
	Reused, WasIdle                                                            bool
	IdleTime                                                                   time.Duration
	Total, FirstByte, Headers, BodyTime                                        time.Duration
	HasFirstByte, HasHeaders, HasBody                                          bool
	Bytes                                                                      int64
	BodyComplete                                                               bool
	Limit                                                                      string
	TLS                                                                        *TLSInfo
	Handshakes                                                                 []TLSInfo
	Spans                                                                      []Span
	Events                                                                     []Event
	SentBytes                                                                  int
}

func safeText(s string, n int) string {
	s = strings.Map(func(r rune) rune {
		if r < 32 || r == 127 {
			return ' '
		}
		return r
	}, s)
	if len(s) > n {
		return string([]rune(s)[:min(len([]rune(s)), n/2)]) + "…"
	}
	return s
}
func certInfo(st tls.ConnectionState, failed []*x509.Certificate) *TLSInfo {
	cs := st.PeerCertificates
	if len(cs) == 0 {
		cs = failed
	}
	if len(cs) == 0 && st.Version == 0 {
		return nil
	}
	r := &TLSInfo{SNI: safeText(st.ServerName, 256), ALPN: safeText(st.NegotiatedProtocol, 64), Verified: len(st.VerifiedChains) > 0}
	if st.Version != 0 {
		r.Version = tls.VersionName(st.Version)
		r.Cipher = tls.CipherSuiteName(st.CipherSuite)
	}
	for _, c := range cs[:min(len(cs), 12)] {
		digest := sha256.Sum256(c.Raw)
		names := append([]string(nil), c.DNSNames[:min(len(c.DNSNames), 12)]...)
		for _, ip := range c.IPAddresses[:min(len(c.IPAddresses), 8)] {
			names = append(names, ip.String())
		}
		r.Chain = append(r.Chain, Certificate{Subject: safeText(c.Subject.String(), 512), Issuer: safeText(c.Issuer.String(), 512), Names: safeText(strings.Join(names, ", "), 1024), Fingerprint: fmt.Sprintf("%x", digest), NotBefore: c.NotBefore, NotAfter: c.NotAfter})
	}
	return r
}
func verificationInfo(err error) *TLSInfo {
	var v *tls.CertificateVerificationError
	if errors.As(err, &v) {
		return certInfo(tls.ConnectionState{}, v.UnverifiedCertificates)
	}
	return nil
}

// Never copy arbitrary upstream response text, URL errors, proxy credentials or payload into reports.
type connectError struct{ status int }

func (e connectError) Error() string { return fmt.Sprintf("Proxy CONNECT HTTP %d", e.status) }
func classify(err error) string {
	var pe connectError
	if errors.As(err, &pe) {
		return pe.Error()
	}
	if err == nil {
		return ""
	}
	switch {
	case errors.Is(err, context.Canceled):
		return "Canceled"
	case errors.Is(err, context.DeadlineExceeded):
		return "Deadline exceeded"
	case errors.Is(err, syscall.ECONNREFUSED):
		return "Connection refused"
	case errors.Is(err, syscall.ECONNRESET):
		return "Connection reset"
	case errors.Is(err, syscall.EHOSTUNREACH), errors.Is(err, syscall.ENETUNREACH):
		return "Network or host unreachable"
	case errors.Is(err, io.ErrUnexpectedEOF):
		return "Unexpected EOF"
	case errors.Is(err, io.EOF):
		return "Peer closed connection"
	}
	var hostname x509.HostnameError
	if errors.As(err, &hostname) {
		return "TLS certificate hostname mismatch"
	}
	var unknown x509.UnknownAuthorityError
	if errors.As(err, &unknown) {
		return "TLS certificate authority not trusted"
	}
	var invalid x509.CertificateInvalidError
	if errors.As(err, &invalid) {
		if invalid.Reason == x509.Expired {
			return "TLS certificate expired or not yet valid"
		}
		return "TLS certificate invalid"
	}
	var verify *tls.CertificateVerificationError
	if errors.As(err, &verify) {
		return "TLS certificate verification failed"
	}
	var dn *net.DNSError
	if errors.As(err, &dn) {
		if dn.IsNotFound {
			return "DNS name not found"
		}
		if dn.IsTimeout {
			return "DNS timeout"
		}
		return "DNS lookup failed"
	}
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return "Network timeout"
	}
	var ce websocket.CloseError
	if errors.As(err, &ce) {
		return fmt.Sprintf("WebSocket close code %d", ce.Code)
	}
	return "Protocol or connection error (raw upstream text omitted)"
}
func endError(ctx context.Context, r *Report, e error) {
	if ctx.Err() != nil {
		e = ctx.Err()
	}
	r.State = "Failed"
	r.Error = classify(e)
	if errors.Is(e, context.Canceled) {
		r.State = "Canceled"
	} else if errors.Is(e, context.DeadlineExceeded) {
		r.State = "Timeout"
	} else {
		var ne net.Error
		if errors.As(e, &ne) && ne.Timeout() {
			r.State = "Timeout"
		}
	}
	if v := verificationInfo(e); v != nil {
		r.TLS = v
	}
}

type recorder struct {
	mu              sync.Mutex
	start           time.Time
	spans           []Span
	handshakes      []TLSInfo
	active          map[string][]int
	remote          string
	reused, wasIdle bool
	idle            time.Duration
	firstByte       time.Duration
	proxyCONNECT    int
	hasFirstByte    bool
}

func newRecorder() *recorder { return &recorder{start: time.Now(), active: map[string][]int{}} }
func (t *recorder) begin(key, name, detail string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.spans) >= 96 {
		return
	}
	t.active[key] = append(t.active[key], len(t.spans))
	d := time.Since(t.start)
	t.spans = append(t.spans, Span{Name: name, Detail: detail, State: "Pending", Start: d, End: d})
}
func (t *recorder) end(key, state, detail string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	ids := t.active[key]
	if len(ids) == 0 {
		return
	}
	i := ids[0]
	t.active[key] = ids[1:]
	s := &t.spans[i]
	s.End = time.Since(t.start)
	s.State = state
	if detail != "" {
		if s.Detail != "" {
			s.Detail += " · "
		}
		s.Detail += detail
	}
}
func (t *recorder) mark(name, detail, state string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.spans) >= 96 {
		return
	}
	d := time.Since(t.start)
	t.spans = append(t.spans, Span{Name: name, Detail: detail, State: state, Start: d, End: d})
}
func (t *recorder) snapshot(r *Report) {
	t.mu.Lock()
	defer t.mu.Unlock()
	r.Started = t.start
	r.Total = time.Since(t.start)
	r.Spans = append([]Span(nil), t.spans...)
	for i := range r.Spans {
		if r.Spans[i].State == "Pending" {
			r.Spans[i].State = "Incomplete"
			r.Spans[i].End = r.Total
		}
	}
	r.ProxyCONNECT = t.proxyCONNECT
	r.Remote = t.remote
	r.Reused = t.reused
	r.WasIdle = t.wasIdle
	r.IdleTime = t.idle
	r.FirstByte = t.firstByte
	r.HasFirstByte = t.hasFirstByte
	r.Handshakes = append([]TLSInfo(nil), t.handshakes...)
}
func (r Report) Text() string {
	var b strings.Builder
	if !r.Started.IsZero() {
		fmt.Fprintf(&b, "Started: %s\n", r.Started.Format(time.RFC3339Nano))
	}
	fmt.Fprintf(&b, "%s | %s | %s | request %d\n%s · %s · %s\n", r.Mode, r.Target, r.Route, r.Request, r.State, r.HTTPVersion, r.Error)
	fmt.Fprintf(&b, "DNS: %s\nRemote peer: %s; reused=%t; total=%s; status=%d; bytes=%d\n", r.DNSPosition, r.Remote, r.Reused, r.Total.Round(time.Microsecond), r.Status, r.Bytes)
	if r.QUIC != nil {
		fmt.Fprintf(&b, "QUIC %s · smoothed RTT %s · min/latest %s/%s · RTT variation %s · cwnd %d B\nQUIC bytes sent/received %d/%d; packets sent/received %d/%d; currently declared lost %d packets / %d bytes (not path loss rate)\n", r.QUIC.Version, r.QUIC.SmoothedRTT, r.QUIC.MinRTT, r.QUIC.LatestRTT, r.QUIC.MeanDeviation, r.QUIC.CongestionWindow, r.QUIC.BytesSent, r.QUIC.BytesReceived, r.QUIC.PacketsSent, r.QUIC.PacketsReceived, r.QUIC.PacketsLost, r.QUIC.BytesLost)
	}
	if r.HasFirstByte {
		fmt.Fprintf(&b, "First response byte: %s since request start\n", r.FirstByte.Round(time.Microsecond))
	}
	if r.HasHeaders {
		fmt.Fprintf(&b, "Headers: %s since request start\n", r.Headers.Round(time.Microsecond))
	}
	if r.HasBody {
		fmt.Fprintf(&b, "Body/stream observation: %s; complete=%t\n", r.BodyTime.Round(time.Microsecond), r.BodyComplete)
	}
	if r.Reads.Count > 0 {
		fmt.Fprintf(&b, "Application body reads: %d; first=%s since request start; last=%s; tail=%s\n", r.Reads.Count, r.Reads.First.Round(time.Microsecond), r.Reads.Last.Round(time.Microsecond), r.Reads.Tail.Round(time.Microsecond))
		if r.Reads.Count > 1 {
			fmt.Fprintf(&b, "Maximum read gap: %s\n", r.Reads.MaxGap.Round(time.Microsecond))
		}
		for _, v := range r.Reads.Samples {
			fmt.Fprintf(&b, "Read #%d +%s bytes=%d\n", v.Index, v.At.Round(time.Microsecond), v.Bytes)
		}
		if r.Reads.Count > int64(len(r.Reads.Samples)) {
			fmt.Fprintln(&b, "Read sample list truncated; aggregates cover all reads")
		}
	}

	if r.Limit != "" {
		fmt.Fprintf(&b, "Stop reason: %s\n", r.Limit)
	}
	if r.SentBytes > 0 {
		fmt.Fprintf(&b, "Sent message bytes: %d\n", r.SentBytes)
	}
	for _, s := range r.Spans {
		fmt.Fprintf(&b, "%s %s +%s / %s %s\n", s.Name, s.State, s.Start.Round(time.Microsecond), (s.End - s.Start).Round(time.Microsecond), s.Detail)
	}
	if r.ProxyCONNECT > 0 {
		fmt.Fprintf(&b, "Proxy CONNECT status: %d\n", r.ProxyCONNECT)
	}
	if r.TLS != nil {
		fmt.Fprintf(&b, "TLS %s / %s / %s / SNI %s / verified=%t\n", r.TLS.Version, r.TLS.Cipher, r.TLS.ALPN, r.TLS.SNI, r.TLS.Verified)
		for _, c := range r.TLS.Chain {
			fmt.Fprintf(&b, "%s | %s | %s → %s | SHA256 %s\n", c.Subject, c.Issuer, c.NotBefore.Format(time.RFC3339), c.NotAfter.Format(time.RFC3339), c.Fingerprint)
			fmt.Fprintf(&b, "SAN: %s\n", c.Names)
		}
	}
	for _, e := range r.Events {
		fmt.Fprintf(&b, "%s #%d +%s gap=%s bytes=%d\n", e.Kind, e.Index, e.At.Round(time.Microsecond), e.Gap.Round(time.Microsecond), e.Bytes)
	}
	return b.String()
}
func fillResponse(r *Report, resp *http.Response, t *recorder) {
	r.Status = resp.StatusCode
	r.HTTPVersion = resp.Proto
	r.ContentType = safeText(strings.Split(resp.Header.Get("Content-Type"), ";")[0], 100)
	r.HasHeaders = true
	r.Headers = time.Since(t.start)
	if resp.TLS != nil {
		r.TLS = certInfo(*resp.TLS, nil)
	}
	t.mark("Response headers", fmt.Sprintf("%s · %d", r.HTTPVersion, r.Status), "OK")
}
