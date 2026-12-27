package main

import (
	"context"
	"encoding/csv"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"netscope/internal/journal"
)

func historyFixture(t *testing.T, n int) *workspace {
	t.Helper()
	a := libraryWorkspace(t)
	a.navigate(1)
	at := time.Now().Add(-time.Hour)
	samples := make([]journal.Record, 0, n)
	for i := 0; i < n; i++ {
		r := journal.Record{At: at.Add(time.Duration(i) * time.Second), Kind: "HTTP", Target: fmt.Sprintf("https://service-%03d.test", i), Route: "Direct", State: "OK", Attempts: 1, Success: 1, LatencyMS: journal.MS(time.Duration(10+i) * time.Millisecond)}
		if i%5 == 0 {
			r.State = "Failed"
			r.Success = 0
			r.LatencyMS = nil
		}
		if i%7 == 0 {
			r.State = "Partial"
			r.Success = 0
		}
		if i%11 == 0 {
			r.State = "Canceled"
			r.Success = 0
			r.LatencyMS = nil
		}
		if i%13 == 0 {
			r.State = "Unavailable"
			r.Success = 0
			r.LatencyMS = nil
		}
		if i%10 == 1 {
			r.Anomaly = "Slow response"
		}
		samples = append(samples, r)
	}
	if _, err := a.library.store.Insert(context.Background(), samples); err != nil {
		t.Fatal(err)
	}
	refreshDB(t, a)
	return a
}

func TestExportReceiptSurvivesFilterChanges(t *testing.T) {
	a := historyFixture(t, 4)
	l := &a.library
	l.exportOpen, l.exportSummary = true, true
	a.startExport("csv")
	waitStorage(t, a)
	path := l.exportPath
	if path == "" || !l.summaryReceipt || l.exportCount != 4 {
		t.Fatal("missing receipt", l.notice)
	}
	l.resetFilters()
	waitDB(t, a)
	a.showMonitorHistory(journal.Task{ID: 3, Name: "Example"})
	waitDB(t, a)
	if l.exportPath != path || !l.summaryReceipt || l.exportCount != 4 {
		t.Fatal("filter discarded completed export")
	}
	tt := ui.NewTester(a.view, 800, 560)
	if err := tt.Click("Dismiss export"); err != nil {
		t.Fatal(err, tt.Texts())
	}
	if l.exportPath != "" || l.summaryReceipt || l.exportCount != 0 {
		t.Fatal("dismiss did not clear receipt")
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal("dismissing receipt changed the file", err)
	}
}

func TestHistoryToolbarAndExportPage(t *testing.T) {
	a := historyFixture(t, 115)
	l := &a.library
	tt := ui.NewTester(a.view, 1050, 720)
	if !tt.HasText("Page 1 / 3 · 115 matches") {
		t.Fatal(tt.Texts())
	}
	if err := tt.Click("Older"); err != nil {
		t.Fatal(err)
	}
	waitDB(t, a)
	tt.SetSize(800, 560)
	if !tt.HasText("Page 2 / 3 · 115 matches") || l.history.Records[0].ID != 65 {
		t.Fatal(tt.Texts())
	}
	if err := tt.Click("Export…"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("Selected 115 / 115") {
		t.Fatal(tt.Texts())
	}
	for _, choice := range []string{"Current page", "CSV"} {
		if err := tt.Click(choice); err != nil {
			t.Fatal(err)
		}
	}
	if !tt.HasText("Selected 50 / 115") {
		t.Fatal(tt.Texts())
	}
	captureAdvanced(t, tt, "history-export-en")
	if err := tt.Click("Export CSV"); err != nil {
		t.Fatal(err)
	}
	waitStorage(t, a)
	f, err := os.Open(l.exportPath)
	if err != nil {
		t.Fatal(err, l.notice, l.problem)
	}
	defer f.Close()
	rows, err := csv.NewReader(f).ReadAll()
	if err != nil || len(rows) != 51 || rows[1][2] != "https://service-064.test" || rows[50][2] != "https://service-015.test" {
		t.Fatal(len(rows), err)
	}
	tt.SetSize(800, 560)
	if err := tt.Click("Export…"); err != nil {
		t.Fatal(err)
	}
	if l.exportScope != int(journal.ExportLatest) || l.exportFormat != 0 {
		t.Fatal("export retained previous scope")
	}
	tt.Key(0, ui.KeyEscape)
	if l.exportOpen {
		t.Fatal("export stayed open")
	}
	if err := tt.Click("Anomalies only"); err != nil {
		t.Fatal(err)
	}
	waitDB(t, a)
	tt.SetSize(800, 560)
	if l.history.Matched != 12 || l.before != 0 || l.through != 0 || !l.eventsOnly {
		t.Fatal(l.history.Matched, l.before)
	}
	l.search = "draft"
	tt.SetSize(800, 560)
	if !tt.HasText("Press Enter to apply search") {
		t.Fatal(tt.Texts())
	}
	if err := tt.Click("Reset filters"); err != nil {
		t.Fatal(err)
	}
	waitDB(t, a)
	if l.history.Matched != 115 || l.hasFilters() {
		t.Fatal(l.history.Matched, l.search)
	}
}

func TestHistoryGenerationAndStablePaging(t *testing.T) {
	a := historyFixture(t, 110)
	l := &a.library
	l.movePage(true)
	l.movePage(true)
	waitDB(t, a)
	if len(l.cursors) != 1 || l.history.Records[0].ID != 60 {
		t.Fatal(l.cursors, l.history.Records[0].ID)
	}
	if err := l.save([]journal.Record{{Kind: "DNS", Target: "inserted.test", State: "OK"}}); err != nil {
		t.Fatal(err)
	}
	waitDB(t, a)
	refreshDB(t, a)
	l.movePage(false)
	waitDB(t, a)
	if l.history.Total != 111 || l.history.Matched != 110 || l.history.Records[0].ID != 110 {
		t.Fatal(l.history.Total, l.history.Matched, l.history.Records[0].ID)
	}
	l.applyFilters()
	waitDB(t, a)
	if l.history.Matched != 111 || l.history.Records[0].ID != 111 {
		t.Fatal(l.history.Matched)
	}
	l.search = "missing"
	l.applyFilters()
	l.search = "inserted"
	l.applyFilters()
	waitDB(t, a)
	if l.history.Matched != 1 || l.history.Records[0].Kind != "DNS" || l.history.Filter.Search != "inserted" {
		t.Fatal(l.history)
	}
}

func TestHistoryChineseDesktopAndNarrow(t *testing.T) {
	a := historyFixture(t, 115)
	a.prefs = journal.DefaultPreferences()
	a.applyPreferences()
	tt := ui.NewTester(a.view, 1050, 720)
	if !tt.HasText("第 1 / 3 页 · 匹配 115 条") || !tt.HasText("全部时间") {
		t.Fatal(tt.Texts())
	}
	captureAdvanced(t, tt, "history-zh")
	tt.SetDark(true)
	tt.SetSize(800, 560)
	captureAdvanced(t, tt, "history-zh-narrow")
	if err := tt.Click("导出…"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("全部匹配"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("已选 115 / 115 条") {
		t.Fatal(tt.Texts())
	}
	captureAdvanced(t, tt, "history-export-zh")
	a.navigate(0)
	if a.library.exportOpen {
		t.Fatal("export dialog retained across pages")
	}
}

func TestRetentionDialogPreviewsAndResets(t *testing.T) {
	a := historyFixture(t, 10)
	l := &a.library
	if _, err := l.store.Insert(context.Background(), []journal.Record{{At: time.Now().AddDate(0, 0, -10), Kind: "DNS", Target: "old.test", State: "OK"}}); err != nil {
		t.Fatal(err)
	}
	l.search = "service"
	l.applyFilters()
	waitDB(t, a)
	tt := ui.NewTester(a.view, 800, 560)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	click("Data retention")
	click("Clear all records")
	if !tt.HasText("Delete all 11 observations, including those outside the current filters?") {
		t.Fatal(tt.Texts())
	}
	click("Cancel clear")
	click("7 days")
	click("Apply retention")
	waitDB(t, a)
	tt.SetSize(800, 560)
	if l.history.Total != 11 || l.days != 30 || !tt.HasText("Expired observations 1 · Expired sessions 0") {
		t.Fatal(tt.Texts(), l.history.Total, l.days)
	}
	captureAdvanced(t, tt, "retention-review")
	click("Confirm shorter retention")
	waitDB(t, a)
	if l.days != 7 || l.history.Total != 10 || l.retentionOpen || l.confirmRetention != 0 || l.problem != "" {
		t.Fatal(l.days, l.history.Total, l.problem)
	}
}

func TestMonitorLinksToOnlyItsOwnRecords(t *testing.T) {
	a := historyFixture(t, 5)
	ctx := context.Background()
	l := &a.library
	id, err := l.store.AddTask(ctx, journal.Task{Name: "Fixture monitor", Target: "localhost:443", Kind: "TCP", IntervalSec: 60, SlowMS: 500})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = l.store.Insert(ctx, []journal.Record{{TaskID: id, Kind: "Monitor TCP", Target: "localhost:443", State: "OK"}}); err != nil {
		t.Fatal(err)
	}
	l.init(l.store)
	a.navigate(10)
	tt := ui.NewTester(a.view, 1050, 720)
	if err := tt.Click("View history"); err != nil {
		t.Fatal(err)
	}
	waitDB(t, a)
	tt.SetSize(800, 560)
	if a.page != 1 || l.history.Matched != 1 || l.filterTask != id || !strings.Contains(strings.Join(tt.Texts(), " "), "Fixture monitor") {
		t.Fatal(tt.Texts(), l.history.Matched)
	}
	if err := tt.Click("All monitors and tools"); err != nil {
		t.Fatal(err)
	}
	waitDB(t, a)
	if l.history.Matched != 6 || l.filterTask != 0 || l.scheduler.EnabledCount() != 0 {
		t.Fatal(l.history.Matched)
	}
}

func TestPendingTrendReadCannotOverwriteNewSelection(t *testing.T) {
	a := libraryWorkspace(t)
	l := &a.library
	ctx := context.Background()
	id, err := l.store.AddTask(ctx, journal.Task{Name: "First", Kind: "TCP", Target: "localhost:443", IntervalSec: 60, SlowMS: 1000})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = l.store.Insert(ctx, []journal.Record{{TaskID: id, Kind: "Monitor TCP", State: "OK", Target: "localhost:443"}}); err != nil {
		t.Fatal(err)
	}
	l.init(l.store)
	if len(l.series) != 1 || l.selectedTask != id {
		t.Fatal("fixture trend missing")
	}
	l.name, l.target = "Second", "localhost:444"
	l.addTask()
	l.refresh() // Captures the first task before the async AddTask callback.
	waitDB(t, a)
	if l.selectedTask == id || len(l.tasks) != 2 || len(l.series) != 0 {
		t.Fatal("stale observations under the new monitor", l.selectedTask, len(l.series))
	}
}

func TestPeriodFilterAndEmptyLastPage(t *testing.T) {
	a := historyFixture(t, 60)
	l := &a.library
	ctx := context.Background()
	if _, err := l.store.Insert(ctx, []journal.Record{{Kind: "HTTP", State: "OK", Target: "old.test", At: time.Now().Add(-48 * time.Hour)}}); err != nil {
		t.Fatal(err)
	}
	l.filterPeriod = 1
	l.applyFilters()
	waitDB(t, a)
	if l.history.Matched != 60 || l.history.Total != 61 || l.history.Filter.Since.IsZero() {
		t.Fatal(l.history.Matched, l.history.Total)
	}
	since := l.history.Filter.Since
	l.movePage(true)
	waitDB(t, a)
	if len(l.history.Records) != 10 || !l.history.Filter.Since.Equal(since) {
		t.Fatal("window drifted during paging")
	}
	if err := l.store.Clear(ctx); err != nil {
		t.Fatal(err)
	}
	refreshDB(t, a)
	if len(l.cursors) != 0 || l.before != 0 || l.through != 0 || l.history.Matched != 0 {
		t.Fatal("empty last page not reset")
	}
}

func TestHistoryExportCountsOnlyFromDialog(t *testing.T) {
	a := historyFixture(t, 115)
	a.prefs = journal.DefaultPreferences()
	a.applyPreferences()
	l := &a.library
	tt := ui.NewTester(a.view, 800, 560)
	tt.SetDark(true)
	for _, label := range []string{"导出…", "当前页", "仅统计各工具的状态数量", "CSV"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err, tt.Texts())
		}
	}
	if !tt.HasText("已选 50 / 115 条") || !tt.HasText("导出 CSV 统计") || !l.exportSummary {
		t.Fatal(tt.Texts())
	}
	captureAdvanced(t, tt, "summary-export-zh")
	if err := tt.Click("导出 CSV 统计"); err != nil {
		t.Fatal(err)
	}
	waitStorage(t, a)
	tt.SetSize(800, 560)
	if !tt.HasText("已导出统计 · 共 50 条观测") || !l.summaryReceipt {
		t.Fatal(tt.Texts())
	}
	raw, err := os.ReadFile(l.exportPath)
	if err != nil || !strings.Contains(string(raw), "HTTP,50,") || strings.Contains(string(raw), "service-") {
		t.Fatal("unexpected summary", string(raw), err)
	}
	if err := tt.Click("导出…"); err != nil {
		t.Fatal(err)
	}
	if l.exportSummary || !tt.HasText("导出 JSON") {
		t.Fatal("new export must distinguish full records from the previous summary", tt.Texts())
	}
}

func TestHistoryReviewReloadsAfterMetadataWrites(t *testing.T) {
	for _, method := range []string{"preferences", "preset", "session"} {
		t.Run(method, func(t *testing.T) {
			a := historyFixture(t, 2)
			l := &a.library
			switch method {
			case "preferences":
				a.navigate(14)
				a.settings.draft = journal.DefaultPreferences()
				a.settings.draft.Theme = 2
				a.saveSettings()
			case "preset":
				a.navigate(analysisPage)
				a.analysis.name = "Test"
				a.analysis.origin = "https://fixture.test"
				a.savePreset()
			case "session":
				a.navigate(sessionPage)
				v := archivedFixture(1)
				a.sessions.busy = true
				a.sessions.events = make(chan sessionEvent, 1)
				a.sessions.events <- sessionEvent{result: &v}
				a.collectSession()
			}
			waitDB(t, a)
			a.navigate(1)
			a.service(time.Now())
			waitDB(t, a)
			l.exportOpen = true
			a.startExport("json")
			waitStorage(t, a)
			if l.exportPath == "" || l.exportCount != 2 {
				t.Fatalf("first export after %s failed: %s %s", method, l.notice, l.problem)
			}
		})
	}
}
