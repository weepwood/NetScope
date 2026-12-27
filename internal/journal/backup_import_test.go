package journal

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestImportBackupIsIndependentOfSource(t *testing.T) {
	ctx := t.Context()
	source, destination := openTest(t), openTest(t)
	if _, err := source.Insert(ctx, []Record{sample("TCP", "import.local", "OK")}); err != nil {
		t.Fatal(err)
	}
	original, err := source.Backup(ctx)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(original)
	if err != nil {
		t.Fatal(err)
	}
	raw = append(raw, ' ', '\n')
	external := filepath.Join(t.TempDir(), "工作区 另存.JSON")
	if err := os.WriteFile(external, raw, 0600); err != nil {
		t.Fatal(err)
	}

	copied, err := destination.ImportBackup(ctx, external)
	if err != nil {
		t.Fatal(err)
	}
	requireLocalFile(t, copied)
	for _, path := range []string{external, copied} {
		got, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(got, raw) {
			t.Fatal("source changed or copy was incomplete", err)
		}
	}
	if n, err := destination.Count(ctx); err != nil || n != 0 {
		t.Fatal("import replaced data", n, err)
	}
	if err := os.Remove(external); err != nil {
		t.Fatal(err)
	}
	files, err := destination.ListBackups(ctx)
	if err != nil || len(files) != 1 || !files[0].IsImported() || files[0].Name != filepath.Base(copied) {
		t.Fatal(files, err)
	}
	preview, err := destination.PreviewBackup(ctx, files[0].Name)
	if err != nil || preview.Current.Records != 0 || preview.Restored.Records != 1 {
		t.Fatal(preview, err)
	}
	if safety, err := destination.RestorePreview(ctx, preview); err != nil || safety == "" {
		t.Fatal("restore", safety, err)
	}
	if rows, err := destination.Query(ctx, Filter{}); err != nil || len(rows) != 1 || rows[0].Target != "import.local" {
		t.Fatal(rows, err)
	}
}

func TestImportBackupRejectsInvalidFilesWithoutLeavingCopies(t *testing.T) {
	s := openTest(t)
	source, err := openTest(t).Backup(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(source)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	fail := func(path string) {
		t.Helper()
		if copy, err := s.ImportBackup(t.Context(), path); err == nil || copy != "" {
			t.Fatal("accepted", path)
		}
	}
	fail("relative.json")
	for name, data := range map[string][]byte{
		"not-a-backup.json": []byte("[]"),
		"not-json.txt":      raw,
		"empty.json":        nil,
		"extra.json":        append(raw, ' ', '{', '}'),
		"broken.json":       raw[:len(raw)/2],
	} {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		fail(path)
	}
	link := filepath.Join(dir, "link.json")
	if err := os.Symlink(source, link); err == nil {
		fail(link)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := s.ImportBackup(ctx, source); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	files, err := os.ReadDir(filepath.Join(s.Dir, "backups"))
	if err != nil || len(files) != 0 {
		t.Fatal("leftover local files", files, err)
	}
}
