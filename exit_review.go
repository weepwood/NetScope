package main

import (
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// OnClose covers both a window close and a normal application quit.
// Forced OS termination still goes through the existing bounded shutdown.
func (d *desktop) requestClose(e *mygo.CloseEvent) {
	a := d.state
	if d.closed || d.exitApproved || a == nil || a.closing || (!a.settingsChanged() && !a.sessions.unsaved()) {
		return
	}
	e.PreventDefault()
	d.exitReview = true
	if d.window != nil {
		if d.window.IsMinimized() {
			d.window.Restore()
		}
		d.window.Invalidate()
	}
}

// Build a single modal even when another confirmation was open. Preserving
// the underlying state allows Escape to return without accepting a dialog
// or passing a key through to a form. Work continues on the native pulse.
func (d *desktop) exitView(c *ui.Context) {
	a := d.state
	if !a.nativePulse {
		a.service(time.Now())
	}
	if !c.Preferences().HighContrast {
		c.SetTheme(workspaceTheme(c.Theme(), a.prefs.Theme))
	}
	t := c.Theme()
	ui.Box(c.Key("exit-background")).Fill().Background(t.Background)
	ui.Modal(c.Key("exit-review"), &d.exitReview, func() {
		ui.Column(c).Width(430).MaxWidthPercent(94).Gap(12).Children(func() {
			ui.Text(c, a.tr("Quit NetScope?")).FontSize(18).Bold()
			saving := a.sessions.saving || a.settings.saving
			if saving {
				ui.Text(c, a.tr("Local changes are being saved. Check the result before quitting.")).FontSize(13).TextColor(t.Warning)
			}
			report := a.sessions.unsaved() && !a.sessions.saving
			draft := a.settingsChanged() && !a.settings.saving
			quitLabel, quitColor := a.tr("Quit anyway"), t.Danger
			if !saving && !draft && !report {
				ui.Text(c, a.tr("No pending changes to the session report or settings.")).FontSize(13).TextColor(t.Success)
				quitLabel, quitColor = a.tr("Quit"), t.Text
			}
			if report {
				ui.Text(c, a.tr("The current session report is only in memory. Closing will discard it.")).FontSize(13)
			}
			if draft {
				ui.Text(c, a.tr("Your settings have not been applied.")).FontSize(13)
			}
			if (report || draft) && !a.dialogOpen() {
				ui.Row(c).Gap(8).Wrap().Children(func() {
					if report && ui.Button(c, a.tr("Review session")).Clicked() {
						d.exitReview = false
						a.openActivity(sessionPage, true)
					}
					if draft && ui.Button(c, a.tr("Review settings")).Clicked() {
						d.exitReview = false
						a.reviewSettingsDraft()
					}
				})
			}
			ui.Divider(c)
			ui.Row(c).Gap(8).Children(func() {
				ui.Spacer(c)
				if ui.PrimaryButton(c, a.tr("Keep working")).Clicked() {
					d.exitReview = false
				}
				if ui.Button(c, quitLabel).TextColor(quitColor).Disabled(d.exitApproved).Clicked() {
					d.exitApproved = true
					d.quit()
				}
			})
		})
	})
}
