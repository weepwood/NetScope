package main

import (
	"context"
	"fmt"
	"math"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"netscope/internal/journal"
	"netscope/internal/network"
	"netscope/internal/networklab"
)

const nativeRouteAvailable = runtime.GOOS != "windows"

type networkEvent struct {
	round    *network.RouteRound
	route    *network.RouteReport
	transfer *network.TransferReport
	point    *network.Point
	label    string
	ip       *network.IPReport
	lab      *networklab.QUICLabReport
	done     bool
	err      error
}
type networkState struct {
	busy, canceling                     bool
	page                                int
	cancel                              context.CancelFunc
	events                              chan networkEvent
	routeHost                           string
	routeFamily, routeHops, routeRounds int
	rounds                              []network.RouteRound
	routeDetail                         int
	nativeRoute                         bool
	route                               *network.RouteReport
	target, proxy                       string
	mode, family, size, seconds         int
	compare, authorized                 bool
	authorizedConfig                    network.TransferConfig
	transfers                           []network.TransferReport
	points                              map[string][]network.Point
	labels                              []string
	speedRoute, speedIndex              int
	speedWindow                         chartWindow
	ipEndpoint                          string
	ip                                  *network.IPReport
	localAddressView
	ipEdited                               bool
	message                                [3]string
	labLoss, labDelay, labJitter           int
	labReport                              *networklab.QUICLabReport
	labRunning                             bool
	labMessage                             string
	routeEdited, transferEdited, labEdited bool
	lastLab, revealLab                     bool
}

func (s *networkState) running(page int) bool {
	return s.busy && s.page == page && !s.labRunning
}

func (s *networkState) routeInputsChanged() {
	s.routeEdited = s.route != nil || len(s.rounds) > 0
	s.message[0] = ""
}

func (s *networkState) clearTransfers() {
	s.transfers, s.points, s.labels = nil, nil, nil
	s.speedRoute, s.speedIndex = 0, 0
	s.speedWindow.reset()
	s.transferEdited, s.message[1] = false, ""
}

func (s *networkState) clearLab() {
	s.labReport, s.labEdited, s.labMessage = nil, false, ""
	s.lastLab, s.revealLab = false, false
}

func (s *networkState) revokeTransfer() {
	s.authorized = false
	s.authorizedConfig = network.TransferConfig{}
}

func (s *networkState) config() network.TransferConfig {
	return network.TransferConfig{Mode: []string{"Download", "Upload", "Stability"}[s.mode], Target: s.target, Proxy: s.proxy, Family: []string{"Auto", "IPv4", "IPv6", "Compare"}[s.family], Compare: s.compare, Limit: int64([]int{1, 4, 16}[s.size]) * network.MiB, Seconds: []int{5, 15, 30}[s.seconds]}
}
func (s *networkState) begin(page int) (context.Context, context.CancelFunc, chan networkEvent) {
	ctx, cancel := context.WithCancel(context.Background())
	s.busy = true
	s.canceling = false
	s.page = page
	s.cancel = cancel
	if page == 12 {
		s.lastLab = s.labRunning
	}
	if s.labRunning {
		s.labMessage, s.labEdited = "", false
	} else {
		s.message[page-11] = ""
	}
	s.events = make(chan networkEvent, 160)
	return ctx, cancel, s.events
}
func (s *networkState) stop() {
	if s.busy && !s.canceling {
		s.canceling = true
		s.cancel()
	}
}
func (s *networkState) start(page int) {
	if s.busy {
		return
	}
	switch page {
	case 11:
		cfg := network.RouteConfig{Host: s.routeHost, Family: []string{"Auto", "IPv4", "IPv6"}[s.routeFamily], MaxHops: []int{10, 15, 20}[s.routeHops], Rounds: []int{1, 3, 5, 10}[s.routeRounds]}
		validate := network.ValidateRoute
		if s.routeRounds == 3 {
			cfg.MaxHops = 10
			validate = network.ValidateRouteSeries
		}
		if s.nativeRoute {
			if !nativeRouteAvailable {
				s.message[0] = "Native raw-socket route tracing is disabled on Windows; use system tracert."
				return
			}
			validate = network.ValidateNativeRoute
		}
		if e := validate(cfg); e != nil {
			s.message[0] = e.Error()
			return
		}
		s.route = nil
		s.rounds = nil
		s.routeEdited = false
		s.routeDetail = 0
		ctx, cancel, ch := s.begin(page)
		native := s.nativeRoute
		go func() {
			defer cancel()
			trace := network.Trace
			if cfg.Rounds == 10 {
				trace = network.TraceSeries
			}
			if native {
				trace = network.NativeTrace
			}
			r := trace(ctx, cfg, func(v network.RouteRound) { ch <- networkEvent{round: &v} })
			ch <- networkEvent{route: &r}
			ch <- networkEvent{done: true}
		}()
	case 12:
		cfg := s.config()
		if e := network.ValidateTransfer(cfg); e != nil {
			s.message[1] = e.Error()
			return
		}
		if !s.authorized || s.authorizedConfig != cfg {
			s.message[1] = "Confirm that the endpoint permits this transfer"
			return
		}
		s.revokeTransfer()
		s.clearTransfers()
		s.points = map[string][]network.Point{}
		ctx, cancel, ch := s.begin(page)
		go func() {
			defer cancel()
			e := network.Transfer(ctx, cfg, func(label string, p network.Point) { ch <- networkEvent{point: &p, label: label} }, func(r network.TransferReport) { ch <- networkEvent{transfer: &r} })
			ch <- networkEvent{done: true, err: e}
		}()
	case 13:
		if e := network.ValidateIP(s.ipEndpoint); e != nil {
			s.message[2] = e.Error()
			return
		}
		target := s.ipEndpoint
		s.ip, s.ipEdited = nil, false
		ctx, cancel, ch := s.begin(page)
		go func() {
			defer cancel()
			r := network.InspectIP(ctx, target)
			ch <- networkEvent{ip: &r}
			ch <- networkEvent{done: true}
		}()
	}
}
func (a *workspace) startFaultLab() {
	s := &a.network
	if s.busy || a.closing {
		return
	}
	loss := []float64{0, 1, 3, 5}[selectedIndex(s.labLoss, 4)]
	delay := []time.Duration{0, 10, 30, 60}[selectedIndex(s.labDelay, 4)] * time.Millisecond
	jitter := []time.Duration{0, 5, 15, 30}[selectedIndex(s.labJitter, 4)] * time.Millisecond
	cfg := networklab.FaultConfig{LossPercent: loss, Delay: delay, Jitter: jitter, Seed: 20261204, MaxPackets: networklab.DefaultMaxPackets, MaxBytes: networklab.DefaultMaxBytes, QueueDepth: networklab.DefaultQueueDepth}
	s.labReport = nil
	s.labRunning = true
	ctx, cancel, ch := s.begin(12)
	go func() {
		defer cancel()
		r, e := networklab.RunQUIC(ctx, cfg, 5*time.Second)
		ch <- networkEvent{lab: &r}
		ch <- networkEvent{done: true, err: e}
	}()
}
func (a *workspace) collectNetwork() {
	s := &a.network
	if !s.busy {
		return
	}
	for {
		select {
		case e := <-s.events:
			if e.round != nil {
				s.rounds = append(s.rounds, *e.round)
			}
			if e.route != nil {
				s.route = e.route
				a.library.recordRoute(*e.route)
			}
			if e.transfer != nil {
				s.transfers = append(s.transfers, *e.transfer)
				a.library.recordTransfer(*e.transfer)
			}
			if e.point != nil {
				if _, ok := s.points[e.label]; !ok {
					s.labels = append(s.labels, e.label)
				}
				s.points[e.label] = append(s.points[e.label], *e.point)
			}
			if e.ip != nil {
				s.ip = e.ip
				a.library.save([]journal.Record{{At: time.Now(), Kind: "IP Inspector", Target: e.ip.Provider, Route: "Direct", State: journal.State(e.ip.State), Note: "Provider observation; IP/ASN/organization not persisted"}})
			}
			if e.lab != nil {
				s.labReport = e.lab
				p := e.lab.Protocol
				state := p.State
				if p.HTTPVersion != "HTTP/3.0" {
					state = "Failed"
				}
				rtt := "—"
				sent, lost := uint64(0), uint64(0)
				if p.QUIC != nil {
					rtt = ms(p.QUIC.SmoothedRTT)
					sent = p.QUIC.PacketsSent
					lost = p.QUIC.PacketsLost
				}
				note := fmt.Sprintf("HTTP/3 %s · QUIC RTT %s · QUIC packets %d sent / %d declared lost · relay c2s %d/%d, s2c %d/%d · local only", p.HTTPVersion, rtt, sent, lost, e.lab.Relay.ClientToServer.Forwarded, e.lab.Relay.ClientToServer.Dropped, e.lab.Relay.ServerToClient.Forwarded, e.lab.Relay.ServerToClient.Dropped)
				if sent > 0 || e.lab.Relay.ClientToServer.Received > 0 {
					success := 0
					if state == "Complete" {
						success = 1
					}
					a.library.save([]journal.Record{{At: time.Now(), Kind: "Network Lab", Target: "127.0.0.1 (local fixture)", Route: "Loopback UDP relay", State: journal.State(state), LatencyMS: journal.MS(p.Total), Attempts: 1, Success: success, Note: note}})
				}
			}
			if e.done {
				outcome := taskResult(e.err, s.finalState())
				a.receipt(s.page, outcome)
				message := &s.message[s.page-11]
				if s.labRunning {
					message = &s.labMessage
				}
				s.labRunning = false
				s.busy = false
				s.canceling = false
				s.cancel = nil
				s.events = nil
				if outcome == "Task canceled" {
					*message = outcome
				} else if e.err != nil {
					*message = e.err.Error()
				} else if outcome != "Task finished" {
					*message = outcome
				} else {
					*message = "Observation finished"
				}
				return
			}
		default:
			return
		}
	}
}
func (l *libraryState) recordRoute(r network.RouteReport) {
	reached := 0
	for _, v := range r.Rounds {
		if v.State == "OK" {
			reached++
		}
	}
	l.save([]journal.Record{{At: time.Now(), Kind: "Route Trace", Target: r.Target, Route: r.Family, State: journal.State(r.State), LatencyMS: journal.MS(r.Duration), Attempts: len(r.Rounds), Success: reached, Note: fmt.Sprintf("%d rounds reached; %d observed TTLs; %s", reached, len(network.Aggregate(r.Rounds)), r.Detail)}})
}
func (l *libraryState) recordTransfer(r network.TransferReport) {
	n := 0
	if r.State == "OK" {
		n = 1
	}
	note := fmt.Sprintf("%d application bytes · %s · %s", r.Bytes, r.HTTPVersion, r.Detail)
	if r.Elapsed > 0 && r.Bytes > 0 {
		note += fmt.Sprintf(" · %.2f Mbps application rate", float64(r.Bytes)*8/1e6/r.Elapsed.Seconds())
	}
	if r.Mode == "Stability" && r.Reads > 1 {
		note += fmt.Sprintf(" · max read gap %s", ms(r.MaxGap))
	}
	l.save([]journal.Record{{At: time.Now(), Kind: r.Mode, Target: r.Target, Route: r.Route + " · " + r.Family, State: journal.State(r.State), HTTPStatus: r.Status, LatencyMS: journal.MS(r.Total), Attempts: 1, Success: n, Note: note}})
}
func (a *workspace) networkActions(c *ui.Context, page int, label string) {
	s := &a.network
	if s.running(page) {
		if ui.Button(c, a.tr("Cancel observation")).Disabled(s.canceling).Clicked() {
			s.stop()
		}
	} else if ui.PrimaryButton(c, a.tr(label)).Disabled(a.anyBusy() || (page == 12 && !s.authorized)).Clicked() {
		s.start(page)
	}
}
func (a *workspace) networkNotice(c *ui.Context, page int) {
	s := &a.network
	t := c.Theme()
	if s.running(page) {
		status := "Observing network…"
		if s.canceling {
			status = "Canceling…"
		}
		ui.Text(c, a.tr(status)).FontSize(12).TextColor(t.Accent)
	}
	if s.message[page-11] != "" {
		ui.Text(c, a.tr(s.message[page-11])).FontSize(12).TextColor(t.TextMuted)
	}
}
func (a *workspace) routeView(c *ui.Context) {
	s := &a.network
	t := c.Theme()
	locked := a.anyBusy()
	reader := &a.readers[11]
	host, native := s.routeHost, s.nativeRoute
	family, hops, rounds := s.routeFamily, s.routeHops, s.routeRounds
	ui.Scroll(c.Key("route-scroll")).TrackScroll(&reader.scroll).Grow(1).Padding(pageInset).Gap(sectionGap).Children(func() {
		ui.Column(c).Padding(14).Gap(10).Radius(9).Border(1, t.Border).Background(t.Surface).Children(func() {
			ui.Text(c, a.tr("ROUTE TARGET")).FontSize(11).Bold().TextColor(t.TextMuted)
			ui.Checkbox(c.Key("native-route"), &s.nativeRoute, a.tr("Native ICMP route")).Disabled(locked || !nativeRouteAvailable)
			ui.Row(c).Gap(8).Children(func() {
				ui.TextInput(c.Key("route-host"), &s.routeHost).Label(a.tr("Route target")).Placeholder(a.tr("Hostname or IP")).Grow(1).MaxLength(253).Disabled(locked)
				a.networkActions(c, 11, "Trace route")
			})
			ui.Row(c).Gap(10).Wrap().Children(func() {
				ui.Row(c).Gap(6).Shrink(0).Children(func() {
					ui.Text(c, a.tr("Family")).FontSize(11)
					ui.Segmented(c.Key("route-family"), &s.routeFamily, a.tr("Auto"), a.tr("IPv4"), a.tr("IPv6")).Disabled(locked)
				})
				ui.Row(c).Gap(6).Shrink(0).Children(func() {
					ui.Text(c, a.tr("Hops")).FontSize(11)
					ui.Segmented(c.Key("route-hops"), &s.routeHops, a.tr("10"), a.tr("15"), a.tr("20")).Disabled(locked || s.routeRounds == 3)
				})
				ui.Row(c).Gap(6).Shrink(0).Children(func() {
					ui.Text(c, a.tr("Rounds")).FontSize(11)
					ui.Segmented(c.Key("route-rounds"), &s.routeRounds, a.tr("1"), a.tr("3"), a.tr("5"), "10").Disabled(locked)
				})
			})
			if s.routeRounds == 3 {
				s.routeHops = 0
			}
			if !nativeRouteAvailable {
				ui.Text(c, a.tr("Windows uses tracert.exe: three probes per hop, 500 ms per-probe timeout, 60 s overall (120 s for 10-round mode). Slow routes may finish fewer rounds; native raw-socket tracing is disabled.")).FontSize(11).TextColor(t.TextMuted)
			} else if s.nativeRoute {
				ui.Text(c, a.tr("Native ICMP: up to 100 hop probes, 120 s overall; no privilege escalation.")).FontSize(11).TextColor(t.TextMuted)
			} else if s.routeRounds == 3 {
				s.routeHops = 0
				ui.Text(c, a.tr("Paced route: 10 rounds × 10 hops, 1 s between rounds, bounded system traceroute; not native MTR.")).FontSize(11).TextColor(t.TextMuted)
			} else {
				ui.Textf(c, a.tr("At most %d hop probes · bounded system traceroute · numeric addresses · no privilege escalation"), []int{10, 15, 20}[s.routeHops]*[]int{1, 3, 5}[s.routeRounds]).FontSize(11).TextColor(t.TextMuted)
			}
			if host != s.routeHost || native != s.nativeRoute || family != s.routeFamily || hops != s.routeHops || rounds != s.routeRounds {
				s.routeInputsChanged()
			}
			a.networkNotice(c, 11)
		})
		if s.route == nil && len(s.rounds) == 0 {
			if !s.running(11) && s.message[0] == "" {
				ui.Text(c, a.tr("No route observations yet.")).TextColor(t.TextMuted)
			}
			return
		}
		title := fmt.Sprintf(a.tr("Route observations · %d round(s)"), len(s.rounds))
		if a.resultHeading(c, 11, title, s.routeEdited, s.running(11), nil) {
			s.route, s.rounds, s.routeDetail = nil, nil, 0
			s.routeEdited, s.message[0] = false, ""
			return
		}
		if s.route != nil {
			r := s.route
			ui.Text(c, observationLine(r.Target, r.Address, a.tr(r.Family), a.tr(r.State))).FontSize(14).Bold()
			if r.Detail != "" {
				ui.Text(c, a.tr(r.Detail)).FontSize(12).TextColor(t.TextMuted)
			}
		}
		if len(s.rounds) == 0 {
			return
		}
		ui.Text(c, a.tr("Per-TTL response counts, not forwarding loss. Alternate addresses may represent different paths; no topology inference.")).FontSize(11).TextColor(t.TextMuted)
		hops := network.Aggregate(s.rounds)
		top := 1.0
		for _, h := range hops {
			if h.MeanMS != nil {
				top = math.Max(top, *h.MeanMS)
			}
		}
		ui.Column(c).Padding(12).Gap(8).Border(1, t.Border).Radius(cardRadius).Background(t.Surface).Children(func() {
			ui.Row(c).Gap(8).Children(func() {
				ui.Text(c, a.tr("TTL")).Width(32).FontSize(10).TextColor(t.TextMuted)
				ui.Text(c, a.tr("RESPONDERS")).Grow(1).FontSize(10).TextColor(t.TextMuted)
				ui.Text(c, a.tr("REPLIES")).Width(64).FontSize(10).TextColor(t.TextMuted)
				ui.Text(c, a.tr("MEAN RTT")).Width(86).FontSize(10).TextColor(t.TextMuted)
			})
			for _, h := range hops {
				ui.Row(c.Key(fmt.Sprintf("hop-%d", h.TTL))).Gap(8).Children(func() {
					ui.Textf(c, a.tr("%02d"), h.TTL).Width(32).Bold().FontSize(12)
					addr := strings.Join(h.Addresses, ", ")
					if addr == "" {
						addr = "No response"
					}
					ui.Text(c, a.tr(addr)).Grow(1).MinWidth(0).FontSize(12)
					ui.Textf(c, a.tr("%d/%d"), h.Replies, h.Observed).Width(64).FontSize(12)
					v := "—"
					if h.MeanMS != nil {
						v = fmt.Sprintf("%.2f ms", *h.MeanMS)
					}
					ui.Text(c, v).Width(86).FontSize(12).FontFeatures("tnum")
				})
				if h.MeanMS != nil {
					ratio := float32(*h.MeanMS / top)
					ui.Box(c).Height(5).Draw(func(p *ui.Painter, r ui.Rect) {
						p.Fill(r, t.Border, 2)
						p.Fill(ui.Rect{X: r.X, Y: r.Y, W: r.W * ratio, H: r.H}, t.Accent, 2)
					})
				}
				if h.MeanMS != nil && h.MinMS != nil && h.MaxMS != nil && h.LastMS != nil {
					ui.Textf(c, a.tr("Min %.2f · Max %.2f · Last %.2f ms · %d unanswered"), *h.MinMS, *h.MaxMS, *h.LastMS, h.Unanswered).FontSize(10).TextColor(t.TextMuted)
				}
				ui.Divider(c.Key(fmt.Sprintf("hop-divider-%d", h.TTL)))
			}
		})
		for _, round := range s.rounds {
			ui.Row(c.Key(fmt.Sprintf("round-summary-%d", round.Number))).Gap(8).Children(func() {
				ui.Textf(c, a.tr("Round %d · %s · %d observed hops"), round.Number, a.tr(round.State), len(round.Hops)).Grow(1).FontSize(11).TextColor(t.TextMuted)
				label := "Inspect"
				if s.routeDetail == round.Number {
					label = "Hide round"
				}
				if ui.Button(c, a.tr(label)).Clicked() {
					if s.routeDetail == round.Number {
						s.routeDetail = 0
					} else {
						s.routeDetail = round.Number
					}
				}
			})
			if s.routeDetail == round.Number {
				a.detailPanel(c, fmt.Sprintf("round-detail-%d", round.Number), func() {
					for _, h := range round.Hops {
						addr := strings.Join(h.Addresses, ", ")
						if addr == "" {
							addr = "No response"
						}
						rtt := "—"
						if len(h.Replies) > 0 {
							rtt = fmt.Sprintf("%.2f ms", h.Replies[0])
						}
						if h.Unreachable {
							rtt += " · unreachable marker"
						}
						ui.Textf(c, a.tr("%02d · %s · %s"), h.TTL, addr, rtt).FontSize(11)
					}
				})
			}
		}
	})
}
func (a *workspace) transferView(c *ui.Context) {
	s := &a.network
	t := c.Theme()
	locked := a.anyBusy()
	reader := &a.readers[12]
	before := s.config()
	ui.Scroll(c.Key("transfer-scroll")).TrackScroll(&reader.scroll).Grow(1).Padding(pageInset).Gap(sectionGap).Children(func() {
		ui.Column(c).Padding(14).Gap(10).Background(t.Surface).Border(1, t.Border).Radius(cardRadius).Children(func() {
			ui.Row(c).Gap(8).Wrap().AlignItems(ui.Center).Children(func() {
				ui.Segmented(c.Key("transfer-mode"), &s.mode, a.tr("Download"), a.tr("Upload"), a.tr("Stability")).Disabled(locked)
				ui.Spacer(c)
				if ui.Button(c, a.tr("Go to local lab")).Clicked() {
					s.revealLab = true
				}
			})
			ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Text(c, a.tr("TARGET")).Width(112).FontSize(11).TextColor(t.TextMuted)
				ui.TextInput(c.Key("transfer-target"), &s.target).Label(a.tr("Authorized endpoint")).Placeholder(a.tr("https://your-server/test")).MaxLength(2048).Grow(1).MinWidth(0).Disabled(locked)
			})
			ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
				label, title := a.tr("Optional proxy"), a.tr("PROXY (optional)")
				if s.compare {
					label, title = a.tr("Required proxy"), a.tr("PROXY (required)")
				}
				ui.Text(c, title).Width(112).FontSize(11).TextColor(t.TextMuted)
				ui.TextInput(c.Key("transfer-proxy"), &s.proxy).Label(label).Placeholder(a.tr("http:// or socks5:// host:port (no credentials)")).MaxLength(256).Grow(1).MinWidth(0).Disabled(locked)
			})
			ui.Row(c).Gap(10).Wrap().Children(func() {
				ui.Segmented(c.Key("transfer-family"), &s.family, a.tr("Auto"), a.tr("IPv4"), a.tr("IPv6"), a.tr("Compare")).Disabled(locked)
				ui.Checkbox(c.Key("transfer-compare"), &s.compare, a.tr("Direct + proxy")).Disabled(locked)
			})
			ui.Row(c).Gap(10).Wrap().Children(func() {
				ui.Row(c).Gap(6).Shrink(0).Children(func() {
					ui.Text(c, a.tr("Payload / route")).FontSize(11)
					ui.Segmented(c.Key("transfer-size"), &s.size, a.tr("1 MiB"), a.tr("4 MiB"), a.tr("16 MiB")).Disabled(locked)
				})
				ui.Row(c).Gap(6).Shrink(0).Children(func() {
					ui.Text(c, a.tr("Deadline")).FontSize(11)
					ui.Segmented(c.Key("transfer-time"), &s.seconds, a.tr("5 s"), a.tr("15 s"), a.tr("30 s")).Disabled(locked)
				})
			})
			cfg := s.config()
			if before != cfg {
				s.transferEdited = len(s.labels)+len(s.transfers) > 0
				s.message[1] = ""
			}
			if s.authorized && s.authorizedConfig != cfg {
				s.revokeTransfer()
			}
			budget := network.Budget(cfg)
			if budget > 0 {
				n := budget / cfg.Limit
				ui.Textf(c, a.tr("Budget: %d MiB application payload / %d s maximum across %d route(s), plus network overhead"), budget/network.MiB, n*int64(cfg.Seconds), n).FontSize(12).Bold()
			} else {
				ui.Text(c, a.tr("Enter a valid endpoint and compatible route selection to calculate the budget.")).FontSize(12).TextColor(t.TextMuted)
			}

			if cfg.Mode == "Upload" {
				ui.Text(c, a.tr("POST sends generated bytes. Use an endpoint designed to accept test uploads; a request may change server state.")).FontSize(11).TextColor(t.TextMuted)
			} else {
				ui.Text(c, a.tr("GET without redirects or automatic decompression. Stops at byte/deadline cap; wire traffic may exceed payload limit.")).FontSize(11).TextColor(t.TextMuted)
			}
			if cfg.Proxy != "" {
				ui.Text(c, a.tr("Selected IP family applies to the client-to-proxy hop, not proxy-to-origin.")).FontSize(11).TextColor(t.TextMuted)
			}
			ui.Row(c).Gap(8).Wrap().Children(func() {
				if ui.Checkbox(c.Key("transfer-authorized"), &s.authorized, a.tr("I authorize this endpoint and traffic budget")).Disabled(locked || budget == 0).Changed() {
					if s.authorized {
						s.authorizedConfig = cfg
					} else {
						s.revokeTransfer()
					}
				}
				ui.Spacer(c)
				a.networkActions(c, 12, "Start bounded test")
			})
			a.networkNotice(c, 12)
		})

		if len(s.labels)+len(s.transfers) > 0 && a.resultHeading(c, 12, a.tr("Transfer results"), s.transferEdited, s.running(12), nil) {
			s.clearTransfers()
		}
		if len(s.labels) > 0 {
			a.speedChart(c)
		}
		for i, r := range s.transfers {
			reader.mark(ui.Column(c.Key(fmt.Sprintf("transfer-%d", i)))).Padding(12).Gap(6).Border(1, t.Border).Radius(cardRadius).Background(t.Surface).Children(func() {
				ui.Textf(c, a.tr("%s · %s · %s"), a.tr(r.Mode), a.tr(r.Route), a.tr(r.Family)).FontSize(14).Bold()
				ui.Text(c, r.Target).FontSize(11).TextColor(t.TextMuted)
				status := ""
				if r.Status > 0 {
					status = fmt.Sprintf("HTTP %d", r.Status)
				}
				ui.Text(c, observationLine(a.tr(r.State), status, r.HTTPVersion)).FontSize(12)
				speed := "—"
				if r.Elapsed > 0 && r.Bytes > 0 {
					speed = fmt.Sprintf("%.2f Mbps", float64(r.Bytes)*8/1e6/r.Elapsed.Seconds())
				}
				ui.Row(c).Gap(12).Wrap().Children(func() {
					ui.Textf(c, a.tr("%d B"), r.Bytes).FontSize(16).Bold()
					ui.Text(c, speed).FontSize(16).Bold()
					ui.Textf(c, a.tr("Total %s"), ms(r.Total)).FontSize(12).TextColor(t.TextMuted)
				})
				ui.Text(c, a.tr(r.Detail)).FontSize(12).TextColor(t.TextMuted)
				if r.Peer != "" {
					ui.Text(c, a.tr("Transport peer: ")+r.Peer).FontSize(11).TextColor(t.TextMuted)
				}
				if r.Mode == "Stability" {
					first, gap := "—", "—"
					if r.Bytes > 0 {
						first = ms(r.FirstByte)
					}
					if r.Reads > 1 {
						gap = ms(r.MaxGap)
					}
					ui.Textf(c, a.tr("First body read %s · max read gap %s · final quiet interval %s"), first, gap, ms(r.TailGap)).FontSize(11)
				}
			})
		}
		if len(s.transfers)+len(s.labels) == 0 && !s.running(12) && s.message[1] == "" {
			ui.Text(c, a.tr("No transfer observations yet.")).TextColor(t.TextMuted)
		}
		a.localLabView(c)
	})
}

func (a *workspace) localLabView(c *ui.Context) {
	s := &a.network
	t, reader := c.Theme(), &a.readers[12]
	locked := a.anyBusy()
	loss, delay, jitter := s.labLoss, s.labDelay, s.labJitter
	lab := ui.Column(c.Key("local-lab")).Padding(14).Gap(9).Radius(cardRadius).Border(1, t.Border).Background(t.Surface)
	if s.revealLab {
		lab.ScrollIntoView(ui.ScrollIntoViewOptions{Block: ui.ScrollStart})
		s.revealLab = false
	}
	lab.Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, a.tr("Local QUIC fault lab")).FontSize(16).Bold()
			ui.Spacer(c)
			ui.Text(c, a.tr("LOOPBACK ONLY")).FontSize(10).Bold().TextColor(t.Success)
			if ui.Button(c, a.tr("Back to transfers")).Clicked() {
				reader.scroll.Y = 0
			}
		})
		ui.Text(c, a.tr("Starts a temporary HTTP/3 server and sends one request through a local UDP relay. No public endpoint, system route, firewall or proxy settings are touched.")).FontSize(11).TextColor(t.TextMuted)
		// A four-option time selector needs more than a third of the
		// available width at 800 px. Stack the controls before they overlap.
		width, _ := c.Size()
		compact := width < 1080
		var group ui.Element
		if compact {
			group = ui.Column(c.Key("lab-compact")).Gap(6)
		} else {
			group = ui.Row(c.Key("lab-options")).Gap(8)
		}
		group.Children(func() {
			choice := func(key, label string, selected *int, options ...string) {
				var box ui.Element
				if compact {
					box = ui.Row(c.Key(key + "-field")).AlignItems(ui.Center).Gap(8)
				} else {
					box = ui.Column(c.Key(key + "-field")).Grow(1).Gap(4)
				}
				box.Children(func() {
					title := ui.Text(c, label).FontSize(11).TextColor(t.TextMuted)
					if compact {
						title.Width(112)
					}
					ui.Segmented(c.Key(key), selected, options...).Label(label).Disabled(locked)
				})
			}
			choice("lab-loss", a.tr("Packet loss"), &s.labLoss, "0%", "1%", "3%", "5%")
			choice("lab-delay", a.tr("Added delay"), &s.labDelay, "0 ms", "10 ms", "30 ms", "60 ms")
			choice("lab-jitter", a.tr("Jitter"), &s.labJitter, "0 ms", "5 ms", "15 ms", "30 ms")
		})
		ui.Text(c, a.tr("Fixed seed · maximum 4,096 UDP packets · 8 MiB · 5 s request deadline · 20% loss ceiling. Packet reordering, TCP stream corruption and operating-system packet shaping are not simulated.")).FontSize(10).TextColor(t.TextMuted)
		if loss != s.labLoss || delay != s.labDelay || jitter != s.labJitter {
			s.labEdited, s.labMessage = s.labReport != nil, ""
		}
		ui.Row(c).Gap(8).Children(func() {
			ui.Spacer(c)
			if s.labRunning {
				if ui.Button(c, a.tr("Cancel observation")).Disabled(s.canceling).Clicked() {
					s.stop()
				}
			} else if ui.PrimaryButton(c, a.tr("Run local QUIC test")).Disabled(locked).Clicked() {
				a.startFaultLab()
			}
		})
		if s.labRunning {
			status := a.tr("Running isolated QUIC fault test…")
			if s.canceling {
				status = a.tr("Canceling…")
			}
			ui.Text(c, status).FontSize(11).TextColor(t.Accent)
		} else if s.labMessage != "" {
			ui.Text(c, a.tr(s.labMessage)).FontSize(12).TextColor(t.TextMuted)
		}
		if s.labReport != nil {
			r := s.labReport
			reader.mark(ui.Divider(c))
			if s.labEdited {
				ui.Text(c, a.tr(earlierReport)).FontSize(12).Bold().TextColor(t.Warning)
			}
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, a.tr(r.Protocol.State)).Bold()
				ui.Spacer(c)
				ui.Text(c, r.Protocol.HTTPVersion).FontSize(12).Bold()
				if !s.labRunning && ui.Button(c, a.tr("Close local report")).Clicked() {
					s.clearLab()
				}
			})
			ui.Row(c).Gap(8).Children(func() {
				metric := func(label, value string) {
					ui.Column(c).Grow(1).MinWidth(0).Padding(8).Gap(3).Background(t.Surface).Border(1, t.Border).Radius(7).Children(func() {
						ui.Text(c, a.tr(label)).FontSize(10).TextColor(t.TextMuted)
						ui.Text(c, value).FontSize(14).Bold().FontFeatures("tnum")
					})
				}
				q := r.Protocol.QUIC
				if q != nil {
					metric("Smoothed RTT", ms(q.SmoothedRTT))
					metric("QUIC packets lost", fmt.Sprint(q.PacketsLost))
					metric("QUIC packets sent", fmt.Sprint(q.PacketsSent))
				} else {
					metric("Smoothed RTT", "—")
					metric("QUIC packets lost", "—")
					metric("QUIC packets sent", "—")
				}
			})
			ui.Textf(c, a.tr("Client → server: %d forwarded · %d dropped · %d B"), r.Relay.ClientToServer.Forwarded, r.Relay.ClientToServer.Dropped, r.Relay.ClientToServer.BytesForwarded).FontSize(11)
			ui.Textf(c, a.tr("Server → client: %d forwarded · %d dropped · %d B"), r.Relay.ServerToClient.Forwarded, r.Relay.ServerToClient.Dropped, r.Relay.ServerToClient.BytesForwarded).FontSize(11)
			ui.Textf(c, a.tr("Applied: %.0f%% loss · %d ms delay · %d ms jitter · seed %d"), r.Fault.LossPercent, r.Fault.Delay.Milliseconds(), r.Fault.Jitter.Milliseconds(), r.Fault.Seed).FontSize(10).TextColor(t.TextMuted)
			ui.Text(c, a.tr("Relay counters include injected loss and queue/budget drops; QUIC loss counters are independent protocol observations.")).FontSize(10).TextColor(t.TextMuted)
		}
	})
}
func (a *workspace) speedChart(c *ui.Context) {
	s := &a.network
	if len(s.labels) == 0 {
		return
	}
	t := c.Theme()
	top, seconds := 0.0, 0.001
	for _, label := range s.labels {
		for _, p := range s.points[label] {
			top = math.Max(top, p.Mbps)
			seconds = math.Max(seconds, p.At.Seconds())
		}
	}
	top = niceTop(top, 0.001)
	a.readers[12].mark(ui.Column(c)).Padding(12).Gap(7).Background(t.Surface).Border(1, t.Border).Radius(cardRadius).Children(func() {
		ui.Text(c, a.tr("Application throughput")).FontSize(16).Bold()
		ui.Textf(c, a.tr("0–%s Mbps · %.2f s payload observation"), axisValue(top, top), seconds).FontSize(11).TextColor(t.TextMuted)
		a.chartWindowControls(c, "speed-window", &s.speedWindow)
		colors := []ui.Color{t.Accent, ui.Hex("#A282CF")}
		s.speedRoute = selectedIndex(s.speedRoute, len(s.labels))
		if len(s.labels) > 1 {
			options := append([]string(nil), s.labels...)
			label := options[s.speedRoute]
			if ui.Select(c.Key("speed-route"), &label, options).Label(a.tr("Inspect route")).Changed() {
				for i, v := range options {
					if v == label {
						s.speedRoute = i
						s.speedIndex = 0
						break
					}
				}
			}
		}
		selectedLabel := s.labels[s.speedRoute]
		// Inspect visible original points only. The y scale remains shared across routes.
		data := []network.Point{}
		xs := []float64{}
		for _, v := range s.points[selectedLabel] {
			if x, ok := s.speedWindow.project(v.At.Seconds() / seconds); ok {
				data = append(data, v)
				xs = append(xs, x)
			}
		}
		s.speedIndex = selectedIndex(s.speedIndex, len(data))

		for i, label := range s.labels {
			ui.Text(c, a.tr(label)).FontSize(11).TextColor(colors[i%2])
		}
		chart := ui.Box(c.Key("speed-chart")).Height(150)
		if i, ok := chartPointer(chart, 52, 8, xs); ok {
			s.speedIndex = i
		}
		chosen := s.speedIndex
		chart.Draw(func(p *ui.Painter, r ui.Rect) {
			x, y := r.X+52, r.Y+8
			w, h := r.W-60, r.H-16
			if w <= 0 || h <= 0 {
				return
			}
			for i := 0; i <= 4; i++ {
				yy := y + h*float32(i)/4
				p.Line(x, yy, x+w, yy, 1, t.Border)
				if i%2 == 0 {
					p.Text(r.X, yy-5, axisValue(top*float64(4-i)/4, top), 10, t.TextMuted)
				}
			}
			for i, label := range s.labels {
				color := colors[i%2]
				var px, py float32
				prev := false
				for _, v := range s.points[label] {
					projected, ok := s.speedWindow.project(v.At.Seconds() / seconds)
					if !ok {
						prev = false
						continue
					}
					xx := x + w*float32(projected)
					yy := y + h*(1-float32(v.Mbps/top))
					if prev {
						p.StrokePath((&ui.Path{}).MoveTo(px, py).LineTo(xx, yy), 1.5, color)
					}
					radius := float32(2.5)
					if label == selectedLabel && len(data) > 0 && v.At == data[chosen].At {
						p.Line(xx, y, xx, y+h, 1, t.TextMuted)
						radius = 4.5
					}
					p.FillPath((&ui.Path{}).Circle(xx, yy, radius), color)
					px, py = xx, yy
					prev = true
				}
			}
		})
		ui.Row(c).Children(func() {
			lo, hi := s.speedWindow.bounds()
			ui.Textf(c, "%.2f s", lo*seconds).FontSize(10).TextColor(t.TextMuted)
			ui.Spacer(c)
			ui.Textf(c, "%.2f s", hi*seconds).FontSize(10).TextColor(t.TextMuted)
		})
		if len(data) == 0 {
			ui.Text(c, a.tr("No samples in this range")).FontSize(11).TextColor(t.TextMuted)
		}
		a.chartStepper(c, "speed-stepper", &s.speedIndex, len(data))
		if len(data) > 0 {
			p := data[s.speedIndex]
			ui.Textf(c, a.tr("%.3f s · %.2f Mbps · %d cumulative bytes"), p.At.Seconds(), p.Mbps, p.Bytes).FontSize(12).Bold().FontFeatures("tnum")
		}
		ui.Text(c, a.tr("Upload rate measures bytes supplied to the HTTP transport, not TCP acknowledgment. Samples include read buffering and are not link speed.")).FontSize(11).TextColor(t.TextMuted)
	})
}
