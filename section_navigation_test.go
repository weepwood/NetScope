package main

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestSectionCommandsBilingualOnlyNavigate(t *testing.T) {
	a := libraryWorkspace(t)
	a.target = "https://fixture.test/private?ignored=yes"
	a.sessions.target = "https://unchanged.test"
	a.network.target = "https://unchanged.test/transfer"
	tt := ui.NewTester(a.view, 800, 560)
	run := func(query string, page int, title string) {
		t.Helper()
		tt.Key(ui.Cmd, ui.KeyK)
		tt.Type(query)
		tt.Frame()
		if !tt.HasText(a.tr("Open") + " · " + a.tr(title)) {
			t.Fatal("wrong destination label", query, tt.Texts())
		}
		tt.Key(0, ui.KeyEnter)
		tt.Frame()
		waitDB(t, a)
		tt.Frame()
		if a.commands.open || a.page != page || a.anyBusy() || a.storageBusy() || a.library.scheduler.EnabledCount() != 0 || a.network.authorized || a.sessions.authorized || a.network.target != "https://unchanged.test/transfer" || a.sessions.target != "https://unchanged.test" {
			t.Fatal("navigation changed the plan or executed an action", query, a.page, tt.Texts())
		}
	}
	run("backup", 14, "Backup and recovery")
	if a.settings.scroll.Y <= 0 || a.settings.confirm {
		t.Fatal("missed backups")
	}
	run("language", 14, "Appearance")
	if a.settings.scroll.Y != 0 {
		t.Fatal("appearance not revealed")
	}
	run("a/b", analysisPage, "A/B comparison")
	if a.analysis.tab != 2 {
		t.Fatal(a.analysis.tab)
	}
	run("preset", analysisPage, "Saved targets")
	if a.analysis.tab != 0 {
		t.Fatal(a.analysis.tab)
	}
	run("related", analysisPage, "Related evidence")
	if a.analysis.tab != 1 {
		t.Fatal(a.analysis.tab)
	}
	run("archive", sessionPage, "Saved sessions")
	if a.sessions.tab != 1 {
		t.Fatal("archive not open")
	}
	run("lab", 12, "Local QUIC fault lab")
	if a.readers[12].scroll.Y <= 0 || a.network.labRunning {
		t.Fatal("lab not located")
	}
	run("date", 1, "Custom dates…")
	if !a.library.datePicker.open || a.library.hasFilters() {
		t.Fatal("date picker already applied or missing")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	a.prefs.Language = 1
	tt.Frame()
	run("归档", sessionPage, "Saved sessions")
	run("本地实验", 12, "Local QUIC fault lab")
	run("预设", analysisPage, "Saved targets")
	run("隐私", 14, "Privacy")
	if a.settings.scroll.Y <= 0 {
		t.Fatal("privacy not revealed")
	}
	run("快捷键", 2, "Keyboard shortcuts")
	if !a.shortcutsOpen {
		t.Fatal("shortcut help not shown")
	}
}

func TestAboutVersionAndNavigation(t *testing.T) {
	a := libraryWorkspace(t)
	a.target, a.dataDir = "https://private.test", "private-folder"
	a.navigate(2)
	tt := ui.NewTester(a.view, 800, 560)
	if !tt.HasText("Copy version") || !tt.HasText("v"+appVersion+" · "+buildPlatform()) || strings.Contains(versionSummary(), "private") || !strings.HasPrefix(versionSummary(), "NetScope v"+appVersion+" · ") {
		t.Fatal(tt.Texts())
	}
	if err := tt.Click("View shortcuts"); err != nil || !a.shortcutsOpen {
		t.Fatal(err, tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if err := tt.Click("Privacy settings"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.page != 14 || a.settings.scroll.Y <= 0 || a.settingsChanged() {
		t.Fatal("about opened wrong destination")
	}
	a.revisit(false)
	tt.Frame()
	if err := tt.Click("Go to backups"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.page != 14 || a.settings.scroll.Y <= 0 || a.storageBusy() || a.settings.confirm {
		t.Fatal("backup section")
	}
	waitDB(t, a)
}
