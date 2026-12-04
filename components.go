package main

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"time"
)

var microMotion = ui.Animation{Spring: ui.SpringOptions{Duration: 210 * time.Millisecond, Bounce: 0}}

func (a *workspace) detailPanel(c *ui.Context, key string, fn func()) {
	t := c.Theme()
	panel := ui.Column(c.Key(key)).Padding(12).Gap(7).Radius(cardRadius).Border(1, t.Border).Background(t.Background)
	// Do not animate outgoing interactive copies; native focus remains authoritative.
	if !c.Preferences().ReduceMotion {
		panel.Transition(ui.ElementTransition{Animation: &microMotion, Enter: &ui.Motion{Y: 4}, Position: true, ExitDuration: -1})
	}
	panel.Children(fn)
}
func (a *workspace) copyText(c *ui.Context, value string) {
	// MyGo's clipboard API does not return an OS-level success receipt.
	mygo.Clipboard.WriteText(value)
	c.Toast(a.tr("Copy requested"))
}
func (a *workspace) statusText(c *ui.Context, state string) ui.Element {
	t := c.Theme()
	return ui.Text(c, a.tr(state)).FontSize(11).Bold().TextColor(statusColor(t, state))
}
