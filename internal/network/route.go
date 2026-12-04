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
var windowsRTTLineRE = regexp.MustCompile(`(?i)(<\s*)?([0-9]+(?:\.[0-9]+)?)\s*(?:ms|毫秒|ミリ秒)`)

func parseRouteHops(out string, maxHops int) []Hop {
	if runtime.GOOS == "windows" {
		return parseWindowsHops(out, maxHops)
	}
	return ParseHops(out, maxHops)
}

// parseWindowsHops understands tracert's three-probe rows, including localized
// timeout text and the common "<1 ms" latency notation. The latter is stored
// as its 1 ms upper bound rather than presented as an exact sub-millisecond value.
func parseWindowsHops(out string, maxHops int) []Hop {
	var hops []Hop
	last := 0
	for _, line := range strings.Split(out, "\n") {
		m := hopRE.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		ttl, err := strconv.Atoi(m[1])
		if err != nil || ttl <= last || ttl > maxHops {
			continue
		}
		rest := m[2]
		h := Hop{TTL: ttl}
		for _, match := range windowsRTTLineRE.FindAllStringSubmatch(rest, -1) {
			v, err := strconv.ParseFloat(match[2], 64)
			if err == nil && v >= 0 && v < 60000 {
				h.Replies = append(h.Replies, v)
			}
		}
		h.Unanswered = strings.Count(rest, "*")
		lower := strings.ToLower(rest)
		h.Unreachable = strings.Contains(lower, "destination host unreachable") || strings.Contains(rest, "目标主机不可达") || strings.Contains(rest, "目标主机无法访问")
		if h.Unanswered == 0 && len(h.Replies) == 0 && (strings.Contains(lower, "request timed out") || strings.Contains(rest, "请求超时") || strings.Contains(rest, "要求的操作超时") || strings.Contains(rest, "要求がタイムアウトしました")) {
			h.Unanswered = 3
		}
		if h.Unanswered+len(h.Replies) == 0 && !h.Unreachable || h.Unanswered+len(h.Replies) > 3 {
			continue
		}
		seen := map[string]bool{}
		for _, token := range strings.Fields(rest) {
			token = strings.Trim(token, "[](),")
			if addr, err := netip.ParseAddr(token); err == nil {
				value := addr.String()
				if !seen[value] {
					h.Addresses = append(h.Addresses, value)
					seen[value] = true
				}
			}
		}
		hops = append(hops, h)
		last = ttl
	}
	return hops
}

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
func routeCommandSpec(goos, addr, family string, maxHops int) (string, []string, error) {
	args := []string{"-n", "-m", strconv.Itoa(maxHops), "-q", "1", "-w", "1"}
	switch goos {
	case "darwin":
		name := "/usr/sbin/traceroute"
		if family == "IPv6" {
			name = "/usr/sbin/traceroute6"
		}
		return name, append(args, addr), nil
	case "linux":
		flag := "-4"
		if family == "IPv6" {
			flag = "-6"
		}
		return "traceroute", append(append([]string{flag}, args...), addr), nil
	case "windows":
		// Windows tracert has a fixed three probes per hop and no -q option.
		// Keep each probe bounded and account for all three in the run budget.
		flag := "-4"
		if family == "IPv6" {
			flag = "-6"
		}
		return "tracert.exe", []string{"-d", "-h", strconv.Itoa(maxHops), "-w", "500", flag, addr}, nil
	default:
		return "", nil, errors.New("traceroute adapter unavailable on this OS")
	}
}

func routeCommand(ctx context.Context, addr, family string, maxHops int) (string, error) {
	name, args, err := routeCommandSpec(runtime.GOOS, addr, family, maxHops)
	if err != nil {
		return "", err
	}
	cmd := exec.CommandContext(ctx, name, args...)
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

func routeRoundBudget(goos string, maxHops int) time.Duration {
	if goos == "windows" {
		// tracert sends three probes per hop; keep the round within that budget.
		return time.Duration(maxHops)*3*500*time.Millisecond + 3*time.Second
	}
	return time.Duration(maxHops+3) * time.Second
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
		roundCtx, stop := context.WithTimeout(ctx, routeRoundBudget(runtime.GOOS, c.MaxHops))
		raw, e := routeCommand(roundCtx, addr, f, c.MaxHops)
		round := RouteRound{Number: i, Hops: parseRouteHops(raw, c.MaxHops), State: "Partial"}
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
	if runtime.GOOS == "windows" {
		r.Detail += " Windows tracert sends three probes per hop (500 ms timeout each); values reported as <1 ms are represented by their 1 ms upper bound."
	}
	return
}
func stopState(ctx context.Context) string {
	if errors.Is(ctx.Err(), context.Canceled) {
		return "Canceled"
	}
	return "Timeout"
}
