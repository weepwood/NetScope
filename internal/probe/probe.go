package probe

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
)

type Family string

const (
	Auto Family = "Auto"
	V4   Family = "IPv4"
	V6   Family = "IPv6"
	Both Family = "Compare"
)

type Kind string

const (
	TCP  Kind = "TCP"
	ICMP Kind = "ICMP"
)

type Status string

const (
	OK          Status = "OK"
	Failed      Status = "Failed"
	Timeout     Status = "Timeout"
	Unavailable Status = "Unavailable"
	Canceled    Status = "Canceled"
	NoReply     Status = "No reply"
)

type Sample struct {
	Index                  int
	Family                 Family
	Address                string
	Status                 Status
	RTT                    time.Duration
	RTTValid               bool
	EchoSent, EchoReceived int
	Detail                 string
}
type Config struct {
	Host              string
	Port              int
	Family            Family
	Kind              Kind
	Count             int
	Interval, Timeout time.Duration
}
type Stats struct {
	Attempted, Success, Failures, Excluded int
	EchoSent, EchoReceived, EchoUnknown    int
	Min, Mean, Max, P50, P95, P99, Jitter  time.Duration
	HasRTT, HasJitter                      bool
}

func Summarize(samples []Sample) Stats {
	var s Stats
	var vals []time.Duration
	var sum, delta time.Duration
	var pairs int
	prevByFamily := map[Family]Sample{}
	for _, v := range samples {
		prev := prevByFamily[v.Family]
		if v.Status == Unavailable || v.Status == Canceled {
			s.Excluded++
			delete(prevByFamily, v.Family)
			continue
		}
		s.Attempted++
		s.EchoSent += v.EchoSent
		s.EchoReceived += v.EchoReceived
		if v.EchoSent == 0 {
			s.EchoUnknown++
		}
		if v.Status != OK {
			s.Failures++
			delete(prevByFamily, v.Family)
			continue
		}
		s.Success++
		if !v.RTTValid {
			delete(prevByFamily, v.Family)
			continue
		}
		vals = append(vals, v.RTT)
		sum += v.RTT
		if prev.Status == OK && prev.RTTValid && v.Index == prev.Index+1 {
			d := v.RTT - prev.RTT
			if d < 0 {
				d = -d
			}
			delta += d
			pairs++
		}
		prevByFamily[v.Family] = v
	}

	if len(vals) == 0 {
		return s
	}
	s.HasRTT = true
	sort.Slice(vals, func(i, j int) bool { return vals[i] < vals[j] })
	s.Min = vals[0]
	s.Max = vals[len(vals)-1]
	s.Mean = sum / time.Duration(len(vals))
	percentile := func(p int) time.Duration { return vals[(len(vals)*p+99)/100-1] }
	s.P50 = percentile(50)
	s.P95 = percentile(95)
	s.P99 = percentile(99)
	if pairs > 0 {
		s.HasJitter = true
		s.Jitter = delta / time.Duration(pairs)
	}
	return s
}
func Host(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if ip, e := netip.ParseAddr(raw); e == nil && ip.Zone() == "" {
		if ip.IsMulticast() || ip.IsUnspecified() || ip.String() == "255.255.255.255" {
			return "", fmt.Errorf("use a unicast destination")
		}
		return ip.Unmap().String(), nil
	}
	if len(raw) > 253 || raw == "" {
		return "", fmt.Errorf("enter a hostname or IP address")
	}
	for _, label := range strings.Split(strings.TrimSuffix(raw, "."), ".") {
		if len(label) < 1 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return "", fmt.Errorf("invalid hostname")
		}
		for _, ch := range label {
			if !(ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z' || ch >= '0' && ch <= '9' || ch == '-') {
				return "", fmt.Errorf("use an ASCII hostname or IP (no URL, port or zone ID)")
			}
		}
	}
	return raw, nil
}
func (c Config) Validate() error {
	if _, e := Host(c.Host); e != nil {
		return e
	}
	if c.Kind != TCP && c.Kind != ICMP {
		return fmt.Errorf("invalid probe type")
	}
	if c.Kind == TCP && (c.Port < 1 || c.Port > 65535) {
		return fmt.Errorf("port must be 1–65535")
	}
	if c.Family != Auto && c.Family != V4 && c.Family != V6 && c.Family != Both {
		return fmt.Errorf("invalid address family")
	}
	if c.Count < 1 || c.Count > 30 || c.Interval < 100*time.Millisecond || c.Interval > 10*time.Second || c.Timeout < 100*time.Millisecond || c.Timeout > 10*time.Second {
		return fmt.Errorf("invalid sampling limits")
	}
	return nil
}
func addresses(ctx context.Context, host string) ([]net.IPAddr, error) {
	if ip := net.ParseIP(host); ip != nil {
		return []net.IPAddr{{IP: ip}}, nil
	}
	return net.DefaultResolver.LookupIPAddr(ctx, host)
}
func choose(ips []net.IPAddr, f Family) (string, Family) {
	for _, ip := range ips {
		if ip.IP.IsMulticast() || ip.IP.IsUnspecified() || ip.IP.Equal(net.IPv4bcast) || ip.Zone != "" {
			continue
		}
		actual := V6
		if ip.IP.To4() != nil {
			actual = V4
		}
		if f == Auto || f == actual {
			return ip.String(), actual
		}
	}
	return "", f
}
func Run(ctx context.Context, c Config, emit func(Sample)) error {
	if err := c.Validate(); err != nil {
		return err
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	c.Host, _ = Host(c.Host)
	resolveCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	ips, err := addresses(resolveCtx, c.Host)
	cancel()
	if err != nil {
		return fmt.Errorf("resolve target: %w", err)
	}
	fs := []Family{c.Family}
	if c.Family == Both {
		fs = []Family{V4, V6}
	}
	type target struct {
		address string
		family  Family
	}
	var targets []target
	for _, f := range fs {
		ip, actual := choose(ips, f)
		if ip == "" {
			emit(Sample{Family: f, Status: Unavailable, Detail: "No matching address"})
			continue
		}
		targets = append(targets, target{ip, actual})
	}
	if len(targets) == 0 {
		return nil
	}
	disabled := map[Family]bool{}
	for i := 1; i <= c.Count; i++ {
		for _, t := range targets {
			if disabled[t.family] {
				continue
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
			s := Sample{Index: i, Family: t.family, Address: t.address}
			sampleCtx, stop := context.WithTimeout(ctx, c.Timeout)
			if c.Kind == TCP {
				s = tcp(sampleCtx, s, c.Port)
			} else {
				s = icmp(sampleCtx, s)
			}
			stop()
			if ctx.Err() != nil {
				s.Status = Canceled
				s.RTT = 0
				s.RTTValid = false
				s.EchoSent = 0
				s.EchoReceived = 0
				s.Detail = ctx.Err().Error()
			}
			emit(s)
			if s.Status == Unavailable {
				disabled[t.family] = true
			} // do not repeatedly invoke unsupported tools
			if ctx.Err() != nil {
				return ctx.Err()
			}
		}
		if len(disabled) == len(targets) {
			return nil
		}
		if i < c.Count {
			timer := time.NewTimer(c.Interval)
			select {
			case <-ctx.Done():
				timer.Stop()
				return ctx.Err()
			case <-timer.C:
			}
		}
	}
	return nil
}
func tcp(ctx context.Context, s Sample, port int) Sample {
	start := time.Now()
	d := net.Dialer{}
	conn, err := d.DialContext(ctx, "tcp", net.JoinHostPort(s.Address, strconv.Itoa(port)))
	if err != nil {
		s.Status = Failed
		s.Detail = err.Error()
		var ne net.Error
		if errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.As(err, &ne) && ne.Timeout() {
			s.Status = Timeout
		}
		return s
	}
	s.RTT = time.Since(start)
	conn.Close()
	s.RTTValid = true
	s.Status = OK
	s.Detail = "TCP handshake completed"
	return s
}

var rttRE = regexp.MustCompile(`(?i)\btime[=<]([0-9]+(?:\.[0-9]+)?)\s*ms`)
var packetRE = regexp.MustCompile(`(?i)\b([0-9]+) packets? transmitted,\s*([0-9]+)(?: packets?)? received\b`)
var windowsRTTRE = regexp.MustCompile(`(?i)(?:time|時間|时间)\s*[=<]\s*([0-9]+(?:\.[0-9]+)?)\s*(?:ms|毫秒|ミリ秒)`)
var windowsRTTLessRE = regexp.MustCompile(`(?i)(?:time|時間|时间)\s*<`)
var windowsPacketRE = regexp.MustCompile(`(?is)(?:Packets|数据包|パケット(?:数)?)\s*[:：].*?(?:Sent|已发送|送信)\s*=\s*([0-9]+).*?(?:Received|已接收|受信)\s*=\s*([0-9]+)`)

func icmp(ctx context.Context, s Sample) Sample {
	var cmd string
	var args []string
	switch runtime.GOOS {
	case "darwin":
		if s.Family == V6 {
			cmd = "/sbin/ping6"
			args = []string{"-n", "-c", "1"}
		} else {
			cmd = "/sbin/ping"
			args = []string{"-n", "-c", "1", "-W", "2000", "-t", "2"}
		}
	case "linux":
		cmd = "ping"
		flag := "-4"
		if s.Family == V6 {
			flag = "-6"
		}
		args = []string{flag, "-n", "-c", "1", "-W", "2"}
	case "windows":
		cmd = "ping.exe"
		flag := "-4"
		if s.Family == V6 {
			flag = "-6"
		}
		args = []string{flag, "-n", "1", "-w", "2000"}
	default:
		s.Status = Unavailable
		s.Detail = "ICMP adapter not verified on this OS"
		return s
	}
	args = append(args, s.Address)
	command := exec.CommandContext(ctx, cmd, args...)
	command.Env = append(os.Environ(), "LC_ALL=C", "LANG=C")
	// Let ping print actual packet counts on deadline; forced kill after a bounded grace period.
	if runtime.GOOS != "windows" {
		command.Cancel = func() error { return command.Process.Signal(os.Interrupt) }
	}
	command.WaitDelay = 500 * time.Millisecond
	output, err := command.CombinedOutput()
	return parsePing(ctx, s, string(output), err)
}
func parsePing(ctx context.Context, s Sample, out string, err error) Sample {
	lower := strings.ToLower(out)
	if strings.Contains(lower, "operation not permitted") || strings.Contains(lower, "permission denied") || errors.Is(err, exec.ErrNotFound) || errors.Is(err, os.ErrNotExist) {
		s.Status = Unavailable
		s.Detail = "ICMP unavailable: tool missing or permission denied"
		return s
	}
	m := packetRE.FindStringSubmatch(out)
	if len(m) != 3 {
		m = windowsPacketRE.FindStringSubmatch(out)
	}
	if len(m) == 3 {
		sent, e1 := strconv.Atoi(m[1])
		received, e2 := strconv.Atoi(m[2])
		if e1 == nil && e2 == nil && sent == 1 && received >= 0 && received <= 1 {
			s.EchoSent = sent
			s.EchoReceived = received
		}
	}
	if s.EchoReceived == 1 {
		s.Status = OK
		s.Detail = "ICMP echo reply"
		rtt := rttRE.FindStringSubmatch(out)
		if len(rtt) != 2 {
			rtt = windowsRTTRE.FindStringSubmatch(out)
		}
		lessThan := windowsRTTLessRE.MatchString(out)
		if len(rtt) == 2 && !lessThan {
			if v, e := strconv.ParseFloat(rtt[1], 64); e == nil && v >= 0 && v < 60000 {
				s.RTT = time.Duration(v * float64(time.Millisecond))
				s.RTTValid = true
			}
		}
		if !s.RTTValid {
			s.Detail += "; exact RTT unavailable"
		}
		return s
	}
	if s.EchoSent == 1 {
		s.Status = NoReply
		s.Detail = "One echo sent; no reply reported"
		return s
	}
	if ctx.Err() != nil {
		s.Status = Timeout
		s.Detail = "Probe deadline exceeded; transmission not confirmed"
		return s
	}
	s.Status = Unavailable
	s.Detail = "ICMP command failed or packet summary unavailable"
	if err != nil {
		s.Detail += ": " + err.Error()
	}
	return s
}
