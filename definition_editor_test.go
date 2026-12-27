package main

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"netscope/internal/journal"
)

func TestEditingPresetKeepsUnsavedAddFormAndRequiresReview(t *testing.T) {
	a := libraryWorkspace(t)
	for _, p := range []journal.TargetPreset{{Name: "Alpha", Origin: "https://demo.test"}, {Name: "Beta", Origin: "https://beta.test"}} {
		if _, err := a.library.store.AddPreset(t.Context(), p); err != nil {
			t.Fatal(err)
		}
	}
	a.navigate(analysisPage)
	a.refreshAnalysis()
	waitDB(t, a)
	s := &a.analysis
	s.name, s.origin = "add draft", "https://draft.test"
	tt := ui.NewTester(a.view, 1050, 820)
	if err := tt.Click("Search saved targets"); err != nil {
		t.Fatal(err)
	}
	tt.Type("alpha")
	if tt.HasText("Beta") || !tt.HasText("Alpha") {
		t.Fatal(tt.Texts())
	}
	if err := tt.Click("Edit"); err != nil || a.editor == nil {
		t.Fatal(err, tt.Texts())
	}
	e := a.editor
	e.origin = "https://beta.test"
	if err := tt.Click("Save changes"); err != nil {
		t.Fatal(err)
	}
	waitDB(t, a)
	tt.Frame()
	if e.problem != journal.ErrPresetExists.Error() || a.editor != e {
		t.Fatal(e.problem)
	}
	tt.SetSize(800, 560)
	captureAdvanced(t, tt, "p14-preset-duplicate-en")
	e.origin, e.name = "https://EXAMPLE.test:443/", "Renamed"
	a.saveDefinition()
	waitDB(t, a)
	if a.editor != nil || len(s.presets) != 2 || s.presets[1].Origin != "https://example.test" || s.presetNotice != "Target updated" || a.anyBusy() {
		t.Fatal(s.presets, s.presetNotice)
	}
	if s.name != "add draft" || s.origin != "https://draft.test" || s.presetQuery != "" {
		t.Fatal("lost add draft or retained stale filter")
	}
	a.editPreset(s.presets[0], true)
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	if a.editor != nil || a.library.db.WritesPending() != 0 {
		t.Fatal("dismiss changed data")
	}
	a.editPreset(s.presets[1], true)
	a.saveDefinition()
	waitDB(t, a)
	if len(s.presets) != 1 || s.presets[0].Name != "Beta" {
		t.Fatal(s.presets)
	}
}

func TestPausedMonitorEditingAndStaleDelete(t *testing.T) {
	a := libraryWorkspace(t)
	l := &a.library
	a.navigate(10)
	l.name, l.target = "Fixture", "localhost:443"
	l.addTask()
	waitDB(t, a)
	refreshDB(t, a)
	old := l.tasks[0]
	l.scheduler.Resume(old, time.Now().Add(time.Hour))
	a.editTask(old, false)
	if a.editor != nil {
		t.Fatal("opened editor for an enabled monitor")
	}
	l.scheduler.PauseAll()
	tt := ui.NewTester(a.view, 800, 560)
	if err := tt.Click("Edit"); err != nil || a.editor == nil {
		t.Fatal(err, tt.Texts())
	}
	e := a.editor
	e.interval = "5"
	if err := tt.Click("Save changes"); err != nil || e.problem == "" || l.taskPending {
		t.Fatal(err, e)
	}
	e.interval, e.slow, e.name = "180", "240", "Changed"
	tt.Frame()
	if err := tt.Click("Save changes"); err != nil {
		t.Fatal(err)
	}
	waitDB(t, a)
	if a.editor != nil || l.tasks[0].Name != "Changed" || l.tasks[0].IntervalSec != 180 || l.tasks[0].ID != old.ID || l.scheduler.EnabledCount() != 0 {
		t.Fatal(l.tasks)
	}
	a.prefs.Language = 1
	a.editTask(l.tasks[0], false)
	tt.Frame()
	tt.SetDark(true)
	captureAdvanced(t, tt, "p14-monitor-edit-zh")
	tt.Key(0, ui.KeyEscape)
	a.editTask(l.tasks[0], true)
	next := l.tasks[0]
	next.Name = "Replaced"
	if err := l.store.UpdateTask(t.Context(), l.tasks[0], next); err != nil {
		t.Fatal(err)
	}
	a.saveDefinition()
	waitDB(t, a)
	if l.monitorNotice != journal.ErrDefinitionChanged.Error() || a.editor != nil || len(l.tasks) != 1 || l.tasks[0] != next || l.taskPending {
		t.Fatal(l.tasks, l.monitorNotice)
	}
	a.editTask(next, true)
	a.saveDefinition()
	waitDB(t, a)
	if len(l.tasks) != 0 || l.selectedTask != 0 || a.anyBusy() {
		t.Fatal("removed task still visible")
	}
}

func TestMonitorBrowseAndJump(t *testing.T) {
	a := libraryWorkspace(t)
	l := &a.library
	for i := 0; i < 10; i++ {
		l.name, l.target = fmt.Sprintf("Fixture %02d", i), "localhost:443"
		l.addTask()
		waitDB(t, a)
	}
	l.monitorJump = ""
	l.selectedTask = l.tasks[0].ID
	a.navigate(10)
	refreshDB(t, a)
	tt := ui.NewTester(a.view, 800, 560)
	if err := tt.Click("New monitor…"); err != nil {
		t.Fatal(err)
	}
	if l.monitorScroll.Y <= 100 {
		t.Fatal("add form not reached", l.monitorScroll.Y)
	}
	if err := tt.Click("Back to top"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Search monitors"); err != nil {
		t.Fatal(err)
	}
	tt.Type("FIXTURE 09")
	if tt.HasText("Fixture 00") || !tt.HasText("Fixture 09") {
		t.Fatal(tt.Texts())
	}
	if err := tt.Click("Trend"); err != nil {
		t.Fatal(err)
	}
	waitDB(t, a)
	tt.Frame()
	if l.selectedTask != l.tasks[9].ID || !tt.HasText("Fixture 09 · trend") {
		t.Fatal(tt.Texts())
	}
	captureAdvanced(t, tt, "p14-monitor-trend-en")
	if err := tt.Click("Dismiss notice"); err != nil || l.monitorNotice != "" {
		t.Fatal(err, l.monitorNotice)
	}
}
