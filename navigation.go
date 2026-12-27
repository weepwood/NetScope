package main

import "github.com/egoist/mygo/ui"

func (a *workspace) navigate(page int) {
	if page < 0 || page >= len(pages) || a.page == page {
		return
	}
	if a.storage.kind == "preview" || a.storage.kind == "check" {
		a.cancelStorage()
	}
	a.settings.resetRestore()
	a.settings.showCheck = false
	a.settings.picker = backupPicker{}
	a.library.exportOpen = false
	a.library.retentionOpen = false
	a.library.resetRetention()
	a.library.confirmDelete = 0
	a.network.revokeTransfer()
	a.tools.revokeEcho()
	if a.page >= 5 && a.page <= 9 {
		a.advanced.forms[a.page-5].clearSignIn()
	}
	a.analysis.remove = 0
	a.sessions.revoke()
	a.sessions.remove = ""
	a.sessions.clear = false
	if page == sessionPage {
		a.sessions.loaded = false
	}
	if a.page == sessionPage {
		a.sessions.saved = nil
		a.sessions.loaded = false
	}
	if a.page == analysisPage {
		a.analysis.records = nil
		a.analysis.recent = nil
		a.analysis.loaded = false
	}
	if page == analysisPage {
		a.analysis.loaded = false
	}
	a.page = page
}
func (a *workspace) shortcuts(c *ui.Context) {
	// Do not consume keys needed by native text fields or popup controls.
	if a.commands.open || a.settings.confirm || a.settings.showCheck || a.settings.picker.open || a.library.exportOpen || a.library.retentionOpen {
		return
	}
	if c.Shortcut(ui.Cmd, ui.KeyK) {
		a.openCommands()
		return
	}
	if c.FocusTakesText() {
		return
	}
	if c.Shortcut(0, ui.KeyF6) {
		a.navigate(1)
	}
	if c.Shortcut(0, ui.KeyF7) {
		a.navigate(10)
	}
	if c.Shortcut(0, ui.KeyF8) {
		a.navigate(14)
	}
}
