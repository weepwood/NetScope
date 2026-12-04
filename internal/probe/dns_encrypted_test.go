package probe

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

func TestEncryptedResolverValidation(t *testing.T) {
	for _, v := range []struct{ input, want string }{
		{"https://DNS.example:443", "https://dns.example/dns-query"}, {"tls://dns.example", "tls://dns.example:853"}, {"tls://[::1]:8853", "tls://[::1]:8853"},
	} {
		got, e := Resolver(v.input)
		if e != nil || got != v.want {
			t.Fatal(v, got, e)
		}
	}
	for _, v := range []string{"http://dns.example", "https://user:secret@dns.example", "https://dns.example/?token=x", "https://dns.example/#x", "tls://dns.example/path", "tls://dns.example:0"} {
		if _, e := Resolver(v); e == nil {
			t.Fatal(v)
		}
	}
}
func TestRealDoHAndVerification(t *testing.T) {
	var count atomic.Int32
	s := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		count.Add(1)
		if r.Method != "POST" || r.Header.Get("Content-Type") != "application/dns-message" {
			t.Error("wrong request")
		}
		b, e := io.ReadAll(r.Body)
		var q dnsmessage.Message
		if e != nil || q.Unpack(b) != nil || q.ID != 0 {
			t.Error("invalid wire query")
			w.WriteHeader(400)
			return
		}
		m := response(q, false)
		payload, _ := m.Pack()
		w.Header().Set("Content-Type", "application/dns-message")
		w.Write(payload)
	}))
	s.EnableHTTP2 = true
	s.StartTLS()
	defer s.Close()
	pool := x509.NewCertPool()
	pool.AddCert(s.Certificate())
	trust := &tls.Config{RootCAs: pool}
	r := lookup(context.Background(), "fixture.test", s.URL+"/private-path", "A", trust)
	if r.State != "OK" || !strings.Contains(r.Detail, "HTTP/2.0") || len(r.Records) != 1 || !strings.Contains(r.Records[0], "192.0.2.10") || strings.Contains(r.Resolver, "private-path") {
		t.Fatal(r)
	}
	bad := lookup(context.Background(), "fixture.test", s.URL, "A", &tls.Config{InsecureSkipVerify: true})
	if bad.State == "OK" || count.Load() != 1 {
		t.Fatal(bad, count.Load())
	}
}
func TestDoHRejectsInvalidResponses(t *testing.T) {
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/dns-message")
		switch r.URL.Path {
		case "/redirect":
			http.Redirect(w, r, "/never", 302)
		case "/never":
			t.Error("redirect followed")
		case "/oversize":
			w.Write(make([]byte, maxDNSWire+1))
		case "/media":
			w.Header().Set("Content-Type", "text/plain")
			io.WriteString(w, "secret")
		case "/mismatch":
			b, _ := io.ReadAll(r.Body)
			var q dnsmessage.Message
			q.Unpack(b)
			m := response(q, false)
			m.ID = 12
			payload, _ := m.Pack()
			w.Write(payload)
		case "/cancel":
			select {
			case <-r.Context().Done():
			case <-time.After(500 * time.Millisecond):
			}
		}
	}))
	defer s.Close()
	pool := x509.NewCertPool()
	pool.AddCert(s.Certificate())
	trust := &tls.Config{RootCAs: pool}
	for _, p := range []string{"/redirect", "/oversize", "/media", "/mismatch"} {
		r := lookup(context.Background(), "fixture.test", s.URL+p, "A", trust)
		if r.State != "Failed" || strings.Contains(r.Detail, "secret") {
			t.Fatal(p, r)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if r := lookup(ctx, "fixture.test", s.URL+"/cancel", "A", trust); r.State != "Timeout" {
		t.Fatal(r)
	}
}
func TestRealDoTFraming(t *testing.T) {
	fixture := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer fixture.Close()
	listener, e := tls.Listen("tcp4", "127.0.0.1:0", &tls.Config{Certificates: fixture.TLS.Certificates, MinVersion: tls.VersionTLS12})
	if e != nil {
		t.Fatal(e)
	}
	defer listener.Close()
	done := make(chan error, 1)
	go func() {
		c, e := listener.Accept()
		if e != nil {
			done <- e
			return
		}
		defer c.Close()
		c.SetDeadline(time.Now().Add(2 * time.Second))
		var prefix [2]byte
		if _, e = io.ReadFull(c, prefix[:]); e != nil {
			done <- e
			return
		}
		b := make([]byte, binary.BigEndian.Uint16(prefix[:]))
		if _, e = io.ReadFull(c, b); e != nil {
			done <- e
			return
		}
		var q dnsmessage.Message
		if e = q.Unpack(b); e != nil {
			done <- e
			return
		}
		m := response(q, false)
		payload, e := m.Pack()
		if e != nil {
			done <- e
			return
		}
		_, e = c.Write(append(binary.BigEndian.AppendUint16(nil, uint16(len(payload))), payload...))
		done <- e
	}()
	pool := x509.NewCertPool()
	pool.AddCert(fixture.Certificate())
	r := lookup(context.Background(), "fixture.test", "tls://"+listener.Addr().String(), "AAAA", &tls.Config{RootCAs: pool})
	if r.State != "OK" || len(r.Records) != 1 || !strings.HasPrefix(r.Detail, "DoT") {
		t.Fatal(r)
	}
	if e := <-done; e != nil {
		t.Fatal(e)
	}
}

func TestDNSAddressComparison(t *testing.T) {
	a := DNSResult{Type: "A", Resolver: "1.1.1.1:53", State: "OK", Records: []string{"fixture.test.  192.0.2.10  TTL 1s", "fixture.test.  192.0.2.11  TTL 2s"}}
	b := DNSResult{Type: "A", Resolver: "tls://fixture.test:853", State: "OK", Records: []string{"fixture.test.  192.0.2.11  TTL 60s", "fixture.test.  192.0.2.10  TTL 60s", "fixture.test.  192.0.2.10  TTL 60s"}}
	if same, ok := CompareAddressAnswers(a, b); !same || !ok {
		t.Fatal(same, ok)
	}
	b.Records = b.Records[:1]
	if same, ok := CompareAddressAnswers(a, b); same || !ok {
		t.Fatal(same, ok)
	}
	b.Detail = "Display limited to 128 records"
	if _, ok := CompareAddressAnswers(a, b); ok {
		t.Fatal("truncated comparison")
	}
}
