package session

import (
	"fmt"
	"time"
)

type Finding struct{ Code, Detail string }

func Findings(s Session) []Finding {
	var out []Finding
	add := func(code, detail string) { out = append(out, Finding{code, detail}) }
	for _, v := range s.Stages {
		switch v.Kind {
		case "Connection":
			for _, x := range v.Steps {
				if x.State == "Failed" || x.State == "Timeout" {
					add("Stage failed", x.Name+" · "+x.State)
					break
				}
			}
			if v.HTTPStatus >= 400 {
				add("HTTP error response", fmt.Sprintf("HTTP %d", v.HTTPStatus))
			}
		case "TCP stability":
			ok, fail, excluded, streak, longest, recovered := 0, 0, 0, 0, 0, 0
			for _, x := range v.TCP {
				switch x.State {
				case "OK":
					ok++
					if streak > 0 {
						recovered++
					}
					streak = 0
				case "Failed", "Timeout":
					fail++
					streak++
					longest = max(longest, streak)
				default:
					excluded++
					streak = 0
				}
			}
			if ok > 0 && fail > 0 {
				add("Intermittent TCP outcomes", fmt.Sprintf("%d/%d successful · %d excluded · longest failure streak %d · recoveries %d", ok, ok+fail, excluded, longest, recovered))
			}
			if fail > 0 && ok == 0 {
				add("No successful TCP handshake", fmt.Sprintf("%d failed attempts", fail))
			}
		case "Repeated route":
			reached, observed := 0, 0
			silent := false
			changed := false
			prior := map[int]string{}
			for _, r := range v.Rounds {
				if (r.State == "OK" || r.State == "Partial") && (r.Reached || len(r.Hops) > 0) {
					observed++
					if r.Reached {
						reached++
					}
				}
				if r.State != "OK" && r.State != "Partial" {
					continue
				}
				for _, h := range r.Hops {
					if h.Unanswered && r.Reached {
						silent = true
					}
					if len(h.Addresses) == 1 && h.RTTMS != nil {
						if p := prior[h.TTL]; p != "" && p != h.Addresses[0] {
							changed = true
						}
						prior[h.TTL] = h.Addresses[0]
					}
				}
			}
			if silent {
				add("Intermediate silence with destination reply", "Intermediate non-response is not forwarding loss.")
			}
			if changed {
				add("Observed hop reply changed", "Reply address changed at the same TTL; not proof of route change.")
			}
			if observed > 0 && reached == 0 {
				add("No destination reply in observed rounds", fmt.Sprintf("0/%d observed rounds", observed))
			}
		case "Protocol observation":
			for _, r := range v.Observations {
				if s.Plan.HTTP3 && r.State != "Complete" && !r.HasHeaders && r.State != "Canceled" {
					add("HTTP/3 response headers absent", "No HTTP/3 response headers observed; check UDP reachability, QUIC support and TLS verification independently.")
				}
				if r.CONNECT >= 400 {
					add("Proxy CONNECT rejected", fmt.Sprintf("HTTP %d", r.CONNECT))
				}
				if r.HTTPStatus >= 400 {
					add("HTTP error response", fmt.Sprintf("%s · HTTP %d", r.Route, r.HTTPStatus))
				}
				if r.Reads > 1 && r.MaxReadGap >= time.Second {
					add("Long application read gap", fmt.Sprintf("%s · %s", r.Route, r.MaxReadGap.Round(time.Millisecond)))
				}
				if r.Reads > 0 && r.ReadTail >= time.Second {
					add("Final quiet interval", fmt.Sprintf("%s · %s · %s", r.Route, r.ReadTail.Round(time.Millisecond), r.State))
				}
				long, rapid := false, false
				for i := 1; i < len(r.Events); i++ {
					gap := r.Events[i].At - r.Events[i-1].At
					if long && gap <= 20*time.Millisecond {
						rapid = true
					}
					long = gap >= time.Second
				}
				if rapid {
					add("Long event gap followed by rapid arrival", r.Route+" · ≥1 s then ≤20 ms; buffering not established")
				}
			}
			if len(v.Observations) == 2 {
				a, b := v.Observations[0], v.Observations[1]
				if a.Route == "Direct" && b.Route == "Proxy" && a.HasHeaders && !b.HasHeaders && b.State != "Canceled" {
					add("Direct headers observed; proxy headers absent", b.State+" · sequential observation, not proof of proxy fault")
				}
			}
		}
	}
	return out
}
