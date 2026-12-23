package config

import (
	"os"
	"path/filepath"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestWatchlogConfigDefaultsOff(t *testing.T) {
	c := Default()
	if c.Agent.Watchlog.Enabled {
		t.Fatal("agent.watchlog.enabled must default to false")
	}
	if c.Agent.LAN.AllowWatchlog {
		t.Fatal("agent.lan.allow_watchlog must default to false")
	}
}

func TestWatchlogConfigRoundTrip(t *testing.T) {
	cfg := Default()
	cfg.Agent.Watchlog.Enabled = true
	cfg.Agent.LAN.AllowWatchlog = true

	raw, err := yaml.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	agent, _ := doc["agent"].(map[string]any)
	wl, _ := agent["watchlog"].(map[string]any)
	if wl["enabled"] != true {
		t.Fatalf("marshalled agent.watchlog = %v", wl)
	}
	lan, _ := agent["lan"].(map[string]any)
	if lan["allow_watchlog"] != true {
		t.Fatalf("marshalled agent.lan = %v", lan)
	}

	path := filepath.Join(t.TempDir(), "meowflix.yaml")
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	parsed, err := Parse(path, false)
	if err != nil {
		t.Fatal(err)
	}
	if !parsed.Agent.Watchlog.Enabled || !parsed.Agent.LAN.AllowWatchlog {
		t.Fatalf("parsed watchlog config = %+v lan=%+v", parsed.Agent.Watchlog, parsed.Agent.LAN)
	}
}
