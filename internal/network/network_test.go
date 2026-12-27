package network

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestParseAndAggregate(t *testing.T) {
	raw := "traceroute to x\n 1  192.0.2.1  1.5 ms\n 2  *\n 3  2001:db8::1  8.0 ms !H\n 4  192.0.2.3  8 ms 9 ms\n 21  192.0.2.4  3 ms\n"
	h := ParseHops(raw, 20)
	if len(h) != 3 || h[1].Unanswered != 1 || !h[2].Unreachable || h[0].Replies[0] != 1.5 {
		t.Fatal(h)
	}
	next := ParseHops("1 192.0.2.2 2.5 ms\n3 *\n", 20)
	s := Aggregate([]RouteRound{{Hops: h}, {Hops: next}})
	if len(s) != 3 || s[0].Observed != 2 || s[0].Replies != 2 || *s[0].MeanMS != 2 || len(s[0].Addresses) != 2 || *s[0].MinMS != 1.5 || *s[0].MaxMS != 2.5 || *s[0].LastMS != 2.5 || s[1].Observed != 1 || s[1].MeanMS != nil || s[2].Unanswered != 1 {
		t.Fatal(s)
	}
}
func TestRouteValidation(t *testing.T) {
	for _, h := range []string{"-n", "https://example.com", "x;echo hi", "224.0.0.1", "::%en0"} {
		if ValidateRoute(RouteConfig{h, "Auto", 10, 1}) == nil {
			t.Fatal(h)
		}
	}
	if ValidateRoute(RouteConfig{"localhost", "Auto", 21, 1}) == nil || ValidateRoute(RouteConfig{"localhost", "IPv4", 10, 6}) == nil {
		t.Fatal("limits")
	}
}
func TestRealLoopbackRoutes(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" && runtime.GOOS != "windows" {
		t.Skip("adapter not implemented")
	}
	for _, v := range []struct{ host, family string }{{"127.0.0.1", "IPv4"}, {"::1", "IPv6"}} {
		t.Run(v.family, func(t *testing.T) {
			r := Trace(context.Background(), RouteConfig{v.host, v.family, 2, 2}, nil)
			if r.State == "Unavailable" {
				t.Skip(r.Detail)
			}
			if r.State != "OK" || len(r.Rounds) != 2 || len(r.Rounds[0].Hops) != 1 || !r.Rounds[0].Reached {
				t.Fatalf("%+v", r)
			}
		})
	}
}
func TestRouteCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r := Trace(ctx, RouteConfig{"127.0.0.1", "IPv4", 10, 5}, nil)
	if r.State != "Canceled" || len(r.Rounds) != 0 {
		t.Fatal(r)
	}
}
func transfer(t *testing.T, c TransferConfig) []TransferReport {
	t.Helper()
	var rs []TransferReport
	if e := Transfer(context.Background(), c, nil, func(r TransferReport) { rs = append(rs, r) }); e != nil {
		t.Fatal(e)
	}
	if len(rs) == 0 {
		t.Fatal("no result")
	}
	return rs
}
func TestTransferValidationAndBudget(t *testing.T) {
	c := TransferConfig{Mode: "Download", Target: "https://example.test/path", Family: "Compare", Limit: 16 * MiB, Seconds: 30}
	if ValidateTransfer(c) != nil || Budget(c) != 32*MiB {
		t.Fatal(c, Budget(c))
	}
	c.Proxy = "socks5://localhost:1080"
	if ValidateTransfer(c) == nil {
		t.Fatal("ambiguous compare")
	}
	c.Family = "IPv4"
	c.Compare = true
	if ValidateTransfer(c) != nil || Budget(c) != 32*MiB {
		t.Fatal(c)
	}
	c.Target = "https://example.test/?token=x"
	if ValidateTransfer(c) == nil {
		t.Fatal("query accepted")
	}
	c.Target = "https://example.test"
	c.Limit = 17 * MiB
	if ValidateTransfer(c) == nil {
		t.Fatal("limit accepted")
	}
}
func TestDownloadCapEOFAndRedirect(t *testing.T) {
	var redirected atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/redirect":
			http.Redirect(w, r, "/never", 302)
		case "/never":
			redirected.Add(1)
		case "/small":
			io.WriteString(w, strings.Repeat("x", 2048))
		case "/encoded":
			w.Header().Set("Content-Encoding", "gzip")
			io.WriteString(w, "data")
		default:
			io.WriteString(w, strings.Repeat("z", 8192))
		}
	}))
	defer s.Close()
	c := TransferConfig{Mode: "Download", Target: s.URL, Family: "IPv4", Limit: 4096, Seconds: 2}
	r := transfer(t, c)[0]
	if r.Bytes != 4096 || r.State != "Partial" || r.Peer == "" {
		t.Fatal(r)
	}
	c.Target = s.URL + "/small"
	r = transfer(t, c)[0]
	if r.State != "OK" || r.Bytes != 2048 || r.Reads == 0 || r.Elapsed < 0 {
		t.Fatal(r)
	}
	// A fast local read can complete in one clock tick on Windows.
	if (r.Elapsed == 0) != (len(r.Points) == 0) {
		t.Fatal(r)
	}
	if len(r.Points) > 0 && r.Points[len(r.Points)-1].Bytes != r.Bytes {
		t.Fatal(r)
	}
	c.Target = s.URL + "/redirect"
	r = transfer(t, c)[0]
	if r.Status != 302 || r.Bytes != 0 || redirected.Load() != 0 {
		t.Fatal(r)
	}
	c.Target = s.URL + "/encoded"
	r = transfer(t, c)[0]
	if r.State != "Failed" || r.Bytes != 0 {
		t.Fatal(r)
	}
}
func TestMeterDoesNotInventRateWithinOneClockTick(t *testing.T) {
	start := time.Unix(1700000000, 0)
	m := meter{start: start, last: start, bytes: 2048}
	m.flush(start)
	if len(m.points) != 0 || m.lastBytes != 0 {
		t.Fatalf("a zero duration produced a rate: %+v", m)
	}
	m.flush(start.Add(time.Second))
	if len(m.points) != 1 || m.points[0] != (Point{At: time.Second, Bytes: 2048, Mbps: 0.016384}) {
		t.Fatal(m.points)
	}
}
func TestUploadBoundAndEarlyResponse(t *testing.T) {
	var received atomic.Int64
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			t.Error("expected POST")
		}
		if r.URL.Path == "/reject" {
			w.WriteHeader(413)
			return
		}
		if r.URL.Path == "/early" {
			w.WriteHeader(200)
			w.(http.Flusher).Flush()
			return
		}
		n, e := io.Copy(io.Discard, r.Body)
		if e != nil {
			t.Error(e)
		}
		received.Add(n)
		w.WriteHeader(204)
	}))
	defer s.Close()
	c := TransferConfig{Mode: "Upload", Target: s.URL, Family: "Auto", Limit: 32768, Seconds: 2}
	r := transfer(t, c)[0]
	if r.State != "OK" || r.Bytes != c.Limit || received.Load() != c.Limit || r.Status != 204 {
		t.Fatal(r, received.Load())
	}
	c.Target = s.URL + "/reject"
	r = transfer(t, c)[0]
	if r.Bytes > c.Limit || (r.Status != 413 && r.Status != 0) || r.State != "Failed" {
		t.Fatal(r)
	}
	c.Target = s.URL + "/early"
	c.Limit = 16 * MiB
	r = transfer(t, c)[0]
	if r.Bytes > c.Limit || (r.Status != 200 && !(r.Status == 0 && r.State == "Failed")) {
		t.Fatal(r)
	}
}
func TestStreamGapAndCancellation(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		w.(http.Flusher).Flush()
		io.WriteString(w, "first")
		w.(http.Flusher).Flush()
		time.Sleep(60 * time.Millisecond)
		io.WriteString(w, "second")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer s.Close()
	c := TransferConfig{Mode: "Stability", Target: s.URL, Family: "Auto", Limit: 4096, Seconds: 1}
	r := transfer(t, c)[0]
	if r.State != "Partial" || r.Bytes != 11 || r.MaxGap < 30*time.Millisecond || r.TailGap < 500*time.Millisecond {
		t.Fatal(r)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	n := 0
	if e := Transfer(ctx, c, nil, func(TransferReport) { n++ }); e != context.Canceled || n != 0 {
		t.Fatal(e, n)
	}
}
func TestProxyComparisonAndNoEnvironmentProxy(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "direct") }))
	defer target.Close()
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !r.URL.IsAbs() {
			t.Error("not proxy request")
		}
		io.WriteString(w, "proxied")
	}))
	defer proxy.Close()
	t.Setenv("HTTP_PROXY", "http://127.0.0.1:1")
	c := TransferConfig{Mode: "Download", Target: target.URL, Proxy: proxy.URL, Compare: true, Family: "IPv4", Limit: 1024, Seconds: 2}
	rs := transfer(t, c)
	if len(rs) != 2 || rs[0].Bytes != 6 || rs[1].Bytes != 7 || rs[0].Route != "Direct" || rs[1].Route != proxy.URL {
		t.Fatal(rs)
	}
}
func TestFamilyComparison(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "ok") }))
	defer s.Close()
	c := TransferConfig{Mode: "Download", Target: s.URL, Family: "Compare", Limit: 1024, Seconds: 2}
	rs := transfer(t, c)
	if len(rs) != 2 || rs[0].State != "OK" || rs[0].Family != "IPv4" || rs[1].State == "OK" || rs[1].Family != "IPv6" {
		t.Fatal(rs)
	}
}
func TestIPProviderAndLocal(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/large" {
			io.WriteString(w, strings.Repeat("x", 8193))
			return
		}
		if r.URL.Path == "/plain" {
			io.WriteString(w, "2001:db8::1\n")
			return
		}
		fmt.Fprint(w, `{"ip":"192.0.2.1","asn":64500,"org":"Fixture"}`)
	}))
	defer s.Close()
	r := InspectIP(context.Background(), s.URL)
	if r.State != "OK" || r.IP != "192.0.2.1" || r.ASN != "AS64500" || r.Organization != "Fixture" {
		t.Fatal(r)
	}
	r = InspectIP(context.Background(), s.URL+"/plain")
	if r.State != "OK" || r.IP != "2001:db8::1" {
		t.Fatal(r)
	}
	r = InspectIP(context.Background(), s.URL+"/large")
	if r.State == "OK" {
		t.Fatal(r)
	}
	addresses, e := LocalAddresses()
	if e != nil {
		t.Fatal(e)
	}
	for _, a := range addresses {
		if net.ParseIP(a.IP) == nil {
			t.Fatal(a)
		}
	}
}
