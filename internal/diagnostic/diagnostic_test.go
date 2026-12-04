package diagnostic

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestParse(t *testing.T) {
	for _, v := range []string{"example.com", "http://localhost:8080/path", "::1", "https://[::1]:443"} {
		if _, e := Parse(v); e != nil {
			t.Errorf("%s: %v", v, e)
		}
	}
	for _, v := range []string{"", "ftp://example.com", "https://u:p@example.com", "https://example.com:65536", "https://example.com:", "https://example.com/#x", "https://"} {
		if _, e := Parse(v); e == nil {
			t.Errorf("accepted %q", v)
		}
	}
}
func TestHTTP(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(503) }))
	defer s.Close()
	target, _ := Parse(s.URL)
	r := (Engine{}).Run(context.Background(), target, IPv4)
	if r.StatusCode != 503 || r.Steps[3].State != "OK" || r.Steps[2].State != "Skipped" || r.Steps[0].State != "Skipped" {
		t.Fatal(r.Text())
	}
}
func TestTLS(t *testing.T) {
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }))
	defer s.Close()
	target, _ := Parse(s.URL)
	pool := x509.NewCertPool()
	pool.AddCert(s.Certificate())
	r := (Engine{TLSConfig: &tls.Config{RootCAs: pool}}).Run(context.Background(), target, Auto)
	if r.StatusCode != 204 || r.Steps[2].State != "OK" {
		t.Fatal(r.Text())
	}
	r = (Engine{}).Run(context.Background(), target, Auto)
	if r.Steps[2].State != "Failed" || r.Steps[3].State != "Skipped" {
		t.Fatal(r.Text())
	}
}
func TestCancel(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() }))
	defer s.Close()
	target, _ := Parse(s.URL)
	r := (Engine{Timeout: 100 * time.Millisecond}).Run(context.Background(), target, Auto)
	if r.Steps[3].State != "Timeout" {
		t.Fatal(r.Text())
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r = (Engine{}).Run(ctx, target, Auto)
	if r.Steps[1].State != "Canceled" {
		t.Fatal(r.Text())
	}
}
func TestFamilyAndRefusal(t *testing.T) {
	l, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	target, _ := Parse("http://" + l.Addr().String())
	l.Close()
	r := (Engine{}).Run(context.Background(), target, IPv6)
	if !strings.Contains(r.Steps[1].Detail, "no address") {
		t.Fatal(r.Text())
	}
	r = (Engine{}).Run(context.Background(), target, IPv4)
	if r.Steps[1].State != "Failed" || r.Steps[3].State != "Skipped" {
		t.Fatal(r.Text())
	}
}

func TestLocalName(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }))
	defer s.Close()
	target, _ := Parse(strings.Replace(s.URL, "127.0.0.1", "localhost", 1))
	r := (Engine{}).Run(context.Background(), target, IPv4)
	if r.Steps[0].State != "OK" || r.StatusCode != 204 {
		t.Fatal(r.Text())
	}
}
func TestNoRedirectOrQueryInReport(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/next" {
			t.Error("redirect followed")
		}
		http.Redirect(w, r, "/next", 302)
	}))
	defer s.Close()
	target, _ := Parse(s.URL + "/?secret=not-for-report")
	r := (Engine{}).Run(context.Background(), target, Auto)
	if r.StatusCode != 302 || strings.Contains(r.Text(), "not-for-report") {
		t.Fatal(r.Text())
	}
}
func TestOversizedHeader(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Large", strings.Repeat("a", 70*1024))
		w.WriteHeader(200)
	}))
	defer s.Close()
	target, _ := Parse(s.URL)
	r := (Engine{}).Run(context.Background(), target, Auto)
	if r.Steps[3].State != "Failed" {
		t.Fatal(r.Text())
	}
}

func TestTLSOverrideCannotDisableVerification(t *testing.T) {
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }))
	defer s.Close()
	target, _ := Parse(s.URL)
	r := (Engine{TLSConfig: &tls.Config{InsecureSkipVerify: true}}).Run(context.Background(), target, Auto)
	if r.Steps[2].State != "Failed" || r.Steps[3].State != "Skipped" {
		t.Fatal(r.Text())
	}
}
func TestMalformedHTTPResponseRedaction(t *testing.T) {
	l, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	defer l.Close()
	go func() {
		c, e := l.Accept()
		if e != nil {
			return
		}
		defer c.Close()
		c.SetDeadline(time.Now().Add(time.Second))
		buf := make([]byte, 4096)
		c.Read(buf)
		c.Write([]byte("HTTP/1.1 private-upstream-token\r\n\r\n"))
	}()
	target, _ := Parse("http://" + l.Addr().String())
	r := (Engine{}).Run(context.Background(), target, Auto)
	if r.Steps[3].State != "Failed" || strings.Contains(r.Text(), "private-upstream-token") {
		t.Fatal(r.Text())
	}
}
