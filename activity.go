package main

import (
	"context"
	"errors"
)

// Keep one transient receipt per workspace, with no host, error text or file
// path. "Finished" never asserts that a network service is healthy.
type taskReceipt struct {
	page  int
	label string
}

func taskResult(err error, state string) string {
	switch {
	case errors.Is(err, context.Canceled) || state == "Canceled":
		return "Task canceled"
	case errors.Is(err, context.DeadlineExceeded) || state == "Timeout":
		return "Task timed out"
	case err != nil || state == "Failed":
		return "Task stopped with an error"
	case state == "Partial" || state == "Incomplete":
		return "Finished with warnings"
	default:
		return "Task finished"
	}
}

func (a *workspace) receipt(page int, label string) {
	a.lastTask = taskReceipt{}
	if a.closing || page < 0 || page >= len(pages) || page == a.page || label == "" {
		return
	}
	a.lastTask = taskReceipt{page: page, label: label}
}

func (a *workspace) cancelDiagnostic() {
	if a.running && !a.canceling && a.cancel != nil {
		a.canceling = true
		a.cancel()
		a.message = "Canceling…"
	}
}

func (s *networkState) finalState() string {
	switch s.page {
	case 11:
		if s.route != nil {
			return s.route.State
		}
	case 12:
		if s.labRunning {
			if s.labReport != nil {
				return s.labReport.Protocol.State
			}
		} else if len(s.transfers) > 0 {
			return s.transfers[len(s.transfers)-1].State
		}
	case 13:
		if s.ip != nil {
			return s.ip.State
		}
	}
	return ""
}
