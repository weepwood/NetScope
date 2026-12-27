package main

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"netscope/internal/journal"
	"netscope/internal/network"
	"netscope/internal/probe"
)

func TestStorageWorkerExclusion(t *testing.T) {
	a := libraryWorkspace(t)
	started := make(chan struct{})
	release := make(chan struct{})
	if !a.startStorage("backup", func(ctx context.Context, _ *journal.Store) storageResult {
		close(started)
		select {
		case <-release:
			return storageResult{err: fmt.Errorf("fixture")}
		case <-ctx.Done():
			return storageResult{err: ctx.Err()}
		}
	}) {
		t.Fatal("storage not started")
	}
	defer func() { close(release); waitStorage(t, a) }()
	<-started
	if !a.anyBusy() || !a.storageBusy() {
		t.Fatal("missing exclusion")
	}
	a.target = "http://127.0.0.1:1"
	a.start()
	if a.running {
		t.Fatal("manual task entered during storage")
	}
	if a.startStorage("export", func(context.Context, *journal.Store) storageResult { return storageResult{} }) {
		t.Fatal("second storage job")
	}
	tt := ui.NewTester(a.view, 1050, 720)
	if !tt.HasText("Storage operation running") {
		t.Fatal(tt.Texts())
	}
	a.navigate(1)
	tt.SetSize(1050, 720)
	if !tt.HasText("0 saved observations") {
		t.Fatal(tt.Texts())
	}
}
func TestRestoreConfirmationBoundToSelection(t *testing.T) {
	a := libraryWorkspace(t)
	a.page = 14
	a.settings.confirm = true
	a.settings.confirmName = "netscope-original.json"
	a.settings.selected = "netscope-replaced.json"
	a.restoreSelected()
	if a.storageBusy() || a.settings.confirm {
		t.Fatal("stale confirmation accepted")
	}
	a.settings.confirm = true
	a.settings.confirmName = "fixture"
	a.library.confirmClear = true
	a.editor = &definitionEditor{open: true, remove: true, task: journal.Task{ID: 2}}
	a.library.confirmRetention = 7
	a.network.authorized = true
	a.navigate(1)
	if a.settings.confirm || a.library.confirmClear || a.editor != nil || a.library.confirmRetention != 0 || a.network.authorized {
		t.Fatal("navigation kept stale consent")
	}
}
func TestHistoryRefreshFailureBackoff(t *testing.T) {
	a := libraryWorkspace(t)
	a.page = 1
	waitDB(t, a)
	if e := a.library.store.Close(); e != nil {
		t.Fatal(e)
	}
	a.library.dirty = true
	now := time.Now()
	if !a.service(now) {
		t.Fatal("refresh not scheduled")
	}
	waitDB(t, a)
	if a.library.problem == "" || !a.library.nextRefresh.After(now) {
		t.Fatal("missing failure/backoff")
	}
	retry := a.library.nextRefresh
	if a.service(now.Add(100*time.Millisecond)) || a.library.nextRefresh != retry {
		t.Fatal("unexpected retry")
	}
}
func TestCanceledDNSHistory(t *testing.T) {
	a := libraryWorkspace(t)
	a.tools.job = 4
	a.tools.query = "fixture.test"
	a.library.recordTools(&a.tools, context.Canceled)
	waitDB(t, a)
	rows, e := a.library.store.Query(context.Background(), journal.Filter{Kind: "DNS"})
	if e != nil || len(rows) != 1 || rows[0].State != "Canceled" || rows[0].Attempts != 0 {
		t.Fatal(rows, e)
	}
}
func TestChartInspectorAndShortcuts(t *testing.T) {
	a := libraryWorkspace(t)
	a.page = 3
	a.tools.config = probe.Config{Host: "fixture.test", Kind: probe.TCP, Count: 5}
	a.tools.samples = []probe.Sample{
		{Index: 1, Family: probe.V4, Status: probe.OK, RTTValid: true, RTT: 15 * time.Millisecond},
		{Index: 2, Family: probe.V4, Status: probe.Timeout},
		{Index: 3, Family: probe.V4, Status: probe.OK, RTTValid: true, RTT: 35 * time.Millisecond},
	}
	tt := ui.NewTester(a.view, 1050, 850)
	if !tt.HasText("Sample inspector") {
		t.Fatal(tt.Texts())
	}
	if e := tt.Click("Next sample"); e != nil {
		t.Fatal(e)
	}
	if a.tools.selectedSample != 1 || !tt.HasText("2 / 3") {
		t.Fatal(a.tools.selectedSample, tt.Texts())
	}
	captureAdvanced(t, tt, "p6-probe-inspector")
	tt.Key(0, ui.KeyF6)
	if a.page != 1 {
		t.Fatal("F6", a.page)
	}
	tt.Key(0, ui.KeyF7)
	if a.page != 10 {
		t.Fatal("F7", a.page)
	}
	tt.Key(0, ui.KeyF8)
	if a.page != 14 {
		t.Fatal("F8", a.page)
	}
}
func TestSpeedInspector(t *testing.T) {
	a := libraryWorkspace(t)
	a.page = 12
	s := &a.network
	s.labels = []string{"Direct · IPv4"}
	s.points = map[string][]network.Point{s.labels[0]: {
		{At: time.Second, Bytes: 1000, Mbps: 0.008}, {At: 2 * time.Second, Bytes: 3000, Mbps: 0.016},
	}}
	tt := ui.NewTester(a.view, 1050, 900)
	if !tt.HasText("1.000 s · 0.01 Mbps · 1000 cumulative bytes") {
		t.Fatal(tt.Texts())
	}
	if e := tt.Click("Next sample"); e != nil {
		t.Fatal(e)
	}
	if s.speedIndex != 1 || !tt.HasText("2.000 s · 0.02 Mbps · 3000 cumulative bytes") {
		t.Fatal(tt.Texts())
	}
	captureAdvanced(t, tt, "p6-speed-inspector")
}

// Repeat an interaction in the other language without persisting any
// preference or changing whether an existing settings draft is dirty.
func captureChinese(t *testing.T, a *workspace, tt *ui.Tester, name, label string) {
	t.Helper()
	lang, draft := a.prefs.Language, a.settings.draft.Language
	defer func() {
		a.prefs.Language, a.settings.draft.Language = lang, draft
		tt.SetLocale(a.languageTag())
	}()
	a.prefs.Language = 1
	if draft == lang {
		a.settings.draft.Language = 1
	}
	tt.SetLocale(a.languageTag())
	if translated := a.tr(label); translated == label || !tt.HasText(translated) {
		t.Fatal(name, label, tt.Texts())
	}
	captureAdvanced(t, tt, "p15-"+name+"-zh")
}

func TestP6PageMatrix(t *testing.T) {
	a := libraryWorkspace(t)
	for lang := 0; lang <= 1; lang++ {
		a.prefs = journal.DefaultPreferences()
		a.prefs.Language = lang
		a.settings.initialized = false
		a.applyPreferences()
		for page, p := range pages {
			a.navigate(page)
			tt := ui.NewTester(a.view, 1050, 720)
			tt.SetLocale(a.languageTag())
			waitDB(t, a)
			tt.Frame()
			for _, dark := range []bool{false, true} {
				tt.SetDark(dark)
				tt.SetSize(1050, 720)
				if !tt.HasText(a.tr(p.title)) {
					t.Fatalf("page %d lang %d dark %t", page, lang, dark)
				}
				if lang == 1 {
					captureAdvanced(t, tt, fmt.Sprintf("p6-page-%02d-dark-%t", page, dark))
					if !dark {
						captureAdvanced(t, tt, fmt.Sprintf("p15-%02d-wide", page))
					}
				}
				tt.SetSize(800, 560)
				if !tt.HasText(a.tr(p.title)) {
					t.Fatalf("narrow page %d lang %d dark %t", page, lang, dark)
				}
				if lang == 1 && !dark {
					captureAdvanced(t, tt, fmt.Sprintf("p15-%02d-zh", page))
				} else if lang == 0 && dark {
					captureAdvanced(t, tt, fmt.Sprintf("p15-%02d-en", page))
				}
			}
		}
	}
}
