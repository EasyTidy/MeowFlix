package config

import "testing"

func TestAgentValidate(t *testing.T) {
	if err := (AgentConfig{}).Validate(); err != nil {
		t.Fatalf("empty agent section: %v", err)
	}
	if err := (AgentConfig{Playback: AgentPlaybackConfig{Enabled: true}}).Validate(); err != nil {
		t.Fatalf("playback enabled: %v", err)
	}
}

func TestAgentDefaultsOff(t *testing.T) {
	if Default().Agent.Playback.Enabled {
		t.Fatal("agent.playback.enabled must default to false")
	}
}
