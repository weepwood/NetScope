package main

import "github.com/egoist/mygo/ui"

var (
	resultsIcon = navIcon(`<path d="M12 3v13m-5-5 5 5 5-5M5 21h14"/>`)
	inputsIcon  = navIcon(`<path d="M12 21V8m-5 5 5-5 5 5M5 3h14"/>`)
	backIcon    = navIcon(`<path d="M15 5l-7 7 7 7"/>`)
	nextIcon    = navIcon(`<path d="M9 5l7 7-7 7"/>`)
	keysIcon    = navIcon(`<rect x="2" y="5" width="20" height="14" rx="3"/><path d="M6 9h.1m3.9 0h.1m3.9 0h.1m3.9 0h.1M6 12h.1m3.9 0h.1m3.9 0h.1m3.9 0h.1M8 15h8"/>`)
)

func (a *workspace) navigationControls(c *ui.Context) {
	button := func(name, hint string, icon *ui.SVG, disabled bool) bool {
		b := ui.Button(c.Key(name), "").Label(a.tr(name)).Tooltip(hint).Size(32, 30).Padding(0).Disabled(disabled)
		b.Children(func() { ui.Icon(c, icon).FontSize(17) })
		return b.Clicked()
	}
	ui.Row(c.Key("page-navigation")).Gap(5).Children(func() {
		if action := a.readers[a.page].action(); action != "" {
			icon := resultsIcon
			if action == "Back to inputs" {
				icon = inputsIcon
			}
			if button(action, a.tr(action)+"  F4", icon, false) {
				a.jumpResults()
			}
		}
		for _, forward := range []bool{false, true} {
			name, stack, icon := "Back", a.trail.back, backIcon
			if forward {
				name, stack, icon = "Forward", a.trail.forward, nextIcon
			}
			_, _, binding := pageShortcut(forward)
			hint := a.tr(name)
			if n := len(stack); n > 0 {
				hint += " · " + a.tr(pages[stack[n-1]].title)
			}
			if button(name, hint+"  "+binding, icon, len(stack) == 0) {
				a.revisit(forward)
			}
		}
		if button("Keyboard shortcuts", a.tr("Keyboard shortcuts")+"  F1", keysIcon, false) {
			a.shortcutsOpen = true
		}
	})
}

func (a *workspace) shortcutGuide(c *ui.Context) {
	if !a.shortcutsOpen {
		return
	}
	ui.Modal(c.Key("shortcut-guide"), &a.shortcutsOpen, func() {
		t := c.Theme()
		_, _, back := pageShortcut(false)
		_, _, forward := pageShortcut(true)
		ui.Column(c).Width(420).MaxWidthPercent(94).Gap(10).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, a.tr("Keyboard shortcuts")).FontSize(18).Bold().Grow(1)
				if ui.Button(c, a.tr("Close")).Clicked() {
					a.shortcutsOpen = false
				}
			})
			ui.Scroll(c.Key("key-list")).Height(300).Gap(6).Children(func() {
				for _, pair := range [][2]string{
					{"Quick navigation", shortcutLabel()}, {"Choose a search result", "↑  ↓"},
					{"Open selected tool", "Enter"}, {"Clear search or close", "Esc"},
					{"Back", back}, {"Forward", forward}, {"Results / inputs", "F4"}, {"History", "F6"},
					{"Monitor", "F7"}, {"Settings", "F8"}, {"Keyboard shortcuts", "F1"},
				} {
					ui.Row(c.Key(pair[0])).Padding(4, 8).Gap(8).AlignItems(ui.Center).Children(func() {
						ui.Text(c, a.tr(pair[0])).Grow(1).MinWidth(0).FontSize(13)
						ui.Text(c, pair[1]).FontSize(12).Bold().TextColor(t.TextMuted)
					})
				}
			})
			ui.Divider(c)
			ui.Text(c, a.tr("Page shortcuts pause while editing text. Quick navigation never starts a request.")).FontSize(11).TextColor(t.TextMuted)
		})
	})
}
