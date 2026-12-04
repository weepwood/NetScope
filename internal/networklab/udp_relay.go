package networklab

import (
	"context"
	"errors"
	"math"
	"math/rand"
	"net"
	"net/netip"
	"sync"
	"sync/atomic"
	"time"
)

const (
	DefaultMaxPackets = 4096
	DefaultMaxBytes   = 8 << 20
	DefaultQueueDepth = 128
)

type FaultConfig struct {
	LossPercent float64
	Delay       time.Duration
	Jitter      time.Duration
	Seed        int64
	MaxPackets  int
	MaxBytes    int64
	QueueDepth  int
}

func (c FaultConfig) normalized() (FaultConfig, error) {
	if math.IsNaN(c.LossPercent) || math.IsInf(c.LossPercent, 0) || c.LossPercent < 0 || c.LossPercent > 20 {
		return c, errors.New("loss must be between 0 and 20 percent")
	}
	if c.Delay < 0 || c.Delay > 500*time.Millisecond || c.Jitter < 0 || c.Jitter > 250*time.Millisecond {
		return c, errors.New("delay must be 0–500 ms and jitter 0–250 ms")
	}
	if c.MaxPackets == 0 {
		c.MaxPackets = DefaultMaxPackets
	}
	if c.MaxBytes == 0 {
		c.MaxBytes = DefaultMaxBytes
	}
	if c.QueueDepth == 0 {
		c.QueueDepth = DefaultQueueDepth
	}
	if c.MaxPackets < 1 || c.MaxPackets > DefaultMaxPackets || c.MaxBytes < 1 || c.MaxBytes > DefaultMaxBytes || c.QueueDepth < 1 || c.QueueDepth > DefaultQueueDepth {
		return c, errors.New("packet, byte and queue limits exceed the local lab budget")
	}
	return c, nil
}

type DirectionStats struct {
	Received, Forwarded, Dropped, BytesForwarded, QueueDrops, LimitDrops uint64
}
type Stats struct {
	ClientToServer DirectionStats
	ServerToClient DirectionStats
	Duration       time.Duration
}
type counters struct {
	received, forwarded, dropped, bytes, queueDrops, limitDrops atomic.Uint64
}

func (c *counters) snapshot() DirectionStats {
	return DirectionStats{Received: c.received.Load(), Forwarded: c.forwarded.Load(), Dropped: c.dropped.Load(), BytesForwarded: c.bytes.Load(), QueueDrops: c.queueDrops.Load(), LimitDrops: c.limitDrops.Load()}
}

type packet struct {
	data []byte
	addr net.Addr
}
type UDPRelay struct {
	front, upstream          net.PacketConn
	server                   net.Addr
	clientMu                 sync.RWMutex
	client                   net.Addr
	config                   FaultConfig
	ctx                      context.Context
	cancel                   context.CancelFunc
	done                     chan struct{}
	closeOnce                sync.Once
	wg                       sync.WaitGroup
	toServer                 chan packet
	toClient                 chan packet
	c2s, s2c                 counters
	totalPackets, totalBytes atomic.Int64
	maxQueue                 atomic.Int64
	started                  time.Time
}

func StartUDPRelay(parent context.Context, target string, config FaultConfig) (*UDPRelay, error) {
	cfg, err := config.normalized()
	if err != nil {
		return nil, err
	}
	ap, err := netip.ParseAddrPort(target)
	if err != nil || !ap.Addr().IsLoopback() || ap.Addr().Zone() != "" || ap.Port() == 0 {
		return nil, errors.New("fault lab target must be a loopback IP:port")
	}
	network, listen := "udp4", "127.0.0.1:0"
	if ap.Addr().Is6() {
		network, listen = "udp6", "[::1]:0"
	}
	front, err := net.ListenPacket(network, listen)
	if err != nil {
		return nil, err
	}
	upstream, err := net.ListenPacket(network, listen)
	if err != nil {
		front.Close()
		return nil, err
	}
	ctx, cancel := context.WithCancel(parent)
	r := &UDPRelay{front: front, upstream: upstream, server: net.UDPAddrFromAddrPort(ap), config: cfg, ctx: ctx, cancel: cancel, done: make(chan struct{}), toServer: make(chan packet, cfg.QueueDepth), toClient: make(chan packet, cfg.QueueDepth), started: time.Now()}
	r.wg.Add(4)
	go r.readClient()
	go r.readServer()
	go r.forward(r.toServer, true)
	go r.forward(r.toClient, false)
	go func() {
		select {
		case <-ctx.Done():
			r.closeSockets()
		case <-r.done:
		}
	}()
	return r, nil
}
func (r *UDPRelay) Addr() string { return r.front.LocalAddr().String() }
func (r *UDPRelay) closeSockets() {
	r.closeOnce.Do(func() { close(r.done); _ = r.front.Close(); _ = r.upstream.Close() })
}
func (r *UDPRelay) Close() Stats {
	r.cancel()
	r.closeSockets()
	r.wg.Wait()
	return r.Snapshot()
}
func (r *UDPRelay) Snapshot() Stats {
	return Stats{ClientToServer: r.c2s.snapshot(), ServerToClient: r.s2c.snapshot(), Duration: time.Since(r.started)}
}
func (r *UDPRelay) reserve(n int) bool {
	p := r.totalPackets.Add(1)
	b := r.totalBytes.Add(int64(n))
	return p <= int64(r.config.MaxPackets) && b <= r.config.MaxBytes
}
func (r *UDPRelay) enqueue(q chan packet, c *counters, p packet) {
	if !r.reserve(len(p.data)) {
		c.limitDrops.Add(1)
		c.dropped.Add(1)
		return
	}
	select {
	case q <- p:
		depth := int64(len(q))
		for {
			old := r.maxQueue.Load()
			if depth <= old || r.maxQueue.CompareAndSwap(old, depth) {
				break
			}
		}
	default:
		c.queueDrops.Add(1)
		c.dropped.Add(1)
	}
}
func (r *UDPRelay) readClient() {
	defer r.wg.Done()
	buf := make([]byte, 65535)
	for {
		n, addr, err := r.front.ReadFrom(buf)
		if err != nil {
			return
		}
		r.clientMu.Lock()
		if r.client == nil {
			r.client = addr
		}
		same := r.client.String() == addr.String()
		r.clientMu.Unlock()
		r.c2s.received.Add(1)
		if !same {
			r.c2s.dropped.Add(1)
			continue
		}
		r.enqueue(r.toServer, &r.c2s, packet{data: append([]byte(nil), buf[:n]...), addr: addr})
	}
}
func (r *UDPRelay) readServer() {
	defer r.wg.Done()
	buf := make([]byte, 65535)
	for {
		n, addr, err := r.upstream.ReadFrom(buf)
		if err != nil {
			return
		}
		r.s2c.received.Add(1)
		if addr.String() != r.server.String() {
			r.s2c.dropped.Add(1)
			continue
		}
		r.clientMu.RLock()
		client := r.client
		r.clientMu.RUnlock()
		if client == nil {
			r.s2c.dropped.Add(1)
			continue
		}
		r.enqueue(r.toClient, &r.s2c, packet{data: append([]byte(nil), buf[:n]...), addr: client})
	}
}
func (r *UDPRelay) forward(q <-chan packet, toServer bool) {
	defer r.wg.Done()
	seed := r.config.Seed
	if toServer {
		seed += 1
	} else {
		seed += 2
	}
	random := rand.New(rand.NewSource(seed))
	c := &r.s2c
	if toServer {
		c = &r.c2s
	}
	for {
		select {
		case <-r.ctx.Done():
			return
		case p := <-q:
			if random.Float64()*100 < r.config.LossPercent {
				c.dropped.Add(1)
				continue
			}
			delay := r.config.Delay
			if r.config.Jitter > 0 {
				span := int64(r.config.Jitter)
				delay += time.Duration(random.Int63n(span*2+1) - span)
			}
			if delay > 0 {
				timer := time.NewTimer(delay)
				select {
				case <-r.ctx.Done():
					timer.Stop()
					return
				case <-timer.C:
				}
			}
			var n int
			var err error
			if toServer {
				n, err = r.upstream.WriteTo(p.data, r.server)
			} else {
				n, err = r.front.WriteTo(p.data, p.addr)
			}
			if err != nil || n != len(p.data) {
				c.dropped.Add(1)
				continue
			}
			c.forwarded.Add(1)
			c.bytes.Add(uint64(n))
		}
	}
}
