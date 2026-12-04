package protocol

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/quic-go/quic-go/http3"
)

func TestHTTP3ActualQUIC(t *testing.T) {
	fixture := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer fixture.Close()
	packet, e := net.ListenPacket("udp4", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	defer packet.Close()
	srv := &http3.Server{TLSConfig: &tls.Config{Certificates: fixture.TLS.Certificates}, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/redirect" {
			http.Redirect(w, r, "/never", 302)
			return
		}
		if r.URL.Path == "/never" {
			t.Error("redirect followed")
		}
		io.WriteString(w, "hello")
	})}
	defer srv.Close()
	go srv.Serve(packet)
	pool := x509.NewCertPool()
	pool.AddCert(fixture.Certificate())
	engine := Engine{TLSConfig: &tls.Config{RootCAs: pool}}
	config := Config{Mode: HTTP, Target: "https://" + packet.LocalAddr().String() + "/private", HTTP3Only: true, Timeout: 3 * time.Second}
	var r Report
	if e = engine.Run(context.Background(), config, func(v Report) { r = v }, nil); e != nil {
		t.Fatal(e)
	}
	if r.State != "Complete" || r.HTTPVersion != "HTTP/3.0" || r.Bytes != 5 || r.TLS == nil || !r.TLS.Verified || r.TLS.ALPN != "h3" || strings.Contains(r.Text(), "/private") {
		t.Fatal(r.Text())
	}
	if r.QUIC == nil || r.QUIC.PacketsSent == 0 || r.QUIC.BytesReceived == 0 || r.QUIC.SmoothedRTT <= 0 || !strings.Contains(r.Text(), "currently declared lost") {
		t.Fatal(r.Text())
	}
	config.Target = "https://" + packet.LocalAddr().String() + "/redirect"
	engine.Run(context.Background(), config, func(v Report) { r = v }, nil)
	if r.Status != 302 {
		t.Fatal(r.Text())
	}
	engine = Engine{TLSConfig: &tls.Config{InsecureSkipVerify: true}}
	engine.Run(context.Background(), config, func(v Report) { r = v }, nil)
	if r.State == "Complete" {
		t.Fatal("untrusted certificate accepted")
	}
}
func TestHTTP3RejectsFallbackConfiguration(t *testing.T) {
	for _, c := range []Config{{Mode: HTTP, Target: "http://localhost", HTTP3Only: true}, {Mode: HTTP, Target: "https://localhost", HTTP3Only: true, Proxy: "http://localhost:8080"}, {Mode: HTTP, Target: "https://localhost", HTTP3Only: true, Repeat: true}, {Mode: SSE, Target: "https://localhost", HTTP3Only: true}} {
		if Validate(c) == nil {
			t.Fatal(c)
		}
	}
}

func TestHTTP3DoesNotFallbackToTCP(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("unexpected TCP request"); w.WriteHeader(200) }))
	defer srv.Close()
	var r Report
	e := (Engine{}).Run(context.Background(), Config{Mode: HTTP, Target: srv.URL, HTTP3Only: true, Timeout: 250 * time.Millisecond}, func(v Report) { r = v }, nil)
	if e != nil || r.State == "Complete" || r.HasHeaders || r.HTTPVersion != "" {
		t.Fatal(r, e)
	}
}
