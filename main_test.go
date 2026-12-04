package main

import (
	"github.com/egoist/mygo/ui"
	"image/png"
	"netscope/internal/diagnostic"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestWorkspace(t *testing.T) {
	a := &workspace{}
	tt := ui.NewTester(a.view, 1050, 720)
	if !tt.HasText("Ready to diagnose") {
		t.Fatal(tt.Texts())
	}
	if err := tt.Click("Run diagnostic"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("enter a valid host or HTTP(S) URL") || a.running {
		t.Fatal(tt.Texts())
	}
	if err := tt.Click("Session history"); err != nil {
		t.Fatal(err)
	}
	if a.page != 1 || !tt.HasText("No runs yet. Start a diagnostic to build session history.") {
		t.Fatal(tt.Texts())
	}
	if err := tt.Click("Diagnostics"); err != nil {
		t.Fatal(err)
	}
	if a.page != 0 {
		t.Fatal(a.page)
	}
}

func TestReportAndHistory(t *testing.T) {
	r := diagnostic.Report{Target: "https://example.test", Address: "192.0.2.1:443", Family: diagnostic.IPv4, Started: time.Now(), Total: 120 * time.Millisecond, StatusCode: 503, Steps: []diagnostic.Step{
		{Name: "DNS", State: "OK", Detail: "192.0.2.1", Duration: 20 * time.Millisecond},
		{Name: "TCP", State: "OK", Detail: "192.0.2.1:443", Duration: 40 * time.Millisecond},
		{Name: "TLS", State: "OK", Detail: "TLS 1.3", Duration: 30 * time.Millisecond},
		{Name: "HTTP", State: "OK", Detail: "HTTP 503", Duration: 30 * time.Millisecond},
	}}
	a := &workspace{target: "example.test", report: &r, history: []diagnostic.Report{r}}
	tt := ui.NewTester(a.view, 1050, 720)
	if !tt.HasText("Connection stages") || !tt.HasText("503") {
		t.Fatal(tt.Texts())
	}
	if err := tt.Click("Session history"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("View report"); err != nil {
		t.Fatal(err)
	}
	if a.page != 0 || a.report.StatusCode != 503 {
		t.Fatal("report navigation")
	}
	if err := tt.Click("Session history"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Clear history"); err != nil {
		t.Fatal(err)
	}
	if len(a.history) != 0 {
		t.Fatal("history not cleared")
	}
	if err := tt.Click("Diagnostics"); err != nil {
		t.Fatal(err)
	}
	tt.SetSize(800, 560)
	tt.SetDark(true)
	if !tt.HasText("Connection stages") {
		t.Fatal(tt.Texts())
	}
	if dir := os.Getenv("NETSCOPE_CAPTURE"); dir != "" {
		tt.SetSize(1050, 720)
		for _, dark := range []bool{false, true} {
			tt.SetDark(dark)
			name := "light"
			if dark {
				name = "dark"
			}
			f, err := os.Create(filepath.Join(dir, "netscope-"+name+".png"))
			if err != nil {
				t.Fatal(err)
			}
			err = png.Encode(f, tt.Image())
			closeErr := f.Close()
			if err != nil {
				t.Fatal(err)
			}
			if closeErr != nil {
				t.Fatal(closeErr)
			}
		}
	}
}
