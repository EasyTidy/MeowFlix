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
)

type slowHandle struct {
	pos, dur float64
	release  chan struct{}
}

func (h *slowHandle) Progress() (float64, float64, bool) { return h.pos, h.dur, true }
func (h *slowHandle) Paused() (bool, bool)               { return false, true }
func (h *slowHandle) Control(player.Control) error       { return nil }
func (h *slowHandle) Wait() (float64, error)             { <-h.release; return h.pos, nil }

type slowPlayer struct{ h *slowHandle }

func (p slowPlayer) Name() string { return "slow" }
func (p slowPlayer) Start(context.Context, player.PlayRequest) (player.Handle, error) {
	return p.h, nil
}

func newObserverController(obs PlaybackObserver, srv mediaserver.Server, p player.Player) *Controller {
	return New(Options{
		Server:        srv,
		Resolver:      resolver.New(),
		Players:       oneSelector{p},
		ResolverCfg:   resolver.Config{PathMaps: []resolver.PathMap{{Src: "/mnt/disk1", Dst: "/local"}}},
		ProgressEvery: 5 * time.Millisecond,
		Observer:      obs,
		Logger:        slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
}

func waitEvents(t *testing.T, ch <-chan PlaybackEvent, n int) []PlaybackEvent {
	t.Helper()
	var out []PlaybackEvent
	deadline := time.After(3 * time.Second)
	for len(out) < n {
		select {
		case ev := <-ch:
			out = append(out, ev)
		case <-deadline:
			t.Fatalf("timed out waiting for %d events, got %+v", n, out)
		}
	}
	return out
}

func TestObservePlaybackEvents(t *testing.T) {
	t.Parallel()
	srv := &mockServer{}
	h := &slowHandle{pos: 40, dur: 100, release: make(chan struct{})}
	events := make(chan PlaybackEvent, 32)
	c := newObserverController(PlaybackObserverFunc(func(e PlaybackEvent) { events <- e }), srv, slowPlayer{h: h})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c.dispatch(ctx, remote.Command{Type: remote.CmdPlay, Play: &remote.PlayRequest{ItemIDs: []string{"a"}, Command: remote.PlayNow}})

	got := waitEvents(t, events, 2)
	if got[0].Phase != PlaybackStart || got[1].Phase != PlaybackProgress {
		t.Fatalf("first events = %+v", got)
	}
	if got[0].Item == nil || got[0].Item.ID != "a" || got[1].Position != 40 || got[1].Duration != 100 {
		t.Fatalf("event payload = %+v", got)
	}
	close(h.release)
	var stopped *PlaybackEvent
	for stopped == nil {
		ev := waitEvents(t, events, 1)[0]
		if ev.Phase == PlaybackStopped {
			stopped = &ev
		}
	}
	if stopped.Position != 40 || stopped.Duration != 100 {
		t.Fatalf("stopped = %+v", *stopped)
	}
}

type panickingObserver struct{}

func (panickingObserver) ObservePlayback(PlaybackEvent) { panic("boom") }

func TestObserverPanicDoesNotBreakPlayback(t *testing.T) {
	t.Parallel()
	srv := &mockServer{}
	fp := &fakePlayer{finalPos: 50, durSec: 100}
	c := newObserverController(panickingObserver{}, srv, fp)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c.dispatch(ctx, remote.Command{Type: remote.CmdPlay, Play: &remote.PlayRequest{ItemIDs: []string{"a"}, Command: remote.PlayNow}})
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		srv.mu.Lock()
		stops := len(srv.stops)
		starts := len(srv.starts)
		srv.mu.Unlock()
		if starts > 0 && stops > 0 {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("media-server reports did not complete with panicking observer")
}

func TestNilObserverKeepsExistingReports(t *testing.T) {
	t.Parallel()
	srv := &mockServer{}
	fp := &fakePlayer{finalPos: 50, durSec: 100}
	c := newObserverController(nil, srv, fp)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c.dispatch(ctx, remote.Command{Type: remote.CmdPlay, Play: &remote.PlayRequest{ItemIDs: []string{"a"}, Command: remote.PlayNow}})
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		srv.mu.Lock()
		stops := len(srv.stops)
		srv.mu.Unlock()
		if stops > 0 {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("stop report missing with nil observer")
}

var _ sync.Mutex // keep sync import if helpers change
