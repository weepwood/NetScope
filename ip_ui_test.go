package main

import (
	"errors"
	"fmt"
	"testing"
	"testing/synctest"
	"time"

	"github.com/egoist/mygo/ui"
	"netscope/internal/network"
)

func TestAddressRefreshSingleReadAndLateReply(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := &workspace{page: 13}
		s := &a.network
		s.message[2] = "provider result"
		s.refresh(func() ([]network.Address, error) { return []network.Address{{IP: "192.0.2.1"}}, nil })
		synctest.Wait()
		if s.localLoaded || a.serviceDelay(time.Now()) > activePoll || !a.service(time.Now()) || !s.localLoaded || len(s.local) != 1 || s.pending != nil {
			t.Fatal("address result was not delivered by the service loop")
		}
		release := make(chan struct{})
		s.refresh(func() ([]network.Address, error) {
			<-release
			return nil, errors.New("fixture error")
		})
		first := s.pending
		s.refresh(func() ([]network.Address, error) { return nil, nil })
		a.navigate(4)
		synctest.Wait()
		if first != s.pending || a.anyBusy() || s.collectAddresses() {
			t.Fatal("slow interface read blocked navigation or allowed duplicate work")
		}
		close(release)
		synctest.Wait()
		a.service(time.Now())
		if !s.localFailed || len(s.local) != 1 || s.message[2] != "provider result" || a.page != 4 {
			t.Fatal("failed refresh changed provider result or old addresses")
		}
		s.refresh(func() ([]network.Address, error) { return nil, nil })
		synctest.Wait()
		a.service(time.Now())
		if s.localFailed || !s.localLoaded || len(s.local) != 0 || a.serviceDelay(time.Now()) != idlePoll {
			t.Fatal("empty result did not return to idle")
		}
		stop := make(chan struct{})
		s.refresh(func() ([]network.Address, error) { <-stop; return []network.Address{{IP: "192.0.2.3"}}, nil })
		a.shutdown()
		close(stop)
		synctest.Wait()
		if s.pending != nil || s.localLoaded || len(s.local) > 0 {
			t.Fatal("closed window consumed late result")
		}
	})
}

func TestHideAddressesDuringRead(t *testing.T) {
	for _, initial := range []bool{true, false} {
		a := &workspace{page: 13}
		s := &a.network
		s.pending = make(chan addressRead, 1)
		if !initial {
			s.localLoaded = true
			s.local = []network.Address{{IP: "192.0.2.1"}}
		}
		s.ip = &network.IPReport{Provider: "https://provider.test", State: "OK"}
		tt := ui.NewTester(a.view, 800, 560)
		if err := tt.Click("Hide addresses"); err != nil {
			t.Fatal(err, tt.Texts())
		}
		tt.Frame()
		if !tt.HasText("Addresses hidden.") || tt.HasText("192.0.2.1") || len(s.local) != 0 || s.pending == nil || s.ip == nil {
			t.Fatal("hidden addresses still visible or read dropped", tt.Texts())
		}
		s.pending <- addressRead{rows: []network.Address{{IP: "192.0.2.2"}}}
		tt.Frame()
		if s.pending != nil || s.localLoaded || s.ignoreReply || s.ip == nil || tt.HasText("192.0.2.2") || tt.HasText("Hide addresses") {
			t.Fatal("late read replaced hidden list", tt.Texts())
		}
	}
}

func TestAddressListAndProviderIndependent(t *testing.T) {
	a := workspaceWithResults()
	a.navigate(13)
	s := &a.network
	s.ip = &network.IPReport{State: "Failed", Provider: "https://example.test", Detail: "Timeout"}
	s.localFailed = true
	for i := range s.local {
		s.local[i].Interface = fmt.Sprintf("long-virtual-interface-%d", i)
	}
	tt := ui.NewTester(a.view, 800, 560)
	if !tt.HasText("Refresh failed. Showing the previous local addresses.") || tt.HasText("IP: ") || tt.HasText("ASN  · Organization ") {
		t.Fatal(tt.Texts())
	}
	captureAdvanced(t, tt, "p15-interfaces-en")
	if err := tt.Click("Hide addresses"); err != nil || s.localLoaded || len(s.local) > 0 || s.ip == nil {
		t.Fatal(err, tt.Texts())
	}
	tt.Frame()
	if err := tt.Click("IP information endpoint"); err != nil {
		t.Fatal(err)
	}
	tt.Type("x")
	tt.Frame()
	if !tt.HasText(earlierReport) || a.anyBusy() {
		t.Fatal(tt.Texts())
	}
	if err := tt.Click("Close report"); err != nil || s.ip != nil || s.ipEndpoint == "" {
		t.Fatal(err, tt.Texts())
	}
	s.localLoaded = true
	tt.Frame()
	if !tt.HasText("No active local addresses found.") {
		t.Fatal(tt.Texts())
	}
}
