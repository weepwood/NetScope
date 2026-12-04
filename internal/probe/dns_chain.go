package probe

import (
	"errors"
	"golang.org/x/net/dns/dnsmessage"
	"strings"
)

func cnameOwners(answers []dnsmessage.Resource, query string) (map[string]bool, error) {
	aliases := map[string]string{}
	conflicts := map[string]bool{}
	address := map[string]bool{}
	for _, a := range answers {
		if a.Header.Class != dnsmessage.ClassINET {
			continue
		}
		owner := strings.ToLower(a.Header.Name.String())
		switch v := a.Body.(type) {
		case *dnsmessage.CNAMEResource:
			target := strings.ToLower(v.CNAME.String())
			if prior, ok := aliases[owner]; ok && prior != target {
				conflicts[owner] = true
			}
			aliases[owner] = target
		case *dnsmessage.AResource, *dnsmessage.AAAAResource:
			address[owner] = true
		}
	}
	seen := map[string]bool{}
	for owner := strings.ToLower(query); ; {
		if seen[owner] || len(seen) >= 17 {
			return nil, errors.New("DNS CNAME loop or chain exceeds 16 links")
		}
		seen[owner] = true
		next, ok := aliases[owner]
		if !ok {
			return seen, nil
		}
		if conflicts[owner] || address[owner] {
			return nil, errors.New("DNS CNAME conflicts with another answer")
		}
		owner = next
	}
}
