package main

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"netscope/internal/probe"
)

func (s *toolState) holdConfig() (probe.HoldConfig, error) {
	port, e := strconv.Atoi(strings.TrimSpace(s.port))
	if e != nil {
		return probe.HoldConfig{}, fmt.Errorf("Enter a valid TCP port")
	}
	if s.family > 2 || s.family < 0 || s.holdSeconds < 0 || s.holdSeconds > 2 {
		return probe.HoldConfig{}, fmt.Errorf("Invalid hold configuration")
	}
	cfg := probe.HoldConfig{Host: s.host, Port: port, Family: []probe.Family{probe.Auto, probe.V4, probe.V6}[s.family], Duration: []time.Duration{30 * time.Second, 60 * time.Second, 120 * time.Second}[s.holdSeconds], Echo: s.holdEcho}
	return cfg, cfg.Validate()
}
func (s *toolState) revokeEcho() {
	s.holdEchoAuthorized = false
	s.holdEchoConfig = probe.HoldConfig{}
}

func (s *toolState) startHold() {
	cfg, e := s.holdConfig()
	if e != nil {
		s.message = e.Error()
		return
	}
	if cfg.Echo && (!s.holdEchoAuthorized || s.holdEchoConfig != cfg) {
		s.message = "Authorize the exact echo endpoint first"
		return
	}
	s.revokeEcho()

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
	panel := ui.Column(c).Padding(14).Gap(9).Radius(cardRadius).Border(1, t.Border).Background(t.Surface)
	if r != nil {
		a.readers[3].mark(panel)
	}
	panel.Children(func() {
		if r == nil {
			ui.Text(c, a.tr("TCP connection observation")).FontSize(16).Bold()
			ui.Text(c, a.tr("No connection observation yet")).FontSize(12).TextColor(t.TextMuted)
			return
		}
		a.statusText(c, r.State)
		ui.Text(c, a.tr(r.Outcome)).FontSize(14).Bold()
		if r.Echo {
			ui.Textf(c, a.tr("Echo: %d/%d matched · %d bytes sent"), r.EchoSuccess, r.EchoAttempts, r.SentBytes).FontSize(12).TextColor(t.TextMuted)
		}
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

func (s *toolState) canStartProbe() bool {
	if s.mode != 2 || !s.holdEcho {
		return true
	}
	cfg, e := s.holdConfig()
	return e == nil && s.holdEchoAuthorized && s.holdEchoConfig == cfg
}
