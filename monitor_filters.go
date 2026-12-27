package main

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
	"netscope/internal/journal"
)

const (
	allMonitors = iota
	activeMonitors
	pausedMonitors
	monitorsWithIssues
)

var monitorFilters = []string{"All monitors", "Enabled or running", "Paused", "Latest issue"}

func (l *libraryState) matchesMonitor(task journal.Task) bool {
	q := strings.ToLower(strings.TrimSpace(l.monitorQuery))
	if q != "" && !strings.Contains(strings.ToLower(task.Name+" "+task.Kind+" "+task.Target), q) {
		return false
	}
	active := l.scheduler.Enabled(task.ID) || l.scheduler.Active() == task.ID
	switch l.monitorFilter {
	case activeMonitors:
		return active
	case pausedMonitors:
		return !active
	case monitorsWithIssues:
		r, ok := l.latest[task.ID]
		return ok && (r.Anomaly != "" || r.State == "Failed" || r.State == "Partial" || r.State == "Unavailable")
	}
	return true
}

// A link from the status bar must not leave the active card hidden. Keep
// an existing search whenever it already includes the requested monitor.
func (l *libraryState) revealMonitor(id int64) {
	for _, task := range l.tasks {
		if task.ID != id {
			continue
		}
		if !l.matchesMonitor(task) {
			l.monitorQuery, l.monitorFilter = "", allMonitors
		}
		l.monitorJump = fmt.Sprintf("task-%d", id)
		return
	}
	l.monitorJump, l.monitorScroll.Y = "", 0
}

func (l *libraryState) revealScheduledMonitor() {
	id := l.scheduler.Active()
	if id == 0 {
		for _, task := range l.tasks {
			if l.scheduler.Enabled(task.ID) {
				id = task.ID
				break
			}
		}
	}
	l.revealMonitor(id)
}

func (a *workspace) monitorFiltersView(c *ui.Context) {
	l, t := &a.library, c.Theme()
	if len(l.tasks) == 0 && l.monitorQuery == "" && l.monitorFilter == allMonitors {
		return
	}
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.SearchField(c.Key("monitor-search"), &l.monitorQuery).Label(a.tr("Search monitors")).Placeholder(a.tr("Search by monitor name or target")).Grow(1).MinWidth(0).MaxLength(256)
		a.filterSelect(c, "monitor-scope", "Monitor status", monitorFilters, &l.monitorFilter, 178)
	})
	if l.monitorQuery == "" && l.monitorFilter == allMonitors {
		return
	}
	shown, hidden := 0, 0
	for _, task := range l.tasks {
		if l.matchesMonitor(task) {
			shown++
		} else if l.scheduler.Enabled(task.ID) {
			hidden++
		}
	}
	ui.Row(c).Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
		ui.Textf(c, a.tr("%d of %d monitors"), shown, len(l.tasks)).FontSize(12).TextColor(t.TextMuted)
		if hidden > 0 {
			ui.Textf(c, a.tr("Enabled outside filter: %d"), hidden).FontSize(12).Bold().TextColor(t.Warning)
		}
		ui.Spacer(c)
		if ui.Button(c, a.tr("Reset filters")).Clicked() {
			l.monitorQuery, l.monitorFilter = "", allMonitors
		}
	})
}
