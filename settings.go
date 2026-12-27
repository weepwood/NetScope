package main

import (
	"context"
	"fmt"
	"path/filepath"
	"time"

	"github.com/egoist/mygo/ui"
	"netscope/internal/journal"
)

type settingsState struct {
	initialized                           bool
	loadingBackups, backupsLoaded, saving bool
	draft                                 journal.Preferences
	backups                               []string
	selected                              string
	confirm                               bool
	confirmName                           string
	notice                                string
}

func (a *workspace) applyPreferences() {
	a.library.historyDisabled = !a.prefs.SaveHistory
	a.tools.count = a.prefs.ProbeCount
	for i := range a.advanced.forms {
		a.advanced.forms[i].deadline = a.prefs.Deadline
	}
	a.advanced.defaultDeadline = a.prefs.Deadline
	a.advanced.configuredDefaults = true
	a.advanced.keepPrevious = a.prefs.SaveHistory
	if !a.prefs.SaveHistory {
		a.library.scheduler.PauseAll()
		for i := range a.advanced.results {
			a.advanced.results[i].previous = nil
		}
	}
}
func (a *workspace) refreshBackups() {
	if a.library.store == nil || a.storageBusy() || a.settings.loadingBackups {
		return
	}
	s := &a.settings
	s.loadingBackups = true
	job := journalJob{kind: "list backups", timeout: 5 * time.Second, run: func(_ context.Context, store *journal.Store) (any, error) { return store.Backups() }}
	job.apply = func(value any, e error) {
		s.loadingBackups = false
		s.backupsLoaded = true
		if e != nil {
			s.notice = e.Error()
			return
		}
		list, ok := value.([]string)
		if !ok {
			s.notice = "Invalid backup list"
			return
		}
		s.backups = list
		found := false
		for _, v := range list {
			if v == s.selected {
				found = true
			}
		}
		if !found {
			s.selected = ""
			if len(list) > 0 {
				s.selected = list[0]
			}
		}
	}
	if e := a.library.db.submitOrError(job); e != nil {
		s.loadingBackups = false
		s.notice = e.Error()
	}
}

func (a *workspace) saveSettings() {
	s := &a.settings
	if a.anyBusy() || a.library.scheduler.EnabledCount() > 0 || s.saving {
		return
	}
	if e := s.draft.Validate(); e != nil {
		s.notice = e.Error()
		return
	}
	draft := s.draft
	apply := func() {
		a.prefs = draft
		a.applyPreferences()
		if !a.prefs.SaveHistory {
			a.history = nil
		}
		s.notice = "Preferences applied"
		if a.library.store == nil {
			s.notice = "Preferences applied for this session only"
		}
	}
	if a.library.store == nil {
		apply()
		return
	}
	s.saving = true
	job := journalJob{kind: "save preferences", write: true, run: func(ctx context.Context, store *journal.Store) (any, error) {
		return nil, store.SetPreferences(ctx, draft)
	}}
	job.apply = func(_ any, e error) {
		s.saving = false
		if e != nil {
			s.notice = e.Error()
			return
		}
		apply()
	}
	if e := a.library.db.submitOrError(job); e != nil {
		s.saving = false
		s.notice = e.Error()
	}
}

func (a *workspace) settingsView(c *ui.Context) {
	s := &a.settings
	t := c.Theme()
	if !s.initialized {
		s.initialized = true
		s.draft = a.prefs
		a.refreshBackups()
	}
	locked := a.anyBusy() || a.library.scheduler.EnabledCount() > 0
	ui.Scroll(c.Key("settings-scroll")).Grow(1).Padding(pageInset).Gap(sectionGap).Children(func() {
		ui.Column(c).Padding(12).Gap(8).Background(t.Surface).Border(1, t.Border).Radius(cardRadius).Children(func() {
			ui.Text(c, a.tr("Appearance")).FontSize(16).Bold()
			ui.Row(c).Gap(10).Wrap().Children(func() {
				ui.Text(c, a.tr("Language")).Width(115).FontSize(12)
				ui.Segmented(c.Key("language"), &s.draft.Language, "English", "简体中文").Label(a.tr("Language")).Disabled(locked)
			})
			ui.Row(c).Gap(10).Wrap().Children(func() {
				ui.Text(c, a.tr("Theme")).Width(115).FontSize(12)
				ui.Segmented(c.Key("theme"), &s.draft.Theme, a.tr("System"), a.tr("Light"), a.tr("Dark")).Disabled(locked)
			})
			ui.Divider(c)
			ui.Text(c, a.tr("Diagnostic defaults")).FontSize(16).Bold()
			ui.Row(c).Gap(10).Wrap().Children(func() {
				ui.Text(c, a.tr("Samples per family")).Width(115).FontSize(12)
				ui.Segmented(c.Key("default-count"), &s.draft.ProbeCount, "5", "10", "20").Disabled(locked)
			})
			ui.Row(c).Gap(10).Wrap().Children(func() {
				ui.Text(c, a.tr("Protocol deadline")).Width(115).FontSize(12)
				ui.Segmented(c.Key("default-deadline"), &s.draft.Deadline, "10 s", "20 s", "60 s").Disabled(locked)
			})
			ui.Divider(c)
			ui.Text(c, a.tr("Privacy")).FontSize(16).Bold()
			ui.Checkbox(c.Key("history-enabled"), &s.draft.SaveHistory, a.tr("Save diagnostic history")).Disabled(locked)
			ui.Text(c, a.tr("Disabling history prevents new records and monitoring; existing history remains.")).FontSize(11).TextColor(t.TextMuted)
			if locked {
				ui.Text(c, a.tr("Pause monitors and finish active tasks before changing settings.")).FontSize(11).TextColor(t.TextMuted)
			}
			ui.Row(c).Gap(8).Children(func() {
				ui.Spacer(c)
				if ui.Button(c, a.tr("Reset defaults")).Disabled(locked).Clicked() {
					s.draft = journal.DefaultPreferences()
				}
				if ui.PrimaryButton(c, a.tr("Apply settings")).Disabled(locked || s.draft == a.prefs).Clicked() {
					a.saveSettings()
				}
			})
		})
		ui.Column(c).Padding(14).Gap(10).Radius(9).Border(1, t.Border).Background(t.Surface).Children(func() {
			ui.Text(c, a.tr("Backup and recovery")).FontSize(16).Bold()
			if a.library.store == nil {
				ui.Text(c, a.tr("Local database unavailable")).FontSize(12).TextColor(t.TextMuted)
				return
			}
			ui.Text(c, a.tr("Logical JSON backups contain history, sessions, monitors, presets and preferences. They are not encrypted.")).FontSize(11).TextColor(t.TextMuted)
			path := filepath.Join(a.library.store.Dir, "backups")
			ui.Text(c, path).FontSize(11).TextColor(t.TextMuted).SingleLine().Tooltip(path)
			locked := a.storageLocked()
			ui.Row(c).Gap(8).Wrap().Children(func() {
				if ui.Button(c, a.tr("Create backup")).Disabled(locked || s.confirm).Clicked() {
					a.startBackup()
				}
				if ui.Button(c, a.tr("Refresh backups")).Disabled(locked).Clicked() {
					s.confirm = false
					s.confirmName = ""
					a.refreshBackups()
				}
			})
			if len(s.backups) > 0 {
				if ui.Select(c.Key("backup-selection"), &s.selected, s.backups).Disabled(locked).Changed() {
					s.confirm = false
					s.confirmName = ""
				}
				if !s.confirm {
					if ui.Button(c, a.tr("Restore selected backup")).Disabled(locked).Clicked() {
						s.confirm = true
						s.confirmName = s.selected
					}
				} else {
					ui.Text(c, a.tr("Restore replaces records, monitors and settings; v2+ replaces presets, v3 replaces sessions. A safety backup is created first.")).FontSize(12).Bold()
					ui.Text(c, s.confirmName).FontSize(10).TextColor(t.TextMuted).SingleLine()
					ui.Row(c).Gap(8).Children(func() {
						if ui.Button(c, a.tr("Cancel")).Clicked() {
							s.confirm = false
							s.confirmName = ""
						}
						if ui.Button(c, a.tr("Confirm restore")).Disabled(locked).Clicked() {
							a.restoreSelected()
						}
					})
				}
			} else if s.loadingBackups {
				ui.Text(c, a.tr("Loading backups…")).FontSize(11).TextColor(t.TextMuted)
			} else {
				ui.Text(c, a.tr("No backups yet")).FontSize(11).TextColor(t.TextMuted)
			}
		})
		if s.notice != "" {
			ui.Text(c, a.tr(s.notice)).FontSize(12).TextColor(t.TextMuted)
		}
	})
}
func (a *workspace) restoreSelected() {
	s := &a.settings
	if a.anyBusy() || a.library.scheduler.EnabledCount() > 0 || !s.confirm || a.library.store == nil {
		return
	}
	if s.confirmName == "" || s.confirmName != s.selected {
		s.confirm = false
		s.confirmName = ""
		s.notice = "Backup selection changed; confirm again"
		return
	}
	a.startRestore(s.confirmName)
}
func (a *workspace) finishRestore(safety string) {
	s := &a.settings
	store := a.library.store
	a.library.closeDB()
	// No result may be persisted under the previous privacy policy while
	// the restored preferences are still being read.
	a.library = libraryState{reloading: true, historyDisabled: true}
	a.history = nil
	a.analysis = analysisState{}
	a.sessions = sessionState{}
	a.report = nil
	a.tools.samples = nil
	a.tools.hold = nil
	a.tools.records = nil
	a.advanced.results = [5]advancedResult{}
	a.network.route = nil
	a.network.rounds = nil
	a.network.transfers = nil
	a.network.points = nil
	a.network.labels = nil
	a.network.speedWindow.reset()
	a.network.speedRoute = 0
	a.network.speedIndex = 0
	a.network.ip = nil
	a.network.labReport = nil
	s.confirm = false
	s.confirmName = ""
	s.backupsLoaded = false
	s.loadingBackups = false
	s.notice = "Restore completed; reloading local workspace…"
	a.library.initAsync(store, func(p journal.Preferences, e error) {
		a.library.reloading = false
		if e != nil {
			a.library.fail(e)
			p = journal.DefaultPreferences()
			p.SaveHistory = false
		}
		a.prefs = p
		a.applyPreferences()
		s.draft = a.prefs
		s.backupsLoaded = false
		a.refreshBackups()
		label := "Restore complete; safety backup"
		if e != nil {
			label = "Restored, but settings could not be loaded. History is off. Safety backup"
		}
		s.notice = fmt.Sprintf("%s: %s", a.tr(label), filepath.Base(safety))
	})
}
