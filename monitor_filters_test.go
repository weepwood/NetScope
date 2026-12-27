package main

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"netscope/internal/journal"
)

func TestMonitorScopesAndActivityReveal(t *testing.T) {
	a := libraryWorkspace(t)
	a.navigate(10)
	l := &a.library
	refreshDB(t, a)
	for i := 1; i <= 7; i++ {
		l.tasks = append(l.tasks, journal.Task{ID: int64(i), Name: fmt.Sprintf("Fixture %02d", i), Kind: "TCP", Target: "localhost:443", IntervalSec: 60, SlowMS: 1000})
	}
	l.latest = map[int64]journal.Record{
		1: {State: "OK"},
		2: {State: "Failed"},
		3: {State: "OK", Anomaly: "Slow response"},
		4: {State: "Canceled"},
	}
	for id, record := range l.latest {
		record.At = time.Date(2026, 12, 22, 15, 45, int(id), 0, time.Local)
		l.latest[id] = record
	}
	l.scheduler.Resume(l.tasks[6], time.Now().Add(24*time.Hour))
	defer l.scheduler.PauseAll()
	tt := ui.NewTester(a.view, 800, 560)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err, tt.Texts())
		}
		tt.Frame()
	}
	click("Monitor status")
	click("Latest issue")
	if l.monitorFilter != monitorsWithIssues || !tt.HasText("2 of 7 monitors") || !tt.HasText("Fixture 03") || tt.HasText("Fixture 04") || !tt.HasText("Enabled outside filter: 1") {
		t.Fatal("scope incorrect", tt.Texts())
	}
	captureAdvanced(t, tt, "p15-monitor-filter")
	captureChinese(t, a, tt, "monitor-filter", "Reset filters")
	click("Search monitors")
	tt.Type("02")
	tt.Frame()
	if !tt.HasText("Fixture 02") || tt.HasText("Fixture 03") {
		t.Fatal("query did not intersect the scope")
	}
	a.navigate(0)
	tt.Frame()
	click("View task")
	if a.page != 10 || l.monitorFilter != allMonitors || l.monitorQuery != "" || l.monitorScroll.Y < 100 || l.monitorJump != "" || !l.scheduler.Enabled(7) || a.monitorBusy() {
		t.Fatal("active card not revealed", a.page, l.monitorScroll, l.monitorQuery, l.monitorFilter, tt.Texts())
	}
	l.monitorFilter, l.monitorQuery = activeMonitors, "fixture"
	l.revealScheduledMonitor()
	tt.Frame()
	if l.monitorFilter != activeMonitors || l.monitorQuery != "fixture" || !tt.HasText("1 of 7 monitors") || !tt.HasText("Fixture 07") {
		t.Fatal("valid search cleared", tt.Texts())
	}
	l.monitorFilter = pausedMonitors
	l.monitorScroll.Y = 0
	tt.Frame()
	if tt.HasText("Fixture 07") || !tt.HasText("6 of 7 monitors") {
		t.Fatal("enabled task shown as paused")
	}
	click("Reset filters")
	if l.monitorFilter != allMonitors || l.monitorQuery != "" || l.scheduler.EnabledCount() != 1 {
		t.Fatal("reset affected monitoring")
	}
}

func TestMonitorRevealAfterNameChange(t *testing.T) {
	a := libraryWorkspace(t)
	a.navigate(10)
	l := &a.library
	l.name, l.target = "Old title", "localhost:443"
	l.addTask()
	waitDB(t, a)
	if len(l.tasks) != 1 {
		t.Fatal(l.monitorNotice)
	}
	l.monitorQuery = "Old"
	l.monitorJump = ""
	a.editTask(l.tasks[0], false)
	a.editor.name = "Updated title"
	a.submitTaskEdit(a.editor)
	waitDB(t, a)
	if l.monitorQuery != "" || l.monitorJump == "" || l.tasks[0].Name != "Updated title" || l.scheduler.EnabledCount() != 0 {
		t.Fatal("renamed monitor lost", l.monitorQuery, l.tasks)
	}
}
