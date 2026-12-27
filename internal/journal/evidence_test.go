package journal

import (
	"context"
	"errors"
	"slices"
	"testing"
)

func TestEvidenceSelectionOrderBoundsAndCancellation(t *testing.T) {
	s := openTest(t)
	rows, err := s.Insert(t.Context(), []Record{
		sample("DNS", "a.test", "OK"), sample("HTTP", "https://b.test", "Failed"),
		sample("TCP", "c.test port 123", "OK"),
	})
	if err != nil {
		t.Fatal(err)
	}
	var ids []int64
	err = s.VisitTargets(t.Context(), func(id int64, kind, target string) {
		want := rows[len(rows)-len(ids)-1]
		if kind != want.Kind || target != want.Target {
			t.Fatalf("unexpected target %q %q", kind, target)
		}
		ids = append(ids, id)
	})
	if err != nil || !slices.Equal(ids, []int64{3, 2, 1}) {
		t.Fatal(ids, err)
	}
	got, err := s.RecordsByID(t.Context(), []int64{2, 3, 1})
	if err != nil || len(got) != 3 || got[0].ID != 2 || got[1].ID != 3 || got[2].ID != 1 {
		t.Fatal(got, err)
	}
	for _, invalid := range [][]int64{{-1}, {0}, {2, 2}, make([]int64, PageSize+1)} {
		if got, err = s.RecordsByID(t.Context(), invalid); err == nil || len(got) != 0 {
			t.Fatal(invalid, got, err)
		}
	}
	if got, err = s.RecordsByID(t.Context(), []int64{1, 4}); !errors.Is(err, ErrHistoryChanged) || len(got) != 0 {
		t.Fatal(got, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	for _, selected := range [][]int64{nil, {1}} {
		if _, err := s.RecordsByID(ctx, selected); !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	}
	if err := s.VisitTargets(ctx, func(int64, string, string) { t.Error("unexpected callback") }); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
