package main

import (
	"net"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"netscope/internal/diagnostic"
	"netscope/internal/probe"
)

type commandState struct {
	open   bool
	query  string
	cursor int
	reuse  bool
	target reusableTarget
}
type reusableTarget struct{ origin, host, port string }

// These are destinations only. Index static labels, never user-entered
// targets, report data, backup names or the contents of a text field.
var sectionCommands = []struct {
	page         int
	label, words string
}{
	{1, "Custom dates…", "date dates calendar 日期 日历 自定义日期"},
	{2, "Keyboard shortcuts", "f1 keyboard shortcut shortcuts 快捷键 键盘"},
	{10, "New monitor…", "new add 新建 添加 新增"},
	{12, "Local QUIC fault lab", "quic lab loopback local 实验 本地实验 回环"},
	{14, "Backup and recovery", "backup backups restore recovery storage sqlite 备份 恢复 存储"},
	{14, "Privacy", "privacy 隐私"},
	{14, "Appearance", "appearance theme language 外观 主题 语言"},
	{analysisPage, "Saved targets", "preset presets target targets 预设 目标"},
	{analysisPage, "Related evidence", "related 关联 相关 关联证据"},
	{analysisPage, "A/B comparison", "comparison compare a/b 对照 比较 对比"},
	{sessionPage, "Saved sessions", "archive archived saved 归档 已保存"},
}

func (a *workspace) commandSection(page int, query string) string {
	if page == sessionPage && a.sessions.busy || page == 1 && (a.library.store == nil || a.library.removal.ids != nil || a.storageBusy()) ||
		page == 10 && a.library.store == nil {
		return ""
	}
	for _, destination := range sectionCommands {
		if page != destination.page {
			continue
		}
		for _, word := range strings.Fields(strings.ToLower(query)) {
			if strings.Contains(" "+destination.words+" ", " "+word+" ") {
				return destination.label
			}
		}
	}
	return ""
}

func (a *workspace) openSection(label string) {
	switch label {
	case "Backup and recovery":
		a.settings.jumpToBackup, a.settings.jumpToPrivacy = true, false
	case "Privacy":
		a.openPrivacy()
	case "Appearance":
		a.settings.scroll.Y = 0
	case "Saved targets":
		a.analysis.tab, a.analysis.scroll.Y = 0, 0
	case "Related evidence":
		a.analysis.tab, a.analysis.scroll.Y = 1, 0
	case "A/B comparison":
		a.analysis.tab, a.analysis.scroll.Y = 2, 0
	case "Saved sessions":
		a.openSavedSessions()
	case "Local QUIC fault lab":
		a.network.revealLab = true
	case "New monitor…":
		a.library.monitorJump = "add"
	case "Keyboard shortcuts":
		a.shortcutsOpen = true
	case "Custom dates…":
		a.library.openDates(time.Now())
	}
}

// Both presets and quick navigation reuse a direct target. Never carry a
// previous draft, proxy sign-in, request mode or echo consent to a new host.
func (a *workspace) setDirectTarget(t reusableTarget, page, deadline int) {
	if page >= 0 && page < len(a.readers) {
		a.readers[page].scroll.Y = 0
	}
	switch page {
	case 0:
		a.diagnosticInputsChanged()
		a.target = t.origin
	case 3:
		if a.tools.host != t.host || a.tools.port != t.port || a.tools.holdEcho {
			a.tools.probeInputsChanged(false)
		}
		a.tools.host, a.tools.port = t.host, t.port
		a.tools.holdEcho = false
		a.tools.revokeEcho()
	case 4:
		if a.tools.dnsHost != t.host {
			a.tools.dnsInputsChanged(false)
		}
		a.tools.dnsHost = t.host
	case 5, 6:
		target := t.origin
		if page == 6 {
			target = net.JoinHostPort(t.host, t.port)
		}
		form := a.advanced.form(page)
		next := advancedForm{initialized: true, target: target, deadline: deadline}
		if *form != next {
			a.advanced.results[page-5].inputsChanged()
		}
		*form = next
	case 11:
		if a.network.routeHost != t.host {
			a.network.routeInputsChanged()
		}
		a.network.routeHost = t.host
	}
}

func shortcutLabel() string {
	if runtime.GOOS == "darwin" {
		return "⌘K"
	}
	return "Ctrl+K"
}
func safeTarget(raw string) reusableTarget {
	t, e := diagnostic.Parse(raw)
	if e != nil {
		return reusableTarget{}
	}
	host, e := probe.Host(t.Host)
	if e != nil {
		return reusableTarget{}
	}
	return reusableTarget{t.URL.Scheme + "://" + t.URL.Host, host, t.Port}
}
func (a *workspace) currentTarget() reusableTarget {
	switch a.page {
	case 0:
		return safeTarget(a.target)
	case 3:
		if h, e := probe.Host(a.tools.host); e == nil {
			if a.tools.mode == 1 {
				return safeTarget(h)
			}
			return safeTarget(net.JoinHostPort(h, a.tools.port))
		}
	case 4:
		return safeTarget(a.tools.dnsHost)
	case 5, 6, 7:
		return safeTarget(a.advanced.form(a.page).target)
	case 11:
		return safeTarget(a.network.routeHost)
	}
	return reusableTarget{}
}
func (a *workspace) openCommands() {
	a.commands = commandState{open: true, target: a.currentTarget()}
}

func (a *workspace) commandMatches(q string) []int {
	q = strings.ToLower(strings.TrimSpace(q))
	words := strings.Fields(q)
	var primary, secondary []int
	for _, group := range navigation {
		for _, id := range group.pages {
			p := pages[id]
			name := strings.ToLower(p.label + " " + p.title + " " + zh[p.label] + " " + zh[p.title])
			topics := p.topics + " " + strings.ToLower(group.title) + " " + zh[group.title]
			for _, section := range sectionCommands {
				if section.page == id {
					topics += " " + section.words
				}
			}
			match, byName := true, true
			for _, word := range words {
				if strings.Contains(name, word) {
					continue
				}
				byName = false
				if !strings.Contains(topics, word) {
					match = false
					break
				}
			}
			if match && byName {
				primary = append(primary, id)
			} else if match {
				secondary = append(secondary, id)
			}
		}
	}
	return append(primary, secondary...)
}
func reuseSupported(page int) bool {
	return page == 0 || page == 3 || page == 4 || page == 5 || page == 6 || page == 11
}
func (a *workspace) canReuse(page int) bool {
	s := &a.commands
	return s.reuse && page != a.page && s.target.host != "" && reuseSupported(page) && !a.anyBusy() && !a.closing && !(page == 4 && net.ParseIP(s.target.host) != nil)
}
func (a *workspace) chooseCommand(page int) {
	if page < 0 || page >= len(pages) {
		return
	}
	s := &a.commands
	if a.canReuse(page) {
		a.setDirectTarget(s.target, page, a.prefs.Deadline)
	}
	section := a.commandSection(page, s.query)
	*s = commandState{}
	a.navigate(page)
	a.openSection(section)
}
func (a *workspace) commandView(c *ui.Context) {
	s := &a.commands
	if !s.open {
		*s = commandState{}
		return
	}
	ui.Modal(c.Key("command-modal"), &s.open, func() {
		t := c.Theme()
		ui.Column(c).Width(455).MaxWidthPercent(95).Gap(10).Children(func() {
			ui.Row(c).AlignItems(ui.Center).Children(func() {
				ui.Text(c, a.tr("Quick navigation")).FontSize(18).Bold()
				ui.Spacer(c)
				if ui.Button(c, a.tr("Close")).Clicked() {
					s.open = false
				}
			})
			input := ui.SearchField(c.Key("command-search"), &s.query).Label(a.tr("Search tools")).Placeholder(a.tr("Search tools and actions")).MaxLength(120).AutoFocus()
			ids := a.commandMatches(s.query)
			reveal := input.Changed() || s.cursor >= len(ids)
			if reveal {
				s.cursor = 0
			}
			if len(ids) > 0 {
				switch {
				case input.Shortcut(0, ui.KeyDown):
					s.cursor = (s.cursor + 1) % len(ids)
					reveal = true
				case input.Shortcut(0, ui.KeyUp):
					s.cursor = (s.cursor + len(ids) - 1) % len(ids)
					reveal = true
				}
			}
			if s.target.host != "" {
				ui.Checkbox(c.Key("reuse-target"), &s.reuse, a.tr("Reuse current target (origin only)")).Disabled(a.anyBusy())
				if s.reuse {
					ui.Text(c, s.target.origin).FontSize(11).TextColor(t.TextMuted).SingleLine()
				}
			}
			if input.Submitted() && len(ids) > 0 {
				a.chooseCommand(ids[s.cursor])
				return
			}
			ui.Row(c).Gap(8).Children(func() {
				ui.Textf(c, a.tr("%d matches"), len(ids)).FontSize(11).TextColor(t.TextMuted)
				ui.Spacer(c)
				ui.Text(c, a.tr("↑ ↓ Select   Enter Open")).FontSize(11).TextColor(t.TextMuted)
			})
			ui.Scroll(c.Key("command-results")).Height(float32(min(230, max(38, len(ids)*34)))).Gap(4).Children(func() {
				if len(ids) == 0 {
					ui.Text(c, a.tr("No matching tools")).TextColor(t.TextMuted)
				}
				for index, id := range ids {
					p := pages[id]
					label := a.tr("Open") + " · " + a.tr(p.title)
					if section := a.commandSection(id, s.query); section != "" {
						label = a.tr("Open") + " · " + a.tr(section)
					}
					if a.canReuse(id) {
						label = a.tr("Reuse target") + " · " + a.tr(p.title)
					}
					build := ui.Button
					if index == s.cursor {
						build = ui.PrimaryButton
					}
					item := build(c.Key("command-"+p.label), label).Justify(ui.Start).Tooltip(a.tr(p.description))
					if index == s.cursor {
						input.ActiveDescendant(item)
						if reveal {
							item.ScrollIntoView()
						}
					}
					if item.Clicked() {
						a.chooseCommand(id)
						return
					}
				}
			})
			ui.Text(c, a.tr("Navigation only. Reused targets never start a request.")).FontSize(11).TextColor(t.TextMuted)
		})
	})
}
