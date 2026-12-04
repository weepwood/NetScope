package protocol

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"github.com/quic-go/quic-go/http3"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"runtime"
	"testing"
	"time"
)

func TestHTTP3ControlledBodyStallAndRepeatedConnections(t *testing.T) {
	fixture := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer fixture.Close()
	packet, e := net.ListenPacket("udp4", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	defer packet.Close()
	srv := &http3.Server{TLSConfig: &tls.Config{Certificates: fixture.TLS.Certificates}, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/stall" {
			io.WriteString(w, "a")
			w.(http.Flusher).Flush()
			select {
			case <-r.Context().Done():
			case <-time.After(2 * time.Second):
			}
			return
		}
		io.WriteString(w, "ok")
	})}
	defer srv.Close()
	go srv.Serve(packet)
	pool := x509.NewCertPool()
	pool.AddCert(fixture.Certificate())
	engine := Engine{TLSConfig: &tls.Config{RootCAs: pool}}
	cfg := Config{Mode: HTTP, Target: "https://" + packet.LocalAddr().String() + "/stall", HTTP3Only: true, Timeout: 400 * time.Millisecond}
	var r Report
	engine.Run(context.Background(), cfg, func(v Report) { r = v }, nil)
	if r.State != "Timeout" || !r.HasHeaders || r.BodyComplete || r.QUIC == nil || r.Bytes != 1 {
		t.Fatal(r.Text())
	}
	cfg.Target = "https://" + packet.LocalAddr().String() + "/ok"
	cfg.Timeout = 2 * time.Second
	engine.Run(context.Background(), cfg, func(v Report) { r = v }, nil)
	baseline := runtime.NumGoroutine()
	for i := 0; i < 30; i++ {
		if e := engine.Run(context.Background(), cfg, func(v Report) { r = v }, nil); e != nil || r.State != "Complete" || r.QUIC == nil || r.Bytes != 2 {
			t.Fatal(i, e, r.Text())
		}
	}
	// Server and QUIC worker cleanup is asynchronous; use a generous bounded
	// eventual check rather than asserting exact global goroutine count.
	deadline := time.Now().Add(3 * time.Second)
	for runtime.NumGoroutine() > baseline+12 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if got := runtime.NumGoroutine(); got > baseline+12 {
		t.Fatalf("goroutines baseline=%d final=%d", baseline, got)
	}
	t.Logf("30 QUIC connections; goroutines baseline=%d final=%d", baseline, runtime.NumGoroutine())
}
