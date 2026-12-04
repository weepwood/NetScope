package session

import (
	"encoding/hex"
	"errors"
	"math"
	"net"
	"net/url"
	"netscope/internal/probe"
	"strconv"
	"strings"
	"time"
)

func validDuration(v time.Duration) bool { return v >= 0 && v <= MaxDuration+5*time.Second }
func oneOf(v string, options ...string) bool {
	for _, x := range options {
		if v == x {
			return true
		}
	}
	return false
}
func validState(v string) bool {
	return oneOf(v, "OK", "Complete", "Partial", "Failed", "Timeout", "Canceled", "Unavailable", "Skipped", "Limited")
}
func validOrigin(raw string, proxy bool) bool {
	u, e := url.Parse(raw)
	if e != nil || u == nil || len(raw) > 512 || u.User != nil || u.Hostname() == "" || u.Path != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.Contains(raw, "#") || strings.Contains(u.Host, "%") || strings.HasSuffix(u.Host, ":") {
		return false
	}
	if proxy {
		if !oneOf(u.Scheme, "http", "https", "socks5", "socks5h") || u.Port() == "" {
			return false
		}
	} else if !oneOf(u.Scheme, "http", "https") {
		return false
	}
	if p := u.Port(); p != "" {
		n, e := strconv.Atoi(p)
		if e != nil || n < 1 || n > 65535 {
			return false
		}
	}
	_, e = probe.Host(u.Hostname())
	return e == nil
}

// Validate the bounded, typed archive independently of the runner. No payload
// strings or arbitrary protocol details are accepted into session evidence.
func (s Session) Validate() error {
	bad := errors.New("invalid session evidence")
	id, e := hex.DecodeString(s.ID)
	if e != nil || len(id) != 16 || s.ID != strings.ToLower(s.ID) || s.Started.IsZero() || !validDuration(s.Duration) || !oneOf(s.State, "Complete", "Partial", "Timeout", "Canceled") || !validOrigin(s.Plan.Origin, false) || !oneOf(s.Plan.Family, "Auto", "IPv4", "IPv6") {
		return bad
	}
	if s.Plan.ProxyOrigin != "" && !validOrigin(s.Plan.ProxyOrigin, true) {
		return bad
	}
	if !validPlanOptions(s.Plan) {
		return bad
	}
	expected := kinds(s.Plan)
	if len(s.Stages) != len(expected) {
		return bad
	}
	var end time.Duration
	skipped, nonOK := false, false
	for i, st := range s.Stages {
		if st.Kind != expected[i] || !validState(st.State) || !validDuration(st.Offset) || !validDuration(st.Duration) || st.Offset < end || st.Offset+st.Duration > s.Duration || !validHTTP(st.HTTPStatus) {
			return bad
		}
		if st.Peer != "" {
			switch st.Kind {
			case "Connection":
				if safePeer(st.Peer) != st.Peer {
					return bad
				}
			case "Repeated route":
				if net.ParseIP(st.Peer) == nil {
					return bad
				}
			default:
				return bad
			}
		}
		end = st.Offset + st.Duration
		if skipped && st.State != "Skipped" {
			return bad
		}
		if st.State == "Skipped" {
			skipped = true
		}
		if st.State != "OK" {
			nonOK = true
		}
		if st.State == "Skipped" && (st.Duration != 0 || st.Peer != "" || st.HTTPStatus != 0 || len(st.Steps)+len(st.TCP)+len(st.Rounds)+len(st.Observations) != 0) {
			return bad
		}
		if st.Kind != "Connection" && (len(st.Steps) > 0 || st.HTTPStatus != 0) || st.Kind != "TCP stability" && len(st.TCP) > 0 || st.Kind != "Repeated route" && len(st.Rounds) > 0 || st.Kind != "Protocol observation" && len(st.Observations) > 0 {
			return bad
		}
		limit, _ := tcpSettings(s.Plan)
		if st.Kind == "Connection" && st.State != "Skipped" && len(st.Steps) != 4 {
			return bad
		}
		if st.Kind == "TCP stability" && st.State == "OK" && len(st.TCP) != limit {
			return bad
		}
		if st.Kind == "Repeated route" && st.State == "OK" && len(st.Rounds) != 3 {
			return bad
		}
		if st.Kind == "Protocol observation" && st.State == "OK" && (len(st.Observations) == 0 || s.Plan.ProxyOrigin != "" && len(st.Observations) != 2) {
			return bad
		}
		if len(st.Steps) > 4 || len(st.TCP) > limit || len(st.Rounds) > 3 || len(st.Observations) > 2 {
			return bad
		}
		for j, x := range st.Steps {
			if x.Name != []string{"DNS", "TCP", "TLS", "HTTP"}[j] || !validState(x.State) || !validDuration(x.Duration) || x.Duration > st.Duration {
				return bad
			}
		}
		var at time.Duration
		for j, x := range st.TCP {
			if st.State == "OK" && x.State != "OK" {
				return bad
			}
			if x.At < at || x.At > st.Duration || !validDuration(x.RTT) || x.RTT > st.Duration || !oneOf(x.State, "OK", "Failed", "Timeout", "Canceled", "Unavailable") || !oneOf(x.Family, "Auto", "IPv4", "IPv6") || x.Index != j+1 && !(j == 0 && x.Index == 0 && x.State == "Unavailable") || x.HasRTT != (x.State == "OK") || x.Address != "" && net.ParseIP(x.Address) == nil {
				return bad
			}
			at = x.At
		}
		at = 0
		for j, r := range st.Rounds {
			if st.State == "OK" && (r.State != "OK" || !r.Reached) {
				return bad
			}
			if r.Number != j+1 || r.At < at || r.At > st.Duration || !validState(r.State) || len(r.Hops) > 10 {
				return bad
			}
			at = r.At
			ttl := 0
			for _, h := range r.Hops {
				if h.TTL <= ttl || h.TTL > 10 || len(h.Addresses) > 8 || h.Unanswered == (h.RTTMS != nil) {
					return bad
				}
				ttl = h.TTL
				if h.RTTMS != nil && (math.IsNaN(*h.RTTMS) || math.IsInf(*h.RTTMS, 0) || *h.RTTMS < 0 || *h.RTTMS > 60000) {
					return bad
				}
				for _, a := range h.Addresses {
					if net.ParseIP(a) == nil {
						return bad
					}
				}
			}
		}
		at = 0
		for j, r := range st.Observations {
			if st.State == "OK" && r.State != "Complete" {
				return bad
			}
			if !r.HasHeaders && r.HTTPStatus != 0 || r.HasHeaders && r.HTTPStatus == 0 || r.Reads == 0 && (r.FirstRead != 0 || r.MaxReadGap != 0 || r.ReadTail != 0) || r.Reads < 2 && r.MaxReadGap != 0 {
				return bad
			}
			if r.Route != []string{"Direct", "Proxy"}[j] || j == 1 && s.Plan.ProxyOrigin == "" || !validState(r.State) || r.Offset < at || !validDuration(r.Offset) || !validDuration(r.Total) || r.Offset+r.Total > st.Duration || !validHTTP(r.HTTPStatus) || !validHTTP(r.CONNECT) || !oneOf(r.HTTPVersion, "", "HTTP/1.0", "HTTP/1.1", "HTTP/2.0", "HTTP/3.0") || r.Reads < 0 || r.Reads > 1048577 || r.Bytes < 0 || r.Bytes > 1048577 || len(r.ReadSamples) > 64 || int64(len(r.ReadSamples)) > r.Reads || len(r.Events) > 20 || len(r.Spans) > 64 {
				return bad
			}
			if (r.HTTPVersion == "HTTP/3.0" && !s.Plan.HTTP3) || (s.Plan.HTTP3 && r.HasHeaders && r.HTTPVersion != "HTTP/3.0") || s.Plan.HTTP3 && r.CONNECT != 0 {
				return bad
			}
			if r.Remote != "" {
				if safePeer(r.Remote) != r.Remote {
					return bad
				}
			}
			for _, v := range []time.Duration{r.FirstByte, r.Headers, r.FirstRead, r.MaxReadGap, r.ReadTail} {
				if v < 0 || v > r.Total {
					return bad
				}
			}
			for _, sp := range r.Spans {
				if !validSpanName(sp.Name) || !oneOf(sp.State, "OK", "Failed", "Incomplete", "Timeout", "Canceled", "Limited", "Complete", "Partial") || sp.Start < 0 || sp.End < sp.Start || sp.End > r.Total {
					return bad
				}
			}
			if int64(len(r.ReadSamples)) != min(r.Reads, 64) {
				return bad
			}
			if r.Reads > 0 {
				var bytes int64
				for _, sample := range r.ReadSamples {
					if sample.Bytes == 0 {
						return bad
					}
					bytes += int64(sample.Bytes)
				}
				if bytes > r.Bytes || r.Reads <= 64 && bytes != r.Bytes || r.FirstRead != r.ReadSamples[0].At {
					return bad
				}
			}
			if !validReads(r.ReadSamples, r.Total) || !validReads(r.Events, r.Total) {
				return bad
			}
			at = r.Offset + r.Total
		}
	}
	if s.State == "Complete" && nonOK || s.State == "Partial" && !nonOK || skipped && !oneOf(s.State, "Canceled", "Timeout") {
		return bad
	}
	return nil
}
func validHTTP(n int) bool { return n == 0 || n >= 100 && n <= 599 }
func validReads(rows []Read, total time.Duration) bool {
	var at time.Duration
	for _, r := range rows {
		if r.At < at || r.At > total || r.Bytes < 0 || r.Bytes > 1048577 {
			return false
		}
		at = r.At
	}
	return true
}

func validSpanName(v string) bool {
	return oneOf(v, "Acquire connection", "Client DNS", "Target DNS (local)", "TCP connect", "TLS handshake", "Request written", "First response byte", "Response headers", "Proxy CONNECT response", "SOCKS5 connection", "Response body", "SSE observation", "QUIC handshake")
}
