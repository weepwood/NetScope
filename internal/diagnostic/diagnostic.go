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
	"time"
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
	if err != nil || u == nil || u.Hostname() == "" || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil || u.Fragment != "" || strings.Contains(u.Host, "%") || strings.HasSuffix(u.Host, ":") {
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
	return Target{u, u.Hostname(), port}, nil
}

type Step struct {
	Name, State, Detail string
	Duration            time.Duration
}
type Report struct {
	Target, Address string
	Family          Family
	Started         time.Time
	Steps           []Step
	StatusCode      int
	Total           time.Duration
}

func (r Report) Text() string {
	var b strings.Builder
	fmt.Fprintf(&b, "NetScope | %s | %s\n%s | %s\n", r.Started.Format(time.RFC3339), r.Family, r.Target, r.Address)
	for _, s := range r.Steps {
		fmt.Fprintf(&b, "%s: %s (%s) %s\n", s.Name, s.State, s.Duration.Round(time.Microsecond), s.Detail)
	}
	return b.String()
}

type Engine struct {
	Resolver  *net.Resolver
	TLSConfig *tls.Config
	Timeout   time.Duration
}

func (e Engine) Run(parent context.Context, t Target, family Family) (r Report) {
	timeout := e.Timeout
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	r = Report{Target: t.URL.Scheme + "://" + t.URL.Host, Family: family, Started: time.Now(), Steps: []Step{{Name: "DNS", State: "Skipped"}, {Name: "TCP", State: "Skipped"}, {Name: "TLS", State: "Skipped"}, {Name: "HTTP", State: "Skipped"}}}
	defer func() { r.Total = time.Since(r.Started) }()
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
	var conn net.Conn
	var last error
	attempts := 0
	for _, ip := range ips {
		if family == IPv4 && ip.IP.To4() == nil || family == IPv6 && ip.IP.To4() != nil {
			continue
		}
		if attempts == 16 {
			break
		}
		attempts++
		if ctx.Err() != nil {
			last = ctx.Err()
			break
		}
		d := net.Dialer{Timeout: 3 * time.Second}
		conn, last = d.DialContext(ctx, "tcp", net.JoinHostPort(ip.String(), t.Port))
		if last == nil {
			r.Address = conn.RemoteAddr().String()
			break
		}
	}
	if conn == nil {
		if last == nil {
			last = fmt.Errorf("no address matches selected family")
		}
		record(1, start, "", last)
		return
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
	req.Header.Set("User-Agent", "NetScope/0.1")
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
