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
	local                               []network.Address
	localLoaded                         bool
	message                             [3]string
	labLoss, labDelay, labJitter        int
	labReport                           *networklab.QUICLabReport
	labRunning                          bool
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
	s.message[page-11] = ""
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
		s.transfers = nil
		s.points = map[string][]network.Point{}
		s.labels = nil
		s.speedRoute = 0
		s.speedIndex = 0
		s.speedWindow.reset()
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
		s.ip = nil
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
				s.labRunning = false
				s.busy = false
				s.canceling = false
				s.cancel = nil
				s.events = nil
				if outcome == "Task canceled" {
					s.message[s.page-11] = outcome
				} else if e.err != nil {
					s.message[s.page-11] = e.err.Error()
				} else if outcome != "Task finished" {
					s.message[s.page-11] = outcome
				} else {
					s.message[s.page-11] = "Observation finished"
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
	if s.busy && s.page == page {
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
	if s.busy && s.page == page {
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
			a.networkNotice(c, 11)
		})
		if s.route != nil {
			r := s.route
			reader.mark(ui.Textf(c, a.tr("%s · %s · %s · %s"), r.Target, r.Address, a.tr(r.Family), a.tr(r.State))).FontSize(14).Bold()
			ui.Text(c, a.tr(r.Detail)).FontSize(12).TextColor(t.TextMuted)
		}
		if len(s.rounds) == 0 {
			ui.Text(c, a.tr("No route observations yet.")).TextColor(t.TextMuted)
			return
		}
		reader.mark(ui.Textf(c, a.tr("Route observations · %d round(s)"), len(s.rounds))).FontSize(16).Bold()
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
	ui.Scroll(c.Key("transfer-scroll")).TrackScroll(&reader.scroll).Grow(1).Padding(pageInset).Gap(sectionGap).Children(func() {
		ui.Column(c).Padding(14).Gap(10).Background(t.Surface).Border(1, t.Border).Radius(cardRadius).Children(func() {
			ui.Segmented(c.Key("transfer-mode"), &s.mode, a.tr("Download"), a.tr("Upload"), a.tr("Stability")).Disabled(locked)
			ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Text(c, a.tr("Authorized endpoint")).Width(108).FontSize(11).TextColor(t.TextMuted)
				ui.TextInput(c.Key("transfer-target"), &s.target).Label(a.tr("Authorized endpoint")).Placeholder(a.tr("https://your-server/test")).MaxLength(2048).Grow(1).MinWidth(0).Disabled(locked)
			})
			ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Text(c, a.tr("Optional proxy")).Width(108).FontSize(11).TextColor(t.TextMuted)
				ui.TextInput(c.Key("transfer-proxy"), &s.proxy).Label(a.tr("Optional proxy")).Placeholder(a.tr("http:// or socks5:// host:port (no credentials)")).MaxLength(256).Grow(1).MinWidth(0).Disabled(locked)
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

		if len(s.labels) > 0 {
			a.speedChart(c)
		}
		for i, r := range s.transfers {
			reader.mark(ui.Column(c.Key(fmt.Sprintf("transfer-%d", i)))).Padding(12).Gap(6).Border(1, t.Border).Radius(cardRadius).Background(t.Surface).Children(func() {
				ui.Textf(c, a.tr("%s · %s · %s"), a.tr(r.Mode), a.tr(r.Route), a.tr(r.Family)).FontSize(14).Bold()
				ui.Text(c, r.Target).FontSize(11).TextColor(t.TextMuted)
				ui.Textf(c, a.tr("%s · HTTP %d · %s"), a.tr(r.State), r.Status, r.HTTPVersion).FontSize(12)
				speed := "—"
				if r.Elapsed > 0 && r.Bytes > 0 {
					speed = fmt.Sprintf("%.2f Mbps", float64(r.Bytes)*8/1e6/r.Elapsed.Seconds())
				}
				ui.Row(c).Gap(12).Wrap().Children(func() {
					ui.Textf(c, a.tr("%d B"), r.Bytes).FontSize(16).Bold()
					ui.Text(c, speed).FontSize(16).Bold()
					ui.Text(c, ms(r.Total)+" total").FontSize(12).TextColor(t.TextMuted)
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
		if len(s.transfers) == 0 && !s.busy {
			ui.Text(c, a.tr("No transfer observations yet.")).TextColor(t.TextMuted)
		}
		ui.Column(c).Padding(14).Gap(9).Radius(cardRadius).Border(1, t.Border).Background(t.Surface).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, a.tr("Local QUIC fault lab")).FontSize(16).Bold()
				ui.Spacer(c)
				ui.Text(c, a.tr("LOOPBACK ONLY")).FontSize(10).Bold().TextColor(t.Success)
			})
			ui.Text(c, a.tr("Starts a temporary HTTP/3 server and sends one request through a local UDP relay. No public endpoint, system route, firewall or proxy settings are touched.")).FontSize(11).TextColor(t.TextMuted)
			ui.Row(c).Gap(8).Wrap().Children(func() {
				ui.Column(c).Grow(1).MinWidth(130).Gap(4).Children(func() {
					ui.Text(c, a.tr("Packet loss")).FontSize(11).TextColor(t.TextMuted)
					ui.Segmented(c.Key("lab-loss"), &s.labLoss, "0%", "1%", "3%", "5%").Disabled(locked)
				})
				ui.Column(c).Grow(1).MinWidth(130).Gap(4).Children(func() {
					ui.Text(c, a.tr("Added delay")).FontSize(11).TextColor(t.TextMuted)
					ui.Segmented(c.Key("lab-delay"), &s.labDelay, "0 ms", "10 ms", "30 ms", "60 ms").Disabled(locked)
				})
				ui.Column(c).Grow(1).MinWidth(130).Gap(4).Children(func() {
					ui.Text(c, a.tr("Jitter")).FontSize(11).TextColor(t.TextMuted)
					ui.Segmented(c.Key("lab-jitter"), &s.labJitter, "0 ms", "5 ms", "15 ms", "30 ms").Disabled(locked)
				})
			})
			ui.Text(c, a.tr("Fixed seed · maximum 4,096 UDP packets · 8 MiB · 5 s request deadline · 20% loss ceiling. Packet reordering, TCP stream corruption and operating-system packet shaping are not simulated.")).FontSize(10).TextColor(t.TextMuted)
			ui.Row(c).Gap(8).Children(func() {
				ui.Spacer(c)
				if s.busy && s.page == 12 {
					if ui.Button(c, a.tr("Cancel observation")).Disabled(s.canceling).Clicked() {
						s.stop()
					}
				} else if ui.PrimaryButton(c, a.tr("Run local QUIC test")).Disabled(locked).Clicked() {
					a.startFaultLab()
				}
			})
			if s.labReport != nil {
				r := s.labReport
				reader.mark(ui.Divider(c))
				ui.Row(c).Gap(8).Children(func() {
					ui.Text(c, a.tr(r.Protocol.State)).Bold()
					ui.Spacer(c)
					ui.Text(c, r.Protocol.HTTPVersion).FontSize(12).Bold()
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
			if s.busy && s.page == 12 && s.labRunning {
				ui.Text(c, a.tr("Running isolated QUIC fault test…")).FontSize(11).TextColor(t.Accent)
			}
		})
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
func (a *workspace) ipView(c *ui.Context) {
	s := &a.network
	t := c.Theme()
	reader := &a.readers[13]
	ui.Scroll(c.Key("ip-scroll")).TrackScroll(&reader.scroll).Grow(1).Padding(pageInset).Gap(sectionGap).Children(func() {
		ui.Row(c).Children(func() {
			ui.Text(c, a.tr("Local interfaces")).FontSize(16).Bold()
			ui.Spacer(c)
			if ui.Button(c, a.tr("Refresh local addresses")).Clicked() {
				var e error
				s.local, e = network.LocalAddresses()
				s.localLoaded = true
				if e != nil {
					s.message[2] = "Local interface enumeration failed"
				}
			}
		})
		if !s.localLoaded {
			ui.Text(c, a.tr("Inspect active local interfaces without network requests.")).FontSize(12).TextColor(t.TextMuted)
		}

		ui.Column(c).Padding(14).Gap(8).Border(1, t.Border).Background(t.Surface).Radius(9).Children(func() {
			ui.Text(c, a.tr("External IP / ASN provider")).FontSize(16).Bold()
			ui.TextInput(c.Key("ip-endpoint"), &s.ipEndpoint).Label(a.tr("IP information endpoint")).Placeholder(a.tr("https://your-ip-info-provider/path")).MaxLength(2048).Disabled(a.anyBusy())
			ui.Text(c, a.tr("Explicit request only. Prefer HTTPS. The provider sees your connection; response may be a plain IP or JSON with ip, asn and org.")).FontSize(11).TextColor(t.TextMuted)
			a.networkActions(c, 13, "Query provider")
			a.networkNotice(c, 13)
		})
		if s.ip != nil {
			v := s.ip
			reader.mark(ui.Text(c, a.tr(v.State)+" · "+v.Provider)).FontSize(12).Bold()
			ui.Text(c, "IP: "+v.IP).FontSize(16).Bold()
			ui.Textf(c, a.tr("ASN %s · Organization %s"), v.ASN, v.Organization).FontSize(12)
			ui.Text(c, a.tr(v.Detail)).FontSize(11).TextColor(t.TextMuted)
		}
		for i, v := range s.local {
			reader.mark(ui.Row(c.Key(fmt.Sprintf("local-%d", i)))).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, v.Interface).Width(85).Bold().FontSize(12)
				ui.Text(c, v.IP).Grow(1).MinWidth(0).FontSize(12).SingleLine().Tooltip(v.IP)
				ui.Text(c, v.Family).FontSize(11).TextColor(t.TextMuted)
				if ui.Button(c, a.tr("Copy")).Tooltip(a.tr("Copy address")).Clicked() {
					a.copyText(c, v.IP)
				}
			})
		}
	})
}
