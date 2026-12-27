package main

import (
	"time"

	"github.com/egoist/mygo/ui"
)

const customPeriod = 4

// A picker is a draft. Neither background refreshes nor Escape may change
// the displayed page or its export boundary while a date is being chosen.
type historyDatePicker struct {
	open     bool
	from, to time.Time
}

type historyDateRange struct {
	since, until time.Time
}

func (dates historyDateRange) label() string {
	start, end := dates.since.Format(time.DateOnly), dates.until.Add(-time.Millisecond).Format(time.DateOnly)
	if start == end {
		return start
	}
	return start + " – " + end
}

// Store picker dates as calendar fields, independent of the offset on the
// day we open the dialog. Convert to actual instants only at the boundary.
func calendarDay(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

func localDayStart(day time.Time, loc *time.Location) time.Time {
	y, m, d := day.Date()
	start := time.Date(y, m, d, 0, 0, 0, 0, loc)
	if calendarDay(start).Equal(day) && calendarDay(start.Add(-time.Millisecond)).Before(day) {
		return start
	}
	// At some transitions midnight is repeated or absent. Resolve the
	// earliest millisecond on or after this date, including a skipped day.
	lo, hi := day.Add(-36*time.Hour).UnixMilli(), day.Add(36*time.Hour).UnixMilli()
	for hi-lo > 1 {
		mid := lo + (hi-lo)/2
		if calendarDay(time.UnixMilli(mid).In(loc)).Before(day) {
			lo = mid
		} else {
			hi = mid
		}
	}
	return time.UnixMilli(hi).In(loc)
}

func (p historyDatePicker) bounds(loc *time.Location) (historyDateRange, bool) {
	from, to := calendarDay(p.from), calendarDay(p.to)
	if from.IsZero() || to.Before(from) || from.Year() < 1 || to.Year() > 9999 {
		return historyDateRange{}, false
	}
	dates := historyDateRange{since: localDayStart(from, loc), until: localDayStart(to.AddDate(0, 0, 1), loc)}
	valid := dates.since.Before(dates.until) && calendarDay(dates.since).Equal(from) &&
		calendarDay(dates.until.Add(-time.Millisecond)).Equal(to)
	return dates, valid
}

func (h *historyState) openDates(now time.Time) {
	today := calendarDay(now)
	h.datePicker = historyDatePicker{open: true, from: today, to: today}
	if h.filterPeriod == customPeriod {
		h.datePicker.from = calendarDay(h.dates.since)
		h.datePicker.to = calendarDay(h.dates.until.Add(-time.Millisecond))
	}
}

func (a *workspace) historyDateDialog(c *ui.Context) {
	l, t := &a.library, c.Theme()
	p := &l.datePicker
	ui.Modal(c.Key("history-dates"), &p.open, func() {
		ui.Column(c).Width(416).MaxWidthPercent(94).Gap(12).Children(func() {
			ui.Text(c, a.tr("Local dates")).FontSize(17).Bold()
			ui.Text(c, a.tr("Both dates are included, using this device’s local time.")).FontSize(12).TextColor(t.TextMuted)
			ui.Row(c).Gap(8).Children(func() {
				today := calendarDay(time.Now())
				if ui.Button(c, a.tr("Today")).Clicked() {
					p.from, p.to = today, today
				}
				if ui.Button(c, a.tr("Yesterday")).Clicked() {
					p.from, p.to = today.AddDate(0, 0, -1), today.AddDate(0, 0, -1)
				}
				if ui.Button(c, a.tr("This month")).Clicked() {
					p.from, p.to = today.AddDate(0, 0, 1-today.Day()), today
				}
			})
			ui.Row(c).Gap(12).Children(func() {
				field := func(key, label, action string, value *time.Time) {
					ui.Column(c.Key(key)).Grow(1).MinWidth(0).Gap(4).Children(func() {
						ui.Text(c, label).FontSize(12).Bold()
						ui.DateInput(c.Key(key+"-calendar"), value).Label(action)
					})
				}
				field("from", a.tr("Start date"), a.tr("Choose start date"), &p.from)
				field("to", a.tr("End date"), a.tr("Choose end date"), &p.to)
			})
			dates, valid := p.bounds(time.Local)
			if !valid {
				ui.Text(c, a.tr("Choose a valid end date on or after the start date.")).FontSize(12).TextColor(t.Warning)
			} else {
				ui.Text(c, dates.label()).FontSize(12).TextColor(t.TextMuted)
			}
			ui.Row(c).Gap(8).Children(func() {
				ui.Spacer(c)
				if ui.Button(c, a.tr("Cancel")).Clicked() {
					p.open = false
				}
				if ui.PrimaryButton(c, a.tr("Apply dates")).Disabled(!valid || a.storageBusy() || a.closing).Clicked() {
					p.open = false
					l.filterPeriod, l.dates = customPeriod, dates
					l.applyFilters()
				}
			})
		})
	})
}
