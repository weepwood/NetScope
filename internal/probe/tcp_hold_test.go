package probe

import (
	"context"
	"io"
	"net"
	"strconv"
	"testing"
	"time"
)

func holdFixture(t *testing.T, fn func(net.Conn)) HoldConfig {
	t.Helper()
	l, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { l.Close() })
	done := make(chan struct{})
	go func() {
		defer close(done)
		c, e := l.Accept()
		if e == nil {
			defer c.Close()
			c.SetDeadline(time.Now().Add(2 * time.Second))
			fn(c)
		}
	}()
	t.Cleanup(func() {
		l.Close()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			t.Error("fixture did not terminate")
		}
	})
	h, p, _ := net.SplitHostPort(l.Addr().String())
	port, _ := strconv.Atoi(p)
	return HoldConfig{Host: h, Port: port, Family: V4, Duration: 150 * time.Millisecond}
}
func TestHoldDeadlineWithoutApplicationWrites(t *testing.T) {
	cfg := holdFixture(t, func(c net.Conn) {
		b := make([]byte, 1)
		n, e := c.Read(b)
		if n != 0 || e != io.EOF {
			t.Errorf("client application write or unexpected close %d %v", n, e)
		}
	})
	r := HoldTCP(context.Background(), cfg)
	if r.State != "OK" || r.Outcome != "Observation deadline reached" || !r.Connected || r.Bytes != 0 || r.Observed < cfg.Duration {
		t.Fatal(r)
	}
}
func TestHoldPeerClosureAndCap(t *testing.T) {
	cfg := holdFixture(t, func(c net.Conn) { c.Write([]byte("abc")) })
	r := HoldTCP(context.Background(), cfg)
	if r.State != "Partial" || r.Outcome != "Peer closed the connection" || r.Bytes != 3 {
		t.Fatal(r)
	}
	cfg = holdFixture(t, func(c net.Conn) { c.Write(make([]byte, HoldByteLimit*2)) })
	r = HoldTCP(context.Background(), cfg)
	if r.State != "Partial" || r.Outcome != "Receive byte cap reached" || r.Bytes != HoldByteLimit {
		t.Fatal(r)
	}
}
func TestHoldCancelAfterConnection(t *testing.T) {
	accepted := make(chan struct{})
	cfg := holdFixture(t, func(c net.Conn) { close(accepted); io.Copy(io.Discard, c) })
	cfg.Duration = 2 * time.Second
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { <-accepted; cancel() }()
	r := HoldTCP(ctx, cfg)
	if r.State != "Canceled" || r.Observed >= cfg.Duration {
		t.Fatal(r)
	}
}
func TestHoldRejectsUnboundedAndMultiFamily(t *testing.T) {
	c := HoldConfig{Host: "127.0.0.1", Port: 443, Family: Both, Duration: time.Second}
	if c.Validate() == nil {
		t.Fatal(c)
	}
	c.Family = V4
	c.Duration = 121 * time.Second
	if c.Validate() == nil {
		t.Fatal(c)
	}
}

func TestActiveEchoMatchesAndRejectsMismatch(t *testing.T) {
	cfg := holdFixture(t, func(c net.Conn) { io.Copy(c, c) })
	cfg.Echo = true
	cfg.Duration = 200 * time.Millisecond
	r := HoldTCP(context.Background(), cfg)
	if r.State != "OK" || r.EchoAttempts != 1 || r.EchoSuccess != 1 || r.SentBytes != 16 || r.Bytes != 16 {
		t.Fatal(r)
	}
	cfg = holdFixture(t, func(c net.Conn) { var b [16]byte; io.ReadFull(c, b[:]); b[0] ^= 1; c.Write(b[:]) })
	cfg.Echo = true
	r = HoldTCP(context.Background(), cfg)
	if r.State != "Failed" || r.EchoSuccess != 0 || r.Outcome != "TCP echo response mismatch" {
		t.Fatal(r)
	}
}
func TestActiveEchoTimeout(t *testing.T) {
	cfg := holdFixture(t, func(c net.Conn) { io.Copy(io.Discard, c) })
	cfg.Echo = true
	cfg.Duration = 200 * time.Millisecond
	r := HoldTCP(context.Background(), cfg)
	if r.State != "Timeout" || r.EchoSuccess != 0 || r.Outcome != "TCP echo response timed out" {
		t.Fatal(r)
	}
}
