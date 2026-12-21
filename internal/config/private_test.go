package config

import (
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestPrivateConfigDefaultsAndValidate(t *testing.T) {
	c := Default()
	c.Server.Enabled = false // keep the server section out of this test
	if c.Private.Enabled || c.Private.AutoLockMinutes != 10 || !c.Private.HideWhenLocked {
		t.Fatalf("unexpected private defaults: %+v", c.Private)
	}
	for _, bad := range []int{-1, 1441} {
		c.Private.AutoLockMinutes = bad
		if err := c.Validate(); err == nil {
			t.Fatalf("auto_lock_minutes=%d should fail", bad)
		}
	}
	c.Private.AutoLockMinutes = 0
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	c.Private.AutoLockMinutes = 1440
	if err := c.Validate(); err != nil {
		t.Fatalf("auto_lock_minutes=1440 should pass: %v", err)
	}
	// hide_when_locked is fixed at true.
	c.Private.HideWhenLocked = false
	if err := c.Validate(); err == nil {
		t.Fatal("hide_when_locked=false must fail validation")
	}
	if err := c.Private.Validate(); err == nil {
		t.Fatal("PrivateConfig.Validate must reject hide_when_locked=false")
	}
	// A config without a private section keeps the safe default.
	parsed, err := ParseBytes([]byte("server:\n  enabled: false\n"), "bare.yaml", false)
	if err != nil {
		t.Fatal(err)
	}
	if !parsed.Private.HideWhenLocked || parsed.Private.Enabled || parsed.Private.AutoLockMinutes != 10 {
		t.Fatalf("bare config private defaults: %+v", parsed.Private)
	}
}

func TestPrivateConfigYAMLRoundTrip(t *testing.T) {
	c := Default()
	c.Private = PrivateConfig{Enabled: true, AutoLockMinutes: 25, HideWhenLocked: true}
	raw, err := yaml.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"private:", "auto_lock_minutes: 25", "hide_when_locked: true"} {
		if !strings.Contains(string(raw), key) {
			t.Fatalf("serialized config missing %q:\n%s", key, raw)
		}
	}
	cp := c.Clone()
	if cp.Private != c.Private {
		t.Fatalf("clone lost private config: got %+v want %+v", cp.Private, c.Private)
	}
	parsed, err := ParseBytes(raw, "test.yaml", false)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Private != c.Private {
		t.Fatalf("round trip mismatch: got %+v want %+v", parsed.Private, c.Private)
	}
}
