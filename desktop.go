package main

import (
	"errors"
	"runtime"
	"time"

	"github.com/egoist/mygo"
	_ "github.com/egoist/mygo/locales/zh-Hans"
	"github.com/egoist/mygo/ui"
	"netscope/internal/journal"
)

// Only open the workspace after owning its instance lock. Opening the history
// database itself can still fail, which has its own recovery UI in Settings.
type desktopProfile struct {
	state *workspace
	lock  *journal.Instance
	err   error
}

func openProfile(directory func() (string, error), done <-chan struct{}) desktopProfile {
	dir, err := directory()
	if err != nil {
		return desktopProfile{err: err}
	}
	select {
	case <-done:
		return desktopProfile{}
	default:
	}
	lock, err := journal.AcquireInstance(dir)
	if err != nil {
		return desktopProfile{err: err}
	}
	select {
	case <-done:
		lock.Close()
		return desktopProfile{}
	default:
	}
	a := &workspace{target: "example.com", tools: toolState{host: "example.com", port: "443", dnsHost: "example.com"}}
	a.openLocalData(dir)
	a.tools.onComplete = a.library.recordTools
	a.advanced.onReport = a.library.recordProtocol
	return desktopProfile{state: a, lock: lock}
}

func (p desktopProfile) release() {
	if p.state != nil {
		p.state.closeLocalData()
	}
	if p.lock != nil {
		p.lock.Close()
	}
}

type desktop struct {
	desktopProfile
	window                   *mygo.Window
	directory                func() (string, error)
	quit, stopPulse          func()
	retry                    <-chan desktopProfile
	retried                  bool
	done                     chan struct{}
	closed                   bool
	exitReview, exitApproved bool
	controlLanguage          string
}

func (a *workspace) languageTag() string {
	if a.prefs.Language == 1 {
		return "zh-Hans"
	}
	return "en"
}

// Use the applied preference as the only language for built-in controls
// and menus. App.SetLocale would persist a second preference outside the
// workspace, including when changes are meant to last for one session.
func (d *desktop) syncLanguage(set func(...string)) {
	if d.state == nil || d.closed {
		return
	}
	tag := d.state.languageTag()
	if tag != d.controlLanguage {
		d.controlLanguage = tag
		set(tag)
	}
}

func newDesktop(directory func() (string, error), quit func()) *desktop {
	return &desktop{desktopProfile: openProfile(directory, nil), directory: directory, quit: quit, done: make(chan struct{})}
}

func (d *desktop) start() {
	if !d.closed && d.window != nil && d.state != nil && d.stopPulse == nil {
		d.state.nativePulse = true
		d.stopPulse = d.state.startPulse(d.window)
	}
}

func (d *desktop) close() {
	if d.closed {
		return
	}
	d.closed = true
	close(d.done)
	if d.stopPulse != nil {
		d.stopPulse()
	}
	if d.state != nil {
		d.state.shutdown()
	}
	d.release()
}

func (d *desktop) retryOpen() {
	if d.closed || d.retry != nil || d.state != nil {
		return
	}
	// An unbuffered handoff gives exactly one owner responsibility for
	// releasing the lock, even if the window closes during a retry.
	out := make(chan desktopProfile)
	d.retry = out
	directory, done := d.directory, d.done
	go func() {
		defer close(out)
		next := openProfile(directory, done)
		if next.state == nil && next.err == nil {
			// Aborted before opening the profile. No result to hand off.
			return
		}
		select {
		case out <- next:
		case <-done:
			next.release()
		}
	}()
}

func (d *desktop) view(c *ui.Context) {
	if d.closed {
		return
	}
	select {
	case profile := <-d.retry:
		d.desktopProfile, d.retry = profile, nil
		d.retried = true
		d.start()
	default:
	}
	if d.state != nil {
		if d.window != nil {
			d.syncLanguage(mygo.App.SetLanguages)
		}
		if d.exitReview {
			d.exitView(c)
			return
		}
		d.state.view(c)
		return
	}
	// Preferences are unavailable before the lock opens. Keep this message
	// bilingual and don't render a raw OS error containing the user's path.
	t := c.Theme()
	ui.Column(c).Fill().Background(t.Background).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
		ui.Column(c).Width(540).MaxWidthPercent(94).Gap(12).Padding(24).Background(t.Surface).Border(1, t.Border).Radius(cardRadius).Children(func() {
			ui.Text(c, "NetScope").Bold().FontSize(20)
			if errors.Is(d.err, journal.ErrInstanceBusy) {
				ui.Text(c, "本地数据正在使用中，请先关闭另一个 NetScope 窗口。").Bold()
				ui.Text(c, "Local data is in use. Close the other NetScope window before retrying.").FontSize(13).TextColor(t.TextMuted)
			} else {
				ui.Text(c, "无法打开本地数据目录").Bold().FontSize(16)
				ui.Text(c, "请检查下方目录的读写权限和磁盘空间，然后重试。应用尚未打开历史数据库。").FontSize(13)
				ui.Text(c, "Cannot open local data. Check folder access and available space, then try again. The history database has not been opened.").FontSize(13).TextColor(t.TextMuted)
				path := "$XDG_CONFIG_HOME/NetScope"
				switch runtime.GOOS {
				case "darwin":
					path = "~/Library/Application Support/NetScope"
				case "windows":
					path = "%AppData%\\NetScope"
				}
				ui.Text(c, path).FontSize(12).Bold()
			}
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				if d.retry != nil {
					ui.Text(c, "正在重试… / Retrying…").FontSize(12).TextColor(t.TextMuted)
				} else if d.retried {
					ui.Text(c, "仍无法打开 / Still unavailable").FontSize(12).TextColor(t.Warning)
				}
				ui.Spacer(c)
				if ui.Button(c, "退出 / Quit").Clicked() {
					d.quit()
				}
				if ui.PrimaryButton(c, "重试 / Retry").Disabled(d.retry != nil).Clicked() {
					d.retryOpen()
				}
			})
		})
	})
	if d.retry != nil {
		c.After(75 * time.Millisecond)
	}
}
