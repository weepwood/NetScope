package probe

import (
	"context"
	"crypto"
	"fmt"
	"net"
	"strconv"
	"strings"
	"testing"
	"time"

	mdns "github.com/miekg/dns"
)

type dnssecZoneFixture struct {
	key       *mdns.DNSKEY
	private   crypto.Signer
	dnskey    []mdns.RR
	dnskeySig *mdns.RRSIG
	ds        *mdns.DS
	dsSig     *mdns.RRSIG
	soa       []mdns.RR
	soaSig    *mdns.RRSIG
}

func dnssecFixtureKey(t *testing.T, zone string) dnssecZoneFixture {
	t.Helper()
	key := &mdns.DNSKEY{Hdr: mdns.RR_Header{Name: zone, Rrtype: mdns.TypeDNSKEY, Class: mdns.ClassINET, Ttl: 3600}, Flags: 257, Protocol: 3, Algorithm: mdns.RSASHA256}
	p, e := key.Generate(1024)
	if e != nil {
		t.Fatal(e)
	}
	signer, ok := p.(crypto.Signer)
	if !ok {
		t.Fatalf("private key %T is not a crypto.Signer", p)
	}
	rr := []mdns.RR{key}
	return dnssecZoneFixture{key: key, private: signer, dnskey: rr, dnskeySig: dnssecSign(t, zone, rr, key, signer, time.Now().Add(24*time.Hour))}
}
func dnssecSign(t *testing.T, zone string, rr []mdns.RR, key *mdns.DNSKEY, private crypto.Signer, expiration time.Time) *mdns.RRSIG {
	t.Helper()
	now := time.Now().UTC()
	sig := &mdns.RRSIG{Hdr: mdns.RR_Header{Name: rr[0].Header().Name, Rrtype: mdns.TypeRRSIG, Class: mdns.ClassINET, Ttl: rr[0].Header().Ttl}, TypeCovered: rr[0].Header().Rrtype, Algorithm: key.Algorithm, Labels: uint8(mdns.CountLabel(rr[0].Header().Name)), OrigTtl: rr[0].Header().Ttl, Expiration: uint32(expiration.Unix()), Inception: uint32(now.Add(-time.Hour).Unix()), KeyTag: key.KeyTag(), SignerName: zone}
	if e := sig.Sign(private, rr); e != nil {
		t.Fatalf("sign %s %s: %v", zone, rr[0].Header().Name, e)
	}
	return sig
}
func dnssecBuildFixture(t *testing.T, corrupt string, expireAnswer bool, omitDS string) (*dnssecValidator, func()) {
	v, _, cleanup := dnssecBuildFixtureFull(t, corrupt, expireAnswer, omitDS)
	return v, cleanup
}
func dnssecBuildFixtureFull(t *testing.T, corrupt string, expireAnswer bool, omitDS string) (*dnssecValidator, dnssecZoneFixture, func()) {
	t.Helper()
	root := dnssecFixtureKey(t, ".")
	test := dnssecFixtureKey(t, "test.")
	example := dnssecFixtureKey(t, "example.test.")
	for _, pair := range []struct {
		child  *dnssecZoneFixture
		parent dnssecZoneFixture
	}{{&test, root}, {&example, test}} {
		ds := pair.child.key.ToDS(mdns.SHA256)
		if corrupt == "ds" && pair.child.key.Hdr.Name == "example.test." {
			ds.Digest = strings.Repeat("0", len(ds.Digest))
		}
		ds.Hdr.Name = pair.child.key.Hdr.Name
		ds.Hdr.Class = mdns.ClassINET
		ds.Hdr.Ttl = 3600
		pair.child.ds = ds
		pair.child.dsSig = dnssecSign(t, pair.parent.key.Hdr.Name, []mdns.RR{ds}, pair.parent.key, pair.parent.private, time.Now().Add(24*time.Hour))
	}
	for _, z := range []*dnssecZoneFixture{&root, &test, &example} {
		zone := z.key.Hdr.Name
		soa := &mdns.SOA{Hdr: mdns.RR_Header{Name: zone, Rrtype: mdns.TypeSOA, Class: mdns.ClassINET, Ttl: 3600}, Ns: func() string {
			if zone == "." {
				return "ns."
			}
			return "ns." + zone
		}(), Mbox: func() string {
			if zone == "." {
				return "hostmaster."
			}
			return "hostmaster." + zone
		}(), Serial: 1, Refresh: 3600, Retry: 600, Expire: 86400, Minttl: 60}
		z.soa = []mdns.RR{soa}
		z.soaSig = dnssecSign(t, zone, z.soa, z.key, z.private, time.Now().Add(24*time.Hour))
	}
	a := &mdns.A{Hdr: mdns.RR_Header{Name: "www.example.test.", Rrtype: mdns.TypeA, Class: mdns.ClassINET, Ttl: 120}, A: net.ParseIP("192.0.2.10").To4()}
	answer := []mdns.RR{a}
	expiration := time.Now().Add(24 * time.Hour)
	if expireAnswer {
		expiration = time.Now().Add(-time.Minute)
	}
	answerSig := dnssecSign(t, "example.test.", answer, example.key, example.private, expiration)
	if corrupt == "answer" {
		a.A = net.ParseIP("192.0.2.99").To4()
	}
	if corrupt == "missing-ds" {
		omitDS = "example.test."
	}
	zones := map[string]dnssecZoneFixture{".": root, "test.": test, "example.test.": example}
	anchor := root.key.ToDS(mdns.SHA256)
	anchors := []dnssecTrustAnchor{{label: "fixture-root", keyTag: anchor.KeyTag, algorithm: anchor.Algorithm, digestType: anchor.DigestType, digest: anchor.Digest}}
	exchange := func(_ context.Context, q *mdns.Msg) (*mdns.Msg, error) {
		resp := new(mdns.Msg).SetReply(q)
		resp.RecursionAvailable = true
		if opt := q.IsEdns0(); opt == nil || !opt.Do() || !q.CheckingDisabled {
			return nil, fmt.Errorf("test query missing DO or CD")
		}
		name := strings.ToLower(q.Question[0].Name)
		typ := q.Question[0].Qtype
		switch typ {
		case mdns.TypeDNSKEY:
			z, ok := zones[name]
			if !ok {
				return resp, nil
			}
			resp.Answer = append(resp.Answer, z.dnskey...)
			resp.Answer = append(resp.Answer, z.dnskeySig)
		case mdns.TypeDS:
			z, ok := zones[name]
			if !ok || name == ". " || name == "." || name == omitDS {
				return resp, nil
			}
			resp.Answer = append(resp.Answer, z.ds, z.dsSig)
		case mdns.TypeSOA:
			zone := "example.test."
			if name == "test." {
				zone = "test."
			} else if name == "." {
				zone = "."
			}
			z := zones[zone]
			resp.Ns = append(resp.Ns, z.soa...)
			resp.Ns = append(resp.Ns, z.soaSig)
		case mdns.TypeA:
			resp.Answer = append(resp.Answer, answer...)
			resp.Answer = append(resp.Answer, answerSig)
		default:
			return resp, nil
		}
		return resp, nil
	}
	v := &dnssecValidator{ctx: context.Background(), server: "127.0.0.1:53", now: time.Now().UTC(), maxQuery: 48, zones: map[string][]*mdns.DNSKEY{}, nameZones: map[string]string{}, exchange: exchange, rootAnchors: anchors}
	return v, example, func() {}
}
func TestDNSSECIndependentPositiveChain(t *testing.T) {
	v, _ := dnssecBuildFixture(t, "", false, "")
	r := validateDNSSECWith(v, "www.example.test.", "A")
	if r.State != "Secure" || r.Zone != "example.test." || r.Anchor != "IANA fixture-root ("+v.anchorTag()+")" || r.VerifiedRRsets < 7 {
		t.Fatalf("%+v", r)
	}
}
func validateDNSSECWith(v *dnssecValidator, name, kind string) DNSSECValidation {
	qtype := map[string]uint16{"A": mdns.TypeA, "AAAA": mdns.TypeAAAA, "CNAME": mdns.TypeCNAME}[kind]
	msg, e := v.query(name, qtype)
	if e != nil {
		return validationFromError(e)
	}
	owner := mdns.Fqdn(name)
	records, sigs := rrset(msg.Answer, owner, qtype)
	if len(records) == 0 {
		return DNSSECValidation{State: "Indeterminate", Reason: "fixture missing answer"}
	}
	if e = v.verifyNamedRRSet(owner, qtype, records, sigs); e != nil {
		return validationFromError(e)
	}
	return v.secureResult(owner)
}
func (v *dnssecValidator) anchorTag() string { return strconv.Itoa(int(v.rootAnchors[0].keyTag)) }
func TestDNSSECRejectsTamperedAnswerAndExpiredSignature(t *testing.T) {
	for _, tc := range []struct {
		name   string
		expire bool
	}{{"answer", false}, {"", true}} {
		v, _ := dnssecBuildFixture(t, tc.name, tc.expire, "")
		r := validateDNSSECWith(v, "www.example.test.", "A")
		if r.State != "Bogus" {
			t.Fatalf("%+v", r)
		}
	}
}
func TestDNSSECRejectsAuthenticatedDSMismatch(t *testing.T) {
	v, _ := dnssecBuildFixture(t, "ds", false, "")
	r := validateDNSSECWith(v, "www.example.test.", "A")
	if r.State != "Bogus" || !strings.Contains(r.Reason, "does not match") {
		t.Fatalf("%+v", r)
	}
}
func TestDNSSECRequiresAuthenticatedDelegation(t *testing.T) {
	v, _ := dnssecBuildFixture(t, "", false, "example.test.")
	r := validateDNSSECWith(v, "www.example.test.", "A")
	if r.State != "Indeterminate" || !strings.Contains(r.Reason, "denial proof") {
		t.Fatalf("%+v", r)
	}
}
func TestDNSSECValidatesSignedCNAMEAndTargetRRsets(t *testing.T) {
	v, example, _ := dnssecBuildFixtureFull(t, "", false, "")
	target := &mdns.A{Hdr: mdns.RR_Header{Name: "www.example.test.", Rrtype: mdns.TypeA, Class: mdns.ClassINET, Ttl: 120}, A: net.ParseIP("192.0.2.10").To4()}
	alias := &mdns.CNAME{Hdr: mdns.RR_Header{Name: "alias.example.test.", Rrtype: mdns.TypeCNAME, Class: mdns.ClassINET, Ttl: 120}, Target: "www.example.test."}
	msg := new(mdns.Msg)
	msg.Answer = []mdns.RR{alias, dnssecSign(t, "example.test.", []mdns.RR{alias}, example.key, example.private, time.Now().Add(24*time.Hour)), target}
	msg.Answer = append(msg.Answer, dnssecSign(t, "example.test.", []mdns.RR{target}, example.key, example.private, time.Now().Add(24*time.Hour)))
	r := v.validateAnswer("alias.example.test.", "A", msg)
	if r.State != "Secure" || r.VerifiedRRsets < 8 {
		t.Fatalf("%+v", r)
	}
}
func TestDNSSECExchangeSetsDOAndCD(t *testing.T) {
	pc, e := net.ListenPacket("udp4", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	srv := &mdns.Server{PacketConn: pc, Handler: mdns.HandlerFunc(func(w mdns.ResponseWriter, q *mdns.Msg) {
		opt := q.IsEdns0()
		if opt == nil || !opt.Do() || !q.CheckingDisabled {
			t.Errorf("request missing DO/CD: %+v", q)
		}
		r := new(mdns.Msg).SetReply(q)
		r.Answer = []mdns.RR{&mdns.A{Hdr: mdns.RR_Header{Name: q.Question[0].Name, Rrtype: mdns.TypeA, Class: mdns.ClassINET, Ttl: 30}, A: net.ParseIP("192.0.2.1").To4()}}
		_ = w.WriteMsg(r)
	})}
	go srv.ActivateAndServe()
	defer srv.Shutdown()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	v := newDNSSECValidator(ctx, pc.LocalAddr().String())
	r, e := v.query("example.test.", mdns.TypeA)
	if e != nil || len(r.Answer) != 1 {
		t.Fatal(r, e)
	}
}
func TestDNSSECTrustAnchorRolloverMetadata(t *testing.T) {
	if len(dnssecRootAnchors) < 2 || dnssecRootAnchors[0].label != "KSK-2024" || dnssecRootAnchors[0].keyTag != 38696 || dnssecRootAnchors[1].label != "KSK-2017" || dnssecRootAnchors[1].keyTag != 20326 {
		t.Fatal(dnssecRootAnchors)
	}
	if dnssecRootAnchors[1].validUntil.IsZero() || !dnssecRootAnchors[1].validUntil.Equal(time.Date(2027, 1, 11, 0, 0, 0, 0, time.UTC)) {
		t.Fatal(dnssecRootAnchors[1])
	}
	before := activeDNSSECRootAnchors(time.Date(2027, 1, 10, 23, 59, 59, 0, time.UTC))
	after := activeDNSSECRootAnchors(time.Date(2027, 1, 11, 0, 0, 0, 0, time.UTC))
	if len(before) != 2 || len(after) != 1 || after[0].label != "KSK-2024" {
		t.Fatalf("before=%v after=%v", before, after)
	}
}

func TestDNSSECAuthenticatedZoneMissingSignatureIsBogus(t *testing.T) {
	v, _, _ := dnssecBuildFixtureFull(t, "", false, "")
	data := []mdns.RR{&mdns.A{Hdr: mdns.RR_Header{Name: "www.example.test.", Rrtype: mdns.TypeA, Class: mdns.ClassINET, Ttl: 60}, A: net.ParseIP("192.0.2.10").To4()}}
	if err := v.verifyNamedRRSet("www.example.test.", mdns.TypeA, data, nil); err == nil {
		t.Fatal("missing signature accepted")
	} else {
		r := validationFromError(err)
		if r.State != "Bogus" {
			t.Fatalf("%+v", r)
		}
	}
}
func TestDNSSECExpiredLocalAnchorIsIndeterminate(t *testing.T) {
	v, _, _ := dnssecBuildFixtureFull(t, "", false, "")
	v.rootAnchors = []dnssecTrustAnchor{{label: "expired", keyTag: 1, algorithm: 8, digestType: 2, digest: "00", validUntil: v.now.Add(-time.Second)}}
	_, err := v.rootKeys()
	if err == nil {
		t.Fatal("expired anchor accepted")
	}
	r := validationFromError(err)
	if r.State != "Indeterminate" {
		t.Fatalf("%+v", r)
	}
}

func TestDNSSECNegativeResponseRemainsIndeterminate(t *testing.T) {
	pc, e := net.ListenPacket("udp4", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	srv := &mdns.Server{PacketConn: pc, Handler: mdns.HandlerFunc(func(w mdns.ResponseWriter, q *mdns.Msg) {
		r := new(mdns.Msg).SetReply(q)
		r.Rcode = mdns.RcodeNameError
		_ = w.WriteMsg(r)
	})}
	go srv.ActivateAndServe()
	defer srv.Shutdown()
	r := LookupDNSSEC(context.Background(), "missing.example.test", pc.LocalAddr().String(), "A")
	if r.State != "NXDOMAIN" || r.DNSSEC == nil || r.DNSSEC.Validation.State != "Indeterminate" || !strings.Contains(r.DNSSEC.Validation.Reason, "NSEC/NSEC3") {
		t.Fatalf("%+v", r)
	}
}
