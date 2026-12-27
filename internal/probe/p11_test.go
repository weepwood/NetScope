package probe

import (
	"context"
	"io"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

func TestDNSCNAMEConflictAndLoop(t *testing.T) {
	alias := func(a, b string) dnsmessage.Resource {
		return dnsmessage.Resource{Header: dnsmessage.ResourceHeader{Name: dnsmessage.MustNewName(a), Class: dnsmessage.ClassINET}, Body: &dnsmessage.CNAMEResource{CNAME: dnsmessage.MustNewName(b)}}
	}
	for _, r := range [][]dnsmessage.Resource{{alias("a.test.", "b.test."), alias("b.test.", "a.test.")}, {alias("a.test.", "b.test."), alias("a.test.", "c.test.")}} {
		if _, e := cnameOwners(r, "a.test."); e == nil {
			t.Fatal("ambiguous chain accepted")
		}
	}
	r := []dnsmessage.Resource{alias("b.test.", "c.test."), alias("a.test.", "b.test.")}
	owners, e := cnameOwners(r, "a.test.")
	if e != nil || len(owners) != 3 || !owners["c.test."] {
		t.Fatal(owners, e)
	}
}
func TestDNSSECWireEvidenceAndTTL(t *testing.T) {
	var calls atomic.Int32
	server := dnsServer(t, func(q dnsmessage.Message, _ bool) dnsmessage.Message {
		if len(q.Additionals) != 1 || !q.Additionals[0].Header.DNSSECAllowed() {
			t.Error("missing DO")
		}
		m := response(q, false)
		if q.Questions[0].Type == dnsmessage.TypeA {
			m.AuthenticData = true
			m.Answers[0].Header.TTL = uint32(60 - calls.Add(1))
		}
		return m
	})
	var rows []DNSResult
	for i := 1; i <= 3; i++ {
		r := LookupDNSSEC(context.Background(), "fixture.test", server, "A")
		r.Round = i
		r.Endpoint = 1
		if r.State != "OK" || r.DNSSEC == nil || !r.DNSSEC.AD {
			t.Fatal(r)
		}
		rows = append(rows, r)
	}
	p := CachePoints(rows)
	if len(p) != 3 || !p[2].Valid || p[0].MinTTL != 59 || p[2].MinTTL != 57 {
		t.Fatal(p)
	}
	rows[1].State = "Timeout"
	if CachePoints(rows)[1].Valid {
		t.Fatal("timeout represented as TTL")
	}
	rows[1].Endpoint = 2
	if CachePoints(rows) != nil {
		t.Fatal("mixed endpoints")
	}
}
func TestDNSSECFailureEvidence(t *testing.T) {
	server := dnsServer(t, func(q dnsmessage.Message, _ bool) dnsmessage.Message {
		m := response(q, false)
		m.RCode = dnsmessage.RCodeServerFailure
		return m
	})
	r := LookupDNSSEC(context.Background(), "fixture.test", server, "A")
	if r.State != "SERVFAIL" || r.DNSSEC == nil || r.DNSSEC.AD {
		t.Fatal(r)
	}
}
func TestCacheObservationRejectsNonChronological(t *testing.T) {
	now := time.Now()
	rows := []DNSResult{{Round: 1, Endpoint: 1, Resolver: "127.0.0.1:53", Type: "A", Started: now}, {Round: 2, Endpoint: 1, Resolver: "127.0.0.1:53", Type: "A", Started: now.Add(-time.Second)}}
	if CachePoints(rows) != nil {
		t.Fatal("bad clock")
	}
}

func TestHoldTCPResetFault(t *testing.T) {
	for _, tc := range []struct {
		name          string
		waitForClient bool
	}{{"immediate", false}, {"after handshake", true}} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := holdFixture(t, func(c net.Conn) {
				if tc.waitForClient {
					// Waiting for the local client's first frame proves Dial has returned.
					if _, err := io.ReadFull(c, make([]byte, 16)); err != nil {
						t.Error(err)
						return
					}
				}
				if err := c.(*net.TCPConn).SetLinger(0); err != nil {
					t.Error(err)
				}
			})
			cfg.Echo = tc.waitForClient
			cfg.Duration = time.Second
			r := HoldTCP(context.Background(), cfg)
			// An immediate loopback reset can reach the kernel before Dial returns.
			want := "TCP read failed"
			if !tc.waitForClient && !r.Connected {
				want = "TCP handshake failed"
			}
			if !r.Attempted || r.State != "Failed" || r.Outcome != want || tc.waitForClient && (!r.Connected || r.SentBytes != 16) {
				t.Fatal(r)
			}
		})
	}
}

func TestDNSSECRequiresExplicitResolver(t *testing.T) {
	r := LookupDNSSEC(context.Background(), "fixture.test", "", "A")
	if r.State != "Failed" || r.DNSSEC != nil || r.Detail != "DNSSEC evidence requires an explicit resolver" {
		t.Fatal(r)
	}
}
