package main

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"netscope/internal/diagnostic"
	"netscope/internal/journal"
)

func TestGuideLinksDoNotRunTasks(t *testing.T) {
	if got := stageLabels("http://[2001:db8::1]/"); got[0] != "Skipped for IPs" || got[2] != "Skipped for HTTP" {
		t.Fatal(got)
	}
	if got := stageLabels("example.test"); got[0] != "Name resolution" || got[2] != "Certificate check" {
		t.Fatal(got)
	}
	a := libraryWorkspace(t)
	a.target = "example.test"
	a.analysis.tab = 2
	tt := ui.NewTester(a.view, 1050, 720)
	captureAdvanced(t, tt, "p14-home-en")
	a.prefs.Language = 1
	tt.Frame()
	captureAdvanced(t, tt, "p14-home-zh")
	a.prefs.Language = 0
	tt.Frame()
	for _, tc := range []struct {
		label string
		page  int
	}{{"Saved targets", analysisPage}, {"Review history", 1}, {"Local data", 14}} {
		if err := tt.Click(tc.label); err != nil {
			t.Fatal(tc.label, err, tt.Texts())
		}
		waitDB(t, a)
		if a.page != tc.page || a.anyBusy() || a.report != nil || a.analysis.tab != 0 {
			t.Fatal("unexpected navigation", tc, a.page, a.analysis.tab)
		}
		a.revisit(false)
		tt.Frame()
	}
	a.prefs.Language = 1
	a.target = "http://192.0.2.20"
	tt.SetSize(800, 560)
	tt.SetDark(true)
	captureAdvanced(t, tt, "p14-home-small-zh")
	if !tt.HasText("IP 地址无需解析") || !tt.HasText("HTTP 无需握手") {
		t.Fatal(tt.Texts())
	}
}

func TestSummaryKeepsHTTPAndTransportSeparate(t *testing.T) {
	a := &workspace{}
	for _, tc := range []struct {
		code                  int
		state, want, fragment string
	}{
		{200, "OK", "Complete", "headers"}, {302, "OK", "Complete", "Redirects"},
		{401, "OK", "Partial", "401"}, {503, "OK", "Partial", "error response"},
		{0, "Timeout", "Timeout", "timed out"}, {0, "Canceled", "Canceled", "Canceled"},
		{0, "Failed", "Failed", "Stopped at"}, {0, "Skipped", "Incomplete", "No HTTP"},
	} {
		text, state := a.diagnosticSummary(diagnostic.Report{StatusCode: tc.code, Steps: []diagnostic.Step{{Name: "HTTP", State: tc.state}}})
		if state != tc.want || !strings.Contains(text, tc.fragment) {
			t.Fatal(tc, state, text)
		}
	}
	for input, want := range map[time.Duration]string{time.Nanosecond: "<1 µs", 427 * time.Microsecond: "427µs", 2 * time.Millisecond: "2.00 ms", time.Second: "1s"} {
		if got := measuredDuration(input); got != want {
			t.Fatal(input, got, want)
		}
	}
}

func TestChangedInputsAndCloseReport(t *testing.T) {
	a := libraryWorkspace(t)
	a.target = "example.test"
	a.report = &diagnostic.Report{Target: "https://example.test:443", Address: "[2001:db8:1111:2222:3333:4444:5555:6666]:443", Started: time.Date(2026, 12, 12, 9, 0, 0, 0, time.Local), Family: diagnostic.Auto, ConnectedFamily: diagnostic.IPv6, Total: 113 * time.Millisecond, StatusCode: 503, Steps: []diagnostic.Step{
		{Name: "DNS", State: "OK", Duration: 2 * time.Millisecond, Detail: "2001:db8::1"},
		{Name: "TCP", State: "OK", Duration: 20 * time.Millisecond, Detail: "[2001:db8::1]:443"},
		{Name: "TLS", State: "OK", Duration: 61 * time.Millisecond, Detail: "TLS 1.3"},
		{Name: "HTTP", State: "OK", Duration: 30 * time.Millisecond, Detail: "HTTP 503"},
	}}
	if _, err := a.library.store.Insert(t.Context(), []journal.Record{{Kind: "HTTP", Target: "example.test", State: "OK"}}); err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(a.view, 1050, 785)
	if !tt.HasText("Received") || !tt.HasText("HTTP 503 · Headers received, body not read.") {
		t.Fatal(tt.Texts())
	}
	if err := tt.Click("Target URL"); err != nil {
		t.Fatal(err)
	}
	tt.Type("/example")
	if !tt.HasText(earlierReport) {
		t.Fatal(tt.Texts())
	}
	a.prefs.Language = 1
	tt.SetDark(true)
	captureAdvanced(t, tt, "p14-response-zh")
	a.prefs.Language = 0
	tt.SetSize(800, 560)
	a.reportNote = ""
	a.applyPreset(journal.TargetPreset{Origin: "https://new.test", Family: 2}, 0)
	if a.reportNote != earlierReport || a.running {
		t.Fatal("reuse lost the report context")
	}
	tt.Frame()
	captureAdvanced(t, tt, "p14-response-small-en")
	if err := tt.Click("Close report"); err != nil {
		t.Fatal(err)
	}
	if a.report != nil || a.reportNote != "" || a.running {
		t.Fatal("close did not dismiss the report")
	}
	if count, err := a.library.store.Count(t.Context()); err != nil || count != 1 {
		t.Fatal("closing report deleted history", count, err)
	}
}

func TestHTTPErrorStateInHistoryAndReceipts(t *testing.T) {
	a := libraryWorkspace(t)
	a.navigate(1)
	a.running = true
	a.done = make(chan diagnostic.Report, 1)
	step := diagnostic.Step{Name: "HTTP", State: "OK"}
	a.done <- diagnostic.Report{Started: time.Now(), Target: "https://fixture.test:443", StatusCode: 503, Steps: []diagnostic.Step{step}}
	a.collect()
	waitDB(t, a)
	if a.lastTask.label != "Finished with warnings" {
		t.Fatal(a.lastTask)
	}
	refreshDB(t, a)
	tt := ui.NewTester(a.view, 1050, 720)
	if !tt.HasText("HTTP 503") || len(a.library.history.Records) != 1 || a.library.history.Records[0].State != "OK" {
		t.Fatal(tt.Texts())
	}
	if label, state := diagnosticStageState(step, 503); label != "Received" || state != "Partial" {
		t.Fatal(label, state)
	}
	if taskResult(nil, "Failed") != "Task stopped with an error" || taskResult(nil, "Timeout") != "Task timed out" {
		t.Fatal("misleading task receipt")
	}
}
