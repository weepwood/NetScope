package main

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"netscope/internal/protocol"
)

type advancedForm struct {
	initialized                            bool
	target, proxy, user, password, message string
	compare, repeat, http1, auth, localDNS bool
	http3                                  bool
	deadline                               int
}

func (f *advancedForm) clearSignIn() {
	f.user, f.password = "", ""
}

func (f *advancedForm) needsProxy(page int) bool {
	return page == 7 || f.compare || f.localDNS || f.auth && (f.user != "" || f.password != "")
}

type liveEvent struct {
	route string
	event protocol.Event
}
type advancedEvent struct {
	report   *protocol.Report
	live     *liveEvent
	finished bool
	err      error
}
type advancedResult struct {
	edited, invalid                        bool
	reports                                []protocol.Report
	previous                               []protocol.Report
	compareOpen                            bool
	eventIndex, readIndex, streamThreshold int
	eventWindow, readWindow                chartWindow
	eventMetric, readMetric                int
	live                                   []liveEvent
	selected                               int
	message                                string
}
type advancedState struct {
	defaultDeadline    int
	configuredDefaults bool
	keepPrevious       bool
	onReport           func(int, protocol.Report)
	forms              [5]advancedForm
	results            [5]advancedResult
	busy, canceling    bool
	page               int
	cancel             context.CancelFunc
	events             chan advancedEvent
}

func modeForPage(page int) protocol.Mode {
	return []protocol.Mode{protocol.HTTP, protocol.TLS, protocol.HTTP, protocol.SSE, protocol.WS}[page-5]
}
func (s *advancedState) form(page int) *advancedForm {
	f := &s.forms[page-5]
	if !f.initialized {
		f.initialized = true
		f.target = "https://example.com"
		if page == 6 {
			f.target = "example.com"
		}
		if page == 8 {
			f.target = ""
		}
		if page == 9 {
			f.target = ""
		}
		f.compare = page == 7
		f.deadline = 1
		if s.configuredDefaults {
			f.deadline = s.defaultDeadline
		}
	}
	return f
}
func (s *advancedState) start(page int) {
	if s.busy {
		return
	}
	f := s.form(page)
	v := &s.results[page-5]
	c := protocol.Config{Mode: modeForPage(page), Target: f.target, Proxy: strings.TrimSpace(f.proxy), Compare: f.compare, LocalDNS: f.localDNS, Repeat: f.repeat && page != 6 && page != 8 && page != 9, HTTP1Only: f.http1, HTTP3Only: page == 5 && f.http3, Message: f.message, Timeout: []time.Duration{10 * time.Second, 20 * time.Second, 60 * time.Second}[f.deadline]}
	if f.auth {
		c.Username = f.user
		c.Password = f.password
	}
	if page == 7 && c.Proxy == "" {
		v.invalid = true
		v.message = "Enter a proxy endpoint"
		return
	}
	if err := protocol.Validate(c); err != nil {
		v.invalid = true
		v.message = err.Error()
		return
	}
	f.clearSignIn()
	f.message = ""
	prev := v.reports
	*v = advancedResult{}
	if s.keepPrevious {
		v.previous = prev
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	s.busy = true
	s.canceling = false
	s.page = page
	ch := make(chan advancedEvent, 128)
	s.events = ch
	go func() {
		defer cancel()
		err := (protocol.Engine{}).Run(ctx, c, func(r protocol.Report) { ch <- advancedEvent{report: &r} }, func(route string, e protocol.Event) { ch <- advancedEvent{live: &liveEvent{route, e}} })
		ch <- advancedEvent{finished: true, err: err}
	}()
}
func (s *advancedState) stop() {
	if s.busy && !s.canceling {
		s.canceling = true
		s.cancel()
	}
}
func (s *advancedState) collect() string {
	if !s.busy {
		return ""
	}
	v := &s.results[s.page-5]
	for {
		select {
		case e := <-s.events:
			if e.report != nil {
				if s.onReport != nil {
					s.onReport(s.page, *e.report)
				}
				v.reports = append(v.reports, *e.report)
				if len(v.reports) == 1 {
					v.selected = 0
				}
			}
			if e.live != nil {
				v.live = append(v.live, *e.live)
			}
			if e.finished {
				s.busy = false
				s.canceling = false
				s.cancel = nil
				s.events = nil
				state := ""
				for i := range v.reports {
					r := &v.reports[i]
					state = addOutcome(state, r.State, r.Status)
				}
				label := taskResult(e.err, state)
				if label == "Task canceled" {
					v.message = label
				} else if e.err != nil {
					v.message = e.err.Error()
				} else if label != "Task finished" {
					v.message = label
				} else {
					v.message = "Observation finished; inspect individual results."
				}
				return label
			}
		default:
			return ""
		}
	}
}
func (a *workspace) advancedView(c *ui.Context, page int) {
	s := &a.advanced
	f := s.form(page)
	v := &s.results[page-5]
	t := c.Theme()
	locked := a.anyBusy() || a.closing
	reader := &a.readers[page]
	ui.Scroll(c.Key(fmt.Sprintf("advanced-%d", page))).TrackScroll(&reader.scroll).Grow(1).Padding(pageInset).Gap(sectionGap).Children(func() {
		before := *f // Frame-local only. Never store the form alongside a result.
		var submitted, clearedDraft bool
		ui.Column(c).Background(t.Surface).Border(1, t.Border).Radius(10).Padding(14).Gap(10).Children(func() {
			label := "TARGET URL · GET"
			placeholder := "https://example.com/path"
			if page == 6 {
				label = "TLS HOST / PORT"
				placeholder = "example.com:443"
			}
			if page == 8 {
				label = "SSE ENDPOINT · GET"
				placeholder = "https://host/events"
			}
			if page == 9 {
				label = "WEBSOCKET ENDPOINT"
				placeholder = "wss://host/socket"
			}
			ui.Text(c, a.tr(label)).FontSize(11).Bold().TextColor(t.TextMuted)
			ui.Row(c).Gap(8).Children(func() {
				target := ui.TextInput(c.Key("advanced-target"), &f.target).Label(a.tr("Protocol target")).Placeholder(placeholder).Grow(1).MaxLength(4096).Disabled(locked)
				if target.Changed() && page == 9 && f.message != "" {
					f.message = ""
					clearedDraft = true
				}
				if s.busy && s.page == page {
					if ui.Button(c, a.tr("Cancel observation")).Disabled(s.canceling).Clicked() {
						s.stop()
					}
				} else if ui.PrimaryButton(c, a.tr("Run observation")).Disabled(locked).Clicked() || target.Submitted() && !locked {
					submitted = true
					s.start(page)
				}
			})
			if page == 5 {
				if ui.Checkbox(c.Key("http3"), &f.http3, a.tr("HTTP/3 only (QUIC)")).Disabled(locked).Changed() && f.http3 {
					f.proxy = ""
					f.clearSignIn()
					f.compare = false
					f.auth = false
					f.localDNS = false
					f.repeat = false
					f.http1 = false
				}
			}
			if page != 6 && !(page == 5 && f.http3) {
				proxyLabel := "PROXY (optional)"
				if f.needsProxy(page) {
					proxyLabel = "PROXY (required)"
				}
				ui.Text(c, a.tr(proxyLabel)).FontSize(11).Bold().TextColor(t.TextMuted)
				if ui.TextInput(c.Key("proxy"), &f.proxy).Label(a.tr("Proxy endpoint")).Placeholder(a.tr("http://127.0.0.1:8080 · socks5://127.0.0.1:1080")).MaxLength(256).Disabled(locked).Changed() {
					f.clearSignIn()
				}
				ui.Row(c).Gap(12).Wrap().Children(func() {
					ui.Checkbox(c.Key("compare"), &f.compare, a.tr("Compare direct + proxy")).Disabled(locked)
					if ui.Checkbox(c.Key("auth"), &f.auth, a.tr("Proxy credentials")).Disabled(locked).Changed() && !f.auth {
						f.clearSignIn()
					}
					if strings.HasPrefix(strings.ToLower(strings.TrimSpace(f.proxy)), "socks5://") || strings.HasPrefix(strings.ToLower(strings.TrimSpace(f.proxy)), "socks5h://") {
						ui.Checkbox(c.Key("local-dns"), &f.localDNS, a.tr("Resolve target locally")).Disabled(locked)
					} else if !locked {
						f.localDNS = false
					}
				})
				if f.auth {
					ui.Row(c).Gap(8).Children(func() {
						ui.TextInput(c.Key("username"), &f.user).Label(a.tr("Proxy username")).Placeholder(a.tr("Username")).Grow(1).MaxLength(255).Disabled(locked)
						ui.TextInput(c.Key("password"), &f.password).Label(a.tr("Proxy password")).Placeholder(a.tr("Password")).Password().Grow(1).MaxLength(255).Disabled(locked)
					})
					ui.Text(c, a.tr("HTTP and SOCKS5 proxy sign-in is unencrypted. Credentials clear on run, proxy edit or leaving this page.")).FontSize(11).TextColor(t.TextMuted)
				}
			}
			if page == 9 {
				ui.Text(c, a.tr("MESSAGE (optional)")).FontSize(11).Bold().TextColor(t.TextMuted)
				ui.TextInput(c.Key("ws-message"), &f.message).Label(a.tr("Optional WebSocket text")).Placeholder(a.tr("Optional text to send once per route (cleared on run)")).MaxLength(4096).Disabled(locked)
			}
			ui.Row(c).Gap(12).Wrap().Children(func() {
				ui.Row(c).Gap(7).Shrink(0).Children(func() {
					ui.Text(c, a.tr("Deadline / request")).FontSize(11).TextColor(t.TextMuted)
					ui.Segmented(c.Key("deadline"), &f.deadline, a.tr("10 s"), a.tr("20 s"), a.tr("60 s")).Label(a.tr("Deadline")).Disabled(locked)
				})
				if (page == 5 || page == 7) && !f.http3 {
					ui.Checkbox(c.Key("repeat"), &f.repeat, a.tr("Repeat for reuse")).Disabled(locked)
				}
				if page != 9 && !f.http3 {
					h1 := "HTTP/1.1 only"
					if page == 6 {
						h1 = "Offer only HTTP/1.1 via ALPN"
					}
					ui.Checkbox(c.Key("http1"), &f.http1, a.tr(h1)).Disabled(locked)
				}
			})
			if before != *f && !s.busy {
				if submitted {
					v.edited = len(v.reports) > 0
				} else {
					v.inputsChanged()
					if clearedDraft {
						v.message = "Message draft cleared after the endpoint changed"
					}
				}
			}
			note := "Explicit GET · no redirects, cookies or system proxy · body capped at 1 MiB."
			if page == 5 && f.http3 {
				note = "Direct HTTPS over QUIC only; no TCP fallback, proxy or 0-RTT."
			}
			if page == 6 {
				note = "Handshake only · normal certificate verification · no HTTP request."
			}
			if page == 8 {
				note = "Observe complete SSE data events; no payloads kept · 20 events / 1 MiB."
			}
			if page == 9 {
				note = "HTTP/1.1 upgrade · 20 messages / 1 MiB · metadata only."
			}
			ui.Text(c, a.tr(note)).FontSize(11).TextColor(t.TextMuted)
			if s.busy && s.page == page {
				status := "Observing network…"
				if s.canceling {
					status = "Canceling…"
				}
				ui.Text(c, a.tr(status)).FontSize(12).TextColor(t.Accent)
			}
			if v.message != "" {
				color := t.TextMuted
				if v.invalid {
					color = t.Danger
				}
				ui.Text(c, a.tr(v.message)).FontSize(12).TextColor(color)
			}
		})
		if s.busy && s.page == page && len(v.live) > 0 {
			reader.mark(ui.Text(c, a.tr("Live stream metadata"))).FontSize(16).Bold()
			for i, e := range v.live {
				ui.Row(c.Key(fmt.Sprintf("live-%d", i))).Gap(10).Children(func() {
					ui.Text(c, e.route).Grow(1).SingleLine().FontSize(11)
					ui.Textf(c, a.tr("#%d · %d B"), e.event.Index, e.event.Bytes).FontSize(11)
					ui.Text(c, ms(e.event.At)).FontSize(11).FontFeatures("tnum")
				})
			}
		}
		if len(v.reports) == 0 {
			if !s.busy || s.page != page {
				a.protocolGuide(c, page, f, v.invalid)
			}
			return
		}
		v.selected = selectedIndex(v.selected, len(v.reports))
		if a.resultHeading(c, page, a.tr("Observations"), v.edited, s.busy && s.page == page, v.reports[v.selected].Text) {
			*v = advancedResult{}
			return
		}
		ui.Column(c).Background(t.Surface).Border(1, t.Border).Radius(cardRadius).Children(func() {
			for i, r := range v.reports {
				if i > 0 {
					ui.Divider(c.Key(fmt.Sprintf("obs-div-%d", i)))
				}
				row := ui.Row(c.Key(fmt.Sprintf("obs-%d", i))).Padding(10, 12).Gap(8)
				if v.selected == i {
					row.Background(t.Accent.Alpha(.08))
				}
				row.Children(func() {
					ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
						ui.Textf(c, a.tr("%s · request %d"), a.tr(r.Route), r.Request).Bold().FontSize(12).SingleLine()
						detail := a.tr(r.State)
						if r.HTTPVersion != "" {
							detail += " · " + r.HTTPVersion
						}
						ui.Text(c, detail).FontSize(11).TextColor(t.TextMuted)
					})
					if r.Status > 0 {
						code := ui.Textf(c, a.tr("%d"), r.Status).Width(32).FontSize(12).Bold()
						if r.Status >= 400 {
							code.TextColor(t.Warning).Tooltip(fmt.Sprintf(a.tr("HTTP %d is an error response."), r.Status))
						}
					}
					ui.Text(c, ms(r.Total)).Width(86).FontSize(11).FontFeatures("tnum")
					if v.selected == i {
						ui.Text(c, a.tr("Selected")).Width(74).FontSize(11).TextColor(t.Accent)
					} else if ui.Button(c, fmt.Sprintf(a.tr("Inspect %d"), i+1)).Clicked() {
						v.selected = i
						v.eventIndex = 0
						v.readIndex = 0
						v.eventWindow.reset()
						v.readWindow.reset()
					}
				})
			}
		})
		a.protocolComparisons(c, v)

		a.streamAnalysis(c, v, v.reports[v.selected])
		a.protocolReport(c, v.reports[v.selected])
	})
}
func (a *workspace) protocolReport(c *ui.Context, r protocol.Report) {
	t := c.Theme()
	ui.Row(c).Gap(8).Children(func() {
		ui.Textf(c, a.tr("%s · %s"), r.Target, a.tr(r.Route)).Grow(1).MinWidth(0).FontSize(12).TextColor(t.TextMuted)
		if ui.Button(c, a.tr("Related evidence")).Clicked() {
			a.openAnalysis(string(r.Mode), r.Target)
		}
	})
	if r.Error != "" {
		ui.Text(c, a.protocolMessage(r.Error)).FontSize(13).Bold().TextColor(t.Danger)
	} else if r.Status >= 400 {
		ui.Textf(c, a.tr("HTTP %d is an error response."), r.Status).FontSize(13).Bold().TextColor(t.Warning)
	}
	if r.Limit != "" {
		ui.Text(c, a.protocolMessage(r.Limit)).FontSize(12).TextColor(t.TextMuted)
	}
	elapsed := "—"
	if r.HasFirstByte {
		elapsed = ms(r.FirstByte)
	}
	header := "—"
	if r.HasHeaders {
		header = ms(r.Headers)
	}
	body := "—"
	if r.HasBody {
		body = ms(r.BodyTime)
	}
	ui.Row(c).Gap(8).Wrap().Children(func() {
		metrics := []struct{ label, value string }{{"TOTAL", ms(r.Total)}, {"FIRST BYTE", elapsed}, {"HEADERS", header}, {"BODY / STREAM", body}}
		if r.Mode == protocol.TLS {
			version, alpn, verification := "—", "—", "Not established"
			if r.TLS != nil {
				version = r.TLS.Version
				alpn = r.TLS.ALPN
				verification = "Not verified"
				if r.TLS.Verified {
					verification = "Verified"
				}
				if alpn == "" {
					alpn = "—"
				}
				if version == "" {
					version = "—"
				}
			}
			metrics = []struct{ label, value string }{{"TOTAL", ms(r.Total)}, {"TLS VERSION", version}, {"ALPN", alpn}, {"CERTIFICATE", a.tr(verification)}}
		} else if r.Mode == protocol.SSE || r.Mode == protocol.WS {
			firstEvent := "—"
			if len(r.Events) > 0 {
				firstEvent = ms(r.Events[0].At)
			}
			metrics = []struct{ label, value string }{{"TOTAL", ms(r.Total)}, {"FIRST EVENT", firstEvent}, {"EVENTS", fmt.Sprint(len(r.Events))}, {"BYTES", fmt.Sprint(r.Bytes)}}
		}
		for _, v := range metrics {
			ui.Column(c.Key(v.label)).Grow(1).MinWidth(98).Padding(10).Gap(4).Radius(8).Background(t.Surface).Border(1, t.Border).Children(func() {
				ui.Text(c, a.tr(v.label)).FontSize(10).TextColor(t.TextMuted)
				ui.Text(c, v.value).Bold().FontSize(15).FontFeatures("tnum")
			})
		}
	})
	if r.Mode == protocol.TLS && r.TLS != nil {
		a.tlsDetails(c, "TLS peer details", *r.TLS)
	}
	if r.Mode == protocol.HTTP && len(r.Spans) > 0 {
		a.waterfall(c, r)
	}
	if len(r.Events) > 0 {
		ui.Row(c).Children(func() {
			ui.Text(c, a.tr("Stream events")).FontSize(16).Bold()
			ui.Spacer(c)
			ui.Text(c, a.tr("First event: ")+ms(r.Events[0].At)).FontSize(11).TextColor(t.TextMuted)
		})
		ui.Column(c).Radius(8).Background(t.Surface).Border(1, t.Border).Children(func() {
			for i, e := range r.Events {
				if i > 0 {
					ui.Divider(c.Key(fmt.Sprintf("event-div-%d", i)))
				}
				ui.Row(c.Key(fmt.Sprintf("event-%d", i))).Padding(8, 12).Gap(10).Children(func() {
					ui.Textf(c, a.tr("#%02d"), e.Index).Width(32).FontSize(11).TextColor(t.TextMuted)
					ui.Text(c, a.tr(e.Kind)).Grow(1).FontSize(12)
					ui.Textf(c, a.tr("%d B"), e.Bytes).Width(65).FontSize(11)
					ui.Text(c, "+"+ms(e.At)).Width(90).FontSize(11)
					gap := "—"
					if i > 0 {
						gap = ms(e.Gap)
					}
					ui.Text(c, gap).Width(85).FontSize(11).TextColor(t.TextMuted)
				})
			}
		})
		ui.Text(c, a.tr("Columns: event type · payload bytes · since request start · gap from previous event. No message content stored.")).FontSize(11).TextColor(t.TextMuted)
	}
	if r.Mode != protocol.HTTP && len(r.Spans) > 0 {
		a.waterfall(c, r)
	}
	ui.Column(c).Padding(12).Gap(6).Radius(9).Border(1, t.Border).Children(func() {
		ui.Text(c, a.tr("Connection evidence")).Bold()
		ui.Text(c, "DNS · "+a.tr(r.DNSPosition)).FontSize(12)
		remote := r.Remote
		if remote == "" {
			remote = "—"
		}
		ui.Text(c, a.tr("Remote transport peer: ")+remote).FontSize(12)
		if r.HTTPVersion != "" {
			connection := "New or unknown"
			if r.Reused {
				connection = "Reused"
			}
			ui.Textf(c, a.tr("%s · %s · idle %s"), r.HTTPVersion, a.tr(connection), ms(r.IdleTime)).FontSize(12)
		}
		if r.ProxyCONNECT > 0 {
			ui.Textf(c, a.tr("Proxy CONNECT: HTTP %d"), r.ProxyCONNECT).FontSize(12)
		}
		if r.HasHeaders {
			ui.Textf(c, a.tr("HTTP %d · %s · %d received bytes"), r.Status, r.ContentType, r.Bytes).FontSize(12)
		}
		if r.SentBytes > 0 {
			ui.Textf(c, a.tr("WebSocket text sent: %d bytes"), r.SentBytes).FontSize(12)
		}
		ui.Text(c, a.tr("First byte and headers are measured from request start; body time starts after headers. Proxy tunnel internals and server processing are not separately inferred.")).FontSize(11).TextColor(t.TextMuted)
	})
	if r.QUIC != nil {
		a.quicEvidence(c, *r.QUIC)
	}
	if r.Mode != protocol.TLS && r.TLS != nil {
		a.tlsDetails(c, "TLS peer details", *r.TLS)
	}
	if len(r.Handshakes) > 1 {
		ui.Text(c, a.tr("Observed TLS handshakes (transport order)")).FontSize(16).Bold()
		for i, h := range r.Handshakes {
			a.tlsDetails(c, fmt.Sprintf(a.tr("Handshake %d"), i+1), h)
		}
	}
}
func (a *workspace) waterfall(c *ui.Context, r protocol.Report) {
	t := c.Theme()
	accent, border, muted := t.Accent, t.Border, t.TextMuted
	total := r.Total
	if total <= 0 {
		total = time.Microsecond
	}
	ui.Column(c).Padding(12).Gap(8).Background(t.Surface).Border(1, t.Border).Radius(cardRadius).Children(func() {
		ui.Row(c).Children(func() {
			ui.Text(c, a.tr("Connection waterfall")).FontSize(16).Bold()
			ui.Spacer(c)
			ui.Text(c, "0 – "+ms(total)).FontSize(11).TextColor(muted)
		})
		ui.Text(c, a.tr("Bars show observed intervals; thin marks are point events. Intervals may overlap.")).FontSize(11).TextColor(muted)
		for i, sp := range r.Spans {
			color := accent
			switch sp.Name {
			case "Client DNS", "Target DNS (local)":
				color = ui.Hex("#7299c4")
			case "TLS handshake":
				color = ui.Hex("#A282CF")
			case "Response body", "SSE observation", "WebSocket observation":
				color = ui.Hex("#52A58E")
			}
			if sp.State == "Failed" || sp.State == "Incomplete" {
				color = ui.Hex("#C87965")
			}
			start := float32(float64(sp.Start) / float64(total))
			end := float32(float64(sp.End) / float64(total))
			start = max(0, min(1, start))
			end = max(start, min(1, end))
			ui.Column(c.Key(fmt.Sprintf("span-%d", i))).Gap(3).Children(func() {
				ui.Row(c).Gap(8).Children(func() {
					ui.Text(c, a.tr(sp.Name)).Width(126).FontSize(11).Bold()
					ui.Box(c).Grow(1).MinWidth(24).Height(15).Draw(func(p *ui.Painter, r ui.Rect) {
						p.Fill(r, border, 3)
						x := r.X + start*max(0, r.W-2)
						w := max(2, (end-start)*max(0, r.W-2))
						p.Fill(ui.Rect{X: x, Y: r.Y + 3, W: min(w, r.X+r.W-x), H: max(1, r.H-6)}, color, 2)
					})
					ui.Text(c, ms(sp.End-sp.Start)).Width(80).FontSize(11).FontFeatures("tnum")
				})
				if sp.Detail != "" {
					ui.Text(c, a.tr(sp.State)+" · "+a.spanDetail(sp)).FontSize(10).TextColor(muted)
				} else if sp.State != "OK" {
					ui.Text(c, a.tr(sp.State)).FontSize(10).TextColor(muted)
				}
			})
		}
	})
}
func (a *workspace) tlsDetails(c *ui.Context, title string, h protocol.TLSInfo) {
	t := c.Theme()
	ui.Column(c.Key(title)).Padding(12).Gap(7).Radius(9).Border(1, t.Border).Background(t.Surface).Children(func() {
		ui.Text(c, a.tr(title)).FontSize(16).Bold()
		verified := "Not verified"
		if h.Verified {
			verified = "Verified by TLS client"
		}
		ui.Text(c, a.tr(verified)+" · "+h.Version+" · "+h.Cipher).FontSize(12).Bold()
		sni, alpn := h.SNI, h.ALPN
		if sni == "" {
			sni = "—"
		}
		if alpn == "" {
			alpn = "—"
		}
		ui.Text(c, "SNI: "+sni+" · ALPN: "+alpn).FontSize(12).TextColor(t.TextMuted)
		ui.Text(c, a.tr("Peer-supplied chain (not necessarily the full trust path); on proxy failure the peer may be the proxy.")).FontSize(11).TextColor(t.TextMuted)
		for i, cert := range h.Chain {
			ui.Divider(c.Key(fmt.Sprintf("cert-div-%d", i)))
			ui.Column(c.Key(fmt.Sprintf("cert-%d", i))).Gap(4).Children(func() {
				ui.Textf(c, a.tr("Certificate %d · %s"), i+1, cert.Subject).Bold().FontSize(12)
				ui.Text(c, a.tr("Issuer: ")+cert.Issuer).FontSize(11)
				ui.Text(c, "SAN: "+cert.Names).FontSize(11)
				ui.Textf(c, a.tr("Valid %s → %s UTC"), cert.NotBefore.UTC().Format("2006-01-02 15:04"), cert.NotAfter.UTC().Format("2006-01-02 15:04")).FontSize(11)
				ui.Text(c, "SHA-256: "+cert.Fingerprint).FontSize(10).TextColor(t.TextMuted)
			})
		}
	})
}
