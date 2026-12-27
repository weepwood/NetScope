package journal

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestHistorySummaryScopeCursorAndLiveInserts(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	now := time.Now().Truncate(time.Millisecond)
	states := []string{"OK", "Failed", "Partial", "Canceled", "Unavailable"}
	var batch []Record
	for i := 0; i < 105; i++ {
		r := sample("HTTP", "https://literal%_host.test", states[i%len(states)])
		r.At = now
		if i%3 == 0 {
			r.Anomaly = "Slow response"
		}
		batch = append(batch, r)
	}
	old := sample("HTTP", "https://literal%_host.test", "Failed")
	old.At = now.Add(-time.Millisecond)
	batch = append(batch, old, sample("TCP", "literal%_host.test", "OK"), sample("HTTP", "literalXXhost.test", "Failed"))
	if _, err := s.Insert(ctx, batch); err != nil {
		t.Fatal(err)
	}
	p, err := s.History(ctx, Filter{Kind: "HTTP", Search: "%_HOST", Since: now})
	if err != nil || p.Total != 108 || p.Matched != 105 || len(p.Records) != 50 || !p.HasNext || p.OK != 21 || p.Failed != 21 || p.Partial != 21 || p.Canceled != 21 || p.Unavailable != 21 {
		t.Fatalf("invalid first page: %d/%d, %v", p.Matched, p.Total, err)
	}
	first := p.Records[0].ID
	if _, err := s.Insert(ctx, []Record{sample("HTTP", "https://literal%_host.test", "OK")}); err != nil {
		t.Fatal(err)
	}
	for i, want := range []int{50, 5} {
		f := p.Filter
		f.BeforeID = p.Records[len(p.Records)-1].ID
		p, err = s.History(ctx, f)
		if err != nil || p.Total != 109 || p.Matched != 105 || len(p.Records) != want || p.HasNext != (i == 0) || p.Records[0].ID != first-int64((i+1)*50) {
			t.Fatalf("invalid page: %d rows, matches=%d, err=%v", len(p.Records), p.Matched, err)
		}
	}
	for _, f := range []Filter{{AnomaliesOnly: true}, {Search: "slow RESPONSE"}} {
		got, err := s.History(ctx, f)
		if err != nil || got.Matched != 35 || len(got.Records) != 35 {
			t.Fatal(got.Matched, err)
		}
	}
	no, err := s.History(ctx, Filter{Search: "not found"})
	if err != nil || no.Total != 109 || no.Matched != 0 || no.HasNext || no.Filter.ThroughID != 0 {
		t.Fatal(no, err)
	}
}

func TestExportScopesAndFormatsShareSameSnapshot(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	batch := make([]Record, 101)
	for i := 0; i < 10; i++ {
		for j := range batch {
			batch[j] = sample("HTTP", fmt.Sprintf("row-%04d", i*len(batch)+j), "OK")
			batch[j].Note = "=1+2 | <note>"
		}
		if _, err := s.Insert(ctx, batch); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.Insert(ctx, []Record{sample("HTTP", "ignore", "Failed")}); err != nil {
		t.Fatal(err)
	}
	p, err := s.History(ctx, Filter{Search: "row-", Kind: "HTTP", State: "OK"})
	if err != nil || p.Matched != 1010 {
		t.Fatal(p.Matched, err)
	}
	p.Filter.BeforeID = p.Records[49].ID
	p, err = s.History(ctx, p.Filter)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Insert(ctx, []Record{sample("HTTP", "row-later", "OK")}); err != nil {
		t.Fatal(err)
	}
	for _, scope := range []struct {
		value       ExportScope
		n           int
		first, last string
	}{{ExportLatest, 1000, "row-1009", "row-0010"}, {ExportPage, 50, "row-0959", "row-0910"}, {ExportAll, 1010, "row-1009", "row-0000"}} {
		f := p.ExportFilter(scope.value)
		if f.Limit != scope.n {
			t.Fatal(f)
		}
		for _, format := range []string{"json", "csv", "md"} {
			path, err := s.ExportHistory(ctx, format, f)
			if err != nil {
				t.Fatal(err)
			}
			raw, err := os.ReadFile(path)
			if err != nil || bytes.Contains(raw, []byte("row-later")) || bytes.Contains(raw, []byte("ignore")) {
				t.Fatalf("snapshot drift, %s: %v", format, err)
			}
			switch format {
			case "json":
				var out struct {
					Schema  int
					Records []Record
				}
				if err = json.Unmarshal(raw, &out); err != nil || out.Schema != 1 || len(out.Records) != scope.n || out.Records[0].Target != scope.first || out.Records[scope.n-1].Target != scope.last {
					t.Fatal(len(out.Records), err)
				}
			case "csv":
				out, err := csv.NewReader(bytes.NewReader(raw)).ReadAll()
				if err != nil || len(out) != scope.n+1 || out[1][2] != scope.first || out[scope.n][2] != scope.last || !strings.HasPrefix(out[1][9], "'=") {
					t.Fatal(len(out), err)
				}
			case "md":
				lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
				if len(lines) != scope.n+4 || !strings.Contains(lines[4], scope.first) || !strings.Contains(lines[len(lines)-1], scope.last) || !strings.Contains(lines[4], "\\| &lt;note&gt;") {
					t.Fatal(len(lines))
				}
			}
		}
	}
}

func TestExportSelectionCannotPublishStaleOrEmptyData(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	if _, err := s.Insert(ctx, []Record{sample("HTTP", "fixture", "OK")}); err != nil {
		t.Fatal(err)
	}
	page, err := s.History(ctx, Filter{})
	if err != nil {
		t.Fatal(err)
	}
	f := page.ExportFilter(ExportAll)
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if path, err := s.ExportHistory(canceled, "csv", f); !errors.Is(err, context.Canceled) || path != "" {
		t.Fatal(path, err)
	}
	for _, bad := range []ExportSelection{page.ExportFilter(99), {Filter: Filter{ThroughID: 1, Limit: MaxRecords + 1}}, {Filter: Filter{Limit: 1}}, {Filter: f.Filter}} {
		if path, err := s.ExportHistory(ctx, "json", bad); err == nil || path != "" {
			t.Fatal(path, err)
		}
	}
	if err = s.Clear(ctx); err != nil {
		t.Fatal(err)
	}
	if path, err := s.ExportHistory(ctx, "md", f); !errors.Is(err, ErrHistoryChanged) || path != "" {
		t.Fatal(path, err)
	}
	files, err := os.ReadDir(filepath.Join(s.Dir, "exports"))
	if err != nil || len(files) != 0 {
		t.Fatal(files, err)
	}
}

func TestCSVKeepsColumnOrderAndEscapesOnlyFormulaPrefixes(t *testing.T) {
	r := Record{
		At:   time.Date(2026, 2, 3, 4, 5, 6, 7, time.FixedZone("UTC+8", 8*3600)),
		Kind: "HTTP", Target: "https://sample.test/+test", Route: "直连", State: "OK",
		LatencyMS: MS(5*time.Millisecond + 160*time.Microsecond), HTTPStatus: 200, Attempts: 2, Success: 1,
		Note: "\ufeff\u2002\t\x7f@key, value\n第二行", Anomaly: "备注=1",
	}
	var buf bytes.Buffer
	if err := Encode(&buf, "csv", []Record{r}); err != nil {
		t.Fatal(err)
	}
	rows, err := csv.NewReader(&buf).ReadAll()
	if err != nil || len(rows) != 2 {
		t.Fatal(rows, err)
	}
	want := []string{"2026-02-02T20:05:06.000000007Z", "HTTP", "https://sample.test/+test", "直连", "OK", "5.160", "200", "2", "1", "'" + r.Note, "备注=1"}
	if len(rows[1]) != len(want) {
		t.Fatal(rows)
	}
	for i := range want {
		if rows[1][i] != want[i] {
			t.Fatalf("field %s = %q, want %q", rows[0][i], rows[1][i], want[i])
		}
	}
	for _, text := range []string{"", "\t ", "\ufeff", "ok=1", "a@b.test", " 中文 · 笔记 - 1"} {
		if csvSafe(text) != text {
			t.Errorf("ordinary text changed: %q", text)
		}
	}
}
