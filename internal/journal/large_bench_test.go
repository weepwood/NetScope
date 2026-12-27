package journal

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func benchmarkRows(n int) []Record {
	now := time.Date(2026, 6, 1, 16, 30, 15, 0, time.UTC)
	rows := make([]Record, n)
	for i := range rows {
		rows[i] = Record{ID: int64(i + 1), At: now.Add(time.Duration(i) * time.Second), Kind: "HTTP", Target: "https://example.test", Route: "Direct", State: "OK", Attempts: 1, Success: 1, HTTPStatus: 200, LatencyMS: MS(50 * time.Millisecond), Note: strings.Repeat("Local | read timing · <sample> ", 10)}
	}
	return rows
}

func BenchmarkEncodeHistory1000(b *testing.B) {
	rows := benchmarkRows(1000)
	for _, format := range []string{"md", "json", "csv"} {
		b.Run(format, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if err := Encode(io.Discard, format, rows); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkFullJournal(b *testing.B) {
	s, err := Open(b.TempDir())
	if err != nil {
		b.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	rows := benchmarkRows(100)
	for i := 0; i < MaxRecords; i += len(rows) {
		for j := range rows {
			rows[j].At = time.Now()
		}
		if _, err := s.Insert(ctx, rows); err != nil {
			b.Fatal(err)
		}
	}
	p, err := s.Backup(ctx)
	if err != nil {
		b.Fatal(err)
	}
	name := filepath.Base(p)
	b.Run("backup", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			path, err := s.Backup(ctx)
			if err != nil {
				b.Fatal(err)
			}
			if err := os.Remove(path); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("read", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			data, err := s.loadBackup(name)
			if err != nil || len(data.Records) != MaxRecords {
				b.Fatal(len(data.Records), err)
			}
		}
	})
	b.Run("restore", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			path, err := s.Restore(ctx, name)
			if err != nil {
				b.Fatal(err)
			}
			if err := os.Remove(path); err != nil {
				b.Fatal(err)
			}
		}
	})
}
