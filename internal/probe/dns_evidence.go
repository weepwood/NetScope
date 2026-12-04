package probe

import (
	"fmt"
	"golang.org/x/net/dns/dnsmessage"
	"strconv"
	"strings"
	"time"
)

type DNSSECEvidence struct {
	AD, DO                    bool
	Signatures, DenialRecords int
	Validation                DNSSECValidation
}
type DNSSECValidation struct {
	State, Zone, Anchor, Reason string
	VerifiedRRsets              int
}

func inspectDNSSEC(m dnsmessage.Message) *DNSSECEvidence {
	v := &DNSSECEvidence{AD: m.AuthenticData}
	for _, r := range m.Additionals {
		if r.Header.Type == dnsmessage.TypeOPT {
			v.DO = r.Header.DNSSECAllowed()
		}
	}
	for _, section := range [][]dnsmessage.Resource{m.Answers, m.Authorities} {
		for _, r := range section {
			switch r.Header.Type {
			case 46:
				v.Signatures++
			case 47, 50:
				v.DenialRecords++
			}
		}
	}
	return v
}
func (v DNSSECEvidence) Text() string {
	base := fmt.Sprintf("DNSSEC evidence: AD=%t · response DO=%t · RRSIG=%d · NSEC/NSEC3=%d", v.AD, v.DO, v.Signatures, v.DenialRecords)
	if v.Validation.State == "" {
		return base + " · independent validation not run"
	}
	result := base + " · local validation: " + v.Validation.State
	if v.Validation.Anchor != "" {
		result += " · " + v.Validation.Anchor
	}
	if v.Validation.Zone != "" {
		result += " · zone " + v.Validation.Zone
	}
	if v.Validation.VerifiedRRsets > 0 {
		result += fmt.Sprintf(" · %d RRsets verified", v.Validation.VerifiedRRsets)
	}
	if v.Validation.Reason != "" {
		result += " · " + v.Validation.Reason
	}
	return result
}

type TTLPoint struct {
	Round   int
	Elapsed time.Duration
	MinTTL  uint32
	Valid   bool
}

func CachePoints(rows []DNSResult) []TTLPoint {
	if len(rows) == 0 || rows[0].Round != 1 || rows[0].Endpoint == 0 || rows[0].Resolver == "System" {
		return nil
	}
	start := rows[0].Started
	if start.IsZero() {
		return nil
	}
	previous := start
	out := []TTLPoint{}
	for i, r := range rows {
		if r.Round != i+1 || r.Endpoint != rows[0].Endpoint || r.Resolver != rows[0].Resolver || r.Type != rows[0].Type || r.Started.Before(previous) {
			return nil
		}
		previous = r.Started
		p := TTLPoint{Round: r.Round, Elapsed: r.Started.Sub(start)}
		if r.State == "OK" && !strings.Contains(r.Detail, "Display limited") {
			for _, line := range r.Records {
				fields := strings.Fields(line)
				n := len(fields)
				if n < 2 || fields[n-2] != "TTL" {
					continue
				}
				v, e := strconv.ParseUint(strings.TrimSuffix(fields[n-1], "s"), 10, 32)
				if e == nil {
					if !p.Valid || uint32(v) < p.MinTTL {
						p.MinTTL = uint32(v)
					}
					p.Valid = true
				}
			}
		}
		out = append(out, p)
	}
	if len(out) < 2 {
		return nil
	}
	return out
}
