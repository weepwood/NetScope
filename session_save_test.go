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

func TestSessionSaveFailureLinksToRetryAcrossPages(t *testing.T) {
	a := libraryWorkspace(t)
	a.navigate(sessionPage)
	r := archivedFixture(78)
	s := &a.sessions
	s.current, s.failedSave, s.memoryOnly = &r, &r, true
	s.notice, a.library.problem = "Session not saved", "Session not saved"
	tt := ui.NewTester(a.view, 800, 560)
	for _, page := range []int{0, 14, sessionPage} {
		if page == sessionPage {
			s.tab = 1
		} else {
			a.navigate(page)
		}
		tt.Frame()
		waitDB(t, a)
		tt.Frame()
		if err := tt.Click("Review session"); err != nil {
			t.Fatal(page, err, tt.Texts())
		}
		tt.Frame()
		if a.page != sessionPage || s.tab != 0 || !tt.HasText("Retry save") || tt.HasText("History storage error") || !a.canRetrySessionSave() || a.anyBusy() {
			t.Fatal("missing recovery action or unexpected retry", page, tt.Texts())
		}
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

func TestFailedSessionRequiresExplicitDiscard(t *testing.T) {
	a := libraryWorkspace(t)
	a.navigate(sessionPage)
	s := &a.sessions
	r := archivedFixture(12)
	s.current, s.failedSave, s.memoryOnly = &r, &r, true
	s.notice, a.library.problem = "Session not saved", "Session not saved"
	s.target = "https://next.test"
	s.confirmed, s.authorized = s.config(), true
	a.startSession()
	if s.busy || s.current != &r || !a.canRetrySessionSave() {
		t.Fatal("failed report replaced")
	}
	tt := ui.NewTester(a.view, 800, 560)
	click := func(key string) {
		t.Helper()
		if err := tt.Click(key); err != nil {
			t.Fatal(err, tt.Texts())
		}
		tt.Frame()
	}
	click("Discard…")
	if !a.dialogOpen() || !tt.HasText("Discard unsaved report?") || s.authorized || a.canRetrySessionSave() {
		t.Fatal("missing review", tt.Texts())
	}
	captureAdvanced(t, tt, "p15-session-discard")
	captureChinese(t, a, tt, "session-discard", "Discard unsaved report?")
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if s.current != &r || !a.canRetrySessionSave() || a.dialogOpen() {
		t.Fatal("dismiss lost report")
	}
	click("Discard…")
	click("Keep report")
	if s.current != &r || !a.canRetrySessionSave() || a.library.problem != "Session not saved" {
		t.Fatal("keep report did not preserve retry")
	}
	click("Discard…")
	click("Discard report")
	if s.current != nil || a.canRetrySessionSave() || a.library.problem != "" || s.notice != "" || a.anyBusy() || s.target != "https://next.test" || s.authorized {
		t.Fatal("discard leaked state or started a task")
	}
}

func TestSessionPlanChangesAndMemoryOnlyClose(t *testing.T) {
	a := libraryWorkspace(t)
	a.navigate(sessionPage)
	s := &a.sessions
	r := archivedFixture(7)
	s.target = r.Plan.Origin
	s.current, s.memoryOnly = &r, true
	s.notice = "Session kept in memory only"
	tt := ui.NewTester(a.view, 800, 560)
	if err := tt.Click("Skip TCP samples"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !s.edited || s.current != &r || !tt.HasText(earlierReport) {
		t.Fatal(tt.Texts())
	}
	tt.Key(0, ui.KeyF4)
	tt.Frame()
	if s.scroll.Y <= 1 {
		t.Fatal("evidence not shown")
	}
	if err := tt.Click("Close report"); err != nil || !a.dialogOpen() {
		t.Fatal(err, tt.Texts())
	}
	a.navigate(0)
	a.navigate(sessionPage)
	if a.dialogOpen() || s.current != &r {
		t.Fatal("confirmation survived navigation or dropped the report")
	}
	a.reuseSessionPlan(archivedFixture(8).Plan)
	if !s.edited || s.current != &r || s.authorized || s.scroll.Y != 0 {
		t.Fatal("reused plan detached the memory report")
	}
	s.memoryOnly = false
	target := s.target
	a.closeCurrentSession()
	if s.current != nil || s.discard != nil || s.edited || s.target != target {
		t.Fatal("archived copy not closed")
	}
}

func TestSessionArchiveClearUnmatchedSearch(t *testing.T) {
	a, tt := archiveUI(t, 2)
	ar := &a.sessions.archive
	ar.search = "no-such-session"
	a.filterArchive()
	tt.Frame()
	if err := tt.Click("Clear search"); err != nil || len(ar.matches) != 2 || ar.page != 0 || ar.search != "" || a.anyBusy() {
		t.Fatal(err, tt.Texts())
	}
}
