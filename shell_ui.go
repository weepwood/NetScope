package main

import (
	"strconv"
	"time"

	"github.com/egoist/mygo/ui"
)

func (a *workspace) sidebar(c *ui.Context) {
	t := c.Theme()
	_, h := c.Size()
	compact := h < 710
	short := h < 610
	itemGap := float32(2)
	// Reserve the brand, search, group headings/dividers and footer before
	// sharing the remaining height between rows. At the default 720 DIP,
	// full-height rows used to push Settings and About below the fold.
	reserved := float32(342)
	switch {
	case short:
		itemGap = 1
		reserved = 178 // footer folded into the brand
	case compact:
		reserved = 228 // divider groups
	}
	rowHeight := max(21, min(30, (h-reserved)/float32(len(pages))))
	ui.Column(c.Key("sidebar")).Width(196).Shrink(0).Padding(10, 10, 8, 10).Gap(7).Background(t.Surface).BorderEndWidth(1).BorderColor(t.Border).Children(func() {
		ui.Row(c).Padding(6, 4).Gap(9).AlignItems(ui.Center).Children(func() {
			ui.Column(c).Size(32, 32).Radius(9).Background(t.Accent).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
				ui.Icon(c, brandIcon).FontSize(21).TextColor(t.AccentText)
			})
			ui.Column(c).Grow(1).Gap(2).Children(func() {
				ui.Text(c, "NetScope").FontSize(19).Bold().SingleLine()
				subtitle := a.tr("Network diagnostics")
				if short {
					subtitle = "v" + appVersion + " · " + a.tr("LOCAL DATA")
				}
				ui.Text(c, subtitle).FontSize(10).TextColor(t.TextMuted).SingleLine()
			})
		})
		quick := ui.Button(c.Key("open-command"), "").Label(a.tr("Quick navigation")).Padding(7, 10).Gap(4).Tooltip(a.tr("Search and open a tool"))
		quick.Children(func() {
			ui.Text(c, a.tr("Quick navigation")).FontSize(12).Grow(1).MinWidth(0).SingleLine()
			ui.Text(c, shortcutLabel()).FontSize(11).TextColor(t.TextMuted).SingleLine().Shrink(0)
		})
		if quick.Clicked() {
			a.openCommands()
		}
		ui.Divider(c)
		current := strconv.Itoa(a.page)
		reveal := a.trail.reveal || h != a.trail.sidebarHeight
		a.trail.reveal, a.trail.sidebarHeight = false, h
		if ui.Sidebar(c.Key("navigation"), &current, func() {
			for group, section := range navigation {
				items := func() {
					for _, id := range section.pages {
						spec := pages[id]
						label := spec.label
						if id == 1 && a.library.store == nil {
							label = "Session history"
						}
						item := ui.SidebarItem(c, strconv.Itoa(id), navIcons[spec.icon], a.tr(label)).
							Padding(1, 8).MinHeight(rowHeight).Gap(7).Radius(7).Tooltip(a.tr(spec.title))
						if reveal && id == a.page {
							item.ScrollIntoView()
						}
					}
				}
				if compact {
					if group > 0 {
						ui.Divider(c).Margin(1, 6)
					}
					items()
					continue
				}
				sectionElement := ui.SidebarSection(c, a.tr(section.title), nil, items).Gap(1)
				if group > 0 {
					sectionElement.Margin(6, 0, 0, 0)
				}
			}
		}).Grow(1).Padding(4, 4).Gap(itemGap).Changed() {
			if n, e := strconv.Atoi(current); e == nil {
				a.navigate(n)
			}
		}
		if short {
			return
		}
		ui.Divider(c)
		ui.Row(c).Padding(4, 2).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Size(6, 6).Radius(3).Background(t.Success)
			ui.Text(c, a.tr("LOCAL DATA")).FontSize(10).Bold().TextColor(t.TextMuted)
			ui.Spacer(c)
			ui.Text(c, "v"+appVersion).FontSize(10).TextColor(t.TextMuted)
		})
	})
}

func (a *workspace) header(c *ui.Context) {
	t := c.Theme()
	ui.Row(c.Key("workspace-header")).Padding(15, 22).Gap(12).AlignItems(ui.Center).BorderWidth(0, 0, 1, 0).BorderColor(t.Border).Children(func() {
		ui.Box(c).Size(38, 38).Radius(10).Background(t.Accent.Alpha(.10)).Children(func() {
			ui.Row(c).Fill().AlignItems(ui.Center).Justify(ui.Center).Children(func() { ui.Icon(c, navIcons[pages[a.page].icon]).FontSize(21).TextColor(t.Accent) })
		})
		ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
			// The title is semantic navigation state, not outgoing animated content.
			// Update it atomically with the page icon and description.
			ui.Text(c.Key("page-title"), a.tr(pages[a.page].title)).FontSize(21).Bold()
			ui.Text(c, a.tr(pages[a.page].description)).FontSize(11).TextColor(t.TextMuted)
		})
		a.navigationControls(c)
	})
}

type activityView struct {
	label, action string
	page          int
	disabled      bool
	stop          func()
}

func (a *workspace) pauseMonitorsHint(c *ui.Context) {
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Text(c, a.tr("Pause monitors before changing local data or exporting.")).Grow(1).MinWidth(0).FontSize(11).TextColor(c.Theme().Warning)
		if ui.Button(c, a.tr("Pause all")).Clicked() {
			a.library.scheduler.PauseAll()
		}
	})
}

func (a *workspace) activity() activityView {
	switch {
	case a.storageBusy():
		page := 14
		if a.storage.kind == "export" {
			page = 1
		}
		label := "Storage operation running"
		if a.storage.canceling {
			label = "Canceling…"
		}
		return activityView{label: label, page: page, action: "Cancel operation", disabled: a.storage.canceling, stop: a.cancelStorage}
	case a.sessions.busy:
		return activityView{"Session running", "Cancel session", sessionPage, a.sessions.canceling, a.sessions.stop}
	case a.network.busy:
		return activityView{"Network test running", "Cancel network test", a.network.page, a.network.canceling, a.network.stop}
	case a.monitorBusy():
		return activityView{"Monitor running", "Pause active monitor", 10, !a.library.scheduler.Enabled(a.library.scheduler.Active()), func() { a.library.scheduler.Pause(a.library.scheduler.Active()) }}
	case a.running:
		return activityView{"Diagnostic running", "Cancel diagnostic", 0, a.canceling, a.cancelDiagnostic}
	case a.advanced.busy:
		return activityView{"Protocol task running", "Cancel protocol task", a.advanced.page, a.advanced.canceling, a.advanced.stop}
	case a.tools.busy:
		return activityView{"Probe task running", "Cancel task", a.tools.job, a.tools.canceling, a.tools.stop}
	case a.library.reloading:
		return activityView{label: "Reloading local workspace…", page: 14}
	case a.library.db.WritesPending() > 0:
		return activityView{label: "Saving local changes…", page: -1}
	case a.lastTask.label != "":
		return activityView{label: a.tr(pages[a.lastTask.page].label) + " · " + a.tr(a.lastTask.label), page: a.lastTask.page}
	case a.library.scheduler.EnabledCount() > 0:
		return activityView{label: "Monitoring enabled", page: 10}
	case a.library.problem != "":
		return activityView{label: "Local storage needs attention", page: -1}
	default:
		return activityView{label: "Ready", page: -1}
	}
}
func (a *workspace) statusBar(c *ui.Context) {
	t := c.Theme()
	v := a.activity()
	result := a.lastTask.label != "" && !a.anyBusy()
	if v.disabled && v.stop != nil {
		v.label = "Canceling…"
	}
	ui.Row(c.Key("status-bar")).Padding(6, 14).Gap(8).AlignItems(ui.Center).BorderWidth(1, 0, 0, 0).BorderColor(t.Border).Background(t.Surface).Children(func() {
		color := t.Success
		if a.anyBusy() {
			color = t.Accent
		} else if a.library.problem != "" || result && (a.lastTask.label == "Task stopped with an error" || a.lastTask.label == "Session not saved") {
			color = t.Danger
		} else if result && (a.lastTask.label == "Task timed out" || a.lastTask.label == "Finished with warnings") {
			color = t.Warning
		} else if result {
			color = t.Accent
		}
		dot := ui.Box(c.Key("status-dot")).Size(7, 7).Radius(4)
		if !c.Preferences().ReduceMotion {
			color = dot.AnimateColor("status", color, ui.Animation{Duration: 140 * time.Millisecond})
		}
		dot.Background(color)
		ui.Text(c, a.tr(v.label)).FontSize(11).Bold().Grow(1).MinWidth(0).SingleLine().Tooltip(a.tr(v.label))
		if v.page >= 0 && v.page != a.page {
			action := "View task"
			if result {
				action = "View result"
			}
			if ui.Button(c, a.tr(action)).Tooltip(a.tr(pages[v.page].title)).Clicked() {
				a.openActivity(v.page, result)
			}
		}
		if result && ui.Button(c.Key("dismiss-task"), a.tr("Dismiss")).Clicked() {
			a.lastTask = taskReceipt{}
		}
		if v.stop != nil && (v.page != a.page || a.storageBusy()) && ui.Button(c, a.tr(v.action)).Disabled(v.disabled).Clicked() {
			v.stop()
		}
		if a.library.problem == "Session not saved" && a.sessions.saveFailed() {
			if a.page == sessionPage && a.sessions.tab == 0 {
				ui.Text(c, a.tr("Session not saved")).FontSize(11).TextColor(t.Danger)
			} else if ui.Button(c.Key("review-unsaved-session"), a.tr("Review session")).TextColor(t.Danger).Tooltip(a.tr("Session not saved")).Clicked() {
				a.openActivity(sessionPage, false)
			}
		} else if a.library.problem != "" {
			if a.page == 14 {
				ui.Text(c, a.tr("History storage error")).FontSize(10).TextColor(t.Danger).Tooltip(a.library.problem)
			} else if ui.Button(c.Key("open-storage-error"), a.tr("History storage error")).TextColor(t.Danger).Tooltip(a.tr("Open settings")).Clicked() {
				a.navigate(14)
				a.settings.jumpToBackup = true
			}
		} else if a.page != 14 && a.settingsChanged() && !a.settings.saving {
			if ui.Button(c.Key("pending-settings"), a.tr("Unsaved settings")).TextColor(t.Warning).Tooltip(a.tr("Review unapplied preferences")).Clicked() {
				a.reviewSettingsDraft()
			}
		} else if a.library.historyDisabled {
			ui.Text(c, a.tr("History off")).FontSize(10).TextColor(t.TextMuted)
		} else if a.library.store != nil {
			ui.Text(c, a.tr("History on")).FontSize(10).TextColor(t.TextMuted)
		}
	})
}
