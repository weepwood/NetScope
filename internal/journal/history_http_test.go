package journal

import (
	"bytes"
	"encoding/json"
	"os"
	"testing"
)

func TestHTTPRangeOnPinnedPagesAndExports(t *testing.T) {
	s, ctx := openTest(t), t.Context()
	var rows []Record
	for i := 0; i < 53; i++ {
		v := sample("Diagnostics", "selected.test", "OK")
		v.HTTPStatus = 503
		rows = append(rows, v)
	}
	for _, code := range []int{0, 100, 204, 399, 400, 499, 500, 599} {
		v := sample("Diagnostics", "boundary.test", "Failed")
		v.HTTPStatus = code
		rows = append(rows, v)
	}
	if _, err := s.Insert(ctx, rows); err != nil {
		t.Fatal(err)
	}
	for codes, want := range map[HTTPRange]int{
		{}: 61, {100, 599}: 60, {503, 503}: 53, {500, 599}: 55, {400, 599}: 57, {100, 199}: 1,
		{400, 0}: 0, {0, 599}: 0, {503, 502}: 0, {100, 600}: 0,
	} {
		p, err := s.History(ctx, Filter{HTTP: codes})
		if err != nil || p.Matched != want {
			t.Fatalf("%+v matched %d want %d: %v", codes, p.Matched, want, err)
		}
	}
	f := Filter{HTTP: HTTPRange{400, 599}, Search: "selected", Kind: "Diagnostics", State: "OK"}
	p, err := s.History(ctx, f)
	if err != nil || !p.HasNext || len(p.Records) != PageSize || p.Matched != 53 {
		t.Fatal(err, p.Matched)
	}
	f = p.Filter
	f.BeforeID = p.Records[PageSize-1].ID
	p, err = s.History(ctx, f)
	if err != nil || p.HasNext || len(p.Records) != 3 || p.OK != 53 {
		t.Fatal(err, p.Matched)
	}
	later := sample("Diagnostics", "selected-later.test", "OK")
	later.HTTPStatus = 503
	if _, err := s.Insert(ctx, []Record{later}); err != nil {
		t.Fatal(err)
	}
	for scope, want := range map[ExportScope]int{ExportPage: 3, ExportLatest: 53, ExportAll: 53} {
		sel := p.ExportFilter(scope)
		if sel.HTTP != f.HTTP {
			t.Fatal("HTTP filter missing from selection")
		}
		for _, summary := range []bool{false, true} {
			sel.SummaryOnly = summary
			path, err := s.ExportHistory(ctx, "json", sel)
			if err != nil {
				t.Fatal(err)
			}
			raw, err := os.ReadFile(path)
			if err != nil || bytes.Contains(raw, []byte("later")) {
				t.Fatal("snapshot drift", err)
			}
			if summary {
				var out historySummary
				if err := json.Unmarshal(raw, &out); err != nil || out.Selected != want || bytes.Contains(raw, []byte("503")) || bytes.Contains(raw, []byte("selected.test")) {
					t.Fatalf("summary %s, %v", raw, err)
				}
			} else {
				var out struct{ Records []Record }
				if err := json.Unmarshal(raw, &out); err != nil || len(out.Records) != want {
					t.Fatal(len(out.Records), err)
				}
				for _, v := range out.Records {
					if v.HTTPStatus != 503 {
						t.Fatal(v)
					}
				}
			}
		}
	}
}
