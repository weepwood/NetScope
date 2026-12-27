package journal

import (
	"encoding/json"
	"os"
	"testing"
	"time"
)

func TestRowsRetainIndependentDurationsIncludingNullAndZero(t *testing.T) {
	s := openTest(t)
	ctx := t.Context()
	rows := make([]Record, 64)
	for i := range rows {
		rows[i] = sample("HTTP", "https://example.test", "OK")
		if i%3 != 1 {
			rows[i].LatencyMS = MS(time.Duration(i) * time.Millisecond)
		}
	}
	if _, err := s.Insert(ctx, rows); err != nil {
		t.Fatal(err)
	}
	check := func(label string, got []Record, count int, err error) {
		t.Helper()
		if err != nil || len(got) != count {
			t.Fatal(label, len(got), err)
		}
		for _, r := range got {
			i := r.ID - 1
			if i%3 == 1 {
				if r.LatencyMS != nil {
					t.Fatalf("%s: missing latency was replaced, row %d", label, r.ID)
				}
			} else if r.LatencyMS == nil || *r.LatencyMS != float64(i) {
				t.Fatalf("%s: row %d does not own its duration", label, r.ID)
			}
		}
	}
	page, err := s.History(ctx, Filter{})
	check("history", page.Records, PageSize, err)
	selected, err := s.RecordsByID(ctx, []int64{2, 3, 1, 64, 4})
	check("pinned", selected, 5, err)
	snapshot, err := s.snapshot(ctx)
	check("backup", snapshot.Records, len(rows), err)
	path, err := s.ExportHistory(ctx, "json", page.ExportFilter(ExportAll))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var data struct{ Records []Record }
	if err := json.Unmarshal(raw, &data); err != nil {
		t.Fatal(err)
	}
	check("export", data.Records, len(rows), nil)
}
