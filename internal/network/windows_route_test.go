package network

import (
	"reflect"
	"testing"
	"time"
)

func TestWindowsRouteCommandSpec(t *testing.T) {
	name, args, err := routeCommandSpec("windows", "203.0.113.8", "IPv4", 12)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"-d", "-h", "12", "-w", "500", "-4", "203.0.113.8"}
	if name != "tracert.exe" || !reflect.DeepEqual(args, want) {
		t.Fatalf("got %s %v, want tracert.exe %v", name, args, want)
	}
	name, args, err = routeCommandSpec("windows", "2001:db8::8", "IPv6", 10)
	if err != nil || name != "tracert.exe" || !reflect.DeepEqual(args, []string{"-d", "-h", "10", "-w", "500", "-6", "2001:db8::8"}) {
		t.Fatalf("IPv6 command: %s %v %v", name, args, err)
	}
}

func TestParseWindowsTracertThreeProbes(t *testing.T) {
	out := "" +
		"Tracing route to 203.0.113.8 over a maximum of 3 hops\r\n" +
		"  1    <1 ms    2 ms    3 ms  192.0.2.1\r\n" +
		"  2     *        *       *     Request timed out.\r\n" +
		"  3    20 ms   21 ms    *     203.0.113.8\r\n" +
		"Trace complete.\r\n"
	got := parseWindowsHops(out, 3)
	if len(got) != 3 {
		t.Fatalf("got %d hops: %+v", len(got), got)
	}
	if got[0].TTL != 1 || len(got[0].Replies) != 3 || got[0].Replies[0] != 1 || got[0].Unanswered != 0 || !reflect.DeepEqual(got[0].Addresses, []string{"192.0.2.1"}) {
		t.Fatalf("unexpected first hop: %+v", got[0])
	}
	if got[1].TTL != 2 || len(got[1].Replies) != 0 || got[1].Unanswered != 3 {
		t.Fatalf("unexpected timeout hop: %+v", got[1])
	}
	if got[2].TTL != 3 || len(got[2].Replies) != 2 || got[2].Unanswered != 1 || !reflect.DeepEqual(got[2].Addresses, []string{"203.0.113.8"}) {
		t.Fatalf("unexpected destination hop: %+v", got[2])
	}
}

func TestParseWindowsTracertChineseTimeout(t *testing.T) {
	out := "" +
		"  1    2 毫秒    3 毫秒    4 毫秒  192.0.2.1\r\n" +
		"  2     *        *        *     请求超时。\r\n"
	got := parseWindowsHops(out, 2)
	if len(got) != 2 || len(got[0].Replies) != 3 || got[1].Unanswered != 3 {
		t.Fatalf("unexpected localized tracert parse: %+v", got)
	}
}

func TestWindowsRouteRoundBudgetAccountsForThreeProbes(t *testing.T) {
	if got, want := routeRoundBudget("windows", 10), 18*time.Second; got != want {
		t.Fatalf("10-hop Windows round budget = %s, want %s", got, want)
	}
	if got, want := routeRoundBudget("windows", 20), 33*time.Second; got != want {
		t.Fatalf("20-hop Windows round budget = %s, want %s", got, want)
	}
	if got, want := routeRoundBudget("darwin", 10), 13*time.Second; got != want {
		t.Fatalf("macOS round budget = %s, want %s", got, want)
	}
}
