package main

import (
	"strings"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func TestCloseReviewProtectsUnsavedState(t *testing.T) {
	a := libraryWorkspace(t)
	quits := 0
	d := &desktop{desktopProfile: desktopProfile{state: a}, quit: func() { quits++ }}
	request := func(want bool) {
		t.Helper()
		event := &mygo.CloseEvent{}
		d.requestClose(event)
		if event.DefaultPrevented() != want {
			t.Fatalf("unexpected close response %t", event.DefaultPrevented())
		}
	}
	request(false)
	r := archivedFixture(22)
	a.sessions.current, a.sessions.failedSave, a.sessions.memoryOnly = &r, &r, true
	a.settings.initialized = true
	a.settings.draft = a.prefs
	a.settings.draft.Theme = 1
	a.target = "private-fixture.test"
	request(true)
	tt := ui.NewTester(d.view, 800, 560)
	if !tt.HasText("Quit NetScope?") || !tt.HasText("Review settings") || !tt.HasText("Review session") || strings.Contains(strings.Join(tt.Texts(), " "), "private-fixture") {
		t.Fatal(tt.Texts())
	}
	captureAdvanced(t, tt, "p15-close-review")
	captureChinese(t, a, tt, "close-review", "Keep working")
	request(true)
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if d.exitReview || quits != 0 || !a.settingsChanged() || a.sessions.current != &r {
		t.Fatal("escape lost unsaved data")
	}
	request(true)
	tt.Frame()
	if err := tt.Click("Review session"); err != nil {
		t.Fatal(err, tt.Texts())
	}
	tt.Frame()
	if d.exitReview || a.page != sessionPage || !a.canRetrySessionSave() || !tt.HasText("Retry save") {
		t.Fatal(tt.Texts())
	}
	request(true)
	tt.Frame()
	if err := tt.Click("Review settings"); err != nil {
		t.Fatal(err, tt.Texts())
	}
	tt.Frame()
	waitDB(t, a)
	if a.page != 14 || !a.settingsChanged() || d.exitReview || a.anyBusy() {
		t.Fatal("review applied changes")
	}
	a.discardSettings()
	a.sessions.failedSave = nil
	a.sessions.memoryOnly = true
	a.shortcutsOpen = true
	request(true)
	tt.Frame()
	if tt.HasText("Review session") {
		t.Fatal("close review would displace an open dialog")
	}
	if err := tt.Click("Keep working"); err != nil {
		t.Fatal(err, tt.Texts())
	}
	if d.exitReview || !a.shortcutsOpen || quits != 0 || a.sessions.current != &r {
		t.Fatal("dialog state changed")
	}
	a.shortcutsOpen = false
	request(true)
	tt.Frame()
	if err := tt.Click("Quit anyway"); err != nil {
		t.Fatal(err, tt.Texts())
	}
	request(false)
	if quits != 1 || !d.exitApproved {
		t.Fatal("recursive quit", quits)
	}
}

func TestCloseReviewUpdatesOnSaveCompletion(t *testing.T) {
	a := libraryWorkspace(t)
	s := &a.settings
	s.initialized, s.saving = true, true
	s.draft = a.prefs
	s.draft.Theme = 1
	quits := 0
	d := &desktop{desktopProfile: desktopProfile{state: a}, quit: func() { quits++ }}
	d.requestClose(&mygo.CloseEvent{})
	tt := ui.NewTester(d.view, 800, 560)
	if !tt.HasText("Local changes are being saved.") || tt.HasText("Review settings") {
		t.Fatal(tt.Texts())
	}
	s.saveProblem()
	tt.Frame()
	if !tt.HasText("Review settings") || !tt.HasText("Quit anyway") {
		t.Fatal("failed save hidden", tt.Texts())
	}
	a.saveSettings()
	waitDB(t, a)
	tt.Frame()
	if !tt.HasText("No pending changes") || tt.HasText("Quit anyway") || tt.HasText("Review settings") || quits != 0 {
		t.Fatal("save completed but stale warning or unwanted quit", tt.Texts())
	}
	if err := tt.Click("Quit"); err != nil || quits != 1 {
		t.Fatal(err, tt.Texts())
	}
}

func TestRestoreDoesNotSilentlyDiscardMemoryReport(t *testing.T) {
	a, _ := backupWorkspace(t)
	r := archivedFixture(12)
	a.sessions.current, a.sessions.memoryOnly = &r, true
	a.reviewBackup()
	waitStorage(t, a)
	tt := ui.NewTester(a.view, 800, 560)
	if a.sessionReadyForRestore() || !tt.HasText("The unsaved session report is not in the safety backup.") {
		t.Fatal(tt.Texts())
	}
	a.restoreSelected()
	if a.storageBusy() || !a.settings.confirm || a.sessions.current != &r {
		t.Fatal("unguarded restore")
	}
	captureAdvanced(t, tt, "p15-restore-memory")
	captureChinese(t, a, tt, "restore-memory", "Discard this report when restoring")
	accept := func() {
		t.Helper()
		if err := tt.Click("Discard this report when restoring"); err != nil || !a.sessionReadyForRestore() {
			t.Fatal(err, tt.Texts())
		}
	}
	accept()
	next := archivedFixture(13)
	a.sessions.current = &next
	a.restoreSelected()
	if a.storageBusy() || a.sessionReadyForRestore() {
		t.Fatal("discard permission followed another report")
	}
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.settings.discardSessionID != "" || a.sessions.current != &next || a.settings.confirm {
		t.Fatal("cancel leaked a decision")
	}
	a.reviewBackup()
	waitStorage(t, a)
	tt.Frame()
	if a.sessionReadyForRestore() {
		t.Fatal("reused consent")
	}
	accept()
	if err := tt.Click("Confirm restore"); err != nil {
		t.Fatal(err)
	}
	waitStorage(t, a)
	if a.sessions.current != nil || a.settings.discardSessionID != "" || a.settings.confirm || a.library.history.Total != 1 {
		t.Fatal("restore did not reset review", a.settings.notice)
	}
}
