package daemon

// Agent read side: Trakt history/ratings behind a short TTL cache, the
// playback switch and the local now-playing probe used by /api/agent/*.

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/EasyTidy/MeowFlix/internal/agentskills"
	"github.com/EasyTidy/MeowFlix/internal/config"
	"github.com/EasyTidy/MeowFlix/internal/i18n"
	"github.com/EasyTidy/MeowFlix/internal/trakt"
	"github.com/EasyTidy/MeowFlix/pkg/playback"
)

// agentTraktTTL bounds how often the agent can hit the Trakt API.
const agentTraktTTL = 5 * time.Minute

type agentTraktEntry struct {
	loading bool
	ready   chan struct{}
	at      time.Time
	hist    []trakt.HistoryItem
	rates   []trakt.RatingItem
	err     error
}

// agentTraktCache is a TTL cache with single-flight per key: several agent
// calls in a row must not turn into several Trakt requests.
type agentTraktCache struct {
	mu      sync.Mutex
	entries map[string]*agentTraktEntry
}

func newAgentTraktCache() *agentTraktCache {
	return &agentTraktCache{entries: map[string]*agentTraktEntry{}}
}

func (c *agentTraktCache) fetch(key string, load func() ([]trakt.HistoryItem, []trakt.RatingItem, error)) ([]trakt.HistoryItem, []trakt.RatingItem, error) {
	c.mu.Lock()
	if e, ok := c.entries[key]; ok {
		if e.loading {
			c.mu.Unlock()
			<-e.ready
			return e.hist, e.rates, e.err
		}
		if time.Since(e.at) < agentTraktTTL {
			c.mu.Unlock()
			return e.hist, e.rates, e.err
		}
	}
	e := &agentTraktEntry{loading: true, ready: make(chan struct{})}
	c.entries[key] = e
	c.mu.Unlock()

	e.hist, e.rates, e.err = load()

	c.mu.Lock()
	e.at, e.loading = time.Now(), false
	close(e.ready)
	c.mu.Unlock()
	return e.hist, e.rates, e.err
}

// AgentPlaybackEnabled implements ui.Backend.
func (d *Daemon) AgentPlaybackEnabled() bool {
	cfg := d.config()
	return cfg != nil && cfg.Agent.Playback.Enabled
}

// AgentIncludeAdult implements ui.Backend. Read from the live config so a
// reload switches visibility without a restart.
func (d *Daemon) AgentIncludeAdult() bool {
	cfg := d.config()
	return cfg != nil && cfg.Agent.IncludeAdult
}

// AgentStreamEnabled implements ui.Backend. Read from the live config so a
// reload switches stream links without a restart.
func (d *Daemon) AgentStreamEnabled() bool {
	cfg := d.config()
	return cfg != nil && cfg.Agent.Stream.Enabled
}

// AgentStreamConfig implements ui.Backend.
func (d *Daemon) AgentStreamConfig() config.AgentStreamConfig {
	cfg := d.config()
	if cfg == nil {
		return config.AgentStreamConfig{}
	}
	return cfg.Agent.Stream
}

// LocalNowPlaying implements ui.Backend.
func (d *Daemon) LocalNowPlaying() *playback.NowPlaying {
	if np := d.builtinNowPlaying(); np != nil {
		return np
	}
	if a := d.curApp.Load(); a != nil {
		return a.LocalNowPlaying()
	}
	return nil
}

// AgentSkillsEnabled implements ui.Backend.
func (d *Daemon) AgentSkillsEnabled() bool {
	cfg := d.config()
	return cfg != nil && cfg.Agent.Skills.Enabled
}

// AgentSkills implements ui.Backend.
func (d *Daemon) AgentSkills() []agentskills.Status {
	return agentskills.List(agentskills.Home())
}

// InstallAgentSkill implements ui.Backend.
func (d *Daemon) InstallAgentSkill(id string) (agentskills.Status, error) {
	return agentskills.Install(agentskills.Home(), id, agentskills.Executable())
}

// TraktHistory implements ui.Backend.
func (d *Daemon) TraktHistory(ctx context.Context, page, limit int, fresh bool) ([]trakt.HistoryItem, error) {
	hist, _, err := d.agentTrakt(ctx, "h", page, limit, fresh)
	return hist, err
}

// TraktRatings implements ui.Backend.
func (d *Daemon) TraktRatings(ctx context.Context, page, limit int, fresh bool) ([]trakt.RatingItem, error) {
	_, rates, err := d.agentTrakt(ctx, "r", page, limit, fresh)
	return rates, err
}

func (d *Daemon) agentTrakt(ctx context.Context, kind string, page, limit int, fresh bool) ([]trakt.HistoryItem, []trakt.RatingItem, error) {
	st := d.local.Load()
	if st == nil {
		return nil, nil, i18n.Errorf(i18n.KeyLibraryLocalDisabled)
	}
	c := d.traktClient(st)
	if c == nil || !c.Connected() {
		return nil, nil, trakt.ErrNotConnected
	}
	key := fmt.Sprintf("%s:%d:%d", kind, page, limit)
	if fresh {
		return d.loadAgentTrakt(ctx, c, kind, page, limit)
	}
	return d.agentTraktCache.fetch(key, func() ([]trakt.HistoryItem, []trakt.RatingItem, error) {
		return d.loadAgentTrakt(ctx, c, kind, page, limit)
	})
}

func (d *Daemon) loadAgentTrakt(ctx context.Context, c *trakt.Client, kind string, page, limit int) ([]trakt.HistoryItem, []trakt.RatingItem, error) {
	if kind == "h" {
		hist, err := c.History(ctx, page, limit)
		return hist, nil, err
	}
	rates, err := c.Ratings(ctx, page, limit)
	return nil, rates, err
}
