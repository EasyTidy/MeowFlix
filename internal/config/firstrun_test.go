package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestEnsureFileCreatesValidFirstRunConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "meowflix.yaml")
	if err := EnsureFile(path); err != nil {
		t.Fatal(err)
	}

	cfg, err := Parse(path, false)
	if err != nil {
		t.Fatalf("generated config does not parse: %v", err)
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("generated config does not validate: %v", err)
	}
	if cfg.Server.Enabled {
		t.Error("first run must not enable a server before it has an address")
	}
	if cfg.UI.Theme != "dark_gold" {
		t.Errorf("ui.theme = %q, want dark_gold (graphite)", cfg.UI.Theme)
	}
	if got := cfg.NavPosition(); got != "top" {
		t.Errorf("nav position = %q, want top", got)
	}
	if !cfg.Library.TopFade {
		t.Error("library.top_fade must default to true")
	}
	// Everything the file omits comes from Default().
	if cfg.Players.Default != "mpv" {
		t.Errorf("players.default = %q, want mpv", cfg.Players.Default)
	}
}

func TestEnsureFileKeepsExistingConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "meowflix.yaml")
	const want = "server:\n  enabled: false\n"
	if err := os.WriteFile(path, []byte(want), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := EnsureFile(path); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Fatalf("EnsureFile rewrote an existing config:\n%s", got)
	}
}
