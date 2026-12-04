package probe

import (
	"context"
	"errors"
	"io"
	"net"
	"strconv"
	"time"
)

const HoldByteLimit = 64 << 10

type HoldConfig struct {
	Host     string
	Port     int
	Family   Family
	Duration time.Duration
	Echo     bool
}
type HoldReport struct {
	Host, Address, State, Outcome string
	Port                          int
	Family                        Family
	Attempted, Connected          bool
	Connect, Observed, Total      time.Duration
	Bytes                         int64
	Echo                          bool
	SentBytes                     int64
	EchoAttempts, EchoSuccess     int
}

func (c HoldConfig) Validate() error {
	if _, e := Host(c.Host); e != nil {
		return e
	}
	if c.Port < 1 || c.Port > 65535 {
		return errors.New("port must be 1–65535")
	}
	if c.Family != Auto && c.Family != V4 && c.Family != V6 {
		return errors.New("TCP hold requires one address family")
	}
	if c.Duration < 100*time.Millisecond || c.Duration > 120*time.Second {
		return errors.New("TCP hold duration out of range")
	}
	return nil
}

// HoldTCP observes a single TCP connection, sends no application bytes and
// disables keepalive. Silence is not proof the path remains usable.
func HoldTCP(parent context.Context, c HoldConfig) (r HoldReport) {
	start := time.Now()
	r = HoldReport{Host: c.Host, Port: c.Port, Family: c.Family, State: "Unavailable", Echo: c.Echo}
	defer func() { r.Total = time.Since(start) }()
	if e := c.Validate(); e != nil {
		r.Outcome = e.Error()
		return
	}
	c.Host, _ = Host(c.Host)
	r.Host = c.Host
	classifyParent := func() bool {
		if parent.Err() == nil {
			return false
		}
		r.State = "Canceled"
		r.Outcome = "Observation canceled"
		if errors.Is(parent.Err(), context.DeadlineExceeded) {
			r.State = "Timeout"
			r.Outcome = "External deadline reached"
		}
		return true
	}
	if classifyParent() {
		return
	}
	ctx, stop := context.WithTimeout(parent, 5*time.Second)
	ips, e := addresses(ctx, c.Host)
	stop()
	if e != nil {
		if !classifyParent() {
			r.Outcome = "Target resolution failed"
		}
		return
	}
	ip, f := choose(ips, c.Family)
	if ip == "" {
		r.Outcome = "No matching address"
		return
	}
	r.Address = ip
	r.Family = f
	ctx, stop = context.WithTimeout(parent, 5*time.Second)
	r.Attempted = true
	dialStart := time.Now()
	conn, e := (&net.Dialer{KeepAlive: -1}).DialContext(ctx, "tcp", net.JoinHostPort(ip, strconv.Itoa(c.Port)))
	r.Connect = time.Since(dialStart)
	stop()
	if e != nil {
		if !classifyParent() {
			r.State = "Failed"
			r.Outcome = "TCP handshake failed"
			var ne net.Error
			if errors.As(e, &ne) && ne.Timeout() {
				r.State = "Timeout"
				r.Outcome = "TCP handshake timed out"
			}
		}
		return
	}
	defer conn.Close()
	r.Connected = true
	observed := time.Now()
	defer func() { r.Observed = time.Since(observed) }()
	stopClose := context.AfterFunc(parent, func() { conn.Close() })
	defer stopClose()
	deadline := observed.Add(c.Duration)
	if c.Echo {
		observeEcho(parent, conn, deadline, &r, classifyParent)
		return
	}
	if e = conn.SetReadDeadline(deadline); e != nil {
		r.State = "Failed"
		r.Outcome = "Cannot set read deadline"
		return
	}
	buf := make([]byte, 4096)
	for r.Bytes < HoldByteLimit {
		n, e := conn.Read(buf[:min(int64(len(buf)), HoldByteLimit-r.Bytes)])
		r.Bytes += int64(n)
		if classifyParent() {
			return
		}
		if e != nil {
			if errors.Is(e, io.EOF) {
				r.State = "Partial"
				r.Outcome = "Peer closed the connection"
				return
			}
			var ne net.Error
			if errors.As(e, &ne) && ne.Timeout() && !time.Now().Before(deadline) {
				r.State = "OK"
				r.Outcome = "Observation deadline reached"
				return
			}
			r.State = "Failed"
			r.Outcome = "TCP read failed"
			return
		}
	}
	r.State = "Partial"
	r.Outcome = "Receive byte cap reached"
	return
}
