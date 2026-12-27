package main

import (
	"context"
	"fmt"
	"path/filepath"
	"time"

	"github.com/egoist/mygo/ui"
	"netscope/internal/journal"
	"netscope/internal/probe"
)

type settingsState struct {
	scroll                                ui.ScrollState
	jumpToBackup                          bool
	jumpToPrivacy                         bool
	applyNotice                           string
	applyFailed                           bool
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
	discardSessionID                      string
	preview                               journal.BackupPreview
	check                                 journal.StorageCheck
	showCheck                             bool
	notice                                string
}

func (s *settingsState) resetRestore() {
	s.confirm = false
	s.confirmName = ""
	s.discardSessionID = ""
	s.preview = journal.BackupPreview{}
}

func (a *workspace) applyPreferences() {
	a.applyPreferenceChanges(nil)
}

// Initial load and restore apply all defaults. Editing one preference must
// not change unrelated values the user has entered on other pages.
func (a *workspace) applyPreferenceChanges(previous *journal.Preferences) {
	a.library.historyDisabled = !a.prefs.SaveHistory
	if previous == nil || previous.ProbeCount != a.prefs.ProbeCount {
		if a.tools.count != a.prefs.ProbeCount && a.tools.mode != 2 {
			a.tools.probeInputsChanged(false)
		}
		a.tools.count = a.prefs.ProbeCount
	}
	if previous == nil || previous.Deadline != a.prefs.Deadline {
		for i := range a.advanced.forms {
			if a.advanced.forms[i].deadline != a.prefs.Deadline {
				a.advanced.results[i].inputsChanged()
			}
			a.advanced.forms[i].deadline = a.prefs.Deadline
		}
	}
	a.advanced.defaultDeadline = a.prefs.Deadline
	a.advanced.configuredDefaults = true
	a.advanced.keepPrevious = a.prefs.SaveHistory
	if !a.prefs.SaveHistory {
		a.history = nil
		if a.sessions.saveFailed() {
			a.sessions.memoryOnly = true
			a.sessions.notice = "Session kept in memory only"
			if a.library.problem == "Session not saved" {
				a.library.problem = ""
			}
		}
		a.sessions.failedSave = nil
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

func (a *workspace) settingsChanged() bool {
	return a.settings.initialized && a.settings.draft != a.prefs
}

func (a *workspace) openPrivacy() {
	a.navigate(14)
	a.settings.jumpToPrivacy, a.settings.jumpToBackup = true, false
}

// Start at the first changed section. A reminder about the appearance
// must not land below the very controls the user needs to review.
func (a *workspace) reviewSettingsDraft() {
	a.navigate(14)
	s := &a.settings
	other := s.draft
	other.SaveHistory = a.prefs.SaveHistory
	s.jumpToPrivacy = other == a.prefs && s.draft.SaveHistory != a.prefs.SaveHistory
	s.jumpToBackup, s.scroll.Y = false, 0
}

func (a *workspace) discardSettings() {
	s := &a.settings
	if s.saving {
		return
	}
	s.draft = a.prefs
	s.applyNotice, s.applyFailed = "", false
}

func (s *settingsState) saveProblem() {
	s.saving = false
	s.applyNotice = "Settings could not be saved. Your changes are still here."
	s.applyFailed = true
}

func (a *workspace) saveSettings() {
	s := &a.settings
	if a.anyBusy() || a.library.scheduler.EnabledCount() > 0 || s.saving || s.fileResult != nil || a.closing {
		return
	}
	if e := s.draft.Validate(); e != nil {
		s.saveProblem()
		return
	}
	s.applyNotice, s.applyFailed = "", false
	draft := s.draft
	apply := func() {
		previous := a.prefs
		a.prefs = draft
		a.applyPreferenceChanges(&previous)
		s.applyNotice = "Preferences applied"
		if a.library.store == nil {
			s.applyNotice = "Preferences applied for this session only"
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
			s.saveProblem()
			return
		}
		apply()
	}
	if e := a.library.db.submitOrError(job); e != nil {
		s.saveProblem()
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
	locked := a.anyBusy() || a.library.scheduler.EnabledCount() > 0 || s.fileResult != nil
	before := s.draft
	ui.Scroll(c.Key("settings-scroll")).TrackScroll(&s.scroll).Grow(1).Padding(pageInset).Gap(sectionGap).Children(func() {
		ui.Column(c).Padding(12).Gap(8).Background(t.Surface).Border(1, t.Border).Radius(cardRadius).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, a.tr("Appearance")).FontSize(16).Bold().Grow(1)
				if ui.Button(c, a.tr("Go to backups")).Clicked() {
					s.jumpToBackup = true
				}
			})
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
			privacy := ui.Text(c, a.tr("Privacy")).FontSize(16).Bold()
			if s.jumpToPrivacy {
				privacy.ScrollIntoView(ui.ScrollIntoViewOptions{Block: ui.ScrollStart})
				s.jumpToPrivacy = false
			}
			ui.Checkbox(c.Key("history-enabled"), &s.draft.SaveHistory, a.tr("Save diagnostic history")).Disabled(locked)
			if a.library.store == nil {
				ui.Text(c, a.tr("Only temporary connection reports can be kept until the database reopens or the app closes.")).FontSize(11).TextColor(t.TextMuted)
			} else {
				ui.Text(c, a.tr("Disabling history prevents new records and monitoring; existing history remains.")).FontSize(11).TextColor(t.TextMuted)
			}
			if a.library.scheduler.EnabledCount() > 0 {
				a.pauseMonitorsHint(c)
			} else if locked && !s.saving && s.fileResult == nil {
				ui.Text(c, a.tr("Pause monitors and finish active tasks before changing settings.")).FontSize(11).TextColor(t.TextMuted)
			}
			if s.draft != before {
				s.applyNotice, s.applyFailed = "", false
			}
			changed := a.settingsChanged()
			if s.applyFailed {
				ui.Text(c, a.tr(s.applyNotice)).FontSize(12).TextColor(t.Warning)
			}
			if !a.prefs.SaveHistory && s.draft.SaveHistory {
				ui.Text(c, a.tr("Applying these changes will enable history for future diagnostics.")).FontSize(11).TextColor(t.Warning)
			}
			ui.Row(c).Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
				switch {
				case s.saving:
					ui.Text(c, a.tr("Saving local changes…")).FontSize(12).TextColor(t.TextMuted).Grow(1)
				case changed:
					ui.Text(c, a.tr("Unsaved changes")).FontSize(12).TextColor(t.Warning).Grow(1)
					if ui.Button(c, a.tr("Discard changes")).Clicked() {
						a.discardSettings()
					}
				case s.applyNotice != "" && !s.applyFailed:
					ui.Text(c, a.tr(s.applyNotice)).FontSize(12).TextColor(t.Success).Grow(1)
				default:
					ui.Spacer(c)
				}
				if ui.Button(c, a.tr("Reset defaults")).Disabled(locked).Clicked() {
					s.draft = journal.DefaultPreferences()
					s.applyNotice, s.applyFailed = "", false
				}
				if ui.PrimaryButton(c, a.tr("Apply settings")).Disabled(locked || s.draft == a.prefs).Clicked() {
					a.saveSettings()
				}
			})
		})
		panel := ui.Column(c).Padding(14).Gap(10).Radius(9).Border(1, t.Border).Background(t.Surface)
		if s.jumpToBackup {
			panel.ScrollIntoView(ui.ScrollIntoViewOptions{Block: ui.ScrollStart})
			s.jumpToBackup = false
		}
		panel.Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, a.tr("Backup and recovery")).FontSize(16).Bold().Grow(1)
				if s.scroll.Y > 0 && ui.Button(c, a.tr("Back to top")).Clicked() {
					s.scroll.Y = 0
				}
				if a.library.store != nil && ui.Button(c, a.tr("Check storage")).Disabled(a.storageLocked()).Clicked() {
					a.checkLocalData()
				}
			})
			if a.settingsChanged() && !s.saving {
				ui.Text(c, a.tr("Apply or discard your settings before restoring or reopening local data.")).FontSize(11).TextColor(t.Warning)
			}
			if a.library.store == nil {
				a.localDataUnavailable(c)
				return
			}
			if a.library.problem != "" {
				ui.Text(c, a.tr("Last storage error")).FontSize(12).Bold().TextColor(t.Warning).Tooltip(a.library.problem)
				ui.Text(c, a.tr(a.library.problem)).FontSize(11).SingleLine().TextColor(t.TextMuted).Tooltip(a.tr(a.library.problem))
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
	if a.anyBusy() || a.library.scheduler.EnabledCount() > 0 || !s.confirm || a.library.store == nil || a.settingsChanged() {
		return
	}
	if s.confirmName == "" || s.confirmName != s.selected || s.confirmName != s.preview.Name || a.page != 14 {
		s.resetRestore()
		s.notice = "Backup selection changed; confirm again"
		return
	}
	if !a.sessionReadyForRestore() {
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
	a.reportNote = ""
	if a.lastTask.page != 14 {
		a.lastTask = taskReceipt{}
	}
	a.readers = [len(pages)]resultViewport{}
	a.tools.samples = nil
	a.tools.hold = nil
	a.tools.records = nil
	a.tools.selectedSample, a.tools.config, a.tools.query = 0, probe.Config{}, ""
	a.tools.message, a.tools.dnsMessage = "", ""
	a.tools.probeEdited, a.tools.dnsEdited = false, false
	a.advanced.results = [5]advancedResult{}
	a.network.route = nil
	a.network.rounds = nil
	a.network.routeDetail, a.network.routeEdited = 0, false
	a.network.clearTransfers()
	a.network.message = [3]string{}
	a.network.ip, a.network.ipEdited = nil, false
	a.network.localAddressView = localAddressView{}
	a.network.clearLab()
	s.notice = "Restore completed; reloading local workspace…"
	a.reloadLocalData(a.library.store, func(e error) {
		label := "Restore complete; safety backup"
		if e != nil {
			label = "Restored, but settings could not be loaded. History is off. Safety backup"
		}
		s.notice = fmt.Sprintf("%s: %s", a.tr(label), filepath.Base(safety))
	})
}
