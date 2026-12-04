package main

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"netscope/internal/probe"
)

func (s *toolState) startHold() {
	port, e := strconv.Atoi(strings.TrimSpace(s.port))
	if e != nil {
		s.message = "Enter a valid TCP port"
		return
	}
	if s.family > 2 || s.family < 0 || s.holdSeconds < 0 || s.holdSeconds > 2 {
		s.message = "Invalid hold configuration"
		return
	}
	cfg := probe.HoldConfig{Host: s.host, Port: port, Family: []probe.Family{probe.Auto, probe.V4, probe.V6}[s.family], Duration: []time.Duration{30 * time.Second, 60 * time.Second, 120 * time.Second}[s.holdSeconds]}
	if e = cfg.Validate(); e != nil {
		s.message = e.Error()
		return
	}
	s.hold = nil
	s.samples = nil
	ctx, cancel, ch := s.begin(3)
	go func() {
		defer cancel()
		r := probe.HoldTCP(ctx, cfg)
		ch <- toolEvent{hold: &r}
		ch <- toolEvent{finished: true}
	}()
}
func (a *workspace) holdView(c *ui.Context) {
	t := c.Theme()
	r := a.tools.hold
	ui.Column(c).Padding(14).Gap(9).Radius(cardRadius).Border(1, t.Border).Background(t.Surface).Children(func() {
		ui.Text(c, a.tr("TCP connection observation")).FontSize(16).Bold()
		if r == nil {
			ui.Text(c, a.tr("No connection observation yet")).FontSize(12).TextColor(t.TextMuted)
			return
		}
		a.statusText(c, r.State)
		ui.Text(c, a.tr(r.Outcome)).FontSize(14).Bold()
		if r.Address != "" {
			ui.Text(c, r.Address+" · "+string(r.Family)).FontSize(12).TextColor(t.TextMuted)
		}
		ui.Row(c).Gap(12).Wrap().Children(func() {
			for _, v := range []struct{ label, value string }{{"TCP connect", func() string {
				if r.Connected {
					return ms(r.Connect)
				}
				return "—"
			}()}, {"Observation window", fmt.Sprintf("%.2f s", r.Observed.Seconds())}, {"Bytes", fmt.Sprintf("%d B", r.Bytes)}} {
				ui.Column(c.Key(v.label)).Grow(1).MinWidth(100).Gap(4).Children(func() {
					ui.Text(c, a.tr(v.label)).FontSize(11).TextColor(t.TextMuted)
					ui.Text(c, v.value).FontSize(17).Bold()
				})
			}
		})
		ui.Text(c, a.tr("Peer closure can be normal for an application. An observation deadline is not a guarantee of ongoing connectivity.")).FontSize(11).TextColor(t.TextMuted)
	})
}
