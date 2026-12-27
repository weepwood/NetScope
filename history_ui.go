package main

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"netscope/internal/journal"
)

var periods = []string{"All time", "Last 24 hours", "Last 7 days", "Last 30 days", "Custom dates…"}

func (a *workspace) historyEmpty(c *ui.Context) {
	l, t := &a.library, c.Theme()
	switch {
	case l.refreshPending || l.reloading:
		ui.Text(c, a.tr("Loading history…")).TextColor(t.TextMuted)
		return
	case l.dirty:
		ui.Text(c, a.tr("History unavailable. Refresh to retry.")).TextColor(t.Warning)
		return
	}
	ui.Column(c.Key("empty-history")).Padding(16).Gap(9).Radius(cardRadius).Border(1, t.Border).Background(t.Surface).Children(func() {
		switch {
		case l.history.Total > 0 || l.hasFilters():
			ui.Text(c, a.tr("No matching observations")).FontSize(15).Bold()
			ui.Text(c, a.tr("Try a different date, target or status, or reset the filters.")).FontSize(12).TextColor(t.TextMuted)
		case l.historyDisabled:
			ui.Text(c, a.tr("History off")).FontSize(15).Bold()
			ui.Text(c, a.tr("New observations are not being saved. Existing records are still available.")).FontSize(12).TextColor(t.TextMuted)
			ui.Row(c).Children(func() {
				if ui.Button(c, a.tr("Open settings")).Clicked() {
					a.navigate(14)
					a.settings.scroll.Y = 0
				}
			})
		default:
			ui.Text(c, a.tr("No saved observations")).FontSize(15).Bold()
			ui.Text(c, a.tr("Run a diagnostic to save your first summary here. Session reports have their own archive.")).FontSize(12).TextColor(t.TextMuted)
			ui.Row(c).Gap(8).Children(func() {
				if ui.Button(c, a.tr("Open diagnostics")).Clicked() {
					a.openActivity(0, false)
				}
				if ui.Button(c, a.tr("Saved sessions")).Disabled(a.sessions.busy).Clicked() {
					a.openSavedSessions()
				}
			})
		}
	})
}

func (a *workspace) observationStatus(c *ui.Context, r journal.Record) {
	// A valid HTTP response is transport evidence. Surface its status even
	// when the persisted connection outcome is OK.
	if r.HTTPStatus > 0 {
		color := c.Theme().Success
		if r.HTTPStatus >= 400 {
			color = c.Theme().Warning
		}
		ui.Column(c).Gap(1).Children(func() {
			if r.State != "OK" && r.State != "Complete" {
				a.statusText(c, r.State)
				if r.HTTPStatus < 400 {
					color = c.Theme().TextMuted
				}
			}
			ui.Textf(c, "HTTP %d", r.HTTPStatus).FontSize(11).Bold().TextColor(color).Tooltip(fmt.Sprintf(a.tr("HTTP status %d"), r.HTTPStatus))
		})
		return
	}
	a.statusText(c, r.State)
}

func (a *workspace) historyRoute(route string) string {
	switch route {
	case "System":
		if a.prefs.Language == 1 {
			return "系统解析"
		}
	case "Direct", "Proxy", "Auto", "Compare":
		return a.tr(route)
	}
	if tail, ok := strings.CutPrefix(route, "Direct · "); ok {
		return a.tr("Direct") + " · " + tail
	}
	return route
}

func (a *workspace) observationStamp(r journal.Record, layout string) string {
	stamp := r.At.Local().Format(layout)
	if route := a.historyRoute(r.Route); route != "" {
		stamp += " · " + route
	}
	return stamp
}

func (a *workspace) historySelect(c *ui.Context, id, label string, options []string, index *int, width float32) bool {
	labels := make([]string, len(options))
	for i, option := range options {
		labels[i] = a.tr(option)
	}
	value := labels[*index]
	if ui.Select(c.Key(id), &value, labels).Label(a.tr(label)).MinWidth(width).Width(width).Disabled(a.storageBusy()).Changed() {
		for i, name := range labels {
			if value == name {
				*index = i
				return true
			}
		}
	}
	return false
}

func (a *workspace) historyControls(c *ui.Context) {
	l := &a.library
	t := c.Theme()
	ui.Column(c.Key("history-toolbar")).Padding(14, pageInset, 10, pageInset).Gap(9).BorderWidth(0, 0, 1, 0).BorderColor(t.Border).Children(func() {
		ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
			label := "%d saved observations"
			if l.history.Total == 1 {
				label = "%d saved observation"
			}
			ui.Textf(c, a.tr(label), l.history.Total).FontSize(16).Bold().Grow(1)
			if l.removal.ids != nil {
				page := a.tr("Current page")
				if l.history.Filter.HTTP.First > 0 {
					page += " · " + httpFilterLabel(l.history.Filter.HTTP)
				}
				ui.Text(c, page).FontSize(12).TextColor(t.TextMuted)
				return
			}
			if ui.Button(c, a.tr("Data retention")).Disabled(a.storageBusy() || l.reloading).Clicked() {
				l.openRetention()
			}
			if ui.Button(c, a.tr("Refresh")).Disabled(a.storageBusy() || l.refreshPending).Clicked() {
				l.applyFilters()
			}
		})
		if l.removal.ids != nil {
			a.removalToolbar(c)
			return
		}
		if l.filterTask != 0 {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Textf(c, a.tr("Monitor · %s"), l.filterTaskName).Grow(1).FontSize(12).Bold().SingleLine().Tooltip(l.filterTaskName)
				if ui.Button(c, a.tr("All monitors and tools")).Disabled(a.storageBusy()).Clicked() {
					l.filterTask, l.filterTaskName = 0, ""
					l.applyFilters()
				}
			})
		}
		ui.Row(c).Gap(8).Children(func() {
			submit := ui.TextInput(c.Key("history-search"), &l.search).Disabled(a.storageBusy()).Label(a.tr("History search")).Placeholder(a.tr("Target, route, note or event")).Tooltip(a.tr("Search target, route, note or anomaly")).Grow(1).MinWidth(0).MaxLength(160).Submitted()
			statusSubmit := ui.TextInput(c.Key("history-http"), &l.httpCode).Label(a.tr("HTTP status filter")).Placeholder("HTTP 503 / 5xx").Tooltip(a.tr("Filter by HTTP status, such as 503, 5xx or 400-599. Leave blank for all observations.")).Width(134).MaxLength(32).Disabled(a.storageBusy()).Submitted()
			_, valid := parseHTTPFilter(l.httpCode)
			if ui.Button(c, a.tr("Search")).Disabled(a.storageBusy() || !valid).Clicked() || ((submit || statusSubmit) && !a.storageBusy() && valid) {
				l.applyFilters()
			}
			if ui.Button(c, a.tr("Reset filters")).Disabled(!l.hasFilters() || a.storageBusy()).Clicked() {
				l.resetFilters()
			}
		})
		ui.Row(c).Gap(8).Wrap().AlignItems(ui.Center).Children(func() {
			changed := a.historySelect(c, "history-kind", "Record kind", append([]string{"All kinds"}, kinds[1:]...), &l.filterKind, 144)
			if a.historySelect(c, "history-state", "Record state", append([]string{"All states"}, states[1:]...), &l.filterState, 122) {
				changed = true
			}
			period := l.filterPeriod
			if a.historySelect(c, "history-period", "Time range", periods, &period, 130) {
				if period == customPeriod {
					l.openDates(time.Now())
				} else {
					l.filterPeriod, l.dates = period, historyDateRange{}
					changed = true
				}
			}
			if ui.Checkbox(c.Key("history-events"), &l.eventsOnly, a.tr("Anomalies only")).Disabled(a.storageBusy()).Changed() {
				changed = true
			}
			if changed {
				l.applyFilters()
			}
		})
		if l.filterPeriod == customPeriod {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, a.tr("Local dates")+" · "+l.dates.label()).FontSize(12).Bold().Grow(1)
				if ui.Button(c, a.tr("Edit dates…")).Disabled(a.storageBusy()).Clicked() {
					l.openDates(time.Now())
				}
			})
		}
		p := l.history
		if p.Matched > 0 {
			a.historySummary(c, p)
			if p.Filter.HTTP.First > 0 {
				ui.Text(c, httpFilterLabel(p.Filter.HTTP)+" · "+a.tr("Counts describe tool outcomes. A completed request can return an HTTP error.")).FontSize(11).TextColor(t.TextMuted)
			}
		}
		canMove := !a.storageBusy() && !l.dirty && !l.refreshPending && !l.unapplied()
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			if ui.Button(c, a.tr("Newer")).Disabled(!canMove || len(l.cursors) == 0).Clicked() {
				l.movePage(false)
			}
			if ui.Button(c, a.tr("Older")).Disabled(!canMove || !p.HasNext).Clicked() {
				l.movePage(true)
			}
			_, valid := parseHTTPFilter(l.httpCode)
			switch {
			case !valid:
				ui.Text(c, a.tr("Use 503, 5xx or 400-599")).FontSize(11).TextColor(t.Warning)
			case l.unapplied():
				ui.Text(c, a.tr("Press Enter to apply search")).FontSize(11).TextColor(t.Warning)
			case l.refreshPending:
				ui.Text(c, a.tr("Loading history…")).FontSize(11).TextColor(t.TextMuted)
			case p.Matched > 0:
				n := (p.Matched + journal.PageSize - 1) / journal.PageSize
				label := "Page %d / %d · %d matches"
				if p.Matched == 1 {
					label = "Page %d / %d · %d match"
				}
				ui.Textf(c, a.tr(label), len(l.cursors)+1, n, p.Matched).FontSize(11).TextColor(t.TextMuted)
			}
			ui.Spacer(c)
			if ui.Button(c, a.tr("Select…")).Disabled(!a.mayRemoveHistory()).Tooltip(a.tr("Select observations on this page for removal")).Clicked() {
				l.removal = observationPicker{ids: make(map[int64]bool)}
				l.selectedRecord = 0
			}
			if ui.Button(c, a.tr("Export…")).Disabled(!canMove || a.storageLocked() || p.Matched == 0).Tooltip(a.tr("Export filtered history")).Clicked() {
				l.exportFormat, l.exportScope = 0, int(journal.ExportLatest)
				l.exportSummary = false
				l.exportOpen = true
			}
		})
		if l.through > 0 {
			ui.Text(c, a.tr("Results pinned while paging. Refresh to include new observations.")).FontSize(11).TextColor(t.TextMuted)
		}
		if l.scheduler.EnabledCount() > 0 {
			a.pauseMonitorsHint(c)
		}
	})
}

func (a *workspace) historySummary(c *ui.Context, p journal.HistoryPage) {
	t := c.Theme()
	values := []struct {
		label string
		count int
		color ui.Color
	}{
		{"OK", p.OK, t.Success}, {"Failed", p.Failed, t.Danger}, {"Partial", p.Partial, t.Warning},
		{"Canceled", p.Canceled, t.Accent}, {"Unavailable", p.Unavailable, t.TextMuted},
	}
	ui.Column(c).Gap(6).Padding(3, 0).Children(func() {
		ui.Row(c).Height(4).Gap(2).Children(func() {
			for _, v := range values {
				if v.count > 0 {
					ui.Box(c.Key(v.label)).Height(4).Width(0).MinWidth(1).Grow(float32(v.count)).Background(v.color).Radius(2)
				}
			}
		})
		ui.Row(c).Gap(14).Wrap().Children(func() {
			for _, v := range values {
				ui.Row(c.Key(v.label)).Gap(5).AlignItems(ui.Center).Children(func() {
					ui.Box(c).Size(6, 6).Radius(3).Background(v.color)
					ui.Text(c, a.tr(v.label)).FontSize(11).TextColor(t.TextMuted)
					ui.Textf(c, "%d", v.count).FontSize(11).Bold().FontFeatures("tnum")
				})
			}
		})
	})
}

func (a *workspace) exportReceipt(c *ui.Context) {
	l := &a.library
	t := c.Theme()
	ui.Row(c).Padding(10).Gap(6).Radius(cardRadius).Border(1, t.Border).AlignItems(ui.Center).Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
			label := "Export complete · %d"
			if l.summaryReceipt {
				label = "Summary exported · %d observations"
			}
			ui.Textf(c, a.tr(label), l.exportCount).FontSize(12).Bold().TextColor(t.Success)
			ui.Text(c, filepath.Base(l.exportPath)).FontSize(11).SingleLine().TextColor(t.TextMuted).Tooltip(l.exportPath)
		})
		if ui.Button(c, a.tr("Show in folder")).Clicked() {
			mygo.Shell.ShowItemInFolder(l.exportPath)
		}
		if ui.Button(c, a.tr("Copy file path")).Clicked() {
			a.copyText(c, l.exportPath)
		}
		if ui.Button(c, a.tr("Dismiss export")).Clicked() {
			l.exportPath = ""
			l.exportCount = 0
			l.summaryReceipt = false
		}
	})
}

func (a *workspace) exportDialog(c *ui.Context) {
	l := &a.library
	t := c.Theme()
	ui.Modal(c.Key("history-export"), &l.exportOpen, func() {
		ui.Column(c).Width(420).MaxWidthPercent(95).Gap(12).Children(func() {
			ui.Text(c, a.tr("Export filtered history")).FontSize(18).Bold()
			ui.Column(c).Gap(5).Children(func() {
				ui.Text(c, a.tr("File format")).FontSize(12).TextColor(t.TextMuted)
				ui.Segmented(c.Key("export-format"), &l.exportFormat, "JSON", "CSV", "Markdown").Label(a.tr("File format"))
			})
			ui.Column(c).Gap(5).Children(func() {
				ui.Text(c, a.tr("Export range")).FontSize(12).TextColor(t.TextMuted)
				ui.Segmented(c.Key("export-range"), &l.exportScope, a.tr("Latest 1,000"), a.tr("Current page"), a.tr("All matches")).Label(a.tr("Export range"))
			})
			f := l.history.ExportFilter(journal.ExportScope(l.exportScope))
			ui.Column(c).Padding(12).Radius(cardRadius).Gap(6).Background(t.Background).Border(1, t.Border).Children(func() {
				ui.Textf(c, a.tr("Selected %d / %d"), f.Limit, l.history.Matched).FontSize(14).Bold()
				filters := []string{a.tr(periods[l.filterPeriod])}
				if !f.Until.IsZero() {
					filters[0] = a.tr("Local dates") + " · " + (historyDateRange{since: f.Since, until: f.Until}).label()
				}
				if f.TaskID > 0 {
					filters = append(filters, l.filterTaskName)
				}
				if f.Kind != "" {
					filters = append(filters, a.tr(f.Kind))
				}
				if f.State != "" {
					filters = append(filters, a.tr(f.State))
				}
				if f.HTTP.First > 0 {
					filters = append(filters, httpFilterLabel(f.HTTP))
				}
				if f.AnomaliesOnly {
					filters = append(filters, a.tr("Anomalies only"))
				}
				if f.Search != "" {
					filters = append(filters, fmt.Sprintf("“%s”", f.Search))
				}
				line := strings.Join(filters, " · ")
				ui.Text(c, line).FontSize(12).SingleLine().TextColor(t.TextMuted).Tooltip(line)
			})
			ui.Checkbox(c.Key("export-summary"), &l.exportSummary, a.tr("Counts only, grouped by tool and state"))
			if l.exportSummary {
				ui.Text(c, a.tr("No targets, routes, timestamps, IDs, notes or search terms in the report. The file is unencrypted.")).FontSize(12).TextColor(t.TextMuted)
			} else {
				ui.Text(c, a.tr("The local file is not encrypted. Targets and notes may contain private information.")).FontSize(12).TextColor(t.TextMuted)
			}
			ui.Row(c).Gap(8).Children(func() {
				ui.Spacer(c)
				if ui.Button(c, a.tr("Cancel")).Clicked() {
					l.exportOpen = false
				}
				format := []string{"json", "csv", "md"}[l.exportFormat]
				label := a.tr("Export " + strings.ToUpper(format))
				if l.exportSummary {
					label = fmt.Sprintf(a.tr("Export %s summary"), strings.ToUpper(format))
				}
				if ui.PrimaryButton(c, label).Disabled(a.storageLocked() || l.dirty || f.Limit == 0).Clicked() {
					a.startExport(format)
				}
			})
		})
	})
}
