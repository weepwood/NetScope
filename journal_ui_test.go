package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"netscope/internal/journal"
)

func libraryWorkspace(t *testing.T) *workspace {
	t.Helper()
	store, e := journal.Open(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	a := &workspace{}
	a.library.init(store)
	t.Cleanup(func() { a.library.closeDB(); store.Close() })
	a.tools.onComplete = a.library.recordTools
	a.advanced.onReport = a.library.recordProtocol
	return a
}
func TestUnifiedHistoryRealRuns(t *testing.T) {
	a := libraryWorkspace(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "ok") }))
	defer server.Close()
	a.target = server.URL + "/?secret=hidden"
	a.start()
	until := time.Now().Add(3 * time.Second)
	for a.running && time.Now().Before(until) {
		time.Sleep(5 * time.Millisecond)
		a.collect()
	}
	if a.running {
		t.Fatal("P0 did not finish")
	}
	a.tools.dnsHost = "localhost"
	a.tools.recordType = 1
	a.tools.startDNS()
	until = time.Now().Add(3 * time.Second)
	for a.tools.busy && time.Now().Before(until) {
		time.Sleep(5 * time.Millisecond)
		a.tools.collect()
	}
	if a.tools.busy {
		t.Fatal("P1 did not finish")
	}
	waitDB(t, a)
	a.advanced.form(5).target = server.URL + "/?token=private"
	a.advanced.start(5)
	collectAdvanced(t, a)
	waitDB(t, a)
	rows, e := a.library.store.Query(context.Background(), journal.Filter{})
	if e != nil || len(rows) != 3 {
		t.Fatalf("%+v %v", rows, e)
	}
	got := map[string]bool{}
	for _, r := range rows {
		got[r.Kind] = true
		if strings.Contains(r.Target, "secret") || strings.Contains(r.Target, "token") || strings.Contains(r.Note, "private") {
			t.Fatal("sensitive value saved", r)
		}
	}
	for _, k := range []string{"Diagnostics", "DNS", "HTTP"} {
		if !got[k] {
			t.Fatal(got)
		}
	}
}
func TestMonitorUIAddPausedAndTrend(t *testing.T) {
	a := libraryWorkspace(t)
	a.page = 10
	l := &a.library
	tt := ui.NewTester(a.view, 1050, 720)
	l.name = "Loopback"
	l.target = "localhost:443"
	l.interval = "60"
	l.slow = "100"
	if e := tt.Click("Add paused monitor"); e != nil {
		t.Fatal(e)
	}
	waitDB(t, a)
	if len(l.tasks) != 1 || l.scheduler.EnabledCount() != 0 {
		t.Fatal(l.tasks)
	}
	task := l.tasks[0]
	for i := 0; i < 6; i++ {
		r := journal.Record{At: time.Now().Add(time.Duration(i-6) * time.Minute), Kind: "Monitor TCP", Target: task.Target, Route: "Direct", State: "OK", TaskID: task.ID, Attempts: 1, Success: 1, LatencyMS: journal.MS(time.Duration(30+i*12) * time.Millisecond)}
		if i == 2 {
			r.State = "Failed"
			r.Success = 0
			r.LatencyMS = nil
		}
		if e := l.save([]journal.Record{r}); e != nil {
			t.Fatal(e)
		}
	}
	waitDB(t, a)
	refreshDB(t, a)
	tt.SetSize(1050, 720)
	if !tt.HasText("Loopback · trend") || !tt.HasText("Last 6 observations · sample availability 83.3% (5/6) · mean 61.20 ms") {
		t.Fatal(tt.Texts())
	}
	captureAdvanced(t, tt, "p3-monitor-light")
	tt.SetDark(true)
	captureAdvanced(t, tt, "p3-monitor-dark")
	tt.SetSize(800, 560)
	captureAdvanced(t, tt, "p3-monitor-narrow")
}
func TestHistorySearchDetailsExportAndClear(t *testing.T) {
	a := libraryWorkspace(t)
	a.page = 1
	l := &a.library
	for _, r := range []journal.Record{{Kind: "HTTP", Target: "https://example.test", Route: "Direct", State: "OK", LatencyMS: journal.MS(15 * time.Millisecond), Attempts: 1, Success: 1, Note: "HTTP completed"}, {Kind: "DNS", Target: "localhost", Route: "System", State: "OK", Attempts: 1, Success: 1, Note: "A record"}} {
		if e := l.save([]journal.Record{r}); e != nil {
			t.Fatal(e)
		}
	}
	waitDB(t, a)
	refreshDB(t, a)
	tt := ui.NewTester(a.view, 1050, 720)
	if !tt.HasText("2 saved observations") {
		t.Fatal(tt.Texts())
	}
	l.search = "example.test"
	if e := tt.Click("Search"); e != nil {
		t.Fatal(e)
	}
	waitDB(t, a)
	tt = ui.NewTester(a.view, 1050, 720)
	if len(l.history.Records) != 1 || l.history.Records[0].Kind != "HTTP" {
		t.Fatal(l.history.Records)
	}
	if e := tt.Click("Details"); e != nil {
		t.Fatal(e)
	}
	tt.SetSize(1050, 720)
	if l.selectedRecord != l.history.Records[0].ID || !tt.HasText("HTTP completed") {
		t.Fatal(tt.Texts())
	}
	if e := tt.Click("Export…"); e != nil {
		t.Fatal(e)
	}
	if e := tt.Click("Export JSON"); e != nil {
		t.Fatal(e)
	}
	waitStorage(t, a)
	tt.SetSize(1050, 720)
	files, e := filepath.Glob(filepath.Join(l.store.Dir, "exports", "*.json"))
	if e != nil || len(files) != 1 {
		t.Fatal(files, e)
	}
	b, e := os.ReadFile(files[0])
	if e != nil || !strings.Contains(string(b), "example.test") || strings.Contains(string(b), "localhost") {
		t.Fatal(string(b), e)
	}
	captureAdvanced(t, tt, "p3-history-light")
	tt.SetDark(true)
	captureAdvanced(t, tt, "p3-history-dark")
	tt.SetSize(800, 560)
	captureAdvanced(t, tt, "p3-history-narrow")
	tt.SetSize(1050, 720)
	if e := tt.Click("Data retention"); e != nil {
		t.Fatal(e)
	}
	if e := tt.Click("Clear all records"); e != nil {
		t.Fatal(e)
	}
	if !l.confirmClear || l.history.Total != 2 {
		t.Fatal("clear before confirmation")
	}
	if e := tt.Click("Confirm clear"); e != nil {
		t.Fatal(e)
	}
	waitDB(t, a)
	if l.history.Total != 0 || l.confirmClear {
		t.Fatal("clear not applied", l.history.Total)
	}
}

func waitDB(t *testing.T, a *workspace) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for a.library.db != nil && a.library.db.Pending() > 0 && time.Now().Before(deadline) {
		a.library.db.collect()
		time.Sleep(2 * time.Millisecond)
	}
	if a.library.db != nil {
		a.library.db.collect()
		if a.library.db.Pending() > 0 {
			t.Fatal("database worker did not drain")
		}
	}
}
func refreshDB(t *testing.T, a *workspace) {
	t.Helper()
	a.library.refresh()
	waitDB(t, a)
}
