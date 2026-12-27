package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"netscope/internal/probe"
)

type toolEvent struct {
	sample   *probe.Sample
	dns      *probe.DNSResult
	hold     *probe.HoldReport
	finished bool
	err      error
}
type toolState struct {
	onComplete                      func(*toolState, error)
	host, port, dnsHost, resolvers  string
	mode, family, count, recordType int
	dnsExplicitOnly                 bool
	dnsSEC, dnsRepeat               bool
	holdSeconds                     int
	holdEcho, holdEchoAuthorized    bool
	holdEchoConfig                  probe.HoldConfig
	hold                            *probe.HoldReport
	busy, canceling                 bool
	job                             int // 3 connectivity; 4 DNS
	cancel                          context.CancelFunc
	events                          chan toolEvent
	samples                         []probe.Sample
	selectedSample                  int
	records                         []probe.DNSResult
	config                          probe.Config
	query                           string
	message, dnsMessage             string
	probeEdited, dnsEdited          bool
}

func (s *toolState) begin(job int) (context.Context, context.CancelFunc, chan toolEvent) {
	ctx, cancel := context.WithCancel(context.Background())
	s.busy = true
	s.canceling = false
	s.cancel = cancel
	s.job = job
	if job == 4 {
		s.dnsMessage, s.dnsEdited = "", false
	} else {
		s.message, s.probeEdited = "", false
	}
	s.events = make(chan toolEvent, 128)
	return ctx, cancel, s.events
}
func (s *toolState) stop() {
	if s.busy && !s.canceling {
		s.canceling = true
		s.cancel()
	}
}
func (s *toolState) collect() string {
	if !s.busy {
		return ""
	}
	for {
		select {
		case e := <-s.events:
			if e.sample != nil {
				s.samples = append(s.samples, *e.sample)
			}
			if e.hold != nil {
				s.hold = e.hold
			}
			if e.dns != nil {
				s.records = append(s.records, *e.dns)
			}
			if e.finished {
				if s.onComplete != nil {
					s.onComplete(s, e.err)
				}
				s.busy = false
				s.canceling = false
				s.cancel = nil
				s.events = nil
				outcome := taskResult(e.err, s.finalState())
				message := &s.message
				if s.job == 4 {
					message = &s.dnsMessage
				}
				switch {
				case errors.Is(e.err, context.Canceled):
					*message = "Task canceled"
				case e.err != nil:
					*message = e.err.Error()
				case s.job == 3 && s.hold != nil && s.hold.State == "Canceled":
					*message = s.hold.Outcome
				case outcome != "Task finished":
					*message = outcome
				default:
					*message = "Run completed"
				}
				return outcome
			}
		default:
			return ""
		}
	}
}
func (s *toolState) startProbe() {
	if s.busy {
		return
	}
	s.job = 3
	if s.mode == 2 {
		s.startHold()
		return
	}
	port, e := strconv.Atoi(strings.TrimSpace(s.port))
	kind := []probe.Kind{probe.TCP, probe.ICMP}[s.mode]
	if e != nil && kind == probe.TCP {
		s.message = "Enter a valid TCP port"
		return
	}
	host, e := probe.Host(s.host)
	if e != nil {
		s.message = e.Error()
		return
	}
	cfg := probe.Config{Host: host, Port: port, Kind: kind, Family: []probe.Family{probe.Auto, probe.V4, probe.V6, probe.Both}[s.family], Count: []int{5, 10, 20}[s.count], Interval: 300 * time.Millisecond, Timeout: 2500 * time.Millisecond}
	if e = cfg.Validate(); e != nil {
		s.message = e.Error()
		return
	}
	s.samples = nil
	s.hold = nil
	s.selectedSample = 0
	s.config = cfg
	ctx, cancel, ch := s.begin(3)
	go func() {
		defer cancel()
		e := probe.Run(ctx, cfg, func(v probe.Sample) { ch <- toolEvent{sample: &v} })
		ch <- toolEvent{finished: true, err: e}
	}()
}
func (s *toolState) startDNS() {
	if s.busy {
		return
	}
	s.job = 4
	host, e := probe.Host(s.dnsHost)
	if e != nil {
		s.dnsMessage = e.Error()
		return
	}
	if net.ParseIP(host) != nil {
		s.dnsMessage = "DNS requires a hostname"
		return
	}
	servers := []string{}
	if !s.dnsExplicitOnly {
		servers = append(servers, "")
	}
	seen := map[string]bool{}
	if strings.TrimSpace(s.resolvers) != "" {
		for _, raw := range strings.Split(s.resolvers, ",") {
			server, e := probe.Resolver(raw)
			if e != nil || server == "" {
				s.dnsMessage = "Use up to two comma-separated DNS endpoints"
				return
			}
			if !seen[server] {
				seen[server] = true
				servers = append(servers, server)
			}
		}
	}
	if len(seen) > 2 {
		s.dnsMessage = "Use up to two additional resolvers"
		return
	}
	if len(servers) == 0 {
		s.dnsMessage = "Enter at least one explicit DNS endpoint"
		return
	}
	kinds := []string{"A", "AAAA", "CNAME"}
	if s.recordType > 0 {
		kinds = []string{kinds[s.recordType-1]}
	}
	repeat, sec := s.dnsRepeat, s.dnsSEC
	if repeat && (len(servers) != 1 || servers[0] == "" || len(kinds) != 1) {
		s.dnsMessage = "Cache observation requires one explicit resolver and one record type"
		return
	}
	if sec && len(seen) == 0 {
		s.dnsMessage = "DNSSEC evidence requires an explicit resolver"
		return
	}
	if sec && repeat {
		s.dnsMessage = "Run DNSSEC validation separately from cache observation"
		return
	}
	s.records = nil
	s.query = host
	ctx, cancel, ch := s.begin(4)
	go func() {
		defer cancel()
		rounds := 1
		if repeat {
			rounds = 3
		}
		for round := 1; round <= rounds; round++ {
			for _, kind := range kinds {
				for idx, server := range servers {
					if ctx.Err() != nil {
						ch <- toolEvent{finished: true, err: ctx.Err()}
						return
					}
					var r probe.DNSResult
					if sec && server != "" {
						r = probe.LookupDNSSEC(ctx, host, server, kind)
					} else {
						r = probe.Lookup(ctx, host, server, kind)
					}
					r.Round = round
					r.Endpoint = idx + 1
					ch <- toolEvent{dns: &r}
				}
			}
			if round < rounds {
				timer := time.NewTimer(2 * time.Second)
				select {
				case <-ctx.Done():
					timer.Stop()
					ch <- toolEvent{finished: true, err: ctx.Err()}
					return
				case <-timer.C:
				}
			}
		}
		ch <- toolEvent{finished: true, err: ctx.Err()}
	}()
}
func (a *workspace) connectivity(c *ui.Context) {
	s := &a.tools
	t := c.Theme()
	locked := a.anyBusy() || a.closing
	reader := &a.readers[3]
	ui.Scroll(c.Key("probe-scroll")).TrackScroll(&reader.scroll).Grow(1).Padding(22).Gap(16).Children(func() {
		host, port, mode, family := s.host, s.port, s.mode, s.family
		count, seconds, echo := s.count, s.holdSeconds, s.holdEcho
		submitted := false
		ui.Column(c).Background(t.Surface).Radius(10).Border(1, t.Border).Padding(14).Gap(10).Children(func() {
			ui.Row(c).Gap(10).Children(func() {
				if ui.Segmented(c.Key("kind"), &s.mode, a.tr("TCP Ping"), a.tr("ICMP Ping"), a.tr("TCP Hold")).Label(a.tr("Probe type")).Disabled(locked).Changed() {
					s.revokeEcho()
				}
				ui.Spacer(c)
				if s.mode != 2 {
					ui.Text(c, a.tr("Direct · 2.5 s deadline")).FontSize(11).TextColor(t.TextMuted)
				}
			})
			ui.Row(c).Gap(8).Children(func() {
				submit := ui.TextInput(c.Key("host"), &s.host).Label(a.tr("Probe host")).Placeholder(a.tr("Hostname or IP")).Grow(1).MaxLength(253).Disabled(locked).Submitted()
				if s.mode != 1 {
					ui.TextInput(c.Key("port"), &s.port).Label(a.tr("TCP port")).Placeholder(a.tr("443")).Width(70).MaxLength(5).Disabled(locked)
				}
				if s.busy && s.job == 3 {
					if ui.Button(c, a.tr("Cancel probe")).Disabled(s.canceling).Clicked() {
						s.stop()
					}
				} else if ui.PrimaryButton(c, a.tr("Start probe")).Disabled(locked || !s.canStartProbe()).Clicked() || submit && !locked && s.canStartProbe() {
					submitted = true
					s.startProbe()
				}
			})
			ui.Row(c).Gap(12).Wrap().Children(func() {
				ui.Row(c).Gap(8).Shrink(0).Children(func() {
					ui.Text(c, a.tr("Address family")).FontSize(11).TextColor(t.TextMuted)
					if s.mode == 2 {
						if s.family > 2 {
							s.family = 0
						}
						ui.Segmented(c.Key("hold-family"), &s.family, a.tr("Auto"), "IPv4", "IPv6").Label(a.tr("Probe family")).Disabled(locked)
					} else {
						ui.Segmented(c.Key("family"), &s.family, a.tr("Auto"), a.tr("IPv4"), a.tr("IPv6"), a.tr("Compare")).Label(a.tr("Probe family")).Disabled(locked)
					}
				})
				ui.Row(c).Gap(8).Shrink(0).Children(func() {
					if s.mode == 2 {
						ui.Text(c, a.tr("Observation window")).FontSize(11).TextColor(t.TextMuted)
						ui.Segmented(c.Key("hold-seconds"), &s.holdSeconds, "30 s", "60 s", "120 s").Label(a.tr("Observation window")).Disabled(locked)
					} else {
						ui.Text(c, a.tr("Samples / family")).FontSize(11).TextColor(t.TextMuted)
						ui.Segmented(c.Key("count"), &s.count, a.tr("5"), a.tr("10"), a.tr("20")).Label(a.tr("Sample count")).Disabled(locked)
					}
				})
			})
			if s.mode == 2 {
				if ui.Checkbox(c.Key("hold-echo"), &s.holdEcho, a.tr("Active binary echo (authorized echo service only)")).Disabled(locked).Changed() {
					s.revokeEcho()
				}
				if s.holdEcho {
					cfg, _ := s.holdConfig()
					if s.holdEchoAuthorized && s.holdEchoConfig != cfg {
						s.revokeEcho()
					}
					if ui.Checkbox(c.Key("hold-echo-authorize"), &s.holdEchoAuthorized, a.tr("I authorize this exact echo endpoint")).Disabled(locked).Changed() {
						if s.holdEchoAuthorized {
							s.holdEchoConfig = cfg
						} else {
							s.revokeEcho()
						}
					}
					ui.Text(c, a.tr("16 bytes per challenge · at most 60 · 2 s response deadline · no reconnect.")).FontSize(11).TextColor(t.TextMuted)
				} else {
					ui.Text(c, a.tr("One authorized TCP connection; no application writes or keepalive. Receive cap 64 KiB. Silence does not prove the path is healthy.")).FontSize(11).TextColor(t.TextMuted)
				}
			} else {
				ui.Text(c, a.tr("One resolved address per family; comparison alternates IPv4 and IPv6. No privilege escalation.")).FontSize(11).TextColor(t.TextMuted)
			}
			if s.job == 3 && s.busy {
				ui.Text(c, a.tr(map[bool]string{true: "Canceling…", false: "Collecting samples…"}[s.canceling])).FontSize(12).TextColor(t.Accent)
			}
			if !s.busy && (host != s.host || port != s.port || mode != s.mode || family != s.family || count != s.count || seconds != s.holdSeconds || echo != s.holdEcho) {
				s.probeInputsChanged(submitted)
			}
			if s.message != "" {
				ui.Text(c, a.tr(s.message)).FontSize(12).TextColor(t.TextMuted)
			}
		})
		running := s.busy && s.job == 3
		if s.hold != nil || len(s.samples) > 0 {
			title := a.tr("TCP connection observation")
			if s.hold == nil {
				target := s.config.Host
				if s.config.Kind == probe.TCP && s.config.Port > 0 {
					target = net.JoinHostPort(target, strconv.Itoa(s.config.Port))
				}
				title = fmt.Sprintf(a.tr("%s · %s"), s.config.Kind, target)
			}
			if a.resultHeading(c, 3, title, s.probeEdited, running, nil) {
				s.samples, s.hold, s.config = nil, nil, probe.Config{}
				s.selectedSample, s.message, s.probeEdited = 0, "", false
				return
			}
		}
		if s.hold != nil || s.mode == 2 && len(s.samples) == 0 {
			a.holdView(c)
			return
		}
		if len(s.samples) == 0 {
			if running {
				return
			}
			ui.Column(c).Padding(24).Gap(6).Radius(10).Border(1, t.Border).Children(func() {
				ui.Text(c, a.tr("Latency measurements")).FontSize(17).Bold()
				ui.Text(c, a.tr("Run a probe to see individual observations, percentiles and variation. TCP failure is not ICMP packet loss.")).FontSize(12).TextColor(t.TextMuted)
			})
			return
		}
		ui.Textf(c, a.tr("%d observations"), len(s.samples)).FontSize(11).TextColor(t.TextMuted)
		a.latencyChart(c, s.samples, s.config.Count)
		for _, family := range []probe.Family{probe.V4, probe.V6, probe.Auto} {
			group := []probe.Sample{}
			for _, sample := range s.samples {
				if sample.Family == family {
					group = append(group, sample)
				}
			}
			if len(group) > 0 {
				a.sampleSummary(c, family, group, s.config.Kind)
			}
		}
		ui.Text(c, a.tr("Samples")).FontSize(16).Bold()
		ui.Column(c).Background(t.Surface).Border(1, t.Border).Radius(cardRadius).Children(func() {
			for i, v := range s.samples {
				if i > 0 {
					ui.Divider(c.Key(fmt.Sprintf("sample-divider-%d", i)))
				}
				ui.Row(c.Key(fmt.Sprintf("sample-%d", i))).Padding(9, 12).Gap(10).Children(func() {
					index := "—"
					if v.Index > 0 {
						index = fmt.Sprintf("%02d", v.Index)
					}
					ui.Text(c, index).Width(25).FontSize(11).TextColor(t.TextMuted)
					ui.Text(c, string(v.Family)).Width(37).FontSize(11)
					ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
						ui.Text(c, v.Address).FontSize(12).SingleLine()
						ui.Text(c, a.tr(v.Detail)).FontSize(10).TextColor(t.TextMuted)
					})
					ui.Text(c, a.tr(string(v.Status))).Width(79).FontSize(11).Bold().TextColor(statusColor(t, string(v.Status)))
					val := "—"
					if v.Status == probe.OK && v.RTTValid {
						val = ms(v.RTT)
					}
					ui.Text(c, val).Width(80).FontSize(11).FontFeatures("tnum")
				})
			}
		})
	})
}
func ms(d time.Duration) string { return fmt.Sprintf("%.2f ms", float64(d)/float64(time.Millisecond)) }
func (a *workspace) sampleSummary(c *ui.Context, f probe.Family, samples []probe.Sample, kind probe.Kind) {
	t := c.Theme()
	stats := probe.Summarize(samples)
	ui.Column(c.Key(string(f))).Padding(12).Gap(8).Background(t.Surface).Border(1, t.Border).Radius(cardRadius).Children(func() {
		ui.Row(c).Children(func() {
			ui.Text(c, a.tr(string(f))).Bold()
			ui.Spacer(c)
			ui.Textf(c, a.tr("%d succeeded / %d attempted"), stats.Success, stats.Attempted).FontSize(11).TextColor(t.TextMuted)
		})
		if stats.Attempted > 0 {
			rate := 100 * float64(stats.Failures) / float64(stats.Attempted)
			label := "TCP connection failure"
			if kind == probe.ICMP {
				label = "ICMP unsuccessful probes"
			}
			ui.Textf(c, a.tr("%s: %.1f%% · %d excluded"), a.tr(label), rate, stats.Excluded).FontSize(12)
		} else {
			ui.Textf(c, a.tr("No completed attempts · %d excluded"), stats.Excluded).FontSize(12).TextColor(t.TextMuted)
		}
		if kind == probe.ICMP {
			if stats.EchoSent > 0 {
				loss := 100 * float64(stats.EchoSent-stats.EchoReceived) / float64(stats.EchoSent)
				ui.Textf(c, a.tr("Echo loss: %.1f%% (%d/%d confirmed sent) · %d unconfirmed attempts"), loss, stats.EchoSent-stats.EchoReceived, stats.EchoSent, stats.EchoUnknown).FontSize(12)
			} else {
				ui.Text(c, a.tr("Echo loss: — (no confirmed transmission)")).FontSize(12).TextColor(t.TextMuted)
			}
		}
		if stats.HasRTT {
			ui.Row(c).Gap(12).Wrap().Children(func() {
				for _, m := range []struct {
					label string
					value time.Duration
				}{{"MIN", stats.Min}, {"MEAN", stats.Mean}, {"MAX", stats.Max}, {"P50", stats.P50}, {"P95", stats.P95}, {"P99", stats.P99}} {
					ui.Column(c.Key(m.label)).Grow(1).MinWidth(65).Gap(3).Children(func() {
						ui.Text(c, a.tr(m.label)).FontSize(10).TextColor(t.TextMuted)
						ui.Text(c, ms(m.value)).FontSize(13).Bold().FontFeatures("tnum")
					})
				}
			})
		}
		jitter := "—"
		if stats.HasJitter {
			jitter = ms(stats.Jitter)
		}
		ui.Text(c, a.tr("Jitter (mean adjacent measured RTT difference): ")+jitter).FontSize(11).TextColor(t.TextMuted)
		ui.Text(c, a.tr("Percentiles use nearest rank; small samples make P95/P99 coarse.")).FontSize(10).TextColor(t.TextMuted)
	})
}
func (a *workspace) latencyChart(c *ui.Context, samples []probe.Sample, count int) {
	t := c.Theme()
	data := append([]probe.Sample(nil), samples...)
	indices := []float64{}
	// Sample indices are shared by both address families.
	actual := []int{}
	seen := map[int]bool{}
	for _, v := range data {
		if v.Index > 0 && v.Index <= count && !seen[v.Index] {
			actual = append(actual, v.Index)
			seen[v.Index] = true
		}
	}
	sort.Ints(actual)
	indices = nil
	for _, v := range actual {
		indices = append(indices, float64(v-1)/float64(max(1, count-1)))
	}
	a.tools.selectedSample = selectedIndex(a.tools.selectedSample, len(actual))

	top := time.Millisecond
	for _, v := range data {
		if v.Status == probe.OK && v.RTTValid && v.RTT > top {
			top = v.RTT
		}
	}
	accent, alt, border, muted := t.Accent, ui.Hex("#B07AD6"), t.Border, t.TextMuted
	ui.Column(c).Padding(12).Gap(7).Background(t.Surface).Border(1, t.Border).Radius(cardRadius).Children(func() {
		ui.Row(c).Gap(8).Children(func() {
			ui.Text(c, a.tr("Latency by sample")).Bold()
			ui.Spacer(c)
			ui.Text(c, a.tr("● IPv4")).FontSize(11).TextColor(accent)
			ui.Text(c, a.tr("● IPv6")).FontSize(11).TextColor(alt)
		})
		ui.Textf(c, a.tr("Shared scale 0 – %s · gaps = unsuccessful / missing"), ms(top)).FontSize(11).TextColor(muted)
		chart := ui.Box(c.Key("probe-chart")).Height(138)
		if i, ok := chartPointer(chart, 56, 8, indices); ok {
			a.tools.selectedSample = i
		}
		selected := 0
		if len(actual) > 0 {
			selected = actual[a.tools.selectedSample]
		}
		chart.Draw(func(p *ui.Painter, r ui.Rect) {
			x0, y0 := r.X+56, r.Y+9
			w, h := r.W-64, r.H-38
			if w <= 0 || h <= 0 {
				return
			}
			for i := 0; i <= 4; i++ {
				y := y0 + h*float32(i)/4
				p.Line(x0, y, x0+w, y, 1, border)
				if i%2 == 0 {
					label := ui.Span{Text: fmt.Sprintf("%.1f", float64(top)*float64(4-i)/4/float64(time.Millisecond)), Size: 10, Color: muted}
					p.RichText(r.X, y-6, 0, label)
				}
			}
			if selected > 0 {
				x := x0 + w*float32(selected-1)/float32(max(1, count-1))
				p.Line(x, y0, x, y0+h, 1, muted)
			}
			for _, family := range []probe.Family{probe.V4, probe.V6} {
				color := accent
				if family == probe.V6 {
					color = alt
				}
				prev := 0
				var px, py float32
				for _, v := range data {
					if v.Family != family {
						continue
					}
					if v.Index < 1 || v.Index > count {
						prev = 0
						continue
					}
					if v.Status != probe.OK || !v.RTTValid {
						prev = 0
						x := x0 + w*float32(v.Index-1)/float32(max(1, count-1))
						yy := y0 + h + 9
						if family == probe.V6 {
							yy += 8
						}
						p.FillPath((&ui.Path{}).Circle(x, yy, 3), statusColor(t, string(v.Status)))
						continue
					}
					x := x0 + w*float32(v.Index-1)/float32(max(1, count-1))
					y := y0 + h*(1-float32(float64(v.RTT)/float64(top)))
					if prev == v.Index-1 && prev > 0 {
						path := (&ui.Path{}).MoveTo(px, py).LineTo(x, y)
						p.StrokePath(path, 1.7, color)
					}
					radius := float32(2.8)
					if v.Index == selected {
						radius = 4.5
					}
					p.FillPath((&ui.Path{}).Circle(x, y, radius), color)
					prev, px, py = v.Index, x, y
				}
			}
		})
		ui.Row(c).Children(func() {
			ui.Text(c, a.tr("Sample 1")).FontSize(10).TextColor(muted)
			ui.Spacer(c)
			ui.Textf(c, a.tr("%d"), count).FontSize(10).TextColor(muted)
		})
		ui.Text(c, a.tr("Status dots below plot are non-RTT observations; no zero latency is inferred.")).FontSize(10).TextColor(muted)
		a.chartStepper(c, "probe-stepper", &a.tools.selectedSample, len(actual))
		if len(actual) > 0 {
			index := actual[a.tools.selectedSample]
			for _, v := range data {
				if v.Index == index {
					value := "—"
					if v.Status == probe.OK && v.RTTValid {
						value = ms(v.RTT)
					}
					ui.Row(c.Key(fmt.Sprintf("probe-inspect-%s-%d", v.Family, v.Index))).Gap(8).Children(func() {
						ui.Text(c, string(v.Family)).FontSize(11)
						ui.Text(c, a.tr(string(v.Status))).FontSize(11).TextColor(statusColor(t, string(v.Status)))
						ui.Spacer(c)
						ui.Text(c, value).FontSize(12).Bold().FontFeatures("tnum")
					})
				}
			}
		}

	})
}
func (a *workspace) dnsView(c *ui.Context) {
	s := &a.tools
	t := c.Theme()
	locked := a.anyBusy() || a.closing
	reader := &a.readers[4]
	ui.Scroll(c.Key("dns-scroll")).TrackScroll(&reader.scroll).Grow(1).Padding(22).Gap(16).Children(func() {
		host, resolvers, kind := s.dnsHost, s.resolvers, s.recordType
		explicit, sec, repeat := s.dnsExplicitOnly, s.dnsSEC, s.dnsRepeat
		submitted := false
		ui.Column(c).Background(t.Surface).Border(1, t.Border).Radius(10).Padding(14).Gap(10).Children(func() {
			ui.Text(c, a.tr("HOSTNAME")).FontSize(11).Bold().TextColor(t.TextMuted)
			ui.Row(c).Gap(8).Children(func() {
				submit := ui.TextInput(c.Key("dns-host"), &s.dnsHost).Label(a.tr("DNS hostname")).Placeholder(a.tr("example.com")).Grow(1).Disabled(locked).MaxLength(253).Submitted()
				if s.busy && s.job == 4 {
					if ui.Button(c, a.tr("Cancel lookup")).Disabled(s.canceling).Clicked() {
						s.stop()
					}
				} else if ui.PrimaryButton(c, a.tr("Run lookup")).Disabled(locked).Clicked() || submit && !locked {
					submitted = true
					s.startDNS()
				}
			})
			resolverLabel := "ADDITIONAL RESOLVERS (optional)"
			if s.dnsExplicitOnly || s.dnsSEC || s.dnsRepeat {
				resolverLabel = "EXPLICIT RESOLVER (required)"
			}
			ui.Text(c, a.tr(resolverLabel)).FontSize(11).Bold().TextColor(t.TextMuted)
			ui.TextInput(c.Key("resolvers"), &s.resolvers).Label(a.tr("DNS resolvers")).Placeholder("1.1.1.1, https://dns.example/dns-query").MaxLength(1025).Disabled(locked)
			ui.Checkbox(c.Key("dns-explicit-only"), &s.dnsExplicitOnly, a.tr("Skip system DNS lookup")).Disabled(locked)
			ui.Checkbox(c.Key("dnssec"), &s.dnsSEC, a.tr("Request DNSSEC evidence (DO)")).Disabled(locked)
			ui.Checkbox(c.Key("dns-repeat"), &s.dnsRepeat, a.tr("Cache observation: three queries, 2 s apart")).Disabled(locked)
			ui.Row(c).Gap(10).Children(func() {
				ui.Segmented(c.Key("types"), &s.recordType, a.tr("All"), a.tr("A"), a.tr("AAAA"), a.tr("CNAME")).Label(a.tr("Record type")).Disabled(locked)
				ui.Spacer(c)
				ui.Text(c, a.tr("4 s / query")).FontSize(11).TextColor(t.TextMuted)
			})
			ui.Text(c, a.tr("System lookup may use hosts files and caches. Enter IP[:port], HTTPS DoH URL tls://host[:port] for DoT or quic://host[:port] for DoQ. Encrypted queries verify TLS; no proxy or cleartext fallback. Endpoint hostnames may require system DNS.")).FontSize(11).TextColor(t.TextMuted)
			if s.busy && s.job == 4 {
				ui.Text(c, a.tr(map[bool]string{true: "Canceling…", false: "Querying resolvers…"}[s.canceling])).FontSize(12).TextColor(t.Accent)
			}
			if !s.busy && (host != s.dnsHost || resolvers != s.resolvers || kind != s.recordType || explicit != s.dnsExplicitOnly || sec != s.dnsSEC || repeat != s.dnsRepeat) {
				s.dnsInputsChanged(submitted)
			}
			if s.dnsMessage != "" {
				ui.Text(c, a.tr(s.dnsMessage)).FontSize(12).TextColor(t.TextMuted)
			} else if s.dnsSEC && s.dnsRepeat {
				ui.Text(c, a.tr("Run DNSSEC validation separately from cache observation")).FontSize(12).TextColor(t.Warning)
			} else if s.dnsRepeat && (!s.dnsExplicitOnly || s.recordType == 0) {
				ui.Text(c, a.tr("Cache observation requires one explicit resolver and one record type")).FontSize(12).TextColor(t.Warning)
			}
		})
		if len(s.records) == 0 {
			if !(s.busy && s.job == 4) && s.dnsMessage == "" {
				ui.Text(c, a.tr("No DNS results yet")).TextColor(t.TextMuted)
			}
			return
		}
		if a.resultHeading(c, 4, s.query, s.dnsEdited, s.busy && s.job == 4, nil) {
			s.records, s.query, s.dnsMessage, s.dnsEdited = nil, "", "", false
			return
		}
		for _, kind := range []string{"A", "AAAA"} {
			var explicit []probe.DNSResult
			for _, r := range s.records {
				if r.Type == kind && r.Resolver != "System" && r.Round <= 1 {
					explicit = append(explicit, r)
				}
			}
			if len(explicit) == 2 {
				same, ok := probe.CompareAddressAnswers(explicit[0], explicit[1])
				if ok {
					label := "Different observed address sets"
					if same {
						label = "Matching observed address sets"
					}
					ui.Text(c, kind+" · "+a.tr(label)).FontSize(12).Bold()
					ui.Text(c, a.tr("Address comparison ignores TTL and order; resolver differences are not proof of DNS manipulation.")).FontSize(11).TextColor(t.TextMuted)
				}
			}
		}
		a.dnsCacheEvidence(c, s.records)
		for i, r := range s.records {
			ui.Column(c.Key(fmt.Sprintf("dns-%d", i))).Background(t.Surface).Border(1, t.Border).Radius(8).Padding(12).Gap(6).Children(func() {
				ui.Row(c).Gap(10).Children(func() {
					ui.Text(c, r.Type).Width(54).Bold()
					if r.Round > 0 {
						ui.Textf(c, "#%d", r.Round).FontSize(11)
					}
					ui.Text(c, r.Resolver).Grow(1).FontSize(12)
					ui.Text(c, a.tr(r.State)).FontSize(12).Bold()
					ui.Text(c, ms(r.Duration)).FontSize(12).FontFeatures("tnum").Width(86)
				})
				for _, record := range r.Records {
					ui.Text(c, record).Font("monospace").FontSize(12)
				}
				if r.DNSSEC != nil {
					ui.Text(c, a.dnssecText(*r.DNSSEC)).FontSize(11).TextColor(t.TextMuted)
				}
				if r.Detail != "" {
					ui.Text(c, a.tr(r.Detail)).FontSize(11).TextColor(t.TextMuted)
				}
			})
		}
	})
}
