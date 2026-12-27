package main

import (
	"context"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"netscope/internal/journal"
)

type historyState struct {
	removal                               observationPicker
	clearReview                           journal.ClearReview
	scroll                                ui.ScrollState
	retentionOpen                         bool
	retentionImpact                       journal.RetentionImpact
	exportCount                           int
	history                               journal.HistoryPage
	search, appliedSearch                 string
	filterKind, filterState, filterPeriod int
	filterTask                            int64
	filterTaskName                        string
	eventsOnly                            bool
	before, through                       int64
	cursors                               []int64
	selectedRecord                        int64
	exportOpen                            bool
	exportSummary, summaryReceipt         bool
	exportFormat, exportScope             int
	exportPath                            string
}

func (h *historyState) filter() journal.Filter {
	f := journal.Filter{Search: h.appliedSearch, Kind: kinds[h.filterKind], State: states[h.filterState], TaskID: h.filterTask,
		AnomaliesOnly: h.eventsOnly, BeforeID: h.before, ThroughID: h.through}
	if h.through != 0 {
		f.Since = h.history.Filter.Since
	} else if h.filterPeriod > 0 {
		days := []int{0, 1, 7, 30}[h.filterPeriod]
		f.Since = time.Now().Add(-time.Duration(days) * 24 * time.Hour)
	}
	return f
}

func (h *historyState) unapplied() bool { return strings.TrimSpace(h.search) != h.appliedSearch }
func (h *historyState) hasFilters() bool {
	return h.filterKind != 0 || h.filterState != 0 || h.filterPeriod != 0 || h.eventsOnly || h.filterTask != 0 || h.search != "" || h.appliedSearch != ""
}

func (l *libraryState) applyFilters() {
	l.appliedSearch = strings.TrimSpace(l.search)
	l.before, l.through = 0, 0
	l.cursors = nil
	l.reloadHistory()
}

func (l *libraryState) resetFilters() {
	l.historyState = historyState{history: journal.HistoryPage{ClearReview: l.history.ClearReview}}
	l.applyFilters()
}

func (l *libraryState) reloadHistory() {
	l.removal = observationPicker{}
	l.confirmClear = false
	l.confirmRetention = 0
	l.selectedRecord = 0
	l.scroll = ui.ScrollState{}
	l.exportOpen = false
	l.history = journal.HistoryPage{ClearReview: l.history.ClearReview, Filter: l.history.Filter}
	l.dirty = true
	l.refresh()
}

func (l *libraryState) movePage(older bool) {
	if l.refreshPending || l.dirty || l.unapplied() {
		return
	}
	if older {
		r := l.history.Records
		if !l.history.HasNext || len(r) == 0 {
			return
		}
		l.cursors = append(l.cursors, l.before)
		l.before = r[len(r)-1].ID
		l.through = l.history.Filter.ThroughID
	} else {
		if len(l.cursors) == 0 {
			return
		}
		l.before = l.cursors[len(l.cursors)-1]
		l.cursors = l.cursors[:len(l.cursors)-1]
	}
	l.reloadHistory()
}

func (a *workspace) showMonitorHistory(task journal.Task) {
	l := &a.library
	a.navigate(1)
	l.historyState = historyState{history: journal.HistoryPage{ClearReview: l.history.ClearReview}, filterTask: task.ID, filterTaskName: task.Name}
	l.applyFilters()
}

type libraryRefreshSnapshot struct {
	history journal.HistoryPage
	series  []journal.Record
	latest  map[int64]journal.Record
}

func readLibrary(ctx context.Context, s *journal.Store, filter journal.Filter, selected int64) (libraryRefreshSnapshot, error) {
	var v libraryRefreshSnapshot
	var err error
	if v.history, err = s.History(ctx, filter); err != nil {
		return v, err
	}
	if selected > 0 {
		if v.series, err = s.Series(ctx, selected, 120); err != nil {
			return v, err
		}
	}
	v.latest, err = s.LatestTasks(ctx)
	return v, err
}

func (l *libraryState) refreshSync() {
	if l.store == nil {
		return
	}
	ctx, cancel := dbContext()
	defer cancel()
	v, err := readLibrary(ctx, l.store, l.filter(), l.selectedTask)
	if err != nil {
		l.fail(err)
		return
	}
	l.applyRefresh(v)
}

func (l *libraryState) applyRefresh(v libraryRefreshSnapshot) {
	if (l.removal.ids != nil || l.removal.open) && l.history.ClearReview != v.history.ClearReview {
		l.removal = observationPicker{}
		l.notice = "Local data changed. Review the selection again."
	}
	l.latest = v.latest
	l.series = v.series
	l.history = v.history
	l.dirty = false
	l.nextRefresh = time.Time{}
	if len(v.history.Records) == 0 && l.before != 0 {
		// Retention can remove the last page while the monitor is running.
		l.before, l.through = 0, 0
		l.cursors = nil
		l.reloadHistory()
	}
}
