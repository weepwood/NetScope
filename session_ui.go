package main

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"netscope/internal/journal"
	"netscope/internal/session"
)

const sessionPage = 16

type sessionEvent struct {
	kind   string
	count  int
	result *session.Session
	err    error
}
type sessionState struct {
	tab                                int
	archive                            sessionArchive
	streamView                         int
	target, proxy, user, password      string
	family                             int
	longTCP, route, stream, authorized bool
	skipTCP, nativeRoute, http3        bool
	tcpCount                           int
	confirmed                          session.Config
	busy, canceling                    bool
	cancel                             context.CancelFunc
	events                             chan sessionEvent
	progress                           string
	count                              int
	current                            *session.Session
	failedSave                         *session.Session
	discard                            *session.Session
	memoryOnly, edited, saving         bool
	scroll                             ui.ScrollState
	jumpToEvidence                     bool
	notice                             string
	stage, observation, metric, index  int
	window                             chartWindow
}

func (s *sessionState) config() session.Config {
	return session.Config{Target: strings.TrimSpace(s.target), Family: []string{"Auto", "IPv4", "IPv6"}[selectedIndex(s.family, 3)], Proxy: strings.TrimSpace(s.proxy), Username: s.user, Password: s.password, LongTCP: s.longTCP, Route: s.route, Stream: s.stream, SkipTCP: s.skipTCP, NativeRoute: s.route && s.nativeRoute, HTTP3: s.http3, TCPCount: []int{0, 5, 20, 30}[selectedIndex(s.tcpCount, 4)]}
}
func (s *sessionState) revoke() {
	s.authorized = false
	s.confirmed = session.Config{}
	s.user, s.password = "", ""
}

func (s *sessionState) saveFailed() bool {
	return s.current != nil && s.current == s.failedSave
}

func (s *sessionState) unsaved() bool {
	return s.current != nil && (s.memoryOnly || s.saveFailed())
}

func (s *sessionState) forgetCurrent() {
	s.current, s.failedSave, s.discard = nil, nil, nil
	s.memoryOnly, s.edited, s.jumpToEvidence = false, false, false
	s.saving = false
	s.notice, s.scroll.Y = "", 0
	if s.archive.detail == nil {
		s.resetReport()
	}
}

func (a *workspace) closeCurrentSession() {
	s := &a.sessions
	if a.page != sessionPage || s.tab != 0 || s.current == nil || a.anyBusy() || a.closing {
		return
	}
	s.revoke()
	if s.unsaved() {
		s.discard = s.current
		return
	}
	s.forgetCurrent()
}

func (a *workspace) startSession() {
	s := &a.sessions
	if a.anyBusy() || a.closing || s.saveFailed() || s.discard != nil {
		return
	}
	cfg := s.config()
	if !s.authorized || s.confirmed != cfg {
		s.notice = "Confirm the current session plan"
		return
	}
	if cfg.NativeRoute && !nativeRouteAvailable {
		s.notice = "Native ICMP routes are unavailable on Windows."
		s.revoke()
		return
	}
	if e := session.Validate(cfg); e != nil {
		s.notice = e.Error()
		s.revoke()
		return
	}
	s.revoke()
	s.forgetCurrent()
	s.progress = "Connection"
	s.count = 0
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	s.busy = true
	s.canceling = false
	ch := make(chan sessionEvent, 64)
	s.events = ch
	go func() {
		defer cancel()
		r, e := session.Run(ctx, cfg, func(k string, n int) { ch <- sessionEvent{kind: k, count: n} })
		ch <- sessionEvent{result: &r, err: e}
	}()
}
func (s *sessionState) stop() {
	if s.busy && !s.canceling {
		s.canceling = true
		s.cancel()
	}
}
func (a *workspace) collectSession() {
	s := &a.sessions
	if !s.busy {
		return
	}
	for {
		select {
		case e := <-s.events:
			if e.result == nil {
				s.progress = e.kind
				s.count = e.count
				continue
			}
			s.busy = false
			s.canceling = false
			s.cancel = nil
			s.events = nil
			a.receipt(sessionPage, taskResult(e.err, e.result.State))
			if e.err != nil {
				s.notice = e.err.Error()
				return
			}
			s.current = e.result
			s.failedSave = nil
			s.memoryOnly, s.edited = true, false
			if a.library.store != nil && !a.library.historyDisabled {
				a.queueSessionSave()
			} else {
				s.notice = "Session kept in memory only"
			}
			return
		default:
			return
		}
	}
}
func (a *workspace) canRetrySessionSave() bool {
	s := &a.sessions
	return s.saveFailed() && !a.library.historyDisabled && a.library.store != nil && s.discard == nil
}

func (a *workspace) retrySessionSave() {
	if a.page != sessionPage || a.sessions.tab != 0 || a.anyBusy() || a.closing || !a.canRetrySessionSave() {
		return
	}
	a.queueSessionSave()
}

func (a *workspace) queueSessionSave() {
	s := &a.sessions
	current := s.current
	result := *current
	s.saving = true
	s.notice = "Saving session…"
	s.failedSave = nil
	job := journalJob{kind: "save session", write: true, run: func(ctx context.Context, store *journal.Store) (any, error) {
		return store.SaveSessionWithResult(ctx, result)
	}}
	job.apply = func(value any, err error) {
		if err == nil {
			s.archive.discard()
			if a.library.problem == "Session not saved" {
				a.library.problem = ""
			}
		}
		if s.current != current {
			return
		}
		s.saving = false
		switch {
		case err != nil:
			s.notice = "Session not saved"
			if !a.library.historyDisabled {
				s.failedSave = current
			}
			if a.library.problem == "" {
				a.library.problem = "Session not saved"
			}
			a.receipt(sessionPage, "Session not saved")
		case !value.(bool):
			s.notice = "Outside archive limits. The report is available in memory only."
			a.receipt(sessionPage, "Session not saved")
		default:
			s.notice = "Session saved"
			s.memoryOnly = false
		}
	}
	if err := a.library.db.submitOrError(job); err != nil {
		job.apply(nil, err)
	}
}

func (s *sessionState) resetReport() {
	s.stage, s.observation, s.index, s.metric, s.streamView = 0, 0, 0, 0, 0
	s.window.reset()
}

func (a *workspace) sessionView(c *ui.Context) {
	s := &a.sessions
	t := c.Theme()
	locked := a.anyBusy() || a.closing
	ui.Row(c).Padding(12, pageInset).Gap(8).Wrap().BorderWidth(0, 0, 1, 0).BorderColor(t.Border).Children(func() {
		if ui.Segmented(c.Key("session-tab"), &s.tab, a.tr("Current session"), a.tr("Saved sessions")).Label(a.tr("Session view")).Disabled(s.busy).Changed() {
			s.revoke()
			s.discard, s.jumpToEvidence = nil, false
			s.archive.discard()
			s.resetReport()
		}
		if s.tab == 0 && s.current != nil {
			ui.Spacer(c)
			if s.scroll.Y > 100 {
				if ui.Button(c, a.tr("Back to plan")).Clicked() {
					s.scroll.Y = 0
				}
			} else if ui.Button(c, a.tr("View evidence")).Clicked() {
				s.jumpToEvidence = true
			}
		}
		if s.tab == 1 {
			ui.Spacer(c)
			if s.archive.detail != nil {
				if ui.Button(c, a.tr("Back to list")).Clicked() {
					s.archive.detail = nil
					s.resetReport()
				}
			} else if ui.Button(c, a.tr("Refresh")).Disabled(s.archive.loading || a.storageBusy() || a.library.store == nil).Clicked() {
				s.archive.discard()
			}
		}
	})
	if s.tab == 1 {
		a.sessionArchiveView(c)
		return
	}
	if s.authorized && s.confirmed != s.config() {
		s.authorized = false
		s.confirmed = session.Config{}
	}
	if s.saveFailed() {
		ui.Row(c.Key("session-retry")).Gap(8).Padding(8, pageInset).AlignItems(ui.Center).Background(t.Surface).Children(func() {
			ui.Text(c, a.tr("Save failed. Retry or discard this report before starting another session.")).FontSize(12).TextColor(t.Warning).Grow(1).MinWidth(0)
			if ui.Button(c, a.tr("Retry save")).Disabled(locked || !a.canRetrySessionSave()).Clicked() {
				a.retrySessionSave()
			}
			if ui.Button(c, a.tr("Discard…")).Disabled(locked).Clicked() {
				a.closeCurrentSession()
			}
		})
	}
	before := s.config()
	ui.Scroll(c.Key("session-scroll")).TrackScroll(&s.scroll).Grow(1).Padding(pageInset).Gap(sectionGap).Children(func() {
		ui.Column(c).Padding(14).Gap(9).Border(1, t.Border).Radius(cardRadius).Background(t.Surface).Children(func() {
			ui.Text(c, a.tr("Diagnostic plan")).FontSize(16).Bold()
			ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Text(c, a.tr("TARGET")).FontSize(11).Width(112).TextColor(t.TextMuted)
				ui.TextInput(c.Key("session-target"), &s.target).Label(a.tr("Target URL")).Placeholder("https://host/path").MaxLength(4096).Grow(1).MinWidth(0).Disabled(locked)
			})
			ui.Row(c).Gap(8).Wrap().Children(func() {
				ui.Text(c, a.tr("Address family")).FontSize(11)
				ui.Segmented(c.Key("session-family"), &s.family, a.tr("Auto"), "IPv4", "IPv6").Label(a.tr("Address family")).Disabled(locked)
				ui.Checkbox(c.Key("session-skip-tcp"), &s.skipTCP, a.tr("Skip TCP samples")).Disabled(locked)
				if !s.skipTCP {
					ui.Segmented(c.Key("session-tcp-count"), &s.tcpCount, a.tr("Default"), "5", "20", "30").Label(a.tr("TCP samples")).Disabled(locked)
				}
				if !s.longTCP && s.tcpCount == 0 && !s.skipTCP {
					ui.Text(c, a.tr("Default: 10 samples")).FontSize(11).TextColor(t.TextMuted)
				}
			})
			ui.Row(c).Gap(8).Wrap().Children(func() {
				ui.Checkbox(c.Key("session-route"), &s.route, a.tr("Repeated route (3 rounds)")).Disabled(locked)
				if s.route {
					ui.Checkbox(c.Key("session-native"), &s.nativeRoute, a.tr("Native ICMP route")).Disabled(locked || !nativeRouteAvailable)
				}
				ui.Checkbox(c.Key("session-stream"), &s.stream, a.tr("SSE observation")).Disabled(locked || s.http3)
				if ui.Checkbox(c.Key("session-http3"), &s.http3, a.tr("HTTP/3 only (QUIC)")).Disabled(locked).Changed() && s.http3 {
					s.stream = false
					s.proxy = ""
					s.revoke()
				}
			})
			if s.route && !nativeRouteAvailable {
				ui.Text(c, a.tr("Native ICMP routes are unavailable on Windows.")).FontSize(11).TextColor(t.TextMuted)
			}
			if !s.http3 {
				ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
					ui.Text(c, a.tr("PROXY (optional)")).FontSize(11).Width(112).TextColor(t.TextMuted)
					if ui.TextInput(c.Key("session-proxy"), &s.proxy).Label(a.tr("Optional proxy")).Placeholder("http://localhost:8080").MaxLength(512).Grow(1).MinWidth(0).Disabled(locked).Changed() {
						s.revoke()
					}
				})
			} else {
				ui.Text(c, a.tr("HTTP/3 needs HTTPS. Proxy and SSE are unavailable for this plan.")).FontSize(11).TextColor(t.TextMuted)
			}
			if s.proxy != "" {
				ui.Row(c).Gap(8).Children(func() {
					ui.TextInput(c.Key("session-user"), &s.user).Label(a.tr("Username")).Placeholder(a.tr("Username")).Grow(1).MaxLength(255).Disabled(locked)
					ui.TextInput(c.Key("session-password"), &s.password).Label(a.tr("Password")).Placeholder(a.tr("Password")).Password().Grow(1).MaxLength(255).Disabled(locked)
				})
			}
			cfg := s.config()
			if before != cfg {
				s.authorized, s.confirmed = false, session.Config{}
				s.edited = s.current != nil
				if !s.saveFailed() {
					s.notice = ""
				}
			}
			ui.Text(c, a.tr("Sequential: connection → optional TCP → optional route → optional HTTP/SSE/HTTP3. Up to 180 s; protocol uses system address selection.")).FontSize(11).TextColor(t.TextMuted)
			ui.Text(c, a.tr("Only authorized targets. No redirect, upload, query or payload retention. Routes: 10 hops × 3; protocol: 1 MiB per route.")).FontSize(11).TextColor(t.TextMuted)
			if s.unsaved() && !s.saving && !s.saveFailed() {
				ui.Text(c, a.tr("Starting another session replaces the report in memory.")).FontSize(12).TextColor(t.Warning)
			}
			ui.Row(c).Gap(8).Wrap().Children(func() {
				if !s.busy {
					if ui.Checkbox(c.Key("session-confirm"), &s.authorized, a.tr("I authorize this exact session plan")).Disabled(locked || s.saveFailed()).Changed() {
						if s.authorized {
							s.confirmed = cfg
						} else {
							s.confirmed = session.Config{}
						}
					}
				}
				ui.Spacer(c)
				if s.busy {
					if ui.Button(c, a.tr("Cancel session")).Disabled(s.canceling).Clicked() {
						s.stop()
					}
				} else if ui.PrimaryButton(c, a.tr("Run session")).Disabled(locked || s.saveFailed() || !s.authorized || s.confirmed != cfg).Clicked() {
					a.startSession()
				}
			})
			if s.busy {
				ui.Textf(c, a.tr("Running: %s · %d observations"), a.tr(s.progress), s.count).FontSize(12).TextColor(t.Accent)
			}
			if s.notice != "" && !(s.notice == "Session not saved" && s.saveFailed()) {
				ui.Text(c, a.tr(s.notice)).FontSize(11).TextColor(t.TextMuted)
			}
		})
		if s.current != nil {
			a.sessionReport(c, *s.current)
		}
	})
	if s.discard != nil {
		a.discardSessionDialog(c)
	}
}

func (a *workspace) discardSessionDialog(c *ui.Context) {
	s := &a.sessions
	open := true
	ui.Modal(c.Key("discard-current-session"), &open, func() {
		ui.Column(c).Width(412).MaxWidthPercent(95).Gap(12).Children(func() {
			ui.Text(c, a.tr("Discard unsaved report?")).FontSize(17).Bold()
			ui.Text(c, a.tr("This copy is only in memory. Discarding it cannot be undone. Saved sessions and the current plan will stay.")).FontSize(13)
			ui.Row(c).Gap(8).Children(func() {
				ui.Spacer(c)
				if ui.Button(c, a.tr("Keep report")).Clicked() {
					open = false
				}
				if ui.Button(c, a.tr("Discard report")).TextColor(c.Theme().Danger).Disabled(a.anyBusy() || a.closing || s.current != s.discard).Clicked() {
					if s.saveFailed() && a.library.problem == "Session not saved" {
						a.library.problem = ""
					}
					s.forgetCurrent()
					open = false
				}
			})
		})
	})
	if !open || s.current != s.discard {
		s.discard = nil
	}
}

func (a *workspace) sessionReport(c *ui.Context, r session.Session) {
	s := &a.sessions
	t := c.Theme()
	panel := ui.Column(c.Key("session-report")).Padding(12).Gap(8).Border(1, t.Border).Radius(cardRadius).Background(t.Surface)
	if s.tab == 0 && s.jumpToEvidence {
		panel.ScrollIntoView(ui.ScrollIntoViewOptions{Block: ui.ScrollStart})
		s.jumpToEvidence = false
	}
	panel.Children(func() {
		if s.tab == 0 && s.edited {
			ui.Text(c, a.tr(earlierReport)).FontSize(12).Bold().TextColor(t.Warning)
		}
		ui.Row(c).Gap(8).Wrap().Children(func() {
			ui.Text(c, a.tr("Session evidence")).FontSize(16).Bold().Grow(1)
			a.statusText(c, r.State)
			if ui.Button(c, a.tr("Copy report")).Clicked() {
				a.copyText(c, r.Text())
			}
			if ui.Button(c, a.tr("Reuse saved plan")).Disabled(a.anyBusy() || a.closing).Clicked() {
				a.reuseSessionPlan(r.Plan)
			}
			if s.tab == 0 && !s.saveFailed() && ui.Button(c, a.tr("Close report")).Disabled(a.anyBusy() || a.closing).Clicked() {
				a.closeCurrentSession()
			}
		})
		ui.Text(c, r.Plan.Origin+" · "+r.Plan.Family+" · "+ms(r.Duration)).FontSize(12).Bold()
		ui.Text(c, r.ID+" · "+r.Started.Local().Format("2006-01-02 15:04:05")).FontSize(10).TextColor(t.TextMuted)
		if r.Plan.NativeRoute {
			ui.Text(c, a.tr("Native ICMP route")).FontSize(11).TextColor(t.TextMuted)
		}
		if r.Plan.HTTP3 {
			ui.Text(c, a.tr("HTTP/3 only (QUIC)")).FontSize(11).TextColor(t.TextMuted)
		}
		if r.Plan.ProxyOrigin != "" {
			ui.Text(c, r.Plan.ProxyOrigin).FontSize(11).TextColor(t.TextMuted)
		}
		total := max(r.Duration, time.Microsecond)
		for i, v := range r.Stages {
			ui.Row(c.Key(fmt.Sprintf("stage-%d", i))).Gap(8).Children(func() {
				ui.Text(c, a.tr(v.Kind)).FontSize(11).Width(112)
				ui.Box(c).Grow(1).MinWidth(30).Height(14).Draw(func(p *ui.Painter, rect ui.Rect) {
					p.Fill(rect, t.Border, 3)
					x := rect.X + float32(float64(v.Offset)/float64(total))*rect.W
					w := float32(float64(v.Duration)/float64(total)) * rect.W
					if v.State != "Skipped" && w > 0 {
						p.Fill(ui.Rect{X: x, Y: rect.Y + 2, W: min(max(2, w), max(0, rect.X+rect.W-x)), H: 10}, statusColor(t, v.State), 2)
					}
				})
				ui.Text(c, a.tr(v.State)).Width(66).FontSize(11)
				if ui.Button(c, fmt.Sprintf(a.tr("Stage %d"), i+1)).Clicked() {
					s.stage = i
					s.index = 0
					s.observation = 0
					s.metric = 0
					s.window.reset()
				}
			})
		}
		ui.Text(c, a.tr("Timeline uses a common session clock; very short stages use a minimum visible mark.")).FontSize(10).TextColor(t.TextMuted)
		ui.Text(c, a.tr("Evidence findings")).FontSize(15).Bold()
		findings := session.Findings(r)
		if len(findings) == 0 {
			ui.Text(c, a.tr("No configured evidence rule matched; this is not proof of a healthy network.")).FontSize(11).TextColor(t.TextMuted)
		}
		for i, v := range findings {
			ui.Column(c.Key(fmt.Sprintf("finding-%d", i))).Gap(3).Padding(8).Background(t.Background).Radius(6).Children(func() {
				ui.Text(c, a.tr(v.Code)).Bold().FontSize(12)
				ui.Text(c, a.tr(v.Detail)).FontSize(11).TextColor(t.TextMuted)
			})
		}
		ui.Text(c, a.tr("Complete means the plan completed, not that the network is healthy.")).FontSize(11).TextColor(t.TextMuted)
		ui.Text(c, a.tr("Observations are sequential and do not establish a root cause.")).FontSize(11).TextColor(t.TextMuted)
	})
	if len(r.Stages) == 0 {
		return
	}
	s.stage = selectedIndex(s.stage, len(r.Stages))
	st := r.Stages[s.stage]
	ui.Column(c.Key("selected-stage")).Padding(12).Gap(8).Border(1, t.Border).Radius(cardRadius).Background(t.Surface).Children(func() {
		ui.Text(c, a.tr(st.Kind)+" · "+a.tr(st.State)).FontSize(16).Bold()
		ui.Text(c, "+"+ms(st.Offset)+" · "+ms(st.Duration)).FontSize(11).TextColor(t.TextMuted)
		if st.Peer != "" {
			ui.Text(c, a.tr("Observed peer")+" · "+st.Peer).FontSize(12)
		}
		for _, v := range st.Steps {
			ui.Row(c.Key(v.Name)).Gap(8).Children(func() {
				ui.Text(c, a.tr(v.Name)).Grow(1).FontSize(12)
				a.statusText(c, v.State)
				if v.State != "Skipped" {
					ui.Text(c, ms(v.Duration)).FontSize(11)
				}
			})
		}
		if st.HTTPStatus > 0 {
			ui.Text(c, fmt.Sprintf("HTTP %d", st.HTTPStatus)).FontSize(12).Bold()
		}
		if len(st.TCP) > 0 {
			a.sessionTCP(c, st)
		}
		if len(st.Rounds) > 0 {
			a.sessionRoutes(c, st)
		}
		if len(st.Observations) > 0 {
			a.sessionProtocol(c, st)
		}
	})
}
func (a *workspace) sessionTCP(c *ui.Context, st session.Stage) {
	t := c.Theme()
	s := &a.sessions
	ok, failed, excluded := 0, 0, 0
	var maxRTT time.Duration
	for _, v := range st.TCP {
		switch v.State {
		case "OK":
			ok++
			maxRTT = max(maxRTT, v.RTT)
		case "Failed", "Timeout":
			failed++
		default:
			excluded++
		}
	}
	ui.Textf(c, a.tr("%d successful · %d failed · %d excluded"), ok, failed, excluded).FontSize(13).Bold()
	ui.Text(c, a.tr("TCP handshake outcomes, not packet loss. Each point is one completed attempt.")).FontSize(11).TextColor(t.TextMuted)
	a.chartWindowControls(c, "session-tcp-range", &s.window)
	var visible []session.TCPPoint
	var xs []float64
	for _, v := range st.TCP {
		if x, yes := s.window.project(float64(v.At) / float64(max(st.Duration, time.Microsecond))); yes {
			visible = append(visible, v)
			xs = append(xs, x)
		}
	}
	top := niceTop(float64(maxRTT)/float64(time.Millisecond), 1)
	chart := ui.Box(c.Key("session-tcp-chart")).Height(130)
	if i, yes := chartPointer(chart, 58, 8, xs); yes {
		s.index = i
	}
	s.index = selectedIndex(s.index, len(visible))
	selected := s.index
	chart.Draw(func(p *ui.Painter, r ui.Rect) {
		x, y, w, h := r.X+58, r.Y+9, r.W-66, r.H-25
		if w <= 0 || h <= 0 {
			return
		}
		for i := 0; i < 3; i++ {
			yy := y + h*float32(i)/2
			p.Line(x, yy, x+w, yy, 1, t.Border)
			p.Text(r.X, yy-5, fmt.Sprintf("%.1f ms", top*float64(2-i)/2), 10, t.TextMuted)
		}
		for i, v := range visible {
			xx := x + w*float32(xs[i])
			yy := y + h + 5
			color := statusColor(t, v.State)
			if v.HasRTT {
				yy = y + h*(1-float32(float64(v.RTT)/float64(time.Millisecond)/top))
			}
			if i == selected {
				p.Line(xx, y, xx, y+h+6, 1, t.TextMuted)
			}
			p.FillPath((&ui.Path{}).Circle(xx, yy, 3.5), color)
		}
	})
	lo, hi := s.window.bounds()
	ui.Row(c).Children(func() {
		ui.Text(c, ms(time.Duration(float64(st.Duration)*lo))).FontSize(10).TextColor(t.TextMuted)
		ui.Spacer(c)
		ui.Text(c, ms(time.Duration(float64(st.Duration)*hi))).FontSize(10).TextColor(t.TextMuted)
	})
	if len(visible) == 0 {
		ui.Text(c, a.tr("No samples in this range")).FontSize(11)
		return
	}
	a.chartStepper(c, "session-tcp-step", &s.index, len(visible))
	v := visible[s.index]
	latency := "—"
	if v.HasRTT {
		latency = ms(v.RTT)
	}
	ui.Textf(c, "#%d · +%s · %s · %s · %s", v.Index, ms(v.At), v.Address, a.tr(v.State), latency).FontSize(12)
}
func (a *workspace) sessionRoutes(c *ui.Context, st session.Stage) {
	t := c.Theme()
	ui.Text(c, a.tr("Round / hop observations")).FontSize(13).Bold()
	ui.Text(c, a.tr("Dash = unobserved; star = unanswered; ! = unreachable marker. Not forwarding loss.")).FontSize(11).TextColor(t.TextMuted)
	ui.Box(c.Key("route-matrix")).Height(float32(25 + len(st.Rounds)*27)).Draw(func(p *ui.Painter, r ui.Rect) {
		w := (r.W - 36) / 10
		if w < 1 {
			return
		}
		for i := 0; i < 10; i++ {
			p.Text(r.X+36+float32(i)*w+4, r.Y+2, fmt.Sprint(i+1), 10, t.TextMuted)
		}
		for i, rr := range st.Rounds {
			y := r.Y + 23 + float32(i)*27
			p.Text(r.X+4, y+4, fmt.Sprintf("#%d", rr.Number), 10, t.TextMuted)
			for ttl := 1; ttl <= 10; ttl++ {
				x := r.X + 36 + float32(ttl-1)*w
				label := "—"
				color := t.Border
				for _, h := range rr.Hops {
					if h.TTL == ttl {
						if h.Unanswered {
							label = "*"
							color = t.Warning.Alpha(.22)
						} else {
							label = "✓"
							color = t.Success.Alpha(.20)
						}
						if h.Unreachable {
							label = "!"
							color = t.Danger.Alpha(.20)
						}
						break
					}
				}
				p.Fill(ui.Rect{X: x + 1, Y: y, W: max(1, w-2), H: 22}, color, 3)
				p.Text(x+4, y+4, label, 11, t.Text)
			}
		}
	})

	for _, r := range st.Rounds {
		ui.Column(c.Key(fmt.Sprintf("round-%d", r.Number))).Gap(5).Children(func() {
			ui.Textf(c, a.tr("Round %d · %s · +%s"), r.Number, a.tr(r.State), ms(r.At)).FontSize(12).Bold()
			for _, h := range r.Hops {
				v := "*"
				if h.RTTMS != nil {
					v = fmt.Sprintf("%.2f ms", *h.RTTMS)
					if h.Unreachable {
						v += " !"
					}
				}
				ui.Row(c.Key(fmt.Sprint(h.TTL))).Gap(6).Children(func() {
					ui.Textf(c, "%02d", h.TTL).Width(26).FontSize(11)
					ui.Text(c, strings.Join(h.Addresses, ", ")).Grow(1).MinWidth(0).FontSize(11)
					ui.Text(c, v).FontSize(11)
				})
			}
		})
	}
}
func (a *workspace) sessionProtocol(c *ui.Context, st session.Stage) {
	s := &a.sessions
	t := c.Theme()
	for i, v := range st.Observations {
		ui.Row(c.Key(fmt.Sprintf("observation-%d", i))).Gap(8).Children(func() {
			ui.Text(c, a.tr(v.Route)+" · "+a.tr(v.State)).Grow(1).FontSize(12).Bold()
			ui.Text(c, "HTTP "+httpStatusText(v.HTTPStatus)).FontSize(11)
			if ui.Button(c, fmt.Sprintf(a.tr("Inspect %d"), i+1)).Clicked() {
				s.observation = i
				s.index = 0
				s.window.reset()
			}
		})
	}
	s.observation = selectedIndex(s.observation, len(st.Observations))
	v := st.Observations[s.observation]
	ui.Text(c, a.tr(v.Route)+" · "+v.Remote+" · "+v.HTTPVersion).FontSize(12).Bold()
	if v.HasHeaders {
		ui.Text(c, a.tr("Response headers")+" · "+ms(v.Headers)).FontSize(11)
	}
	if v.CONNECT > 0 {
		ui.Text(c, fmt.Sprintf("CONNECT HTTP %d", v.CONNECT)).FontSize(11)
	}
	ui.Textf(c, a.tr("%d reads · %d bytes · %d complete events"), v.Reads, v.Bytes, len(v.Events)).FontSize(12)
	if v.Reads > 1 {
		ui.Text(c, a.tr("Maximum read gap")+" · "+ms(v.MaxReadGap)).FontSize(11)
	}
	if len(st.Observations) == 2 {
		aa, bb := st.Observations[0], st.Observations[1]
		if aa.HasHeaders && bb.HasHeaders {
			ui.Textf(c, a.tr("Observed headers B − A: %+.2f ms"), float64(bb.Headers-aa.Headers)/float64(time.Millisecond)).FontSize(12).Bold()
		}
		ui.Text(c, a.tr("Direct and proxy observations are sequential; stage peers may differ.")).FontSize(11).TextColor(t.TextMuted)
	}
	for i, sp := range v.Spans {
		ui.Row(c.Key(fmt.Sprintf("session-span-%d", i))).Gap(7).Children(func() {
			ui.Text(c, a.tr(sp.Name)).Grow(1).FontSize(11)
			a.statusText(c, sp.State)
			ui.Text(c, ms(sp.End-sp.Start)).FontSize(11)
		})
	}

	data := v.ReadSamples
	if len(v.Events) > 0 {
		if ui.Segmented(c.Key("session-stream-view"), &s.streamView, a.tr("Application body reads"), a.tr("Event cadence")).Label(a.tr("Chart metric")).Changed() {
			s.index = 0
			s.window.reset()
		}
	} else {
		s.streamView = 0
	}
	if len(v.Events) > 0 && s.streamView == 1 {
		data = v.Events
		ui.Text(c, a.tr("Event cadence")).FontSize(12).Bold()
	} else {
		ui.Text(c, a.tr("Application body reads")).FontSize(12).Bold()
	}
	var points []timelineSample
	for i, x := range data {
		p := timelineSample{at: x.At, bytes: x.Bytes, index: int64(i + 1)}
		if i > 0 {
			p.hasGap = true
			p.gap = x.At - data[i-1].At
		}
		points = append(points, p)
	}
	if len(points) > 0 {
		a.timelineChart(c, "session-protocol-timeline", points, v.Total, &s.window, &s.index, &s.metric)
	}
	ui.Text(c, a.tr("Client observations only; read samples are bounded to the first 64.")).FontSize(11).TextColor(t.TextMuted)
}

// Archived plans are templates, not executable requests or authorizations.
// A stored origin deliberately lacks the original path and credentials.
func (a *workspace) reuseSessionPlan(p session.Plan) {
	if a.anyBusy() || a.closing {
		return
	}
	s := &a.sessions
	s.revoke()
	s.tab = 0
	s.scroll.Y = 0
	s.edited, s.jumpToEvidence = s.current != nil, false
	s.archive.discard()
	s.resetReport()
	s.target = p.Origin
	s.proxy = p.ProxyOrigin
	s.family = 0
	if p.Family == "IPv4" {
		s.family = 1
	} else if p.Family == "IPv6" {
		s.family = 2
	}
	s.longTCP = p.LongTCP
	s.skipTCP = p.SkipTCP
	s.route = p.Route
	s.nativeRoute = p.NativeRoute
	s.stream = p.Stream
	s.http3 = p.HTTP3
	s.tcpCount = 0
	switch p.TCPCount {
	case 5:
		s.tcpCount = 1
	case 20:
		s.tcpCount = 2
	case 30:
		s.tcpCount = 3
	case 10:
		s.longTCP = false
	}
	s.notice = "Plan copied from archive; review target path and credentials, then authorize again."
	if p.NativeRoute && !nativeRouteAvailable {
		// Do not substitute another route method in an archived plan.
		s.route, s.nativeRoute = false, false
		s.notice = "Plan copied without the unsupported native route. Review and authorize again."
	}
}
