package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"netscope/internal/journal"
)

func pickForTest(t *testing.T, a *workspace, paths []string, err error) {
	t.Helper()
	a.requestBackupFile(func() ([]string, error) { return paths, err })
	if !a.dialogOpen() || !a.storageLocked() {
		t.Fatal("picker did not lock storage")
	}
	until := time.Now().Add(3 * time.Second)
	for !a.collectFileSelection() {
		if time.Now().After(until) {
			t.Fatal("file selection did not reply")
		}
		time.Sleep(time.Millisecond)
	}
	waitStorage(t, a)
}

func TestImportRequiresSeparateReview(t *testing.T) {
	a := libraryWorkspace(t)
	a.prefs = journal.DefaultPreferences()
	a.prefs.Language = 1
	a.applyPreferences()
	a.page = 14
	store := a.library.store
	source, err := store.Backup(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Insert(t.Context(), []journal.Record{{Kind: "TCP", Target: "local", State: "OK"}}); err != nil {
		t.Fatal(err)
	}
	pickForTest(t, a, []string{source}, nil)
	s := &a.settings
	if a.dialogOpen() || !s.selectedBackup().IsImported() || s.confirm || len(s.backups) != 2 {
		t.Fatal("import did not select just the new copy", s.notice, s.backups)
	}
	if n, err := store.Count(t.Context()); err != nil || n != 1 {
		t.Fatal("live records changed", n, err)
	}
	tt := ui.NewTester(a.view, 1050, 760)
	if !strings.Contains(strings.Join(tt.Texts(), " "), a.tr("Imported copy")) {
		t.Fatal("missing imported copy details", tt.Texts())
	}
	captureAdvanced(t, tt, "p14-import-zh")
	if err := tt.Click(a.tr("Preview restore")); err != nil {
		t.Fatal(err)
	}
	waitStorage(t, a)
	if !s.confirm || s.preview.Current.Records != 1 || s.preview.Restored.Records != 0 {
		t.Fatal("missing separate review", s.notice, s.preview)
	}
}

func TestFilePickerCancellationAndFailure(t *testing.T) {
	a := libraryWorkspace(t)
	a.page = 14
	a.settings.notice = "previous"
	pickForTest(t, a, nil, nil)
	if a.settings.notice != "previous" || a.storageBusy() {
		t.Fatal("cancel must be a no-op")
	}
	const private = "personal-name"
	pickForTest(t, a, nil, errors.New(private))
	if a.settings.notice == "previous" || strings.Contains(a.settings.notice, private) {
		t.Fatal(a.settings.notice)
	}
	bad := filepath.Join(t.TempDir(), private+".json")
	if err := os.WriteFile(bad, []byte("invalid"), 0600); err != nil {
		t.Fatal(err)
	}
	pickForTest(t, a, []string{bad}, nil)
	if !strings.HasPrefix(a.settings.notice, "Import failed") || strings.Contains(a.settings.notice, private) || a.settings.selected != "" {
		t.Fatal(a.settings.notice)
	}
	a.requestBackupFile(func() ([]string, error) { return []string{bad}, nil })
	old := a.settings.fileResult
	a.navigate(0)
	a.navigate(14)
	select {
	case <-old:
	case <-time.After(3 * time.Second):
		t.Fatal("late picker reply blocked")
	}
	if a.collectFileSelection() || a.dialogOpen() || a.storageBusy() {
		t.Fatal("stale picker remained live")
	}
}
