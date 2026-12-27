package probe

import (
	"context"
	"errors"
	"net"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestHostAndConfig(t *testing.T) {
	for _, h := range []string{"example.com.", "localhost", "::1", "127.0.0.1", "::ffff:127.0.0.1"} {
		if _, err := Host(h); err != nil {
			t.Errorf("%s: %v", h, err)
		}
	}
	for _, h := range []string{"", "-x", "https://x", "x:443", "a..b", "x y", "fe80::1%en0", "224.0.0.1", "ff02::1", "0.0.0.0", "255.255.255.255"} {
		if _, err := Host(h); err == nil {
			t.Errorf("accepted %q", h)
		}
	}
	c := Config{Host: "localhost", Port: 443, Kind: TCP, Family: Auto, Count: 1, Timeout: time.Second, Interval: 100 * time.Millisecond}
	if e := c.Validate(); e != nil {
		t.Fatal(e)
	}
	c.Count = 31
	if c.Validate() == nil {
		t.Fatal("count limit")
	}
	c.Count = 1
	c.Port = 0
	if c.Validate() == nil {
		t.Fatal("port limit")
	}
}
func TestStatsNearestRankAndJitter(t *testing.T) {
	sample := func(i int, f Family, n int) Sample {
		return Sample{Index: i, Family: f, Status: OK, RTT: time.Duration(n) * time.Millisecond, RTTValid: true}
	}
	s := Summarize([]Sample{sample(1, V4, 10), sample(1, V6, 50), sample(2, V4, 20), sample(2, V6, 40), {Index: 3, Family: V4, Status: Timeout}, sample(4, V4, 30), {Family: V6, Status: Unavailable}, {Family: V4, Status: Canceled}})
	if s.Attempted != 6 || s.Success != 5 || s.Failures != 1 || s.Excluded != 2 || s.P50 != 30*time.Millisecond || s.P95 != 50*time.Millisecond || s.P99 != 50*time.Millisecond || s.Mean != 30*time.Millisecond || s.Jitter != 10*time.Millisecond || !s.HasJitter {
		t.Fatalf("%+v", s)
	}
	s = Summarize([]Sample{{Status: NoReply, EchoSent: 1}, {Status: OK, EchoSent: 1, EchoReceived: 1}, {Status: Timeout}, {Status: Canceled, EchoSent: 1}, {Status: Unavailable}})
	if s.EchoSent != 2 || s.EchoReceived != 1 || s.EchoUnknown != 1 || s.HasRTT || s.HasJitter {
		t.Fatalf("%+v", s)
	}
}
func TestTCPRepeatAndCompareMissing(t *testing.T) {
	l, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	defer l.Close()
	go func() {
		for {
			c, e := l.Accept()
			if e != nil {
				return
			}
			c.Close()
		}
	}()
	c := Config{Host: "127.0.0.1", Port: l.Addr().(*net.TCPAddr).Port, Kind: TCP, Family: Both, Count: 3, Timeout: time.Second, Interval: 100 * time.Millisecond}
	var samples []Sample
	if e := Run(context.Background(), c, func(s Sample) { samples = append(samples, s) }); e != nil {
		t.Fatal(e)
	}
	if len(samples) != 4 || samples[0].Status != Unavailable || samples[0].Family != V6 {
		t.Fatalf("%+v", samples)
	}
	for i, s := range samples[1:] {
		if s.Status != OK || !s.RTTValid || s.Index != i+1 || s.Address != "127.0.0.1" {
			t.Fatalf("%+v", s)
		}
	}
}
func TestDualStackAlternation(t *testing.T) {
	l4, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	defer l4.Close()
	port := l4.Addr().(*net.TCPAddr).Port
	l6, e := net.ListenTCP("tcp6", &net.TCPAddr{IP: net.IPv6loopback, Port: port})
	if e != nil {
		t.Skipf("IPv6 unavailable: %v", e)
	}
	defer l6.Close()
	for _, l := range []net.Listener{l4, l6} {
		go func() {
			for {
				c, e := l.Accept()
				if e != nil {
					return
				}
				c.Close()
			}
		}()
	}
	ips, e := net.DefaultResolver.LookupIPAddr(context.Background(), "localhost")
	if e != nil {
		t.Fatal(e)
	}
	if a, _ := choose(ips, V4); a != "127.0.0.1" {
		t.Skip("localhost IPv4 mapping differs")
	}
	if a, _ := choose(ips, V6); a != "::1" {
		t.Skip("localhost IPv6 mapping differs")
	}
	c := Config{Host: "localhost", Port: port, Kind: TCP, Family: Both, Count: 2, Timeout: time.Second, Interval: 100 * time.Millisecond}
	var got []Sample
	if e := Run(context.Background(), c, func(s Sample) { got = append(got, s) }); e != nil {
		t.Fatal(e)
	}
	if len(got) != 4 {
		t.Fatal(got)
	}
	for i, s := range got {
		if s.Status != OK || s.Family != []Family{V4, V6}[i%2] || s.Index != i/2+1 {
			t.Fatal(got)
		}
	}
}
func TestCancellation(t *testing.T) {
	l, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	defer l.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c := Config{Host: "127.0.0.1", Port: l.Addr().(*net.TCPAddr).Port, Kind: TCP, Family: V4, Count: 30, Timeout: time.Second, Interval: time.Second}
	n := 0
	if e := Run(ctx, c, func(s Sample) { n++; cancel() }); !errors.Is(e, context.Canceled) || n != 1 {
		t.Fatalf("n=%d err=%v", n, e)
	}
}
func TestPingParsing(t *testing.T) {
	cases := []struct {
		out            string
		status         Status
		sent, received int
		valid          bool
	}{
		{"64 bytes from 127.0.0.1: icmp_seq=0 ttl=64 time=0.998 ms\n1 packets transmitted, 1 packets received", OK, 1, 1, true},
		{"64 bytes from 127.0.0.1: icmp_seq=1 ttl=64 time=0.05 ms\n1 packets transmitted, 1 received", OK, 1, 1, true},
		{"1 packets transmitted, 0 packets received", NoReply, 1, 0, false},
		{"ping: Operation not permitted", Unavailable, 0, 0, false},
		{"0 packets transmitted, 0 received", Unavailable, 0, 0, false},
		{"time<1 ms\n1 packets transmitted, 1 received", OK, 1, 1, false},
	}
	for _, c := range cases {
		v := parsePing(context.Background(), Sample{}, c.out, nil)
		if v.Status != c.status || v.EchoSent != c.sent || v.EchoReceived != c.received || v.RTTValid != c.valid {
			t.Fatalf("%q: %+v", c.out, v)
		}
	}
	ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()
	v := parsePing(ctx, Sample{}, "", context.DeadlineExceeded)
	if v.Status != Timeout || v.EchoSent != 0 {
		t.Fatal(v)
	}
}
func TestICMPLoopback(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" && runtime.GOOS != "windows" {
		t.Skip("adapter unavailable")
	}
	for _, s := range []Sample{{Family: V4, Address: "127.0.0.1"}, {Family: V6, Address: "::1"}} {
		t.Run(string(s.Family), func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 2500*time.Millisecond)
			defer cancel()
			v := icmp(ctx, s)
			if v.Status == Unavailable || v.Status == Timeout {
				t.Skipf("environment: %s", v.Detail)
			}
			if v.Status != OK || v.EchoSent != 1 || v.EchoReceived != 1 {
				t.Fatal(v)
			}
			// Windows often gives only an upper bound (<1 ms) for loopback.
			// Require the explicit unavailable marker and no invented duration.
			if !v.RTTValid {
				if runtime.GOOS != "windows" || v.RTT != 0 || !strings.Contains(v.Detail, "exact RTT unavailable") {
					t.Fatal(v)
				}
				t.Logf("real local echo: %s %s", s.Address, v.Detail)
				return
			}
			t.Logf("real local echo: %s %s", s.Address, v.RTT)
		})
	}
}
func TestTCPRefused(t *testing.T) {
	l, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	s := tcp(ctx, Sample{Family: V4, Address: "127.0.0.1"}, port)
	if s.Status != Failed || s.RTTValid || !strings.Contains(strings.ToLower(s.Detail), "refused") {
		t.Fatalf("%+v", s)
	}
}
