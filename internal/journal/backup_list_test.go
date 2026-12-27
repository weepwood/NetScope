package journal

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestBackupsFindEveryFileByModificationTime(t *testing.T) {
	s := openTest(t)
	dir := filepath.Join(s.Dir, "backups")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	// Filenames and modification times intentionally run in opposite directions.
	for i := 0; i < 135; i++ {
		name := filepath.Join(dir, fmt.Sprintf("netscope-%03d.json", i))
		if err := os.WriteFile(name, []byte("not a JSON backup"), 0600); err != nil {
			t.Fatal(err)
		}
		stamp := time.Unix(1760000000-int64(i)*10, 0)
		if err := os.Chtimes(name, stamp, stamp); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"netscope-writing.tmp", "other.json", "netscope.json"} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(dir, "netscope-directory.json"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(dir, "netscope-001.json"), filepath.Join(dir, "netscope-link.json")); err != nil {
		t.Log("symlink fixture unavailable:", err)
	}
	names, err := s.Backups()
	if err != nil || len(names) != 135 {
		t.Fatalf("listed %d of 135 backups: %v", len(names), err)
	}
	for i, name := range names {
		if name != fmt.Sprintf("netscope-%03d.json", i) {
			t.Fatalf("wrong modification order: index %d = %s", i, name)
		}
	}
	if _, err := s.PreviewBackup(t.Context(), names[0]); err == nil {
		t.Fatal("listing incorrectly treated as validation")
	}
}

func TestBackupMetadataBoundaries(t *testing.T) {
	for _, bad := range []string{"netscope-../bad.json", "netscope-\n.json", "netscope-a/b.json", "other.json"} {
		if isBackupName(bad) {
			t.Fatalf("invalid backup name accepted: %q", bad)
		}
	}
	if !(BackupInfo{Bytes: maxBackupBytes}).CanPreview() || (BackupInfo{Bytes: maxBackupBytes + 1}).CanPreview() || (BackupInfo{}).CanPreview() {
		t.Fatal("inconsistent size limits")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := openTest(t).ListBackups(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
