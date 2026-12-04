package journal

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"os"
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
func markdownSafe(s string) string {
	s = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", "\\", "\\\\", "|", "\\|", "\r", " ", "\n", " ", "[", "\\[", "]", "\\]", "*", "\\*", "`", "\\`").Replace(s)
	return s
}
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
	dir := filepath.Join(s.Dir, "exports")
	if e := os.MkdirAll(dir, 0700); e != nil {
		return "", e
	}
	info, e := os.Lstat(dir)
	if e != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("invalid export directory")
	}
	f, e := os.CreateTemp(dir, "netscope-"+time.Now().Format("20060102-150405")+"-*."+format)
	if e != nil {
		return "", e
	}
	path := f.Name()
	if e = Encode(f, format, records); e != nil {
		f.Close()
		os.Remove(path)
		return "", e
	}
	if e = f.Close(); e != nil {
		os.Remove(path)
		return "", e
	}
	return path, nil
}
