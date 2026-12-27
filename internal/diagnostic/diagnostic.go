package diagnostic

import (
	"bufio"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"netscope/internal/buildinfo"

	"golang.org/x/net/idna"
)

type Family string

const (
	Auto Family = "Auto"
	IPv4 Family = "IPv4"
	IPv6 Family = "IPv6"
)

type Target struct {
	URL        *url.URL
	Host, Port string
}

func Parse(raw string) (Target, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > 4096 {
		return Target{}, fmt.Errorf("enter a valid host or HTTP(S) URL")
	}
	if !strings.Contains(raw, "://") {
		if a, e := netip.ParseAddr(raw); e == nil && a.Is6() {
			raw = "[" + raw + "]"
		}
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if u != nil {
		u.Scheme = strings.ToLower(u.Scheme)
	}
	if err != nil || u == nil || u.Hostname() == "" || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil || u.Fragment != "" || strings.Contains(raw, "#") || strings.Contains(u.Host, "%") || strings.HasSuffix(u.Host, ":") {
		return Target{}, fmt.Errorf("use an HTTP(S) URL without credentials, zone IDs or fragments")
	}
	port := u.Port()
	if port == "" {
		if u.Scheme == "https" {
			port = "443"
		} else {
			port = "80"
		}
	}
	p, e := strconv.Atoi(port)
	if e != nil || p < 1 || p > 65535 {
		return Target{}, fmt.Errorf("port must be 1–65535")
	}
	host := u.Hostname()
	if net.ParseIP(host) == nil {
		host, e = idna.Lookup.ToASCII(host)
		if e != nil || host == "" {
			return Target{}, fmt.Errorf("invalid internationalized hostname")
		}
	}
	u.Host = net.JoinHostPort(host, port)
	return Target{u, host, port}, nil
}

type Step struct {
	Name, State, Detail string
	Duration            time.Duration
}
type Report struct {
	Target, Address         string
	Family, ConnectedFamily Family
	Started                 time.Time
	Steps                   []Step
	StatusCode              int
	Total                   time.Duration
}

func (r Report) FamilyLabel() string {
	family := string(r.Family)
	if r.ConnectedFamily != "" {
		family += " · connected " + string(r.ConnectedFamily)
	}
	return family
}
func (r Report) Text() string {
	var b strings.Builder
	fmt.Fprintf(&b, "NetScope | %s | %s\n%s | %s\n", r.Started.Format(time.RFC3339), r.FamilyLabel(), r.Target, r.Address)
	for _, s := range r.Steps {
		fmt.Fprintf(&b, "%s: %s (%s) %s\n", s.Name, s.State, s.Duration.Round(time.Microsecond), s.Detail)
	}
	return b.String()
}

type Engine struct {
	Resolver    *net.Resolver
	TLSConfig   *tls.Config
	Timeout     time.Duration
	dialContext func(context.Context, string, string) (net.Conn, error)
}

func (e Engine) Run(parent context.Context, t Target, family Family) (r Report) {
	timeout := e.Timeout
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	if timeout > 60*time.Second {
		timeout = 60 * time.Second
	}
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	targetLabel := ""
	if t.URL != nil {
		targetLabel = t.URL.Scheme + "://" + t.URL.Host
	}
	r = Report{Target: targetLabel, Family: family, Started: time.Now(), Steps: []Step{{Name: "DNS", State: "Skipped"}, {Name: "TCP", State: "Skipped"}, {Name: "TLS", State: "Skipped"}, {Name: "HTTP", State: "Skipped"}}}
	defer func() { r.Total = time.Since(r.Started) }()
	if t.URL == nil || t.Host == "" || t.Port == "" || (t.URL.Scheme != "http" && t.URL.Scheme != "https") {
		r.Steps[0].State = "Failed"
		r.Steps[0].Detail = "invalid parsed target"
		return
	}
	if family != Auto && family != IPv4 && family != IPv6 {
		r.Steps[0].State = "Failed"
		r.Steps[0].Detail = "invalid address family"
		return
	}
	record := func(i int, start time.Time, detail string, err error) {
		s := &r.Steps[i]
		s.Duration = time.Since(start)
		s.Detail = detail
		s.State = "OK"
		if err != nil {
			s.State = "Failed"
			s.Detail = err.Error()
			if i == 3 {
				s.Detail = "HTTP exchange failed (raw response omitted)"
			}
			if ctx.Err() != nil {
				if ctx.Err() == context.Canceled {
					s.State = "Canceled"
				} else {
					s.State = "Timeout"
				}
				s.Detail = ctx.Err().Error()
			} else {
				var ne net.Error
				if errors.As(err, &ne) && ne.Timeout() {
					s.State = "Timeout"
				}
			}
		}
	}
	var ips []net.IPAddr
	start := time.Now()
	if ip := net.ParseIP(t.Host); ip != nil {
		ips = []net.IPAddr{{IP: ip}}
		r.Steps[0].Detail = "IP literal; no DNS lookup"
	} else {
		resolver := e.Resolver
		if resolver == nil {
			resolver = net.DefaultResolver
		}
		var err error
		ips, err = resolver.LookupIPAddr(ctx, t.Host)
		if err != nil {
			record(0, start, "", err)
			return
		}
		labels := make([]string, 0, len(ips))
		for _, ip := range ips {
			labels = append(labels, ip.String())
		}
		record(0, start, strings.Join(labels, ", "), nil)
	}
	start = time.Now()
	dial := e.dialContext
	if dial == nil {
		d := &net.Dialer{Timeout: 3 * time.Second}
		dial = d.DialContext
	}
	conn, attempts, last := dialResolved(ctx, ips, t.Port, family, dial)

	if conn == nil {
		if last == nil {
			last = fmt.Errorf("no address matches selected family")
		}
		record(1, start, "", last)
		return
	}
	if host, _, e := net.SplitHostPort(conn.RemoteAddr().String()); e == nil {
		if ip := net.ParseIP(host); ip != nil {
			if ip.To4() != nil {
				r.ConnectedFamily = IPv4
			} else {
				r.ConnectedFamily = IPv6
			}
		}
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	deadline, _ := ctx.Deadline()
	_ = conn.SetDeadline(deadline)
	record(1, start, fmt.Sprintf("%s · %d attempt(s)", r.Address, attempts), nil)
	var wire net.Conn = conn
	if t.URL.Scheme == "https" {
		start = time.Now()
		cfg := &tls.Config{MinVersion: tls.VersionTLS12}
		if e.TLSConfig != nil {
			cfg = e.TLSConfig.Clone()
			cfg.InsecureSkipVerify = false
			if cfg.MinVersion < tls.VersionTLS12 {
				cfg.MinVersion = tls.VersionTLS12
			}
		}
		cfg.ServerName = t.Host
		cfg.NextProtos = []string{"http/1.1"}
		secured := tls.Client(conn, cfg)
		if err := secured.HandshakeContext(ctx); err != nil {
			record(2, start, "", err)
			return
		}
		state := secured.ConnectionState()
		record(2, start, fmt.Sprintf("%s · %s", tls.VersionName(state.Version), tls.CipherSuiteName(state.CipherSuite)), nil)
		wire = secured
	} else {
		r.Steps[2].Detail = "Plain HTTP; no TLS"
	}
	start = time.Now()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, t.URL.String(), nil)
	if err != nil {
		record(3, start, "", err)
		return
	}
	req.Close = true
	req.Header.Set("User-Agent", buildinfo.UserAgent)
	req.Header.Set("Accept", "*/*")
	if err = req.Write(wire); err != nil {
		record(3, start, "", err)
		return
	}
	reader := bufio.NewReader(io.LimitReader(wire, 64*1024))
	for i := 0; i < 8; i++ {
		resp, err := http.ReadResponse(reader, req)
		if err != nil {
			record(3, start, "", err)
			return
		}
		if resp.StatusCode >= 100 && resp.StatusCode < 200 && resp.StatusCode != 101 {
			continue
		}
		if resp.StatusCode < 100 || resp.StatusCode > 599 {
			record(3, start, "", fmt.Errorf("invalid HTTP status code %d", resp.StatusCode))
			return
		}
		r.StatusCode = resp.StatusCode
		record(3, start, fmt.Sprintf("HTTP %d · response headers received (no redirect; body not consumed)", resp.StatusCode), nil)
		return
	}
	record(3, start, "", fmt.Errorf("too many informational responses"))
	return
}

type dialResult struct {
	conn net.Conn
	err  error
}

func orderedAddresses(ips []net.IPAddr, family Family) []net.IPAddr {
	var v4, v6 []net.IPAddr
	seen := map[string]bool{}
	for _, candidate := range ips {
		if candidate.IP == nil {
			continue
		}
		ip := candidate.IP
		is4 := ip.To4() != nil
		if family == IPv4 && !is4 || family == IPv6 && is4 {
			continue
		}
		key := candidate.String()
		if seen[key] {
			continue
		}
		seen[key] = true
		if is4 {
			ip = ip.To4()
		} else {
			ip = ip.To16()
		}
		copy := net.IPAddr{IP: append(net.IP(nil), ip...), Zone: candidate.Zone}
		if is4 {
			v4 = append(v4, copy)
		} else {
			v6 = append(v6, copy)
		}
	}
	if family == IPv4 {
		if len(v4) > 16 {
			return v4[:16]
		}
		return v4
	}
	if family == IPv6 {
		if len(v6) > 16 {
			return v6[:16]
		}
		return v6
	}
	prefer4 := false
	if len(ips) > 0 && ips[0].IP != nil {
		prefer4 = ips[0].IP.To4() != nil
	}
	out := make([]net.IPAddr, 0, len(v4)+len(v6))
	for len(v4) > 0 || len(v6) > 0 {
		if prefer4 && len(v4) > 0 {
			out = append(out, v4[0])
			v4 = v4[1:]
		} else if !prefer4 && len(v6) > 0 {
			out = append(out, v6[0])
			v6 = v6[1:]
		} else if len(v4) > 0 {
			out = append(out, v4[0])
			v4 = v4[1:]
		} else {
			out = append(out, v6[0])
			v6 = v6[1:]
		}
		prefer4 = !prefer4
	}
	if len(out) > 16 {
		out = out[:16]
	}
	return out
}

// dialResolved races IPv4 and IPv6 candidates with a 250 ms Happy Eyeballs
// stagger. Only one connection is returned; late successful sockets are closed.
func dialResolved(ctx context.Context, ips []net.IPAddr, port string, family Family, dial func(context.Context, string, string) (net.Conn, error)) (net.Conn, int, error) {
	candidates := orderedAddresses(ips, family)
	if len(candidates) == 0 {
		return nil, 0, fmt.Errorf("no address matches selected family")
	}
	child, cancel := context.WithCancel(ctx)
	results := make(chan dialResult, len(candidates))
	var wg sync.WaitGroup
	var started atomic.Int32
	for i, ip := range candidates {
		wg.Add(1)
		go func(index int, ip net.IPAddr) {
			defer wg.Done()
			if index > 0 {
				timer := time.NewTimer(time.Duration(index) * 250 * time.Millisecond)
				select {
				case <-child.Done():
					timer.Stop()
					results <- dialResult{}
					return
				case <-timer.C:
				}
			}
			if child.Err() != nil {
				results <- dialResult{}
				return
			}
			network := "tcp6"
			if ip.IP.To4() != nil {
				network = "tcp4"
			}
			started.Add(1)
			conn, err := dial(child, network, net.JoinHostPort(ip.String(), port))
			if child.Err() != nil && conn != nil {
				_ = conn.Close()
				conn = nil
			}
			results <- dialResult{conn: conn, err: err}
		}(i, ip)
	}
	var winner net.Conn
	received := 0
	var last error
	ctxDone := ctx.Done()
	for received < len(candidates) && winner == nil {
		select {
		case result := <-results:
			received++
			if result.err != nil {
				last = result.err
			}
			if result.conn != nil {
				winner = result.conn
				cancel()
			}
		case <-ctxDone:
			cancel()
			ctxDone = nil
		}
	}
	cancel()
	wg.Wait()
	attempts := int(started.Load())
	for len(results) > 0 {
		result := <-results
		if result.conn != nil && result.conn != winner {
			_ = result.conn.Close()
		}
	}
	if winner != nil {
		return winner, attempts, nil
	}
	if ctx.Err() != nil {
		return nil, attempts, ctx.Err()
	}
	if last == nil {
		last = fmt.Errorf("no usable address for selected family")
	}
	return nil, attempts, last
}
