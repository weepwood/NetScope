package journal

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
)

// These are the only tool labels that may leave the database in a summary.
// Legacy imports can contain free-form kind strings.
var knownKinds = []string{
	"Diagnostics", "TCP", "ICMP", "DNS", "HTTP", "TLS", "Proxy", "SSE", "WebSocket",
	"Monitor TCP", "Monitor HTTP", "Route Trace", "Download", "Upload", "Stability",
	"IP Inspector", "TCP Hold", "Network Lab",
}

func ObservationKinds() []string { return slices.Clone(knownKinds) }

type kindCounts struct {
	Kind                                              string
	Total, OK, Failed, Partial, Canceled, Unavailable int
}

type historySummary struct {
	Schema, Selected int
	ByKind           []kindCounts
}

// Aggregate only after applying the chosen range. No addresses, notes,
// timestamps, record IDs, filter terms or raw observations reach the encoder.
func summarizeHistory(ctx context.Context, q dbQuery, f Filter) (historySummary, error) {
	where, args := f.where()
	rows, err := q.QueryContext(ctx, "SELECT kind, state, count(*) FROM (SELECT kind, state FROM records"+where+
		" ORDER BY id DESC LIMIT ?) GROUP BY kind, state", append(args, f.Limit)...)
	if err != nil {
		return historySummary{}, err
	}
	defer rows.Close()
	counts := make(map[string]*kindCounts)
	report := historySummary{Schema: 1}
	for rows.Next() {
		var kind, state string
		var n int
		if err := rows.Scan(&kind, &state, &n); err != nil {
			return historySummary{}, err
		}
		if !slices.Contains(knownKinds, kind) {
			kind = "Other"
		}
		v := counts[kind]
		if v == nil {
			v = &kindCounts{Kind: kind}
			counts[kind] = v
		}
		switch state {
		case "OK":
			v.OK += n
		case "Failed":
			v.Failed += n
		case "Partial":
			v.Partial += n
		case "Canceled":
			v.Canceled += n
		case "Unavailable":
			v.Unavailable += n
		default:
			return historySummary{}, errors.New("unknown observation state")
		}
		v.Total += n
		report.Selected += n
	}
	if err := rows.Err(); err != nil {
		return historySummary{}, err
	}
	if report.Selected != f.Limit {
		return historySummary{}, ErrHistoryChanged
	}
	for _, kind := range append(ObservationKinds(), "Other") {
		if v := counts[kind]; v != nil {
			report.ByKind = append(report.ByKind, *v)
		}
	}
	return report, nil
}

func (r historySummary) encode(w io.Writer, format string) error {
	columns := []string{"kind", "total", "ok", "failed", "partial", "canceled", "unavailable"}
	switch format {
	case "json":
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(r)
	case "csv":
		out := csv.NewWriter(w)
		if err := out.Write(columns); err != nil {
			return err
		}
		for _, v := range r.ByKind {
			if err := out.Write([]string{v.Kind, strconv.Itoa(v.Total), strconv.Itoa(v.OK), strconv.Itoa(v.Failed),
				strconv.Itoa(v.Partial), strconv.Itoa(v.Canceled), strconv.Itoa(v.Unavailable)}); err != nil {
				return err
			}
		}
		out.Flush()
		return out.Error()
	case "md":
		if _, err := fmt.Fprintf(w, "# NetScope history summary\n\n%d observations\n\n| %s |\n|%s\n", r.Selected,
			strings.Join(columns, " | "), strings.Repeat(" --- |", len(columns))); err != nil {
			return err
		}
		for _, v := range r.ByKind {
			if _, err := fmt.Fprintf(w, "| %s | %d | %d | %d | %d | %d | %d |\n",
				v.Kind, v.Total, v.OK, v.Failed, v.Partial, v.Canceled, v.Unavailable); err != nil {
				return err
			}
		}
		return nil
	default:
		return errors.New("unsupported summary format")
	}
}
