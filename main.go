package main

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"netscope/internal/diagnostic"
	"netscope/internal/journal"
)

type workspace struct {
	target, message string
	dataDir         string
	family, page    int
	running         bool
	canceling       bool
	lastTask        taskReceipt
	cancel          context.CancelFunc
	done            chan diagnostic.Report
	report          *diagnostic.Report
	history         []diagnostic.Report
	tools           toolState
	advanced        advancedState
	library         libraryState
	network         networkState
	prefs           journal.Preferences
	closing         bool
	nativePulse     bool
	settings        settingsState
	storage         storageJob
	commands        commandState
	trail           pageTrail
	shortcutsOpen   bool
	editor          *definitionEditor
	analysis        analysisState
	sessions        sessionState
}

func (a *workspace) start() {
	if a.anyBusy() || a.closing {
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
	a.canceling = false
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
		a.canceling = false
		outcome := taskResult(nil, "")
		for _, step := range r.Steps {
			if step.State == "Canceled" {
				outcome = taskResult(nil, step.State)
				break
			}
		}
		a.receipt(0, outcome)
		a.cancel = nil
		a.done = nil
		a.report = &r
		a.library.recordDiagnostic(r)
		a.message = ""
		// The 30-run in-memory list is only used in the no-database view.
		if a.library.store == nil && !a.library.historyDisabled {
			a.history = append([]diagnostic.Report{r}, a.history...)
			if len(a.history) > 30 {
				a.history = a.history[:30]
			}
		}
	default:
	}
}
func (a *workspace) view(c *ui.Context) {
	if a.page < 0 || a.page >= len(pages) {
		a.page = 0
	}
	if !a.nativePulse && !a.closing {
		a.service(time.Now())
		if a.manualBusy() || a.monitorBusy() || a.library.scheduler.EnabledCount() > 0 {
			c.After(100 * time.Millisecond)
		}
	}
	a.shortcuts(c)
	if !c.Preferences().HighContrast {
		c.SetTheme(workspaceTheme(c.Theme(), a.prefs.Theme))
	}
	t := c.Theme()
	ui.Row(c).Fill().AlignItems(ui.Stretch).Background(t.Background).Children(func() {
		a.sidebar(c)
		ui.Column(c.Key("main")).Grow(1).MinWidth(0).Gap(0).Children(func() {
			a.header(c)

			switch a.page {
			case 0:
				a.diagnostics(c)
			case 1:
				if a.library.store != nil {
					a.persistentHistory(c)
				} else {
					a.historyView(c)
				}
			case 10:
				a.monitorView(c)
			case 11:
				a.routeView(c)
			case 12:
				a.transferView(c)
			case 13:
				a.ipView(c)
			case 14:
				a.settingsView(c)
			case analysisPage:
				a.analysisView(c)
			case sessionPage:
				a.sessionView(c)
			case 3:
				a.connectivity(c)
			case 4:
				a.dnsView(c)
			case 5, 6, 7, 8, 9:
				a.advancedView(c, a.page)
			case 2:
				ui.Scroll(c).Grow(1).Padding(24).Gap(16).Children(func() {
					ui.Row(c).AlignItems(ui.Center).Gap(14).Children(func() {
						ui.Column(c).Size(58, 58).Radius(16).Background(t.Accent).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
							ui.Icon(c, brandIcon).FontSize(34).TextColor(t.AccentText)
						})
						ui.Column(c).Gap(3).Children(func() {
							ui.Text(c, "NetScope").FontSize(22).Bold()
							ui.Text(c, a.tr("Local-first network diagnostics")).FontSize(12).TextColor(t.TextMuted)
							ui.Text(c, "v"+appVersion).FontSize(10).TextColor(t.TextMuted)
						})
					})
					ui.Text(c, a.tr("DNS, TCP, TLS and HTTP/1.1 are measured on a direct connection. TLS certificates are verified. No redirect or response body is fetched; any valid HTTP status proves a response, not application health."))
					ui.Text(c, a.tr("Explicit HTTP/HTTPS/SOCKS5 proxies are supported in protocol inspectors; no system settings changes or telemetry. Local SQLite history and opt-in in-app monitoring are available. A connection diagnostic has a 15-second deadline; repeated probes have per-attempt deadlines. ICMP uses the native ping command on macOS, Linux and Windows. Windows system route tracing uses tracert.exe; native raw-socket tracing is disabled there."))
					ui.Text(c, a.tr("Use only endpoints you are authorized to test. Avoid URLs containing sensitive path or query values."))
					ui.Text(c, a.tr("F6 History · F7 Monitor · F8 Settings")).FontSize(12).TextColor(t.TextMuted)
				})
			}
			a.statusBar(c)
		})
	})
	a.commandView(c)
	a.shortcutGuide(c)
	a.definitionDialog(c)
}
func (a *workspace) diagnostics(c *ui.Context) {
	t := c.Theme()
	ui.Scroll(c.Key("diagnostics-scroll")).Grow(1).Padding(pageInset).Gap(sectionGap).Children(func() {
		ui.Column(c).Padding(16).Gap(12).Radius(10).Background(t.Surface).Border(1, t.Border).Children(func() {
			ui.Text(c, a.tr("TARGET")).FontSize(11).Bold().TextColor(t.TextMuted)
			ui.Row(c).Gap(10).Children(func() {
				submit := ui.TextInput(c.Key("target"), &a.target).Label(a.tr("Target URL")).Placeholder(a.tr("example.com or https://host:443")).MaxLength(4096).Grow(1).Disabled(a.anyBusy()).Submitted()
				if a.running {
					if ui.Button(c.Key("cancel"), a.tr("Cancel")).Disabled(a.canceling).Clicked() {
						a.cancelDiagnostic()
					}
				} else {
					clicked := ui.PrimaryButton(c.Key("run"), a.tr("Run diagnostic")).Disabled(a.anyBusy() || a.closing).Clicked()
					if clicked || (submit && !a.anyBusy() && !a.closing) {
						a.start()
					}
				}
			})
			ui.Row(c).Gap(12).Children(func() {
				ui.Text(c, a.tr("Address family")).FontSize(12).TextColor(t.TextMuted)
				ui.Segmented(c.Key("family"), &a.family, a.tr("Auto"), a.tr("IPv4"), a.tr("IPv6")).Label(a.tr("Address family")).Disabled(a.anyBusy())
				ui.Spacer(c)
				ui.Text(c, a.tr("15 s timeout")).FontSize(11).TextColor(t.TextMuted)
			})
			if a.message != "" {
				ui.Text(c, a.tr(a.message)).FontSize(12).TextColor(t.TextMuted)
			}
		})
		if a.running {
			ui.Column(c).Padding(28).Gap(10).Radius(10).Border(1, t.Border).Children(func() {
				ui.Text(c, a.tr("Running diagnostic…")).FontSize(17).Bold()
				ui.Text(c, a.tr("Resolving the target, connecting and reading response headers. You can cancel at any time.")).TextColor(t.TextMuted)
			})
		} else if a.report == nil {
			ui.Column(c).Padding(28).Gap(8).Radius(10).Border(1, t.Border).Children(func() {
				ui.Text(c, a.tr("Ready to diagnose")).FontSize(18).Bold()
				ui.Text(c, a.tr("Enter a host or URL to measure DNS resolution, TCP connection, TLS handshake and HTTP response headers.")).TextColor(t.TextMuted)
			})
		} else {
			a.reportView(c, *a.report)
		}
	})
}
func (a *workspace) reportView(c *ui.Context, r diagnostic.Report) {
	t := c.Theme()
	ui.Row(c).Gap(8).Children(func() {
		ui.Textf(c, a.tr("%s · %s · %s"), r.Target, r.FamilyLabel(), r.Started.Format("15:04:05")).Grow(1).MinWidth(0).FontSize(12).TextColor(t.TextMuted)
		if ui.Button(c, a.tr("Related evidence")).Clicked() {
			a.openAnalysis("Diagnostics", r.Target)
		}
	})
	ui.Row(c).Gap(12).Children(func() {
		values := []string{r.Address, r.Total.Round(time.Millisecond).String(), "—"}
		if r.Address == "" {
			values[0] = "Not connected"
		}
		if r.StatusCode > 0 {
			values[2] = fmt.Sprint(r.StatusCode)
		}
		for i, label := range []string{"REMOTE ADDRESS", "TOTAL ELAPSED", "HTTP STATUS"} {
			ui.Column(c.Key(label)).Grow(1).MinWidth(0).Padding(12).Gap(7).Radius(cardRadius).Background(t.Surface).Border(1, t.Border).Children(func() {
				ui.Text(c, a.tr(label)).FontSize(10).Bold().TextColor(t.TextMuted)
				ui.Text(c, a.tr(values[i])).FontSize(16).Bold().FontFeatures("tnum")
			})
		}
	})
	ui.Row(c).Children(func() {
		ui.Text(c, a.tr("Connection stages")).FontSize(17).Bold()
		ui.Spacer(c)
		if ui.Button(c, a.tr("Copy report")).Clicked() {
			a.copyText(c, r.Text())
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
					color := statusColor(t, s.State)
					ui.Text(c, a.tr(s.State)).FontSize(11).Bold().TextColor(color)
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
	ui.Text(c, a.tr("HTTP time is request write + response headers, not body transfer or exact TTFB.")).FontSize(11).TextColor(t.TextMuted)
}
func (a *workspace) historyView(c *ui.Context) {
	t := c.Theme()
	ui.Scroll(c.Key("history-scroll")).Grow(1).Padding(pageInset).Gap(sectionGap).Children(func() {
		if a.library.problem != "" {
			ui.Text(c, a.tr("Local database unavailable")).FontSize(16).Bold().TextColor(t.Warning)
			ui.Text(c, a.tr("Check local storage in Settings. Temporary reports are never written back.")).FontSize(12).TextColor(t.TextMuted)
			if ui.Button(c, a.tr("Open settings")).Clicked() {
				a.navigate(14)
			}
		}
		if a.library.historyDisabled {
			ui.Text(c, a.tr("History off")).FontSize(12).TextColor(t.TextMuted)
			return
		}
		ui.Row(c).Children(func() {
			ui.Textf(c, a.tr("%d / 30 runs"), len(a.history)).Bold()
			ui.Spacer(c)
			if ui.Button(c, a.tr("Clear history")).Disabled(len(a.history) == 0).Clicked() {
				a.history = nil
			}
		})
		if len(a.history) == 0 {
			ui.Text(c, a.tr("No runs yet. Start a diagnostic to build session history.")).TextColor(t.TextMuted)
		}
		for i, r := range a.history {
			ui.Row(c.Key(fmt.Sprintf("history-%d", i))).Padding(12).Gap(10).Radius(8).Background(t.Surface).Border(1, t.Border).Children(func() {
				ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
					ui.Text(c, r.Target).Bold().SingleLine()
					ui.Textf(c, a.tr("%s · %s · %s"), r.Started.Format("15:04:05"), r.FamilyLabel(), r.Total.Round(time.Millisecond)).FontSize(11).TextColor(t.TextMuted)
				})
				if ui.Button(c, a.tr("View report")).Disabled(a.running).Clicked() {
					copy := r
					a.report = &copy
					a.navigate(0)
				}
			})
		}
	})
}
func main() {
	app := mygo.App
	app.SetName("NetScope")
	state := &workspace{target: "example.com", tools: toolState{host: "example.com", port: "443", dnsHost: "example.com"}}
	dir, err := journal.DataDir()
	if err != nil {
		log.Print(err)
		return
	}
	lock, err := journal.AcquireInstance(dir)
	if err != nil {
		log.Print(err)
		return
	}
	defer lock.Close()
	state.openLocalData(dir)
	defer state.closeLocalData()
	state.tools.onComplete = state.library.recordTools
	state.advanced.onReport = state.library.recordProtocol
	app.WhenReady(func() {
		app.SetMenu(mygo.NewMenu([]*mygo.MenuItem{{Role: mygo.RoleAppMenu}, {Role: mygo.RoleEditMenu}, {Role: mygo.RoleWindowMenu}}))
		state.nativePulse = true
		w := mygo.NewWindow(mygo.WindowOptions{Title: "NetScope", Width: 1050, Height: 720, MinWidth: 800, MinHeight: 560, Content: ui.View(state.view)})
		stopPulse := state.startPulse(w)
		w.OnClosed(func() { stopPulse(); state.shutdown(); app.Quit() })
	})
	app.OnQuit(state.shutdown)
	if err := app.Run(); err != nil {
		log.Print(err)
	}
	state.shutdown()
}
