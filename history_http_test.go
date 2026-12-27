package main

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"netscope/internal/journal"
)

func TestHTTPHistoryInput(t *testing.T) {
	for raw, want := range map[string]journal.HTTPRange{
		"  ":          {},
		"100":         {First: 100, Last: 100},
		" 503 ":       {First: 503, Last: 503},
		"5xX":         {First: 500, Last: 599},
		"1xx":         {First: 100, Last: 199},
		" 400 – 599 ": {First: 400, Last: 599},
		"301-304":     {First: 301, Last: 304},
	} {
		if got, ok := parseHTTPFilter(raw); !ok || got != want {
			t.Errorf("%q: got %+v %t", raw, got, ok)
		}
	}
	for _, bad := range []string{"xxx", "0xx", "1x", "99", "500-", "-500", "599-600", "099-500", "200-100", "600", "6XX", "2xx-5xx", "200-300-400", "3.5", "20000", "abc"} {
		if _, ok := parseHTTPFilter(bad); ok {
			t.Errorf("accepted %q", bad)
		}
	}
}

func TestHTTPHistoryControlsAndExportReview(t *testing.T) {
	a := historyFixture(t, 3)
	l := &a.library
	var rows []journal.Record
	for _, code := range []int{204, 404, 500, 503, 599} {
		r := journal.Record{Kind: "HTTP", State: "OK", Target: "https://service.test", Attempts: 1, Success: 1, HTTPStatus: code}
		if code == 500 {
			r.State = "Failed"
			r.Success = 0
		}
		rows = append(rows, r)
	}
	if _, err := l.store.Insert(t.Context(), rows); err != nil {
		t.Fatal(err)
	}
	refreshDB(t, a)
	tt := ui.NewTester(a.view, 800, 560)
	if err := tt.Click("HTTP status filter"); err != nil {
		t.Fatal(err, tt.Texts())
	}
	tt.Type("5xx")
	if !l.unapplied() || a.mayRemoveHistory() {
		t.Fatal("draft did not disable history edits")
	}
	tt.Key(0, ui.KeyEnter)
	waitDB(t, a)
	tt.Frame()
	if l.history.Matched != 3 || l.history.OK != 2 || l.history.Failed != 1 || l.unapplied() || !tt.HasText("HTTP 500") {
		t.Fatal(l.history.Matched, tt.Texts())
	}
	captureAdvanced(t, tt, "p14-history-http-en")
	if err := tt.Click("Export…"); err != nil || !strings.Contains(strings.Join(tt.Texts(), " "), "HTTP 500–599") {
		t.Fatal(err, tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	l.httpCode = "500-"
	l.applyFilters()
	waitDB(t, a)
	tt.Frame()
	if l.history.Matched != 3 || !l.unapplied() || a.mayRemoveHistory() || !tt.HasText("Use 503, 5xx or 400-599") {
		t.Fatal("invalid input broadened the search", l.history.Matched, tt.Texts())
	}
	l.exportOpen = true
	a.startExport("json")
	if a.storageBusy() {
		t.Fatal("exported with an invalid filter")
	}
	l.exportOpen = false
	l.httpCode = "503"
	l.applyFilters()
	waitDB(t, a)
	if l.history.Matched != 1 || l.history.Records[0].HTTPStatus != 503 {
		t.Fatal(l.history.Matched)
	}
	l.httpCode = "400-599"
	l.applyFilters()
	waitDB(t, a)
	a.prefs.Language = 1
	tt.Frame()
	if l.history.Matched != 4 || !tt.HasText("HTTP 404") || !tt.HasText("HTTP 503") {
		t.Fatal(tt.Texts())
	}
	captureAdvanced(t, tt, "p14-history-http-zh")
	for _, action := range []string{"Select…", "Select page", "Review removal…"} {
		if err := tt.Click(a.tr(action)); err != nil {
			t.Fatal(action, err, tt.Texts())
		}
	}
	if !l.removal.open || !tt.HasText("HTTP 503 · https://service.test") || !tt.HasText("HTTP 404 · https://service.test") {
		t.Fatal("removal review lost response codes", tt.Texts())
	}
	if l.removal.scroll.MaxY != 0 || tt.HasText(a.tr("Next selection group")) {
		t.Fatal("four records should fit without scrolling", l.removal.scroll.MaxY)
	}
	captureAdvanced(t, tt, "p14-remove-http-zh")
	for _, action := range []string{"Cancel", "Cancel selection"} {
		if err := tt.Click(a.tr(action)); err != nil {
			t.Fatal(action, err, tt.Texts())
		}
	}
	if err := tt.Click(a.tr("Reset filters")); err != nil {
		t.Fatal(err)
	}
	waitDB(t, a)
	if l.hasFilters() || l.history.Matched != 8 {
		t.Fatal(l.history.Matched)
	}
}
