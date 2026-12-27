package main

import (
	"fmt"

	"github.com/egoist/mygo/ui"
)

func (a *workspace) sessionReadyForRestore() bool {
	s := &a.sessions
	return !s.unsaved() || (s.current.ID != "" && s.current.ID == a.settings.discardSessionID)
}

func (a *workspace) restoreDialog(c *ui.Context) {
	s := &a.settings
	p := s.preview
	t := c.Theme()
	ui.Modal(c.Key("restore-review"), &s.confirm, func() {
		ui.Column(c).Width(444).MaxWidthPercent(95).Gap(10).Children(func() {
			ui.Row(c).AlignItems(ui.Center).Children(func() {
				ui.Text(c, a.tr("Review restore")).FontSize(18).Bold().Grow(1)
				ui.Textf(c, a.tr("Backup v%d"), p.Schema).FontSize(11).TextColor(t.TextMuted)
			})
			ui.Column(c).Gap(3).Children(func() {
				ui.Text(c, p.Name).FontSize(12).SingleLine().Tooltip(p.Name)
				ui.Text(c, p.Created.Local().Format("2006-01-02 15:04:05 MST")).FontSize(11).TextColor(t.TextMuted)
			})
			ui.Column(c).Gap(7).Padding(12).Radius(cardRadius).Border(1, t.Border).Background(t.Background).Children(func() {
				ui.Row(c).Children(func() {
					ui.Text(c, a.tr("Local data")).FontSize(11).TextColor(t.TextMuted).Grow(1)
					ui.Text(c, a.tr("Current")).Width(88).FontSize(11).TextColor(t.TextMuted)
					ui.Text(c, a.tr("After restore")).Width(94).FontSize(11).TextColor(t.TextMuted)
				})
				ui.Divider(c)
				for _, row := range []struct {
					label         string
					before, after int
					kept          bool
				}{
					{"Observations", p.Current.Records, p.Restored.Records, false},
					{"Monitors", p.Current.Tasks, p.Restored.Tasks, false},
					{"Saved targets", p.Current.Presets, p.Restored.Presets, p.Schema < 2},
					{"Saved sessions", p.Current.Sessions, p.Restored.Sessions, p.Schema < 3},
				} {
					ui.Row(c.Key(row.label)).Children(func() {
						label := a.tr(row.label)
						if row.kept {
							label += " · " + a.tr("Keep local")
						}
						ui.Text(c, label).FontSize(12).Grow(1)
						ui.Textf(c, "%d", row.before).Width(88).FontSize(12).FontFeatures("tnum")
						ui.Textf(c, "%d", row.after).Width(94).FontSize(12).Bold().FontFeatures("tnum")
					})
				}
			})
			history := "History off"
			if p.SaveHistory {
				history = "History on"
			}
			ui.Text(c, fmt.Sprintf(a.tr("%d-day retention · %s · Monitors paused"), p.Retention, a.tr(history))).FontSize(12).Bold()
			if p.Expired.Records+p.Expired.Sessions > 0 {
				ui.Textf(c, a.tr("Expired items removed · Observations %d · Sessions %d"), p.Expired.Records, p.Expired.Sessions).FontSize(12).TextColor(t.Warning)
			}
			ui.Text(c, a.tr("A safety backup will be created before replacing local data and preferences.")).FontSize(12).TextColor(t.TextMuted)
			if a.sessions.unsaved() {
				ui.Text(c, a.tr("The unsaved session report is not in the safety backup.")).FontSize(12).Bold().TextColor(t.Warning)
				discard := a.sessionReadyForRestore()
				if ui.Checkbox(c.Key("restore-discard-report"), &discard, a.tr("Discard this report when restoring")).Changed() {
					s.discardSessionID = ""
					if discard {
						s.discardSessionID = a.sessions.current.ID
					}
				}
			}
			ui.Row(c).Gap(8).Children(func() {
				ui.Spacer(c)
				if ui.Button(c, a.tr("Cancel")).Clicked() {
					s.resetRestore()
				}
				if ui.Button(c, a.tr("Confirm restore")).TextColor(t.Danger).Disabled(a.storageLocked() || !a.sessionReadyForRestore()).Clicked() {
					a.restoreSelected()
				}
			})
		})
	})
	if !s.confirm {
		s.resetRestore()
	}
}
