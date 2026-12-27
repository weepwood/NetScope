package network

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"netscope/internal/buildinfo"
)

const MiB = 1024 * 1024

type TransferConfig struct {
	Mode, Target, Family, Proxy string
	Compare                     bool
	Limit                       int64
	Seconds                     int
}
type Point struct {
	At    time.Duration
	Bytes int64
	Mbps  float64
}
type TransferReport struct {
	Mode, Target, Route, Family, State, Detail, Peer, HTTPVersion string
	Status                                                        int
	Bytes                                                         int64
	Reads                                                         int
	Total, Elapsed, FirstByte, MaxGap, TailGap                    time.Duration
	Points                                                        []Point
}
type route struct {
	family string
	proxy  *url.URL
}

func endpoint(raw string, schemes ...string) (*url.URL, error) {
	u, e := url.Parse(strings.TrimSpace(raw))
	if e != nil || u == nil || len(raw) > 2048 || u.Hostname() == "" || u.User != nil || u.Fragment != "" || u.RawQuery != "" || u.ForceQuery || strings.ContainsAny(raw, "#\r\n\x00") || strings.Contains(u.Host, "%") || strings.HasSuffix(u.Host, ":") {
		return nil, errors.New("valid URL without query, fragment or credentials required")
	}
	ok := false
	for _, scheme := range schemes {
		if u.Scheme == scheme {
			ok = true
		}
	}
	if !ok {
		return nil, errors.New("unsupported URL scheme")
	}
	if p := u.Port(); p != "" {
		v, e := strconv.Atoi(p)
		if e != nil || v < 1 || v > 65535 {
			return nil, errors.New("invalid port")
		}
	}
	return u, nil
}
func prepare(c TransferConfig) (*url.URL, []route, error) {
	if c.Mode != "Download" && c.Mode != "Upload" && c.Mode != "Stability" {
		return nil, nil, errors.New("unknown test type")
	}
	u, e := endpoint(c.Target, "http", "https")
	if e != nil {
		return nil, nil, e
	}
	if c.Limit < 1024 || c.Limit > 16*MiB || c.Seconds < 1 || c.Seconds > 30 {
		return nil, nil, errors.New("limit 1 KiB–16 MiB and 1–30 seconds per route")
	}
	if c.Family != "Auto" && c.Family != "IPv4" && c.Family != "IPv6" && c.Family != "Compare" {
		return nil, nil, errors.New("invalid family")
	}
	var p *url.URL
	if strings.TrimSpace(c.Proxy) != "" {
		p, e = endpoint(c.Proxy, "http", "https", "socks5", "socks5h")
		if e != nil || p.Port() == "" || (p.Path != "" && p.Path != "/") {
			return nil, nil, errors.New("proxy requires scheme, host and port, no credentials")
		}
	}
	if c.Compare && p == nil {
		return nil, nil, errors.New("proxy comparison needs proxy endpoint")
	}
	if c.Family == "Compare" && p != nil {
		return nil, nil, errors.New("address-family comparison is direct only")
	}
	routes := []route{{c.Family, p}}
	if c.Family == "Compare" {
		routes = []route{{"IPv4", nil}, {"IPv6", nil}}
	} else if c.Compare {
		routes = []route{{c.Family, nil}, {c.Family, p}}
	}
	return u, routes, nil
}
func ValidateTransfer(c TransferConfig) error { _, _, e := prepare(c); return e }
func Budget(c TransferConfig) int64 {
	_, r, e := prepare(c)
	if e != nil {
		return 0
	}
	return int64(len(r)) * c.Limit
}
func origin(u *url.URL) string { return u.Scheme + "://" + u.Host }
func transport(r route) *http.Transport {
	dial := &net.Dialer{Timeout: 5 * time.Second}
	t := &http.Transport{DisableCompression: true, DisableKeepAlives: true, ForceAttemptHTTP2: true, MaxResponseHeaderBytes: 32 << 10, TLSHandshakeTimeout: 5 * time.Second, TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12}}
	t.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		if r.family == "IPv4" {
			network = "tcp4"
		} else if r.family == "IPv6" {
			network = "tcp6"
		}
		c, e := dial.DialContext(ctx, network, address)
		return c, e
	}
	if r.proxy != nil {
		t.Proxy = http.ProxyURL(r.proxy)
	}
	return t
}

type meter struct {
	start, last, lastEvent time.Time
	bytes, lastBytes       int64
	maxGap, first          time.Duration
	reads                  int
	points                 []Point
	emit                   func(Point)
}

func newMeter(emit func(Point)) *meter {
	now := time.Now()
	return &meter{start: now, last: now, emit: emit}
}
func (m *meter) add(n int) {
	if n <= 0 {
		return
	}
	now := time.Now()
	if m.bytes == 0 {
		m.first = now.Sub(m.start)
	} else {
		m.maxGap = max(m.maxGap, now.Sub(m.lastEvent))
	}
	m.lastEvent = now
	m.bytes += int64(n)
	m.reads++
	if now.Sub(m.last) >= 500*time.Millisecond {
		m.flush(now)
	}
}
func (m *meter) flush(now time.Time) {
	elapsed := now.Sub(m.last).Seconds()
	if elapsed <= 0 || len(m.points) >= 64 || m.bytes == 0 {
		return
	}
	p := Point{At: now.Sub(m.start), Bytes: m.bytes, Mbps: float64(m.bytes-m.lastBytes) * 8 / 1e6 / elapsed}
	m.points = append(m.points, p)
	m.last = now
	m.lastBytes = m.bytes
	if m.emit != nil {
		m.emit(p)
	}
}

type uploadReader struct {
	mu        sync.Mutex
	closed    bool
	ctx       context.Context
	remaining int64
	meter     *meter
}

func (r *uploadReader) Read(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return 0, io.EOF
	}
	if r.ctx.Err() != nil {
		return 0, r.ctx.Err()
	}
	if r.remaining == 0 {
		return 0, io.EOF
	}
	n := int(min(int64(len(p)), r.remaining))
	clear(p[:n])
	r.remaining -= int64(n)
	r.meter.add(n)
	return n, nil
}

func (r *uploadReader) Close() error { r.mu.Lock(); defer r.mu.Unlock(); r.closed = true; return nil }

// Transfer limits application payload bytes. Transport/TLS buffering and protocol
// overhead are not included; upload bytes are read by the client, not acknowledged.
func Transfer(parent context.Context, c TransferConfig, emit func(string, Point), result func(TransferReport)) error {
	u, routes, e := prepare(c)
	if e != nil {
		return e
	}
	for _, r := range routes {
		if parent.Err() != nil {
			return parent.Err()
		}
		report := runTransfer(parent, c, u, r, emit)
		if result != nil {
			result(report)
		}
	}
	return parent.Err()
}
func runTransfer(parent context.Context, c TransferConfig, u *url.URL, rt route, emit func(string, Point)) (r TransferReport) {
	start := time.Now()
	r = TransferReport{Mode: c.Mode, Target: origin(u), Route: "Direct", Family: rt.family, State: "Failed"}
	if rt.proxy != nil {
		r.Route = origin(rt.proxy)
	}
	defer func() { r.Total = time.Since(start) }()
	ctx, cancel := context.WithTimeout(parent, time.Duration(c.Seconds)*time.Second)
	defer cancel()
	t := transport(rt)
	defer t.CloseIdleConnections()
	client := &http.Client{Transport: t, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	var m *meter
	if c.Mode == "Upload" {
		m = newMeter(func(p Point) {
			if emit != nil {
				emit(r.Route+" · "+r.Family, p)
			}
		})
	}
	method := http.MethodGet
	var body io.Reader
	var upload *uploadReader
	if c.Mode == "Upload" {
		method = http.MethodPost
		upload = &uploadReader{ctx: ctx, remaining: c.Limit, meter: m}
		body = upload
	}
	req, e := http.NewRequestWithContext(ctx, method, u.String(), body)
	if e != nil {
		r.Detail = "Request creation failed"
		return
	}
	req.Header.Set("User-Agent", buildinfo.UserAgent)
	req.Header.Set("Accept-Encoding", "identity")
	if c.Mode == "Upload" {
		req.ContentLength = c.Limit
		req.GetBody = nil
		req.Header.Set("Content-Type", "application/octet-stream")
	}
	if m != nil {
		defer func() {
			end := time.Now()
			if !m.lastEvent.IsZero() {
				end = m.lastEvent
			}
			m.flush(end)
			r.Bytes = m.bytes
			r.Reads = m.reads
			r.Points = m.points
			r.Elapsed = end.Sub(m.start)
			r.FirstByte = m.first
			r.MaxGap = m.maxGap
		}()
	}
	var peerMu sync.Mutex
	var peer string
	req = req.WithContext(httptrace.WithClientTrace(req.Context(), &httptrace.ClientTrace{GotConn: func(i httptrace.GotConnInfo) {
		if i.Conn != nil {
			peerMu.Lock()
			peer = i.Conn.RemoteAddr().String()
			peerMu.Unlock()
		}
	}}))
	resp, e := client.Do(req)
	if upload != nil {
		upload.Close()
	}
	peerMu.Lock()
	r.Peer = peer
	peerMu.Unlock()
	if e != nil {
		r.Detail = "Request failed (DNS, connection, TLS or proxy)"
		if ctx.Err() != nil {
			r.State = stopState(ctx)
		}
		return
	}
	defer resp.Body.Close()
	r.Status = resp.StatusCode
	r.HTTPVersion = resp.Proto
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		r.Detail = fmt.Sprintf("Endpoint returned HTTP %d; no redirect followed", resp.StatusCode)
		return
	}
	if c.Mode == "Upload" {
		// No response body is consumed. A 2xx with a short send is not success.
		if m.bytes == c.Limit {
			r.State = "OK"
			r.Detail = "2xx response; client supplied requested bytes (not remote acknowledgment)"
		} else {
			r.State = "Partial"
			r.Detail = "Server responded before all bytes were supplied"
		}
		return
	}
	m = newMeter(func(p Point) {
		if emit != nil {
			emit(r.Route+" · "+r.Family, p)
		}
	})
	defer func() {
		end := time.Now()
		m.flush(end)
		r.Bytes = m.bytes
		r.Reads = m.reads
		r.Points = m.points
		r.Elapsed = end.Sub(m.start)
		r.FirstByte = m.first
		r.MaxGap = m.maxGap
		if !m.lastEvent.IsZero() {
			r.TailGap = end.Sub(m.lastEvent)
		} else {
			r.TailGap = r.Elapsed
		}
	}()
	if enc := resp.Header.Get("Content-Encoding"); enc != "" && !strings.EqualFold(enc, "identity") {
		r.Detail = "Encoded response not supported; no body consumed"
		return
	}
	buf := make([]byte, 32<<10)
	remaining := c.Limit
	for remaining > 0 {
		n, e := resp.Body.Read(buf[:min(int64(len(buf)), remaining)])
		m.add(n)
		remaining -= int64(n)
		if remaining == 0 && (e == nil || errors.Is(e, io.EOF)) {
			if errors.Is(e, io.EOF) {
				r.State = "OK"
				r.Detail = "Response EOF at payload cap"
				return
			}
			r.State = "Partial"
			r.Detail = "Payload cap reached; observation stopped"
			return
		}
		if e != nil {
			if errors.Is(e, io.EOF) {
				r.State = "OK"
				r.Detail = "Response EOF"
				if c.Mode == "Stability" {
					r.Detail = "Stream ended normally; not a sustained-duration guarantee"
				}
				return
			}
			if ctx.Err() != nil {
				r.State = stopState(ctx)
				r.Detail = "Observation stopped by deadline or cancellation"
				if c.Mode == "Stability" && r.State == "Timeout" && parent.Err() == nil {
					r.State = "Partial"
					r.Detail = "Observation deadline reached; not proof of a connection failure"
				}
			} else {
				r.Detail = "Body interrupted before EOF"
			}
			return
		}
	}
	return
}

type Address struct{ Interface, IP, Family string }

func LocalAddresses() ([]Address, error) {
	interfaces, e := net.Interfaces()
	if e != nil {
		return nil, e
	}
	var out []Address
	for _, i := range interfaces {
		if i.Flags&net.FlagUp == 0 {
			continue
		}
		aa, e := i.Addrs()
		if e != nil {
			continue
		}
		for _, v := range aa {
			host, _, e := net.ParseCIDR(v.String())
			if e != nil {
				continue
			}
			f := "IPv6"
			if host.To4() != nil {
				f = "IPv4"
			}
			out = append(out, Address{i.Name, host.String(), f})
			if len(out) >= 128 {
				return out, nil
			}
		}
	}
	return out, nil
}

type IPReport struct{ IP, ASN, Organization, Provider, State, Detail string }

func ValidateIP(raw string) error { _, e := endpoint(raw, "https", "http"); return e }

// User supplies the provider. No default external request and no inferred ASN.
func InspectIP(parent context.Context, raw string) (r IPReport) {
	u, e := endpoint(raw, "https", "http")
	if e != nil {
		r.State = "Failed"
		r.Detail = e.Error()
		return
	}
	r.Provider = origin(u)
	r.State = "Failed"
	ctx, cancel := context.WithTimeout(parent, 8*time.Second)
	defer cancel()
	t := transport(route{"Auto", nil})
	defer t.CloseIdleConnections()
	client := &http.Client{Transport: t, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, e := http.NewRequestWithContext(ctx, "GET", u.String(), nil)
	if e != nil {
		return
	}
	req.Header.Set("Accept-Encoding", "identity")
	resp, e := client.Do(req)
	if e != nil {
		r.Detail = "Provider request failed"
		if ctx.Err() != nil {
			r.State = stopState(ctx)
		}
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		r.Detail = "Provider did not return HTTP 200"
		return
	}
	b, e := io.ReadAll(io.LimitReader(resp.Body, 8193))
	if e != nil || len(b) > 8192 {
		r.Detail = "Provider response exceeds 8 KiB or interrupted"
		return
	}
	rawIP := strings.TrimSpace(string(b))
	var v struct {
		IP           string
		ASN          any
		Org          string
		Organization string
	}
	if json.Unmarshal(b, &v) == nil {
		rawIP = v.IP
		if s, ok := v.ASN.(string); ok {
			r.ASN = clip(s)
		} else if n, ok := v.ASN.(float64); ok && n >= 0 && n <= 4294967295 && n == float64(uint32(n)) {
			r.ASN = fmt.Sprintf("AS%d", uint32(n))
		}
		r.Organization = clip(v.Org)
		if r.Organization == "" {
			r.Organization = clip(v.Organization)
		}
	}
	a, e := netip.ParseAddr(rawIP)
	if e != nil || a.Zone() != "" {
		r.Detail = "Provider did not return a valid IP address"
		return
	}
	r.IP = a.Unmap().String()
	r.State = "OK"
	r.Detail = "Provider-reported information; ASN/organization not independently verified"
	return
}
func clip(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < 32 || r == 127 {
			return ' '
		}
		return r
	}, s)
	r := []rune(s)
	return string(r[:min(len(r), 160)])
}
