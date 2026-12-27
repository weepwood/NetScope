package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"netscope/internal/journal"
)

func TestToolMessagesAndReportsStayWithTheirPage(t *testing.T) {
	a := workspaceWithResults()
	s := &a.tools
	s.host, s.port, s.dnsHost = "fixture.test", "443", "fixture.test"
	s.message, s.dnsMessage, s.job = "Run completed", "Task canceled", 4
	a.navigate(3)
	tt := ui.NewTester(a.view, 800, 560)
	click := func(key string) {
		t.Helper()
		if err := tt.Click(key); err != nil {
			t.Fatal(err, tt.Texts())
		}
		tt.Frame()
	}
	if !tt.HasText("Run completed") || tt.HasText("Task canceled") {
		t.Fatal(tt.Texts())
	}
	click("Probe host")
	tt.Type("x")
	tt.Frame()
	if !s.probeEdited || s.dnsEdited || s.dnsMessage != "Task canceled" || !tt.HasText(earlierReport) || s.message != "" {
		t.Fatal(tt.Texts())
	}
	click("Jump to results")
	click("Close report")
	if s.samples != nil || s.query == "" || s.host == "fixture.test" || a.anyBusy() {
		t.Fatal("closing probe erased DNS or changed input")
	}
	a.navigate(4)
	tt.Frame()
	if !tt.HasText("Task canceled") || tt.HasText(earlierReport) {
		t.Fatal(tt.Texts())
	}
	click("Skip system DNS lookup")
	if !s.dnsEdited || s.dnsMessage != "" || !tt.HasText("EXPLICIT RESOLVER (required)") {
		t.Fatal(tt.Texts())
	}
	click("Run lookup")
	if a.anyBusy() || !tt.HasText("Enter at least one explicit DNS endpoint") || !tt.HasText(earlierReport) {
		t.Fatal("validation removed previous result", tt.Texts())
	}
	click("Jump to results")
	click("Close report")
	if s.query != "" || len(s.records) > 0 || !s.dnsExplicitOnly || a.anyBusy() {
		t.Fatal("close must not change input or start work")
	}
}

func TestToolEditsFromQuickNavigation(t *testing.T) {
	a := workspaceWithResults()
	target := safeTarget("https://another.test")
	for _, page := range []int{3, 4, 6} {
		a.setDirectTarget(target, page, 1)
	}
	if !a.tools.probeEdited || !a.tools.dnsEdited || !a.advanced.results[1].edited || a.anyBusy() ||
		a.tools.query != "fixture.test" || a.tools.config.Host != "fixture.test" {
		t.Fatal("input reuse changed a report or failed to mark it")
	}
}

func TestProtocolResultDraftAndClose(t *testing.T) {
	for page := 5; page <= 9; page++ {
		a := workspaceWithResults()
		a.navigate(page)
		a.prefs.Language = page % 2
		v := &a.advanced.results[page-5]
		v.message, v.invalid = "Enter a proxy endpoint", true
		initial := v.reports[0].Text()
		tt := ui.NewTester(a.view, 800, 560)
		click := func(name string) {
			t.Helper()
			if err := tt.Click(a.tr(name)); err != nil {
				t.Fatal(page, err, tt.Texts())
			}
			tt.Frame()
		}
		click("Protocol target")
		tt.Type("x")
		tt.Frame()
		if v.message != "" || v.invalid || !v.edited || !tt.HasText(a.tr(earlierReport)) || a.anyBusy() || v.reports[0].Text() != initial {
			t.Fatal(page, "edited draft and observation not separated", tt.Texts())
		}
		f := *a.advanced.form(page)
		click("Jump to results")
		warning, ok := tt.Find(a.tr(earlierReport))
		if !ok || warning.Y < 60 || warning.Y+warning.H > 525 {
			t.Fatal(page, warning, tt.Texts())
		}
		if page == 5 {
			captureAdvanced(t, tt, "p15-stale-http-zh")
		}
		click("Close report")
		if len(v.reports) != 0 || v.edited || a.readers[page].available || a.readers[page].scroll.Y > 1 || *a.advanced.form(page) != f || a.report == nil || a.anyBusy() {
			t.Fatal(page, "closing must affect only the displayed report", tt.Texts())
		}
	}
}

func TestProtocolGuideAndProgrammaticEdits(t *testing.T) {
	for page, title := range map[int]string{5: "HTTP exchange", 6: "Handshake and certificate", 7: "Proxy address required", 8: "Enter a target to begin", 9: "Enter a target to begin"} {
		a := &workspace{page: page}
		tt := ui.NewTester(a.view, 800, 560)
		if !tt.HasText(title) || tt.HasText("Ready to observe") || a.anyBusy() {
			t.Fatal(page, tt.Texts())
		}
		if page == 7 {
			if err := tt.Click("Run observation"); err != nil || !tt.HasText("Check your input") || !tt.HasText("Enter a proxy endpoint") {
				t.Fatal(err, tt.Texts())
			}
			captureAdvanced(t, tt, "p15-proxy-validation-en")
		}
	}
	a := workspaceWithResults()
	a.applyPreset(journal.TargetPreset{Origin: "https://another.test"}, 5)
	if !a.advanced.results[0].edited || a.advanced.results[1].edited || a.anyBusy() {
		t.Fatal("preset changed the wrong report")
	}
	prev := a.prefs
	a.prefs.Deadline = 2
	a.applyPreferenceChanges(&prev)
	if !a.advanced.results[1].edited {
		t.Fatal("settings silently changed the deadline under an existing result")
	}
}

func TestComparisonRequiresProxyAcrossForms(t *testing.T) {
	for _, page := range []int{5, 8, 9} {
		a := &workspace{page: page}
		f := a.advanced.form(page)
		f.target = "https://input.test"
		tt := ui.NewTester(a.view, 800, 560)
		if !tt.HasText("PROXY (optional)") {
			t.Fatal(page, tt.Texts())
		}
		if err := tt.Click("Compare direct + proxy"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if !tt.HasText("PROXY (required)") || !tt.HasText("Proxy address required") || a.anyBusy() {
			t.Fatal(page, tt.Texts())
		}
		if err := tt.Click("Compare direct + proxy"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if !tt.HasText("PROXY (optional)") || tt.HasText("Proxy address required") {
			t.Fatal(page, tt.Texts())
		}
	}
}
