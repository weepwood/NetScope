package main

import (
	"encoding/json"
	"os"
	"testing"

	"netscope/internal/buildinfo"
)

func TestApplicationVersionMatchesInstaller(t *testing.T) {
	raw, err := os.ReadFile("mygo.json")
	if err != nil {
		t.Fatal(err)
	}
	var config struct{ Version string }
	if err := json.Unmarshal(raw, &config); err != nil {
		t.Fatal(err)
	}
	if config.Version == "" || appVersion != config.Version || buildinfo.UserAgent != "NetScope/"+config.Version {
		t.Fatalf("mismatched versions: installer %q, app %q, client %q", config.Version, appVersion, buildinfo.UserAgent)
	}
}
