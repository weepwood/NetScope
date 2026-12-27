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
	case state == "Partial" || state == "Incomplete" || state == "Limited" || state == "Unavailable":
		return "Finished with warnings"
	default:
		return "Task finished"
	}
}

// Summarize only the displayed outcomes. A successful last response cannot
// erase an earlier failure. Do not change the transport evidence or the
// stored status when the HTTP response itself reports an error.
func addOutcome(previous, state string, httpStatus int) string {
	if previous == "Canceled" || state == "Canceled" {
		return "Canceled"
	}
	switch state {
	case "OK", "Complete":
		state = "OK"
		if httpStatus >= 400 {
			state = "Partial"
		}
	case "Failed", "Timeout":
	default:
		state = "Partial"
	}
	if previous != "" && previous != state {
		return "Partial"
	}
	return state
}

func (s *toolState) finalState() string {
	var state string
	if s.job == 3 {
		if s.hold != nil {
			return s.hold.State
		}
		for _, sample := range s.samples {
			state = addOutcome(state, string(sample.Status), 0)
		}
	} else {
		for _, record := range s.records {
			state = addOutcome(state, record.State, 0)
		}
	}
	return state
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
		} else {
			var state string
			for _, r := range s.transfers {
				state = addOutcome(state, r.State, r.Status)
			}
			return state
		}
	case 13:
		if s.ip != nil {
			return s.ip.State
		}
	}
	return ""
}
