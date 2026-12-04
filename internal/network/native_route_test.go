package network

import (
	"context"
	"golang.org/x/net/icmp"
	"golang.org/x/net/ipv4"
	"net/netip"
	"testing"
)

func TestNativeICMPMatching(t *testing.T) {
	target := netip.MustParseAddr("192.0.2.1")
	peer := netip.MustParseAddr("192.0.2.2")
	nonce := []byte("unique nonce")
	echo, _ := (&icmp.Message{Type: ipv4.ICMPTypeEchoReply, Body: &icmp.Echo{ID: 7, Seq: 2, Data: nonce}}).Marshal(nil)
	if ok, reached, _ := matchICMP(echo, target, target, 7, 2, nonce); !ok || !reached {
		t.Fatal("echo")
	}
	if ok, _, _ := matchICMP(echo, peer, target, 7, 2, nonce); ok {
		t.Fatal("wrong source")
	}
	q := make([]byte, 28)
	q[0] = 0x45
	q[9] = 1
	copy(q[16:20], target.AsSlice())
	q[20] = 8
	q[25] = 7
	q[27] = 2
	errWire, _ := (&icmp.Message{Type: ipv4.ICMPTypeTimeExceeded, Body: &icmp.TimeExceeded{Data: q}}).Marshal(nil)
	if ok, reached, _ := matchICMP(errWire, peer, target, 7, 2, nonce); !ok || reached {
		t.Fatal("quote")
	}
	if ok, _, _ := matchICMP(errWire, peer, target, 7, 3, nonce); ok {
		t.Fatal("wrong sequence")
	}
}
func TestNativeICMPLoopback(t *testing.T) {
	r := NativeTrace(context.Background(), RouteConfig{Host: "127.0.0.1", Family: "IPv4", MaxHops: 1, Rounds: 1}, nil)
	if r.State == "Unavailable" {
		t.Skip(r.Detail)
	}
	if r.State != "OK" || len(r.Rounds) != 1 || !r.Rounds[0].Reached {
		t.Fatal(r)
	}
}

func TestNativeICMPIPv6Loopback(t *testing.T) {
	r := NativeTrace(context.Background(), RouteConfig{Host: "::1", Family: "IPv6", MaxHops: 1, Rounds: 1}, nil)
	if r.State == "Unavailable" {
		t.Skip(r.Detail)
	}
	if r.State != "OK" || len(r.Rounds) != 1 || !r.Rounds[0].Reached {
		t.Fatal(r)
	}
}

func TestNativeICMPRoundsAndCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	n := 0
	r := NativeTrace(ctx, RouteConfig{Host: "127.0.0.1", Family: "IPv4", MaxHops: 1, Rounds: 3}, func(v RouteRound) {
		n++
		if n == 2 {
			cancel()
		}
	})
	if r.State == "Unavailable" {
		t.Skip(r.Detail)
	}
	if r.State != "Canceled" || n != 2 || !r.Rounds[0].Reached || !r.Rounds[1].Reached {
		t.Fatal(r)
	}
}
