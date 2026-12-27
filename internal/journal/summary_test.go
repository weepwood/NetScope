package journal

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestSummaryExportHasOnlyKnownLabelsAndCounts(t *testing.T) {
	s := openTest(t)
	ctx := t.Context()
	var records []Record
	for i, state := range []string{"OK", "Failed", "Partial", "Canceled", "Unavailable", "OK", "Failed"} {
		kind := "HTTP"
		if i >= 5 {
			// A custom label must not leak free-form text or become a spreadsheet formula.
			kind = []string{"=PRIVATE-1", "PRIVATE-2"}[i-5]
		}
		r := sample(kind, "https://private.test", state)
		r.Route, r.Note, r.Anomaly = "10.55.66.77", "private-search", "private-anomaly"
		r.HTTPStatus = 418
		records = append(records, r)
	}
	records = append(records, sample("DNS", "excluded.test", "OK"))
	if _, err := s.Insert(ctx, records); err != nil {
		t.Fatal(err)
	}
	p, err := s.History(ctx, Filter{Search: "private-search"})
	if err != nil {
		t.Fatal(err)
	}
	f := p.ExportFilter(ExportAll)
	f.SummaryOnly = true
	want := historySummary{Schema: 1, Selected: 7, ByKind: []kindCounts{
		{Kind: "HTTP", Total: 5, OK: 1, Failed: 1, Partial: 1, Canceled: 1, Unavailable: 1},
		{Kind: "Other", Total: 2, OK: 1, Failed: 1},
	}}
	for _, format := range []string{"json", "csv", "md"} {
		path, err := s.ExportHistory(ctx, format, f)
		if err != nil || !strings.HasPrefix(filepath.Base(path), "netscope-summary-") {
			t.Fatal(path, err)
		}
		requireLocalFile(t, path)
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, omitted := range []string{"private", "excluded", "10.55.66.77", "418", "timestamp", "time_utc", "target", "route", "anomaly", "TaskID", "Records", "LatencyMS", "://"} {
			if bytes.Contains(bytes.ToLower(raw), bytes.ToLower([]byte(omitted))) {
				t.Fatalf("%s summary contained %q", format, omitted)
			}
		}
		switch format {
		case "json":
			var got historySummary
			decoder := json.NewDecoder(bytes.NewReader(raw))
			decoder.DisallowUnknownFields()
			if err := decoder.Decode(&got); err != nil || !reflect.DeepEqual(want, got) {
				t.Fatal(got, err)
			}
		case "csv":
			rows, err := csv.NewReader(bytes.NewReader(raw)).ReadAll()
			if err != nil || len(rows) != 3 || strings.Join(rows[0], ",") != "kind,total,ok,failed,partial,canceled,unavailable" ||
				strings.Join(rows[1], ",") != "HTTP,5,1,1,1,1,1" || strings.Join(rows[2], ",") != "Other,2,1,1,0,0,0" {
				t.Fatal(rows, err)
			}
		case "md":
			if !strings.Contains(string(raw), "| HTTP | 5 | 1 | 1 | 1 | 1 | 1 |\n| Other | 2 | 1 | 1 | 0 | 0 | 0 |") {
				t.Fatal(string(raw))
			}
		}
	}
	if _, err := s.db.Exec("UPDATE records SET note='changed' WHERE id=1"); err != nil {
		t.Fatal(err)
	}
	if path, err := s.ExportHistory(ctx, "csv", f); !errors.Is(err, ErrHistoryChanged) || path != "" {
		t.Fatal("summary ignored stale review", path, err)
	}
}

func TestSummaryAppliesRangeBeforeGrouping(t *testing.T) {
	s := openTest(t)
	for batch := range 11 {
		rows := make([]Record, 100)
		for i := range rows {
			kind := "TCP"
			if batch == 0 || (batch == 10 && i < 50) {
				kind = "DNS"
			}
			rows[i] = sample(kind, "hidden.test", "OK")
		}
		if _, err := s.Insert(t.Context(), rows); err != nil {
			t.Fatal(err)
		}
	}
	p, err := s.History(t.Context(), Filter{})
	if err != nil || len(p.Records) != 50 {
		t.Fatal(err)
	}
	p.Filter.BeforeID = p.Records[49].ID
	p, err = s.History(t.Context(), p.Filter)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Insert(t.Context(), []Record{sample("ICMP", "late.test", "OK")}); err != nil {
		t.Fatal(err)
	}
	for _, item := range []struct {
		scope  ExportScope
		n, dns int
	}{{ExportLatest, 1000, 50}, {ExportPage, 50, 50}, {ExportAll, 1100, 150}} {
		f := p.ExportFilter(item.scope)
		f.SummaryOnly = true
		path, err := s.ExportHistory(t.Context(), "json", f)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var got historySummary
		if err := json.Unmarshal(raw, &got); err != nil {
			t.Fatal(err)
		}
		counts := make(map[string]int)
		for _, v := range got.ByKind {
			counts[v.Kind] = v.Total
		}
		if got.Selected != item.n || counts["DNS"] != item.dns || counts["TCP"] != item.n-item.dns || counts["ICMP"] != 0 {
			t.Fatal(item, got)
		}
	}
}
