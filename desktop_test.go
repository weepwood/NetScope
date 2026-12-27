package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"netscope/internal/journal"
)

func retryProfile(t *testing.T, d *desktop, tt *ui.Tester) {
	t.Helper()
	if err := tt.Click("重试 / Retry"); err != nil {
		t.Fatal(err)
	}
	until := time.Now().Add(8 * time.Second)
	for d.retry != nil && time.Now().Before(until) {
		time.Sleep(5 * time.Millisecond)
		tt.Frame()
	}
	if d.retry != nil {
		t.Fatal("retry did not complete")
	}
	tt.Frame()
}

func TestProfileFailureThenRetryWithInstanceLock(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "private profile")
	blocker := filepath.Join(dir, "instance.sqlite3")
	if err := os.MkdirAll(blocker, 0700); err != nil {
		t.Fatal(err)
	}
	quit := false
	d := newDesktop(func() (string, error) { return dir, nil }, func() { quit = true })
	t.Cleanup(d.close)
	tt := ui.NewTester(d.view, 800, 560)
	if d.err == nil || d.state != nil || errors.Is(d.err, journal.ErrInstanceBusy) ||
		!tt.HasText("无法打开本地数据目录") || strings.Contains(strings.Join(tt.Texts(), " "), dir) {
		t.Fatal("folder error was hidden, misclassified or exposed a private path", d.err, tt.Texts())
	}
	captureAdvanced(t, tt, "p14-startup-retry")
	retryProfile(t, d, tt)
	if !tt.HasText("仍无法打开 / Still unavailable") || d.state != nil {
		t.Fatal("failed retry opened the workspace or lacked feedback", tt.Texts())
	}
	if _, err := os.Stat(filepath.Join(dir, "history.sqlite3")); !os.IsNotExist(err) {
		t.Fatal("opened history without the lock", err)
	}
	if err := os.Remove(blocker); err != nil {
		t.Fatal(err)
	}
	other, err := journal.AcquireInstance(dir)
	if err != nil {
		t.Fatal(err)
	}
	retryProfile(t, d, tt)
	if err := other.Close(); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(d.err, journal.ErrInstanceBusy) || d.state != nil {
		t.Fatal("concurrent instance bypassed", d.err)
	}
	retryProfile(t, d, tt)
	if d.err != nil || d.state == nil || d.state.library.store == nil || !tt.HasText("准备就绪") || quit {
		t.Fatal("did not reach the workspace", d.err, tt.Texts())
	}
	probe := newDesktop(d.directory, d.quit)
	defer probe.close()
	if !errors.Is(probe.err, journal.ErrInstanceBusy) || probe.state != nil {
		t.Fatal("lock lost after retry")
	}
	d.close()
	lock, err := journal.AcquireInstance(dir)
	if err != nil {
		t.Fatal(err)
	}
	lock.Close()
}

func TestQuitDuringProfileRetry(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "not opened")
	bad := errors.New("cannot resolve home")
	quit := false
	d := newDesktop(func() (string, error) { return "", bad }, func() { quit = true })
	t.Cleanup(d.close)
	tt := ui.NewTester(d.view, 800, 560)
	wait := make(chan struct{})
	defer func() {
		if wait != nil {
			close(wait)
		}
	}()
	resume := wait
	d.directory = func() (string, error) { <-resume; return dir, nil }
	if err := tt.Click("重试 / Retry"); err != nil {
		t.Fatal(err)
	}
	pending := d.retry
	d.retryOpen()
	if pending == nil || pending != d.retry {
		t.Fatal("started overlapping attempts")
	}
	if err := tt.Click("退出 / Quit"); err != nil || !quit {
		t.Fatal(err, quit)
	}
	d.close()
	close(wait)
	wait = nil
	select {
	case _, open := <-pending:
		if open {
			t.Fatal("published a workspace after quit")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("retry outlived quit")
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("created a profile after exit", err)
	}
}
