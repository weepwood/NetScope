package main

import (
	"context"
	"net"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"netscope/internal/journal"
)

func TestTCPHoldUIAndHistory(t *testing.T) {
	a := libraryWorkspace(t)
	a.page = 3
	l, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	defer l.Close()
	go func() {
		c, e := l.Accept()
		if e == nil {
			c.Write([]byte("test"))
			c.Close()
		}
	}()
	host, port, _ := net.SplitHostPort(l.Addr().String())
	a.tools.host = host
	a.tools.port = port
	a.tools.mode = 2
	tt := ui.NewTester(a.view, 1050, 850)
	if e = tt.Click("Start probe"); e != nil {
		t.Fatal(e)
	}
	until := time.Now().Add(3 * time.Second)
	for a.tools.busy && time.Now().Before(until) {
		time.Sleep(5 * time.Millisecond)
		a.tools.collect()
	}
	if a.tools.busy || a.tools.hold == nil || a.tools.hold.Bytes != 4 {
		t.Fatal(a.tools.hold)
	}
	tt.SetSize(1050, 850)
	if !tt.HasText("Peer closed the connection") {
		t.Fatal(tt.Texts())
	}
	waitDB(t, a)
	rows, e := a.library.store.Query(context.Background(), journal.Filter{Kind: "TCP Hold"})
	if e != nil || len(rows) != 1 || rows[0].State != "Partial" || rows[0].Success != 1 {
		t.Fatal(rows, e)
	}
	captureAdvanced(t, tt, "p9-tcp-hold")
}
