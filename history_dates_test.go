package main

import (
	"strings"
	"testing"
	"time"
	_ "time/tzdata"

	"github.com/egoist/mygo/ui"
)

func TestHistoryCalendarFollowsAppliedLanguage(t *testing.T) {
	a := libraryWorkspace(t)
	a.navigate(1)
	refreshDB(t, a)
	d := &desktop{desktopProfile: desktopProfile{state: a}}
	tt := ui.NewTester(a.view, 800, 560)
	changes := 0
	set := func(tags ...string) {
		if len(tags) != 1 {
			t.Fatal(tags)
		}
		changes++
		tt.SetLocale(tags[0])
	}
	d.syncLanguage(set)
	a.settings.initialized = true
	a.settings.draft = a.prefs
	a.settings.draft.Language = 1
	d.syncLanguage(set)
	a.discardSettings()
	d.syncLanguage(set)
	if changes != 1 || d.controlLanguage != "en" {
		t.Fatal("draft changed native controls")
	}
	a.settings.draft.Language = 1
	a.saveSettings()
	waitDB(t, a)
	d.syncLanguage(set)
	if changes != 2 || d.controlLanguage != "zh-Hans" {
		t.Fatal("saved language not applied", a.settings.applyNotice)
	}
	p := &a.library.datePicker
	a.library.openDates(time.Date(2024, 2, 29, 12, 0, 0, 0, time.Local))
	tt.Frame()
	if err := tt.Click("选择开始日期"); err != nil {
		t.Fatal(err, tt.Texts())
	}
	tt.Frame()
	labels := strings.Join(tt.Texts(), " ")
	if !strings.Contains(labels, "2024年2月") || strings.Contains(labels, "February") {
		t.Fatal(labels)
	}
	captureAdvanced(t, tt, "p15-date-calendar-zh")
	tt.Key(0, ui.KeyLeft)
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if !p.open || p.from.Day() != 28 || p.to.Day() != 29 || a.library.hasFilters() {
		t.Fatal("keyboard selection changed applied filter", p, tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	a.settings.draft.Language = 0
	a.saveSettings()
	waitDB(t, a)
	d.syncLanguage(set)
	if changes != 3 || d.controlLanguage != "en" || p.open {
		t.Fatal("language or dialog not reset")
	}
}

func TestHistoryLocalCalendarDays(t *testing.T) {
	for _, test := range []struct {
		zone, date string
		hours      int
	}{
		{"America/New_York", "2026-03-08", 23},
		{"America/New_York", "2026-11-01", 25},
		{"Asia/Kathmandu", "2024-02-29", 24},
		{"America/Sao_Paulo", "2018-11-04", 23}, // Midnight skipped.
		{"Pacific/Apia", "2011-12-30", 0},       // Day skipped.
		{"Pacific/Apia", "2011-12-29", 24},
	} {
		loc, err := time.LoadLocation(test.zone)
		if err != nil {
			t.Fatal(err)
		}
		day, err := time.Parse(time.DateOnly, test.date)
		if err != nil {
			t.Fatal(err)
		}
		dates, ok := (historyDatePicker{from: day, to: day}).bounds(loc)
		if test.hours == 0 {
			if ok {
				t.Fatal("nonexistent local date accepted", test)
			}
			continue
		}
		if !ok || dates.label() != test.date || dates.until.Sub(dates.since) != time.Duration(test.hours)*time.Hour {
			t.Fatalf("%v got %v through %v", test, dates.since, dates.until)
		}
		if calendarDay(dates.since.Add(-time.Millisecond)) == day || calendarDay(dates.until) == day {
			t.Fatal("day edge cut short", test)
		}
	}
}

func TestHistoryCustomDatesDialogAndPaging(t *testing.T) {
	a := historyFixture(t, 59)
	l := &a.library
	tt := ui.NewTester(a.view, 800, 560)
	click := func(key string) {
		t.Helper()
		if err := tt.Click(key); err != nil {
			t.Fatal(err, tt.Texts())
		}
		tt.Frame()
	}
	click("Time range")
	click("Custom dates…")
	if !a.dialogOpen() || l.filterPeriod != 0 {
		t.Fatal("filter changed before apply", tt.Texts())
	}
	click("Yesterday")
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if l.datePicker.open || l.hasFilters() || len(l.history.Records) == 0 {
		t.Fatal("escape changed history")
	}
	click("Time range")
	click("Custom dates…")
	click("This month")
	p := &l.datePicker
	p.from = p.to.AddDate(0, 0, 1)
	tt.Frame()
	if !tt.HasText("Choose a valid end date on or after the start date.") {
		t.Fatal(tt.Texts())
	}
	p.from = p.to.AddDate(0, 0, -2)
	tt.Frame()
	captureAdvanced(t, tt, "p15-date-dialog")
	click("Choose start date")
	captureAdvanced(t, tt, "p15-date-calendar")
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if !p.open {
		t.Fatal("calendar escape also closed range review")
	}
	click("Apply dates")
	waitDB(t, a)
	tt.Frame()
	if a.dialogOpen() || !l.hasFilters() || l.history.Matched != 59 || l.filterPeriod != customPeriod || l.history.Filter.Until.IsZero() {
		t.Fatal(l.history.Matched, l.dates, tt.Texts())
	}
	selection := l.history.Filter
	click("Older")
	waitDB(t, a)
	tt.Frame()
	if len(l.history.Records) != 9 || l.history.Filter.Until != selection.Until || l.history.Filter.Since != selection.Since {
		t.Fatal("page lost calendar boundary")
	}
	click("Edit dates…")
	click("Today")
	click("Cancel")
	if l.history.Filter.Since != selection.Since || len(l.cursors) != 1 {
		t.Fatal("cancel changed page")
	}
	click("Export…")
	if !tt.HasText("Local dates · " + l.dates.label()) {
		t.Fatal("preview lost dates", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	click("Reset filters")
	waitDB(t, a)
	if l.hasFilters() || !l.history.Filter.Until.IsZero() || len(l.cursors) != 0 {
		t.Fatal("date filter retained")
	}
}

func TestHistoryEmptyStates(t *testing.T) {
	a := libraryWorkspace(t)
	a.navigate(1)
	refreshDB(t, a)
	tt := ui.NewTester(a.view, 800, 560)
	if !tt.HasText("No saved observations") || tt.HasText("No matching observations") {
		t.Fatal(tt.Texts())
	}
	a.library.historyDisabled = true
	tt.Frame()
	if !tt.HasText("New observations are not being saved. Existing records are still available.") {
		t.Fatal(tt.Texts())
	}
	a.library.historyDisabled = false
	a.library.search, a.library.appliedSearch = "missing", "missing"
	tt.Frame()
	if !tt.HasText("No matching observations") || tt.HasText("Open diagnostics") {
		t.Fatal(tt.Texts())
	}
	a.library.resetFilters()
	waitDB(t, a)
	tt.Frame()
	if err := tt.Click("Saved sessions"); err != nil || a.page != sessionPage || a.sessions.tab != 1 || a.sessions.busy {
		t.Fatal(err, tt.Texts())
	}
	waitDB(t, a)
}
