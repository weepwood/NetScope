package journal

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestPresetValidationAndLimit(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	for _, v := range []string{"http://user:pass@localhost", "https://localhost/?token=x", "https://localhost/path", "https://localhost/#", "https://localhost:65536", "http://[::]:80", "http://224.0.0.1", "ftp://localhost"} {
		if _, e := s.AddPreset(ctx, TargetPreset{Name: "fixture", Origin: v}); e == nil {
			t.Fatal("accepted invalid preset", v)
		}
	}
	id, e := s.AddPreset(ctx, TargetPreset{Name: " Local ", Origin: "https://LOCALHOST:443/", Family: 1, Deadline: 2})
	if e != nil {
		t.Fatal(e)
	}
	p, e := s.Presets(ctx)
	if e != nil || len(p) != 1 || p[0].Origin != "https://localhost" || p[0].Name != "Local" || p[0].ID != id {
		t.Fatal(p, e)
	}
	if _, e = s.AddPreset(ctx, TargetPreset{Name: "duplicate", Origin: "https://localhost", Family: 1, Deadline: 2}); e == nil {
		t.Fatal("duplicate canonical preset")
	}
	for i := 1; i < MaxTargets; i++ {
		if _, e = s.AddPreset(ctx, TargetPreset{Name: "fixture", Origin: fmt.Sprintf("http://localhost:%d", 8000+i)}); e != nil {
			t.Fatal(e)
		}
	}
	if _, e = s.AddPreset(ctx, TargetPreset{Name: "overflow", Origin: "http://localhost:9999"}); e == nil {
		t.Fatal("over limit")
	}
	if e = s.DeletePreset(ctx, p[0]); e != nil {
		t.Fatal(e)
	}
	if _, e = s.AddPreset(ctx, TargetPreset{Name: "IPv6", Origin: "https://[::1]:8443"}); e != nil {
		t.Fatal(e)
	}
}
func TestPresetSchemaMigrationAndPersistence(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	s, e := Open(dir)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.Insert(ctx, []Record{sample("DNS", "fixture.test", "OK")}); e != nil {
		t.Fatal(e)
	}
	if _, e = s.db.Exec("DROP TABLE sessions; DROP TABLE target_presets; PRAGMA user_version=1"); e != nil {
		t.Fatal(e)
	}
	if e = s.Close(); e != nil {
		t.Fatal(e)
	}
	s, e = Open(dir)
	if e != nil {
		t.Fatal(e)
	}
	if count, e := s.Count(ctx); e != nil || count != 1 {
		t.Fatal(count, e)
	}
	if _, e = s.AddPreset(ctx, TargetPreset{Name: "fixture", Origin: "https://fixture.test", Family: 2}); e != nil {
		t.Fatal(e)
	}
	s.Close()
	s, e = Open(dir)
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	if p, e := s.Presets(ctx); e != nil || len(p) != 1 || p[0].Family != 2 {
		t.Fatal(p, e)
	}
}
func TestPresetBackupV2AndLegacyV1(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	id, e := s.AddPreset(ctx, TargetPreset{Name: "first", Origin: "https://fixture.test"})
	if e != nil {
		t.Fatal(e)
	}
	p, e := s.Backup(ctx)
	if e != nil {
		t.Fatal(e)
	}
	b, e := s.loadBackup(filepath.Base(p))
	if e != nil || b.Schema != 4 || len(b.Presets) != 1 {
		t.Fatal(b, e)
	}
	if e = s.DeletePreset(ctx, b.Presets[0]); e != nil {
		t.Fatal(e)
	}
	_, e = s.AddPreset(ctx, TargetPreset{Name: "second", Origin: "http://localhost:8000"})
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.Restore(ctx, filepath.Base(p)); e != nil {
		t.Fatal(e)
	}
	got, e := s.Presets(ctx)
	if e != nil || len(got) != 1 || got[0].ID != id {
		t.Fatal(got, e)
	}
	raw, e := os.ReadFile(p)
	if e != nil {
		t.Fatal(e)
	}
	var fields map[string]json.RawMessage
	if e = json.Unmarshal(raw, &fields); e != nil {
		t.Fatal(e)
	}
	delete(fields, "Presets")
	delete(fields, "Sessions")
	fields["Schema"] = json.RawMessage("2")
	invalid, _ := json.Marshal(fields)
	if e = os.WriteFile(filepath.Join(s.Dir, "backups", "netscope-v2-missing.json"), invalid, 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = s.Restore(ctx, "netscope-v2-missing.json"); e == nil {
		t.Fatal("missing v2 presets accepted")
	}
	fields["Schema"] = json.RawMessage("1")
	legacy, _ := json.Marshal(fields)
	if e = os.WriteFile(filepath.Join(s.Dir, "backups", "netscope-legacy.json"), legacy, 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = s.Restore(ctx, "netscope-legacy.json"); e != nil {
		t.Fatal(e)
	}
	got, e = s.Presets(ctx)
	if e != nil || len(got) != 1 || got[0].ID != id {
		t.Fatal("legacy restore erased presets", got, e)
	}
}
