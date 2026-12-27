package main

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"netscope/internal/diagnostic"
	"netscope/internal/journal"
	"netscope/internal/monitor"
	"netscope/internal/probe"
	"netscope/internal/protocol"
)

type libraryState struct {
	store                          *journal.Store
	db                             *journalWorker
	reloading                      bool
	refreshPending, refreshAgain   bool
	retentionPending, clearPending bool
	refreshGeneration              uint64
	taskPending                    bool
	monitorScroll                  ui.ScrollState
	monitorJump, monitorQuery      string
	monitorFilter                  int
	scheduler                      monitor.Scheduler
	tasks                          []journal.Task
	selectedTask                   int64
	latest                         map[int64]journal.Record
	series                         []journal.Record
	trendRange, trendIndex         int
	trendWindow                    chartWindow
	historyState
	// A completed export is independent of the current filters and page.
	exportPath                     string
	exportCount                    int
	summaryReceipt                 bool
	retentionChoice, days          int
	name, target, interval, slow   string
	kind                           int
	confirmClear                   bool
	confirmRetention               int
	notice, problem, monitorNotice string
	dirty                          bool
	historyDisabled                bool
	expiredSessionIDs              []string
	nextPrune                      time.Time
	nextRefresh                    time.Time
}

func dbContext() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 2*time.Second)
}
func (a *workspace) manualBusy() bool {
	return a.sessions.busy || a.running || a.tools.busy || a.advanced.busy || a.network.busy || a.storageBusy() || a.library.reloading || a.library.db.WritesPending() > 0
}
func (a *workspace) monitorBusy() bool { return a.library.scheduler.Active() != 0 }
func (a *workspace) anyBusy() bool     { return a.manualBusy() || a.monitorBusy() }
func (l *libraryState) attachStore(s *journal.Store) {
	if l.db == nil || l.store != s {
		l.closeDB()
		if s != nil {
			l.db = newJournalWorker(s)
			// The SQLite revision used by export and cleanup covers all tables.
			// Refresh on the next history visit even after a settings, preset
			// or session write. Rolled-back writes can also advance total_changes.
			l.db.onWrite = func() { l.dirty = true }
		} else {
			l.db = nil
		}
	}
	l.store = s
	l.interval = "60"
	l.slow = "1000"
	l.dirty = true
	l.nextPrune = time.Now().Add(time.Hour)
}

func (l *libraryState) init(s *journal.Store) {
	l.attachStore(s)
	if s == nil {
		return
	}
	ctx, cancel := dbContext()
	defer cancel()
	var e error
	l.tasks, e = s.Tasks(ctx)
	if e != nil {
		l.problem = e.Error()
		return
	}
	l.days, e = s.Retention(ctx)
	if e != nil {
		l.problem = e.Error()
		return
	}
	for i, n := range []int{7, 30, 90} {
		if n == l.days {
			l.retentionChoice = i
		}
	}
	if len(l.tasks) > 0 {
		l.selectedTask = l.tasks[0].ID
	}
	l.refreshSync()
}
func (l *libraryState) closeDB() {
	if l.db != nil {
		l.db.Close()
	}
}

type libraryInitSnapshot struct {
	tasks []journal.Task
	days  int
	prefs journal.Preferences
}

func (l *libraryState) initAsync(store *journal.Store, done func(journal.Preferences, error)) {
	l.attachStore(store)
	if store == nil {
		if done != nil {
			done(journal.DefaultPreferences(), errors.New("local database unavailable"))
		}
		return
	}
	job := journalJob{kind: "reload workspace after restore", timeout: 8 * time.Second, run: func(ctx context.Context, s *journal.Store) (any, error) {
		tasks, e := s.Tasks(ctx)
		if e != nil {
			return nil, e
		}
		days, e := s.Retention(ctx)
		if e != nil {
			return nil, e
		}
		prefs, e := s.Preferences(ctx)
		if e != nil {
			return nil, e
		}
		return libraryInitSnapshot{tasks: tasks, days: days, prefs: prefs}, nil
	}}
	job.apply = func(value any, e error) {
		if e != nil {
			l.fail(e)
			if done != nil {
				done(journal.DefaultPreferences(), e)
			}
			return
		}
		v, ok := value.(libraryInitSnapshot)
		if !ok {
			err := errors.New("invalid restored workspace snapshot")
			l.fail(err)
			if done != nil {
				done(journal.DefaultPreferences(), err)
			}
			return
		}
		l.tasks = v.tasks
		l.days = v.days
		for i, n := range []int{7, 30, 90} {
			if n == l.days {
				l.retentionChoice = i
			}
		}
		if len(l.tasks) > 0 {
			l.selectedTask = l.tasks[0].ID
		}
		l.refresh()
		if done != nil {
			done(v.prefs, nil)
		}
	}
	if e := l.db.submitOrError(job); e != nil {
		l.fail(e)
		if done != nil {
			done(journal.DefaultPreferences(), e)
		}
	}
}
func (l *libraryState) fail(e error) {
	if e != nil {
		l.problem = e.Error()
	}
}
func (l *libraryState) save(records []journal.Record) error {
	if l.store == nil || l.historyDisabled {
		return nil
	}
	if l.db == nil {
		return errors.New("local database worker unavailable")
	}
	snapshot := append([]journal.Record(nil), records...)
	monitorWrite := false
	for i := range snapshot {
		monitorWrite = monitorWrite || snapshot[i].TaskID > 0
		if snapshot[i].LatencyMS != nil {
			v := *snapshot[i].LatencyMS
			snapshot[i].LatencyMS = &v
		}
	}
	l.refreshGeneration++
	if l.refreshPending {
		l.refreshAgain = true
	}
	l.dirty = true
	job := journalJob{kind: "insert records", write: true, run: func(ctx context.Context, s *journal.Store) (any, error) {
		result, err := s.InsertWithResult(ctx, snapshot)
		return result.Removed.SessionIDs, err
	}}
	job.apply = func(v any, e error) {
		if e != nil {
			if monitorWrite {
				l.scheduler.PauseAll()
				l.monitorNotice = "Monitors paused because an observation could not be saved"
			}
			l.fail(e)
			return
		}
		l.expiredSessionIDs = append(l.expiredSessionIDs, v.([]string)...)
		l.confirmClear = false
		l.dirty = true
	}
	if e := l.db.submitOrError(job); e != nil {
		l.fail(e)
		return e
	}
	return nil
}

var kinds = append([]string{""}, journal.ObservationKinds()...)
var states = []string{"", "OK", "Failed", "Partial", "Canceled", "Unavailable"}

func (l *libraryState) refresh() {
	if l.store == nil || l.db == nil {
		return
	}
	l.refreshGeneration++
	if l.refreshPending {
		l.refreshAgain = true
		return
	}
	l.refreshPending = true
	generation := l.refreshGeneration
	filter := l.filter()
	selected := l.selectedTask
	l.nextRefresh = time.Now().Add(2 * time.Second)
	job := journalJob{kind: "history snapshot", timeout: 5 * time.Second, run: func(ctx context.Context, s *journal.Store) (any, error) {
		return readLibrary(ctx, s, filter, selected)
	}}
	job.apply = func(value any, e error) {
		l.refreshPending = false
		if generation != l.refreshGeneration || l.refreshAgain || selected != l.selectedTask {
			l.refreshAgain = false
			l.refresh()
			return
		}
		if e != nil {
			l.fail(e)
			l.dirty = true
			l.nextRefresh = time.Now().Add(5 * time.Second)
			return
		}
		snapshot, ok := value.(libraryRefreshSnapshot)
		if !ok {
			l.fail(errors.New("invalid history snapshot"))
			return
		}
		l.applyRefresh(snapshot)
	}
	if e := l.db.submitOrError(job); e != nil {
		l.refreshPending = false
		l.fail(e)
		l.nextRefresh = time.Now().Add(2 * time.Second)
	}
}

func (l *libraryState) addTask() {
	if l.taskPending || l.store == nil {
		return
	}
	interval, e := strconv.Atoi(strings.TrimSpace(l.interval))
	if e != nil {
		l.monitorNotice = "Invalid interval"
		return
	}
	slow, e := strconv.Atoi(strings.TrimSpace(l.slow))
	if e != nil {
		l.monitorNotice = "Invalid slow threshold"
		return
	}
	t, e := monitor.Validate(journal.Task{Name: l.name, Kind: []string{"TCP", "HTTP"}[l.kind], Target: l.target, IntervalSec: interval, SlowMS: slow})
	if e != nil {
		l.monitorNotice = e.Error()
		return
	}
	l.taskPending = true
	job := journalJob{kind: "add monitor", write: true, run: func(ctx context.Context, s *journal.Store) (any, error) { return s.AddTask(ctx, t) }}
	job.apply = func(value any, e error) {
		l.taskPending = false
		if e != nil {
			l.fail(e)
			return
		}
		id, ok := value.(int64)
		if !ok {
			l.fail(errors.New("invalid monitor ID"))
			return
		}
		t.ID = id
		l.tasks = append(l.tasks, t)
		l.selectedTask = id
		l.series = nil
		l.trendIndex = 0
		l.trendWindow.reset()
		l.name = ""
		l.target = ""
		l.monitorQuery, l.monitorFilter = "", allMonitors
		l.revealMonitor(id)
		l.monitorNotice = "Monitor added (paused)"
		l.dirty = true
	}
	if e := l.db.submitOrError(job); e != nil {
		l.taskPending = false
		l.fail(e)
	}
}
func (l *libraryState) recordDiagnostic(r diagnostic.Report) {
	state := "OK"
	notes := []string{}
	for _, s := range r.Steps {
		if s.State == "Failed" || s.State == "Timeout" {
			state = "Failed"
		} else if s.State == "Canceled" {
			state = "Canceled"
		}
		notes = append(notes, fmt.Sprintf("%s %s %.2f ms", s.Name, s.State, float64(s.Duration)/float64(time.Millisecond)))
	}
	if r.StatusCode == 0 && state == "OK" {
		state = "Unavailable"
	}
	record := journal.Record{At: r.Started, Kind: "Diagnostics", Target: r.Target, Route: r.FamilyLabel(), State: state, LatencyMS: journal.MS(r.Total), HTTPStatus: r.StatusCode, Note: strings.Join(notes, " · "), Attempts: 1}
	if state == "OK" {
		record.Success = 1
	}
	l.save([]journal.Record{record})
}
func (l *libraryState) recordTools(s *toolState, err error) {
	if s.job == 3 && s.hold != nil {
		r := s.hold
		attempts, success := 0, 0
		if r.Attempted {
			attempts = 1
		}
		if r.Connected {
			success = 1
		}
		l.save([]journal.Record{{Kind: "TCP Hold", Target: net.JoinHostPort(r.Host, strconv.Itoa(r.Port)), Route: string(r.Family), State: journal.State(r.State), Attempts: attempts, Success: success, Note: fmt.Sprintf("%s; %d received bytes; observed %s", r.Outcome, r.Bytes, r.Observed) + fmt.Sprintf("; echo=%t %d/%d; sent %d bytes", r.Echo, r.EchoSuccess, r.EchoAttempts, r.SentBytes)}})
		return
	}
	now := time.Now()
	var records []journal.Record
	if s.job == 3 {
		for _, f := range []probe.Family{probe.V4, probe.V6, probe.Auto} {
			group := []probe.Sample{}
			for _, v := range s.samples {
				if v.Family == f {
					group = append(group, v)
				}
			}
			if len(group) == 0 {
				continue
			}
			stats := probe.Summarize(group)
			state := "OK"
			if stats.Attempted == 0 {
				state = "Unavailable"
			} else if stats.Success == 0 {
				state = "Failed"
			} else if stats.Failures > 0 || stats.Excluded > 0 {
				state = "Partial"
			}
			if errors.Is(err, context.Canceled) {
				state = "Canceled"
			}
			target := s.config.Host
			if s.config.Kind == probe.TCP {
				target = fmt.Sprintf("%s port %d", target, s.config.Port)
			}
			r := journal.Record{At: now, Kind: string(s.config.Kind), Target: target, Route: string(f), State: state, Attempts: stats.Attempted, Success: stats.Success, Note: fmt.Sprintf("Excluded %d; confirmed echo %d/%d; confirmed Echo only", stats.Excluded, stats.EchoReceived, stats.EchoSent)}
			if stats.HasRTT {
				r.Note += fmt.Sprintf("; P95 %.2f ms", float64(stats.P95)/float64(time.Millisecond))
				r.LatencyMS = journal.MS(stats.Mean)
			}
			records = append(records, r)
		}
		if len(records) == 0 {
			state := "Unavailable"
			if errors.Is(err, context.Canceled) {
				state = "Canceled"
			} else if err != nil {
				state = "Failed"
			}
			records = append(records, journal.Record{At: now, Kind: string(s.config.Kind), Target: s.config.Host, Route: string(s.config.Family), State: state, Note: "No sample observations"})
		}
	} else {
		if len(s.records) == 0 && err != nil {
			state := "Failed"
			if errors.Is(err, context.Canceled) {
				state = "Canceled"
			}
			records = append(records, journal.Record{At: now, Kind: "DNS", Target: s.query, Route: "", State: state, Note: "No completed DNS observations"})
		}
		for _, v := range s.records {
			state := journal.State(v.State)
			if v.State == "No data" || v.State == "Alias only" {
				state = "Partial"
			}
			at := v.Started
			if at.IsZero() {
				at = now
			}
			r := journal.Record{At: at, Kind: "DNS", Target: s.query, Route: v.Resolver, State: state, LatencyMS: journal.MS(v.Duration), Attempts: 1, Note: fmt.Sprintf("%s · %s · %d record(s)", v.Type, v.State, len(v.Records))}
			if v.Round > 0 {
				r.Note += fmt.Sprintf(" · round %d · endpoint %d", v.Round, v.Endpoint)
			}
			if v.DNSSEC != nil {
				r.Note += " · " + v.DNSSEC.Text()
			}
			if state == "OK" {
				r.Success = 1
			}
			records = append(records, r)
		}
	}
	l.save(records)
}
func (l *libraryState) recordProtocol(page int, r protocol.Report) {
	kind := string(r.Mode)
	if page == 7 {
		kind = "Proxy"
	}
	state := journal.State(r.State)
	note := fmt.Sprintf("%s · %s · %d bytes · %d events · reused=%t", r.State, r.HTTPVersion, r.Bytes, len(r.Events), r.Reused)
	if r.Reads.Count > 0 {
		note += fmt.Sprintf(" · reads=%d · first read %.2f ms · tail %.2f ms", r.Reads.Count, float64(r.Reads.First)/float64(time.Millisecond), float64(r.Reads.Tail)/float64(time.Millisecond))
		if r.Reads.Count > 1 {
			note += fmt.Sprintf(" · max read gap %.2f ms", float64(r.Reads.MaxGap)/float64(time.Millisecond))
		}
	}
	if q := r.QUIC; q != nil {
		note += fmt.Sprintf(" · QUIC srtt %.2f ms · packets sent %d · declared lost %d", float64(q.SmoothedRTT)/float64(time.Millisecond), q.PacketsSent, q.PacketsLost)
	}
	// r.Error is classified by protocol, not copied from upstream bodies or URL errors.
	if r.Error != "" {
		note += " · " + r.Error
	}
	at := r.Started
	if at.IsZero() {
		at = time.Now()
	}
	rec := journal.Record{At: at, Kind: kind, Target: r.Target, Route: r.Route, State: state, LatencyMS: journal.MS(r.Total), HTTPStatus: r.Status, Attempts: 1, Note: note}
	if state == "OK" {
		rec.Success = 1
	}
	l.save([]journal.Record{rec})
}
func (a *workspace) monitorView(c *ui.Context) {
	l := &a.library
	t := c.Theme()
	if l.store != nil && (l.monitorNotice != "" || l.problem != "") {
		a.monitorFeedback(c)
	}
	scroll := ui.Scroll(c.Key("monitor-scroll")).TrackScroll(&l.monitorScroll)
	show := func(item ui.Element, key string) {
		if l.monitorJump == key {
			item.ScrollIntoView(ui.ScrollIntoViewOptions{Block: ui.ScrollStart})
			l.monitorJump = ""
		}
	}
	scroll.Grow(1).Padding(pageInset).Gap(sectionGap).Children(func() {
		if l.store == nil {
			ui.Text(c, a.tr("Monitoring unavailable: local database not open.")).Bold()
			ui.Text(c, l.problem).TextColor(t.TextMuted)
			if ui.Button(c, a.tr("Open settings")).Clicked() {
				a.navigate(14)
				a.settings.jumpToBackup = true
			}
			return
		}
		ui.Row(c).Gap(8).Wrap().Children(func() {
			for _, v := range []struct {
				n string
				v int
			}{{"CONFIGURED", len(l.tasks)}, {"ENABLED", l.scheduler.EnabledCount()}, {"RUNNING", boolInt(a.monitorBusy())}} {
				ui.Column(c.Key(v.n)).Grow(1).MinWidth(90).Padding(12).Gap(4).Radius(8).Background(t.Surface).Border(1, t.Border).Children(func() {
					ui.Text(c, a.tr(v.n)).FontSize(10).TextColor(t.TextMuted)
					ui.Textf(c, a.tr("%d"), v.v).FontSize(22).Bold()
				})
			}
		})
		ui.Row(c).Gap(8).Wrap().AlignItems(ui.Center).Children(func() {
			ui.Text(c, a.tr("Monitors")).FontSize(17).Bold()
			ui.Spacer(c)
			if a.monitorBusy() && ui.Button(c, a.tr("Locate running")).Clicked() {
				l.revealScheduledMonitor()
			}
			if len(l.tasks) > 0 && ui.Button(c, a.tr("New monitor…")).Disabled(l.taskPending || len(l.tasks) >= journal.MaxTasks || a.storageBusy()).Clicked() {
				l.monitorJump = "add"
			}
			if ui.Button(c, a.tr("Pause all")).Tooltip(a.tr("Includes monitors outside the current filter.")).Disabled(l.scheduler.EnabledCount() == 0).Clicked() {
				l.scheduler.PauseAll()
			}
		})
		ui.Text(c, a.tr("Paused on startup · single active observation · only while this app is open.")).FontSize(11).TextColor(t.TextMuted)
		if l.historyDisabled {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, a.tr("Monitoring is disabled while history saving is off.")).FontSize(12).TextColor(t.Warning).Grow(1).MinWidth(0)
				if ui.Button(c, a.tr("Open settings")).Clicked() {
					a.openPrivacy()
				}
			})
		}
		a.monitorFiltersView(c)
		if len(l.tasks) == journal.MaxTasks {
			ui.Text(c, a.tr("Monitor limit reached")).FontSize(12).TextColor(t.Warning)
		}
		shown := 0
		selectedShown := false
		for _, task := range l.tasks {
			if !l.matchesMonitor(task) {
				continue
			}
			shown++
			selectedShown = selectedShown || l.selectedTask == task.ID
			key := fmt.Sprintf("task-%d", task.ID)
			card := ui.Column(c.Key(key)).Padding(12).Gap(7).Background(t.Surface).Border(1, t.Border).Radius(cardRadius)
			show(card, key)
			card.Children(func() {
				ui.Row(c).Gap(8).Children(func() {
					ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
						ui.Text(c, task.Name).Bold().SingleLine().Tooltip(task.Name)
						ui.Text(c, task.Kind+" · "+task.Target).FontSize(11).SingleLine().TextColor(t.TextMuted).Tooltip(task.Target)
					})
					status := "Paused"
					if l.scheduler.Enabled(task.ID) {
						status = "Enabled"
					}
					if l.scheduler.Active() == task.ID {
						status = "Running"
						if !l.scheduler.Enabled(task.ID) {
							status = "Canceling…"
						}
					}
					ui.Text(c, a.tr(status)).FontSize(11).Bold().TextColor(statusColor(t, status))
					if l.scheduler.Enabled(task.ID) {
						if ui.Button(c, a.tr("Pause")).Clicked() {
							l.scheduler.Pause(task.ID)
						}
					} else if ui.Button(c, a.tr("Resume")).Disabled(l.scheduler.Active() == task.ID || l.historyDisabled || l.taskPending || a.settings.saving || a.storageBusy() || l.reloading).Clicked() {
						l.scheduler.Resume(task, time.Now())
					}
				})
				if last, ok := l.latest[task.ID]; ok {
					latency := "—"
					if last.LatencyMS != nil {
						latency = fmt.Sprintf("%.2f ms", *last.LatencyMS)
					}
					ui.Textf(c, a.tr("Last: %s · %s · %s"), a.tr(last.State), latency, last.At.Local().Format("01-02 15:04:05")).FontSize(11).TextColor(t.TextMuted)
					if last.Anomaly != "" {
						ui.Text(c, a.tr(last.Anomaly)).FontSize(11).Bold()
					}
				} else {
					ui.Text(c, a.tr("Last: not observed")).FontSize(11).TextColor(t.TextMuted)
				}
				ui.Row(c).Gap(8).Wrap().Children(func() {
					ui.Textf(c, a.tr("%ds interval · slow ≥ %dms"), task.IntervalSec, task.SlowMS).FontSize(11).TextColor(t.TextMuted)
					if due, ok := l.scheduler.Next(task.ID); ok && l.scheduler.Active() != task.ID {
						ui.Textf(c, a.tr("Next %s"), due.Format("15:04:05")).FontSize(11).TextColor(t.TextMuted)
					}
					ui.Spacer(c)
					if ui.Button(c, a.tr("View history")).Disabled(a.storageBusy() || l.taskPending).Clicked() {
						a.showMonitorHistory(task)
					}
					if ui.Button(c, a.tr("Trend")).Disabled(a.storageBusy()).Clicked() {
						l.series = nil
						l.selectedTask = task.ID
						selectedShown = true
						l.monitorJump = "trend"
						l.trendIndex = 0
						l.trendWindow.reset()
						l.dirty = true
						l.refresh()
					}
					disabled := !a.canEditTask(task)
					if ui.Button(c, a.tr("Edit")).Disabled(disabled).Tooltip(a.tr("Pause this monitor before editing or removing it.")).Clicked() {
						a.editTask(task, false)
					}
					if ui.Button(c, a.tr("Remove")).Disabled(disabled).Tooltip(a.tr("Pause this monitor before editing or removing it.")).Clicked() {
						a.editTask(task, true)
					}
				})
			})
		}
		if len(l.tasks) == 0 {
			ui.Text(c, a.tr("No monitors. Add an authorized target below.")).FontSize(12).TextColor(t.TextMuted)
		} else if shown == 0 {
			ui.Text(c, a.tr("No matching monitors")).FontSize(12).TextColor(t.TextMuted)
		}
		if l.selectedTask > 0 && selectedShown {
			a.monitorTrend(c)
		}
		add := ui.Column(c.Key("monitor-form")).Padding(14).Gap(9).Radius(cardRadius).Background(t.Surface).Border(1, t.Border)
		show(add, "add")
		add.Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, a.tr("Add monitor")).FontSize(16).Bold().Grow(1)
				if len(l.tasks) > 0 && ui.Button(c.Key("form-return"), a.tr("Back to top")).Clicked() {
					l.monitorScroll.Y = 0
				}
			})
			locked := l.taskPending || a.storageBusy() || l.reloading
			ui.TextInput(c.Key("monitor-name"), &l.name).Label(a.tr("Monitor name")).Placeholder(a.tr("Name")).MaxLength(80).Disabled(locked)
			ui.Row(c).Gap(8).Children(func() {
				ui.Segmented(c.Key("monitor-kind"), &l.kind, a.tr("TCP"), a.tr("HTTP")).Label(a.tr("Monitor kind")).Disabled(locked)
				ph := "host:443"
				if l.kind == 1 {
					ph = "https://host/health"
				}
				ui.TextInput(c.Key("monitor-target"), &l.target).Label(a.tr("Monitor target")).Placeholder(ph).MaxLength(1024).Grow(1).Disabled(locked)
			})
			ui.Row(c).Gap(8).Wrap().Children(func() {
				ui.Text(c, a.tr("Interval (s)")).FontSize(11)
				ui.TextInput(c.Key("monitor-interval"), &l.interval).Label(a.tr("Interval in seconds")).Width(80).MaxLength(4).Disabled(locked)
				ui.Text(c, a.tr("Slow (ms)")).FontSize(11)
				ui.TextInput(c.Key("monitor-slow"), &l.slow).Label(a.tr("Slow threshold in milliseconds")).Width(80).MaxLength(5).Disabled(locked)
				ui.Spacer(c)
				if ui.PrimaryButton(c, a.tr("Add paused monitor")).Disabled(len(l.tasks) >= journal.MaxTasks || locked).Clicked() {
					l.addTask()
				}
			})
			ui.Text(c, a.tr("30–3600 s · HTTP GET headers, 200–399 accepted · no query, proxy or credentials. Task URL is saved locally.")).FontSize(11).TextColor(t.TextMuted)
		})
	})
}

func (a *workspace) monitorFeedback(c *ui.Context) {
	l, t := &a.library, c.Theme()
	ui.Row(c.Key("monitor-feedback")).Gap(10).AlignItems(ui.Center).Padding(8, pageInset).Background(t.Surface).Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
			if l.monitorNotice != "" {
				ui.Text(c, a.tr(l.monitorNotice)).FontSize(12).Bold()
			}
			if l.problem != "" {
				ui.Text(c, a.tr("Local storage")+" · "+a.tr(l.problem)).FontSize(11).SingleLine().TextColor(t.Danger).Tooltip(l.problem)
			}
		})
		if l.problem != "" && ui.Button(c, a.tr("Open settings")).Clicked() {
			a.navigate(14)
			a.settings.jumpToBackup = true
		}
		if l.monitorNotice != "" && ui.Button(c, a.tr("Dismiss notice")).Clicked() {
			l.monitorNotice = ""
		}
	})
}
func boolInt(v bool) int {
	if v {
		return 1
	}
	return 0
}
func (a *workspace) monitorTrend(c *ui.Context) {
	l := &a.library
	t := c.Theme()
	title := "Monitor trend"
	interval := 60 * time.Second
	for _, task := range l.tasks {
		if task.ID == l.selectedTask {
			title = fmt.Sprintf(a.tr("%s · trend"), task.Name)
			interval = time.Duration(task.IntervalSec) * time.Second
		}
	}
	series := append([]journal.Record(nil), l.series...)
	sort.SliceStable(series, func(i, j int) bool { return series[i].At.Before(series[j].At) })
	limit := []int{120, 60, 20}[l.trendRange]
	if len(series) > limit {
		series = series[len(series)-limit:]
	}
	l.trendIndex = selectedIndex(l.trendIndex, len(series))
	panel := ui.Column(c.Key("trend-panel")).Padding(12).Gap(8).Radius(9).Border(1, t.Border)
	if l.monitorJump == "trend" {
		panel.ScrollIntoView(ui.ScrollIntoViewOptions{Block: ui.ScrollStart})
		l.monitorJump = ""
	}
	panel.Children(func() {
		ui.Row(c).Gap(8).Wrap().Children(func() {
			ui.Text(c, a.tr(title)).FontSize(16).Bold()
			ui.Spacer(c)
			if len(l.tasks) > 1 && ui.Button(c.Key("trend-return"), a.tr("Back to monitors")).Clicked() {
				l.monitorScroll.Y = 0
			}
			if ui.Segmented(c.Key("trend-range"), &l.trendRange, "120", "60", "20").Label(a.tr("Observation window")).Changed() {
				l.trendIndex = 0
				l.trendWindow.reset()
			}
		})
		total, ok := 0, 0
		sum, top := 0.0, 1.0
		n := 0
		for _, r := range series {
			if r.State == "OK" || r.State == "Failed" {
				total++
				if r.State == "OK" {
					ok++
				}
			}
			if r.State == "OK" && r.LatencyMS != nil {
				v := *r.LatencyMS
				sum += v
				n++
				top = math.Max(top, v)
			}
		}
		availability, avg := "—", "—"
		if total > 0 {
			availability = fmt.Sprintf("%.1f%%", 100*float64(ok)/float64(total))
		}
		if n > 0 {
			avg = fmt.Sprintf("%.2f ms", sum/float64(n))
		}
		ui.Textf(c, a.tr("Last %d observations · sample availability %s (%d/%d) · mean %s"), len(series), availability, ok, total, avg).FontSize(12)
		if len(series) == 0 {
			ui.Text(c, a.tr("No observations yet.")).FontSize(12).TextColor(t.TextMuted)
			return
		}
		start, end := series[0].At, series[len(series)-1].At
		duration := end.Sub(start)
		if duration <= 0 {
			duration = time.Millisecond
		}
		ui.Textf(c, a.tr("Latency 0–%.1f ms · time axis · gaps = failed / missing / long pause"), top).FontSize(11).TextColor(t.TextMuted)
		accent, border := t.Accent, t.Border
		a.chartWindowControls(c, "trend-window", &l.trendWindow)
		visible := []journal.Record{}
		xs := []float64{}
		for _, v := range series {
			if x, ok := l.trendWindow.project(float64(v.At.Sub(start)) / float64(duration)); ok {
				visible = append(visible, v)
				xs = append(xs, x)
			}
		}
		l.trendIndex = selectedIndex(l.trendIndex, len(visible))
		chart := ui.Box(c.Key("monitor-chart")).Height(145)
		if i, ok := chartPointer(chart, 54, 8, xs); ok {
			l.trendIndex = i
		}
		chosen := l.trendIndex
		chart.Draw(func(p *ui.Painter, r ui.Rect) {
			x0, y0 := r.X+54, r.Y+9
			w, h := r.W-62, r.H-32
			if w <= 0 || h <= 0 {
				return
			}
			for i := 0; i <= 4; i++ {
				y := y0 + h*float32(i)/4
				p.Line(x0, y, x0+w, y, 1, border)
				if i%2 == 0 {
					p.Text(r.X, y-5, fmt.Sprintf("%.1f", top*float64(4-i)/4), 10, t.TextMuted)
				}
			}
			prev := false
			var px, py float32
			var previousAt time.Time
			for i, v := range visible {
				x := x0 + w*float32(xs[i])
				if i == chosen {
					p.Line(x, y0, x, y0+h, 1, t.TextMuted)
				}
				if v.State != "OK" || v.LatencyMS == nil {
					prev = false
					p.FillPath((&ui.Path{}).Circle(x, y0+h+9, 3), statusColor(t, v.State))
					continue
				}

				y := y0 + h*(1-float32(*v.LatencyMS/top))
				if prev && v.At.Sub(previousAt) <= interval*2 {
					p.StrokePath((&ui.Path{}).MoveTo(px, py).LineTo(x, y), 1.5, accent)
				}
				radius := float32(2.5)
				if i == chosen {
					radius = 4.5
				}
				p.FillPath((&ui.Path{}).Circle(x, y, radius), accent)
				prev = true
				px, py = x, y
				previousAt = v.At
			}
		})
		ui.Row(c).Children(func() {
			lo, hi := l.trendWindow.bounds()
			ui.Text(c, start.Add(time.Duration(float64(duration)*lo)).Format("01-02 15:04:05")).FontSize(10).TextColor(t.TextMuted)
			ui.Spacer(c)
			ui.Text(c, start.Add(time.Duration(float64(duration)*hi)).Format("01-02 15:04:05")).FontSize(10).TextColor(t.TextMuted)
		})
		ui.Text(c, a.tr("Status dots below plot are non-RTT observations; no zero latency is inferred.")).FontSize(10).TextColor(t.TextMuted)
		a.chartStepper(c, "trend-stepper", &l.trendIndex, len(visible))
		if len(visible) > 0 {
			selected := visible[l.trendIndex]
			latency := "—"
			if selected.LatencyMS != nil {
				latency = fmt.Sprintf("%.2f ms", *selected.LatencyMS)
			}
			ui.Textf(c, "%s · %s · %s", selected.At.Local().Format("2006-01-02 15:04:05"), a.tr(selected.State), latency).FontSize(12).Bold()
			if selected.Anomaly != "" {
				ui.Text(c, a.tr(selected.Anomaly)).FontSize(11).TextColor(t.Warning)
			}
		} else {
			ui.Text(c, a.tr("No samples in this range")).FontSize(11).TextColor(t.TextMuted)
		}

		ui.Text(c, a.tr("Recent anomalies")).Bold().FontSize(12)
		shown := 0
		for i := len(series) - 1; i >= 0 && shown < 8; i-- {
			r := series[i]
			if r.Anomaly != "" {
				ui.Text(c, r.At.Local().Format("01-02 15:04")+" · "+a.tr(r.Anomaly)).FontSize(11)
				shown++
			}
		}
		if shown == 0 {
			ui.Text(c, a.tr("None in this window")).FontSize(11).TextColor(t.TextMuted)
		}
	})
}
func (a *workspace) libraryMessages(c *ui.Context) {
	t := c.Theme()
	l := &a.library
	if l.notice != "" {
		ui.Text(c, a.tr(l.notice)).FontSize(12).TextColor(t.TextMuted)
	}
	if l.problem != "" {
		ui.Text(c, a.tr("Local storage")+" · "+l.problem).FontSize(12).Bold().TextColor(t.Danger)
	}
}
func (a *workspace) persistentHistory(c *ui.Context) {
	l := &a.library
	t := c.Theme()
	a.historyControls(c)
	ui.Scroll(c.Key("persistent-history")).TrackScroll(&l.scroll).Grow(1).MinHeight(0).Padding(12, pageInset, pageInset, pageInset).Gap(10).Children(func() {
		if l.exportPath != "" && a.storage.kind != "export" {
			a.exportReceipt(c)
		}
		a.libraryMessages(c)
		if len(l.history.Records) == 0 {
			a.historyEmpty(c)
		}
		for _, r := range l.history.Records {
			ui.Column(c.Key(fmt.Sprintf("record-%d", r.ID))).Padding(10).Gap(5).Radius(8).Background(t.Surface).Border(1, t.Border).Children(func() {
				ui.Row(c).Gap(8).Children(func() {
					if l.removal.ids != nil {
						a.removalCheck(c, r)
					}
					ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
						ui.Text(c, a.tr(r.Kind)+" · "+r.Target).FontSize(12).Bold().SingleLine().Tooltip(r.Target)
						ui.Text(c, a.observationStamp(r, "01-02 15:04:05")).FontSize(10).TextColor(t.TextMuted).SingleLine()
					})
					a.observationStatus(c, r)
					latency := "—"
					if r.LatencyMS != nil {
						latency = fmt.Sprintf("%.2f ms", *r.LatencyMS)
					}
					ui.Text(c, latency).Width(83).FontSize(11)
					label := "Details"
					if l.selectedRecord == r.ID {
						label = "Hide"
					}
					if ui.Button(c, a.tr(label)).Clicked() {
						if l.selectedRecord == r.ID {
							l.selectedRecord = 0
						} else {
							l.selectedRecord = r.ID
						}
					}
				})
				if r.Anomaly != "" {
					ui.Text(c, a.tr(r.Anomaly)).FontSize(11).Bold()
				}
				if l.selectedRecord == r.ID {
					a.detailPanel(c, fmt.Sprintf("record-detail-%d", r.ID), func() {
						ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
							ui.Text(c, a.tr("Observation details")).FontSize(13).Bold().Grow(1)
							if l.removal.ids == nil && ui.Button(c, a.tr("Remove…")).TextColor(t.Danger).Disabled(!a.mayRemoveHistory()).Clicked() {
								a.reviewRemoval(r.ID)
							}
						})
						ui.Text(c, r.Target).FontSize(12)
						ui.Text(c, a.observationStamp(r, "2006-01-02 15:04:05 MST")).FontSize(11).TextColor(t.TextMuted)
						a.recordFacts(c, r)
						ui.Row(c).Gap(6).Wrap().Children(func() {
							if ui.Button(c, a.tr("Copy summary")).Clicked() {
								a.copyText(c, recordSummary(r))
							}
							if ui.Button(c, a.tr("Related evidence")).Disabled(recordHost(r.Kind, r.Target) == "").Clicked() {
								a.openAnalysisAt(r.Kind, r.Target, r.ID)
							}
							if l.removal.ids == nil && recordHost(r.Kind, r.Target) != "" {
								label, hint := a.tr("Set as A"), a.tr("Set baseline")
								if id := a.analysis.previousBaseline(r); id != 0 {
									label, hint = a.tr("Compare with A"), a.tr("Baseline")+" "+selectionID(id)
								}
								if ui.Button(c, label).Tooltip(hint).Disabled(a.storageBusy() || l.refreshPending || l.dirty).Clicked() {
									a.compareFromHistory(r)
								}
							}
							if ui.Button(c, a.tr("Copy target")).Clicked() {
								a.copyText(c, r.Target)
							}
						})
						if r.Note != "" {
							ui.Text(c, r.Note).FontSize(11).TextColor(t.TextMuted)
						}
					})
				}
			})
		}

	})
	if l.exportOpen {
		a.exportDialog(c)
	} else if l.datePicker.open {
		a.historyDateDialog(c)
	} else if l.retentionOpen {
		a.retentionDialog(c)
	} else if l.removal.open {
		a.removalDialog(c)
	}
}
