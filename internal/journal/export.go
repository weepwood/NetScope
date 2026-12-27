package journal

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"
)

func latency(r Record) string {
	if r.LatencyMS == nil {
		return ""
	}
	return strconv.FormatFloat(*r.LatencyMS, 'f', 3, 64)
}
func fields(r Record) []string {
	return []string{r.At.UTC().Format(time.RFC3339Nano), r.Kind, r.Target, r.Route, r.State, latency(r), strconv.Itoa(r.HTTPStatus), strconv.Itoa(r.Attempts), strconv.Itoa(r.Success), r.Note, r.Anomaly}
}

var headings = []string{"time_utc", "kind", "target", "route", "state", "latency_ms", "http_status", "attempts", "success", "note", "anomaly"}

func csvSafe(s string) string {
	t := strings.TrimLeftFunc(s, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) || r == 0xfeff })
	if t != "" && strings.ContainsRune("=+-@", rune(t[0])) {
		return "'" + s
	}
	return s
}

var markdownEscape = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", "\\", "\\\\", "|", "\\|", "\r", " ", "\n", " ", "[", "\\[", "]", "\\]", "*", "\\*", "`", "\\`")

func markdownSafe(s string) string { return markdownEscape.Replace(s) }
func Encode(w io.Writer, format string, records []Record) error {
	switch format {
	case "json":
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(struct {
			Schema  int
			Records []Record
		}{1, records})
	case "csv":
		c := csv.NewWriter(w)
		if e := c.Write(headings); e != nil {
			return e
		}
		for _, r := range records {
			f := fields(r)
			for i := range f {
				f[i] = csvSafe(f[i])
			}
			if e := c.Write(f); e != nil {
				return e
			}
		}
		c.Flush()
		return c.Error()
	case "md":
		if _, e := fmt.Fprintln(w, "# NetScope history\n\n| "+strings.Join(headings, " | ")+" |\n|"+strings.Repeat(" --- |", len(headings))); e != nil {
			return e
		}
		for _, r := range records {
			f := fields(r)
			for i := range f {
				f[i] = markdownSafe(f[i])
			}
			if _, e := fmt.Fprintln(w, "| "+strings.Join(f, " | ")+" |"); e != nil {
				return e
			}
		}
		return nil
	default:
		return fmt.Errorf("unsupported export format")
	}
}
func (s *Store) Export(format string, records []Record) (string, error) {
	if format != "json" && format != "csv" && format != "md" {
		return "", fmt.Errorf("unsupported format")
	}
	return writeLocalFile(context.Background(), filepath.Join(s.Dir, "exports"), format, func(w io.Writer) error {
		return Encode(w, format, records)
	})
}
