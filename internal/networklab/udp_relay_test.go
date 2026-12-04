package networklab

import (
	"context"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"
)

func echoUDP(t *testing.T) (net.PacketConn, func()) {
	t.Helper()
	pc, e := net.ListenPacket("udp4", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		b := make([]byte, 2048)
		for {
			n, a, e := pc.ReadFrom(b)
			if e != nil {
				return
			}
			_, _ = pc.WriteTo(b[:n], a)
		}
	}()
	return pc, func() { pc.Close(); <-done }
}
func relayClient(t *testing.T, addr string) (*net.UDPConn, func()) {
	t.Helper()
	ap, e := net.ResolveUDPAddr("udp4", addr)
	if e != nil {
		t.Fatal(e)
	}
	c, e := net.DialUDP("udp4", nil, ap)
	if e != nil {
		t.Fatal(e)
	}
	return c, func() { c.Close() }
}
func TestUDPRelayLoopbackForwardDelayAndJitter(t *testing.T) {
	server, stop := echoUDP(t)
	defer stop()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	r, e := StartUDPRelay(ctx, server.LocalAddr().String(), FaultConfig{Delay: 5 * time.Millisecond, Jitter: 2 * time.Millisecond, Seed: 7})
	if e != nil {
		t.Fatal(e)
	}
	client, closeClient := relayClient(t, r.Addr())
	defer closeClient()
	_ = client.SetDeadline(time.Now().Add(time.Second))
	start := time.Now()
	if _, e = client.Write([]byte("NetScope local UDP fixture")); e != nil {
		t.Fatal(e)
	}
	buf := make([]byte, 128)
	n, e := client.Read(buf)
	if e != nil || string(buf[:n]) != "NetScope local UDP fixture" {
		t.Fatalf("%q %v", buf[:n], e)
	}
	if time.Since(start) < 5*time.Millisecond {
		t.Fatal("configured relay delay was not applied")
	}
	s := r.Close()
	if s.ClientToServer.Forwarded != 1 || s.ServerToClient.Forwarded != 1 || s.ClientToServer.BytesForwarded == 0 || s.Duration <= 0 {
		t.Fatalf("%+v", s)
	}
}
func TestUDPRelayLossAndPacketBudget(t *testing.T) {
	server, stop := echoUDP(t)
	defer stop()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	r, e := StartUDPRelay(ctx, server.LocalAddr().String(), FaultConfig{LossPercent: 20, Seed: 1, MaxPackets: 10, MaxBytes: 4096, QueueDepth: 8})
	if e != nil {
		t.Fatal(e)
	}
	client, closeClient := relayClient(t, r.Addr())
	defer closeClient()
	_ = client.SetDeadline(time.Now().Add(30 * time.Millisecond))
	for i := 0; i < 20; i++ {
		_, _ = client.Write([]byte(fmt.Sprintf("packet-%02d", i)))
	}
	buf := make([]byte, 128)
	for {
		if _, e = client.Read(buf); e != nil {
			break
		}
	}
	s := r.Close()
	if s.ClientToServer.LimitDrops == 0 || s.ClientToServer.Dropped == 0 {
		t.Fatalf("limits/loss not recorded: %+v", s.ClientToServer)
	}
	if s.ClientToServer.Forwarded+s.ClientToServer.Dropped != s.ClientToServer.Received {
		t.Fatalf("accounting mismatch: %+v", s.ClientToServer)
	}
}
func TestUDPRelayBoundedQueueAndCancellation(t *testing.T) {
	server, stop := echoUDP(t)
	defer stop()
	ctx, cancel := context.WithCancel(context.Background())
	r, e := StartUDPRelay(ctx, server.LocalAddr().String(), FaultConfig{Delay: 100 * time.Millisecond, Seed: 2, MaxPackets: 200, MaxBytes: 1 << 20, QueueDepth: 1})
	if e != nil {
		t.Fatal(e)
	}
	client, closeClient := relayClient(t, r.Addr())
	defer closeClient()
	for i := 0; i < 30; i++ {
		_, _ = client.Write([]byte("burst"))
	}
	time.Sleep(20 * time.Millisecond)
	cancel()
	s := r.Close()
	if s.ClientToServer.QueueDrops == 0 {
		t.Fatalf("expected bounded queue drops: %+v", s.ClientToServer)
	}
	if s.Duration <= 0 {
		t.Fatal(s)
	}
}
func TestUDPRelayRejectsNonLoopbackAndUnsafeBudgets(t *testing.T) {
	for _, target := range []string{"192.0.2.1:53", "0.0.0.0:53", "127.0.0.1:0", "localhost:53", "[ff02::1]:53"} {
		if _, e := StartUDPRelay(context.Background(), target, FaultConfig{}); e == nil {
			t.Errorf("accepted target %s", target)
		}
	}
	for _, cfg := range []FaultConfig{{LossPercent: 21}, {Delay: time.Second}, {Jitter: time.Second}, {MaxPackets: DefaultMaxPackets + 1}, {MaxBytes: DefaultMaxBytes + 1}, {QueueDepth: DefaultQueueDepth + 1}} {
		if _, e := cfg.normalized(); e == nil {
			t.Errorf("accepted unsafe config %+v", cfg)
		}
	}
	r, e := StartUDPRelay(context.Background(), strings.TrimSpace("127.0.0.1:9"), FaultConfig{})
	if e != nil {
		t.Fatal(e)
	}
	r.Close()
}
