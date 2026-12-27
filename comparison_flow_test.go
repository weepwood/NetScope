package main

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"netscope/internal/journal"
)

func TestCompareFromHistoryAndLocateAcrossPages(t *testing.T) {
	a := libraryWorkspace(t)
	in := make([]journal.Record, 25)
	for i := range in {
		in[i] = journal.Record{Kind: "Diagnostics", Route: "Auto", Target: "https://sample.test", State: "OK", HTTPStatus: 200, LatencyMS: journal.MS(time.Duration(10+i) * time.Millisecond), Attempts: 1, Success: 1}
	}
	rows, err := a.library.store.Insert(t.Context(), in)
	if err != nil {
		t.Fatal(err)
	}
	a.navigate(1)
	refreshDB(t, a)
	tt := ui.NewTester(a.view, 1050, 800)
	click := func(key string) {
		t.Helper()
		if err := tt.Click(key); err != nil {
			t.Fatal(key, err, tt.Texts())
		}
		waitDB(t, a)
		tt.Frame()
		tt.Frame()
	}
	click("Details")
	click("Set as A")
	s := &a.analysis
	if s.baseline != rows[24].ID || s.tab != 1 || s.candidate != 0 || s.kind != "Diagnostics" || s.selected != s.baseline {
		t.Fatal(s.baseline, s.candidate, tt.Texts())
	}
	if s.previousBaseline(rows[24]) != 0 || s.previousBaseline(journal.Record{Kind: "Diagnostics", Target: "https://other.test", ID: 200}) != 0 {
		t.Fatal("compared the same record or different hosts")
	}
	a.revisit(false)
	a.library.selectedRecord = rows[0].ID
	a.library.scroll.Y = 1e5
	tt.Frame()
	tt.Frame()
	click("Compare with A")
	if s.tab != 2 || s.candidate != rows[0].ID || s.offset != 20 || !tt.HasText("Observed duration difference B − A: -24.00 ms") {
		t.Fatal(s.tab, s.candidate, s.offset, tt.Texts())
	}
	click("Swap A/B")
	if s.candidate != rows[24].ID || !tt.HasText("Observed duration difference B − A: +24.00 ms") {
		t.Fatal(tt.Texts())
	}
	tt.SetSize(800, 560)
	tt.Frame()
	captureAdvanced(t, tt, "p15-comparison")
	captureChinese(t, a, tt, "comparison", "Swap A/B")
	click("Locate B")
	if s.tab != 1 || s.offset != 0 || s.selected != rows[24].ID || s.baseline != rows[0].ID {
		t.Fatal("missed candidate", s.tab, s.offset, s.selected)
	}
	click("A/B comparison")
	click("Locate A")
	if s.tab != 1 || s.offset != 20 || s.selected != rows[0].ID || s.candidate != rows[24].ID {
		t.Fatal("missed baseline", s.tab, s.offset, s.selected)
	}
	click("A/B comparison")
	click("Clear selection")
	if s.baseline != 0 || s.candidate != 0 || len(s.records) != s.visible || !tt.HasText("Not selected") {
		t.Fatal("hidden selection retained", tt.Texts())
	}
	click("Choose observations")
	if s.tab != 1 || a.anyBusy() {
		t.Fatal(s.tab)
	}
}

func TestComparisonExplainsUnmatchedDurations(t *testing.T) {
	v := journal.Record{ID: 1, Kind: "TCP", Target: "sample.test", Route: "Direct", State: "OK", LatencyMS: journal.MS(50 * time.Millisecond)}
	for _, test := range []struct {
		edit func(*journal.Record)
		want string
	}{
		{func(r *journal.Record) { r.ID = 1 }, "different saved observations"},
		{func(r *journal.Record) { r.Kind = "DNS" }, "different operations"},
		{func(r *journal.Record) { r.Route = "Other" }, "monitor must match"},
		{func(r *journal.Record) { r.LatencyMS = nil }, "measured duration"},
	} {
		b := v
		b.ID = 2
		test.edit(&b)
		reason := comparisonLimit(v, b)
		if !strings.Contains(reason, test.want) || !strings.Contains(historyComparisonText(v, b), reason) || zh[reason] == "" {
			t.Fatal(reason)
		}
	}
}
