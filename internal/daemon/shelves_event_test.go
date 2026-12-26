package daemon

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/EasyTidy/MeowFlix/internal/config"
	"github.com/EasyTidy/MeowFlix/internal/ui"
)

func shellTestConfig() *config.Config {
	cfg := config.Default()
	cfg.UI.Enabled = false
	cfg.Tray.Enabled = false
	cfg.Update.Enabled = false
	cfg.Scrape.Enabled = false
	cfg.Agent.LAN.Enabled = false
	cfg.Private.Enabled = false
	cfg.Log.File = ""
	return cfg
}

// waitEvent drains the hub channel until name arrives or the timeout expires.
func waitEvent(ch <-chan ui.Event, name string) bool {
	deadline := time.After(500 * time.Millisecond)
	for {
		select {
		case ev := <-ch:
			if ev.Name == name {
				return true
			}
		case <-deadline:
			return false
		}
	}
}

func TestApplyShellPublishesLibraryEventOnLibraryChange(t *testing.T) {
	d := New(Options{ConfigPath: filepath.Join(t.TempDir(), "meowflix.yaml")})
	events, _, cancel := d.events.Subscribe()
	defer cancel()

	first := shellTestConfig()
	d.applyShell(first)
	// The initial apply may publish unrelated status events; drain them.
	for len(events) > 0 {
		<-events
	}

	second := first.Clone()
	second.Library.Shelves = []config.ShelfConfig{{Kind: "recent"}, {Kind: "top"}}
	d.applyShell(second)
	if !waitEvent(events, ui.EventLibrary) {
		t.Fatal("changing library.shelves did not publish a library event")
	}

	third := second.Clone()
	third.Library.Ambient = "theme"
	d.applyShell(third)
	if !waitEvent(events, ui.EventLibrary) {
		t.Fatal("changing library.ambient did not publish a library event")
	}

	fourth := third.Clone()
	fourth.UI.Theme = "dark_warm"
	d.applyShell(fourth)
	if waitEvent(events, ui.EventLibrary) {
		t.Fatal("an unrelated UI change must not publish a library event")
	}
}
