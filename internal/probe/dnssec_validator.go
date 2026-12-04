package probe

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"time"

	mdns "github.com/miekg/dns"
	"golang.org/x/net/dns/dnsmessage"
)

type dnssecTrustAnchor struct {
	label                 string
	keyTag                uint16
	algorithm, digestType uint8
	digest                string
	validUntil            time.Time
}

var dnssecRootAnchors = []dnssecTrustAnchor{
	{
		label: "KSK-2024", keyTag: 38696, algorithm: 8, digestType: 2,
		digest: "683D2D0ACB8C9B712A1948B27F741219298D0A450D612C483AF444A4C0FB2B16",
	},
	{
		label: "KSK-2017", keyTag: 20326, algorithm: 8, digestType: 2,
		digest:     "E06D44B80B8F1D39A95C0B0D7C65D08458E880409BBC683457104237C7F8EC8D",
		validUntil: time.Date(2027, 1, 11, 0, 0, 0, 0, time.UTC),
	},
}

type dnssecFailure struct {
	state, reason string
}

func (e dnssecFailure) Error() string { return e.reason }

type dnssecValidator struct {
	ctx         context.Context
	server      string
	now         time.Time
	queries     int
	maxQuery    int
	zones       map[string][]*mdns.DNSKEY
	nameZones   map[string]string
	exchange    func(context.Context, *mdns.Msg) (*mdns.Msg, error)
	anchor      string
	rootAnchors []dnssecTrustAnchor
	verified    int
}

func newDNSSECValidator(ctx context.Context, server string) *dnssecValidator {
	v := &dnssecValidator{ctx: ctx, server: server, now: time.Now().UTC(), maxQuery: 48, zones: make(map[string][]*mdns.DNSKEY), nameZones: make(map[string]string)}
	if !strings.Contains(server, "://") {
		v.exchange = v.exchangeIP
	} else {
		v.exchange = v.exchangeEncrypted
	}
	return v
}
func validateDNSSEC(ctx context.Context, server, name, kind string) DNSSECValidation {
	v := newDNSSECValidator(ctx, server)
	qtype := map[string]uint16{"A": mdns.TypeA, "AAAA": mdns.TypeAAAA, "CNAME": mdns.TypeCNAME}[kind]
	if qtype == 0 {
		return DNSSECValidation{State: "Indeterminate", Reason: "unsupported record type"}
	}
	msg, err := v.query(name, qtype)
	if err != nil {
		return validationFromError(err)
	}
	return v.validateAnswer(name, kind, msg)
}
func validateDNSSECResponse(ctx context.Context, server, name, kind string, initial *dnsmessage.Message) DNSSECValidation {
	if initial == nil {
		return DNSSECValidation{State: "Indeterminate", Reason: "original DNS response unavailable for independent validation"}
	}
	wire, err := initial.Pack()
	if err != nil {
		return DNSSECValidation{State: "Indeterminate", Reason: "cannot preserve original DNS response for validation"}
	}
	msg := new(mdns.Msg)
	if err = msg.Unpack(wire); err != nil {
		return DNSSECValidation{State: "Indeterminate", Reason: "cannot parse original DNS response for validation"}
	}
	return newDNSSECValidator(ctx, server).validateAnswer(name, kind, msg)
}
func (v *dnssecValidator) validateAnswer(name, kind string, msg *mdns.Msg) DNSSECValidation {
	if msg == nil {
		return DNSSECValidation{State: "Indeterminate", Reason: "DNS response unavailable"}
	}
	if msg.Rcode != mdns.RcodeSuccess {
		return DNSSECValidation{State: "Indeterminate", Reason: "negative responses require independently validated NSEC/NSEC3 proofs"}
	}
	owner := mdns.Fqdn(strings.ToLower(name))
	seen := map[string]bool{}
	qtype := map[string]uint16{"A": mdns.TypeA, "AAAA": mdns.TypeAAAA, "CNAME": mdns.TypeCNAME}[kind]
	if qtype == 0 {
		return DNSSECValidation{State: "Indeterminate", Reason: "unsupported record type"}
	}
	for hop := 0; hop < 16; hop++ {
		if seen[owner] {
			return DNSSECValidation{State: "Bogus", Reason: "CNAME loop in DNS answer"}
		}
		seen[owner] = true
		cnames, sigs := rrset(msg.Answer, owner, mdns.TypeCNAME)
		if len(cnames) > 0 {
			if kind == "CNAME" {
				if err := v.verifyNamedRRSet(owner, mdns.TypeCNAME, cnames, sigs); err != nil {
					return validationFromError(err)
				}
				return v.secureResult(owner)
			}
			if len(cnames) != 1 {
				return DNSSECValidation{State: "Bogus", Reason: "CNAME owner has multiple targets"}
			}
			cname, ok := cnames[0].(*mdns.CNAME)
			if !ok {
				return DNSSECValidation{State: "Bogus", Reason: "malformed CNAME RRset"}
			}
			if _, ok := mdns.IsDomainName(cname.Target); !ok {
				return DNSSECValidation{State: "Bogus", Reason: "invalid CNAME target"}
			}
			if err := v.verifyNamedRRSet(owner, mdns.TypeCNAME, cnames, sigs); err != nil {
				return validationFromError(err)
			}
			owner = mdns.Fqdn(strings.ToLower(cname.Target))
			continue
		}
		if kind == "CNAME" {
			return DNSSECValidation{State: "Indeterminate", Reason: "no CNAME RRset; negative proof is not validated"}
		}
		records, signatures := rrset(msg.Answer, owner, qtype)
		if len(records) == 0 {
			return DNSSECValidation{State: "Indeterminate", Reason: "no positive answer RRset; negative proof is not validated"}
		}
		if err := v.verifyNamedRRSet(owner, qtype, records, signatures); err != nil {
			return validationFromError(err)
		}
		return v.secureResult(owner)
	}
	return DNSSECValidation{State: "Bogus", Reason: "CNAME chain exceeds 16 links"}
}

func validationFromError(err error) DNSSECValidation {
	var failure dnssecFailure
	if errors.As(err, &failure) {
		return DNSSECValidation{State: failure.state, Reason: failure.reason}
	}
	return DNSSECValidation{State: "Indeterminate", Reason: safeDNSSECReason(err)}
}

func safeDNSSECReason(err error) string {
	if err == nil {
		return ""
	}
	s := strings.TrimSpace(err.Error())
	if len(s) > 240 {
		s = s[:240]
	}
	return s
}

func (v *dnssecValidator) secureResult(owner string) DNSSECValidation {
	zone := v.nameZones[owner]
	if zone == "" {
		zone = owner
	}
	return DNSSECValidation{State: "Secure", Zone: zone, Anchor: v.anchor, VerifiedRRsets: v.verified, Reason: "queried answer RRset, CNAME chain, and DNSKEY/DS chain verified locally"}
}

func (v *dnssecValidator) query(name string, qtype uint16) (*mdns.Msg, error) {
	if v.ctx.Err() != nil {
		return nil, v.ctx.Err()
	}
	if v.queries >= v.maxQuery {
		return nil, dnssecFailure{"Indeterminate", "DNSSEC query budget exceeded"}
	}
	v.queries++
	qname := mdns.Fqdn(strings.ToLower(name))
	req := new(mdns.Msg)
	req.SetQuestion(qname, qtype)
	req.RecursionDesired = true
	req.CheckingDisabled = true // obtain DNSSEC material; AD is never trusted
	req.SetEdns0(1232, true)
	if strings.HasPrefix(v.server, "https://") || strings.HasPrefix(v.server, "quic://") {
		req.Id = 0
	}
	resp, err := v.exchange(v.ctx, req)
	if err != nil {
		return nil, err
	}
	if resp == nil || !resp.Response || resp.Opcode != req.Opcode || resp.Id != req.Id || len(resp.Question) != 1 ||
		!strings.EqualFold(resp.Question[0].Name, qname) || resp.Question[0].Qtype != qtype || resp.Question[0].Qclass != mdns.ClassINET {
		return nil, dnssecFailure{"Indeterminate", "DNSSEC response does not match the query"}
	}
	if resp.Truncated {
		return nil, dnssecFailure{"Indeterminate", "truncated DNSSEC response"}
	}
	return resp, nil
}

func (v *dnssecValidator) exchangeIP(ctx context.Context, req *mdns.Msg) (*mdns.Msg, error) {
	client := &mdns.Client{Net: "udp", UDPSize: 1232, Timeout: 3 * time.Second, Dialer: &net.Dialer{Timeout: 3 * time.Second}}
	resp, _, err := client.ExchangeContext(ctx, req, v.server)
	if err != nil {
		return nil, err
	}
	if resp != nil && resp.Truncated {
		client.Net = "tcp"
		resp, _, err = client.ExchangeContext(ctx, req, v.server)
	}
	return resp, err
}

func (v *dnssecValidator) exchangeEncrypted(ctx context.Context, req *mdns.Msg) (*mdns.Msg, error) {
	wire, err := req.Pack()
	if err != nil {
		return nil, err
	}
	payload, _, err := encryptedExchange(ctx, v.server, wire, nil)
	if err != nil {
		return nil, err
	}
	resp := new(mdns.Msg)
	if err = resp.Unpack(payload); err != nil {
		return nil, err
	}
	return resp, nil
}

func rrset(records []mdns.RR, owner string, typ uint16) ([]mdns.RR, []*mdns.RRSIG) {
	var data []mdns.RR
	var signatures []*mdns.RRSIG
	for _, rr := range records {
		h := rr.Header()
		if h.Class != mdns.ClassINET || !strings.EqualFold(h.Name, owner) {
			continue
		}
		if h.Rrtype == typ {
			data = append(data, rr)
		} else if h.Rrtype == mdns.TypeRRSIG {
			if sig, ok := rr.(*mdns.RRSIG); ok && sig.TypeCovered == typ {
				signatures = append(signatures, sig)
			}
		}
	}
	return data, signatures
}

func (v *dnssecValidator) verifyRRSet(owner string, typ uint16, data []mdns.RR, signatures []*mdns.RRSIG, signer string, keys []*mdns.DNSKEY) error {
	if len(data) == 0 {
		return dnssecFailure{"Indeterminate", "required DNSSEC RRset is absent"}
	}
	if len(signatures) == 0 {
		return dnssecFailure{"Bogus", fmt.Sprintf("missing RRSIG for authenticated %s %s RRset", owner, mdns.TypeToString[typ])}
	}
	matchedSigner, matchedTime, matchedKey := false, false, false
	var last error
	for _, sig := range signatures {
		if !strings.EqualFold(sig.SignerName, signer) || sig.TypeCovered != typ {
			continue
		}
		matchedSigner = true
		if !sig.ValidityPeriod(v.now) {
			continue
		}
		matchedTime = true
		for _, key := range keys {
			if key.KeyTag() != sig.KeyTag || key.Algorithm != sig.Algorithm || key.Protocol != 3 || key.Flags&256 == 0 {
				continue
			}
			matchedKey = true
			if err := sig.Verify(key, data); err == nil {
				v.verified++
				return nil
			} else {
				last = err
			}
		}
	}
	if errors.Is(last, mdns.ErrAlg) || errors.Is(last, mdns.ErrKeyAlg) {
		return dnssecFailure{"Indeterminate", "DNSSEC signing algorithm is unsupported by this build"}
	}
	if last != nil {
		return dnssecFailure{"Bogus", fmt.Sprintf("RRSIG verification failed for %s %s", owner, mdns.TypeToString[typ])}
	}
	if !matchedSigner {
		return dnssecFailure{"Bogus", fmt.Sprintf("RRSIG signer does not match expected parent %s for %s %s", signer, owner, mdns.TypeToString[typ])}
	}
	if !matchedTime {
		return dnssecFailure{"Bogus", fmt.Sprintf("RRSIG outside validity period for %s %s", owner, mdns.TypeToString[typ])}
	}
	if !matchedKey {
		return dnssecFailure{"Bogus", fmt.Sprintf("no DNSKEY matches RRSIG key tag %d for %s %s", signatures[0].KeyTag, owner, mdns.TypeToString[typ])}
	}
	return dnssecFailure{"Bogus", fmt.Sprintf("RRSIG verification failed for %s %s", owner, mdns.TypeToString[typ])}
}

func (v *dnssecValidator) verifyNamedRRSet(owner string, typ uint16, data []mdns.RR, signatures []*mdns.RRSIG) error {
	if len(signatures) == 0 {
		return dnssecFailure{"Bogus", fmt.Sprintf("missing RRSIG for authenticated %s %s RRset", owner, mdns.TypeToString[typ])}
	}
	owner = mdns.Fqdn(strings.ToLower(owner))
	seen := make(map[string]bool)
	var last error
	for _, signature := range signatures {
		signer := mdns.Fqdn(strings.ToLower(signature.SignerName))
		if seen[signer] {
			continue
		}
		seen[signer] = true
		if !mdns.IsSubDomain(signer, owner) {
			last = dnssecFailure{"Bogus", "RRSIG signer is not an ancestor of the RRset owner"}
			continue
		}
		// The RRSIG signer identifies the zone whose key must authenticate
		// this RRset. Query its apex SOA rather than assuming a SOA lookup at
		// an aliased owner will expose the authoritative zone boundary.
		zone, soaRecords, soaSigs, err := v.zoneFor(signer)
		if err != nil {
			last = err
			continue
		}
		if !strings.EqualFold(zone, signer) {
			last = dnssecFailure{"Bogus", "RRSIG signer does not identify the authoritative zone apex"}
			continue
		}
		v.nameZones[owner] = zone
		keys, err := v.zoneKeys(zone)
		if err != nil {
			last = err
			continue
		}
		if err = v.verifyRRSet(zone, mdns.TypeSOA, soaRecords, soaSigs, zone, keys); err != nil {
			last = err
			continue
		}
		if err = v.verifyRRSet(owner, typ, data, signatures, zone, keys); err == nil {
			return nil
		} else {
			last = err
		}
	}
	if last == nil {
		last = dnssecFailure{"Bogus", "no RRSIG has a valid ancestor signer"}
	}
	return last
}

func (v *dnssecValidator) zoneFor(name string) (string, []mdns.RR, []*mdns.RRSIG, error) {
	name = mdns.Fqdn(strings.ToLower(name))
	if zone := v.nameZones[name]; zone != "" {
		msg, err := v.query(zone, mdns.TypeSOA)
		if err != nil {
			return "", nil, nil, err
		}
		soa, sigs := soaSet(msg)
		return zone, soa, sigs, nil
	}
	msg, err := v.query(name, mdns.TypeSOA)
	if err != nil {
		return "", nil, nil, err
	}
	soa, sigs := soaSet(msg)
	if len(soa) == 0 {
		return "", nil, nil, dnssecFailure{"Indeterminate", "authoritative SOA not found; zone boundary cannot be established"}
	}
	zone := soa[0].Header().Name
	if !mdns.IsSubDomain(zone, name) || len(sigs) == 0 {
		return "", nil, nil, dnssecFailure{"Indeterminate", "SOA owner is not a signed ancestor of the answer"}
	}
	v.nameZones[name] = zone
	return zone, soa, sigs, nil
}

func soaSet(msg *mdns.Msg) ([]mdns.RR, []*mdns.RRSIG) {
	if msg == nil {
		return nil, nil
	}
	var all []mdns.RR
	all = append(all, msg.Answer...)
	all = append(all, msg.Ns...)
	var candidates []mdns.RR
	var sigs []*mdns.RRSIG
	for _, rr := range all {
		if rr.Header().Class == mdns.ClassINET && rr.Header().Rrtype == mdns.TypeSOA && (len(candidates) == 0 || strings.EqualFold(rr.Header().Name, candidates[0].Header().Name)) {
			candidates = append(candidates, rr)
		}
	}
	if len(candidates) == 0 {
		return nil, nil
	}
	owner := candidates[0].Header().Name
	for _, rr := range all {
		if sig, ok := rr.(*mdns.RRSIG); ok && sig.Hdr.Class == mdns.ClassINET && sig.TypeCovered == mdns.TypeSOA && strings.EqualFold(sig.Hdr.Name, owner) {
			sigs = append(sigs, sig)
		}
	}
	return candidates, sigs
}

func (v *dnssecValidator) zoneKeys(zone string) ([]*mdns.DNSKEY, error) {
	zone = mdns.Fqdn(strings.ToLower(zone))
	if keys := v.zones[zone]; len(keys) > 0 {
		return keys, nil
	}
	if zone == "." {
		return v.rootKeys()
	}
	parent := parentZone(zone)
	parentKeys, err := v.zoneKeys(parent)
	if err != nil {
		return nil, err
	}
	dsMsg, err := v.query(zone, mdns.TypeDS)
	if err != nil {
		return nil, err
	}
	dsRecords, dsSigs := rrset(dsMsg.Answer, zone, mdns.TypeDS)
	if len(dsRecords) == 0 {
		return nil, dnssecFailure{"Indeterminate", "delegation has no DS RRset; authenticated denial proof is not implemented"}
	}
	if err = v.verifyRRSet(zone, mdns.TypeDS, dsRecords, dsSigs, parent, parentKeys); err != nil {
		return nil, err
	}
	keyMsg, err := v.query(zone, mdns.TypeDNSKEY)
	if err != nil {
		return nil, err
	}
	keys, keySigs := dnskeySet(keyMsg, zone)
	if len(keys) == 0 {
		return nil, dnssecFailure{"Bogus", "authenticated DS delegation has no DNSKEY RRset"}
	}
	var trusted []*mdns.DNSKEY
	supportedDS := false
	for _, key := range keys {
		for _, rr := range dsRecords {
			ds, ok := rr.(*mdns.DS)
			if !ok || (ds.DigestType != mdns.SHA256 && ds.DigestType != mdns.SHA384) {
				continue
			}
			supportedDS = true
			digest := key.ToDS(ds.DigestType)
			if digest != nil && digest.KeyTag == ds.KeyTag && digest.Algorithm == ds.Algorithm && strings.EqualFold(digest.Digest, ds.Digest) && key.Protocol == 3 && key.Flags&256 != 0 {
				trusted = append(trusted, key)
			}
		}
	}
	if !supportedDS {
		return nil, dnssecFailure{"Indeterminate", "delegation uses an unsupported DS digest algorithm"}
	}
	if len(trusted) == 0 {
		return nil, dnssecFailure{"Bogus", "delegated DNSKEY does not match any authenticated DS record"}
	}
	keyRRs := make([]mdns.RR, len(keys))
	for i := range keys {
		keyRRs[i] = keys[i]
	}
	if err = v.verifyRRSet(zone, mdns.TypeDNSKEY, keyRRs, keySigs, zone, trusted); err != nil {
		return nil, err
	}
	v.zones[zone] = keys
	return keys, nil
}

func activeDNSSECRootAnchors(now time.Time) []dnssecTrustAnchor {
	out := make([]dnssecTrustAnchor, 0, len(dnssecRootAnchors))
	for _, a := range dnssecRootAnchors {
		if !a.validUntil.IsZero() && !now.Before(a.validUntil) {
			continue
		}
		out = append(out, a)
	}
	return out
}
func (v *dnssecValidator) rootKeys() ([]*mdns.DNSKEY, error) {
	msg, err := v.query(".", mdns.TypeDNSKEY)
	if err != nil {
		return nil, err
	}
	keys, signatures := dnskeySet(msg, ".")
	if len(keys) == 0 {
		return nil, dnssecFailure{"Indeterminate", "root DNSKEY RRset is absent"}
	}
	configured := v.rootAnchors
	if configured == nil {
		configured = activeDNSSECRootAnchors(v.now)
	}
	anchors := make([]*mdns.DS, 0, len(configured))
	labels := make(map[*mdns.DS]string)
	for _, a := range configured {
		if !a.validUntil.IsZero() && !v.now.Before(a.validUntil) {
			continue
		}
		ds := &mdns.DS{Hdr: mdns.RR_Header{Name: ".", Rrtype: mdns.TypeDS, Class: mdns.ClassINET}, KeyTag: a.keyTag, Algorithm: a.algorithm, DigestType: a.digestType, Digest: a.digest}
		anchors = append(anchors, ds)
		labels[ds] = a.label
	}
	if len(anchors) == 0 {
		return nil, dnssecFailure{"Indeterminate", "no current root trust anchor is configured"}
	}
	for _, key := range keys {
		for _, anchor := range anchors {
			digest := key.ToDS(anchor.DigestType)
			if digest == nil || digest.KeyTag != anchor.KeyTag || digest.Algorithm != anchor.Algorithm || !strings.EqualFold(digest.Digest, anchor.Digest) {
				continue
			}
			keyRRs := make([]mdns.RR, len(keys))
			for i := range keys {
				keyRRs[i] = keys[i]
			}
			if err = v.verifyRRSet(".", mdns.TypeDNSKEY, keyRRs, signatures, ".", []*mdns.DNSKEY{key}); err == nil {
				v.anchor = fmt.Sprintf("IANA %s (%d)", labels[anchor], anchor.KeyTag)
				v.zones["."] = keys
				return keys, nil
			}
		}
	}
	return nil, dnssecFailure{"Bogus", "root DNSKEY RRset does not match a current IANA trust anchor or its signature is invalid"}
}

func dnskeySet(msg *mdns.Msg, owner string) ([]*mdns.DNSKEY, []*mdns.RRSIG) {
	data, signatures := rrset(msg.Answer, owner, mdns.TypeDNSKEY)
	keys := make([]*mdns.DNSKEY, 0, len(data))
	for _, rr := range data {
		if key, ok := rr.(*mdns.DNSKEY); ok {
			keys = append(keys, key)
		}
	}
	return keys, signatures
}

func parentZone(zone string) string {
	zone = strings.TrimSuffix(mdns.Fqdn(zone), ".")
	if zone == "" {
		return "."
	}
	i := strings.IndexByte(zone, '.')
	if i < 0 || i == len(zone)-1 {
		return "."
	}
	return zone[i+1:] + "."
}
