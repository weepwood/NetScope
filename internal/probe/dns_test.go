package probe

import (
	"context"
	"encoding/binary"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

func TestResolverInput(t *testing.T) {
	for _, v := range []struct{ input, want string }{{"", ""}, {"1.1.1.1", "1.1.1.1:53"}, {"::1", "[::1]:53"}, {"[::1]:5353", "[::1]:5353"}} {
		got, e := Resolver(v.input)
		if e != nil || got != v.want {
			t.Fatalf("%q: %q %v", v.input, got, e)
		}
	}
	for _, v := range []string{"dns.example", "http://dns.example", "127.0.0.1:0", "[::1]:99999", "fe80::1%en0"} {
		if _, e := Resolver(v); e == nil {
			t.Errorf("accepted %q", v)
		}
	}
}
func response(q dnsmessage.Message, truncated bool) dnsmessage.Message {
	m := dnsmessage.Message{Header: dnsmessage.Header{ID: q.ID, Response: true, Truncated: truncated, RecursionAvailable: true}, Questions: q.Questions}
	if truncated {
		return m
	}
	name := q.Questions[0].Name
	header := dnsmessage.ResourceHeader{Name: name, Class: dnsmessage.ClassINET, TTL: 60}
	var body dnsmessage.ResourceBody
	switch q.Questions[0].Type {
	case dnsmessage.TypeA:
		body = &dnsmessage.AResource{A: [4]byte{192, 0, 2, 10}}
	case dnsmessage.TypeAAAA:
		body = &dnsmessage.AAAAResource{AAAA: [16]byte{0x20, 1, 0xd, 0xb8, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 1}}
	case dnsmessage.TypeCNAME:
		body = &dnsmessage.CNAMEResource{CNAME: dnsmessage.MustNewName("alias.example.")}
	}
	if body != nil {
		m.Answers = []dnsmessage.Resource{{Header: header, Body: body}}
	}
	return m
}
func dnsServer(t *testing.T, handler func(dnsmessage.Message, bool) dnsmessage.Message) string {
	t.Helper()
	var tcp net.Listener
	var udp net.PacketConn
	var address string
	var e error
	for i := 0; i < 20; i++ {
		tcp, e = net.Listen("tcp4", "127.0.0.1:0")
		if e != nil {
			t.Fatal(e)
		}
		address = tcp.Addr().String()
		udp, e = net.ListenPacket("udp4", address)
		if e == nil {
			break
		}
		tcp.Close()
	}
	if e != nil {
		t.Fatalf("allocate shared DNS fixture port: %v", e)
	}
	t.Cleanup(func() { udp.Close(); tcp.Close() })
	go func() {
		b := make([]byte, 65535)
		for {
			n, a, e := udp.ReadFrom(b)
			if e != nil {
				return
			}
			var q dnsmessage.Message
			if q.Unpack(b[:n]) != nil || len(q.Questions) != 1 {
				continue
			}
			m := handler(q, false)
			payload, e := m.Pack()
			if e == nil {
				udp.WriteTo(payload, a)
			}
		}
	}()
	go func() {
		for {
			c, e := tcp.Accept()
			if e != nil {
				return
			}
			func() {
				defer c.Close()
				c.SetDeadline(time.Now().Add(time.Second))
				var header [2]byte
				if _, e := io.ReadFull(c, header[:]); e != nil {
					return
				}
				b := make([]byte, binary.BigEndian.Uint16(header[:]))
				if _, e := io.ReadFull(c, b); e != nil {
					return
				}
				var q dnsmessage.Message
				if q.Unpack(b) != nil || len(q.Questions) != 1 {
					return
				}
				m := handler(q, true)
				wire, e := m.Pack()
				if e != nil {
					return
				}
				c.Write(append(binary.BigEndian.AppendUint16(nil, uint16(len(wire))), wire...))
			}()
		}
	}()
	return address
}
func TestDNSRecordTypesAndFallback(t *testing.T) {
	server := dnsServer(t, func(q dnsmessage.Message, tcp bool) dnsmessage.Message {
		return response(q, !tcp && q.Questions[0].Type == dnsmessage.TypeAAAA)
	})
	for _, v := range []struct{ kind, want, transport string }{{"A", "192.0.2.10", "UDP"}, {"AAAA", "2001:db8::1", "TCP fallback"}, {"CNAME", "alias.example.", "UDP"}} {
		r := Lookup(context.Background(), "example.test", server, v.kind)
		if r.State != "OK" || len(r.Records) != 1 || !strings.Contains(r.Records[0], v.want) || !strings.Contains(r.Detail, v.transport) {
			t.Fatalf("%+v", r)
		}
	}
}
func TestDNSBadIDAndNXDOMAIN(t *testing.T) {
	bad := dnsServer(t, func(q dnsmessage.Message, tcp bool) dnsmessage.Message { m := response(q, false); m.ID++; return m })
	r := Lookup(context.Background(), "example.test", bad, "A")
	if r.State == "OK" || !strings.Contains(r.Detail, "does not match") {
		t.Fatal(r)
	}
	nx := dnsServer(t, func(q dnsmessage.Message, tcp bool) dnsmessage.Message {
		m := response(q, false)
		m.Answers = nil
		m.RCode = dnsmessage.RCodeNameError
		return m
	})
	r = Lookup(context.Background(), "example.test", nx, "A")
	if r.State == "OK" || !strings.Contains(r.Detail, "RCodeNameError") {
		t.Fatal(r)
	}
	empty := dnsServer(t, func(q dnsmessage.Message, tcp bool) dnsmessage.Message {
		m := response(q, false)
		m.Answers = nil
		return m
	})
	r = Lookup(context.Background(), "example.test", empty, "A")
	if r.State != "No data" {
		t.Fatal(r)
	}
}
func TestDNSCancel(t *testing.T) {
	l, e := net.ListenPacket("udp4", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	defer l.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Millisecond)
	defer cancel()
	r := Lookup(ctx, "example.test", l.LocalAddr().String(), "A")
	if r.State != "Timeout" || r.Duration > time.Second {
		t.Fatal(r)
	}
}

func TestDNSAliasAndUnrelatedAnswer(t *testing.T) {
	server := dnsServer(t, func(q dnsmessage.Message, tcp bool) dnsmessage.Message {
		m := response(q, false)
		m.Answers = []dnsmessage.Resource{
			{Header: dnsmessage.ResourceHeader{Name: q.Questions[0].Name, Class: dnsmessage.ClassINET, TTL: 30}, Body: &dnsmessage.CNAMEResource{CNAME: dnsmessage.MustNewName("alias.example.")}},
			{Header: dnsmessage.ResourceHeader{Name: dnsmessage.MustNewName("unrelated.example."), Class: dnsmessage.ClassINET, TTL: 30}, Body: &dnsmessage.AResource{A: [4]byte{192, 0, 2, 99}}},
		}
		return m
	})
	r := Lookup(context.Background(), "example.test", server, "A")
	if r.State != "Alias only" || len(r.Records) != 1 || strings.Contains(strings.Join(r.Records, " "), "192.0.2.99") {
		t.Fatal(r)
	}
}
