package journal

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestSessionArchiveDetectsReplacementWithSameIDAndCount(t *testing.T) {
	s := openTest(t)
	ctx := t.Context()
	v := fixtureSession(1, time.Now().In(time.FixedZone("fixture", 5*3600+45*60)))
	if err := s.SaveSession(ctx, v); err != nil {
		t.Fatal(err)
	}
	rows, err := s.SessionArchive(ctx)
	if err != nil || len(rows) != 1 || rows[0].Origin != v.Plan.Origin || !rows[0].Started.Equal(v.Started) {
		t.Fatal(rows, err)
	}
	if detail, err := s.InspectSession(ctx, rows[0]); err != nil || len(detail.Stages) != 2 {
		t.Fatal(detail, err)
	}
	if err := s.DeleteSession(ctx, v.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.InspectSession(ctx, rows[0]); !errors.Is(err, ErrSessionsChanged) {
		t.Fatal(err)
	}
	// Keep every visible column the same but change the stored evidence.
	v.Plan.LongTCP = true
	if err := s.SaveSession(ctx, v); err != nil {
		t.Fatal(err)
	}
	if _, err := s.InspectSession(ctx, rows[0]); !errors.Is(err, ErrSessionsChanged) {
		t.Fatal(err)
	}
	if err := s.DeleteReviewedSession(ctx, rows[0]); !errors.Is(err, ErrSessionsChanged) {
		t.Fatal(err)
	}
	if err := s.ClearReviewedSessions(ctx, rows); !errors.Is(err, ErrSessionsChanged) {
		t.Fatal(err)
	}
	fresh, err := s.SessionArchive(ctx)
	if err != nil || len(fresh) != 1 {
		t.Fatal(fresh, err)
	}
	if err := s.DeleteReviewedSession(ctx, fresh[0]); err != nil {
		t.Fatal(err)
	}
}

func TestSessionArchiveRequiresExactListForClear(t *testing.T) {
	s := openTest(t)
	ctx := t.Context()
	for i := 0; i < 2; i++ {
		if err := s.SaveSession(ctx, fixtureSession(11+i, time.Now())); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := s.SessionArchive(ctx)
	if err != nil || len(rows) != 2 {
		t.Fatal(rows, err)
	}
	for _, stale := range [][]SavedSession{nil, rows[:1], {rows[0], rows[0]}} {
		if err := s.ClearReviewedSessions(ctx, stale); !errors.Is(err, ErrSessionsChanged) {
			t.Fatal(err)
		}
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if err := s.ClearReviewedSessions(canceled, rows); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := s.Insert(ctx, []Record{sample("HTTP", "https://sample.test", "OK")}); err != nil {
		t.Fatal(err)
	}
	if err := s.ClearReviewedSessions(ctx, rows); err != nil {
		t.Fatal(err)
	}
	if n, err := s.Count(ctx); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	if remaining, err := s.SessionArchive(ctx); err != nil || len(remaining) != 0 {
		t.Fatal(remaining, err)
	}
}
