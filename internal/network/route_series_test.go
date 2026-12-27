package network

import (
	"context"
	"runtime"
	"testing"
	"time"
)

func TestPacedRouteSeriesBudget(t *testing.T) {
	c := RouteConfig{Host: "127.0.0.1", Family: "IPv4", MaxHops: 10, Rounds: 10}
	if ValidateRouteSeries(c) != nil || ValidateRoute(c) == nil {
		t.Fatal("series must be distinct from standard trace")
	}
	c.MaxHops = 15
	if ValidateRouteSeries(c) == nil {
		t.Fatal("over budget")
	}
	c.MaxHops = 10
	c.Rounds = 11
	if ValidateRouteSeries(c) == nil {
		t.Fatal("over budget")
	}
}
func TestPacedRouteSeriesRealCancellation(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" && runtime.GOOS != "windows" {
		t.Skip("platform adapter unavailable")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	start := time.Now()
	rounds := 0
	r := TraceSeries(ctx, RouteConfig{Host: "127.0.0.1", Family: "IPv4", MaxHops: 10, Rounds: 10}, func(v RouteRound) {
		rounds++
		if rounds == 2 {
			cancel()
		}
	})
	if r.State == "Unavailable" {
		t.Skip(r.Detail)
	}
	if r.State != "Canceled" || rounds != 2 || time.Since(start) < time.Second {
		t.Fatal(r, rounds)
	}
}
