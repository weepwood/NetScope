package journal

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func TestLocalFileDiscardsCanceledAndFailedWrites(t *testing.T) {
	dir := t.TempDir()
	for _, fail := range []bool{false, true} {
		ctx, cancel := context.WithCancel(context.Background())
		path, err := writeLocalFile(ctx, dir, "netscope-", "csv", func(w io.Writer) error {
			if _, err := w.Write(make([]byte, 128<<10)); err != nil {
				return err
			}
			names, err := filepath.Glob(filepath.Join(dir, "*.csv"))
			if err != nil || len(names) != 0 {
				t.Fatalf("partial result published: %v, %v", names, err)
			}
			if fail {
				return io.ErrShortWrite
			}
			cancel()
			return nil
		})
		cancel()
		want := error(context.Canceled)
		if fail {
			want = io.ErrShortWrite
		}
		if path != "" || !errors.Is(err, want) {
			t.Fatalf("path=%q, err=%v", path, err)
		}
		entries, err := os.ReadDir(dir)
		if err != nil || len(entries) != 0 {
			t.Fatalf("temporary files left after failure: %v, %v", entries, err)
		}
	}
}

func TestStreamedBackupMatchesSchemaAndStopsAtLimit(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	if _, err := s.Insert(ctx, []Record{sample("HTTP", "https://fixture.test", "OK")}); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveSession(ctx, fixtureSession(3, time.Now())); err != nil {
		t.Fatal(err)
	}
	snap, err := s.snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range []Snapshot{snap, {Schema: 4, Records: []Record{}, Tasks: nil}} {
		want, err := json.Marshal(b)
		if err != nil {
			t.Fatal(err)
		}
		var got bytes.Buffer
		if err = encodeSnapshot(&got, b); err != nil {
			t.Fatal(err)
		}
		var x, y any
		if json.Unmarshal(want, &x) != nil || json.Unmarshal(got.Bytes(), &y) != nil || !reflect.DeepEqual(x, y) {
			t.Fatal("streamed backup changed the JSON schema")
		}
		got.Reset()
		err = encodeSnapshot(&backupWriter{ctx: ctx, w: &got, left: 64}, b)
		if err == nil || got.Len() > 64 {
			t.Fatal("size limit not enforced")
		}
	}
}
