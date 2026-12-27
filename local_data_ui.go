package main

import (
	"path/filepath"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"netscope/internal/journal"
	"netscope/internal/session"
)

func (a *workspace) localDataUnavailable(c *ui.Context) {
	t := c.Theme()
	ui.Text(c, a.tr("Local database unavailable")).FontSize(12).TextColor(t.Warning)
	if a.library.problem != "" {
		ui.Text(c, a.library.problem).SingleLine().FontSize(11).TextColor(t.TextMuted).Tooltip(a.library.problem)
	}
	if a.dataDir == "" {
		return
	}
	ui.Text(c, a.tr("Reopening loads saved settings and applies retention. Temporary history will be cleared, never imported.")).FontSize(11).TextColor(t.TextMuted)
	if ui.Button(c, a.tr("Retry opening database")).Disabled(a.storageInUse() || a.settingsChanged()).Clicked() {
		a.retryLocalData()
	}
}

func (a *workspace) storageCheckDialog(c *ui.Context) {
	s := &a.settings
	v := s.check
	t := c.Theme()
	ui.Modal(c.Key("storage-check"), &s.showCheck, func() {
		ui.Column(c).Width(432).MaxWidthPercent(95).Gap(12).Children(func() {
			ui.Row(c).AlignItems(ui.Center).Children(func() {
				ui.Text(c, a.tr("Local storage")).FontSize(18).Bold().Grow(1)
				ui.Text(c, v.At.Local().Format("2006-01-02 15:04:05")).FontSize(11).TextColor(t.TextMuted)
			})
			ui.Text(c, a.tr("SQLite quick check and saved data validation passed")).FontSize(13).Bold().TextColor(t.Success)
			ui.Column(c).Gap(7).Padding(12).Radius(cardRadius).Border(1, t.Border).Background(t.Background).Children(func() {
				for _, row := range []struct {
					label    string
					n, limit int
				}{
					{"Observations", v.Counts.Records, journal.MaxRecords},
					{"Saved sessions", v.Counts.Sessions, session.MaxSessions},
					{"Monitors", v.Counts.Tasks, journal.MaxTasks},
					{"Saved targets", v.Counts.Presets, journal.MaxTargets},
				} {
					ui.Row(c.Key(row.label)).Children(func() {
						ui.Text(c, a.tr(row.label)).Grow(1).FontSize(12)
						ui.Textf(c, "%d / %d", row.n, row.limit).FontSize(12).FontFeatures("tnum")
					})
				}
				ui.Divider(c)
				history := "History off"
				if v.SaveHistory {
					history = "History on"
				}
				ui.Textf(c, a.tr("Saved settings · %d days · %s"), v.Retention, a.tr(history)).FontSize(12).Bold()
				ui.Textf(c, a.tr("Database schema %d · %.2f MiB"), v.Schema, float64(v.Bytes)/(1<<20)).FontSize(11).TextColor(t.TextMuted)
			})
			ui.Text(c, a.tr("Read-only check. Backups and exports were not checked. Failed writes were not repeated.")).FontSize(12).TextColor(t.TextMuted)
			ui.Row(c).Gap(8).Children(func() {
				if ui.Button(c, a.tr("Show in folder")).Clicked() {
					mygo.Shell.ShowItemInFolder(filepath.Join(a.library.store.Dir, "history.sqlite3"))
				}
				ui.Spacer(c)
				if ui.PrimaryButton(c, a.tr("Close")).Clicked() {
					s.showCheck = false
				}
			})
		})
	})
}
