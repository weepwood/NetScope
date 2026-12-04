package network

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"netscope/internal/probe"
)

type RouteConfig struct {
	Host, Family    string
	MaxHops, Rounds int
}
type Hop struct {
	Unreachable bool
	TTL         int
	Addresses   []string
	Replies     []float64
	Unanswered  int
}
type RouteRound struct {
	Number  int
	Hops    []Hop
	Reached bool
	State   string
}
type RouteReport struct {
	Target, Address, Family, State, Detail string
	Rounds                                 []RouteRound
	Duration                               time.Duration
}
type HopStats struct {
	TTL, Observed, Replies, Unanswered int
	Addresses                          []string
	MeanMS, MinMS, MaxMS, LastMS       *float64
}

func ValidateRoute(c RouteConfig) error {
	if _, e := probe.Host(c.Host); e != nil {
		return e
	}
	if c.Family != "Auto" && c.Family != "IPv4" && c.Family != "IPv6" {
		return errors.New("invalid address family")
	}
	if c.MaxHops < 1 || c.MaxHops > 20 || c.Rounds < 1 || c.Rounds > 5 {
		return errors.New("route limit: 1–20 hops, 1–5 rounds")
	}
	return nil
}

var hopRE = regexp.MustCompile(`^\s*([0-9]+)\s+(.+)$`)
var rttRE = regexp.MustCompile(`^([0-9]+(?:\.[0-9]+)?)$`)

// Numeric traceroute output only. A star is an observed unanswered probe; a missing
// line is not a probe. Do not infer forwarding loss from intermediate responses.
func ParseHops(out string, maxHops int) []Hop {
	var hops []Hop
	last := 0
	for _, line := range strings.Split(out, "\n") {
		m := hopRE.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		ttl, e := strconv.Atoi(m[1])
		if e != nil || ttl <= last || ttl > maxHops {
			continue
		}
		h := Hop{TTL: ttl}
		tokens := strings.Fields(m[2])
		seen := map[string]bool{}
		for i, t := range tokens {
			if strings.HasPrefix(t, "!") {
				h.Unreachable = true
				continue
			}
			if t == "*" {
				h.Unanswered++
				continue
			}
			if a, e := netip.ParseAddr(strings.Trim(t, "()")); e == nil {
				v := a.String()
				if !seen[v] {
					h.Addresses = append(h.Addresses, v)
					seen[v] = true
				}
				continue
			}
			if i+1 < len(tokens) && tokens[i+1] == "ms" && rttRE.MatchString(t) {
				v, e := strconv.ParseFloat(t, 64)
				if e == nil && v >= 0 && v <= 60000 {
					h.Replies = append(h.Replies, v)
				}
			}
		}
		// One probe per TTL: reject ambiguous/unexpected command output.
		if len(h.Replies)+h.Unanswered != 1 {
			continue
		}
		hops = append(hops, h)
		last = ttl
	}
	return hops
}
func Aggregate(rounds []RouteRound) []HopStats {
	byTTL := map[int]*HopStats{}
	sums := map[int]float64{}
	maxTTL := 0
	for _, r := range rounds {
		for _, h := range r.Hops {
			s := byTTL[h.TTL]
			if s == nil {
				s = &HopStats{TTL: h.TTL}
				byTTL[h.TTL] = s
			}
			maxTTL = max(maxTTL, h.TTL)
			s.Observed += len(h.Replies) + h.Unanswered
			s.Replies += len(h.Replies)
			s.Unanswered += h.Unanswered
			for _, v := range h.Replies {
				sums[h.TTL] += v
				value := v
				if s.MinMS == nil || v < *s.MinMS {
					s.MinMS = &value
				}
				if s.MaxMS == nil || v > *s.MaxMS {
					s.MaxMS = &value
				}
				s.LastMS = &value
			}
			for _, addr := range h.Addresses {
				found := false
				for _, a := range s.Addresses {
					if a == addr {
						found = true
						break
					}
				}
				if !found {
					s.Addresses = append(s.Addresses, addr)
				}
			}
		}
	}
	var out []HopStats
	for i := 1; i <= maxTTL; i++ {
		if s := byTTL[i]; s != nil {
			if s.Replies > 0 {
				v := sums[i] / float64(s.Replies)
				s.MeanMS = &v
			}
			out = append(out, *s)
		}
	}
	return out
}

type cappedOutput struct{ b bytes.Buffer }

func (w *cappedOutput) Write(p []byte) (int, error) {
	if n := 65536 - w.b.Len(); n > 0 {
		w.b.Write(p[:min(n, len(p))])
	}
	return len(p), nil
}
func routeCommand(ctx context.Context, addr, family string, maxHops int) (string, error) {
	var name string
	args := []string{"-n", "-m", strconv.Itoa(maxHops), "-q", "1", "-w", "1"}
	switch runtime.GOOS {
	case "darwin":
		name = "/usr/sbin/traceroute"
		if family == "IPv6" {
			name = "/usr/sbin/traceroute6"
		}
	case "linux":
		name = "traceroute"
		flag := "-4"
		if family == "IPv6" {
			flag = "-6"
		}
		args = append([]string{flag}, args...)
	default:
		return "", errors.New("traceroute adapter unavailable on this OS")
	}
	cmd := exec.CommandContext(ctx, name, append(args, addr)...)
	cmd.Env = append(os.Environ(), "LC_ALL=C", "LANG=C")
	cmd.WaitDelay = 500 * time.Millisecond
	var out cappedOutput
	cmd.Stdout = &out
	cmd.Stderr = &out
	e := cmd.Run()
	return out.b.String(), e
}
func resolveRoute(ctx context.Context, host, family string) (string, string, error) {
	host, e := probe.Host(host)
	if e != nil {
		return "", "", e
	}
	ips, e := net.DefaultResolver.LookupIPAddr(ctx, host)
	if e != nil {
		return "", "", e
	}
	for _, ip := range ips {
		a, ok := netip.AddrFromSlice(ip.IP)
		if !ok {
			continue
		}
		a = a.Unmap()
		if a.IsMulticast() || a.IsUnspecified() || a.IsLinkLocalUnicast() || a.String() == "255.255.255.255" || ip.Zone != "" {
			continue
		}
		f := "IPv6"
		if a.Is4() {
			f = "IPv4"
		}
		if family == "Auto" || family == f {
			return a.String(), f, nil
		}
	}
	return "", "", errors.New("no usable address for selected family")
}
func Trace(parent context.Context, c RouteConfig, emit func(RouteRound)) RouteReport {
	return TracePaced(parent, c, 0, emit)
}

// TracePaced retains a single resolved destination and bounds the entire run.
func TracePaced(parent context.Context, c RouteConfig, interval time.Duration, emit func(RouteRound)) RouteReport {
	return traceBounded(parent, c, interval, 60*time.Second, false, emit)
}

// TraceSeries is deliberately a finite, paced system-traceroute series, not MTR.
func TraceSeries(parent context.Context, c RouteConfig, emit func(RouteRound)) RouteReport {
	return traceBounded(parent, c, time.Second, 120*time.Second, true, emit)
}
func ValidateRouteSeries(c RouteConfig) error {
	if c.Rounds != 10 || c.MaxHops != 10 {
		return errors.New("paced route requires 10 rounds of at most 10 hops")
	}
	copy := c
	copy.Rounds = 5
	return ValidateRoute(copy)
}
func traceBounded(parent context.Context, c RouteConfig, interval, budget time.Duration, series bool, emit func(RouteRound)) (r RouteReport) {
	start := time.Now()
	defer func() { r.Duration = time.Since(start) }()
	r = RouteReport{Target: strings.TrimSpace(c.Host), Family: c.Family, State: "Unavailable"}
	if interval < 0 || interval > 5*time.Second {
		r.Detail = "invalid route interval"
		return
	}
	validate := ValidateRoute
	if series {
		validate = ValidateRouteSeries
	}
	if e := validate(c); e != nil {
		r.Detail = e.Error()
		return
	}
	// Entire job bounded, including DNS and repeated traces.
	ctx, cancel := context.WithTimeout(parent, budget)
	defer cancel()
	resolveCtx, stop := context.WithTimeout(ctx, 5*time.Second)
	addr, f, e := resolveRoute(resolveCtx, c.Host, c.Family)
	stop()
	if e != nil {
		r.Detail = "Target resolution failed or no matching address"
		if ctx.Err() != nil {
			r.State = stopState(ctx)
		}
		return
	}
	r.Address, r.Family = addr, f
	r.State = "Partial"
	for i := 1; i <= c.Rounds; i++ {
		if ctx.Err() != nil {
			r.State = stopState(ctx)
			return
		}
		roundCtx, stop := context.WithTimeout(ctx, time.Duration(c.MaxHops+3)*time.Second)
		raw, e := routeCommand(roundCtx, addr, f, c.MaxHops)
		round := RouteRound{Number: i, Hops: ParseHops(raw, c.MaxHops), State: "Partial"}
		for _, h := range round.Hops {
			for _, a := range h.Addresses {
				if a == addr && len(h.Replies) > 0 && !h.Unreachable {
					round.Reached = true
				}
			}
		}
		if round.Reached && e == nil {
			round.State = "OK"
		} else if len(round.Hops) == 0 && e != nil {
			round.State = "Unavailable"
		}
		if roundCtx.Err() != nil {
			round.State = stopState(roundCtx)
		}
		stop()
		r.Rounds = append(r.Rounds, round)
		if emit != nil {
			emit(round)
		}
		if ctx.Err() != nil {
			r.State = stopState(ctx)
			return
		}
		if round.State == "Unavailable" {
			r.State = "Unavailable"
			r.Detail = "System traceroute unavailable or permission denied"
			return
		}
		if i < c.Rounds && interval > 0 {
			timer := time.NewTimer(interval)
			select {
			case <-ctx.Done():
				timer.Stop()
				r.State = stopState(ctx)
				return
			case <-timer.C:
			}
		}

	}
	reached := 0
	for _, round := range r.Rounds {
		if round.State == "OK" {
			reached++
		}
	}
	if reached == c.Rounds {
		r.State = "OK"
	}
	r.Detail = fmt.Sprintf("Destination replied in %d/%d rounds; intermediate non-response is not forwarding loss.", reached, len(r.Rounds))
	return
}
func stopState(ctx context.Context) string {
	if errors.Is(ctx.Err(), context.Canceled) {
		return "Canceled"
	}
	return "Timeout"
}
