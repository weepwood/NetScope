package main

import "github.com/egoist/mygo/ui"

func (a *workspace) definitionDialog(c *ui.Context) {
	e := a.editor
	if e == nil {
		return
	}
	t := c.Theme()
	isTask := e.task.ID > 0
	title, name, origin := "Edit saved target", e.preset.Name, e.preset.Origin
	if isTask {
		title, name, origin = "Edit paused monitor", e.task.Name, e.task.Kind+" · "+e.task.Target
	}
	if e.remove {
		title = "Remove saved target?"
		if isTask {
			title = "Remove paused monitor?"
		}
	}
	ui.Modal(c.Key("edit-definition"), &e.open, func() {
		ui.Column(c).Width(434).MaxWidthPercent(94).Gap(10).Children(func() {
			ui.Text(c, a.tr(title)).FontSize(18).Bold()
			ui.Column(c).Padding(10).Gap(5).Border(1, t.Border).Radius(cardRadius).Background(t.Background).Children(func() {
				ui.Text(c, name).FontSize(13).Bold().SingleLine().Tooltip(name)
				ui.Text(c, origin).FontSize(12).TextColor(t.TextMuted).SingleLine().Tooltip(origin)
			})
			field := func(label, key string, value *string, limit int) {
				ui.Row(c.Key(key)).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Text(c, a.tr(label)).FontSize(12).Width(106)
					ui.TextInput(c.Key("value"), value).Grow(1).MinWidth(0).Label(a.tr(label)).MaxLength(limit).Disabled(e.saving)
				})
			}
			switch {
			case e.remove:
				ui.Text(c, a.tr("Only this item will be removed. Saved observations and sessions will remain.")).FontSize(12).TextColor(t.TextMuted)
			case isTask:
				field("Name", "name", &e.name, 80)
				field("Interval (s)", "interval", &e.interval, 4)
				field("Slow (ms)", "slow", &e.slow, 5)
				ui.Text(c, a.tr("30–3600 s · 100–10000 ms. The monitor will stay paused. Target, past observations and past events are unchanged.")).FontSize(12).TextColor(t.TextMuted)
			default:
				field("Name", "name", &e.name, 80)
				field("Origin", "origin", &e.origin, 300)
				ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
					ui.Text(c, a.tr("Address family")).FontSize(12).Width(106)
					ui.Segmented(c.Key("family"), &e.family, a.tr("Auto"), "IPv4", "IPv6").Label(a.tr("Address family")).Disabled(e.saving)
				})
				ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
					ui.Text(c, a.tr("Deadline")).FontSize(12).Width(106)
					ui.Segmented(c.Key("deadline"), &e.deadline, "10 s", "20 s", "60 s").Label(a.tr("Protocol deadline")).Disabled(e.saving)
				})
				ui.Text(c, a.tr("Explicit presets are saved locally. No path, query, credentials or proxy settings.")).FontSize(11).TextColor(t.TextMuted)
			}
			if e.problem != "" {
				ui.Text(c, a.tr(e.problem)).FontSize(12).TextColor(t.Danger)
			}
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				if e.saving {
					ui.Text(c, a.tr("Saving local changes…")).FontSize(11).TextColor(t.TextMuted)
				}
				ui.Spacer(c)
				if ui.Button(c, a.tr("Cancel")).Disabled(e.saving).Clicked() {
					e.open = false
				}
				disabled := e.saving || !e.open
				if isTask {
					disabled = disabled || !a.canEditTask(e.task)
				} else {
					disabled = disabled || a.anyBusy()
				}
				if e.remove {
					if ui.Button(c, a.tr("Confirm remove")).TextColor(t.Danger).Disabled(disabled).Clicked() {
						a.saveDefinition()
					}
				} else if ui.PrimaryButton(c, a.tr("Save changes")).Disabled(disabled).Clicked() {
					a.saveDefinition()
				}
			})
		})
	})
	if !e.open {
		a.editor = nil
	}
}
