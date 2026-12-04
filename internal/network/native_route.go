package network

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"time"

	"golang.org/x/net/icmp"
	"golang.org/x/net/ipv4"
	"golang.org/x/net/ipv6"
)

func ValidateNativeRoute(c RouteConfig) error {
	if c.Rounds < 1 || c.Rounds > 10 || c.MaxHops < 1 || c.MaxHops > 20 || c.Rounds*c.MaxHops > 100 {
		return errors.New("native route budget: at most 100 hop probes")
	}
	x := c
	x.Rounds = 1
	return ValidateRoute(x)
}

// Match only an echo carrying our nonce or a quoted echo request addressed
// to our target with the expected ID and sequence. Never accept a bare TTL error.
func matchICMP(raw []byte, peer, target netip.Addr, id, seq int, nonce []byte) (matched, reached, unreachable bool) {
	v4 := target.Is4()
	proto := 58
	if v4 {
		proto = 1
	}
	m, e := icmp.ParseMessage(proto, raw)
	if e != nil {
		return
	}
	var quote []byte
	switch b := m.Body.(type) {
	case *icmp.Echo:
		if v4 && m.Type != ipv4.ICMPTypeEchoReply || !v4 && m.Type != ipv6.ICMPTypeEchoReply {
			return
		}
		return peer == target && b.ID == id && b.Seq == seq && bytes.Equal(b.Data, nonce), peer == target && b.ID == id && b.Seq == seq && bytes.Equal(b.Data, nonce), false
	case *icmp.TimeExceeded:
		if m.Code != 0 {
			return
		}
		quote = b.Data
	case *icmp.DstUnreach:
		quote = b.Data
		unreachable = true
	default:
		return
	}
	var offset int
	if v4 {
		if len(quote) < 20 || quote[0]>>4 != 4 || quote[9] != 1 {
			return false, false, false
		}
		offset = int(quote[0]&15) * 4
		if offset < 20 || len(quote) < offset+8 {
			return false, false, false
		}
		if netip.AddrFrom4([4]byte(quote[16:20])) != target || quote[offset] != 8 {
			return false, false, false
		}
	} else {
		if len(quote) < 48 || quote[0]>>4 != 6 || quote[6] != 58 || netip.AddrFrom16([16]byte(quote[24:40])) != target || quote[40] != 128 {
			return false, false, false
		}
		offset = 40
	}
	if quote[offset+1] != 0 || int(binary.BigEndian.Uint16(quote[offset+4:offset+6])) != id || int(binary.BigEndian.Uint16(quote[offset+6:offset+8])) != seq {
		return false, false, false
	}
	if available := min(len(quote)-offset-8, len(nonce)); available > 0 && !bytes.Equal(quote[offset+8:offset+8+available], nonce[:available]) {
		return false, false, false
	}
	return true, false, unreachable
}
func NativeTrace(parent context.Context, c RouteConfig, emit func(RouteRound)) (r RouteReport) {
	start := time.Now()
	defer func() { r.Duration = time.Since(start) }()
	r = RouteReport{Target: c.Host, Family: c.Family, State: "Unavailable", Detail: "Native ICMP socket unavailable; use system trace explicitly"}
	if e := ValidateNativeRoute(c); e != nil {
		r.Detail = e.Error()
		return
	}
	ctx, cancel := context.WithTimeout(parent, 120*time.Second)
	defer cancel()
	resolve, stop := context.WithTimeout(ctx, 5*time.Second)
	addr, f, e := resolveRoute(resolve, c.Host, c.Family)
	stop()
	if e != nil {
		if ctx.Err() != nil {
			r.State = stopState(ctx)
		} else {
			r.Detail = "Target resolution failed or no matching address"
		}
		return
	}
	target, e := netip.ParseAddr(addr)
	if e != nil {
		return
	}
	r.Address = addr
	r.Family = f
	network, bind, rawNetwork := "udp4", "0.0.0.0", "ip4:icmp"
	if target.Is6() {
		network, bind, rawNetwork = "udp6", "::", "ip6:ipv6-icmp"
	}
	// Raw sockets are used only if already permitted. No privilege escalation.
	conn, e := icmp.ListenPacket(rawNetwork, bind)
	rawMode := e == nil
	if e != nil {
		conn, e = icmp.ListenPacket(network, bind)
	}
	if e != nil {
		return
	}
	defer conn.Close()
	closeOnCancel := context.AfterFunc(ctx, func() { conn.Close() })
	defer closeOnCancel()
	var token [18]byte
	if _, e = rand.Read(token[:]); e != nil {
		return
	}
	id := int(binary.BigEndian.Uint16(token[:2]))
	if id == 0 {
		id = 1
	}
	seq := 0
	r.Detail = "Native ICMP echo; matched replies only. Intermediate non-response is not forwarding loss."
	if !rawMode {
		r.Detail += " Datagram ICMP: kernel may suppress TTL errors or rewrite identifiers."
	}
	r.State = "Partial"
	dstIP := net.IP(target.AsSlice())
	var dst net.Addr = &net.UDPAddr{IP: dstIP}
	if rawMode {
		dst = &net.IPAddr{IP: dstIP}
	}
	buf := make([]byte, 2048)
	for round := 1; round <= c.Rounds; round++ {
		rr := RouteRound{Number: round, State: "Partial"}
		for ttl := 1; ttl <= c.MaxHops; ttl++ {
			if ctx.Err() != nil {
				rr.State = stopState(ctx)
				break
			}
			if target.Is4() {
				e = conn.IPv4PacketConn().SetTTL(ttl)
			} else {
				e = conn.IPv6PacketConn().SetHopLimit(ttl)
			}
			if e != nil {
				rr.State = "Unavailable"
				break
			}
			seq++
			var typ icmp.Type = ipv4.ICMPTypeEcho
			if target.Is6() {
				typ = ipv6.ICMPTypeEchoRequest
			}
			nonce := binary.BigEndian.AppendUint16(append([]byte(nil), token[2:]...), uint16(seq))
			wire, e := (&icmp.Message{Type: typ, Code: 0, Body: &icmp.Echo{ID: id, Seq: seq, Data: nonce}}).Marshal(nil)
			if e != nil {
				rr.State = "Unavailable"
				break
			}
			sent := time.Now()
			deadline := sent.Add(900 * time.Millisecond)
			if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
				deadline = d
			}
			if e = conn.SetDeadline(deadline); e != nil {
				rr.State = "Unavailable"
				break
			}
			n, e := conn.WriteTo(wire, dst)
			if e != nil || n != len(wire) {
				if ctx.Err() != nil {
					rr.State = stopState(ctx)
				} else {
					rr.State = "Unavailable"
				}
				break
			}
			h := Hop{TTL: ttl}
			// Linux datagram ping sockets can rewrite ID. Only trust the assigned
			// local UDP identifier when exposed; otherwise quoted errors must match ours.
			expectedID := id
			if !rawMode {
				if local, ok := conn.LocalAddr().(*net.UDPAddr); ok && local.Port > 0 {
					expectedID = local.Port
				}
			}
			for {
				n, peer, e := conn.ReadFrom(buf)
				if e != nil {
					if ctx.Err() != nil {
						rr.State = stopState(ctx)
						break
					}
					var ne net.Error
					if errors.As(e, &ne) && ne.Timeout() {
						h.Unanswered = 1
					} else {
						rr.State = "Unavailable"
					}
					break
				}
				var ip net.IP
				switch a := peer.(type) {
				case *net.IPAddr:
					ip = a.IP
				case *net.UDPAddr:
					ip = a.IP
				}
				source, ok := netip.AddrFromSlice(ip)
				if !ok {
					continue
				}
				matched, reached, unreachable := matchICMP(buf[:n], source.Unmap(), target, expectedID, seq, nonce)
				if !matched {
					continue
				}
				h.Addresses = []string{source.Unmap().String()}
				h.Replies = []float64{float64(time.Since(sent)) / float64(time.Millisecond)}
				h.Unreachable = unreachable
				rr.Reached = reached
				break
			}
			if len(h.Replies) > 0 || h.Unanswered > 0 {
				rr.Hops = append(rr.Hops, h)
			}
			if rr.Reached || h.Unreachable || rr.State != "Partial" {
				break
			}
			// No burst of high-rate probes.
			timer := time.NewTimer(100 * time.Millisecond)
			select {
			case <-ctx.Done():
				timer.Stop()
			case <-timer.C:
			}
		}
		if rr.Reached && rr.State == "Partial" {
			rr.State = "OK"
		}
		r.Rounds = append(r.Rounds, rr)
		if emit != nil {
			emit(rr)
		}
		if ctx.Err() != nil {
			r.State = stopState(ctx)
			return
		}
		if rr.State == "Unavailable" {
			r.State = "Unavailable"
			return
		}
		if round < c.Rounds {
			timer := time.NewTimer(time.Second)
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
	for _, rr := range r.Rounds {
		if rr.Reached {
			reached++
		}
	}
	if reached == c.Rounds {
		r.State = "OK"
	}
	r.Detail += fmt.Sprintf(" Destination replies %d/%d.", reached, len(r.Rounds))
	return
}
