//go:build endurance

package journal

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mattn/go-sqlite3"
	"netscope/internal/session"
)

const faultBackup = "netscope-incoming.json"

func prepareFaultRestore(t *testing.T, s *Store) BackupPreview {
	t.Helper()
	ctx := t.Context()
	p := DefaultPreferences()
	p.SaveHistory = false
	if err := s.SetPreferences(ctx, p); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddTask(ctx, Task{Name: "original", Kind: "TCP", Target: "localhost:443", IntervalSec: 60, SlowMS: 500}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddPreset(ctx, TargetPreset{Name: "original", Origin: "https://original.test"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Insert(ctx, []Record{sample("DNS", "original.test", "OK")}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if err := s.SaveSession(ctx, fixtureSession(1, now)); err != nil {
		t.Fatal(err)
	}
	// A different value in every table makes partial changes observable.
	incoming := Snapshot{Schema: 4, Created: now, Retention: 7, Preferences: DefaultPreferences(),
		Sessions: []session.Session{fixtureSession(2, now)}}
	for i := 0; i < 128; i++ {
		r := sample("DNS", "replacement.test", "OK")
		r.ID, r.Note = int64(i+1), strings.Repeat("x", 3500)
		incoming.Records = append(incoming.Records, r)
	}
	data, err := json.Marshal(incoming)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(s.Dir, "backups")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, faultBackup), data, 0600); err != nil {
		t.Fatal(err)
	}
	preview, err := s.PreviewBackup(ctx, faultBackup)
	if err != nil {
		t.Fatal(err)
	}
	return preview
}

func checkFaultRecovery(t *testing.T, s *Store) {
	t.Helper()
	ctx := t.Context()
	if _, err := s.CheckStorage(ctx); err != nil {
		t.Fatal(err)
	}
	live, err := s.snapshot(ctx)
	if err != nil || live.Preferences.SaveHistory || live.Retention != 30 || len(live.Tasks) != 1 || len(live.Presets) != 1 ||
		len(live.Records) != 1 || live.Records[0].Target != "original.test" || len(live.Sessions) != 1 ||
		live.Sessions[0].ID != fixtureSession(1, time.Time{}).ID {
		t.Fatal("a partial restore became visible", err)
	}
	files, err := s.Backups()
	if err != nil || len(files) != 2 {
		t.Fatal("expected input and safety copy", files, err)
	}
	for _, name := range files {
		if !strings.HasPrefix(name, safetyBackupPrefix) {
			continue
		}
		safety, err := s.loadBackup(name)
		if err != nil {
			t.Fatal(err)
		}
		live.Created = safety.Created
		got, err1 := json.Marshal(live)
		want, err2 := json.Marshal(safety)
		if err1 != nil || err2 != nil || !bytes.Equal(got, want) {
			t.Fatal("database differs from original safety copy", err1, err2)
		}
		return
	}
	t.Fatal("safety copy missing")
}

func TestRestoreFullDatabase(t *testing.T) {
	s := openTest(t)
	ctx := t.Context()
	preview := prepareFaultRestore(t, s)
	// Limit only this temporary SQLite connection. Never fill the real volume.
	var pages int
	if err := s.db.QueryRowContext(ctx, "PRAGMA page_count").Scan(&pages); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx, fmt.Sprintf("PRAGMA max_page_count = %d", pages)); err != nil {
		t.Fatal(err)
	}
	_, err := s.RestorePreview(ctx, preview)
	var cause sqlite3.Error
	if !errors.As(err, &cause) || cause.Code != sqlite3.ErrFull {
		t.Fatalf("expected SQLITE_FULL, got %v", err)
	}
	checkFaultRecovery(t, s)
	if _, err := s.db.ExecContext(ctx, "PRAGMA max_page_count = 10000"); err != nil {
		t.Fatal(err)
	}
	preview, err = s.PreviewBackup(ctx, faultBackup)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.RestorePreview(ctx, preview); err != nil {
		t.Fatal(err)
	}
	if got, err := s.CheckStorage(ctx); err != nil || got.Counts != preview.Restored || got.Retention != 7 || !got.SaveHistory {
		t.Fatal("retry did not restore the reviewed data", got, err)
	}
}

const interruptedExit = 83

func TestRestoreInterruptedProcess(t *testing.T) {
	const marker = "NETSCOPE_TEST_INTERRUPT_RESTORE"
	if os.Getenv(marker) == "child" {
		// The parent supplies a new work directory. Refuse existing fixtures.
		if err := os.Mkdir("fixture", 0700); err != nil {
			t.Fatal(err)
		}
		dir, err := filepath.Abs("fixture")
		if err != nil {
			t.Fatal(err)
		}
		interruptRestore(t, dir)
		t.Fatal("restore did not reach the test interruption")
	}
	dir := t.TempDir()
	bin, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	child := exec.CommandContext(ctx, bin, "-test.run=^TestRestoreInterruptedProcess$", "-test.count=1")
	child.Dir = dir
	child.Env = append(child.Environ(), marker+"=child")
	out, err := child.CombinedOutput()
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) || exitErr.ExitCode() != interruptedExit {
		t.Fatalf("unexpected child result %v: %s", err, out)
	}
	dir = filepath.Join(dir, "fixture")
	if info, err := os.Stat(filepath.Join(dir, "history.sqlite3-journal")); err != nil || info.Size() < 512 {
		t.Fatal("interruption did not leave a rollback journal", err)
	}
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	checkFaultRecovery(t, s)
}

func interruptRestore(t *testing.T, dir string) {
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := t.Context()
	conn, err := s.db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// Exit inside the last table's INSERT, after earlier pages have spilled to
	// disk and before Commit. No Go defers or graceful shutdown can run.
	err = conn.Raw(func(raw any) error {
		return raw.(*sqlite3.SQLiteConn).RegisterFunc("stop_test_restore", func() int {
			os.Exit(interruptedExit)
			return 0
		}, false)
	})
	conn.Close()
	if err != nil {
		t.Fatal(err)
	}
	preview := prepareFaultRestore(t, s)
	if _, err := s.db.ExecContext(ctx, `PRAGMA cache_size=4;
		CREATE TEMP TRIGGER stop_restore BEFORE INSERT ON sessions
		BEGIN SELECT stop_test_restore(); END;`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RestorePreview(ctx, preview); err != nil {
		t.Fatal(err)
	}
}
