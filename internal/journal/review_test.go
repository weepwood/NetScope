package journal

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestReviewRejectsReplacedRowsWithSameCount(t *testing.T) {
	for _, client := range []string{"local", "other"} {
		for _, operation := range []string{"clear", "retention", "restore", "export"} {
			t.Run(client+"-"+operation, func(t *testing.T) {
				s := openTest(t)
				writer := s
				if client == "other" {
					var err error
					writer, err = Open(s.Dir)
					if err != nil {
						t.Fatal(err)
					}
					defer writer.Close()
				}
				ctx := t.Context()
				now := time.Now()
				r := sample("HTTP", "first.test", "OK")
				r.At = now.AddDate(0, 0, -14)
				if _, err := s.Insert(ctx, []Record{r}); err != nil {
					t.Fatal(err)
				}
				backup, err := s.Backup(ctx)
				if err != nil {
					t.Fatal(err)
				}
				preview, err := s.PreviewBackup(ctx, filepath.Base(backup))
				if err != nil {
					t.Fatal(err)
				}
				page, err := s.History(ctx, Filter{})
				if err != nil {
					t.Fatal(err)
				}
				retention, err := s.PreviewRetention(ctx, 7, now)
				if err != nil {
					t.Fatal(err)
				}
				// Change content without changing the row ID, counts or age.
				if _, err = writer.db.Exec("UPDATE records SET target='second.test'"); err != nil {
					t.Fatal(err)
				}
				switch operation {
				case "export":
					var path string
					path, err = s.ExportHistory(ctx, "json", page.ExportFilter(ExportAll))
					if path != "" {
						t.Fatal("export published a row that replaced the reviewed one")
					}
				case "clear":
					err = s.ClearReviewed(ctx, page.ClearReview)
				case "retention":
					_, err = s.ApplyRetention(ctx, retention)
				case "restore":
					var safety string
					safety, err = s.RestorePreview(ctx, preview)
					if safety != "" {
						t.Fatal("stale preview created an extra safety copy")
					}
				}
				want := ErrHistoryChanged
				if operation == "restore" {
					want = ErrBackupChanged
				}
				if !errors.Is(err, want) {
					t.Fatalf("stale %s accepted: %v", operation, err)
				}
				rows, err := s.Query(ctx, Filter{})
				if err != nil || len(rows) != 1 || rows[0].Target != "second.test" {
					t.Fatal(rows, err)
				}
			})
		}
	}
}

func TestExportReviewDoesNotRefillADeletedRowFromOlderHistory(t *testing.T) {
	s := openTest(t)
	ctx := t.Context()
	for range 11 {
		rows := make([]Record, 100)
		for i := range rows {
			rows[i] = sample("HTTP", "https://sample.test", "OK")
		}
		if _, err := s.Insert(ctx, rows); err != nil {
			t.Fatal(err)
		}
	}
	page, err := s.History(ctx, Filter{State: "OK"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.Exec("DELETE FROM records WHERE id = ?", page.Records[1].ID); err != nil {
		t.Fatal(err)
	}
	for _, scope := range []ExportScope{ExportLatest, ExportPage, ExportAll} {
		f := page.ExportFilter(scope)
		if path, err := s.ExportHistory(ctx, "csv", f); !errors.Is(err, ErrHistoryChanged) || path != "" {
			t.Errorf("scope %d substituted an older row: %s, %v", scope, path, err)
		}
	}
	entries, err := os.ReadDir(filepath.Join(s.Dir, "exports"))
	if err != nil || len(entries) != 0 {
		t.Fatal("stale selection left files on disk", len(entries), err)
	}
}
