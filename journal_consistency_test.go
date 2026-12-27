package main

import (
	"context"
	"testing"
	"time"

	"netscope/internal/journal"
)

func TestMonitorFailureAfterQueueAdmissionPausesAll(t *testing.T) {
	a := libraryWorkspace(t)
	l := &a.library
	for _, id := range []int64{31, 32} {
		l.scheduler.Resume(journal.Task{ID: id}, time.Now().Add(time.Hour))
	}
	// The insert is accepted, but its task no longer exists in SQLite.
	if err := l.save([]journal.Record{{TaskID: 31, Kind: "Monitor TCP", State: "OK"}}); err != nil {
		t.Fatal(err)
	}
	waitDB(t, a)
	if l.problem == "" || l.scheduler.EnabledCount() != 0 {
		t.Fatalf("write failure left %d enabled monitors, error %q", l.scheduler.EnabledCount(), l.problem)
	}
}

func TestDisableHistoryRevokesQueuedMonitors(t *testing.T) {
	a := libraryWorkspace(t)
	l := &a.library
	a.prefs = journal.DefaultPreferences()
	a.settings.draft = a.prefs
	a.settings.draft.SaveHistory = false
	a.saveSettings()
	if !a.settings.saving {
		t.Fatal("preference update was not submitted")
	}
	// An earlier Resume event must not outlive a privacy change.
	l.scheduler.Resume(journal.Task{ID: 42}, time.Now().Add(time.Hour))
	waitDB(t, a)
	if !l.historyDisabled || l.scheduler.EnabledCount() != 0 {
		t.Fatal("disabling history left a monitor scheduled")
	}
}

func TestRestoreWaitsForPreferencesBeforeAllowingActivity(t *testing.T) {
	a := libraryWorkspace(t)
	p := journal.DefaultPreferences()
	p.SaveHistory = false
	if err := a.library.store.SetPreferences(context.Background(), p); err != nil {
		t.Fatal(err)
	}
	a.prefs = journal.DefaultPreferences()
	a.applyPreferences()
	a.finishRestore("safety.json")
	if !a.anyBusy() || !a.library.historyDisabled {
		t.Fatal("restore exposed a writable workspace before reading preferences")
	}
	waitDB(t, a)
	if a.anyBusy() || !a.library.historyDisabled || a.prefs != p || a.settings.draft != p {
		t.Fatal("restored privacy preference not applied")
	}
}

func TestLeavingEvidenceDiscardsLateRead(t *testing.T) {
	a := libraryWorkspace(t)
	if _, err := a.library.store.Insert(context.Background(), []journal.Record{{Kind: "HTTP", Target: "https://fixture.test", State: "OK"}}); err != nil {
		t.Fatal(err)
	}
	a.navigate(analysisPage)
	a.refreshAnalysis()
	a.navigate(1)
	waitDB(t, a)
	if a.analysis.loading || a.analysis.loaded || a.analysis.index != nil || len(a.analysis.records) != 0 || len(a.analysis.recent) != 0 {
		t.Fatal("late read repopulated evidence after navigation")
	}
	a.navigate(analysisPage)
	a.refreshAnalysis()
	waitDB(t, a)
	if a.analysis.index == nil || a.analysis.index.total != 1 || len(a.analysis.recent) != 1 || len(a.analysis.records) != 0 {
		t.Fatal("returning did not reload evidence")
	}
}
