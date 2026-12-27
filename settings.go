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
	fileResult                            chan fileSelection
	initialized                           bool
	loadingBackups, backupsLoaded, saving bool
	draft                                 journal.Preferences
	backups                               []journal.BackupInfo
	picker                                backupPicker
	backupListError                       bool
	selected                              string
	confirm                               bool
	confirmName                           string
	preview                               journal.BackupPreview
	check                                 journal.StorageCheck
	showCheck                             bool
	notice                                string
}

func (s *settingsState) resetRestore() {
	s.confirm = false
	s.confirmName = ""
	s.preview = journal.BackupPreview{}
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
		a.history = nil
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
	job := journalJob{kind: "list backups", timeout: 5 * time.Second, run: func(ctx context.Context, store *journal.Store) (any, error) { return store.ListBackups(ctx) }}
	job.apply = func(value any, e error) {
		s.loadingBackups = false
		s.backupsLoaded = true
		s.backupListError = e != nil
		s.picker = backupPicker{}
		if e != nil {
			s.selected, s.backups = "", nil
			return
		}
		s.backups = value.([]journal.BackupInfo)
		if !s.selectedBackup().CanPreview() {
			s.selected = ""
			for _, item := range s.backups {
				if item.CanPreview() {
					s.selected = item.Name
					break
				}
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
	}
	if !s.backupsLoaded && !s.loadingBackups && !a.library.reloading {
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
			if a.library.store == nil {
				ui.Text(c, a.tr("Only temporary connection reports can be kept until the database reopens or the app closes.")).FontSize(11).TextColor(t.TextMuted)
			} else {
				ui.Text(c, a.tr("Disabling history prevents new records and monitoring; existing history remains.")).FontSize(11).TextColor(t.TextMuted)
			}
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
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, a.tr("Backup and recovery")).FontSize(16).Bold().Grow(1)
				if a.library.store != nil && ui.Button(c, a.tr("Check storage")).Disabled(a.storageLocked()).Clicked() {
					a.checkLocalData()
				}
			})
			if a.library.store == nil {
				a.localDataUnavailable(c)
				return
			}
			if a.library.problem != "" {
				ui.Text(c, a.tr("Last storage error")).FontSize(12).Bold().TextColor(t.Warning).Tooltip(a.library.problem)
				ui.Text(c, a.library.problem).FontSize(11).SingleLine().TextColor(t.TextMuted).Tooltip(a.library.problem)
			}
			ui.Text(c, a.tr("Logical JSON backups contain history, sessions, monitors, presets and preferences. They are not encrypted.")).FontSize(11).TextColor(t.TextMuted)
			a.backupControls(c)
		})
		if s.notice != "" {
			ui.Text(c, a.tr(s.notice)).FontSize(12).TextColor(t.TextMuted)
		}
	})
	if s.confirm {
		a.restoreDialog(c)
	} else if s.showCheck {
		a.storageCheckDialog(c)
	} else if s.picker.open {
		a.backupPickerDialog(c)
	}
}
func (a *workspace) restoreSelected() {
	s := &a.settings
	if a.anyBusy() || a.library.scheduler.EnabledCount() > 0 || !s.confirm || a.library.store == nil {
		return
	}
	if s.confirmName == "" || s.confirmName != s.selected || s.confirmName != s.preview.Name || a.page != 14 {
		s.resetRestore()
		s.notice = "Backup selection changed; confirm again"
		return
	}
	a.startRestore(s.preview)
}
func (a *workspace) finishRestore(safety string) {
	s := &a.settings
	s.selected = filepath.Base(safety)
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
	s.notice = "Restore completed; reloading local workspace…"
	a.reloadLocalData(a.library.store, func(e error) {
		label := "Restore complete; safety backup"
		if e != nil {
			label = "Restored, but settings could not be loaded. History is off. Safety backup"
		}
		s.notice = fmt.Sprintf("%s: %s", a.tr(label), filepath.Base(safety))
	})
}
