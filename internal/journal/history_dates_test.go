package journal

import (
	"encoding/json"
	"os"
	"testing"
	"time"
)

func TestHistoryDateEdgesPinnedInExports(t *testing.T) {
	s, ctx := openTest(t), t.Context()
	since := time.Now().UTC().Truncate(24*time.Hour).AddDate(0, 0, -2)
	until := since.Add(23 * time.Hour)
	var records []Record
	add := func(at time.Time, target string) {
		r := sample("Diagnostics", target, "OK")
		r.At, r.HTTPStatus = at, 204
		records = append(records, r)
	}
	add(since.Add(-time.Millisecond), "too-soon.test")
	add(since, "first.test")
	for i := range PageSize {
		add(since.Add(time.Duration(i+1)*time.Minute), "middle.test")
	}
	add(until.Add(-time.Millisecond), "last.test")
	add(until, "too-late.test")
	if _, err := s.Insert(ctx, records); err != nil {
		t.Fatal(err)
	}
	filter := Filter{Since: since, Until: until, HTTP: HTTPRange{First: 204, Last: 204}}
	p, err := s.History(ctx, filter)
	if err != nil || p.Matched != PageSize+2 || !p.HasNext || p.Records[0].Target != "last.test" {
		t.Fatal(err, p.Matched)
	}
	later := sample("Diagnostics", "inserted-later.test", "OK")
	later.At, later.HTTPStatus = since.Add(time.Hour), 204
	if _, err = s.Insert(ctx, []Record{later}); err != nil {
		t.Fatal(err)
	}
	filter = p.Filter
	filter.BeforeID = p.Records[PageSize-1].ID
	p, err = s.History(ctx, filter)
	if err != nil || p.Matched != PageSize+2 || len(p.Records) != 2 || p.Records[1].Target != "first.test" {
		t.Fatal(err, p.Matched)
	}
	for scope, want := range map[ExportScope]int{ExportLatest: PageSize + 2, ExportPage: 2, ExportAll: PageSize + 2} {
		selection := p.ExportFilter(scope)
		if !selection.Since.Equal(since) || !selection.Until.Equal(until) {
			t.Fatal("selection dropped date bounds")
		}
		for _, summary := range []bool{false, true} {
			selection.SummaryOnly = summary
			path, err := s.ExportHistory(ctx, "json", selection)
			if err != nil {
				t.Fatal(err)
			}
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if summary {
				var report historySummary
				if err := json.Unmarshal(raw, &report); err != nil || report.Selected != want {
					t.Fatal(err, report.Selected)
				}
				continue
			}
			var report struct{ Records []Record }
			if err := json.Unmarshal(raw, &report); err != nil || len(report.Records) != want {
				t.Fatal(err, len(report.Records))
			}
			for _, r := range report.Records {
				if r.At.Before(since) || !r.At.Before(until) || r.Target == "inserted-later.test" {
					t.Fatal("range drift", r)
				}
			}
		}
	}
}
