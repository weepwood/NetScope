package journal

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestPruneReportsOnlyCommittedRemovals(t *testing.T) {
	s := openTest(t)
	ctx := t.Context()
	now := time.Now().Truncate(time.Millisecond).AddDate(0, 0, 3)
	cutoff := now.AddDate(0, 0, -30)
	old := cutoff.Add(-time.Millisecond)
	for i, at := range []time.Time{old, cutoff} {
		if err := s.SaveSession(ctx, fixtureSession(i+1, at)); err != nil {
			t.Fatal(err)
		}
		r := sample("DNS", "fixture.test", "OK")
		r.At = at
		if _, err := s.Insert(ctx, []Record{r}); err != nil {
			t.Fatal(err)
		}
	}
	// Fail the second part of the transaction after observation deletion.
	if _, err := s.db.ExecContext(ctx, `CREATE TEMP TRIGGER fail_prune BEFORE DELETE ON sessions
		BEGIN SELECT RAISE(ABORT, 'fixture failed'); END`); err != nil {
		t.Fatal(err)
	}
	if removed, err := s.PruneWithResult(ctx, now); err == nil || removed.Records != 0 || len(removed.SessionIDs) != 0 {
		t.Fatal("uncommitted deletion reported", removed, err)
	}
	if n, err := s.Count(ctx); err != nil || n != 2 {
		t.Fatal("partial prune", n, err)
	}
	if _, err := s.db.ExecContext(ctx, "DROP TRIGGER fail_prune"); err != nil {
		t.Fatal(err)
	}
	removed, err := s.PruneWithResult(ctx, now)
	if err != nil || removed.Records != 1 || len(removed.SessionIDs) != 1 || removed.SessionIDs[0] != fixtureSession(1, old).ID {
		t.Fatal("incorrect deletion report", removed, err)
	}
	if sessions, err := s.Sessions(ctx); err != nil || len(sessions) != 1 || !sessions[0].Started.Equal(cutoff) {
		t.Fatal("session on the boundary should survive", sessions, err)
	}
	if rows, err := s.History(ctx, Filter{}); err != nil || rows.Total != 1 || !rows.Records[0].At.Equal(cutoff) {
		t.Fatal("observation on the boundary should survive", rows, err)
	}
	if again, err := s.PruneWithResult(ctx, now); err != nil || again.Records != 0 || len(again.SessionIDs) != 0 {
		t.Fatal("reported deletions twice", again, err)
	}
}

func TestLatestTasksKeepsIndependentMeasurements(t *testing.T) {
	s := openTest(t)
	ctx := t.Context()
	var ids []int64
	for _, name := range []string{"zero", "nonzero", "missing", "deleted", "empty"} {
		id, err := s.AddTask(ctx, Task{Name: name, Kind: "TCP", Target: "localhost:443", IntervalSec: 30, SlowMS: 200})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	var rows []Record
	for i, latency := range []*float64{MS(0), MS(6 * time.Millisecond), nil, MS(time.Second), MS(12 * time.Millisecond)} {
		r := sample("Monitor TCP", "localhost:443", "OK")
		r.TaskID, r.LatencyMS = ids[i], latency
		if i == 4 {
			r.TaskID = ids[1] // a later sample supersedes the second task's first result
		}
		rows = append(rows, r)
	}
	saved, err := s.Insert(ctx, rows)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteTask(ctx, Task{ID: ids[3], Name: "deleted", Kind: "TCP", Target: "localhost:443", IntervalSec: 30, SlowMS: 200}); err != nil {
		t.Fatal(err)
	}
	got, err := s.LatestTasks(ctx)
	if err != nil || len(got) != 3 || got[ids[1]].ID != saved[4].ID || got[ids[2]].ID != saved[2].ID {
		t.Fatal("wrong monitor results", got, err)
	}
	zero, latest := got[ids[0]].LatencyMS, got[ids[1]].LatencyMS
	if zero == nil || *zero != 0 || latest == nil || *latest != 12 || got[ids[2]].LatencyMS != nil {
		t.Fatal("latencies lost, shared or fabricated", got)
	}
}

func TestOpenDefaultUsesSystemConfigDirectory(t *testing.T) {
	root := t.TempDir()
	t.Setenv("HOME", root)
	t.Setenv("AppData", root)
	t.Setenv("XDG_CONFIG_HOME", root)
	want := filepath.Join(root, "NetScope")
	if runtime.GOOS == "darwin" {
		want = filepath.Join(root, "Library", "Application Support", "NetScope")
	}
	if dir, err := DataDir(); err != nil || dir != want {
		t.Fatal("unexpected data path", dir, err)
	}
	s, err := OpenDefault()
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := os.Stat(filepath.Join(want, "history.sqlite3")); err != nil {
		t.Fatal(err)
	}
}
