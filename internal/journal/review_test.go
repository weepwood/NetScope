package journal

import (
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestReviewRejectsReplacedRowsWithSameCount(t *testing.T) {
	for _, client := range []string{"local", "other"} {
		for _, operation := range []string{"clear", "retention", "restore"} {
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
				case "clear":
					err = s.ClearReviewed(ctx, page.ClearReview)
				case "retention":
					err = s.ApplyRetention(ctx, retention)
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
