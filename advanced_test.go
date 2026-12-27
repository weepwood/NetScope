package main

import (
	"context"
	"fmt"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"netscope/internal/protocol"
)

func collectAdvanced(t *testing.T, a *workspace) {
	t.Helper()
	until := time.Now().Add(4 * time.Second)
	for a.advanced.busy && time.Now().Before(until) {
		time.Sleep(5 * time.Millisecond)
		a.advanced.collect()
	}
	if a.advanced.busy {
		a.advanced.stop()
		t.Fatal("advanced job did not finish")
	}
}
func TestAdvancedHTTPValidationAndRun(t *testing.T) {
	a := &workspace{}
	tt := ui.NewTester(a.view, 1050, 720)
	if e := tt.Click("HTTP Trace"); e != nil {
		t.Fatal(e)
	}
	if a.page != 5 {
		t.Fatal(a.page)
	}
	f := a.advanced.form(5)
	f.target = "not-a-url"
	if e := tt.Click("Run observation"); e != nil {
		t.Fatal(e)
	}
	if a.advanced.busy || a.advanced.results[0].message == "" {
		t.Fatal(tt.Texts())
	}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "ok") }))
	defer s.Close()
	f.target = s.URL + "?secret=hidden"
	f.repeat = true
	if e := tt.Click("Run observation"); e != nil {
		t.Fatal(e)
	}
	collectAdvanced(t, a)
	v := &a.advanced.results[0]
	if len(v.reports) != 2 || v.reports[0].Status != 200 || !v.reports[1].Reused {
		t.Fatalf("%+v", v.reports)
	}
	for _, r := range v.reports {
		if strings.Contains(r.Text(), "secret") {
			t.Fatal("query leaked")
		}
	}
	tt.SetSize(1050, 720)
	if !tt.HasText("Connection waterfall") {
		t.Fatal(tt.Texts())
	}
}
func TestAdvancedCrossPageCancelAndMutualExclusion(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, "data: first\n\n")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer s.Close()
	a := &workspace{page: 8}
	a.advanced.form(8).target = s.URL
	tt := ui.NewTester(a.view, 1050, 720)
	if e := tt.Click("Run observation"); e != nil {
		t.Fatal(e)
	}
	defer a.advanced.stop()
	until := time.Now().Add(2 * time.Second)
	for len(a.advanced.results[3].live) == 0 && time.Now().Before(until) {
		time.Sleep(5 * time.Millisecond)
		a.advanced.collect()
	}
	if len(a.advanced.results[3].live) != 1 || !a.advanced.busy {
		t.Fatal("live event not delivered")
	}
	tt.SetSize(1050, 720)
	if !tt.HasText("Live stream metadata") {
		t.Fatal(tt.Texts())
	}
	if e := tt.Click("Connectivity"); e != nil {
		t.Fatal(e)
	}
	if a.page != 3 || !a.advanced.busy {
		t.Fatal(a.page)
	}
	// Disabled P1 control cannot launch another task.
	_ = tt.Click("Start probe")
	if a.tools.busy {
		t.Fatal("concurrent P1 job")
	}
	if e := tt.Click("Cancel protocol task"); e != nil {
		t.Fatal(e)
	}
	collectAdvanced(t, a)
	r := a.advanced.results[3].reports
	if len(r) != 1 || r[0].State != "Canceled" || len(r[0].Events) != 1 {
		t.Fatalf("%+v", r)
	}
}
func TestAdvancedProxyValidationAndCredentialClear(t *testing.T) {
	a := &workspace{page: 7}
	tt := ui.NewTester(a.view, 1050, 720)
	if e := tt.Click("Run observation"); e != nil {
		t.Fatal(e)
	}
	if a.advanced.busy || !tt.HasText("Enter a proxy endpoint") {
		t.Fatal(tt.Texts())
	}
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "ok") }))
	defer target.Close()
	p := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(407) }))
	defer p.Close()
	f := a.advanced.form(7)
	f.target = target.URL
	f.proxy = p.URL
	f.auth = true
	f.user = "alice"
	f.password = "not-for-report"
	if e := tt.Click("Run observation"); e != nil {
		t.Fatal(e)
	}
	if f.user != "" || f.password != "" {
		t.Fatal("sign-in retained in form")
	}
	collectAdvanced(t, a)
	r := a.advanced.results[2].reports
	if len(r) != 2 || r[0].Status != 200 || r[1].Status != 407 || strings.Contains(r[1].Text(), "not-for-report") {
		t.Fatalf("%+v", r)
	}
}
func fixtureReport(mode protocol.Mode) protocol.Report {
	return protocol.Report{Mode: mode, Target: "https://example.test", Route: "Direct", Request: 1, State: "Complete", Status: 200, HTTPVersion: "HTTP/2.0", Remote: "192.0.2.10:443", DNSPosition: "Local resolver (or IP literal); no proxy", Total: 210 * time.Millisecond, FirstByte: 160 * time.Millisecond, HasFirstByte: true, Headers: 164 * time.Millisecond, HasHeaders: true, HasBody: true, BodyTime: 46 * time.Millisecond, Bytes: 1200, BodyComplete: true, ContentType: "text/plain", Spans: []protocol.Span{
		{Name: "Acquire connection", Detail: "example.test:443 · New connection", State: "OK", Start: 2 * time.Millisecond, End: 132 * time.Millisecond},
		{Name: "Client DNS", Detail: "example.test · 2 addresses", State: "OK", Start: 4 * time.Millisecond, End: 24 * time.Millisecond},
		{Name: "TCP connect", Detail: "192.0.2.10:443", State: "OK", Start: 24 * time.Millisecond, End: 62 * time.Millisecond},
		{Name: "TLS handshake", State: "OK", Start: 62 * time.Millisecond, End: 132 * time.Millisecond},
		{Name: "Request written", State: "OK", Start: 134 * time.Millisecond, End: 134 * time.Millisecond},
		{Name: "First response byte", State: "OK", Start: 160 * time.Millisecond, End: 160 * time.Millisecond},
		{Name: "Response headers", State: "OK", Start: 164 * time.Millisecond, End: 164 * time.Millisecond},
		{Name: "Response body", Detail: "EOF reached", State: "OK", Start: 164 * time.Millisecond, End: 210 * time.Millisecond},
	}, TLS: &protocol.TLSInfo{Version: "TLS 1.3", Cipher: "TLS_AES_128_GCM_SHA256", ALPN: "h2", SNI: "example.test", Verified: true, Chain: []protocol.Certificate{{Subject: "CN=example.test", Issuer: "CN=Local fixture CA", Names: "example.test", NotBefore: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), NotAfter: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC), Fingerprint: strings.Repeat("ab", 32)}}}}
}
func captureAdvanced(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	dir := os.Getenv("NETSCOPE_CAPTURE")
	if dir == "" {
		return
	}
	f, e := os.Create(filepath.Join(dir, name+".png"))
	if e != nil {
		t.Fatal(e)
	}
	e = png.Encode(f, tt.Image())
	ce := f.Close()
	if e != nil {
		t.Fatal(e)
	}
	if ce != nil {
		t.Fatal(ce)
	}
}
func TestAdvancedRenderAllPagesAndResize(t *testing.T) {
	a := &workspace{}
	for page := 5; page <= 9; page++ {
		f := a.advanced.form(page)
		f.target = "https://example.test"
		r := fixtureReport(modeForPage(page))
		switch page {
		case 6:
			r.Status = 0
			r.HTTPVersion = ""
			r.HasHeaders = false
			r.HasFirstByte = false
			r.HasBody = false
			r.Spans = r.Spans[:4]
		case 7:
			f.proxy = "socks5://127.0.0.1:1080"
			proxy := r
			proxy.Route = f.proxy
			proxy.Total = 260 * time.Millisecond
			proxy.DNSPosition = "Client resolves proxy; target resolution delegated"
			a.advanced.results[2].reports = []protocol.Report{r, proxy}
			continue
		case 8:
			r.ContentType = "text/event-stream"
			r.Events = []protocol.Event{{Index: 1, Kind: "SSE event", At: 180 * time.Millisecond, Bytes: 8}, {Index: 2, Kind: "SSE event", At: 205 * time.Millisecond, Gap: 25 * time.Millisecond, Bytes: 12}}
		case 9:
			f.target = "wss://example.test"
			r.Status = 101
			r.HTTPVersion = "HTTP/1.1"
			r.Events = []protocol.Event{{Index: 1, Kind: "Text message", At: 180 * time.Millisecond, Bytes: 8}}
			r.SentBytes = 8
		}
		a.advanced.results[page-5].reports = []protocol.Report{r}
	}
	for page := 5; page <= 9; page++ {
		a.page = page
		tt := ui.NewTester(a.view, 1050, 720)
		if !tt.HasText("Connection waterfall") || !tt.HasText("Observations") {
			t.Fatalf("page %d: %q", page, tt.Texts())
		}
		captureAdvanced(t, tt, fmt.Sprintf("p2-page-%d-light", page))
		tt.SetDark(true)
		captureAdvanced(t, tt, fmt.Sprintf("p2-page-%d-dark", page))
		tt.SetSize(800, 560)
		if !tt.HasText("Observations") {
			t.Fatalf("narrow page %d: %q", page, tt.Texts())
		}
		if page == 5 || page == 7 {
			captureAdvanced(t, tt, fmt.Sprintf("p2-page-%d-narrow", page))
		}
	}
	a.page = 7
	tt := ui.NewTester(a.view, 1050, 720)
	if e := tt.Click("Inspect 2"); e != nil {
		t.Fatal(e)
	}
	if a.advanced.results[2].selected != 1 {
		t.Fatal("report selection")
	}
}
func TestAdvancedPreCanceledWorker(t *testing.T) {
	// No request may start after cancellation, even in compare mode.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var count int
	err := (protocol.Engine{}).Run(ctx, protocol.Config{Mode: protocol.HTTP, Target: "http://127.0.0.1:1", Proxy: "http://127.0.0.1:2", Compare: true}, func(protocol.Report) { count++ }, nil)
	if err != context.Canceled || count != 0 {
		t.Fatal(err, count)
	}
}
