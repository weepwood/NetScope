//go:build endurance

package main

import (
	"bytes"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"netscope/internal/journal"
	"netscope/internal/session"
)

var journalDuration = flag.Duration("journal-duration", time.Hour, "duration of the opt-in local storage endurance test")

// TestStorageEndurance exercises the same UI-thread service, SQLite queue and
// storage callbacks as a running workspace. No network jobs or user files.
func TestStorageEndurance(t *testing.T) {
	if *journalDuration <= 0 {
		t.Fatal("journal-duration must be positive")
	}
	a := libraryWorkspace(t)
	t.Cleanup(a.shutdown)
	a.prefs = journal.DefaultPreferences()
	a.applyPreferences()
	a.navigate(1)
	l := &a.library
	record := journal.Record{Kind: "HTTP", State: "OK", Target: "https://soak.test", Route: "Direct", HTTPStatus: 200, Attempts: 1, Success: 1}
	batch := make([]journal.Record, 100)
	for i := range batch {
		batch[i] = record
	}
	for n := 0; n < journal.MaxRecords; n += len(batch) {
		if _, err := l.store.Insert(t.Context(), batch[:min(len(batch), journal.MaxRecords-n)]); err != nil {
			t.Fatal(err)
		}
	}
	for i := 1; i <= session.MaxSessions; i++ {
		if err := l.store.SaveSession(t.Context(), archivedFixture(i)); err != nil {
			t.Fatal(err)
		}
	}

	var pulses, writes, checkpoints, restores, summaries, highWater int
	pulse := func() {
		pulses++
		highWater = max(highWater, l.db.Pending())
		a.service(time.Now())
		if l.problem != "" || l.db.Pending() > journalQueueLimit {
			t.Fatalf("database queue %d: %s", l.db.Pending(), l.problem)
		}
	}
	drain := func() {
		t.Helper()
		deadline := time.Now().Add(25 * time.Second)
		for {
			pulse()
			if !a.anyBusy() && l.db.Pending() == 0 && !l.refreshPending && !l.reloading {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("pending=%d storage=%q reload=%t", l.db.Pending(), a.storage.kind, l.reloading)
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
	start := time.Now()
	report := func() {
		runtime.GC()
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		t.Logf("elapsed=%s writes=%d checks=%d restores=%d summaries=%d pulses=%d max_pending=%d heap_KiB=%d goroutines=%d",
			time.Since(start).Round(time.Millisecond), writes, checkpoints, restores, summaries, pulses, highWater, m.HeapAlloc/1024, runtime.NumGoroutine())
	}
	report()
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	nextWrite, nextCheck := start, start
	for now := range ticker.C {
		pulse()
		if now.Before(nextWrite) {
			continue
		}
		nextWrite = nextWrite.Add(5 * time.Second)
		writes++
		record.Note = fmt.Sprintf("local row %d", writes)
		if err := l.save([]journal.Record{record}); err != nil {
			t.Fatal(err)
		}
		drain()
		if l.history.Total != journal.MaxRecords || len(l.history.Records) != journal.PageSize || l.history.Records[0].Note != record.Note {
			t.Fatalf("stale history at write %d: total=%d visible=%d", writes, l.history.Total, len(l.history.Records))
		}
		last := now.Sub(start) >= *journalDuration
		if !last && now.Before(nextCheck) {
			continue
		}
		nextCheck = nextCheck.Add(time.Minute)
		checkpoints++
		l.search = "soak.test"
		l.applyFilters()
		drain()
		l.movePage(true)
		drain()
		if l.before == 0 || l.history.Matched != journal.MaxRecords || len(l.history.Records) != journal.PageSize {
			t.Fatal("invalid filtered second page")
		}
		l.exportOpen, l.exportScope = true, int(journal.ExportAll)
		l.exportSummary = checkpoints%2 == 0 // rotate through all six format/content pairs
		a.startExport([]string{"json", "csv", "md"}[(checkpoints-1)%3])
		drain()
		if l.exportCount != journal.MaxRecords || l.exportPath == "" || l.summaryReceipt != l.exportSummary {
			t.Fatalf("export failed: %s", l.notice)
		}
		if l.exportSummary {
			data, err := os.ReadFile(l.exportPath)
			if err != nil || !bytes.Contains(data, fmt.Append(nil, journal.MaxRecords)) ||
				bytes.Contains(data, []byte("soak.test")) || bytes.Contains(data, []byte("local row")) {
				t.Fatalf("invalid counts-only export: size=%d error=%v", len(data), err)
			}
			summaries++
		}
		if err := os.Remove(l.exportPath); err != nil {
			t.Fatal(err)
		}
		l.resetFilters()
		drain()
		// Exercise both ends of the full range with a pinned comparison.
		newest := l.history.Records[0].ID
		a.openAnalysisAt(record.Kind, record.Target, newest)
		drain()
		if a.analysis.selected != newest || a.analysis.matched != journal.MaxRecords {
			t.Fatalf("missing history anchor: %s", a.analysis.notice)
		}
		a.analysis.baseline = newest
		a.analysis.offset = journal.MaxRecords - evidencePageSize
		a.loadEvidencePage()
		drain()
		if a.analysis.visible != evidencePageSize || len(a.analysis.records) != evidencePageSize+1 || a.analysis.records[evidencePageSize].ID != newest {
			t.Fatalf("missing pinned evidence: %s", a.analysis.notice)
		}
		a.navigate(sessionPage)
		a.sessions.tab = 1
		a.readArchive(nil)
		drain()
		ar := &a.sessions.archive
		if len(ar.saved) != session.MaxSessions || a.analysis.index != nil {
			t.Fatalf("archive list mismatch: %s", ar.notice)
		}
		selected := ar.saved[(checkpoints-1)%len(ar.saved)]
		a.readArchive(&selected)
		drain()
		if ar.detail == nil || ar.detail.ID != selected.ID {
			t.Fatalf("archive detail mismatch: %s", ar.notice)
		}
		if checkpoints%5 == 0 {
			l.nextPrune = time.Time{}
			drain()
			if ar.detail == nil || ar.detail.ID != selected.ID || l.nextPrune.IsZero() {
				t.Fatal("maintenance interrupted a valid report")
			}
		}
		a.navigate(14)
		if ar.detail != nil || len(ar.saved) != 0 {
			t.Fatal("closed archive retained evidence")
		}
		a.checkLocalData()
		drain()
		if !a.settings.showCheck || a.settings.check.Counts.Records != journal.MaxRecords || a.settings.check.Counts.Sessions != session.MaxSessions {
			t.Fatalf("storage check failed: %s", a.settings.notice)
		}
		a.settings.showCheck = false
		a.startBackup()
		drain()
		a.reviewBackup()
		drain()
		if !a.settings.confirm || a.settings.preview.Restored.Records != journal.MaxRecords || a.settings.preview.Restored.Sessions != session.MaxSessions {
			t.Fatalf("backup preview failed: %s", a.settings.notice)
		}
		restore := last || checkpoints%5 == 0
		if restore {
			a.restoreSelected()
			drain()
			if a.settings.confirm || l.historyDisabled || l.history.Total != journal.MaxRecords || len(l.history.Records) == 0 || l.history.Records[0].Note != record.Note {
				t.Fatalf("restored history mismatch: %s", a.settings.notice)
			}
			restores++
			if _, err := l.store.InspectSession(t.Context(), selected); err != nil {
				t.Fatal("restored session differs from selection", err)
			}
		}
		a.navigate(1)
		files, err := l.store.Backups()
		want := 1
		if restore {
			want++ // mandatory pre-restore safety copy
		}
		if err != nil || len(files) != want {
			t.Fatalf("backup file count=%d restore=%t error=%v", len(files), restore, err)
		}
		for _, name := range files {
			if err := os.Remove(filepath.Join(l.store.Dir, "backups", name)); err != nil {
				t.Fatal(err)
			}
		}
		for _, dir := range []string{"backups", "exports"} {
			if entries, err := os.ReadDir(filepath.Join(l.store.Dir, dir)); err != nil || len(entries) != 0 {
				t.Fatalf("unexpected files in %s: %v %v", dir, entries, err)
			}
		}
		report()
		if last {
			return
		}
	}
}
