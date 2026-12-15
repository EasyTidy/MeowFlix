package playback

import (
	"context"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/EasyTidy/MeowFlix/pkg/mediaserver"
	"github.com/EasyTidy/MeowFlix/pkg/player"
	"github.com/EasyTidy/MeowFlix/pkg/remote"
	"github.com/EasyTidy/MeowFlix/pkg/resolver"
	"github.com/EasyTidy/MeowFlix/pkg/skip"
)

func fp(v float64) *float64 { return &v }

// scriptedPlayer hands out a handle whose position the test controls.
type scriptedPlayer struct {
	mu     sync.Mutex
	handle *scriptedHandle
	hook   func(*scriptedHandle) // runs before the handle is returned
}

func (p *scriptedPlayer) Name() string { return "scripted" }
func (p *scriptedPlayer) Start(_ context.Context, _ player.PlayRequest) (player.Handle, error) {
	h := &scriptedHandle{dur: 1000, done: make(chan struct{})}
	p.mu.Lock()
	p.handle = h
	hook := p.hook
	p.mu.Unlock()
	if hook != nil {
		hook(h)
	}
	return h, nil
}
func (p *scriptedPlayer) last() *scriptedHandle {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.handle
}

type scriptedHandle struct {
	mu       sync.Mutex
	pos, dur float64
	controls []player.Control
	done     chan struct{}
}

func (h *scriptedHandle) Progress() (float64, float64, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.pos, h.dur, true
}
func (h *scriptedHandle) Paused() (bool, bool) { return false, false }
func (h *scriptedHandle) Control(c player.Control) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.controls = append(h.controls, c)
	if c.Cmd == player.CtrlSeekAbsolute {
		h.pos = c.SeekSec
	}
	return nil
}
func (h *scriptedHandle) Wait() (float64, error) {
	<-h.done
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.pos, nil
}
func (h *scriptedHandle) setPos(pos float64) {
	h.mu.Lock()
	h.pos = pos
	h.mu.Unlock()
}
func (h *scriptedHandle) hasControl(want player.Control) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, c := range h.controls {
		if c.Cmd == want.Cmd && (want.Cmd != player.CtrlSeekAbsolute || c.SeekSec == want.SeekSec) {
			return true
		}
	}
	return false
}
func (h *scriptedHandle) controlCount() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.controls)
}
func (h *scriptedHandle) stop() { close(h.done) }

// skipServer overrides ResolveItem to return a prepared MediaItem.
type skipServer struct {
	*mockServer
	item *mediaserver.MediaItem
}

func (s *skipServer) ResolveItem(_ context.Context, id string) (*mediaserver.MediaItem, error) {
	it := *s.item
	it.ID = id
	if len(it.Sources) == 0 {
		it.Sources = []mediaserver.MediaSource{{ID: "src-" + id, Path: "/mnt/disk1/" + id + ".mkv", Name: id}}
	}
	return &it, nil
}

type fakeSkipResolver struct {
	mu      sync.Mutex
	markers skip.Markers
	targets []skip.Target
}

func (f *fakeSkipResolver) Resolve(_ context.Context, t skip.Target) (skip.Markers, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.targets = append(f.targets, t)
	return f.markers, nil
}

func newSkipController(srv mediaserver.Server, pl player.Player, res SkipResolver, autoIntro, autoOutro bool) *Controller {
	return New(Options{
		Server:        srv,
		Resolver:      resolver.New(),
		Players:       oneSelector{pl},
		ResolverCfg:   resolver.Config{PathMaps: []resolver.PathMap{{Src: "/mnt/disk1", Dst: "/local"}}},
		ProgressEvery: 10 * time.Millisecond,
		Logger:        slog.New(slog.NewTextHandler(io.Discard, nil)),
		SkipResolver:  res,
		SkipAutoIntro: autoIntro,
		SkipAutoOutro: autoOutro,
	})
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("condition not met before timeout")
}

func startSkipPlayback(t *testing.T, c *Controller, pl *scriptedPlayer) *scriptedHandle {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(func() {
		cancel()
		h := pl.last()
		if h != nil {
			select {
			case <-h.done:
			default:
				close(h.done)
			}
		}
	})
	c.dispatch(ctx, remote.Command{Type: remote.CmdPlay, Play: &remote.PlayRequest{
		ItemIDs: []string{"x"}, Command: remote.PlayNow,
	}})
	waitFor(t, func() bool {
		np := c.NowPlaying()
		return pl.last() != nil && np != nil && np.Player == pl.Name()
	})
	return pl.last()
}

func TestControllerAutoSkipsIntro(t *testing.T) {
	pl := &scriptedPlayer{hook: func(h *scriptedHandle) { h.setPos(20) }}
	res := &fakeSkipResolver{markers: skip.Markers{IntroStart: fp(10), IntroEnd: fp(60)}}
	srv := &skipServer{mockServer: &mockServer{}, item: &mediaserver.MediaItem{Type: "Movie", RunTimeTicks: 1000 * 10_000_000, ProviderIDs: map[string]string{"tmdb": "27205"}}}
	c := newSkipController(srv, pl, res, true, true)
	h := startSkipPlayback(t, c, pl)
	waitFor(t, func() bool { return h.hasControl(player.Control{Cmd: player.CtrlSeekAbsolute, SeekSec: 60}) })
}

func TestControllerAutoSkipsOutro(t *testing.T) {
	pl := &scriptedPlayer{hook: func(h *scriptedHandle) { h.setPos(905) }}
	res := &fakeSkipResolver{markers: skip.Markers{OutroStart: fp(900), OutroEnd: fp(960)}}
	srv := &skipServer{mockServer: &mockServer{}, item: &mediaserver.MediaItem{Type: "Movie", RunTimeTicks: 1000 * 10_000_000, ProviderIDs: map[string]string{"tmdb": "27205"}}}
	c := newSkipController(srv, pl, res, true, true)
	h := startSkipPlayback(t, c, pl)
	waitFor(t, func() bool { return h.hasControl(player.Control{Cmd: player.CtrlSeekAbsolute, SeekSec: 999.5}) })
}

func TestControllerManualSkip(t *testing.T) {
	pl := &scriptedPlayer{hook: func(h *scriptedHandle) { h.setPos(500) }}
	res := &fakeSkipResolver{markers: skip.Markers{IntroStart: fp(10), IntroEnd: fp(60)}}
	srv := &skipServer{mockServer: &mockServer{}, item: &mediaserver.MediaItem{Type: "Movie", RunTimeTicks: 1000 * 10_000_000, ProviderIDs: map[string]string{"tmdb": "27205"}}}
	c := newSkipController(srv, pl, res, false, false)
	h := startSkipPlayback(t, c, pl)
	if err := c.Skip(skip.KindIntro); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return h.hasControl(player.Control{Cmd: player.CtrlSeekAbsolute, SeekSec: 60}) })
}

func TestControllerSkipWithoutMarkersErrors(t *testing.T) {
	pl := &scriptedPlayer{hook: func(h *scriptedHandle) { h.setPos(500) }}
	res := &fakeSkipResolver{markers: skip.Markers{}}
	srv := &skipServer{mockServer: &mockServer{}, item: &mediaserver.MediaItem{Type: "Movie", ProviderIDs: map[string]string{"tmdb": "27205"}}}
	c := newSkipController(srv, pl, res, true, true)
	startSkipPlayback(t, c, pl)
	if err := c.Skip(skip.KindIntro); err == nil {
		t.Fatal("manual skip without markers should fail")
	}
}

func TestControllerSkipMarkerFieldsInNowPlaying(t *testing.T) {
	pl := &scriptedPlayer{hook: func(h *scriptedHandle) { h.setPos(20) }}
	res := &fakeSkipResolver{markers: skip.Markers{IntroStart: fp(10), IntroEnd: fp(60)}}
	srv := &skipServer{mockServer: &mockServer{}, item: &mediaserver.MediaItem{
		Type: "Episode", SeasonNumber: 1, EpisodeNumber: 2, RunTimeTicks: 1000 * 10_000_000,
		ProviderIDs: map[string]string{"tmdb": "1396", "imdb": "tt0903747"},
	}}
	c := newSkipController(srv, pl, res, true, true)
	startSkipPlayback(t, c, pl)
	// The first tick seeks out of the intro, so Active becomes empty; check
	// the status before the seek by reading right after the resolver ran.
	waitFor(t, func() bool {
		np := c.NowPlaying()
		return np != nil && np.Skip != nil && np.Skip.IntroStart != nil
	})
	np := c.NowPlaying()
	if *np.Skip.IntroStart != 10 || np.Skip.IntroEnd == nil || *np.Skip.IntroEnd != 60 {
		t.Fatalf("skip status = %+v", np.Skip)
	}
	res.mu.Lock()
	tgt := res.targets[0]
	res.mu.Unlock()
	if tgt.Key != "tmdb:1396:s1e2" || tgt.TMDBID != 1396 || tgt.Season != 1 || tgt.Episode != 2 || tgt.ImdbID != "tt0903747" {
		t.Fatalf("target = %+v", tgt)
	}
}

func TestControllerActiveReportsIntro(t *testing.T) {
	pl := &scriptedPlayer{hook: func(h *scriptedHandle) { h.setPos(20) }}
	res := &fakeSkipResolver{markers: skip.Markers{IntroStart: fp(10), IntroEnd: fp(60)}}
	srv := &skipServer{mockServer: &mockServer{}, item: &mediaserver.MediaItem{Type: "Movie", ProviderIDs: map[string]string{"tmdb": "27205"}}}
	c := newSkipController(srv, pl, res, false, false) // no auto skip: stays in intro
	startSkipPlayback(t, c, pl)
	waitFor(t, func() bool {
		np := c.NowPlaying()
		return np != nil && np.Skip != nil && np.Skip.Active == skip.KindIntro
	})
}

func TestControllerNoResolverNoSkip(t *testing.T) {
	pl := &scriptedPlayer{hook: func(h *scriptedHandle) { h.setPos(20) }}
	srv := &skipServer{mockServer: &mockServer{}, item: &mediaserver.MediaItem{Type: "Movie", ProviderIDs: map[string]string{"tmdb": "27205"}}}
	c := newSkipController(srv, pl, nil, true, true)
	h := startSkipPlayback(t, c, pl)
	time.Sleep(60 * time.Millisecond)
	if np := c.NowPlaying(); np != nil && np.Skip != nil {
		t.Fatalf("skip status without resolver: %+v", np.Skip)
	}
	if h.controlCount() != 0 {
		t.Fatalf("controls without resolver: %d", h.controlCount())
	}
}
