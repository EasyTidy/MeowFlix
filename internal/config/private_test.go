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
}

func TestPrivateConfigYAMLRoundTrip(t *testing.T) {
	c := Default()
	c.Private = PrivateConfig{Enabled: true, AutoLockMinutes: 25, HideWhenLocked: false}
	raw, err := yaml.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"private:", "auto_lock_minutes: 25", "hide_when_locked: false"} {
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
