package app

import (
	"context"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/EasyTidy/MeowFlix/internal/config"
	"github.com/EasyTidy/MeowFlix/pkg/player"
	"github.com/EasyTidy/MeowFlix/pkg/skip"
)

func sfp(v float64) *float64 { return &v }

type fakeLocalPlayer struct {
	hook func(*fakeLocalHandle)
	mu   sync.Mutex
	h    *fakeLocalHandle
}

func (p *fakeLocalPlayer) Name() string { return "fakelocal" }
func (p *fakeLocalPlayer) Start(_ context.Context, _ player.PlayRequest) (player.Handle, error) {
	h := &fakeLocalHandle{dur: 1000, done: make(chan struct{})}
	p.mu.Lock()
	p.h = h
	hook := p.hook
	p.mu.Unlock()
	if hook != nil {
		hook(h)
	}
	return h, nil
}
func (p *fakeLocalPlayer) handle() *fakeLocalHandle {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.h
}

type fakeLocalHandle struct {
	mu       sync.Mutex
	pos, dur float64
	controls []player.Control
	done     chan struct{}
}

func (h *fakeLocalHandle) Progress() (float64, float64, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.pos, h.dur, true
}
func (h *fakeLocalHandle) Paused() (bool, bool) { return false, false }
func (h *fakeLocalHandle) Control(c player.Control) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.controls = append(h.controls, c)
	if c.Cmd == player.CtrlSeekAbsolute {
		h.pos = c.SeekSec
	}
	return nil
}
func (h *fakeLocalHandle) Wait() (float64, error) {
	<-h.done
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.pos, nil
}
func (h *fakeLocalHandle) setPos(pos float64) {
	h.mu.Lock()
	h.pos = pos
	h.mu.Unlock()
}
func (h *fakeLocalHandle) hasSeek(sec float64) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, c := range h.controls {
		if c.Cmd == player.CtrlSeekAbsolute && c.SeekSec == sec {
			return true
		}
	}
	return false
}

func newPlayLocalTestApp(t *testing.T, fp *fakeLocalPlayer) *App {
	t.Helper()
	a := New(config.Default(), slog.New(slog.NewTextHandler(io.Discard, nil)), t.TempDir())
	a.players.Store(player.NewRegistry([]player.Player{fp}, fp.Name(), nil))
	a.localPoll = 10 * time.Millisecond
	t.Cleanup(func() {
		a.StopLocal()
		if h := fp.handle(); h != nil {
			select {
			case <-h.done:
			default:
				close(h.done)
			}
		}
	})
	return a
}

func appWaitFor(t *testing.T, cond func() bool) {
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

func TestPlayLocalAutoSkipsIntro(t *testing.T) {
	fp := &fakeLocalPlayer{hook: func(h *fakeLocalHandle) { h.setPos(20) }}
	a := newPlayLocalTestApp(t, fp)
	tr := skip.NewTracker(skip.Markers{IntroStart: sfp(10), IntroEnd: sfp(60)}, true, true)
	err := a.PlayLocalWithOptions("1", []string{"/x.mkv"}, "Movie", 0, 0, PlayOptions{Tracker: tr},
		func(float64, float64) {}, func(float64, float64) {})
	if err != nil {
		t.Fatal(err)
	}
	appWaitFor(t, func() bool { return fp.handle() != nil && fp.handle().hasSeek(60) })
}

func TestLocalSkipManual(t *testing.T) {
	fp := &fakeLocalPlayer{hook: func(h *fakeLocalHandle) { h.setPos(500) }}
	a := newPlayLocalTestApp(t, fp)
	tr := skip.NewTracker(skip.Markers{IntroStart: sfp(10), IntroEnd: sfp(60)}, false, false)
	if err := a.PlayLocalWithOptions("1", []string{"/x.mkv"}, "Movie", 0, 0, PlayOptions{Tracker: tr},
		func(float64, float64) {}, func(float64, float64) {}); err != nil {
		t.Fatal(err)
	}
	appWaitFor(t, func() bool { return a.LocalNowPlaying() != nil })
	if err := a.LocalSkip(skip.KindIntro); err != nil {
		t.Fatal(err)
	}
	appWaitFor(t, func() bool { return fp.handle().hasSeek(60) })
	// No outro marker: manual outro fails cleanly.
	if err := a.LocalSkip(skip.KindOutro); err == nil {
		t.Fatal("manual outro without marker should fail")
	}
}

func TestLocalNowPlayingSkipStatus(t *testing.T) {
	fp := &fakeLocalPlayer{hook: func(h *fakeLocalHandle) { h.setPos(20) }}
	a := newPlayLocalTestApp(t, fp)
	tr := skip.NewTracker(skip.Markers{IntroStart: sfp(10), IntroEnd: sfp(60)}, false, false)
	if err := a.PlayLocalWithOptions("1", []string{"/x.mkv"}, "Movie", 0, 0, PlayOptions{Tracker: tr},
		func(float64, float64) {}, func(float64, float64) {}); err != nil {
		t.Fatal(err)
	}
	appWaitFor(t, func() bool {
		np := a.LocalNowPlaying()
		return np != nil && np.Skip != nil && np.Skip.Active == skip.KindIntro
	})
	np := a.LocalNowPlaying()
	if np.Skip.IntroStart == nil || *np.Skip.IntroStart != 10 {
		t.Fatalf("skip status = %+v", np.Skip)
	}
}
