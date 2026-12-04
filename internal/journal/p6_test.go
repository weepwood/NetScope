package journal

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestBackupRequiredFieldsAndDuplicate(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	if _, e := s.Insert(ctx, []Record{sample("DNS", "preserve", "OK")}); e != nil {
		t.Fatal(e)
	}
	p, e := s.Backup(ctx)
	if e != nil {
		t.Fatal(e)
	}
	b, e := os.ReadFile(p)
	if e != nil {
		t.Fatal(e)
	}
	var obj map[string]json.RawMessage
	if e = json.Unmarshal(b, &obj); e != nil {
		t.Fatal(e)
	}
	for _, field := range []string{"Records", "Tasks", "Preferences"} {
		clone := map[string]json.RawMessage{}
		for k, v := range obj {
			clone[k] = v
		}
		delete(clone, field)
		raw, _ := json.Marshal(clone)
		name := "netscope-missing-" + field + ".json"
		if e = os.WriteFile(filepath.Join(s.Dir, "backups", name), raw, 0600); e != nil {
			t.Fatal(e)
		}
		if _, e = s.Restore(ctx, name); e == nil {
			t.Fatal("missing field accepted", field)
		}
	}
	raw := strings.TrimSpace(string(b))
	raw = strings.TrimSuffix(raw, "}") + `,"Schema":1}`
	name := "netscope-duplicate.json"
	if e = os.WriteFile(filepath.Join(s.Dir, "backups", name), []byte(raw), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = s.Restore(ctx, name); e == nil {
		t.Fatal("duplicate field accepted")
	}
	if n, e := s.Count(ctx); e != nil || n != 1 {
		t.Fatal(n, e)
	}
}
func TestBackupArrayBoundAndCanceled(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	p, e := s.Backup(ctx)
	if e != nil {
		t.Fatal(e)
	}
	b, e := s.loadBackup(filepath.Base(p))
	if e != nil {
		t.Fatal(e)
	}
	b.Tasks = make([]Task, MaxTasks+1)
	raw, e := json.Marshal(b)
	if e != nil {
		t.Fatal(e)
	}
	name := "netscope-too-many.json"
	if e = os.WriteFile(filepath.Join(s.Dir, "backups", name), raw, 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = s.Restore(ctx, name); e == nil {
		t.Fatal("array over limit accepted")
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, e = s.Restore(canceled, filepath.Base(p)); e == nil {
		t.Fatal("canceled restore accepted")
	}
	if _, e = s.Backup(canceled); e == nil {
		t.Fatal("canceled backup accepted")
	}
}
func TestMonitorTargetsValidatedAtStoreBoundary(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	for _, target := range []string{"http://user:secret@localhost/health", "http://localhost/?token=secret", "http://localhost:99999", "http://localhost/#fragment"} {
		if _, e := s.AddTask(ctx, Task{Name: "test", Kind: "HTTP", Target: target, IntervalSec: 30, SlowMS: 1000}); e == nil {
			t.Fatal("invalid target", target)
		}
	}
	if _, e := s.AddTask(ctx, Task{Name: "test", Kind: "TCP", Target: "localhost:0", IntervalSec: 30, SlowMS: 1000}); e == nil {
		t.Fatal("invalid port")
	}
	if _, e := s.AddTask(ctx, Task{Name: "test", Kind: "TCP", Target: "[::1]:443", IntervalSec: 30, SlowMS: 1000}); e != nil {
		t.Fatal(e)
	}
}
func TestBoundedBackupWriter(t *testing.T) {
	var b strings.Builder
	w := backupWriter{ctx: context.Background(), w: &b, left: 4}
	if n, e := w.Write([]byte("1234")); e != nil || n != 4 {
		t.Fatal(n, e)
	}
	if _, e := w.Write([]byte("5")); e == nil || b.String() != "1234" {
		t.Fatal("overflow")
	}
	ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()
	w = backupWriter{ctx: ctx, w: &b, left: 100}
	if _, e := w.Write([]byte("x")); e == nil {
		t.Fatal("deadline not respected")
	}
}
