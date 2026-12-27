package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"netscope/internal/journal"
	"netscope/internal/session"
)

func finishFixtureSession(a *workspace, r *session.Session) {
	a.sessions.busy = true
	a.sessions.events = make(chan sessionEvent, 1)
	a.sessions.events <- sessionEvent{result: r}
	a.collectSession()
}

func TestRetrySessionSaveWithoutRunningAgain(t *testing.T) {
	a := libraryWorkspace(t)
	a.navigate(sessionPage)
	a.library.closeDB()
	r := archivedFixture(7)
	finishFixtureSession(a, &r)
	if !a.canRetrySessionSave() || a.sessions.current != &r {
		t.Fatal("no retry after queue rejection")
	}
	a.library.db = nil
	a.library.attachStore(a.library.store)
	tt := ui.NewTester(a.view, 800, 560)
	if !tt.HasText("Local storage needs attention") || tt.HasText("Ready") {
		t.Fatal(tt.Texts())
	}
	if !tt.HasText("Retry save") {
		t.Fatal(tt.Texts())
	}
	captureAdvanced(t, tt, "p14-session-retry-en")
	if err := tt.Click("Retry save"); err != nil {
		t.Fatal(err)
	}
	a.retrySessionSave()
	waitDB(t, a)
	saved, err := a.library.store.Sessions(t.Context())
	if err != nil || len(saved) != 1 || saved[0].ID != r.ID || a.library.problem != "" || a.canRetrySessionSave() || a.sessions.notice != "Session saved" {
		t.Fatal("unexpected archive", len(saved), err, a.sessions.notice, a.library.problem)
	}
	if a.sessions.busy || a.sessions.events != nil || a.sessions.current != &r {
		t.Fatal("retry must never start a new session")
	}
	tt.Frame()
	if err := tt.Click("View evidence"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.sessions.scroll.Y <= 100 {
		t.Fatal("did not move to evidence")
	}
	if err := tt.Click("Back to plan"); err != nil {
		t.Fatal(err)
	}
	if a.sessions.scroll.Y != 0 {
		t.Fatal("still scrolled to evidence")
	}
}

func TestRetryRespectsPrivacyAndCurrentResult(t *testing.T) {
	a := libraryWorkspace(t)
	a.navigate(sessionPage)
	a.prefs = journal.DefaultPreferences()
	a.prefs.SaveHistory = false
	a.applyPreferences()
	r := archivedFixture(4)
	finishFixtureSession(a, &r)
	a.prefs.SaveHistory = true
	a.applyPreferences()
	a.retrySessionSave()
	if a.canRetrySessionSave() || a.library.db.Pending() != 0 {
		t.Fatal("memory-only session became eligible for saving")
	}
	a.sessions.failedSave = &r
	current := archivedFixture(5)
	a.sessions.current = &current
	a.retrySessionSave()
	if a.canRetrySessionSave() || a.library.db.Pending() != 0 {
		t.Fatal("saved a different result")
	}
	a.sessions.failedSave = &current
	a.prefs.SaveHistory = false
	a.applyPreferences()
	a.prefs.SaveHistory = true
	a.applyPreferences()
	if a.canRetrySessionSave() {
		t.Fatal("retry survived privacy change")
	}
}

func TestLateSessionSaveReportsRetention(t *testing.T) {
	a := libraryWorkspace(t)
	a.navigate(sessionPage)
	old := archivedFixture(3)
	old.Started = old.Started.AddDate(0, 0, -50)
	finishFixtureSession(a, &old)
	waitDB(t, a)
	if a.sessions.notice != "Outside archive limits. The report is available in memory only." || a.sessions.current != &old || a.canRetrySessionSave() {
		t.Fatal(a.sessions.notice)
	}
	if saved, err := a.library.store.Sessions(t.Context()); err != nil || len(saved) != 0 {
		t.Fatal("expired result survived retention", len(saved), err)
	}
}
