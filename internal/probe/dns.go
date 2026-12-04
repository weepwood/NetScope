package probe

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"strings"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

type DNSResult struct {
	Type, Resolver, State string
	Records               []string
	Duration              time.Duration
	Detail                string
	Started               time.Time
	Round, Endpoint       int
	DNSSEC                *DNSSECEvidence
}

func Resolver(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	if strings.Contains(raw, "://") {
		return encryptedResolver(raw)
	}
	var address netip.AddrPort
	if ip, e := netip.ParseAddr(raw); e == nil {
		address = netip.AddrPortFrom(ip.Unmap(), 53)
	} else {
		a, e := netip.ParseAddrPort(raw)
		if e != nil {
			return "", fmt.Errorf("resolver must be an IP or IP:port (IPv6 in brackets)")
		}
		address = netip.AddrPortFrom(a.Addr().Unmap(), a.Port())
	}
	ip := address.Addr()
	if address.Port() == 0 || ip.Zone() != "" || ip.IsMulticast() || ip.IsUnspecified() || ip.String() == "255.255.255.255" {
		return "", fmt.Errorf("resolver must be a unicast IP and valid port")
	}
	return address.String(), nil
}

type rcodeError struct{ code dnsmessage.RCode }

func (e rcodeError) Error() string { return fmt.Sprintf("DNS RCODE: %s", e.code) }

func Lookup(ctx context.Context, host, server, kind string) DNSResult {
	return lookup(ctx, host, server, kind, nil)
}
func lookup(ctx context.Context, host, server, kind string, trust *tls.Config) (r DNSResult) {
	return lookupOptions(ctx, host, server, kind, trust, false)
}
func LookupDNSSEC(ctx context.Context, host, server, kind string) DNSResult {
	return lookupOptions(ctx, host, server, kind, nil, true)
}
func lookupOptions(ctx context.Context, host, server, kind string, trust *tls.Config, dnssec bool) (r DNSResult) {
	r = DNSResult{Type: kind, State: "Failed", Started: time.Now()}
	started := time.Now()
	defer func() { r.Duration = time.Since(started) }()
	host, e := Host(host)
	if e != nil {
		if dnssec && r.DNSSEC != nil {
			r.DNSSEC.Validation = DNSSECValidation{State: "Indeterminate", Reason: "DNS response failed before independent validation: " + safeDNSSECReason(e)}
		}
		r.Detail = e.Error()
		return r
	}
	if net.ParseIP(host) != nil {
		r.Detail = "DNS lookup requires a hostname"
		return r
	}
	server, e = Resolver(server)
	if e != nil {
		r.Detail = e.Error()
		return r
	}
	r.Resolver = resolverLabel(server)
	timeout := 4 * time.Second
	if dnssec {
		timeout = 12 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	dnsMatching := false
	var dnsResponse *dnsmessage.Message
	if server == "" {
		if dnssec {
			r.Detail = "DNSSEC evidence requires an explicit resolver"
			return r
		}
		r.Resolver = "System"
		switch kind {
		case "A", "AAAA":
			family := "ip4"
			if kind == "AAAA" {
				family = "ip6"
			}
			ips, err := net.DefaultResolver.LookupIP(ctx, family, host)
			e = err
			for _, ip := range ips {
				r.Records = append(r.Records, ip.String())
			}
		case "CNAME":
			cname, err := net.DefaultResolver.LookupCNAME(ctx, host)
			e = err
			if err == nil {
				r.Records = []string{cname}
				r.Detail = "Canonical name; may equal query name"
			}
		default:
			e = fmt.Errorf("unsupported record type")
		}
	} else {
		r.Records, r.Detail, dnsMatching, e = exchangeOptionsMessage(ctx, host, server, kind, trust, dnssec, &r.DNSSEC, &dnsResponse)
		if e == nil && !dnsMatching {
			r.State = "No data"
			if len(r.Records) > 0 {
				r.State = "Alias only"
			}
			if dnssec && r.DNSSEC != nil {
				r.DNSSEC.Validation = DNSSECValidation{State: "Indeterminate", Reason: "no positive answer RRset; authenticated denial proof is not implemented"}
			}
			return r
		}
	}
	if e != nil {
		r.Detail = e.Error()
		var rc rcodeError
		if errors.As(e, &rc) {
			switch rc.code {
			case dnsmessage.RCodeNameError:
				r.State = "NXDOMAIN"
			case dnsmessage.RCodeServerFailure:
				r.State = "SERVFAIL"
			case dnsmessage.RCodeRefused:
				r.State = "REFUSED"
			}
		}
		var de *net.DNSError
		if errors.As(e, &de) && de.IsNotFound {
			r.State = "Not found / no data"
		}
		var ne net.Error
		if errors.As(e, &ne) && ne.Timeout() {
			r.State = "Timeout"
		}
		if ctx.Err() != nil {
			r.State = "Timeout"
			if ctx.Err() == context.Canceled {
				r.State = "Canceled"
			}
		}
		if dnssec && r.DNSSEC != nil {
			reason := "DNS response was not suitable for independent positive-answer validation"
			if r.State == "NXDOMAIN" {
				reason = "NXDOMAIN requires independently validated NSEC/NSEC3 denial proofs; not validated"
			} else if r.State == "SERVFAIL" {
				reason = "resolver returned SERVFAIL; no authenticated DNSSEC conclusion can be drawn"
			}
			r.DNSSEC.Validation = DNSSECValidation{State: "Indeterminate", Reason: reason}
		}
		return r
	}
	r.State = "OK"
	if len(r.Records) == 0 {
		r.State = "No data"
	}
	if dnssec && r.DNSSEC != nil {
		r.DNSSEC.Validation = validateDNSSECResponse(ctx, server, host, kind, dnsResponse)
	}
	return r
}
func exchange(ctx context.Context, host, server, kind string) ([]string, string, bool, error) {
	return exchangeTrusted(ctx, host, server, kind, nil)
}
func exchangeTrusted(ctx context.Context, host, server, kind string, trust *tls.Config) ([]string, string, bool, error) {
	return exchangeOptions(ctx, host, server, kind, trust, false, nil)
}
func exchangeOptions(ctx context.Context, host, server, kind string, trust *tls.Config, dnssec bool, evidence **DNSSECEvidence) ([]string, string, bool, error) {
	return exchangeOptionsMessage(ctx, host, server, kind, trust, dnssec, evidence, nil)
}
func exchangeOptionsMessage(ctx context.Context, host, server, kind string, trust *tls.Config, dnssec bool, evidence **DNSSECEvidence, response **dnsmessage.Message) ([]string, string, bool, error) {
	typ, ok := map[string]dnsmessage.Type{"A": dnsmessage.TypeA, "AAAA": dnsmessage.TypeAAAA, "CNAME": dnsmessage.TypeCNAME}[kind]
	if !ok {
		return nil, "", false, fmt.Errorf("unsupported record type")
	}
	name, e := dnsmessage.NewName(strings.TrimSuffix(host, ".") + ".")
	if e != nil {
		return nil, "", false, e
	}
	var id [2]byte
	if _, e = rand.Read(id[:]); e != nil {
		return nil, "", false, e
	}
	q := dnsmessage.Message{Header: dnsmessage.Header{ID: binary.BigEndian.Uint16(id[:]), RecursionDesired: true}, Questions: []dnsmessage.Question{{Name: name, Type: typ, Class: dnsmessage.ClassINET}}}
	if strings.HasPrefix(server, "https://") || strings.HasPrefix(server, "quic://") {
		q.ID = 0
	}
	if dnssec {
		var h dnsmessage.ResourceHeader
		if e = h.SetEDNS0(1232, 0, true); e != nil {
			return nil, "", false, e
		}
		q.Additionals = []dnsmessage.Resource{{Header: h, Body: &dnsmessage.OPTResource{}}}
	}
	wire, e := q.Pack()
	if e != nil {
		return nil, "", false, e
	}
	transfer := func(network string) (dnsmessage.Message, error) {
		var result dnsmessage.Message
		conn, e := (&net.Dialer{}).DialContext(ctx, network, server)
		if e != nil {
			return result, e
		}
		defer conn.Close()
		stop := context.AfterFunc(ctx, func() { conn.Close() })
		defer stop()
		if deadline, ok := ctx.Deadline(); ok {
			conn.SetDeadline(deadline)
		}
		if network == "tcp" {
			data := binary.BigEndian.AppendUint16(nil, uint16(len(wire)))
			data = append(data, wire...)
			if _, e = conn.Write(data); e != nil {
				return result, e
			}
			var header [2]byte
			if _, e = io.ReadFull(conn, header[:]); e != nil {
				return result, e
			}
			payload := make([]byte, int(binary.BigEndian.Uint16(header[:])))
			if _, e = io.ReadFull(conn, payload); e != nil {
				return result, e
			}
			e = result.Unpack(payload)
		} else {
			if _, e = conn.Write(wire); e != nil {
				return result, e
			}
			buf := make([]byte, 65535)
			n, err := conn.Read(buf)
			if err != nil {
				return result, err
			}
			e = result.Unpack(buf[:n])
		}
		if e != nil {
			return result, e
		}
		if !result.Response || result.OpCode != q.OpCode || result.ID != q.ID || len(result.Questions) != 1 || !strings.EqualFold(result.Questions[0].Name.String(), name.String()) || result.Questions[0].Type != typ || result.Questions[0].Class != dnsmessage.ClassINET {
			return result, fmt.Errorf("DNS response does not match query")
		}
		return result, nil
	}
	var m dnsmessage.Message
	transport := "UDP"
	if strings.Contains(server, "://") {
		var payload []byte
		payload, transport, e = encryptedExchange(ctx, server, wire, trust)
		if e == nil {
			e = m.Unpack(payload)
		}
		if e == nil && (!m.Response || m.OpCode != q.OpCode || m.ID != q.ID || len(m.Questions) != 1 || !strings.EqualFold(m.Questions[0].Name.String(), name.String()) || m.Questions[0].Type != typ || m.Questions[0].Class != dnsmessage.ClassINET) {
			e = fmt.Errorf("DNS response does not match query")
		}
	} else {
		m, e = transfer("udp")
		if e == nil && m.Truncated {
			m, e = transfer("tcp")
			transport = "TCP fallback"
		}
	}
	if e != nil {
		return nil, "", false, e
	}

	if m.Truncated {
		return nil, "", false, fmt.Errorf("truncated DNS response")
	}
	rcode := m.RCode
	for _, rr := range m.Additionals {
		if rr.Header.Type == dnsmessage.TypeOPT {
			rcode = rr.Header.ExtendedRCode(rcode)
			break
		}
	}
	if response != nil {
		copy := m
		*response = &copy
	}
	if evidence != nil && dnssec {
		*evidence = inspectDNSSEC(m)
	}
	if rcode != dnsmessage.RCodeSuccess {
		return nil, "", false, rcodeError{rcode}
	}
	// Follow a single unambiguous CNAME chain, independent of RR order.
	reachable, e := cnameOwners(m.Answers, name.String())
	if e != nil {
		return nil, "", false, e
	}

	records := []string{}
	matching := false
	truncated := false
	for _, a := range m.Answers {
		if a.Header.Class != dnsmessage.ClassINET || !reachable[strings.ToLower(a.Header.Name.String())] {
			continue
		}
		var record string
		switch v := a.Body.(type) {
		case *dnsmessage.AResource:
			if kind == "A" {
				matching = true
				record = fmt.Sprintf("%s  %s  TTL %ds", a.Header.Name.String(), net.IP(v.A[:]), a.Header.TTL)
			}
		case *dnsmessage.AAAAResource:
			if kind == "AAAA" {
				matching = true
				record = fmt.Sprintf("%s  %s  TTL %ds", a.Header.Name.String(), net.IP(v.AAAA[:]), a.Header.TTL)
			}
		case *dnsmessage.CNAMEResource:
			if kind == "CNAME" {
				matching = true
			}
			record = fmt.Sprintf("%s → %s  TTL %ds", a.Header.Name.String(), v.CNAME.String(), a.Header.TTL)
		}
		if record != "" {
			if len(records) < 128 {
				records = append(records, record)
			} else {
				truncated = true
			}
		}
	}
	detail := transport + " · DNS response"
	if dnssec {
		detail += " · independent DNSSEC validation requested"
	} else {
		detail += " (not DNSSEC validated)"
	}
	if m.AuthenticData {
		detail += " · Resolver AD=1 (assertion only)"
	} else {
		detail += " · Resolver AD=0"
	}
	if truncated {
		detail += " · Display limited to 128 records"
	}
	return records, detail, matching, nil
}
