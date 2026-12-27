package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"netscope/internal/journal"
)

func TestSettingsPersistAndPrivacy(t *testing.T) {
	a := libraryWorkspace(t)
	a.prefs = journal.DefaultPreferences()
	a.prefs.Language = 0
	a.applyPreferences()
	a.page = 14
	tt := ui.NewTester(a.view, 1050, 720)
	if !tt.HasText("Backup and recovery") {
		t.Fatal(tt.Texts())
	}
	s := &a.settings
	s.draft.Language = 1
	s.draft.Theme = 2
	s.draft.ProbeCount = 2
	s.draft.Deadline = 0
	s.draft.SaveHistory = false
	tt.SetSize(1050, 720)
	if e := tt.Click("Apply settings"); e != nil {
		t.Fatal(e)
	}
	waitDB(t, a)
	tt.SetSize(1050, 720)
	if !tt.HasText("备份与恢复") || !a.library.historyDisabled || a.tools.count != 2 || a.advanced.form(5).deadline != 0 {
		t.Fatal(tt.Texts())
	}
	p, e := a.library.store.Preferences(context.Background())
	if e != nil || p != s.draft {
		t.Fatal(p, e)
	}
	if e = a.library.save([]journal.Record{{Kind: "TCP", Target: "private.test", State: "OK"}}); e != nil {
		t.Fatal(e)
	}
	if count, e := a.library.store.Count(context.Background()); e != nil || count != 0 {
		t.Fatal(count, e)
	}
	captureAdvanced(t, tt, "p5-settings-zh-dark")
	a.prefs.Theme = 1
	tt.SetSize(1050, 720)
	captureAdvanced(t, tt, "p5-settings-zh-light")
	tt.SetSize(800, 560)
	captureAdvanced(t, tt, "p5-settings-zh-narrow")
}
func TestSettingsBackupRestoreUI(t *testing.T) {
	a := libraryWorkspace(t)
	a.prefs = journal.DefaultPreferences()
	a.prefs.Language = 0
	a.applyPreferences()
	a.page = 14
	l := &a.library
	if e := l.save([]journal.Record{{Kind: "TCP", Target: "before", State: "OK"}}); e != nil {
		t.Fatal(e)
	}
	waitDB(t, a)
	tt := ui.NewTester(a.view, 1050, 720)
	waitDB(t, a)
	tt.SetSize(1050, 720)
	if e := tt.Click("Create backup"); e != nil {
		t.Fatal(e)
	}
	waitStorage(t, a)
	tt.SetSize(1050, 720)
	if len(a.settings.backups) != 1 || a.settings.selected == "" {
		t.Fatal(a.settings)
	}
	if e := l.store.Clear(context.Background()); e != nil {
		t.Fatal(e)
	}
	if e := tt.Click("Preview restore"); e != nil {
		t.Fatal(e)
	}
	waitStorage(t, a)
	tt.SetSize(1050, 720)
	if !a.settings.confirm {
		t.Fatal("missing confirmation")
	}
	if count, e := l.store.Count(context.Background()); e != nil || count != 0 {
		t.Fatal(count, e)
	}
	if e := tt.Click("Confirm restore"); e != nil {
		t.Fatal(e)
	}
	waitStorage(t, a)
	tt.SetSize(1050, 720)
	rows, e := l.store.Query(context.Background(), journal.Filter{})
	if e != nil || len(rows) != 1 || rows[0].Target != "before" || a.settings.confirm {
		t.Fatal(rows, e, a.settings.notice)
	}
	names, e := filepath.Glob(filepath.Join(l.store.Dir, "backups", "*.json"))
	if e != nil || len(names) != 2 {
		t.Fatal(names, e)
	}
	if !a.settings.selectedBackup().IsSafetyCopy() {
		t.Fatal("restore did not select its safety copy for review")
	}
}
func TestServiceWithoutRenderingAndShutdown(t *testing.T) {
	a := libraryWorkspace(t)
	started := make(chan struct{}, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { started <- struct{}{}; <-r.Context().Done() }))
	defer srv.Close()
	id, e := a.library.store.AddTask(context.Background(), journal.Task{Name: "fixture", Kind: "HTTP", Target: srv.URL, IntervalSec: 30, SlowMS: 1000})
	if e != nil {
		t.Fatal(e)
	}
	a.library.tasks, e = a.library.store.Tasks(context.Background())
	if e != nil {
		t.Fatal(e)
	}
	a.library.scheduler.Resume(a.library.tasks[0], time.Now())
	a.service(time.Now())
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("monitor did not run without rendering")
	}
	a.shutdown()
	if a.anyBusy() || a.library.scheduler.EnabledCount() != 0 {
		t.Fatal("not stopped")
	}
	rows, e := a.library.store.Query(context.Background(), journal.Filter{TaskID: id})
	if e != nil || len(rows) != 1 || rows[0].State != "Canceled" {
		t.Fatal(rows, e)
	}
}
func TestShutdownPersistsCompletedManualResult(t *testing.T) {
	a := libraryWorkspace(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "ok") }))
	defer srv.Close()
	a.target = srv.URL
	a.start()
	until := time.Now().Add(time.Second)
	for len(a.done) == 0 && time.Now().Before(until) {
		time.Sleep(time.Millisecond)
	}
	if len(a.done) != 1 {
		t.Fatal("no finished result")
	}
	a.shutdown()
	rows, e := a.library.store.Query(context.Background(), journal.Filter{})
	if e != nil || len(rows) != 1 || rows[0].State != "OK" {
		t.Fatal(rows, e)
	}
}
func TestChineseAllPages(t *testing.T) {
	a := libraryWorkspace(t)
	a.prefs = journal.DefaultPreferences()
	a.applyPreferences()
	expected := []string{"连接诊断", "历史记录", "关于 NetScope", "连通性", "DNS 检查", "HTTP 时序", "TLS 检查", "代理检查", "SSE 检查", "WebSocket 检查", "监控", "路由追踪", "性能测试", "IP 检查", "设置"}
	for page, title := range expected {
		a.page = page
		tt := ui.NewTester(a.view, 1050, 720)
		if !tt.HasText(title) {
			t.Fatalf("page %d: %v", page, tt.Texts())
		}
		tt.SetSize(800, 560)
		if !tt.HasText(title) {
			t.Fatalf("narrow %d: %v", page, tt.Texts())
		}
		if page == 0 || page == 1 || page == 3 || page == 5 || page == 12 {
			captureAdvanced(t, tt, []string{"p5-zh-diagnostics", "p5-zh-history", "", "p5-zh-connectivity", "", "p5-zh-http", "", "", "", "", "", "", "p5-zh-performance"}[page])
		}
	}
}

func TestNavigationRegistry(t *testing.T) {
	seen := map[int]bool{}
	a := &workspace{prefs: journal.DefaultPreferences()}
	for _, group := range navigation {
		if a.tr(group.title) == group.title {
			t.Fatal("missing group translation", group.title)
		}
		for _, id := range group.pages {
			if id < 0 || id >= len(pages) || seen[id] {
				t.Fatal("invalid or duplicate page", id)
			}
			seen[id] = true
			p := pages[id]
			if p.icon < 0 || p.icon >= len(navIcons) || p.title == "" || p.description == "" {
				t.Fatal(p)
			}
			if a.tr(p.title) == p.title || a.tr(p.description) == p.description {
				t.Fatal("missing page translation", p)
			}
		}
	}
	if len(seen) != len(pages) {
		t.Fatal("unreachable pages")
	}
}

func waitStorage(t *testing.T, a *workspace) {
	t.Helper()
	until := time.Now().Add(3 * time.Second)
	for a.storageBusy() && time.Now().Before(until) {
		time.Sleep(time.Millisecond)
		a.collectStorage()
	}
	if a.storageBusy() {
		t.Fatal("storage job did not complete")
	}
	// A completed storage operation can enqueue a backup list or a workspace reload.
	waitDB(t, a)
}
