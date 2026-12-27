package journal

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestInstanceLockAndRelease(t *testing.T) {
	dir := t.TempDir()
	a, e := AcquireInstance(dir)
	if e != nil {
		t.Fatal(e)
	}
	b, e := AcquireInstance(dir)
	if e == nil {
		b.Close()
		a.Close()
		t.Fatal("second owner acquired lock")
	}
	if !errors.Is(e, ErrInstanceBusy) {
		a.Close()
		t.Fatalf("expected a concurrent owner, got %v", e)
	}
	if e = a.Close(); e != nil {
		t.Fatal(e)
	}
	c, e := AcquireInstance(dir)
	if e != nil {
		t.Fatal(e)
	}
	c.Close()
}
func TestPreferencesPersistence(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	s, e := Open(dir)
	if e != nil {
		t.Fatal(e)
	}
	p, e := s.Preferences(ctx)
	if e != nil || p != DefaultPreferences() {
		t.Fatal(p, e)
	}
	p.Theme = 2
	p.Language = 0
	p.SaveHistory = false
	p.ProbeCount = 2
	if e = s.SetPreferences(ctx, p); e != nil {
		t.Fatal(e)
	}
	bad := p
	bad.Theme = 99
	if e = s.SetPreferences(ctx, bad); e == nil {
		t.Fatal("invalid preferences accepted")
	}
	s.Close()
	s, e = Open(dir)
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	got, e := s.Preferences(ctx)
	if e != nil || got != p {
		t.Fatal(got, e)
	}
}
func TestInvalidRetentionDoesNotDelete(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	if _, e := s.Insert(ctx, []Record{sample("TCP", "keep", "OK")}); e != nil {
		t.Fatal(e)
	}
	if _, e := s.db.Exec("UPDATE settings SET value=-1 WHERE key='retention_days'"); e != nil {
		t.Fatal(e)
	}
	if e := s.Prune(ctx, time.Now()); e == nil {
		t.Fatal("corrupt setting accepted")
	}
	if n, e := s.Count(ctx); e != nil || n != 1 {
		t.Fatal(n, e)
	}
}
func TestBackupRestoreAndTaskSequence(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	p := DefaultPreferences()
	p.Theme = 2
	if e := s.SetPreferences(ctx, p); e != nil {
		t.Fatal(e)
	}
	id, e := s.AddTask(ctx, Task{Name: "fixture", Kind: "TCP", Target: "localhost:443", IntervalSec: 30, SlowMS: 1000})
	if e != nil {
		t.Fatal(e)
	}
	r := sample("Monitor TCP", "localhost:443", "OK")
	r.TaskID = id
	r.Success = 1
	r.LatencyMS = MS(time.Millisecond)
	if _, e = s.Insert(ctx, []Record{r}); e != nil {
		t.Fatal(e)
	}
	path, e := s.Backup(ctx)
	if e != nil {
		t.Fatal(e)
	}
	requireLocalFile(t, path)
	if e = s.DeleteTask(ctx, Task{ID: id, Name: "fixture", Kind: "TCP", Target: "localhost:443", IntervalSec: 30, SlowMS: 1000}); e != nil {
		t.Fatal(e)
	}
	// Snapshot retains orphaned observations and their task identity.
	orphan, e := s.Backup(ctx)
	if e != nil {
		t.Fatal(e)
	}
	if e = s.Clear(ctx); e != nil {
		t.Fatal(e)
	}
	if _, e = s.Insert(ctx, []Record{sample("DNS", "new", "OK")}); e != nil {
		t.Fatal(e)
	}
	safety, e := s.Restore(ctx, filepath.Base(path))
	if e != nil || safety == "" {
		t.Fatal(safety, e)
	}
	tasks, e := s.Tasks(ctx)
	if e != nil || len(tasks) != 1 || tasks[0].ID != id {
		t.Fatal(tasks, e)
	}
	rows, e := s.Query(ctx, Filter{})
	if e != nil || len(rows) != 1 || rows[0].TaskID != id {
		t.Fatal(rows, e)
	}
	got, e := s.Preferences(ctx)
	if e != nil || got != p {
		t.Fatal(got, e)
	}
	if _, e = s.Restore(ctx, filepath.Base(orphan)); e != nil {
		t.Fatal(e)
	}
	next, e := s.AddTask(ctx, Task{Name: "next", Kind: "TCP", Target: "localhost:80", IntervalSec: 30, SlowMS: 1000})
	if e != nil || next <= id {
		t.Fatal(next, e)
	}
	if _, e = s.Restore(ctx, filepath.Base(safety)); e != nil {
		t.Fatal(e)
	}
	rows, e = s.Query(ctx, Filter{})
	if e != nil || len(rows) != 1 || rows[0].Target != "new" {
		t.Fatal(rows, e)
	}
}
func TestInvalidBackupAndRestoreRollback(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	if _, e := s.Insert(ctx, []Record{sample("DNS", "keep", "OK")}); e != nil {
		t.Fatal(e)
	}
	path, e := s.Backup(ctx)
	if e != nil {
		t.Fatal(e)
	}
	b, e := s.loadBackup(filepath.Base(path))
	if e != nil {
		t.Fatal(e)
	}
	b.Records = append(b.Records, b.Records[0])
	payload, e := json.Marshal(b)
	if e != nil {
		t.Fatal(e)
	}
	bad := filepath.Join(s.Dir, "backups", "netscope-invalid.json")
	if e = os.WriteFile(bad, payload, 0600); e != nil {
		t.Fatal(e)
	}
	for _, name := range []string{"../history.sqlite3", filepath.Base(bad)} {
		if _, e = s.Restore(ctx, name); e == nil {
			t.Fatal("bad backup restored", name)
		}
	}
	if _, e = s.db.Exec("CREATE TRIGGER reject_restore BEFORE INSERT ON records BEGIN SELECT RAISE(ABORT,'fixture'); END"); e != nil {
		t.Fatal(e)
	}
	if safety, e := s.Restore(ctx, filepath.Base(path)); e == nil || safety == "" {
		t.Fatal(safety, e)
	}
	r, e := s.Query(ctx, Filter{})
	if e != nil || len(r) != 1 || r[0].Target != "keep" {
		t.Fatal(r, e)
	}
}
func TestCSVUnicodeFormulaEscape(t *testing.T) {
	for _, s := range []string{"\uFEFF=1", "\u00a0+1", "\x01@x", "\t-1"} {
		if !strings.HasPrefix(csvSafe(s), "'") {
			t.Fatal(s)
		}
	}
}

func BenchmarkJournalInsert(b *testing.B) {
	s, e := Open(b.TempDir())
	if e != nil {
		b.Fatal(e)
	}
	defer s.Close()
	ctx := context.Background()
	r := sample("TCP", "local", "OK")
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, e = s.Insert(ctx, []Record{r}); e != nil {
			b.Fatal(e)
		}
	}
}
func BenchmarkJournalQuery10000(b *testing.B) {
	s, e := Open(b.TempDir())
	if e != nil {
		b.Fatal(e)
	}
	defer s.Close()
	ctx := context.Background()
	for i := 0; i < MaxRecords; i += 100 {
		rows := make([]Record, 100)
		for j := range rows {
			rows[j] = sample("TCP", "local", "OK")
		}
		if _, e = s.Insert(ctx, rows); e != nil {
			b.Fatal(e)
		}
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, e = s.Query(ctx, Filter{Search: "local", Kind: "TCP", Limit: 50}); e != nil {
			b.Fatal(e)
		}
	}
}

func TestSQLiteLiteralPath(t *testing.T) {
	name := "local %3F# & 数据"
	if runtime.GOOS != "windows" {
		name += "?"
	}
	dir := filepath.Join(t.TempDir(), name)
	s, e := Open(dir)
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	if _, e = os.Stat(filepath.Join(dir, "history.sqlite3")); e != nil {
		t.Fatal(e)
	}
	if _, e = s.Insert(context.Background(), []Record{sample("TCP", "literal", "OK")}); e != nil {
		t.Fatal(e)
	}
}

func TestSQLiteURIKeepsReservedCharactersInPath(t *testing.T) {
	// '?' is legal in a URI path when escaped, even on platforms where we
	// cannot create a file with a literal question mark.
	path := filepath.Join(t.TempDir(), "local ?# %3F& 数据", "history.sqlite3")
	u, err := url.Parse(sqliteURI(path, "rwc"))
	if err != nil {
		t.Fatal(err)
	}
	if u.Scheme != "file" || u.RawQuery != "mode=rwc" || u.Fragment != "" ||
		strings.TrimPrefix(u.Path, "/") != strings.TrimPrefix(filepath.ToSlash(path), "/") {
		t.Fatalf("SQLite path changed: %q became %q", path, u)
	}
}
