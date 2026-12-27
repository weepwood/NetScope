package journal

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestRetentionImpactCoversBothTablesAndHonorsPreviewTime(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	now := time.Now().Truncate(time.Millisecond)
	cutoff := now.AddDate(0, 0, -7)
	for i, at := range []time.Time{cutoff.Add(-time.Millisecond), cutoff, now} {
		r := sample("HTTP", "fixture.test", "OK")
		r.At = at
		if _, err := s.Insert(ctx, []Record{r}); err != nil {
			t.Fatal(err)
		}
		if err := s.SaveSession(ctx, fixtureSession(i+1, at)); err != nil {
			t.Fatal(err)
		}
	}
	p, err := s.PreviewRetention(ctx, 7, now)
	if err != nil || p.Records != 1 || p.Sessions != 1 {
		t.Fatal(p, err)
	}
	if n, err := s.Count(ctx); err != nil || n != 3 {
		t.Fatal(n, err)
	}
	if removed, err := s.ApplyRetention(ctx, p); err != nil || removed.Records != 1 || len(removed.SessionIDs) != 1 {
		t.Fatal(removed, err)
	}
	got, err := s.snapshot(ctx)
	if err != nil || got.Retention != 7 || len(got.Records) != 2 || len(got.Sessions) != 2 || !got.Records[0].At.Equal(cutoff) {
		t.Fatal(got, err)
	}
}

func TestRejectStaleDataClearsAndRetentionChanges(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	now := time.Now()
	p, err := s.PreviewRetention(ctx, 7, now)
	if err != nil {
		t.Fatal(err)
	}
	r := sample("TCP", "keep", "OK")
	r.At = now.AddDate(0, 0, -15)
	if _, err = s.Insert(ctx, []Record{r, r}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.ApplyRetention(ctx, p); !errors.Is(err, ErrHistoryChanged) {
		t.Fatal(err)
	}
	page, err := s.History(ctx, Filter{})
	if err != nil {
		t.Fatal(err)
	}
	stale := page.ClearReview
	stale.Total = 1
	if err = s.ClearReviewed(ctx, stale); !errors.Is(err, ErrHistoryChanged) {
		t.Fatal(err)
	}
	if n, err := s.Retention(ctx); err != nil || n != 30 {
		t.Fatal(n, err)
	}
	if n, err := s.Count(ctx); err != nil || n != 2 {
		t.Fatal(n, err)
	}
	if err = s.ClearReviewed(ctx, page.ClearReview); err != nil {
		t.Fatal(err)
	}
	if n, err := s.Count(ctx); err != nil || n != 0 {
		t.Fatal(n, err)
	}
}
