package networklab

import (
	"context"
	"testing"
	"time"
)

func TestQUICRunsThroughLoopbackFaultRelay(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	r, err := RunQUIC(ctx, FaultConfig{Delay: 2 * time.Millisecond, Jitter: time.Millisecond, Seed: 20261204}, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if r.Protocol.State != "Complete" || r.Protocol.HTTPVersion != "HTTP/3.0" || r.Protocol.QUIC == nil || !r.Protocol.TLS.Verified || r.Protocol.Bytes == 0 {
		t.Fatalf("%+v", r.Protocol)
	}
	if r.Relay.ClientToServer.Forwarded == 0 || r.Relay.ServerToClient.Forwarded == 0 || r.Relay.Duration <= 0 {
		t.Fatalf("%+v", r.Relay)
	}
	t.Logf("HTTP/3 %s · RTT %s · relay c2s %d/%d · s2c %d/%d · elapsed %s",
		r.Protocol.HTTPVersion, r.Protocol.QUIC.SmoothedRTT,
		r.Relay.ClientToServer.Forwarded, r.Relay.ClientToServer.Dropped,
		r.Relay.ServerToClient.Forwarded, r.Relay.ServerToClient.Dropped, r.Elapsed)
}

func TestQUICLabRejectsUnsafeFaultAndTimeout(t *testing.T) {
	if _, err := RunQUIC(context.Background(), FaultConfig{LossPercent: 90}, time.Second); err == nil {
		t.Fatal("unsafe loss accepted")
	}
	if _, err := RunQUIC(context.Background(), FaultConfig{}, 20*time.Second); err == nil {
		t.Fatal("unbounded deadline accepted")
	}
}
