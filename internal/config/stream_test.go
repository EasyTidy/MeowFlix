package config

import (
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestAgentStreamConfigDefaultsAndValidate(t *testing.T) {
	c := Default()
	c.Server.Enabled = false // keep the server section out of this test
	if c.Agent.Stream.Enabled || c.Agent.Stream.TTLMinutes != 15 || c.Agent.Stream.PublicBaseURL != "" ||
		c.Agent.Stream.BindClientIP || c.Agent.LAN.AllowStream {
		t.Fatalf("unexpected stream defaults: %+v lan.allow_stream=%v", c.Agent.Stream, c.Agent.LAN.AllowStream)
	}
	if err := c.Validate(); err != nil {
		t.Fatalf("default stream config must validate: %v", err)
	}

	for _, ttl := range []int{0, -1, 121} {
		cfg := Default()
		cfg.Server.Enabled = false
		cfg.Agent.Stream.TTLMinutes = ttl
		if err := cfg.Validate(); err == nil {
			t.Fatalf("ttl_minutes=%d must fail validation", ttl)
		}
	}
	for _, ttl := range []int{1, 120} {
		cfg := Default()
		cfg.Server.Enabled = false
		cfg.Agent.Stream.TTLMinutes = ttl
		if err := cfg.Validate(); err != nil {
			t.Fatalf("ttl_minutes=%d must validate: %v", ttl, err)
		}
	}

	for _, bad := range []string{"ftp://x", "192.168.1.2:18096", "  ftp://x  "} {
		cfg := Default()
		cfg.Server.Enabled = false
		cfg.Agent.Stream.PublicBaseURL = bad
		if err := cfg.Validate(); err == nil {
			t.Fatalf("public_base_url=%q must fail validation", bad)
		}
	}
	for _, good := range []string{"http://192.168.1.2:18096", "https://media.example.com", "  https://media.example.com  "} {
		cfg := Default()
		cfg.Server.Enabled = false
		cfg.Agent.Stream.PublicBaseURL = good
		if err := cfg.Validate(); err != nil {
			t.Fatalf("public_base_url=%q must validate: %v", good, err)
		}
	}
}

func TestAgentStreamConfigYAMLRoundTrip(t *testing.T) {
	c := Default()
	c.Server.Enabled = false
	c.Agent.Stream = AgentStreamConfig{
		Enabled: true, PublicBaseURL: "http://192.168.1.2:18096", TTLMinutes: 30, BindClientIP: true,
	}
	c.Agent.LAN.AllowStream = true

	raw, err := yaml.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"stream:", "public_base_url: http://192.168.1.2:18096", "ttl_minutes: 30", "allow_stream: true", "bind_client_ip: true"} {
		if !strings.Contains(string(raw), key) {
			t.Fatalf("serialized config missing %q:\n%s", key, raw)
		}
	}
	parsed, err := ParseBytes(raw, "stream.yaml", false)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Agent.Stream != c.Agent.Stream || !parsed.Agent.LAN.AllowStream {
		t.Fatalf("agent.stream did not round-trip: %+v / allow_stream=%v", parsed.Agent.Stream, parsed.Agent.LAN.AllowStream)
	}
	if cp := c.Clone(); cp.Agent.Stream != c.Agent.Stream || !cp.Agent.LAN.AllowStream {
		t.Fatalf("clone lost agent.stream: %+v / allow_stream=%v", cp.Agent.Stream, cp.Agent.LAN.AllowStream)
	}

	// A config without the stream section keeps the safe defaults.
	bare, err := ParseBytes([]byte("server:\n  enabled: false\n"), "bare.yaml", false)
	if err != nil {
		t.Fatal(err)
	}
	if bare.Agent.Stream.Enabled || bare.Agent.Stream.TTLMinutes != 15 || bare.Agent.Stream.PublicBaseURL != "" ||
		bare.Agent.Stream.BindClientIP || bare.Agent.LAN.AllowStream {
		t.Fatalf("bare stream defaults = %+v / allow_stream=%v", bare.Agent.Stream, bare.Agent.LAN.AllowStream)
	}
}
