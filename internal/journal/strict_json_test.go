package journal

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestBackupRejectsAmbiguousNestedFields(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	if _, err := s.Insert(ctx, []Record{sample("HTTP", "original.test", "OK")}); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveSession(ctx, fixtureSession(8, time.Now())); err != nil {
		t.Fatal(err)
	}
	snap, err := s.snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(snap)
	if err != nil {
		t.Fatal(err)
	}
	original := string(b)
	for _, tc := range []struct{ name, old, replacement string }{
		{"preferences", `"SaveHistory":true`, `"SaveHistory":false,"SaveHistory":true`},
		{"case alias", `"SaveHistory":true`, `"savehistory":true`},
		{"record", `"Target":"original.test"`, `"Target":"other.test","Target":"original.test"`},
		{"escaped duplicate", `"Target":"original.test"`, `"Target":"other.test","T\u0061rget":"original.test"`},
		{"session plan", `"Family":"IPv4"`, `"Family":"Auto","Family":"IPv4"`},
		{"session stage", `"Kind":"Connection"`, `"Kind":"Connection","kind":"Connection"`},
		{"invalid UTF-8", "original.test", "bad\xff.test"},
		{"unpaired surrogate", "original.test", `bad\ud800.test`},
		{"unknown field", `"SaveHistory":true`, `"SaveHistory":true,"Unknown":1`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			text := strings.Replace(original, tc.old, tc.replacement, 1)
			if text == original {
				t.Fatal("replacement did not change the fixture")
			}
			checkRejectedSnapshot(t, s, text)
		})
	}
	for _, raw := range []string{"", original[:len(original)-1], original[:len(original)/2], original + " {}", original + " !"} {
		checkRejectedSnapshot(t, s, raw)
	}
	rows, err := s.Query(ctx, Filter{})
	if err != nil || len(rows) != 1 || rows[0].Target != "original.test" {
		t.Fatal(rows, err)
	}
}

func checkRejectedSnapshot(t *testing.T, s *Store, text string) {
	t.Helper()
	const name = "netscope-bad.json"
	dir := filepath.Join(s.Dir, "backups")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := s.PreviewBackup(ctx, name); err == nil {
		t.Fatal("preview accepted malformed backup")
	}
	if path, err := s.Restore(ctx, name); err == nil || path != "" {
		t.Fatalf("unexpected restore result: %q %v", path, err)
	}
	if names, err := s.Backups(); err != nil || len(names) != 1 {
		t.Fatal("rejected backup created a safety file", names, err)
	}
}

func TestArchiveRejectsAmbiguousJSON(t *testing.T) {
	v := fixtureSession(9, time.Now())
	raw, err := encodeSession(v)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := decodeSession(v.ID, v.Started.UnixMilli(), raw); err != nil || got.Duration != time.Second {
		t.Fatal(got.Duration, err)
	}
	for _, bad := range []string{
		strings.Replace(raw, `"Family":"IPv4"`, `"Family":"Auto","Family":"IPv4"`, 1),
		strings.Replace(raw, `"Plan":`, `"plan":`, 1),
		raw + " {}",
	} {
		if _, err := decodeSession(v.ID, v.Started.UnixMilli(), bad); err == nil {
			t.Fatal("ambiguous session accepted")
		}
	}
}

func TestArchiveBoundsNestedArraysDuringDecode(t *testing.T) {
	// The fifth stage and 31st sample are deliberately malformed. Reading
	// either one before enforcing the array bound would return a syntax error.
	for _, raw := range []string{
		`{"Stages":[{},{},{},{},!`,
		`{"Stages":[{"TCP":[` + strings.Repeat("{},", 30) + "!",
		`{"Stages":[{"Rounds":[{"Hops":[{"Addresses":[` + strings.Repeat(`"a",`, 8) + "!",
	} {
		if _, err := decodeSession("", 0, raw); !errors.Is(err, errArrayLimit) {
			t.Fatalf("expected early array bound, got %v", err)
		}
	}
}
