package journal

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestP10SessionVersionGateAndBackup(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	s, e := Open(dir)
	if e != nil {
		t.Fatal(e)
	}
	old := fixtureSession(1, time.Now())
	if e = s.SaveSession(ctx, old); e != nil {
		t.Fatal(e)
	}
	if _, e = s.db.Exec("PRAGMA user_version=3"); e != nil {
		t.Fatal(e)
	}
	s.Close()
	s, e = Open(dir)
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	var version int
	if e = s.db.QueryRow("PRAGMA user_version").Scan(&version); e != nil || version != 4 {
		t.Fatal(version, e)
	}
	rows, e := s.Sessions(ctx)
	if e != nil || len(rows) != 1 || rows[0].ID != old.ID {
		t.Fatal(rows, e)
	}
	b, e := s.snapshot(ctx)
	if e != nil {
		t.Fatal(e)
	}
	b.Schema = 3
	raw, e := json.Marshal(b)
	if e != nil {
		t.Fatal(e)
	}
	name := "netscope-v3-legacy.json"
	if e = os.MkdirAll(filepath.Join(dir, "backups"), 0700); e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(filepath.Join(dir, "backups", name), raw, 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = s.Restore(ctx, name); e != nil {
		t.Fatal(e)
	}
	v := fixtureSession(2, time.Now())
	v.Plan.SkipTCP = true
	v.Stages = v.Stages[:1]
	if e = s.SaveSession(ctx, v); e != nil {
		t.Fatal(e)
	}
	path, e := s.Backup(ctx)
	if e != nil {
		t.Fatal(e)
	}
	if e = s.ClearSessions(ctx); e != nil {
		t.Fatal(e)
	}
	if _, e = s.Restore(ctx, filepath.Base(path)); e != nil {
		t.Fatal(e)
	}
	rows, e = s.Sessions(ctx)
	if e != nil || len(rows) != 2 || !rows[0].Plan.SkipTCP {
		t.Fatal(rows, e)
	}
	b, e = s.snapshot(ctx)
	if e != nil {
		t.Fatal(e)
	}
	b.Schema = 3
	if b.validate() == nil {
		t.Fatal("extended evidence mislabeled as v3")
	}
}
