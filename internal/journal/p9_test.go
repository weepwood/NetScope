package journal

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"netscope/internal/session"
)

func fixtureSession(i int, at time.Time) session.Session {
	return session.Session{ID: fmt.Sprintf("%032x", i), Plan: session.Plan{Origin: "https://fixture.test", Family: "IPv4"}, Started: at, Duration: time.Second, State: "Canceled", Stages: []session.Stage{{Kind: "Connection", State: "Skipped"}, {Kind: "TCP stability", State: "Skipped"}}}
}
func TestSessionArchiveRoundTripAndLimits(t *testing.T) {
	dir := t.TempDir()
	ctx := context.Background()
	s, e := Open(dir)
	if e != nil {
		t.Fatal(e)
	}
	now := time.Now()
	for i := 1; i <= session.MaxSessions+1; i++ {
		if e = s.SaveSession(ctx, fixtureSession(i, now.Add(time.Duration(i)*time.Millisecond))); e != nil {
			t.Fatal(e)
		}
	}
	if e = s.SaveSession(ctx, fixtureSession(999, now.AddDate(0, 0, -100))); e != nil {
		t.Fatal(e)
	}
	if e = s.Close(); e != nil {
		t.Fatal(e)
	}
	s, e = Open(dir)
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	rows, e := s.Sessions(ctx)
	if e != nil || len(rows) != session.MaxSessions || rows[0].ID != fixtureSession(session.MaxSessions+1, now).ID || rows[len(rows)-1].ID != fixtureSession(2, now).ID {
		t.Fatal(len(rows), e)
	}
	if e = s.SaveSession(ctx, rows[0]); e == nil {
		t.Fatal("duplicate session replaced existing evidence")
	}
	if e = s.DeleteSession(ctx, rows[0].ID); e != nil {
		t.Fatal(e)
	}
	if e = s.ClearSessions(ctx); e != nil {
		t.Fatal(e)
	}
	rows, e = s.Sessions(ctx)
	if e != nil || len(rows) != 0 {
		t.Fatal(rows, e)
	}
}
func TestSessionBackupAndV2Migration(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	s, e := Open(dir)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.db.Exec("DROP TABLE sessions; PRAGMA user_version=2"); e != nil {
		t.Fatal(e)
	}
	if e = s.Close(); e != nil {
		t.Fatal(e)
	}
	s, e = Open(dir)
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	v := fixtureSession(1, time.Now())
	if e = s.SaveSession(ctx, v); e != nil {
		t.Fatal(e)
	}
	p, e := s.Backup(ctx)
	if e != nil {
		t.Fatal(e)
	}
	b, e := s.loadBackup(filepath.Base(p))
	if e != nil || b.Schema != 3 || len(b.Sessions) != 1 {
		t.Fatal(b, e)
	}
	raw, e := os.ReadFile(p)
	if e != nil {
		t.Fatal(e)
	}
	var m map[string]json.RawMessage
	if e = json.Unmarshal(raw, &m); e != nil {
		t.Fatal(e)
	}
	delete(m, "Sessions")
	missing, _ := json.Marshal(m)
	name := "netscope-v3-missing.json"
	if e = os.WriteFile(filepath.Join(dir, "backups", name), missing, 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = s.Restore(ctx, name); e == nil {
		t.Fatal("missing sessions accepted")
	}
	m["Schema"] = json.RawMessage("2")
	legacy, _ := json.Marshal(m)
	name = "netscope-v2-legacy.json"
	if e = os.WriteFile(filepath.Join(dir, "backups", name), legacy, 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = s.Restore(ctx, name); e != nil {
		t.Fatal(e)
	}
	rows, e := s.Sessions(ctx)
	if e != nil || len(rows) != 1 {
		t.Fatal(rows, e)
	}
	if e = s.ClearSessions(ctx); e != nil {
		t.Fatal(e)
	}
	if _, e = s.Restore(ctx, filepath.Base(p)); e != nil {
		t.Fatal(e)
	}
	rows, e = s.Sessions(ctx)
	if e != nil || len(rows) != 1 || rows[0].ID != v.ID {
		t.Fatal(rows, e)
	}
}
func TestRejectInvalidSessionArchive(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	for _, mutate := range []func(*session.Session){
		func(v *session.Session) { v.Plan.Origin = "https://user:secret@host" },
		func(v *session.Session) { v.Plan.ProxyOrigin = "http://localhost:99999" },
		func(v *session.Session) { v.Stages[1].Kind = "Unknown" },
		func(v *session.Session) { v.State = "Complete" },
		func(v *session.Session) { v.Stages[1].Offset = 2 * time.Second },
	} {
		v := fixtureSession(1, time.Now())
		mutate(&v)
		if e := s.SaveSession(ctx, v); e == nil {
			t.Fatal("invalid session accepted", v)
		}
	}
	rows, e := s.Sessions(ctx)
	if e != nil || len(rows) != 0 {
		t.Fatal(rows, e)
	}
}
