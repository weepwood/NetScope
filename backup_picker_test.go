package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"netscope/internal/journal"
)

func TestBackupPickerSearchAcrossOldPages(t *testing.T) {
	a, original := backupWorkspace(t)
	a.prefs = journal.DefaultPreferences()
	a.prefs.Language = 0
	a.applyPreferences()
	s := &a.settings
	contents, err := os.ReadFile(original)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(original); err != nil {
		t.Fatal(err)
	}
	const count = 57
	stamp := time.Date(2026, 12, 9, 18, 30, 0, 0, time.Local)
	for i := 0; i < count; i++ {
		when := stamp.AddDate(0, 0, -i)
		prefix := "netscope-"
		if i == 1 {
			prefix = "netscope-safety-"
		}
		name := fmt.Sprintf("%s%s-183000-%08d.json", prefix, when.Format("20060102"), 42000001+i)
		p := filepath.Join(filepath.Dir(original), name)
		if err := os.WriteFile(p, contents, 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, when, when); err != nil {
			t.Fatal(err)
		}
	}
	a.refreshBackups()
	waitDB(t, a)
	if len(s.backups) != count || s.selected != s.backups[0].Name {
		t.Fatal("missing latest backup")
	}
	tt := ui.NewTester(a.view, 1050, 720)
	captureAdvanced(t, tt, "settings-backups-en")
	if err := tt.Click("Browse backups"); err != nil {
		t.Fatal(err)
	}
	if !s.picker.open || len(s.picker.matches) != count {
		t.Fatal("missing backup browser")
	}
	if err := tt.Click("Older"); err != nil || s.picker.page != 1 {
		t.Fatal(err, s.picker.page)
	}
	tt.Key(0, ui.KeyF6)
	if a.page != 14 {
		t.Fatal("shortcut bypassed modal")
	}
	tt.SetSize(800, 560)
	captureAdvanced(t, tt, "backup-picker-narrow-en")
	if err := tt.Click("Search by filename or modified date"); err != nil {
		t.Fatal(err)
	}
	tt.Type("42000057")
	want := s.backups[count-1]
	if len(s.picker.matches) != 1 || s.picker.page != 0 || !tt.HasText(want.Name) {
		t.Fatal(s.picker.query, len(s.picker.matches), s.picker.page)
	}
	if err := tt.Click("Select file"); err != nil || s.picker.open || s.confirm || s.selected != want.Name {
		t.Fatal(err, s.selected)
	}
	tt.SetSize(1050, 720)
	if err := tt.Click("Preview restore"); err != nil {
		t.Fatal(err)
	}
	waitStorage(t, a)
	if !s.confirm || s.preview.Name != want.Name || s.preview.Restored.Records != 1 {
		t.Fatal("preview did not match the old file")
	}
	s.resetRestore()
	a.prefs.Language = 1
	s.openBackupPicker()
	if s.picker.page != 11 {
		t.Fatal("did not return to selected page", s.picker.page)
	}
	s.picker.query = "2026-12-08"
	s.filterBackups()
	if len(s.picker.matches) != 1 || s.picker.matches[0].Name != s.backups[1].Name || !strings.Contains(a.backupDetails(s.picker.matches[0]), "安全备份") {
		t.Fatal("date search failed")
	}
	s.picker.query = "absent"
	s.filterBackups()
	tt.SetSize(800, 560)
	if !tt.HasText("没有匹配的备份") {
		t.Fatal("missing empty state")
	}
	s.picker.query = ""
	s.filterBackups()
	tt.SetSize(800, 560)
	captureAdvanced(t, tt, "backup-picker-zh")
	tt.SetDark(true)
	captureAdvanced(t, tt, "backup-picker-dark-zh")
	tt.Key(0, ui.KeyEscape)
	if s.picker.open || s.selected != want.Name {
		t.Fatal("escape changed the selected file")
	}
}

func TestBackupPickerRejectsEmptyAndOversizedFiles(t *testing.T) {
	a := libraryWorkspace(t)
	a.navigate(14)
	s := &a.settings
	s.backupsLoaded = true
	s.backups = []journal.BackupInfo{
		{Name: "netscope-oversized.json", Bytes: 129 << 20},
		{Name: "netscope-empty.json"},
	}
	s.openBackupPicker()
	tt := ui.NewTester(a.view, 800, 560)
	for _, text := range []string{"Over 128 MiB", "Empty file"} {
		found := false
		for _, label := range tt.Texts() {
			if strings.Contains(label, text) {
				found = true
			}
		}
		if !found {
			t.Fatalf("missing %s", text)
		}
	}
	if err := tt.Click("Select file"); err != nil || s.selected != "" || !s.picker.open || a.storageBusy() {
		t.Fatal("unusable file selected", err)
	}
	a.navigate(1)
	if s.picker.open || len(s.picker.matches) > 0 {
		t.Fatal("navigation retained backup picker")
	}
}
