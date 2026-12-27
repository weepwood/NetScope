package main

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"netscope/internal/journal"
)

func TestRelatedEvidenceIncludesOlderObservations(t *testing.T) {
	a := libraryWorkspace(t)
	base := time.Now().Truncate(time.Hour).Add(-time.Hour)
	store := a.library.store
	for i := 0; i < 11; i++ {
		batch := make([]journal.Record, 100)
		for j := range batch {
			target := "https://new.test"
			if i == 0 && j < 24 {
				target = "https://older.test"
			}
			batch[j] = journal.Record{
				At:   base.Add(time.Duration(i*100+j) * time.Second),
				Kind: "HTTP", Target: target, Route: "Direct", State: "OK", HTTPStatus: 200,
				LatencyMS: journal.MS(time.Duration(j+10) * time.Millisecond), Attempts: 1, Success: 1,
			}
		}
		if _, err := store.Insert(t.Context(), batch); err != nil {
			t.Fatal(err)
		}
	}
	a.openAnalysis("HTTP", "https://OLDER.test:443")
	tt := ui.NewTester(a.view, 1050, 720)
	waitDB(t, a)
	tt.SetSize(1050, 720)
	s := &a.analysis
	if s.matched != 24 || s.visible != evidencePageSize || len(s.records) != s.visible || !tt.HasText("HTTP · https://older.test") || !tt.HasText("24 matches · 1100 saved observations") {
		t.Fatal("analysis could not find an exact hostname outside the last 1,000 observations", tt.Texts())
	}
	if len(s.recent) != 1 || s.recent[0] != "https://new.test" {
		t.Fatal("recent origins must remain limited to the latest 1,000", s.recent)
	}
	if err := tt.Click("A"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Older"); err != nil {
		t.Fatal(err)
	}
	waitDB(t, a)
	tt.SetSize(1050, 720)
	if s.baseline != 24 || s.offset != 20 || s.visible != 4 || len(s.records) != 5 || s.records[4].ID != 24 || !tt.HasText("21–24 / 24") {
		t.Fatal(s.records, tt.Texts())
	}
	if err := tt.Click("B"); err != nil {
		t.Fatal(err)
	}
	s.tab = 2
	tt.SetSize(1050, 720)
	if s.candidate != 4 || !tt.HasText("No comparable duration delta for these observations.") {
		t.Fatal("comparison of unrelated measurements", tt.Texts())
	}
	// A kind filter may hide both rows. It must preserve explicit pins.
	s.tab, s.kind, s.offset = 1, "DNS", 0
	a.loadEvidencePage()
	waitDB(t, a)
	if s.visible != 0 || len(s.records) != 2 || s.baseline != 24 || s.candidate != 4 {
		t.Fatal(s.records)
	}
	a.navigate(1)
	a.prefs.Language = 1
	a.openAnalysisAt("HTTP", "https://older.test", 4)
	waitDB(t, a)
	tt = ui.NewTester(a.view, 1050, 765)
	if s.offset != 20 || s.selected != 4 || s.baseline != 0 || s.candidate != 0 || s.visible != 4 || !tt.HasText("匹配 24 条 · 共保存 1100 条观测") {
		t.Fatal(tt.Texts())
	}
	captureAdvanced(t, tt, "evidence-page-zh")
	tt.SetSize(800, 560)
	tt.SetDark(true)
	captureAdvanced(t, tt, "evidence-page-narrow-zh")
	if err := store.Clear(t.Context()); err != nil {
		t.Fatal(err)
	}
	a.openAnalysisAt("HTTP", "https://older.test", 4)
	waitDB(t, a)
	if s.index == nil || s.index.total != 0 || s.selected != 0 || s.offset != 0 || s.matched != 0 || s.notice != "The original observation is no longer available." {
		t.Fatal("stale selection after clear", s.notice)
	}
}

func TestEvidenceUsesLatestRequestAfterNavigationOrEdit(t *testing.T) {
	a := libraryWorkspace(t)
	_, err := a.library.store.Insert(t.Context(), []journal.Record{
		{Kind: "DNS", Target: "first.test", State: "OK"},
		{Kind: "TCP", Target: "second.test port 443", State: "OK"},
		{Kind: "HTTP", Target: "https://second.test", State: "OK"},
	})
	if err != nil {
		t.Fatal(err)
	}
	a.openAnalysis("DNS", "first.test")
	// The first callback is still pending. Intermediate inputs should not
	// each queue a full index read.
	for range 100 {
		a.openAnalysis("HTTP", "https://second.test")
	}
	s := &a.analysis
	s.kind = "TCP"
	a.loadEvidencePage()
	if n := a.library.db.Pending(); n != 1 {
		t.Fatalf("queued %d reads for one edit burst", n)
	}
	waitDB(t, a)
	if s.loading || s.matched != 1 || len(s.records) != 1 || s.records[0].ID != 2 {
		t.Fatal(s.records, s.notice)
	}
	a.refreshAnalysis()
	a.navigate(1)
	a.openAnalysisAt("DNS", "first.test", 1)
	waitDB(t, a)
	if s.loading || !s.loaded || s.selected != 1 || s.matched != 1 || len(s.records) != 1 || s.records[0].ID != 1 {
		t.Fatal(s.records, s.notice)
	}
}

func TestEvidenceRefreshesWhenIdentityChanges(t *testing.T) {
	a := libraryWorkspace(t)
	_, err := a.library.store.Insert(t.Context(), []journal.Record{
		{Kind: "DNS", Target: "first.test", State: "OK"},
		{Kind: "HTTP", Target: "https://second.test", State: "OK"},
	})
	if err != nil {
		t.Fatal(err)
	}
	a.openAnalysis("DNS", "first.test")
	waitDB(t, a)
	s := &a.analysis
	// Model a prior snapshot in which the same ID belonged to first.test.
	s.index.byHost[hostAndKind{host: "first.test"}] = []int64{2}
	s.baseline = 2
	a.loadEvidencePage()
	waitDB(t, a)
	if s.baseline != 0 || s.visible != 1 || len(s.records) != 1 || s.records[0].ID != 1 {
		t.Fatal("unrelated evidence remained after refresh", s.records, s.baseline)
	}
}

func TestEvidenceJumpsToHistoryRowAndAllowsScrollingAway(t *testing.T) {
	a := libraryWorkspace(t)
	rows := make([]journal.Record, 40)
	for i := range rows {
		rows[i] = journal.Record{Kind: "DNS", Target: "fixture.test", Route: "Direct", State: "OK", Note: "Observation summary"}
	}
	if _, err := a.library.store.Insert(t.Context(), rows); err != nil {
		t.Fatal(err)
	}
	a.navigate(1)
	refreshDB(t, a)
	tt := ui.NewTester(a.view, 1050, 720)
	for _, button := range []string{"Details", "Related evidence"} {
		if err := tt.Click(button); err != nil {
			t.Fatal(err)
		}
	}
	waitDB(t, a)
	tt.SetSize(1050, 720)
	s := &a.analysis
	if a.page != analysisPage || s.matched != 40 || s.selected != 40 || !tt.HasText("Observation summary") {
		t.Fatal(s.selected, tt.Texts())
	}
	a.openAnalysisAt("DNS", "fixture.test", 1)
	waitDB(t, a)
	tt.SetSize(800, 560)
	tt.Advance(50 * time.Millisecond)
	if s.selected != 1 || s.offset != 20 || s.scroll.Y < 100 || !tt.HasText("Top") {
		t.Fatal("the original row did not come into view", s.scroll.Y, tt.Texts())
	}
	captureAdvanced(t, tt, "evidence-anchor-narrow-en")
	if err := tt.Click("Top"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(50 * time.Millisecond)
	if s.scroll.Y != 0 || s.reveal != 0 || s.selected != 1 {
		t.Fatal("scroll was forced back to the expanded row", s.scroll.Y)
	}
}

func BenchmarkEvidence10000(b *testing.B) {
	store, err := journal.Open(b.TempDir())
	if err != nil {
		b.Fatal(err)
	}
	defer store.Close()
	rows := make([]journal.Record, 100)
	for i := range rows {
		rows[i] = journal.Record{Kind: "HTTP", Target: "https://fixture.test", Route: "Direct", State: "OK", Note: "Observation summary"}
	}
	for n := 0; n < journal.MaxRecords; n += len(rows) {
		if _, err := store.Insert(b.Context(), rows); err != nil {
			b.Fatal(err)
		}
	}
	q := evidenceRequest{key: hostAndKind{host: "fixture.test"}, offset: 5000, baseline: 1, candidate: journal.MaxRecords}
	index, err := indexEvidence(b.Context(), store)
	if err != nil {
		b.Fatal(err)
	}
	for _, mode := range []string{"index_and_page", "page"} {
		b.Run(mode, func(b *testing.B) {
			i := index
			if mode == "index_and_page" {
				i = nil
			}
			b.ReportAllocs()
			for b.Loop() {
				v, err := readEvidencePage(b.Context(), store, i, q)
				if err != nil || v.total != journal.MaxRecords || len(v.records) != evidencePageSize+2 {
					b.Fatal(v.total, len(v.records), err)
				}
			}
		})
	}
}
