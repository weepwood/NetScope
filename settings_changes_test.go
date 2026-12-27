package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"netscope/internal/journal"
)

func TestSettingsReminderAndPrivacyDestination(t *testing.T) {
	a, _ := backupWorkspace(t)
	a.prefs = journal.DefaultPreferences()
	a.prefs.Language = 0
	a.applyPreferences()
	a.settings.initialized = true
	a.settings.draft = a.prefs
	a.settings.draft.SaveHistory = !a.prefs.SaveHistory
	a.navigate(0)
	tt := ui.NewTester(a.view, 800, 560)
	if err := tt.Click("Unsaved settings"); err != nil {
		t.Fatal(err, tt.Texts())
	}
	tt.Frame()
	if a.page != 14 || a.settings.scroll.Y <= 0 || a.settings.jumpToPrivacy || !a.settingsChanged() {
		t.Fatal("reminder did not return to pending settings")
	}
	if err := tt.Click("Discard changes"); err != nil {
		t.Fatal(err, tt.Texts())
	}
	a.navigate(0)
	tt.Frame()
	if a.settingsChanged() || tt.HasText("Unsaved settings") || a.anyBusy() {
		t.Fatal("stale reminder", tt.Texts())
	}
}

func TestAppearanceChangePreservesToolInputs(t *testing.T) {
	a := libraryWorkspace(t)
	a.prefs = journal.DefaultPreferences()
	a.applyPreferences()
	a.tools.count = 2
	a.advanced.form(5).deadline = 0
	a.advanced.form(8).deadline = 2
	a.settings.draft = a.prefs
	a.settings.draft.Language = 0
	a.settings.draft.Theme = 2
	a.saveSettings()
	waitDB(t, a)
	if a.tools.count != 2 || a.advanced.form(5).deadline != 0 || a.advanced.form(8).deadline != 2 {
		t.Fatal("appearance change overwrote tool inputs")
	}
	a.settings.draft.ProbeCount = 1
	a.saveSettings()
	waitDB(t, a)
	if a.tools.count != 1 || a.advanced.form(5).deadline != 0 || a.advanced.form(8).deadline != 2 {
		t.Fatal("wrong defaults changed")
	}
	a.settings.draft.Deadline = 0
	a.saveSettings()
	waitDB(t, a)
	if a.advanced.form(8).deadline != 0 || a.advanced.form(9).deadline != 0 {
		t.Fatal("explicit deadline not applied")
	}
}

func TestSettingsDraftGuardsAndJump(t *testing.T) {
	a, _ := backupWorkspace(t)
	a.prefs = journal.DefaultPreferences()
	a.prefs.Language = 0
	a.prefs.SaveHistory = false
	a.applyPreferences()
	tt := ui.NewTester(a.view, 800, 560)
	a.settings.draft = journal.DefaultPreferences()
	a.navigate(0)
	a.navigate(14)
	tt.Frame()
	if !a.settingsChanged() || !tt.HasText("Unsaved changes") || !tt.HasText("Applying these changes will enable history for future diagnostics.") {
		t.Fatal(tt.Texts())
	}
	a.reviewBackup()
	if a.storageBusy() || a.settings.confirm {
		t.Fatal("restore could replace the draft")
	}
	if err := tt.Click("Go to backups"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.settings.scroll.Y <= 0 {
		t.Fatal("backup section was not revealed")
	}
	captureAdvanced(t, tt, "p14-settings-draft-en")
	if err := tt.Click("Back to top"); err != nil {
		t.Fatal(err)
	}
	tt.SetSize(1050, 760)
	if err := tt.Click("Discard changes"); err != nil {
		t.Fatal(err)
	}
	if a.settingsChanged() || a.settings.draft.SaveHistory || a.prefs.SaveHistory {
		t.Fatal("discard changed privacy settings")
	}
	if err := tt.Click("Preview restore"); err != nil {
		t.Fatal(err)
	}
	waitStorage(t, a)
	if !a.settings.confirm {
		t.Fatal("discard did not unlock restore")
	}
}

func TestSaveFailurePreservesDraft(t *testing.T) {
	a := libraryWorkspace(t)
	a.navigate(14)
	a.prefs = journal.DefaultPreferences()
	a.settings.initialized = true
	a.settings.draft = a.prefs
	a.settings.draft.SaveHistory = false
	a.library.closeDB()
	a.saveSettings()
	waitDB(t, a)
	if !a.settingsChanged() || !a.prefs.SaveHistory || !a.settings.applyFailed || a.settings.saving {
		t.Fatal("failed save should preserve draft without applying it")
	}
	a.discardSettings()
	if a.settingsChanged() || a.settings.applyFailed {
		t.Fatal("could not discard failed change")
	}
}
