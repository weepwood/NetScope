// Compiled into both versions by scripts/test-backup-compat.sh using go test
// -overlay. Each invocation has its own temporary working directory.
package journal

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

var transfer = flag.String("transfer", "", "seed, open or restore a compatibility fixture")

func TestBackupInteroperability(t *testing.T) {
	if *transfer != "seed" && *transfer != "open" && *transfer != "restore" {
		t.Fatal("use scripts/test-backup-compat.sh")
	}
	ctx := t.Context()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	dir, err := os.Getwd()
	check(err)
	s, err := Open(dir)
	check(err)
	defer s.Close()
	switch *transfer {
	case "seed":
		seedCompatibilityData(t, s)
	case "restore":
		_, err := s.Insert(ctx, []Record{{Kind: "DNS", Target: "replace.test", State: "OK"}})
		check(err)
		safety, err := s.Restore(ctx, "netscope-transfer.json")
		check(err)
		b, err := s.loadBackup(filepath.Base(safety))
		check(err)
		if len(b.Records) != 1 || b.Records[0].Target != "replace.test" {
			t.Fatal("incorrect pre-restore safety copy")
		}
	}
	v, err := s.snapshot(ctx)
	check(err)
	if v.Schema != 4 || len(v.Records) != 10000 || len(v.Tasks) != 16 || len(v.Presets) != 32 ||
		len(v.Sessions) != 100 || v.Preferences.SaveHistory || v.Retention != 30 {
		t.Fatal("schema, counts or preferences differ from the v4 fixture")
	}
	// Compare all persisted fields. Exclude only creation time and normalize
	// time zone representations, preserving each instant at full precision.
	v.Created = time.Time{}
	for i := range v.Records {
		v.Records[i].At = v.Records[i].At.UTC()
	}
	for i := range v.Sessions {
		v.Sessions[i].Started = v.Sessions[i].Started.UTC()
	}
	data, err := json.Marshal(v)
	check(err)
	check(os.WriteFile("state.json", data, 0600))
	path, err := s.Backup(ctx)
	check(err)
	check(os.Rename(path, "out.json"))
}

func seedCompatibilityData(t *testing.T, s *Store) {
	ctx := t.Context()
	now := time.Now().Truncate(time.Millisecond)
	p := DefaultPreferences()
	p.SaveHistory, p.Theme, p.ProbeCount, p.Deadline = false, 2, 2, 0
	if err := s.SetPreferences(ctx, p); err != nil {
		t.Fatal(err)
	}
	var ids []int64
	for i := 0; i < 16; i++ {
		id, err := s.AddTask(ctx, Task{Name: fmt.Sprintf("本地任务 %02d", i), Kind: "TCP",
			Target: fmt.Sprintf("localhost:%d", 8000+i), IntervalSec: 60, SlowMS: 250})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	for i := 0; i < 32; i++ {
		_, err := s.AddPreset(ctx, TargetPreset{Name: fmt.Sprintf("预设 %02d", i),
			Origin: fmt.Sprintf("https://origin-%d.test", i), Family: i % 3, Deadline: (i + 1) % 3})
		if err != nil {
			t.Fatal(err)
		}
	}
	zone := time.FixedZone("fixture", 5*3600+45*60)
	for i := 0; i < 100; i++ {
		v := fixtureSession(i+1, now.Add(-time.Duration(i)*time.Second).In(zone))
		v.Plan.Origin = fmt.Sprintf("https://fixture-%d.test", i)
		v.Plan.TCPCount = [...]int{0, 5, 20, 30}[i%4]
		if err := s.SaveSession(ctx, v); err != nil {
			t.Fatal(err)
		}
	}
	rows := make([]Record, 100)
	for start := 0; start < 10000; start += len(rows) {
		for j := range rows {
			i := start + j
			r := Record{At: now.Add(time.Duration(i-10000) * time.Second), Kind: "HTTP", Target: "https://service.test",
				State: [...]string{"OK", "Failed", "Partial", "Canceled", "Unavailable"}[i%5],
				Route: "Direct", Note: fmt.Sprintf("本地 %d | λ <note> \"例\"\nnext", i), Attempts: 1}
			if i%7 == 0 {
				r.TaskID, r.Kind = ids[i%len(ids)], "Monitor TCP"
				r.Target = fmt.Sprintf("localhost:%d", 8000+i%len(ids))
			}
			switch i % 3 {
			case 0:
				r.LatencyMS = MS(0)
			case 1:
				r.LatencyMS = MS(time.Duration(i+1) * time.Microsecond)
			}
			if r.State == "OK" {
				r.Success = 1
			}
			rows[j] = r
		}
		if _, err := s.Insert(ctx, rows); err != nil {
			t.Fatal(err)
		}
	}
}
