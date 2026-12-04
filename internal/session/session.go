package session

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"

	"netscope/internal/diagnostic"
	"netscope/internal/network"
	"netscope/internal/probe"
	"netscope/internal/protocol"
)

const MaxDuration = 180 * time.Second
const MaxSessions = 100
const MaxEncoded = 128 << 10

type Config struct {
	Target, Family, Proxy, Username, Password string
	LongTCP, Route, Stream                    bool
	SkipTCP, NativeRoute, HTTP3               bool
	TCPCount                                  int
}

// Plan stores no path, query, credentials or payload. Each stage is one
// observation in the same explicitly started session, not one TCP connection.
type Plan struct {
	Origin, Family, ProxyOrigin string
	LongTCP, Route, Stream      bool
	SkipTCP                     bool `json:",omitempty"`
	NativeRoute                 bool `json:",omitempty"`
	HTTP3                       bool `json:",omitempty"`
	TCPCount                    int  `json:",omitempty"`
}
type Step struct {
	Name, State string
	Duration    time.Duration
}
type TCPPoint struct {
	Index                  int
	At, RTT                time.Duration
	State, Family, Address string
	HasRTT                 bool
}
type Hop struct {
	TTL                     int
	Addresses               []string
	RTTMS                   *float64
	Unanswered, Unreachable bool
}
type Round struct {
	Number  int
	At      time.Duration
	State   string
	Reached bool
	Hops    []Hop
}
type Read struct {
	At    time.Duration
	Bytes int
}
type Interval struct {
	Name, State string
	Start, End  time.Duration
}
type Observation struct {
	Spans                                                              []Interval
	Route, State, Remote, HTTPVersion                                  string
	Offset, Total, FirstByte, Headers, FirstRead, MaxReadGap, ReadTail time.Duration
	HasFirstByte, HasHeaders                                           bool
	HTTPStatus, CONNECT                                                int
	Reads                                                              int64
	Bytes                                                              int64
	ReadSamples                                                        []Read
	Events                                                             []Read
}
type Stage struct {
	Kind, State      string
	Peer             string
	Offset, Duration time.Duration
	Steps            []Step
	HTTPStatus       int
	TCP              []TCPPoint
	Rounds           []Round
	Observations     []Observation
}
type Session struct {
	ID       string
	Plan     Plan
	Started  time.Time
	Duration time.Duration
	State    string
	Stages   []Stage
}

func plan(c Config) (Plan, diagnostic.Target, error) {
	var p Plan
	c.Proxy = strings.TrimSpace(c.Proxy)
	t, e := diagnostic.Parse(c.Target)
	if e != nil {
		return p, t, e
	}
	if _, e = probe.Host(t.Host); e != nil {
		return p, t, e
	}
	if t.URL.RawQuery != "" || t.URL.ForceQuery || strings.Contains(c.Target, "#") {
		return p, t, errors.New("session target must not contain query or fragment")
	}
	if c.Family != "Auto" && c.Family != "IPv4" && c.Family != "IPv6" {
		return p, t, errors.New("invalid session family")
	}
	p = Plan{Origin: t.URL.Scheme + "://" + t.URL.Host, Family: c.Family, LongTCP: c.LongTCP, Route: c.Route, Stream: c.Stream, SkipTCP: c.SkipTCP, NativeRoute: c.NativeRoute, HTTP3: c.HTTP3, TCPCount: c.TCPCount}
	if !validPlanOptions(p) {
		return Plan{}, t, errors.New("invalid session plan options")
	}
	if c.Stream || c.Proxy != "" || c.HTTP3 {
		mode := protocol.HTTP
		if c.Stream {
			mode = protocol.SSE
		}
		if e = protocol.Validate(protocol.Config{Mode: mode, Target: t.URL.String(), Proxy: c.Proxy, Username: c.Username, Password: c.Password, Compare: c.Proxy != "", HTTP3Only: c.HTTP3, Timeout: 10 * time.Second}); e != nil {
			return Plan{}, t, e
		}
		if c.Proxy != "" {
			u, _ := url.Parse(c.Proxy)
			if _, e = probe.Host(u.Hostname()); e != nil {
				return Plan{}, t, e
			}
			p.ProxyOrigin = u.Scheme + "://" + u.Host
		}
	} else if c.Username != "" || c.Password != "" {
		return Plan{}, t, errors.New("proxy endpoint required")
	}
	if !validOrigin(p.Origin, false) || p.ProxyOrigin != "" && !validOrigin(p.ProxyOrigin, true) {
		return Plan{}, t, errors.New("invalid session origin")
	}
	return p, t, nil
}
func Validate(c Config) error { _, _, e := plan(c); return e }
func kinds(p Plan) []string {
	out := []string{"Connection"}
	if !p.SkipTCP {
		out = append(out, "TCP stability")
	}
	if p.Route {
		out = append(out, "Repeated route")
	}
	if p.Stream || p.ProxyOrigin != "" || p.HTTP3 {
		out = append(out, "Protocol observation")
	}
	return out
}
func stopState(ctx context.Context) string {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return "Timeout"
	}
	return "Canceled"
}
func Run(parent context.Context, c Config, notify func(string, int)) (Session, error) {
	p, t, e := plan(c)
	if e != nil {
		return Session{}, e
	}
	var random [16]byte
	if _, e = rand.Read(random[:]); e != nil {
		return Session{}, e
	}
	s := Session{ID: hex.EncodeToString(random[:]), Plan: p, Started: time.Now(), State: "Complete"}
	ctx, cancel := context.WithTimeout(parent, MaxDuration)
	defer cancel()
	for _, kind := range kinds(p) {
		st := Stage{Kind: kind, State: "Skipped", Offset: time.Since(s.Started)}
		if ctx.Err() == nil {
			if notify != nil {
				notify(kind, 0)
			}
			start := time.Now()
			st.Offset = start.Sub(s.Started)
			st.State = "OK"
			switch kind {
			case "Connection":
				r := (diagnostic.Engine{Timeout: 15 * time.Second}).Run(ctx, t, diagnostic.Family(p.Family))
				st.HTTPStatus = r.StatusCode
				st.Peer = safePeer(r.Address)
				for _, v := range r.Steps {
					st.Steps = append(st.Steps, Step{v.Name, v.State, v.Duration})
					switch v.State {
					case "Failed", "Timeout", "Canceled":
						st.State = v.State
					}
				}
				if r.StatusCode == 0 && st.State == "OK" {
					st.State = "Unavailable"
				}
			case "TCP stability":
				count, interval := tcpSettings(p)
				port, _ := strconv.Atoi(t.Port)
				e := probe.Run(ctx, probe.Config{Host: t.Host, Port: port, Kind: probe.TCP, Family: probe.Family(p.Family), Count: count, Interval: interval, Timeout: 1500 * time.Millisecond}, func(v probe.Sample) {
					st.TCP = append(st.TCP, TCPPoint{Index: v.Index, At: time.Since(start), RTT: v.RTT, State: string(v.Status), Family: string(v.Family), Address: v.Address, HasRTT: v.RTTValid})
					if notify != nil {
						notify(kind, len(st.TCP))
					}
				})
				attempted, ok := 0, 0
				for _, v := range st.TCP {
					if v.State == "OK" {
						ok++
						attempted++
					} else if v.State == "Failed" || v.State == "Timeout" {
						attempted++
					}
				}
				switch {
				case ctx.Err() != nil:
					st.State = stopState(ctx)
				case e != nil || attempted == 0:
					st.State = "Unavailable"
				case ok == 0:
					st.State = "Failed"
				case ok != count:
					st.State = "Partial"
				}
			case "Repeated route":
				route := func(ctx context.Context, c network.RouteConfig, emit func(network.RouteRound)) network.RouteReport {
					return network.TracePaced(ctx, c, time.Second, emit)
				}
				if p.NativeRoute {
					route = network.NativeTrace
				}
				r := route(ctx, network.RouteConfig{Host: t.Host, Family: p.Family, MaxHops: 10, Rounds: 3}, func(v network.RouteRound) {
					rr := Round{Number: v.Number, At: time.Since(start), State: v.State, Reached: v.Reached}
					for _, h := range v.Hops {
						hh := Hop{TTL: h.TTL, Addresses: safeIPs(h.Addresses), Unanswered: h.Unanswered > 0, Unreachable: h.Unreachable}
						if len(h.Replies) > 0 {
							x := h.Replies[0]
							hh.RTTMS = &x
						}
						rr.Hops = append(rr.Hops, hh)
					}
					st.Rounds = append(st.Rounds, rr)
					if notify != nil {
						notify(kind, len(st.Rounds))
					}
				})
				st.State = r.State
				st.Peer = r.Address
			case "Protocol observation":
				mode := protocol.HTTP
				if p.Stream {
					mode = protocol.SSE
				}
				e := (protocol.Engine{}).Run(ctx, protocol.Config{Mode: mode, Target: t.URL.String(), Proxy: c.Proxy, Username: c.Username, Password: c.Password, Compare: c.Proxy != "", HTTP3Only: p.HTTP3, Timeout: 10 * time.Second}, func(r protocol.Report) {
					v := Observation{Route: "Direct", State: r.State, Remote: safePeer(r.Remote), HTTPVersion: r.HTTPVersion, Offset: max(0, r.Started.Sub(start)), Total: r.Total, FirstByte: r.FirstByte, Headers: r.Headers, HasFirstByte: r.HasFirstByte, HasHeaders: r.HasHeaders, HTTPStatus: r.Status, CONNECT: r.ProxyCONNECT, Reads: r.Reads.Count, Bytes: r.Bytes, FirstRead: r.Reads.First, MaxReadGap: r.Reads.MaxGap, ReadTail: r.Reads.Tail}
					if r.Route != "Direct" && !p.HTTP3 {
						v.Route = "Proxy"
					}
					for _, x := range r.Spans {
						if len(v.Spans) >= 64 {
							break
						}
						if validSpanName(x.Name) {
							v.Spans = append(v.Spans, Interval{x.Name, x.State, x.Start, x.End})
						}
					}
					for _, x := range r.Reads.Samples {
						v.ReadSamples = append(v.ReadSamples, Read{x.At, x.Bytes})
					}
					for _, x := range r.Events {
						v.Events = append(v.Events, Read{x.At, x.Bytes})
					}
					st.Observations = append(st.Observations, v)
					if r.State != "Complete" {
						st.State = "Partial"
					}
					if notify != nil {
						notify(kind, len(st.Observations))
					}
				}, nil)
				if e != nil && ctx.Err() != nil {
					st.State = stopState(ctx)
				} else if len(st.Observations) == 0 {
					st.State = "Unavailable"
				}
			}
			st.Duration = time.Since(start)
		}
		if st.State != "OK" {
			s.State = "Partial"
		}
		s.Stages = append(s.Stages, st)
	}
	s.Duration = time.Since(s.Started)
	if ctx.Err() != nil {
		s.State = stopState(ctx)
	}
	return s, nil
}
func (s Session) Text() string {
	var b strings.Builder
	fmt.Fprintf(&b, "NetScope session %s\n%s · %s · %s · %s\n", s.ID, s.Plan.Origin, s.Plan.Family, s.Started.Format(time.RFC3339), s.State)
	count, interval := tcpSettings(s.Plan)
	if s.Plan.SkipTCP {
		count = 0
		interval = 0
	}
	fmt.Fprintf(&b, "Duration: %s; TCP samples=%d interval=%s; route=%t native=%t; SSE=%t; HTTP/3=%t; proxy=%s\n", s.Duration.Round(time.Millisecond), count, interval, s.Plan.Route, s.Plan.NativeRoute, s.Plan.Stream, s.Plan.HTTP3, s.Plan.ProxyOrigin)
	for _, v := range s.Stages {
		fmt.Fprintf(&b, "%s: %s +%s / %s\n", v.Kind, v.State, v.Offset.Round(time.Millisecond), v.Duration.Round(time.Millisecond))
		if v.Peer != "" {
			fmt.Fprintf(&b, "  Observed peer: %s\n", v.Peer)
		}
		for _, x := range v.Steps {
			fmt.Fprintf(&b, "  %s: %s %s\n", x.Name, x.State, x.Duration.Round(time.Microsecond))
		}
		if v.HTTPStatus > 0 {
			fmt.Fprintf(&b, "  HTTP %d\n", v.HTTPStatus)
		}
		for _, x := range v.TCP {
			fmt.Fprintf(&b, "  TCP #%d %s %s %s", x.Index, x.Address, x.State, x.At.Round(time.Millisecond))
			if x.HasRTT {
				fmt.Fprintf(&b, " RTT %s", x.RTT.Round(time.Microsecond))
			}
			fmt.Fprintln(&b)
		}
		for _, x := range v.Rounds {
			fmt.Fprintf(&b, "  Route #%d %s reached=%t\n", x.Number, x.State, x.Reached)
			for _, h := range x.Hops {
				fmt.Fprintf(&b, "    TTL %d %v", h.TTL, h.Addresses)
				if h.RTTMS != nil {
					fmt.Fprintf(&b, " %.2f ms", *h.RTTMS)
				} else {
					fmt.Fprint(&b, " unanswered")
				}
				if h.Unreachable {
					fmt.Fprint(&b, " unreachable marker")
				}
				fmt.Fprintln(&b)
			}
		}
		for _, x := range v.Observations {
			fmt.Fprintf(&b, "  %s: %s HTTP %d CONNECT %d reads=%d events=%d\n", x.Route, x.State, x.HTTPStatus, x.CONNECT, x.Reads, len(x.Events))
			fmt.Fprintf(&b, "    peer=%s HTTP=%s offset=%s total=%s bytes=%d\n", x.Remote, x.HTTPVersion, x.Offset, x.Total, x.Bytes)
			if x.HasFirstByte {
				fmt.Fprintf(&b, "    First byte: %s\n", x.FirstByte)
			}
			if x.HasHeaders {
				fmt.Fprintf(&b, "    Headers: %s\n", x.Headers)
			}
			if x.Reads > 0 {
				fmt.Fprintf(&b, "    First read: %s; quiet interval: %s\n", x.FirstRead, x.ReadTail)
			}
			if x.Reads > 1 {
				fmt.Fprintf(&b, "    Maximum read gap: %s\n", x.MaxReadGap)
			}
			for _, sp := range x.Spans {
				fmt.Fprintf(&b, "    %s %s +%s / %s\n", sp.Name, sp.State, sp.Start.Round(time.Microsecond), (sp.End - sp.Start).Round(time.Microsecond))
			}
			for _, v := range x.ReadSamples {
				fmt.Fprintf(&b, "    read +%s %d B\n", v.At.Round(time.Microsecond), v.Bytes)
			}
			for _, v := range x.Events {
				fmt.Fprintf(&b, "    event +%s %d B\n", v.At.Round(time.Microsecond), v.Bytes)
			}
		}
	}
	for _, f := range Findings(s) {
		fmt.Fprintf(&b, "Evidence: %s (%s)\n", f.Code, f.Detail)
	}
	fmt.Fprintln(&b, "Observations are sequential, not causal proof. Protocol uses system address selection. No payload or request path retained.")
	return b.String()
}

func safeIPs(values []string) []string {
	var out []string
	for _, v := range values {
		if a, e := netip.ParseAddr(v); e == nil {
			out = append(out, a.WithZone("").String())
			if len(out) == 8 {
				break
			}
		}
	}
	return out
}
func safePeer(raw string) string {
	h, p, e := net.SplitHostPort(raw)
	if e != nil {
		return ""
	}
	port, err := strconv.Atoi(p)
	if err != nil || port < 1 || port > 65535 {
		return ""
	}
	a, e := netip.ParseAddr(h)
	if e != nil {
		return ""
	}
	return net.JoinHostPort(a.WithZone("").String(), p)
}

func tcpSettings(p Plan) (int, time.Duration) {
	count, interval := 10, 300*time.Millisecond
	if p.LongTCP {
		count, interval = 30, time.Second
	}
	if p.TCPCount != 0 {
		count = p.TCPCount
		if count == 30 {
			interval = time.Second
		} else {
			interval = 300 * time.Millisecond
		}
	}
	return count, interval
}
func validPlanOptions(p Plan) bool {
	return (p.TCPCount == 0 || p.TCPCount == 5 || p.TCPCount == 10 || p.TCPCount == 20 || p.TCPCount == 30) && (!p.NativeRoute || p.Route) && (!p.HTTP3 || !p.Stream && p.ProxyOrigin == "" && strings.HasPrefix(p.Origin, "https://"))
}
