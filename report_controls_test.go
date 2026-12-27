package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"netscope/internal/journal"
)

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
