package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"netscope/internal/diagnostic"
	"netscope/internal/journal"
)

func TestLocalDataRetryLoadsSavedPrivacyWithoutImporting(t *testing.T) {
	dir := t.TempDir()
	obstruction := filepath.Join(dir, "history.sqlite3")
	if err := os.Mkdir(obstruction, 0700); err != nil {
		t.Fatal(err)
	}
	a := &workspace{}
	a.openLocalData(dir)
	t.Cleanup(a.closeLocalData)
	if !a.library.historyDisabled || a.prefs.SaveHistory || a.library.store != nil || a.library.problem == "" || a.advanced.keepPrevious {
		t.Fatal("unavailable settings enabled history")
	}
	a.prefs.Language = 0
	a.navigate(1)
	tt := ui.NewTester(a.view, 1050, 850)
	if err := tt.Click("Open settings"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Retry opening database"); err != nil {
		t.Fatal(err)
	}
	waitStorage(t, a)
	if a.library.store != nil || a.prefs.SaveHistory || a.library.problem == "" {
		t.Fatal("retry ignored invalid file")
	}
	if err := os.Remove(obstruction); err != nil {
		t.Fatal(err)
	}
	s, err := journal.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	p := journal.DefaultPreferences()
	p.SaveHistory, p.Theme = false, 2
	if err := s.SetPreferences(t.Context(), p); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	a.history = []diagnostic.Report{{Target: "https://temporary.test"}}
	tt.SetSize(1050, 850)
	if err := tt.Click("Retry opening database"); err != nil {
		t.Fatal(err)
	}
	waitStorage(t, a)
	if a.anyBusy() || a.library.store == nil || a.prefs != p || a.settings.draft != p || !a.library.historyDisabled || a.library.problem != "" {
		t.Fatal("reopened workspace settings mismatch", a.prefs, a.library.problem)
	}
	if n, err := a.library.store.Count(t.Context()); err != nil || n != 0 || len(a.history) != 0 {
		t.Fatal("temporary report imported", n, err)
	}
}

func TestCheckStorageDialogAndLateResult(t *testing.T) {
	a := libraryWorkspace(t)
	a.navigate(14)
	if _, err := a.library.store.Insert(t.Context(), []journal.Record{{Kind: "HTTP", Target: "private.test", State: "OK"}}); err != nil {
		t.Fatal(err)
	}
	a.refreshBackups()
	waitDB(t, a)
	a.library.problem = "previous failure"
	tt := ui.NewTester(a.view, 1050, 850)
	if err := tt.Click("Check storage"); err != nil {
		t.Fatal(err)
	}
	waitStorage(t, a)
	if !a.settings.showCheck || a.library.problem != "" || a.settings.check.Counts.Records != 1 {
		t.Fatal(a.settings.notice, a.library.problem)
	}
	a.prefs.Language = 1
	tt.SetSize(800, 560)
	if !tt.HasText("SQLite 快速检查和已存数据校验均通过") || tt.HasText("private.test") {
		t.Fatal("missing check or private evidence exposed")
	}
	captureAdvanced(t, tt, "storage-check-zh")
	tt.Key(0, ui.KeyF6)
	if a.page != 14 {
		t.Fatal("shortcut escaped storage dialog")
	}
	if err := tt.Click("关闭"); err != nil || a.settings.showCheck {
		t.Fatal(err)
	}
	a.checkLocalData()
	a.navigate(1)
	a.navigate(14)
	waitStorage(t, a)
	if a.settings.showCheck {
		t.Fatal("late check reopened dialog after navigation")
	}
}

func TestCanceledOpenDisposesNewHandle(t *testing.T) {
	for _, closing := range []bool{false, true} {
		store, err := journal.Open(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		a := &workspace{closing: closing}
		ctx, cancel := context.WithCancel(t.Context())
		a.storage = storageJob{kind: "reopen", done: make(chan storageResult, 1), cancel: cancel}
		a.storage.done <- storageResult{kind: "reopen", opened: store}
		a.cancelStorage()
		a.collectStorage()
		if a.library.store != nil || a.storageBusy() || ctx.Err() == nil {
			t.Fatal("canceled handle attached to workspace")
		}
		if _, err := store.Count(t.Context()); err == nil {
			t.Fatal("unused handle was not closed")
		}
		cancel()
	}
}
