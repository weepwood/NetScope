package main

import (
	"github.com/egoist/mygo/ui"
	"net"
	"netscope/internal/diagnostic"
	"netscope/internal/probe"
	"runtime"
	"strings"
)

type commandState struct {
	open   bool
	query  string
	reuse  bool
	target reusableTarget
}
type reusableTarget struct{ origin, host, port string }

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
	var ids []int
	for _, group := range navigation {
		for _, id := range group.pages {
			p := pages[id]
			text := strings.ToLower(p.label + " " + p.title + " " + a.tr(p.label) + " " + a.tr(p.title) + " " + zh[p.label] + " " + zh[p.title] + " " + group.title)
			match := true
			for _, word := range strings.Fields(q) {
				if !strings.Contains(text, word) {
					match = false
					break
				}
			}
			if match {
				ids = append(ids, id)
			}
		}
	}
	return ids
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
		t := s.target
		switch page {
		case 0:
			a.target = t.origin
		case 3:
			a.tools.host = t.host
			a.tools.port = t.port
		case 4:
			if net.ParseIP(t.host) == nil {
				a.tools.dnsHost = t.host
			}
		case 5:
			a.advanced.form(page).target = t.origin
		case 6:
			a.advanced.form(page).target = net.JoinHostPort(t.host, t.port)
		case 11:
			a.network.routeHost = t.host
		}
	}
	a.navigate(page)
	*s = commandState{}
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
			input := ui.SearchField(c.Key("command-search"), &s.query).Label(a.tr("Search tools")).Placeholder(a.tr("Search tools")).AutoFocus()
			ids := a.commandMatches(s.query)
			if s.target.host != "" {
				ui.Checkbox(c.Key("reuse-target"), &s.reuse, a.tr("Reuse current target (origin only)")).Disabled(a.anyBusy())
				if s.reuse {
					ui.Text(c, s.target.origin).FontSize(11).TextColor(t.TextMuted).SingleLine()
				}
			}
			if input.Submitted() && len(ids) == 1 {
				a.chooseCommand(ids[0])
			}
			ui.Scroll(c.Key("command-results")).Height(float32(min(230, max(38, len(ids)*34)))).Gap(4).Children(func() {
				if len(ids) == 0 {
					ui.Text(c, a.tr("No matching tools")).TextColor(t.TextMuted)
				}
				for _, id := range ids {
					p := pages[id]
					label := a.tr("Open") + " · " + a.tr(p.title)
					if a.canReuse(id) {
						label = a.tr("Reuse target") + " · " + a.tr(p.title)
					}
					if ui.Button(c.Key("command-"+p.label), label).Justify(ui.Start).Tooltip(a.tr(p.description)).Clicked() {
						a.chooseCommand(id)
					}
				}
			})
			ui.Text(c, a.tr("Navigation only. Reused targets never start a request.")).FontSize(11).TextColor(t.TextMuted)
		})
	})
}
