package probe

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"github.com/quic-go/quic-go"
	"golang.org/x/net/dns/dnsmessage"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestDoQRealFraming(t *testing.T) {
	fixture := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer fixture.Close()
	l, e := quic.ListenAddr("127.0.0.1:0", &tls.Config{Certificates: fixture.TLS.Certificates, NextProtos: []string{"doq"}}, nil)
	if e != nil {
		t.Fatal(e)
	}
	defer l.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		c, e := l.Accept(ctx)
		if e != nil {
			done <- e
			return
		}
		defer c.CloseWithError(0, "")
		s, e := c.AcceptStream(ctx)
		if e != nil {
			done <- e
			return
		}
		s.SetDeadline(time.Now().Add(time.Second))
		var h [2]byte
		if _, e = io.ReadFull(s, h[:]); e != nil {
			done <- e
			return
		}
		b := make([]byte, binary.BigEndian.Uint16(h[:]))
		if _, e = io.ReadFull(s, b); e != nil {
			done <- e
			return
		}
		var q dnsmessage.Message
		if e = q.Unpack(b); e != nil {
			done <- e
			return
		}
		if q.ID != 0 {
			t.Error("DoQ ID must be zero")
		}
		m := response(q, false)
		m.AuthenticData = true
		wire, e := m.Pack()
		if e != nil {
			done <- e
			return
		}
		_, e = s.Write(append(binary.BigEndian.AppendUint16(nil, uint16(len(wire))), wire...))
		if e == nil {
			e = s.Close()
		}
		done <- e
		<-c.Context().Done()
	}()
	pool := x509.NewCertPool()
	pool.AddCert(fixture.Certificate())
	r := lookup(ctx, "fixture.test", "quic://"+l.Addr().String(), "A", &tls.Config{RootCAs: pool})
	if r.State != "OK" || len(r.Records) != 1 || !strings.Contains(r.Detail, "DoQ") || !strings.Contains(r.Detail, "AD=1 (assertion only)") {
		t.Fatal(r)
	}
	if e = <-done; e != nil {
		t.Fatal(e)
	}
}
func TestDoQEndpointValidation(t *testing.T) {
	if r, e := Resolver("quic://DNS.example"); e != nil || r != "quic://dns.example:853" {
		t.Fatal(r, e)
	}
	if _, e := Resolver("quic://dns.example/path"); e == nil {
		t.Fatal("path accepted")
	}
}
