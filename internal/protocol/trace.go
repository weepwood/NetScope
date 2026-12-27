package protocol

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"time"

	"netscope/internal/buildinfo"

	xproxy "golang.org/x/net/proxy"
)

func state(err error) string {
	if err != nil {
		return "Failed"
	}
	return "OK"
}
func trace(t *recorder) *httptrace.ClientTrace {
	return &httptrace.ClientTrace{
		GetConn: func(host string) { t.begin("conn", "Acquire connection", safeText(host, 260)) },
		GotConn: func(i httptrace.GotConnInfo) {
			t.mu.Lock()
			t.reused = i.Reused
			t.wasIdle = i.WasIdle
			t.idle = i.IdleTime
			if i.Conn != nil {
				t.remote = safeText(i.Conn.RemoteAddr().String(), 260)
			}
			t.mu.Unlock()
			detail := "New connection"
			if i.Reused {
				detail = "Reused connection"
			}
			t.end("conn", "OK", detail)
		},
		DNSStart: func(i httptrace.DNSStartInfo) { t.begin("dns", "Client DNS", safeText(i.Host, 260)) },
		DNSDone: func(i httptrace.DNSDoneInfo) {
			t.end("dns", state(i.Err), fmt.Sprintf("%d address(es) · %s", len(i.Addrs), classify(i.Err)))
		},
		ConnectStart:      func(network, addr string) { t.begin(network+" "+addr, "TCP connect", safeText(addr, 260)) },
		ConnectDone:       func(network, addr string, e error) { t.end(network+" "+addr, state(e), classify(e)) },
		TLSHandshakeStart: func() { t.begin("tls", "TLS handshake", "") },
		TLSHandshakeDone: func(s tls.ConnectionState, e error) {
			t.end("tls", state(e), classify(e))
			info := certInfo(s, nil)
			if info == nil {
				info = verificationInfo(e)
			}
			if info != nil {
				t.mu.Lock()
				if len(t.handshakes) < 4 {
					t.handshakes = append(t.handshakes, *info)
				}
				t.mu.Unlock()
			}
		},
		WroteRequest: func(i httptrace.WroteRequestInfo) { t.mark("Request written", classify(i.Err), state(i.Err)) },
		GotFirstResponseByte: func() {
			t.mu.Lock()
			if !t.hasFirstByte {
				t.firstByte = time.Since(t.start)
				t.hasFirstByte = true
			}
			t.mu.Unlock()
			t.mark("First response byte", "", "OK")
		},
	}
}

type Engine struct{ TLSConfig *tls.Config }

func (e Engine) tlsConfig() *tls.Config {
	c := &tls.Config{MinVersion: tls.VersionTLS12}
	if e.TLSConfig != nil {
		c = e.TLSConfig.Clone()
		c.InsecureSkipVerify = false
		if c.MinVersion < tls.VersionTLS12 {
			c.MinVersion = tls.VersionTLS12
		}
	}
	return c
}

type traceKey struct{}

func (e Engine) transport(p *url.URL, http1, localDNS bool) *http.Transport {
	t := &http.Transport{
		DialContext:     (&net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		TLSClientConfig: e.tlsConfig(), TLSHandshakeTimeout: 8 * time.Second,
		MaxResponseHeaderBytes: 64 << 10, MaxIdleConns: 2, MaxIdleConnsPerHost: 1, MaxConnsPerHost: 2,
		IdleConnTimeout: 10 * time.Second, DisableCompression: true, ForceAttemptHTTP2: !http1,
	}
	if p != nil && localDNS {
		t.DialContext = localSOCKSDial(p)
	} else if p != nil {
		t.Proxy = http.ProxyURL(p)
		t.OnProxyConnectResponse = func(ctx context.Context, _ *url.URL, _ *http.Request, resp *http.Response) error {
			if rec, ok := ctx.Value(traceKey{}).(*recorder); ok {
				rec.mu.Lock()
				rec.proxyCONNECT = resp.StatusCode
				rec.mu.Unlock()
				status := "OK"
				if resp.StatusCode != 200 {
					status = "Failed"
				}
				rec.mark("Proxy CONNECT response", fmt.Sprintf("HTTP %d", resp.StatusCode), status)
			}
			if resp.StatusCode != 200 {
				return connectError{resp.StatusCode}
			}
			return nil
		}
	}
	if http1 {
		t.TLSNextProto = map[string]func(string, *tls.Conn) http.RoundTripper{}
		t.TLSClientConfig.NextProtos = []string{"http/1.1"}
	}
	return t
}

// Resolve the origin locally and pass a numeric target to the SOCKS5 proxy.
// The HTTP transport retains the original hostname for Host and TLS verification.
func localSOCKSDial(p *url.URL) func(context.Context, string, string) (net.Conn, error) {
	return func(ctx context.Context, network, address string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(address)
		if err != nil {
			return nil, err
		}
		rec, _ := ctx.Value(traceKey{}).(*recorder)
		if net.ParseIP(host) == nil {
			if rec != nil {
				rec.begin("targetdns", "Target DNS (local)", safeText(host, 260))
			}
			ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
			if err == nil && len(ips) == 0 {
				err = fmt.Errorf("no target address")
			}
			if rec != nil {
				rec.end("targetdns", state(err), classify(err))
			}
			if err != nil {
				return nil, err
			}
			host = ips[0].String()
		}
		var auth *xproxy.Auth
		if p.User != nil {
			password, _ := p.User.Password()
			auth = &xproxy.Auth{User: p.User.Username(), Password: password}
		}
		d, err := xproxy.SOCKS5("tcp", p.Host, auth, &net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second})
		if err != nil {
			return nil, err
		}
		cd, ok := d.(xproxy.ContextDialer)
		if !ok {
			return nil, fmt.Errorf("context-aware SOCKS5 dialer required")
		}
		if rec != nil {
			rec.begin("socks", "SOCKS5 connection", safeText(net.JoinHostPort(host, port), 260))
		}
		conn, err := cd.DialContext(ctx, network, net.JoinHostPort(host, port))
		if rec != nil {
			rec.end("socks", state(err), classify(err))
		}
		return conn, err
	}
}
func client(t *http.Transport) *http.Client {
	return &http.Client{Transport: t, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

// Run emits bounded event metadata, never event or message payloads. Each route is a fresh
// transport, and each HTTP repetition has its own deadline. Repeat may reuse that route's connection.
func (e Engine) Run(parent context.Context, c Config, report func(Report), event func(string, Event)) error {
	p, err := prepare(c)
	if err != nil {
		return err
	}
	if report == nil {
		report = func(Report) {}
	}
	if event == nil {
		event = func(string, Event) {}
	}
	if c.HTTP3Only {
		if parent.Err() != nil {
			return parent.Err()
		}
		report(e.http3Request(parent, p))
		return parent.Err()
	}
	routes := []*url.URL{p.proxy}
	if c.Compare {
		routes = []*url.URL{nil, p.proxy}
	}
	for _, route := range routes {
		if parent.Err() != nil {
			return parent.Err()
		}
		if c.Mode == TLS {
			report(e.inspectTLS(parent, p))
			continue
		}
		t := e.transport(route, c.HTTP1Only || c.Mode == WS, route != nil && c.LocalDNS)
		func() {
			defer t.CloseIdleConnections()
			count := 1
			if c.Mode == HTTP && c.Repeat {
				count = 2
			}
			for i := 1; i <= count; i++ {
				if parent.Err() != nil {
					return
				}
				ctx, cancel := context.WithTimeout(parent, p.config.Timeout)
				r := e.request(ctx, p, route, client(t), i, event)
				cancel()
				report(r)
			}
		}()
	}
	return parent.Err()
}
func (e Engine) request(ctx context.Context, p prepared, route *url.URL, cl *http.Client, idx int, observe func(string, Event)) (r Report) {
	t := newRecorder()
	r = Report{Mode: p.config.Mode, Target: origin(p.target), Route: label(route, route != nil && p.config.LocalDNS), DNSPosition: dnsPosition(route, route != nil && p.config.LocalDNS), Request: idx, State: "Complete"}
	defer t.snapshot(&r)
	ctx = httptrace.WithClientTrace(context.WithValue(ctx, traceKey{}, t), trace(t))
	if p.config.Mode == WS {
		runWS(ctx, cl, p, &r, t, observe)
		return
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.target.String(), nil)
	if err != nil {
		endError(ctx, &r, err)
		return
	}
	req.Header.Set("User-Agent", buildinfo.UserAgent)
	req.Header.Set("Accept-Encoding", "identity")
	if p.config.Mode == SSE {
		req.Header.Set("Accept", "text/event-stream")
	}
	resp, err := cl.Do(req)
	if err != nil {
		endError(ctx, &r, err)
		return
	}
	defer resp.Body.Close()
	fillResponse(&r, resp, t)
	if p.config.Mode == SSE {
		runSSE(ctx, resp, &r, t, observe)
		return
	}
	t.begin("body", "Response body", "Up to 1 MiB")
	start := time.Now()
	reader := &timingReader{r: io.LimitReader(resp.Body, maxBody+1), start: t.start}
	n, err := io.Copy(io.Discard, reader)
	r.Reads = reader.finish()
	r.Bytes = n
	r.BodyTime = time.Since(start)
	r.HasBody = true
	if err != nil {
		endError(ctx, &r, err)
		t.end("body", r.State, r.Error)
		return
	}
	if n > maxBody {
		r.State = "Limited"
		r.Limit = "Body cap reached; not a full transfer"
		t.end("body", "Limited", r.Limit)
	} else {
		r.BodyComplete = true
		t.end("body", "OK", "EOF reached")
	}
	return
}
func (e Engine) inspectTLS(parent context.Context, p prepared) (r Report) {
	t := newRecorder()
	defer t.snapshot(&r)
	r = Report{Mode: TLS, Target: origin(p.target), Route: "Direct", DNSPosition: dnsPosition(nil, false), State: "Complete", Request: 1}
	ctx, cancel := context.WithTimeout(parent, p.config.Timeout)
	defer cancel()
	ctx = httptrace.WithClientTrace(ctx, trace(t))
	port := p.target.Port()
	if port == "" {
		port = "443"
	}
	raw, err := (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, "tcp", net.JoinHostPort(p.target.Hostname(), port))
	if err != nil {
		endError(ctx, &r, err)
		return
	}
	defer raw.Close()
	t.mu.Lock()
	t.remote = raw.RemoteAddr().String()
	t.mu.Unlock()
	cfg := e.tlsConfig()
	cfg.ServerName = p.target.Hostname()
	cfg.NextProtos = []string{"h2", "http/1.1"}
	if p.config.HTTP1Only {
		cfg.NextProtos = []string{"http/1.1"}
	}
	conn := tls.Client(raw, cfg)
	tr := trace(t)
	tr.TLSHandshakeStart()
	err = conn.HandshakeContext(ctx)
	tr.TLSHandshakeDone(conn.ConnectionState(), err)
	if err != nil {
		endError(ctx, &r, err)
		return
	}
	r.TLS = certInfo(conn.ConnectionState(), nil)
	return
}

// Fail protocol negotiation without relaying untrusted upstream text.
var errProtocol = errors.New("protocol negotiation failed")
