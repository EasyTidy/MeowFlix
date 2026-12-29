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
	if cfg.Players.Default != "builtin" {
		t.Errorf("players.default = %q, want builtin", cfg.Players.Default)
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

// TestEnsureDevFileIsIsolated: the generated dev config must not collide with
// an installed release (port, icon, auto-update).
func TestEnsureDevFileIsIsolated(t *testing.T) {
	path := filepath.Join(t.TempDir(), "meowflix-dev.yaml")
	if err := EnsureDevFile(path); err != nil {
		t.Fatal(err)
	}
	cfg, err := Parse(path, false)
	if err != nil {
		t.Fatalf("dev config does not parse: %v", err)
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("dev config does not validate: %v", err)
	}
	if cfg.UI.Listen != DevUIListen {
		t.Errorf("dev ui.listen = %q, want %q", cfg.UI.Listen, DevUIListen)
	}
	if cfg.Tray.Icon != DevIconStyle {
		t.Errorf("dev tray.icon = %q, want %q", cfg.Tray.Icon, DevIconStyle)
	}
	if cfg.Update.Enabled {
		t.Error("dev config must not auto-update")
	}
}

// TestShippedExampleValidates guards the first-run setup flow: the Windows
// guide copies configs/meowflix.example.yaml to meowflix.yaml. If the template
// itself does not validate (an enabled server with placeholder credentials),
// the app starts in config_error before the user has changed anything.
func TestShippedExampleValidates(t *testing.T) {
	path := filepath.Join("..", "..", "configs", "meowflix.example.yaml")
	cfg, err := Parse(path, false)
	if err != nil {
		t.Fatalf("shipped example does not parse: %v", err)
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("shipped example must validate so a copied config starts normally: %v", err)
	}
	if cfg.Server.Enabled {
		t.Error("shipped example must keep server.enabled: false until the user fills in credentials")
	}
}

func TestEnsureHeadlessFileCreatesNoShellConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "meowflix.yaml")
	if err := EnsureHeadlessFile(path); err != nil {
		t.Fatal(err)
	}
	cfg, err := Parse(path, false)
	if err != nil {
		t.Fatalf("generated headless config does not parse: %v", err)
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("generated headless config does not validate: %v", err)
	}
	if !cfg.UI.Enabled {
		t.Error("headless config must keep the loopback API enabled")
	}
	if cfg.UI.Shell != "web" {
		t.Errorf("ui.shell = %q, want web", cfg.UI.Shell)
	}
	if cfg.Tray.Enabled {
		t.Error("headless config must keep the tray off")
	}
	if cfg.Server.Enabled {
		t.Error("first run must not enable a server before it has an address")
	}
}

// TestShippedHeadlessExampleValidates guards the headless release archive's
// config template: it must start without a Flutter shell and still validate.
func TestShippedHeadlessExampleValidates(t *testing.T) {
	path := filepath.Join("..", "..", "configs", "meowflix.headless.example.yaml")
	cfg, err := Parse(path, false)
	if err != nil {
		t.Fatalf("headless example does not parse: %v", err)
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("headless example does not validate: %v", err)
	}
	if !cfg.UI.Enabled {
		t.Error("headless example must keep the loopback API enabled")
	}
	if cfg.UI.Shell != "web" {
		t.Errorf("headless example ui.shell = %q, want web", cfg.UI.Shell)
	}
	if cfg.Tray.Enabled {
		t.Error("headless example must keep the tray off")
	}
	if cfg.Server.Enabled {
		t.Error("headless example must keep server.enabled: false until credentials are filled in")
	}
}

// TestShippedDevConfigValidates guards the template scripts/dev.sh copies: it
// must stay isolated from an installed release and validate as-is.
func TestShippedDevConfigValidates(t *testing.T) {
	path := filepath.Join("..", "..", "configs", "meowflix.dev.yaml")
	cfg, err := Parse(path, false)
	if err != nil {
		t.Fatalf("shipped dev config does not parse: %v", err)
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("shipped dev config must validate: %v", err)
	}
	if cfg.UI.Listen != DevUIListen {
		t.Errorf("dev template ui.listen = %q, want %q", cfg.UI.Listen, DevUIListen)
	}
	if cfg.Tray.Icon != DevIconStyle {
		t.Errorf("dev template tray.icon = %q, want %q", cfg.Tray.Icon, DevIconStyle)
	}
	if cfg.Update.Enabled {
		t.Error("dev template must not auto-update")
	}
	if !cfg.Scrape.Enabled {
		t.Error("dev template must enable the local scrape library so settings can be saved")
	}
}

func TestDesktopCastDefaultsAndCreation(t *testing.T) {
	for _, dev := range []bool{false, true} {
		path := filepath.Join(t.TempDir(), "config.yaml")
		for _, first := range []bool{true, false} {
			got, err := EnsureDesktopFile(path, dev)
			if err != nil || got != first {
				t.Fatalf("created %v, %v", got, err)
			}
		}
		cfg, err := Parse(path, false)
		if err != nil || cfg.Players.Cast != "auto" || cfg.Players.Default != "builtin" {
			t.Fatalf("unexpected defaults: %+v, %v", cfg, err)
		}
		for _, mode := range []string{"vlc", ""} {
			cfg.Players.Cast = mode
			if err := Save(path, cfg); err != nil {
				t.Fatal(err)
			}
			got, err := Parse(path, false)
			if err != nil || got.Players.Cast != mode {
				t.Fatalf("roundtrip cast %q: %+v, %v", mode, got, err)
			}
		}
		cfg.Players.Cast = "builtin"
		if cfg.Validate() == nil {
			t.Fatal("builtin is not a remote driver")
		}
		if created, err := EnsureDesktopFile(filepath.Join(path, "child"), dev); created || err == nil {
			t.Fatal("failed write reported created")
		}
	}
	path := filepath.Join(t.TempDir(), "headless.yaml")
	if err := EnsureHeadlessFile(path); err != nil {
		t.Fatal(err)
	}
	cfg, err := Parse(path, false)
	if err != nil || cfg.Players.Cast != "" || Default().Players.Cast != "" {
		t.Fatal("headless and legacy defaults must not change")
	}
}
