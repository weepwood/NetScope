package journal

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCheckStorageIsReadOnly(t *testing.T) {
	s := openTest(t)
	ctx := t.Context()
	if _, err := s.Insert(ctx, []Record{sample("DNS", "private.test", "OK")}); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveSession(ctx, fixtureSession(1, time.Now())); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddTask(ctx, Task{Name: "fixture", Kind: "TCP", Target: "localhost:443", IntervalSec: 30, SlowMS: 200}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(s.Dir, "history.sqlite3")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.CheckStorage(ctx)
	if err != nil || got.At.IsZero() || got.Counts != (DataCounts{Records: 1, Sessions: 1, Tasks: 1}) ||
		got.Bytes != int64(len(before)) || got.Schema != 4 || got.Retention != 30 || !got.SaveHistory {
		t.Fatal(got, err)
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("check changed the database", err)
	}
	if names, err := os.ReadDir(s.Dir); err != nil || len(names) != 1 {
		t.Fatal(names, err)
	}
}

func TestCheckStorageRejectsMissingHistorySetting(t *testing.T) {
	s := openTest(t)
	ctx := t.Context()
	p := DefaultPreferences()
	p.SaveHistory = false
	if err := s.SetPreferences(ctx, p); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec("DELETE FROM settings WHERE key='save_history'"); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Preferences(ctx); err == nil || got.SaveHistory {
		t.Fatal("missing privacy choice treated as consent", got, err)
	}
	if _, err := s.CheckStorage(ctx); err == nil {
		t.Fatal("partial settings accepted")
	}
	if err := s.SetPreferences(ctx, p); err != nil {
		t.Fatal(err)
	}
	if got, err := s.CheckStorage(ctx); err != nil || got.SaveHistory {
		t.Fatal(got, err)
	}
	if _, err := s.db.Exec("INSERT INTO sessions(id, at_ms, evidence) VALUES('invalid', 1, '{}')"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CheckStorage(ctx); err == nil {
		t.Fatal("invalid stored session accepted")
	}
	var count int
	if err := s.db.QueryRow("SELECT count(*) FROM sessions").Scan(&count); err != nil || count != 1 {
		t.Fatal("invalid record changed during check", count, err)
	}
}

func TestCanceledOpenAndCheck(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	dir := filepath.Join(t.TempDir(), "new")
	if _, err := OpenContext(ctx, dir); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("canceled open created a directory", err)
	}
	if _, err := openTest(t).CheckStorage(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
