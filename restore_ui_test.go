package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"netscope/internal/journal"
)

func backupWorkspace(t *testing.T) (*workspace, string) {
	t.Helper()
	a := libraryWorkspace(t)
	a.navigate(14)
	ctx := context.Background()
	store := a.library.store
	if _, err := store.Insert(ctx, []journal.Record{{Kind: "HTTP", Target: "https://fixture.test", State: "OK"}}); err != nil {
		t.Fatal(err)
	}
	path, err := store.Backup(ctx)
	if err != nil {
		t.Fatal(err)
	}
	fixed := filepath.Join(filepath.Dir(path), "netscope-20261212-090000-12345678.json")
	if err := os.Rename(path, fixed); err != nil {
		t.Fatal(err)
	}
	path = fixed
	if err := store.Clear(ctx); err != nil {
		t.Fatal(err)
	}
	a.refreshBackups()
	waitDB(t, a)
	if a.settings.selected != filepath.Base(path) {
		t.Fatal("backup missing from selection")
	}
	return a, path
}

func TestRestoreReviewIsBoundToPreviewAndPage(t *testing.T) {
	a, path := backupWorkspace(t)
	a.reviewBackup()
	a.navigate(1)
	a.navigate(14)
	waitStorage(t, a)
	if a.settings.confirm || a.settings.confirmName != "" || a.settings.preview.Name != "" {
		t.Fatal("late preview survived navigation")
	}

	a.reviewBackup()
	waitStorage(t, a)
	if !a.settings.confirm || a.settings.preview.Restored.Records != 1 || a.settings.preview.Current.Records != 0 {
		t.Fatal(a.settings)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Replace(string(raw), "fixture.test", "changed.test", 1)), 0600); err != nil {
		t.Fatal(err)
	}
	a.restoreSelected()
	waitStorage(t, a)
	if a.settings.confirm || !strings.Contains(a.settings.notice, "Review the backup again") {
		t.Fatal(a.settings)
	}
	if n, err := a.library.store.Count(context.Background()); err != nil || n != 0 {
		t.Fatal(n, err)
	}
	if err = os.WriteFile(path, []byte("invalid"), 0600); err != nil {
		t.Fatal(err)
	}
	a.reviewBackup()
	waitStorage(t, a)
	if a.settings.confirm || a.settings.preview.Name != "" || !strings.Contains(a.settings.notice, "validation failed") {
		t.Fatal(a.settings)
	}
}

func TestRestorePreviewNativeDialog(t *testing.T) {
	a, _ := backupWorkspace(t)
	a.prefs = journal.DefaultPreferences()
	for _, lang := range []int{0, 1} {
		a.prefs.Language = lang
		a.settings.draft = a.prefs
		a.reviewBackup()
		waitStorage(t, a)
		// Fixed counts and time for reproducible off-screen rendering.
		a.settings.preview = journal.BackupPreview{
			Name:   a.settings.selected,
			Schema: 4, Retention: 30, SaveHistory: true,
			Created:  time.Date(2026, 12, 12, 9, 0, 0, 0, time.Local),
			Current:  journal.DataCounts{Records: 428, Tasks: 3, Presets: 8, Sessions: 12},
			Restored: journal.DataCounts{Records: 352, Tasks: 2, Presets: 6, Sessions: 9},
			Expired:  journal.DataCounts{Records: 4, Sessions: 1},
		}
		tt := ui.NewTester(a.view, 1050, 720)
		if !tt.HasText(a.tr("Review restore")) || !tt.HasText(a.tr("After restore")) || !tt.HasText("352") || !tt.HasText("428") {
			t.Fatal(tt.Texts())
		}
		if lang == 1 {
			captureAdvanced(t, tt, "restore-preview-zh")
		}
		tt.SetDark(true)
		tt.SetSize(800, 560)
		if lang == 0 {
			captureAdvanced(t, tt, "restore-preview-narrow-en")
		}
		if !tt.HasText(a.tr("Confirm restore")) {
			t.Fatal(tt.Texts())
		}
		if lang == 0 {
			if err := tt.Click(a.tr("Cancel")); err != nil {
				t.Fatal(err)
			}
		} else {
			tt.Key(0, ui.KeyEscape)
		}
		if a.settings.confirm || a.settings.preview.Name != "" || a.settings.confirmName != "" {
			t.Fatal("cancel retained restore confirmation")
		}
	}
}

func TestCancelStorageOnOwnerAndOtherPages(t *testing.T) {
	a := libraryWorkspace(t)
	for _, page := range []int{1, 14} {
		a.navigate(page)
		if !a.startStorage("export", func(ctx context.Context, _ *journal.Store) storageResult {
			<-ctx.Done()
			return storageResult{err: ctx.Err()}
		}) {
			t.Fatal("start")
		}
		tt := ui.NewTester(a.view, 800, 560)
		if err := tt.Click("Cancel operation"); err != nil {
			a.cancelStorage()
			t.Fatal(err)
		}
		waitStorage(t, a)
		if a.library.notice != "Export canceled" || a.library.problem != "" || a.anyBusy() {
			t.Fatal(a.library.notice, a.library.problem)
		}
	}
}
