package probe

import (
	"net/netip"
	"sort"
	"strings"
)

// Compare only complete successful explicit A/AAAA answers. TTL, order and
// duplicate address records are not differences. No DNSSEC or poisoning claim.
func CompareAddressAnswers(a, b DNSResult) (same, comparable bool) {
	if a.Type != b.Type || (a.Type != "A" && a.Type != "AAAA") || a.Resolver == "System" || b.Resolver == "System" || a.State != "OK" || b.State != "OK" || strings.Contains(a.Detail, "Display limited") || strings.Contains(b.Detail, "Display limited") {
		return false, false
	}
	extract := func(r DNSResult) ([]string, bool) {
		set := map[string]bool{}
		for _, record := range r.Records {
			fields := strings.Fields(record)
			if len(fields) != 4 || fields[2] != "TTL" {
				continue
			}
			ip, e := netip.ParseAddr(fields[1])
			if e != nil {
				continue
			}
			if r.Type == "A" && !ip.Is4() || r.Type == "AAAA" && !ip.Is6() {
				continue
			}
			set[ip.String()] = true
		}
		if len(set) == 0 {
			return nil, false
		}
		var result []string
		for ip := range set {
			result = append(result, ip)
		}
		sort.Strings(result)
		return result, true
	}
	x, xok := extract(a)
	y, yok := extract(b)
	if !xok || !yok {
		return false, false
	}
	return strings.Join(x, ",") == strings.Join(y, ","), true
}
