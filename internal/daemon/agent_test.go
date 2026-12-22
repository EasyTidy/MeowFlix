package daemon

import (
	"errors"
	"testing"
	"time"

	"github.com/EasyTidy/MeowFlix/internal/config"
	"github.com/EasyTidy/MeowFlix/internal/trakt"
)

func TestAgentTraktCacheTTL(t *testing.T) {
	c := newAgentTraktCache()
	calls := 0
	load := func() ([]trakt.HistoryItem, []trakt.RatingItem, error) {
		calls++
		return []trakt.HistoryItem{{Title: "A"}}, nil, nil
	}
	for i := 0; i < 3; i++ {
		hist, _, err := c.fetch("h:1:50", load)
		if err != nil || len(hist) != 1 {
			t.Fatalf("fetch %d: %+v %v", i, hist, err)
		}
	}
	if calls != 1 {
		t.Fatalf("load called %d times, want 1", calls)
	}
	c.entries["h:1:50"].at = time.Now().Add(-2 * agentTraktTTL)
	if _, _, err := c.fetch("h:1:50", load); err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Fatalf("after expiry load called %d times, want 2", calls)
	}
	boom := errors.New("boom")
	if _, _, err := c.fetch("h:2:50", func() ([]trakt.HistoryItem, []trakt.RatingItem, error) {
		return nil, nil, boom
	}); !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
}

func TestAgentIncludeAdultReadsLiveConfig(t *testing.T) {
	var d Daemon
	if d.AgentIncludeAdult() {
		t.Fatal("AgentIncludeAdult must be false when no config is loaded")
	}
	store := func(includeAdult bool) {
		cfg := config.Default()
		cfg.Agent.IncludeAdult = includeAdult
		d.cfgAtomic.Store(cfg)
	}
	store(false)
	if d.AgentIncludeAdult() {
		t.Fatal("AgentIncludeAdult must follow agent.include_adult=false")
	}
	store(true)
	if !d.AgentIncludeAdult() {
		t.Fatal("AgentIncludeAdult must follow agent.include_adult=true after reload")
	}
	store(false)
	if d.AgentIncludeAdult() {
		t.Fatal("AgentIncludeAdult must follow agent.include_adult back to false")
	}
}
