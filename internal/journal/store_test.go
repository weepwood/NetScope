package journal

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func openTest(t *testing.T) *Store {
	t.Helper()
	s, e := Open(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { s.Close() })
	return s
}
func sample(kind, target, state string) Record {
	return Record{At: time.Now(), Kind: kind, Target: target, Route: "Direct", State: state, Attempts: 1}
}

func requireLocalFile(t *testing.T, path string) {
	t.Helper()
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	if !info.Mode().IsRegular() {
		t.Fatalf("%s is not a regular file: %v", path, info.Mode())
	}
	if runtime.GOOS == "windows" {
		// FileMode reflects the read-only attribute on Windows. It cannot
		// describe the ACL inherited from the per-user application directory.
		f, err := os.OpenFile(path, os.O_RDWR, 0)
		if err != nil {
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
	} else if info.Mode().Perm() != 0600 {
		t.Fatalf("%s has permissions %v, want 0600", path, info.Mode())
	}
}

func TestPersistenceAndPermissions(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	s, e := Open(dir)
	if e != nil {
		t.Fatal(e)
	}
	task := Task{Name: "Local", Kind: "TCP", Target: "localhost:443", IntervalSec: 30, SlowMS: 1000}
	id, e := s.AddTask(ctx, task)
	if e != nil {
		t.Fatal(e)
	}
	r := sample("Monitor TCP", task.Target, "OK")
	r.TaskID = id
	r.Success = 1
	r.LatencyMS = MS(12 * time.Millisecond)
	if _, e = s.Insert(ctx, []Record{r}); e != nil {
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
	tasks, e := s.Tasks(ctx)
	if e != nil || len(tasks) != 1 || tasks[0].ID != id {
		t.Fatal(tasks, e)
	}
	rows, e := s.Series(ctx, id, 120)
	if e != nil || len(rows) != 1 || rows[0].LatencyMS == nil || *rows[0].LatencyMS != 12 {
		t.Fatal(rows, e)
	}
	requireLocalFile(t, filepath.Join(dir, "history.sqlite3"))
	if e = s.DeleteTask(ctx, tasks[0]); e != nil {
		t.Fatal(e)
	}
	rows, e = s.Series(ctx, id, 120)
	if e != nil || len(rows) != 1 {
		t.Fatal("deleted task lost history", rows, e)
	}
}
func TestTransactionRollbackAndNullableLatency(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	a := sample("DNS", "localhost", "OK")
	b := sample("DNS", "bad", "oops")
	if _, e := s.Insert(ctx, []Record{a, b}); e == nil {
		t.Fatal("invalid batch accepted")
	}
	n, e := s.Count(ctx)
	if e != nil || n != 0 {
		t.Fatal(n, e)
	}
	if _, e = s.Insert(ctx, []Record{a}); e != nil {
		t.Fatal(e)
	}
	r, e := s.Query(ctx, Filter{})
	if e != nil || len(r) != 1 || r[0].LatencyMS != nil {
		t.Fatal(r, e)
	}
}
func TestFiltersAndPagination(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	batch := []Record{}
	for i := 0; i < 57; i++ {
		batch = append(batch, sample("TCP", "example%_host", "OK"))
	}
	batch = append(batch, sample("HTTP", "other", "Failed"))
	if _, e := s.Insert(ctx, batch); e != nil {
		t.Fatal(e)
	}
	f := Filter{Search: "%_", Kind: "TCP", State: "OK", Limit: 50}
	p1, e := s.Query(ctx, f)
	if e != nil || len(p1) != 50 {
		t.Fatal(len(p1), e)
	}
	f.BeforeID = p1[49].ID
	p2, e := s.Query(ctx, f)
	if e != nil || len(p2) != 7 || p2[0].ID >= p1[49].ID {
		t.Fatal(p2, e)
	}
	r, e := s.Query(ctx, Filter{Search: "' OR 1=1 --"})
	if e != nil || len(r) != 0 {
		t.Fatal(r, e)
	}
}
func TestRetentionAndClear(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	a := sample("HTTP", "expired", "OK")
	a.At = time.Now().AddDate(0, 0, -9)
	b := sample("HTTP", "fresh", "OK")
	if _, e := s.Insert(ctx, []Record{a, b}); e != nil {
		t.Fatal(e)
	}
	if _, e := s.SetRetention(ctx, 7, time.Now()); e != nil {
		t.Fatal(e)
	}
	n, e := s.Count(ctx)
	if e != nil || n != 1 {
		t.Fatal(n, e)
	}
	days, e := s.Retention(ctx)
	if e != nil || days != 7 {
		t.Fatal(days, e)
	}
	if _, e = s.SetRetention(ctx, 0, time.Now()); e == nil {
		t.Fatal("invalid retention")
	}
	if e = s.Clear(ctx); e != nil {
		t.Fatal(e)
	}
	n, e = s.Count(ctx)
	if e != nil || n != 0 {
		t.Fatal(n, e)
	}
}
func TestRecordCap(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	// Fill with one direct transaction, then exercise the production insert/prune.
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		t.Fatal(e)
	}
	q, e := tx.Prepare("INSERT INTO records(at_ms,kind,target,route,state,task_id,http_status,attempts,success,note,anomaly) VALUES(?,'TCP','local','Direct','OK',0,0,1,1,'','')")
	if e != nil {
		t.Fatal(e)
	}
	for i := 0; i < MaxRecords; i++ {
		if _, e = q.Exec(time.Now().UnixMilli()); e != nil {
			t.Fatal(e)
		}
	}
	q.Close()
	if e = tx.Commit(); e != nil {
		t.Fatal(e)
	}
	if _, e = s.Insert(ctx, []Record{sample("TCP", "new", "OK")}); e != nil {
		t.Fatal(e)
	}
	n, e := s.Count(ctx)
	if e != nil || n != MaxRecords {
		t.Fatal(n, e)
	}
	r, e := s.Query(ctx, Filter{Limit: 1})
	if e != nil || r[0].Target != "new" {
		t.Fatal(r, e)
	}
}
func TestAnomaliesAndRecovery(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	id, e := s.AddTask(ctx, Task{Name: "x", Kind: "TCP", Target: "localhost:443", IntervalSec: 30, SlowMS: 100})
	if e != nil {
		t.Fatal(e)
	}
	for i, state := range []string{"Failed", "Canceled", "Failed", "Failed", "Failed", "OK", "OK"} {
		r := sample("Monitor TCP", "localhost:443", state)
		r.TaskID = id
		if state == "OK" {
			r.Success = 1
			r.LatencyMS = MS(150 * time.Millisecond)
		}
		if state == "Canceled" {
			r.Attempts = 0
		}
		rs, e := s.Insert(ctx, []Record{r})
		if e != nil {
			t.Fatal(e)
		}
		want := ""
		if i == 3 {
			want = "3 consecutive failures"
		}
		if i == 5 {
			want = "Recovered; Slow response"
		}
		if i == 6 {
			want = "Slow response"
		}
		if rs[0].Anomaly != want {
			t.Fatalf("%d got %q want %q", i, rs[0].Anomaly, want)
		}
	}
}
func TestExportsAndFormulaEscape(t *testing.T) {
	s := openTest(t)
	r := sample("DNS", "=HYPERLINK(1)", "OK")
	r.Note = "<script>|x\n"
	for _, format := range []string{"json", "csv", "md"} {
		path, e := s.Export(format, []Record{r})
		if e != nil {
			t.Fatal(e)
		}
		if filepath.Ext(path) != "."+format {
			t.Fatal(path)
		}
		b, e := os.ReadFile(path)
		if e != nil {
			t.Fatal(e)
		}
		switch format {
		case "json":
			var v struct {
				Schema  int
				Records []Record
			}
			if e = json.Unmarshal(b, &v); e != nil || v.Schema != 1 || len(v.Records) != 1 {
				t.Fatal(e, v)
			}
		case "csv":
			v, e := csv.NewReader(bytes.NewReader(b)).ReadAll()
			if e != nil || len(v) != 2 || v[1][2] != " '=HYPERLINK(1)"[1:] {
				t.Fatal(v, e)
			}
		case "md":
			if strings.Contains(string(b), "<script>") || !strings.Contains(string(b), "\\|") {
				t.Fatal(string(b))
			}
		}
		requireLocalFile(t, path)
	}
}
func TestRejectFutureSchema(t *testing.T) {
	dir := t.TempDir()
	db, e := sql.Open("sqlite3", filepath.Join(dir, "history.sqlite3"))
	if e != nil {
		t.Fatal(e)
	}
	if _, e = db.Exec("PRAGMA user_version=99"); e != nil {
		t.Fatal(e)
	}
	db.Close()
	s, e := Open(dir)
	if e == nil {
		s.Close()
		t.Fatal("future schema overwritten")
	}
}
