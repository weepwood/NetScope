package protocol

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func run(t *testing.T, e Engine, c Config) []Report {
	t.Helper()
	if c.Timeout == 0 {
		c.Timeout = 2 * time.Second
	}
	var out []Report
	err := e.Run(context.Background(), c, func(r Report) { out = append(out, r) }, nil)
	if err != nil || len(out) == 0 {
		t.Fatalf("run: %v reports=%d", err, len(out))
	}
	return out
}
func trust(servers ...*httptest.Server) Engine {
	pool := x509.NewCertPool()
	for _, s := range servers {
		pool.AddCert(s.Certificate())
	}
	return Engine{TLSConfig: &tls.Config{RootCAs: pool}}
}
func TestValidate(t *testing.T) {
	for _, c := range []Config{
		{Mode: HTTP, Target: "https://x.test:0"},
		{Mode: HTTP, Target: "https://user:pass@x.test"},
		{Mode: HTTP, Target: "https://x.test/#a"},
		{Mode: HTTP, Target: "file:///tmp/x"},
		{Mode: HTTP, Target: "https://x.test", Proxy: "socks5://user:pass@localhost:1080"},
		{Mode: HTTP, Target: "https://x.test", Proxy: "http://localhost"},
		{Mode: HTTP, Target: "https://x.test", Proxy: "http://localhost:8080/path"},
		{Mode: HTTP, Target: "https://x.test", Compare: true},
		{Mode: TLS, Target: "https://x.test/path"},
		{Mode: TLS, Target: "x.test", Proxy: "http://localhost:8080"},
		{Mode: WS, Target: "https://x.test"},
		{Mode: WS, Target: "ws://x.test", Message: strings.Repeat("x", 4097)},
	} {
		if Validate(c) == nil {
			t.Errorf("accepted invalid mode=%s target=%s", c.Mode, c.Target)
		}
	}
	for _, c := range []Config{{Mode: HTTP, Target: "https://x.test/path?secret=x"}, {Mode: TLS, Target: "::1"}, {Mode: WS, Target: "wss://x.test"}, {Mode: SSE, Target: "http://localhost:8080", Proxy: "socks5://127.0.0.1:1080", Username: "u", Password: "p"}} {
		if err := Validate(c); err != nil {
			t.Fatal(err)
		}
	}
}
func TestHTTPTraceReuseRedirectAndCap(t *testing.T) {
	var mu sync.Mutex
	redirects := 0
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/redirect":
			http.Redirect(w, r, "/never", 302)
		case "/never":
			mu.Lock()
			redirects++
			mu.Unlock()
		case "/large":
			io.WriteString(w, strings.Repeat("x", maxBody+100))
		default:
			w.WriteHeader(503)
			io.WriteString(w, "body")
		}
	}))
	defer s.Close()
	rs := run(t, Engine{}, Config{Mode: HTTP, Target: s.URL + "/?credential=hidden", Repeat: true})
	if len(rs) != 2 || rs[0].Status != 503 || !rs[0].HasFirstByte || !rs[0].HasHeaders || !rs[0].BodyComplete || rs[0].Bytes != 4 || rs[0].Reused || !rs[1].Reused {
		t.Fatalf("%+v", rs)
	}
	if strings.Contains(rs[0].Text(), "credential") || strings.Contains(rs[0].Text(), "hidden") {
		t.Fatal("query leaked")
	}
	for _, span := range rs[0].Spans {
		if span.End < span.Start || span.Start < 0 || span.End > rs[0].Total {
			t.Fatal(span)
		}
	}
	r := run(t, Engine{}, Config{Mode: HTTP, Target: s.URL + "/redirect"})[0]
	mu.Lock()
	n := redirects
	mu.Unlock()
	if r.Status != 302 || n != 0 {
		t.Fatal(r, n)
	}
	r = run(t, Engine{}, Config{Mode: HTTP, Target: s.URL + "/large"})[0]
	if r.State != "Limited" || r.BodyComplete || r.Bytes != maxBody+1 {
		t.Fatal(r)
	}
}
func TestTLSAndHTTP2Reuse(t *testing.T) {
	s := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "ok") }))
	s.EnableHTTP2 = true
	s.StartTLS()
	defer s.Close()
	eng := trust(s)
	rs := run(t, eng, Config{Mode: HTTP, Target: s.URL, Repeat: true})
	if len(rs) != 2 || rs[0].HTTPVersion != "HTTP/2.0" || !rs[1].Reused || rs[0].TLS == nil || !rs[0].TLS.Verified || rs[0].TLS.ALPN != "h2" {
		t.Fatalf("%+v", rs)
	}
	r := run(t, eng, Config{Mode: HTTP, Target: s.URL, HTTP1Only: true})[0]
	if r.HTTPVersion != "HTTP/1.1" {
		t.Fatal(r)
	}
	r = run(t, eng, Config{Mode: TLS, Target: s.URL})[0]
	if r.State != "Complete" || r.TLS == nil || !r.TLS.Verified || len(r.TLS.Chain) == 0 || len(r.TLS.Chain[0].Fingerprint) != 64 || r.Status != 0 {
		t.Fatal(r)
	}
	r = run(t, Engine{}, Config{Mode: TLS, Target: s.URL})[0]
	if r.State != "Failed" || r.TLS == nil || r.TLS.Verified || !strings.Contains(r.Error, "certificate") {
		t.Fatal(r)
	}
}
func TestBodyTimeoutAndCancellation(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer s.Close()
	r := run(t, Engine{}, Config{Mode: HTTP, Target: s.URL, Timeout: 100 * time.Millisecond})[0]
	if r.State != "Timeout" || !r.HasHeaders || !r.HasBody || r.BodyComplete {
		t.Fatal(r)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	called := false
	err := (Engine{}).Run(ctx, Config{Mode: HTTP, Target: s.URL}, func(Report) { called = true }, nil)
	if err != context.Canceled || called {
		t.Fatal(err, called)
	}
}
func TestSSEEventsAndBounds(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
		io.WriteString(w, "\xef\xbb\xbf:heartbeat\r\n\r\ndata: secret\r\ndata: second\r\n\r\n")
		w.(http.Flusher).Flush()
		time.Sleep(40 * time.Millisecond)
		io.WriteString(w, "data: x\r\rdata: incomplete")
		w.(http.Flusher).Flush()
	}))
	defer s.Close()
	var events []Event
	var result Report
	e := (Engine{}).Run(context.Background(), Config{Mode: SSE, Target: s.URL, Timeout: time.Second}, func(r Report) { result = r }, func(_ string, e Event) { events = append(events, e) })
	if e != nil || len(events) != 2 || len(result.Events) != 2 || result.Events[0].Bytes != 13 || result.Events[1].Bytes != 1 || result.Events[1].Gap < 20*time.Millisecond || !result.BodyComplete || strings.Contains(result.Text(), "secret") {
		t.Fatalf("%v %+v", e, result)
	}
	limit := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, strings.Repeat("data: a\n\n", 25))
	}))
	defer limit.Close()
	r := run(t, Engine{}, Config{Mode: SSE, Target: limit.URL})[0]
	if r.State != "Limited" || len(r.Events) != 20 {
		t.Fatal(r)
	}
}
func TestSSELiveAndCancel(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, "data: hi\r\r")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer s.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var r Report
	var events int
	err := (Engine{}).Run(ctx, Config{Mode: SSE, Target: s.URL, Timeout: 2 * time.Second}, func(v Report) { r = v }, func(_ string, v Event) { events++; cancel() })
	if err != context.Canceled || events != 1 || r.State != "Canceled" || len(r.Events) != 1 {
		t.Fatalf("%v %d %+v", err, events, r)
	}
}
func TestSSEWrongTypeAndOversizedLine(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/wrong" {
			w.Header().Set("Content-Type", "text/plain")
			io.WriteString(w, "data: hi\n\n")
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, "data: "+strings.Repeat("x", 40<<10)+"\n\n")
	}))
	defer s.Close()
	r := run(t, Engine{}, Config{Mode: SSE, Target: s.URL + "/wrong"})[0]
	if r.State != "Failed" || len(r.Events) > 0 {
		t.Fatal(r)
	}
	r = run(t, Engine{}, Config{Mode: SSE, Target: s.URL})[0]
	if r.State != "Limited" || len(r.Events) > 0 {
		t.Fatal(r)
	}
}
func TestWebSocketEchoAndClose(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, e := websocket.Accept(w, r, nil)
		if e != nil {
			return
		}
		defer c.CloseNow()
		typ, data, e := c.Read(r.Context())
		if e != nil {
			return
		}
		c.Write(r.Context(), typ, data)
		c.Write(r.Context(), websocket.MessageBinary, []byte{1, 2, 3})
		c.Close(websocket.StatusNormalClosure, "")
	}))
	defer s.Close()
	r := run(t, Engine{}, Config{Mode: WS, Target: strings.Replace(s.URL, "http", "ws", 1), Message: "echo-secret"})[0]
	if r.Status != 101 || r.State != "Complete" || r.SentBytes != 11 || len(r.Events) != 2 || r.Events[1].Kind != "Binary message" || strings.Contains(r.Text(), "echo-secret") {
		t.Fatal(r)
	}
}
func TestWebSocketReject(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Error(w, "secret response", 403) }))
	defer s.Close()
	r := run(t, Engine{}, Config{Mode: WS, Target: strings.Replace(s.URL, "http", "ws", 1)})[0]
	if r.State != "Failed" || r.Status != 403 || strings.Contains(r.Text(), "secret response") {
		t.Fatal(r)
	}
}
func tunnel(t *testing.T, origin *httptest.Server, secure bool) *httptest.Server {
	t.Helper()
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodConnect || r.Host != strings.TrimPrefix(origin.URL, "https://") {
			http.Error(w, "bad target", 400)
			return
		}
		want := "Basic " + base64.StdEncoding.EncodeToString([]byte("alice:proxy-secret"))
		if r.Header.Get("Proxy-Authorization") != want {
			w.WriteHeader(407)
			return
		}
		peer, err := net.DialTimeout("tcp", r.Host, time.Second)
		if err != nil {
			w.WriteHeader(502)
			return
		}
		client, buf, err := w.(http.Hijacker).Hijack()
		if err != nil {
			peer.Close()
			return
		}
		buf.WriteString("HTTP/1.1 200 Connection established\r\n\r\n")
		buf.Flush()
		go func() {
			defer client.Close()
			defer peer.Close()
			done := make(chan struct{})
			go func() { io.Copy(peer, buf); peer.Close(); close(done) }()
			io.Copy(client, peer)
			client.Close()
			<-done
		}()
	})
	if secure {
		return httptest.NewTLSServer(handler)
	}
	return httptest.NewServer(handler)
}
func TestHTTPAndHTTPSProxyCompare(t *testing.T) {
	target := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "ok") }))
	defer target.Close()
	for _, secure := range []bool{false, true} {
		t.Run(fmt.Sprint("TLS-proxy=", secure), func(t *testing.T) {
			p := tunnel(t, target, secure)
			defer p.Close()
			e := trust(target)
			if secure {
				e = trust(target, p)
			}
			rs := run(t, e, Config{Mode: HTTP, Target: target.URL, Proxy: p.URL, Username: "alice", Password: "proxy-secret", Compare: true})
			if len(rs) != 2 || rs[0].State != "Complete" || rs[1].State != "Complete" || rs[1].ProxyCONNECT != 200 || rs[1].Status != 200 || rs[1].TLS == nil || !rs[1].TLS.Verified {
				t.Fatalf("%+v", rs)
			}
			if strings.Contains(rs[1].Text(), "proxy-secret") || strings.Contains(rs[1].Route, "alice") {
				t.Fatal("proxy credentials leaked")
			}
			if secure && len(rs[1].Handshakes) < 2 {
				t.Fatalf("expected two TLS handshakes: %+v", rs[1])
			}
			r := run(t, e, Config{Mode: HTTP, Target: target.URL, Proxy: p.URL, Username: "alice", Password: "wrong"})[0]
			if r.State != "Failed" || r.ProxyCONNECT != 407 || !strings.Contains(r.Error, "407") {
				t.Fatal(r)
			}
		})
	}
}

func TestSOCKS5RemoteDNSAndAuth(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "ok") }))
	defer target.Close()
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	observed := make(chan string, 1)
	go func() {
		conn, err := l.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		conn.SetDeadline(time.Now().Add(3 * time.Second))
		read := func(n int) ([]byte, error) { b := make([]byte, n); _, e := io.ReadFull(conn, b); return b, e }
		h, e := read(2)
		if e != nil || h[0] != 5 {
			return
		}
		methods, e := read(int(h[1]))
		if e != nil || !strings.Contains(string(methods), string([]byte{2})) {
			return
		}
		conn.Write([]byte{5, 2})
		h, e = read(2)
		if e != nil || h[0] != 1 {
			return
		}
		user, e := read(int(h[1]))
		if e != nil {
			return
		}
		plen, e := read(1)
		if e != nil {
			return
		}
		pass, e := read(int(plen[0]))
		if e != nil {
			return
		}
		if string(user) != "alice" || string(pass) != "socks-secret" {
			conn.Write([]byte{1, 1})
			return
		}
		conn.Write([]byte{1, 0})
		h, e = read(4)
		if e != nil || h[0] != 5 || h[1] != 1 || h[3] != 3 {
			return
		}
		size, e := read(1)
		if e != nil {
			return
		}
		host, e := read(int(size[0]))
		if e != nil {
			return
		}
		_, e = read(2)
		if e != nil {
			return
		}
		observed <- string(host)
		upstream, e := net.DialTimeout("tcp", strings.TrimPrefix(target.URL, "http://"), time.Second)
		if e != nil {
			return
		}
		defer upstream.Close()
		conn.Write([]byte{5, 0, 0, 1, 127, 0, 0, 1, 0, 0})
		done := make(chan struct{})
		go func() { io.Copy(upstream, conn); upstream.Close(); close(done) }()
		io.Copy(conn, upstream)
		conn.Close()
		<-done
	}()
	r := run(t, Engine{}, Config{Mode: HTTP, Target: "http://remote-dns-fixture.test:80", Proxy: "socks5://" + l.Addr().String(), Username: "alice", Password: "socks-secret"})[0]
	if r.State != "Complete" || r.Status != 200 || !strings.Contains(r.DNSPosition, "delegated") || strings.Contains(r.Text(), "socks-secret") {
		t.Fatal(r)
	}
	select {
	case h := <-observed:
		if h != "remote-dns-fixture.test" {
			t.Fatal(h)
		}
	case <-time.After(time.Second):
		t.Fatal("SOCKS5 hostname not observed")
	}
}

func TestSOCKS5LocalDNSUsesNumericAddress(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != "localhost:80" {
			t.Errorf("Host was rewritten: %q", r.Host)
		}
		io.WriteString(w, "ok")
	}))
	defer target.Close()
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	observed := make(chan net.IP, 1)
	go func() {
		conn, err := l.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		conn.SetDeadline(time.Now().Add(3 * time.Second))
		read := func(n int) ([]byte, error) { b := make([]byte, n); _, e := io.ReadFull(conn, b); return b, e }
		h, e := read(2)
		if e != nil || h[0] != 5 {
			return
		}
		if _, e = read(int(h[1])); e != nil {
			return
		}
		if _, e = conn.Write([]byte{5, 0}); e != nil {
			return
		}
		h, e = read(4)
		if e != nil || h[0] != 5 || h[1] != 1 {
			return
		}
		n := 0
		switch h[3] {
		case 1:
			n = 4
		case 4:
			n = 16
		default:
			return
		}
		addr, e := read(n)
		if e != nil {
			return
		}
		if _, e = read(2); e != nil {
			return
		}
		observed <- net.IP(addr)
		upstream, e := net.DialTimeout("tcp", strings.TrimPrefix(target.URL, "http://"), time.Second)
		if e != nil {
			return
		}
		defer upstream.Close()
		if _, e = conn.Write([]byte{5, 0, 0, 1, 127, 0, 0, 1, 0, 0}); e != nil {
			return
		}
		done := make(chan struct{})
		go func() { io.Copy(upstream, conn); upstream.Close(); close(done) }()
		io.Copy(conn, upstream)
		conn.Close()
		<-done
	}()
	r := run(t, Engine{}, Config{Mode: HTTP, Target: "http://localhost:80", Proxy: "socks5://" + l.Addr().String(), LocalDNS: true})[0]
	if r.State != "Complete" || r.Status != 200 || !strings.Contains(r.Route, "local DNS") {
		t.Fatalf("%+v", r)
	}
	select {
	case addr := <-observed:
		if !addr.IsLoopback() {
			t.Fatal(addr)
		}
	case <-time.After(time.Second):
		t.Fatal("No numeric SOCKS address")
	}
	for _, sp := range r.Spans {
		if sp.Name == "Target DNS (local)" && sp.State == "OK" {
			return
		}
	}
	t.Fatal("missing explicit local DNS observation")
}
