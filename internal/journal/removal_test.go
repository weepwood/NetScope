package journal

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestRemoveReviewedExactSubsetAndRollback(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	one := sample("HTTP", "https://one.test", "OK")
	one.LatencyMS = MS(1300 * time.Microsecond)
	two := sample("DNS", "two.test", "Failed")
	keep := sample("HTTP", "https://keep.test", "OK")
	if _, err := s.Insert(ctx, []Record{keep, one, two}); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveSession(ctx, fixtureSession(1, time.Now())); err != nil {
		t.Fatal(err)
	}
	page := func() HistoryPage {
		t.Helper()
		p, err := s.History(ctx, Filter{})
		if err != nil || p.Total != 3 {
			t.Fatalf("wanted three intact rows, got %d, %v", p.Total, err)
		}
		return p
	}
	for _, change := range []string{"empty", "oversized", "duplicate", "missing", "latency", "content", "same-count"} {
		p := page()
		rows := p.Records[:2]
		switch change {
		case "empty":
			rows = nil
		case "oversized":
			rows = make([]Record, PageSize+1)
		case "duplicate":
			rows[1] = rows[0]
		case "missing":
			rows[1].ID = 900
		case "latency":
			rows[1].LatencyMS = nil
		case "content":
			rows[1].Note = "unsaved"
		case "same-count":
			if _, err := s.db.ExecContext(ctx, "UPDATE records SET note='changed' WHERE id=?", p.Records[2].ID); err != nil {
				t.Fatal(err)
			}
		}
		if err := s.RemoveReviewed(ctx, p.ClearReview, rows); !errors.Is(err, ErrHistoryChanged) {
			t.Fatalf("%s: %v", change, err)
		}
	}
	p := page()
	if _, err := s.db.ExecContext(ctx, "CREATE TEMP TRIGGER protect BEFORE DELETE ON records WHEN old.kind='HTTP' BEGIN SELECT RAISE(IGNORE); END"); err != nil {
		t.Fatal(err)
	}
	if err := s.RemoveReviewed(ctx, p.ClearReview, p.Records[:2]); !errors.Is(err, ErrHistoryChanged) {
		t.Fatal(err)
	}
	if err := s.ClearReviewed(ctx, page().ClearReview); !errors.Is(err, ErrHistoryChanged) {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx, "DROP TRIGGER protect"); err != nil {
		t.Fatal(err)
	}
	p = page()
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if err := s.RemoveReviewed(cancelled, p.ClearReview, p.Records); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	p = page()
	if err := s.RemoveReviewed(ctx, p.ClearReview, p.Records[:2]); err != nil {
		t.Fatal(err)
	}
	data, err := s.snapshot(ctx)
	if err != nil || len(data.Records) != 1 || data.Records[0].Target != keep.Target || len(data.Sessions) != 1 {
		t.Fatal("wrong data retained", err)
	}
}

func TestRemoveReviewedPageNeverBackfills(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	var rows []Record
	for range PageSize + 2 {
		rows = append(rows, sample("DNS", "example.test", "OK"))
	}
	rows = append(rows, sample("HTTP", "https://keep.test", "OK"))
	if _, err := s.Insert(ctx, rows); err != nil {
		t.Fatal(err)
	}
	p, err := s.History(ctx, Filter{Kind: "DNS"})
	if err != nil || len(p.Records) != PageSize {
		t.Fatal(err)
	}
	if err = s.RemoveReviewed(ctx, p.ClearReview, p.Records); err != nil {
		t.Fatal(err)
	}
	remaining, err := s.History(ctx, Filter{})
	if err != nil || remaining.Total != 3 || remaining.Records[0].Kind != "HTTP" || remaining.Records[1].ID != 2 {
		t.Fatal(remaining, err)
	}
	if err = s.RemoveReviewed(ctx, p.ClearReview, p.Records); !errors.Is(err, ErrHistoryChanged) {
		t.Fatal(err)
	}
}
