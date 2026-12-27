package journal

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"
)

func latency(r *Record) string {
	if r.LatencyMS == nil {
		return ""
	}
	return strconv.FormatFloat(*r.LatencyMS, 'f', 3, 64)
}

// A fixed row can live on the stack for both encoders.
func fields(r *Record) [len(headings)]string {
	return [len(headings)]string{r.At.UTC().Format(time.RFC3339Nano), r.Kind, r.Target, r.Route, r.State, latency(r), strconv.Itoa(r.HTTPStatus), strconv.Itoa(r.Attempts), strconv.Itoa(r.Success), r.Note, r.Anomaly}
}

var headings = [...]string{"time_utc", "kind", "target", "route", "state", "latency_ms", "http_status", "attempts", "success", "note", "anomaly"}

func csvSafe(s string) string {
	for _, r := range s {
		switch r {
		case '=', '+', '-', '@':
			return "'" + s
		}
		if r > ' ' && r < 0x7f {
			return s // Ordinary printable ASCII.
		}
		if !unicode.IsSpace(r) && !unicode.IsControl(r) && r != 0xfeff {
			break
		}
	}
	return s
}

var markdownEscape = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", "\\", "\\\\", "|", "\\|", "\r", " ", "\n", " ", "[", "\\[", "]", "\\]", "*", "\\*", "`", "\\`")

var ErrHistoryChanged = errors.New("history changed, review the selection again")

type recordSource func(func(*Record) error) error

func encodeRecords(w io.Writer, format string, each recordSource) error {
	switch format {
	case "json":
		return encodeHistoryJSON(w, each)
	case "csv":
		c := csv.NewWriter(w)
		if err := c.Write(headings[:]); err != nil {
			return err
		}
		if err := each(func(r *Record) error {
			f := fields(r)
			for i := range f {
				f[i] = csvSafe(f[i])
			}
			return c.Write(f[:])
		}); err != nil {
			return err
		}
		c.Flush()
		return c.Error()
	case "md":
		if _, err := io.WriteString(w, "# NetScope history\n\n| "+strings.Join(headings[:], " | ")+" |\n|"+strings.Repeat(" --- |", len(headings))+"\n"); err != nil {
			return err
		}
		return each(func(r *Record) error {
			for _, field := range fields(r) {
				if _, err := io.WriteString(w, "| "); err != nil {
					return err
				}
				if _, err := markdownEscape.WriteString(w, field); err != nil {
					return err
				}
				if _, err := io.WriteString(w, " "); err != nil {
					return err
				}
			}
			_, err := io.WriteString(w, "|\n")
			return err
		})
	default:
		return fmt.Errorf("unsupported export format")
	}
}

func Encode(w io.Writer, format string, records []Record) error {
	return encodeRecords(w, format, func(emit func(*Record) error) error {
		for i := range records {
			if err := emit(&records[i]); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Store) exportFile(ctx context.Context, format string, encode func(io.Writer) error) (string, error) {
	if format != "json" && format != "csv" && format != "md" {
		return "", fmt.Errorf("unsupported format")
	}
	return writeLocalFile(ctx, filepath.Join(s.Dir, "exports"), "netscope-", format, encode)
}

func (s *Store) Export(format string, records []Record) (string, error) {
	return s.exportFile(context.Background(), format, func(w io.Writer) error {
		return Encode(w, format, records)
	})
}

// ExportHistory writes a bounded selection from a single SQLite cursor. Do
// not publish the file if the selection shrank after the user reviewed it.
func (s *Store) ExportHistory(ctx context.Context, format string, f Filter) (string, error) {
	if f.Limit < 1 || f.Limit > MaxRecords || f.ThroughID <= 0 {
		return "", errors.New("invalid history export range")
	}
	return s.exportFile(ctx, format, func(w io.Writer) error {
		rows, err := selectRecords(ctx, s.db, f, f.Limit)
		if err != nil {
			return err
		}
		defer rows.Close()
		return encodeRecords(w, format, func(emit func(*Record) error) error {
			count := 0
			for rows.Next() {
				if err := ctx.Err(); err != nil {
					return err
				}
				r, err := scan(rows)
				if err != nil {
					return err
				}
				if err = emit(&r); err != nil {
					return err
				}
				count++
			}
			if err := rows.Err(); err != nil {
				return err
			}
			if count != f.Limit {
				return ErrHistoryChanged
			}
			return nil
		})
	})
}
