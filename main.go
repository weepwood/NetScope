package main

import (
	"context"
	"fmt"
	"log"
	"strconv"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"netscope/internal/diagnostic"
)

type workspace struct {
	target, message string
	family, page    int
	running         bool
	cancel          context.CancelFunc
	done            chan diagnostic.Report
	report          *diagnostic.Report
	history         []diagnostic.Report
	tools           toolState
}

func (a *workspace) start() {
	if a.running || a.tools.busy {
		return
	}
	t, err := diagnostic.Parse(a.target)
	if err != nil {
		a.message = err.Error()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.cancel = cancel
	a.done = make(chan diagnostic.Report, 1)
	a.running = true
	a.report = nil
	a.message = ""
	family := []diagnostic.Family{diagnostic.Auto, diagnostic.IPv4, diagnostic.IPv6}[a.family]
	ch := a.done
	go func() { defer cancel(); ch <- (diagnostic.Engine{}).Run(ctx, t, family) }()
}
func (a *workspace) collect() {
	if !a.running {
		return
	}
	select {
	case r := <-a.done:
		a.running = false
		a.cancel = nil
		a.done = nil
		a.report = &r
		a.message = ""
		a.history = append([]diagnostic.Report{r}, a.history...)
		if len(a.history) > 30 {
			a.history = a.history[:30]
		}
	default:
	}
}
func (a *workspace) view(c *ui.Context) {
	a.collect()
	a.tools.collect()
	if a.running || a.tools.busy {
		c.After(100 * time.Millisecond)
	}
	t := c.Theme()
	ui.Row(c).Fill().AlignItems(ui.Stretch).Background(t.Background).Children(func() {
		ui.Column(c.Key("sidebar")).Width(190).Shrink(0).Padding(16).Gap(10).Background(t.Surface).BorderEndWidth(1).BorderColor(t.Border).Children(func() {
			ui.Text(c, "NetScope").FontSize(23).Bold()
			ui.Text(c, "Network workspace").FontSize(11).TextColor(t.TextMuted)
			ui.Box(c).Height(12)
			current := fmt.Sprint(a.page)
			if ui.Sidebar(c.Key("navigation"), &current, func() {
				ui.SidebarSection(c, "WORKSPACE", nil, func() {
					ui.SidebarItem(c, "0", navIcons[0], "Diagnostics")
					ui.SidebarItem(c, "3", navIcons[3], "Connectivity")
					ui.SidebarItem(c, "4", navIcons[4], "DNS Inspector")
				})
				ui.SidebarSection(c, "LIBRARY", nil, func() {
					ui.SidebarItem(c, "1", navIcons[1], "Session history")
					ui.SidebarItem(c, "2", navIcons[2], "About")
				})
			}).Grow(1).Changed() {
				if n, err := strconv.Atoi(current); err == nil && n >= 0 && n < 5 {
					a.page = n
				}
			}
			ui.Text(c, "LOCAL ONLY").FontSize(10).Bold().TextColor(t.TextMuted)
			ui.Text(c, "Direct connection · v0.2.0").FontSize(11).TextColor(t.TextMuted)
			if a.running {
				ui.Text(c, "Diagnostic running").FontSize(11).TextColor(t.Accent)
				if a.page != 0 && ui.Button(c, "Cancel diagnostic").Clicked() {
					a.cancel()
				}
			}
			if a.tools.busy {
				ui.Text(c, "Probe task running").FontSize(11).TextColor(t.Accent)
				if a.page != a.tools.job && ui.Button(c, "Cancel task").Disabled(a.tools.canceling).Clicked() {
					a.tools.stop()
				}
			}
		})
		ui.Column(c.Key("main")).Grow(1).MinWidth(0).Gap(0).Children(func() {
			ui.Row(c).Padding(20, 24).BorderWidth(0, 0, 1, 0).BorderColor(t.Border).Children(func() {
				ui.Column(c).Grow(1).Gap(4).Children(func() {
					ui.Text(c, []string{"Connection diagnostics", "Session history", "About NetScope", "Connectivity", "DNS Inspector"}[a.page]).FontSize(22).Bold()
					ui.Text(c, []string{"Inspect a real connection, layer by layer.", "Recent runs stay in memory on this device.", "A local-first native network toolkit.", "Measure TCP and ICMP latency, including IPv4 / IPv6.", "Compare system and explicit DNS resolvers."}[a.page]).FontSize(12).TextColor(t.TextMuted)
				})
			})
			switch a.page {
			case 0:
				a.diagnostics(c)
			case 1:
				a.historyView(c)
			case 3:
				a.connectivity(c)
			case 4:
				a.dnsView(c)
			case 2:
				ui.Scroll(c).Grow(1).Padding(24).Gap(16).Children(func() {
					ui.Text(c, "NetScope 0.2.0 · MyGo Native UI").FontSize(18).Bold()
					ui.Text(c, "DNS, TCP, TLS and HTTP/1.1 are measured on a direct connection. TLS certificates are verified. No redirect or response body is fetched; any valid HTTP status proves a response, not application health.")
					ui.Text(c, "No proxy, system settings changes, background tracking, telemetry or persistent history in this version. A connection diagnostic has a 15-second deadline; repeated probes have per-attempt deadlines. ICMP uses system ping on macOS/Linux.")
					ui.Text(c, "Use only endpoints you are authorized to test. Avoid URLs containing sensitive path or query values.")
				})
			}
		})
	})
}
func (a *workspace) diagnostics(c *ui.Context) {
	t := c.Theme()
	ui.Scroll(c.Key("diagnostics-scroll")).Grow(1).Padding(24).Gap(18).Children(func() {
		ui.Column(c).Padding(16).Gap(12).Radius(10).Background(t.Surface).Border(1, t.Border).Children(func() {
			ui.Text(c, "TARGET").FontSize(11).Bold().TextColor(t.TextMuted)
			ui.Row(c).Gap(10).Children(func() {
				submit := ui.TextInput(c.Key("target"), &a.target).Label("Target URL").Placeholder("example.com or https://host:443").MaxLength(4096).Grow(1).Disabled(a.running || a.tools.busy).Submitted()
				if a.running {
					if ui.Button(c.Key("cancel"), "Cancel").Clicked() {
						a.cancel()
						a.message = "Canceling…"
					}
				} else {
					clicked := ui.PrimaryButton(c.Key("run"), "Run diagnostic").Disabled(a.tools.busy).Clicked()
					if clicked || (submit && !a.tools.busy) {
						a.start()
					}
				}
			})
			ui.Row(c).Gap(12).Children(func() {
				ui.Text(c, "Address family").FontSize(12).TextColor(t.TextMuted)
				ui.Segmented(c.Key("family"), &a.family, "Auto", "IPv4", "IPv6").Label("Address family").Disabled(a.running || a.tools.busy)
				ui.Spacer(c)
				ui.Text(c, "15 s timeout").FontSize(11).TextColor(t.TextMuted)
			})
			if a.message != "" {
				ui.Text(c, a.message).FontSize(12).TextColor(t.TextMuted)
			}
		})
		if a.running {
			ui.Column(c).Padding(28).Gap(10).Radius(10).Border(1, t.Border).Children(func() {
				ui.Text(c, "Running diagnostic…").FontSize(17).Bold()
				ui.Text(c, "Resolving the target, connecting and reading response headers. You can cancel at any time.").TextColor(t.TextMuted)
			})
		} else if a.report == nil {
			ui.Column(c).Padding(28).Gap(8).Radius(10).Border(1, t.Border).Children(func() {
				ui.Text(c, "Ready to diagnose").FontSize(18).Bold()
				ui.Text(c, "Enter a host or URL to measure DNS resolution, TCP connection, TLS handshake and HTTP response headers.").TextColor(t.TextMuted)
			})
		} else {
			a.reportView(c, *a.report)
		}
	})
}
func (a *workspace) reportView(c *ui.Context, r diagnostic.Report) {
	t := c.Theme()
	ui.Textf(c, "%s · %s · %s", r.Target, r.Family, r.Started.Format("15:04:05")).FontSize(12).TextColor(t.TextMuted)
	ui.Row(c).Gap(12).Children(func() {
		values := []string{r.Address, r.Total.Round(time.Millisecond).String(), "—"}
		if r.Address == "" {
			values[0] = "Not connected"
		}
		if r.StatusCode > 0 {
			values[2] = fmt.Sprint(r.StatusCode)
		}
		for i, label := range []string{"REMOTE ADDRESS", "TOTAL ELAPSED", "HTTP STATUS"} {
			ui.Column(c.Key(label)).Grow(1).MinWidth(0).Padding(12).Gap(7).Radius(9).Background(t.Surface).Border(1, t.Border).Children(func() {
				ui.Text(c, label).FontSize(10).Bold().TextColor(t.TextMuted)
				ui.Text(c, values[i]).FontSize(16).Bold().FontFeatures("tnum")
			})
		}
	})
	ui.Row(c).Children(func() {
		ui.Text(c, "Connection stages").FontSize(17).Bold()
		ui.Spacer(c)
		if ui.Button(c, "Copy report").Clicked() {
			mygo.Clipboard.WriteText(r.Text())
		}
	})
	ui.Column(c).Gap(0).Radius(10).Border(1, t.Border).Background(t.Surface).Children(func() {
		for i, s := range r.Steps {
			if i > 0 {
				ui.Divider(c.Key(fmt.Sprintf("divider-%d", i)))
			}
			ui.Row(c.Key(s.Name)).Padding(13).Gap(12).AlignItems(ui.Start).Children(func() {
				ui.Column(c).Width(82).Gap(4).Children(func() {
					ui.Text(c, s.Name).FontSize(14).Bold()
					stateColor := t.TextMuted
					if s.State == "OK" {
						stateColor = t.Accent
					}
					ui.Text(c, s.State).FontSize(11).Bold().TextColor(stateColor)
				})
				ui.Text(c, s.Detail).Grow(1).MinWidth(0).FontSize(12).TextColor(t.TextMuted)
				duration := "—"
				if s.State != "Skipped" {
					duration = s.Duration.Round(time.Microsecond).String()
				}
				ui.Text(c, duration).Width(90).FontSize(12).FontFeatures("tnum")
			})
		}
	})
	ui.Text(c, "HTTP time is request write + response headers, not body transfer or exact TTFB.").FontSize(11).TextColor(t.TextMuted)
}
func (a *workspace) historyView(c *ui.Context) {
	t := c.Theme()
	ui.Scroll(c.Key("history-scroll")).Grow(1).Padding(24).Gap(12).Children(func() {
		ui.Row(c).Children(func() {
			ui.Textf(c, "%d / 30 runs", len(a.history)).Bold()
			ui.Spacer(c)
			if ui.Button(c, "Clear history").Disabled(len(a.history) == 0).Clicked() {
				a.history = nil
			}
		})
		if len(a.history) == 0 {
			ui.Text(c, "No runs yet. Start a diagnostic to build session history.").TextColor(t.TextMuted)
		}
		for i, r := range a.history {
			ui.Row(c.Key(fmt.Sprintf("history-%d", i))).Padding(12).Gap(10).Radius(8).Background(t.Surface).Border(1, t.Border).Children(func() {
				ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
					ui.Text(c, r.Target).Bold().SingleLine()
					ui.Textf(c, "%s · %s · %s", r.Started.Format("15:04:05"), r.Family, r.Total.Round(time.Millisecond)).FontSize(11).TextColor(t.TextMuted)
				})
				if ui.Button(c, "View report").Disabled(a.running).Clicked() {
					copy := r
					a.report = &copy
					a.page = 0
				}
			})
		}
	})
}
func main() {
	app := mygo.App
	app.SetName("NetScope")
	state := &workspace{target: "example.com", tools: toolState{host: "example.com", port: "443", dnsHost: "example.com"}}
	app.WhenReady(func() {
		app.SetMenu(mygo.NewMenu([]*mygo.MenuItem{{Role: mygo.RoleAppMenu}, {Role: mygo.RoleEditMenu}, {Role: mygo.RoleWindowMenu}}))
		mygo.NewWindow(mygo.WindowOptions{Title: "NetScope", Width: 1050, Height: 720, MinWidth: 800, MinHeight: 560, Content: ui.View(state.view)})
	})
	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
	state.tools.stop()
	if state.cancel != nil {
		state.cancel()
	}
}
