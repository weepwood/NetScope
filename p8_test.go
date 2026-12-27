package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"netscope/internal/journal"
	"netscope/internal/protocol"
)

func TestEvidenceHostAssociation(t *testing.T) {
	cases := []struct{ k, v, want string }{
		{"TCP", "Example.Test port 443", "example.test"}, {"DNS", "EXAMPLE.test.", "example.test"},
		{"HTTP", "https://example.test:8443", "example.test"}, {"WebSocket", "wss://example.test", "example.test"},
		{"Monitor TCP", "[::1]:443", "::1"}, {"ICMP", "::1", "::1"}, {"IP Inspector", "https://example.test", ""},
		{"HTTP", "https://evil.test/?example.test", "evil.test"}, {"HTTP", "https://user:pass@example.test", ""},
	}
	for _, c := range cases {
		if got := recordHost(c.k, c.v); got != c.want {
			t.Fatalf("%+v got %q", c, got)
		}
	}
	rows := []journal.Record{{ID: 1, Kind: "DNS", Target: "example.test"}, {ID: 2, Kind: "HTTP", Target: "https://notexample.test"}, {ID: 3, Kind: "TCP", Target: "example.test port 443"}, {ID: 4, Kind: "HTTP", Target: "https://evil.test/?example.test"}}
	index := evidenceIndex{byHost: make(map[hostAndKind][]int64)}
	add := index.visitor()
	for _, r := range rows {
		add(r.ID, r.Kind, r.Target)
	}
	got := index.byHost[hostAndKind{host: recordHost("", "EXAMPLE.TEST.")}]
	if len(got) != 2 || got[0] != 1 || got[1] != 3 {
		t.Fatal(got)
	}
}
func TestEvidenceComparisonGuards(t *testing.T) {
	a := journal.Record{ID: 1, Kind: "TCP", Target: "fixture.test port 443", Route: "IPv4", State: "OK", LatencyMS: journal.MS(time.Millisecond)}
	b := a
	b.ID = 2
	if !comparableRecords(a, b) {
		t.Fatal("same metric rejected")
	}
	for _, f := range []func(*journal.Record){func(r *journal.Record) { r.ID = 1 }, func(r *journal.Record) { r.Route = "IPv6" }, func(r *journal.Record) { r.State = "Failed" }, func(r *journal.Record) { r.Target = "other.test port 443" }, func(r *journal.Record) { r.LatencyMS = nil }} {
		x := b
		f(&x)
		if comparableRecords(a, x) {
			t.Fatal(x)
		}
	}
	a.Kind = "DNS"
	b.Kind = "DNS"
	if comparableRecords(a, b) {
		t.Fatal("unknown DNS type treated as comparable")
	}
}
func TestEvidencePresetsAndRelatedUI(t *testing.T) {
	a := libraryWorkspace(t)
	a.page = analysisPage
	a.analysis.name = "Loopback"
	a.analysis.origin = "http://127.0.0.1:8080"
	a.analysis.family = 1
	a.analysis.deadline = 2
	tt := ui.NewTester(a.view, 1050, 850)
	waitDB(t, a)
	tt = ui.NewTester(a.view, 1050, 850)
	if e := tt.Click("Save target"); e != nil {
		t.Fatal(e)
	}
	waitDB(t, a)
	tt = ui.NewTester(a.view, 1050, 850)
	if len(a.analysis.presets) != 1 || !tt.HasText("Loopback") {
		t.Fatal(tt.Texts())
	}
	captureAdvanced(t, tt, "p8-targets")
	p := a.analysis.presets[0]
	a.applyPreset(p, 5)
	if a.page != 5 || a.advanced.form(5).target != p.Origin || a.advanced.form(5).deadline != 2 || a.anyBusy() {
		t.Fatal(a.page, a.advanced.form(5))
	}
	if e := a.library.save([]journal.Record{
		{Kind: "TCP", Target: "127.0.0.1 port 8080", Route: "IPv4", State: "OK", LatencyMS: journal.MS(10 * time.Millisecond), Attempts: 1, Success: 1},
		{Kind: "TCP", Target: "127.0.0.1 port 8080", Route: "IPv4", State: "OK", LatencyMS: journal.MS(20 * time.Millisecond), Attempts: 1, Success: 1},
		{Kind: "DNS", Target: "other.test", State: "OK", Attempts: 1, Success: 1},
	}); e != nil {
		t.Fatal(e)
	}
	waitDB(t, a)
	a.openAnalysis("HTTP", p.Origin)
	tt = ui.NewTester(a.view, 1050, 850)
	waitDB(t, a)
	tt = ui.NewTester(a.view, 1050, 850)
	if !tt.HasText("2 matches · 3 saved observations") {
		t.Fatal(tt.Texts())
	}
	captureAdvanced(t, tt, "p8-related")
	rows := a.analysis.records[:a.analysis.visible]
	a.analysis.baseline = rows[1].ID
	a.analysis.candidate = rows[0].ID
	a.analysis.tab = 2
	tt.SetSize(1050, 850)
	if !tt.HasText("Observed duration difference B − A: +10.00 ms") {
		t.Fatal(tt.Texts())
	}
	captureAdvanced(t, tt, "p8-comparison")
	a.navigate(1)
	if e := a.library.store.Clear(context.Background()); e != nil {
		t.Fatal(e)
	}
	a.analysis.loaded = false
	a.navigate(analysisPage)
	tt = ui.NewTester(a.view, 1050, 850)
	waitDB(t, a)
	tt = ui.NewTester(a.view, 1050, 850)
	if a.analysis.baseline != 0 || a.analysis.candidate != 0 || len(a.analysis.records) != 0 {
		t.Fatal(a.analysis)
	}
}
func TestEventCadenceAndPairing(t *testing.T) {
	es := []protocol.Event{{Index: 1, At: 100 * time.Millisecond, Bytes: 2}, {Index: 2, At: 2100 * time.Millisecond, Bytes: 3}, {Index: 3, At: 2105 * time.Millisecond, Bytes: 5}}
	m := summarizeEvents(es, 3*time.Second, time.Second)
	if m.Count != 3 || m.Gaps != 2 || m.Long != 1 || m.Burst != 1 || m.Bytes != 10 || m.Max != 2*time.Second || m.Median != 1002500*time.Microsecond || m.Tail != 895*time.Millisecond {
		t.Fatal(m)
	}
	x := protocol.Report{Mode: protocol.HTTP, Target: "https://fixture.test", Route: "Direct", Request: 1}
	y := x
	y.Route = "http://localhost:8080"
	z := y
	z.Request = 2
	if got, ok := pairReports([]protocol.Report{y, z}, x, true); !ok || got.Request != 1 {
		t.Fatal(got, ok)
	}
	if _, ok := pairReports([]protocol.Report{y, y}, x, true); ok {
		t.Fatal("ambiguous pair")
	}
	if _, ok := pairReports([]protocol.Report{z}, x, true); ok {
		t.Fatal("mismatched request")
	}
	if v := spanEvidence(protocol.Report{Spans: []protocol.Span{{Name: "TLS handshake", State: "OK", End: time.Second}, {Name: "TLS handshake", State: "OK", End: time.Second}}}, "TLS handshake"); v.valid {
		t.Fatal("ambiguous TLS duration")
	}
}
func TestPreviousRunPrivacyAndStreamUI(t *testing.T) {
	a := libraryWorkspace(t)
	a.prefs = journal.DefaultPreferences()
	a.prefs.Language = 0
	a.applyPreferences()
	a.page = 8
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, "data: secret\n\n")
		w.(http.Flusher).Flush()
		time.Sleep(50 * time.Millisecond)
		io.WriteString(w, "data: y\n\n")
	}))
	defer server.Close()
	a.advanced.form(8).target = server.URL
	for i := 0; i < 2; i++ {
		a.advanced.start(8)
		deadline := time.Now().Add(3 * time.Second)
		for a.advanced.busy && time.Now().Before(deadline) {
			a.advanced.collect()
			time.Sleep(5 * time.Millisecond)
		}
		if a.advanced.busy {
			t.Fatal("run did not finish")
		}
	}
	v := &a.advanced.results[3]
	if len(v.previous) != 1 || len(v.reports) != 1 || len(v.reports[0].Events) != 2 || v.reports[0].Reads.Count < 2 {
		t.Fatal(v)
	}
	tt := ui.NewTester(a.view, 1050, 1100)
	if !tt.HasText("Event cadence") || !tt.HasText("Application body reads") {
		t.Fatal(tt.Texts())
	}
	captureAdvanced(t, tt, "p8-stream")
	v.eventMetric = 1
	tt.SetSize(1050, 1100)
	captureAdvanced(t, tt, "p8-stream-gap")
	if e := tt.Click("Compare evidence"); e != nil {
		t.Fatal(e)
	}
	if !tt.HasText("Previous run / current run") {
		t.Fatal(tt.Texts())
	}
	captureAdvanced(t, tt, "p8-previous-run")
	a.prefs.SaveHistory = false
	a.applyPreferences()
	if len(v.previous) != 0 || a.advanced.keepPrevious {
		t.Fatal("history off retains previous")
	}
}
func TestP8ProxyEvidenceUI(t *testing.T) {
	a := libraryWorkspace(t)
	a.page = 7
	v := &a.advanced.results[2]
	r := protocol.Report{Mode: protocol.HTTP, Target: "https://fixture.test", Route: "Direct", Request: 1, State: "Complete", Total: 30 * time.Millisecond, HasFirstByte: true, FirstByte: 10 * time.Millisecond, HasHeaders: true, Headers: 11 * time.Millisecond, Status: 200, HTTPVersion: "HTTP/2.0"}
	p := r
	p.Route = "http://localhost:8080"
	p.Total = 60 * time.Millisecond
	p.FirstByte = 25 * time.Millisecond
	p.ProxyCONNECT = 200
	v.reports = []protocol.Report{r, p}
	tt := ui.NewTester(a.view, 1050, 1100)
	if e := tt.Click("Compare evidence"); e != nil {
		t.Fatal(e)
	}
	if !tt.HasText("Direct / proxy evidence") || !tt.HasText("+15.00 ms") {
		t.Fatal(tt.Texts())
	}
	captureAdvanced(t, tt, "p8-proxy")
}
func TestP8NativeMatrix(t *testing.T) {
	a := libraryWorkspace(t)
	a.prefs = journal.DefaultPreferences()
	a.applyPreferences()
	for lang := 0; lang <= 1; lang++ {
		a.prefs.Language = lang
		a.settings.initialized = false
		for page, p := range pages {
			a.navigate(page)
			tt := ui.NewTester(a.view, 1050, 720)
			for _, dark := range []bool{false, true} {
				tt.SetDark(dark)
				tt.SetSize(1050, 720)
				tt.Advance(250 * time.Millisecond)
				if !tt.HasText(a.tr(p.title)) {
					t.Fatalf("page %d lang %d dark %t", page, lang, dark)
				}
				if lang == 1 {
					captureAdvanced(t, tt, fmt.Sprintf("p8-page-%02d-dark-%t", page, dark))
				}
				tt.SetSize(800, 560)
				if !tt.HasText(a.tr(p.title)) {
					t.Fatalf("narrow %d %d %t", page, lang, dark)
				}
			}
		}
	}
	a.page = analysisPage
	a.analysis.tab = 1
	a.analysis.host = "fixture.test"
	tt := ui.NewTester(a.view, 800, 560)
	tt.SetDark(true)
	if !tt.HasText("关联证据") || strings.TrimSpace(a.tr("Evidence workspace")) != "证据工作台" {
		t.Fatal(tt.Texts())
	}
	captureAdvanced(t, tt, "p8-analysis-narrow")
}
