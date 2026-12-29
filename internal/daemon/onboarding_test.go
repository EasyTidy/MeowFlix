package daemon

import (
	"path/filepath"
	"testing"

	"github.com/EasyTidy/MeowFlix/internal/config"
	"github.com/EasyTidy/MeowFlix/internal/ui"
	"github.com/EasyTidy/MeowFlix/pkg/scrape"
)

func TestFirstRunMarker(t *testing.T) {
	for _, tc := range []struct {
		name                   string
		fresh, oldDB, headless bool
		want                   string
	}{
		{"desktop", true, false, false, "pending"}, {"existing file", false, false, false, "inactive"},
		{"existing DB", true, true, false, "inactive"}, {"headless", true, false, true, "inactive"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			d := New(Options{ConfigPath: filepath.Join(dir, "config.yaml"), Headless: tc.headless})
			cfg := config.Default()
			cfg.Server.Enabled = false
			cfg.Scrape.DB = filepath.Join(dir, "store.db")
			d.cfgAtomic.Store(cfg)
			d.newDesktopConfig = tc.fresh
			if tc.oldDB {
				st, err := scrape.Open(cfg.Scrape.DB)
				if err != nil {
					t.Fatal(err)
				}
				st.Close()
			}
			d.configureScrape(cfg.Scrape)
			st := d.local.Load()
			if st == nil {
				t.Fatal("database not opened")
			}
			defer st.Close()
			if state, err := d.Onboarding(""); err != nil || state != tc.want {
				t.Fatalf("state %q, %v", state, err)
			}
			if tc.want == "pending" {
				if _, err := st.AddLibrary(dir, "movie"); err != nil {
					t.Fatal(err)
				}
				if got, _ := d.Onboarding(""); got != "inactive" {
					t.Fatal("empty library must suppress automatic onboarding")
				}
			}
		})
	}
}

func TestOnboardingTransitions(t *testing.T) {
	for _, decision := range []string{"local", "skipped", "configured"} {
		d := newConnectDaemon(t)
		cfg := config.Default()
		cfg.Server.Enabled = false
		d.cfgAtomic.Store(cfg)
		if err := d.local.Load().SetSettings(map[string]string{onboardingKey: "pending"}); err != nil {
			t.Fatal(err)
		}
		for _, action := range []string{decision, decision, ""} {
			if got, err := d.Onboarding(action); err != nil || got != decision {
				t.Fatalf("%s: %s %v", action, got, err)
			}
		}
		for _, action := range []string{"verified", "configured", "skipped", "local", ""} {
			if got, err := d.Onboarding(action); err != nil || got != "verified" {
				t.Fatalf("stale %q downgraded verification: %q %v", action, got, err)
			}
		}
	}
}

func TestOnboardingFirstServerOnly(t *testing.T) {
	d := newConnectDaemon(t)
	if err := config.EnsureFile(d.opts.ConfigPath); err != nil {
		t.Fatal(err)
	}
	input := ui.EmbyServerInput{FirstOnly: true, Address: "http://nas:8096", Type: "jellyfin", Username: "guest"}
	done := make(chan error, 2)
	for range 2 {
		go func() { _, err := d.SaveEmbyServer(0, input); done <- err }()
	}
	for range 2 {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	rows, err := d.local.Load().EmbyServers()
	if err != nil || len(rows) != 1 {
		t.Fatalf("saved %d: %v", len(rows), err)
	}
	cfg, err := config.Parse(d.opts.ConfigPath, false)
	if err != nil || !cfg.Server.Enabled || cfg.Server.Address != input.Address || cfg.Server.Type != "jellyfin" || cfg.Players.Cast != "auto" {
		t.Fatalf("wrong first server or lost player config: %v", err)
	}
}
