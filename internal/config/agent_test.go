package config

import "testing"

func TestAgentValidate(t *testing.T) {
	// A parsed config starts from Default(), so stream.ttl_minutes is 15 when
	// the YAML omits the section.
	stream := AgentStreamConfig{TTLMinutes: DefaultStreamTTLMinutes}
	if err := (AgentConfig{Stream: stream}).Validate(); err != nil {
		t.Fatalf("empty agent section: %v", err)
	}
	if err := (AgentConfig{Playback: AgentPlaybackConfig{Enabled: true}, Stream: stream}).Validate(); err != nil {
		t.Fatalf("playback enabled: %v", err)
	}
}

func TestAgentDefaultsOff(t *testing.T) {
	d := Default().Agent
	if d.Playback.Enabled || d.LAN.Enabled || d.LAN.AllowPlayback {
		t.Fatalf("agent defaults must be off: %+v", d)
	}
	if d.LAN.Listen != "" || d.LAN.Token != "" || d.LAN.TLSCert != "" || d.LAN.TLSKey != "" || len(d.LAN.AllowedOrigins) != 0 {
		t.Fatalf("agent.lan defaults must be empty: %+v", d.LAN)
	}
}

func TestAgentLANValidate(t *testing.T) {
	// Disabled LAN needs no fields.
	if err := (AgentLANConfig{}).Validate(); err != nil {
		t.Fatalf("disabled LAN: %v", err)
	}
	base := AgentLANConfig{Enabled: true, Listen: "0.0.0.0:18097", Token: "t"}
	if err := base.Validate(); err != nil {
		t.Fatalf("enabled LAN: %v", err)
	}
	// listen/token required when enabled (and listen may be non-loopback).
	bad := base
	bad.Listen = ""
	if err := bad.Validate(); err == nil {
		t.Fatal("enabled LAN with empty listen must fail")
	}
	bad = base
	bad.Token = ""
	if err := bad.Validate(); err == nil {
		t.Fatal("enabled LAN with empty token must fail")
	}
	// TLS cert/key must be paired.
	bad = base
	bad.TLSCert = "cert.pem"
	if err := bad.Validate(); err == nil {
		t.Fatal("cert without key must fail")
	}
	bad = base
	bad.TLSKey = "key.pem"
	if err := bad.Validate(); err == nil {
		t.Fatal("key without cert must fail")
	}
	ok := base
	ok.TLSCert, ok.TLSKey = "cert.pem", "key.pem"
	if err := ok.Validate(); err != nil {
		t.Fatalf("paired TLS: %v", err)
	}
}

func TestAgentLANConfigValidateViaSection(t *testing.T) {
	cfg := Default()
	cfg.Agent.LAN = AgentLANConfig{Enabled: true} // missing listen/token
	if err := cfg.Agent.Validate(); err == nil {
		t.Fatal("AgentConfig.Validate must check LAN")
	}
}
