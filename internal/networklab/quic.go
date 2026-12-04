package networklab

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"time"

	"netscope/internal/protocol"

	"github.com/quic-go/quic-go/http3"
)

type QUICLabReport struct {
	Protocol protocol.Report
	Relay    Stats
	Fault    FaultConfig
	Elapsed  time.Duration
}

// RunQUIC starts a self-contained HTTP/3 server and sends one request through a
// loopback-only UDP relay. It never resolves or contacts an external endpoint.
func RunQUIC(parent context.Context, fault FaultConfig, timeout time.Duration) (out QUICLabReport, err error) {
	cfg, err := fault.normalized()
	if err != nil {
		return out, err
	}
	if timeout == 0 {
		timeout = 5 * time.Second
	}
	if timeout < 500*time.Millisecond || timeout > 10*time.Second {
		return out, fmt.Errorf("local QUIC test deadline must be 0.5–10 seconds")
	}
	started := time.Now()
	defer func() { out.Elapsed = time.Since(started) }()
	ctx, cancel := context.WithTimeout(parent, timeout+2*time.Second)
	defer cancel()

	fixture := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	cert := fixture.Certificate()
	certificate := fixture.TLS.Certificates[0]
	fixture.Close()
	roots := x509.NewCertPool()
	roots.AddCert(cert)

	packet, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		return out, err
	}
	defer packet.Close()
	server := &http3.Server{
		TLSConfig: &tls.Config{Certificates: []tls.Certificate{certificate}, MinVersion: tls.VersionTLS13},
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/plain")
			w.Header().Set("Cache-Control", "no-store")
			_, _ = io.WriteString(w, "NetScope P12 local QUIC fixture")
		}),
	}
	serverDone := make(chan error, 1)
	go func() { serverDone <- server.Serve(packet) }()
	defer func() {
		_ = server.Close()
		select {
		case <-serverDone:
		case <-time.After(time.Second):
		}
	}()

	relay, err := StartUDPRelay(ctx, packet.LocalAddr().String(), cfg)
	if err != nil {
		return out, err
	}
	defer func() { out.Relay = relay.Close() }()
	out.Fault = cfg
	target := "https://" + relay.Addr() + "/p12-local-fixture"
	engine := protocol.Engine{TLSConfig: &tls.Config{RootCAs: roots}}
	var report protocol.Report
	err = engine.Run(ctx, protocol.Config{Mode: protocol.HTTP, Target: target, HTTP3Only: true, Timeout: timeout}, func(r protocol.Report) { report = r }, nil)
	out.Protocol = report
	if err != nil {
		return out, err
	}
	if report.HTTPVersion != "HTTP/3.0" || report.TLS == nil || !report.TLS.Verified {
		return out, fmt.Errorf("local QUIC fixture did not complete a verified HTTP/3 exchange: %s", report.State)
	}
	return out, nil
}
