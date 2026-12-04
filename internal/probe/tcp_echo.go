package probe

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"io"
	"net"
	"time"
)

// Active mode is only for an explicitly authorized binary echo endpoint.
// 16 bytes per probe, at most 60 probes, no reconnection.
func observeEcho(ctx context.Context, c net.Conn, deadline time.Time, r *HoldReport, stopped func() bool) {
	for r.EchoAttempts < 60 {
		if stopped() {
			return
		}
		if !time.Now().Before(deadline) {
			r.State = "OK"
			r.Outcome = "Observation deadline reached"
			return
		}
		var payload [16]byte
		if _, e := rand.Read(payload[:]); e != nil {
			r.State = "Unavailable"
			r.Outcome = "Cannot generate echo challenge"
			return
		}
		end := minTime(deadline, time.Now().Add(2*time.Second))
		if e := c.SetDeadline(end); e != nil {
			r.State = "Failed"
			r.Outcome = "Cannot set read deadline"
			return
		}
		r.EchoAttempts++
		n, e := c.Write(payload[:])
		r.SentBytes += int64(n)
		if stopped() {
			return
		}
		if e != nil || n != len(payload) {
			r.State = "Failed"
			r.Outcome = "TCP echo write failed"
			return
		}
		var reply [16]byte
		n, e = io.ReadFull(c, reply[:])
		r.Bytes += int64(n)
		if stopped() {
			return
		}
		if e != nil {
			if errors.Is(e, io.EOF) || errors.Is(e, io.ErrUnexpectedEOF) {
				r.State = "Partial"
				r.Outcome = "Peer closed the connection"
				return
			}
			var ne net.Error
			if errors.As(e, &ne) && ne.Timeout() {
				r.State = "Timeout"
				r.Outcome = "TCP echo response timed out"
				return
			}
			r.State = "Failed"
			r.Outcome = "TCP read failed"
			return
		}
		if !bytes.Equal(reply[:], payload[:]) {
			r.State = "Failed"
			r.Outcome = "TCP echo response mismatch"
			return
		}
		r.EchoSuccess++
		delay := min(2*time.Second, time.Until(deadline))
		if delay <= 0 {
			break
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			stopped()
			return
		case <-timer.C:
		}
	}
	r.State = "OK"
	r.Outcome = "Observation deadline reached"
}
func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}
