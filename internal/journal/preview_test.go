package journal

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPreviewRejectsReplacedBackupBeforeCreatingSafetyFile(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	if _, err := s.Insert(ctx, []Record{sample("HTTP", "before.test", "OK")}); err != nil {
		t.Fatal(err)
	}
	path, err := s.Backup(ctx)
	if err != nil {
		t.Fatal(err)
	}
	name := filepath.Base(path)
	p, err := s.PreviewBackup(ctx, name)
	if err != nil || p.Schema != 4 || !p.SaveHistory || p.Current.Records != 1 || p.Restored.Records != 1 {
		t.Fatal(p, err)
	}
	// Same name, same length, valid JSON, same counts, different contents.
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	changed := strings.Replace(string(raw), "before.test", "second.test", 1)
	if changed == string(raw) || len(changed) != len(raw) {
		t.Fatal("fixture change failed")
	}
	if err = os.WriteFile(path, []byte(changed), 0600); err != nil {
		t.Fatal(err)
	}
	if safety, err := s.RestorePreview(ctx, p); !errors.Is(err, ErrBackupChanged) || safety != "" {
		t.Fatal(safety, err)
	}
	rows, err := s.Query(ctx, Filter{})
	if err != nil || len(rows) != 1 || rows[0].Target != "before.test" {
		t.Fatal(rows, err)
	}
	if names, err := s.Backups(); err != nil || len(names) != 1 {
		t.Fatal(names, err)
	}
}

func TestPreviewRetentionMatchesRestoreAndSafetyBackup(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	now := time.Now()
	a, b := sample("DNS", "fresh", "OK"), sample("DNS", "expired", "OK")
	a.At, b.At = now, now.AddDate(0, 0, -10)
	if _, err := s.Insert(ctx, []Record{a, b}); err != nil {
		t.Fatal(err)
	}
	for i, at := range []time.Time{a.At, b.At} {
		if err := s.SaveSession(ctx, fixtureSession(i+1, at)); err != nil {
			t.Fatal(err)
		}
	}
	backup, err := s.Backup(ctx)
	if err != nil {
		t.Fatal(err)
	}
	snap, err := s.loadBackup(filepath.Base(backup))
	if err != nil {
		t.Fatal(err)
	}
	snap.Preferences.SaveHistory = false
	snap.Retention = 7
	raw, err := json.Marshal(snap)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(backup, raw, 0600); err != nil {
		t.Fatal(err)
	}
	p, err := s.PreviewBackup(ctx, filepath.Base(backup))
	wantCurrent, wantAfter := DataCounts{Records: 2, Sessions: 2}, DataCounts{Records: 1, Sessions: 1}
	if err != nil || p.Current != wantCurrent || p.Restored != wantAfter || p.Expired != wantAfter || p.Retention != 7 || p.SaveHistory {
		t.Fatal(p, err)
	}
	if count, err := s.Count(ctx); err != nil || count != 2 {
		t.Fatal("preview modified database", count, err)
	}
	safety, err := s.RestorePreview(ctx, p)
	if err != nil || safety == "" {
		t.Fatal(safety, err)
	}
	if !(BackupInfo{Name: filepath.Base(safety)}).IsSafetyCopy() || (BackupInfo{Name: filepath.Base(backup)}).IsSafetyCopy() {
		t.Fatal("safety copy is indistinguishable from a manual backup")
	}
	got, err := s.snapshot(ctx)
	if err != nil || len(got.Records) != 1 || got.Records[0].Target != "fresh" || len(got.Sessions) != 1 || got.Preferences.SaveHistory || got.Retention != 7 {
		t.Fatal(got, err)
	}
	before, err := s.loadBackup(filepath.Base(safety))
	if err != nil || len(before.Records) != 2 || len(before.Sessions) != 2 || !before.Preferences.SaveHistory || before.Retention != 30 {
		t.Fatal(before, err)
	}
}

func TestPreviewRefusesStaleCountsAndCancellation(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	path, err := s.Backup(ctx)
	if err != nil {
		t.Fatal(err)
	}
	p, err := s.PreviewBackup(ctx, filepath.Base(path))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Insert(ctx, []Record{sample("HTTP", "fresh.test", "OK")}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RestorePreview(ctx, p); !errors.Is(err, ErrBackupChanged) {
		t.Fatalf("stale preview accepted: %v", err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := s.PreviewBackup(canceled, p.Name); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := s.RestorePreview(canceled, p); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if n, err := s.Count(ctx); err != nil || n != 1 {
		t.Fatal(n, err)
	}
}

func TestLegacyPreviewPreservesLocalDataSubjectToRetention(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	if _, err := s.AddPreset(ctx, TargetPreset{Name: "local", Origin: "https://fixture.test"}); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveSession(ctx, fixtureSession(3, time.Now().AddDate(0, 0, -15))); err != nil {
		t.Fatal(err)
	}
	path, err := s.Backup(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range []int{1, 2} {
		fields := map[string]any{"Schema": v, "Created": time.Now(), "Retention": 7, "Preferences": DefaultPreferences(), "Tasks": nil, "Records": nil}
		if v == 2 {
			fields["Presets"] = nil
		}
		raw, err := json.Marshal(fields)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(path, raw, 0600); err != nil {
			t.Fatal(err)
		}
		p, err := s.PreviewBackup(ctx, filepath.Base(path))
		if err != nil || p.Current.Presets != 1 || p.Restored.Presets != 2-v || p.Current.Sessions != 1 || p.Restored.Sessions != 0 || p.Expired.Sessions != 1 {
			t.Fatal(p, err)
		}
	}
}
