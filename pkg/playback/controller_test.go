package playback

import (
	"context"
	"errors"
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

// --- mock server ---

type mockServer struct {
	mu       sync.Mutex
	starts   []string // item ids reported started
	stops    []string
	progress int
}

func (m *mockServer) Authenticate(context.Context) error { return nil }
func (m *mockServer) AnnounceCapabilities(context.Context, mediaserver.Capabilities) error {
	return nil
}
func (m *mockServer) ResolveItem(_ context.Context, id string) (*mediaserver.MediaItem, error) {
	return &mediaserver.MediaItem{
		ID:            id,
		PlaySessionID: "ps-" + id,
		Sources:       []mediaserver.MediaSource{{ID: "src-" + id, Path: "/mnt/disk1/" + id + ".mkv", Name: id}},
	}, nil
}
func (m *mockServer) StreamURL(*mediaserver.MediaItem, *mediaserver.MediaSource) string {
	return "http://s/stream"
}
func (m *mockServer) SubtitleURL(*mediaserver.MediaItem, *mediaserver.MediaSource, *mediaserver.MediaStream) string {
	return ""
}
func (m *mockServer) ReportStart(_ context.Context, s mediaserver.PlaybackState) error {
	m.mu.Lock()
	m.starts = append(m.starts, s.ItemID)
	m.mu.Unlock()
	return nil
}
func (m *mockServer) ReportProgress(context.Context, mediaserver.PlaybackState) error {
	m.mu.Lock()
	m.progress++
	m.mu.Unlock()
	return nil
}
func (m *mockServer) ReportStopped(_ context.Context, s mediaserver.PlaybackState) error {
	m.mu.Lock()
	m.stops = append(m.stops, s.ItemID)
	m.mu.Unlock()
	return nil
}

func (m *mockServer) startedItems() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]string(nil), m.starts...)
}

// --- fake player: finishes immediately at a controllable final position ---

type fakePlayer struct {
	finalPos float64
	durSec   float64
	started  chan player.PlayRequest
}

func (f *fakePlayer) Name() string { return "fake" }
func (f *fakePlayer) Start(_ context.Context, req player.PlayRequest) (player.Handle, error) {
	if f.started != nil {
		f.started <- req
	}
	h := &fakeHandle{finalPos: f.finalPos, durSec: f.durSec, done: make(chan struct{})}
	close(h.done) // exits immediately
	return h, nil
}

type fakeHandle struct {
	finalPos float64
	durSec   float64
	done     chan struct{}
}

func (h *fakeHandle) Progress() (float64, float64, bool) { return h.finalPos, h.durSec, true }
func (h *fakeHandle) Paused() (bool, bool)               { return false, false }
func (h *fakeHandle) Control(player.Control) error       { return nil }
func (h *fakeHandle) Wait() (float64, error)             { <-h.done; return h.finalPos, nil }

// selector wraps a single player.
type oneSelector struct{ p player.Player }

func (o oneSelector) Select(string) (player.Player, bool) { return o.p, true }

func newTestController(srv mediaserver.Server, pl player.Player) *Controller {
	return New(Options{
		Server:        srv,
		Resolver:      resolver.New(),
		Players:       oneSelector{pl},
		ResolverCfg:   resolver.Config{PathMaps: []resolver.PathMap{{Src: "/mnt/disk1", Dst: "/local"}}},
		ProgressEvery: 10 * time.Millisecond,
		// Discard output: the first real log write lazy-loads the timezone on
		// non-English Windows and used to make timing assertions flaky.
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
}

// TestAutoNextOnNaturalFinish: an item that ends past the threshold advances.
func TestAutoNextOnNaturalFinish(t *testing.T) {
	t.Parallel()
	srv := &mockServer{}
	fp := &fakePlayer{finalPos: 95, durSec: 100, started: make(chan player.PlayRequest, 4)}
	c := newTestController(srv, fp)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c.dispatch(ctx, remote.Command{Type: remote.CmdPlay, Play: &remote.PlayRequest{
		ItemIDs: []string{"a", "b"}, Command: remote.PlayNow,
	}})

	// both a and b should start (a finishes >90% -> auto-next b)
	waitForStarts(t, srv, 2)
	got := srv.startedItems()
	if len(got) != 2 || got[0] != "a" || got[1] != "b" {
		t.Fatalf("started = %v, want [a b]", got)
	}
}

// TestNoAutoNextWhenStoppedEarly: ending before threshold does not advance.
func TestNoAutoNextWhenStoppedEarly(t *testing.T) {
	t.Parallel()
	srv := &mockServer{}
	fp := &fakePlayer{finalPos: 10, durSec: 100}
	c := newTestController(srv, fp)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c.dispatch(ctx, remote.Command{Type: remote.CmdPlay, Play: &remote.PlayRequest{
		ItemIDs: []string{"a", "b"}, Command: remote.PlayNow,
	}})

	// Poll until the session ends instead of sleeping a fixed 200ms: under a
	// loaded test run the start can take longer than that (T1).
	deadline := time.Now().Add(10 * time.Second)
	for c.Active() && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if got := srv.startedItems(); len(got) != 1 || got[0] != "a" {
		t.Fatalf("started = %v, want only [a]", got)
	}
}

// TestResumePositionOnFirstItem: StartPositionTicks maps to StartSec on item 0.
func TestResumePositionOnFirstItem(t *testing.T) {
	t.Parallel()
	srv := &mockServer{}
	fp := &fakePlayer{finalPos: 10, durSec: 100, started: make(chan player.PlayRequest, 2)}
	c := newTestController(srv, fp)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c.dispatch(ctx, remote.Command{Type: remote.CmdPlay, Play: &remote.PlayRequest{
		ItemIDs: []string{"a"}, Command: remote.PlayNow, StartPositionTick: 600 * ticksPerSec,
	}})

	select {
	case req := <-fp.started:
		if req.StartSec != 600 {
			t.Fatalf("StartSec = %v, want 600", req.StartSec)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("player never started")
	}
}

// fakeOpenlist returns a fixed raw URL or an error.
type fakeOpenlist struct {
	url string
	err error
}

func (f fakeOpenlist) RawURL(context.Context, string) (string, error) { return f.url, f.err }

// openlistServer maps every source path so the resolver routes to openlist.
type openlistServer struct{ mockServer }

func (m *openlistServer) ResolveItem(_ context.Context, id string) (*mediaserver.MediaItem, error) {
	return &mediaserver.MediaItem{
		ID:            id,
		PlaySessionID: "ps-" + id,
		Sources:       []mediaserver.MediaSource{{ID: "src", Path: "/volume1/video/123Pan/" + id + ".mp4", Name: id}},
	}, nil
}

func newOpenlistController(srv mediaserver.Server, ol OpenlistResolver, cap chan player.PlayRequest) *Controller {
	return New(Options{
		Server:   srv,
		Resolver: resolver.New(),
		Players:  oneSelector{&fakePlayer{finalPos: 10, durSec: 100, started: cap}},
		Openlist: ol,
		ResolverCfg: resolver.Config{
			OpenlistEnabled:  true,
			OpenlistPathMaps: []resolver.PathMap{{Src: "/volume1/video", Dst: ""}},
		},
		ProgressEvery: 10 * time.Millisecond,
	})
}

func TestOpenlistResolvesToRawURL(t *testing.T) {
	t.Parallel()
	cap := make(chan player.PlayRequest, 2)
	c := newOpenlistController(&openlistServer{}, fakeOpenlist{url: "https://cloud/raw.mp4"}, cap)
	c.dispatch(context.Background(), remote.Command{Type: remote.CmdPlay, Play: &remote.PlayRequest{
		ItemIDs: []string{"a"}, Command: remote.PlayNow,
	}})
	select {
	case req := <-cap:
		if req.MediaPath != "https://cloud/raw.mp4" {
			t.Fatalf("MediaPath = %q, want raw url", req.MediaPath)
		}
		if req.MountDisk {
			t.Error("openlist play should not be MountDisk")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("player never started")
	}
}

func TestOpenlistFallsBackToHTTPStream(t *testing.T) {
	t.Parallel()
	cap := make(chan player.PlayRequest, 2)
	// openlist errors -> session falls back to server StreamURL.
	c := newOpenlistController(&openlistServer{}, fakeOpenlist{err: context.DeadlineExceeded}, cap)
	c.dispatch(context.Background(), remote.Command{Type: remote.CmdPlay, Play: &remote.PlayRequest{
		ItemIDs: []string{"a"}, Command: remote.PlayNow,
	}})
	select {
	case req := <-cap:
		if req.MediaPath != "http://s/stream" {
			t.Fatalf("MediaPath = %q, want http stream fallback", req.MediaPath)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("player never started")
	}
}

func waitForStarts(t *testing.T, srv *mockServer, n int) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if len(srv.startedItems()) >= n {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("expected %d starts, got %v", n, srv.startedItems())
}

// TestActiveClearsWhenQueueEnds: Active is true while playing and false once
// the queue finishes on its own (the daemon defers config reloads on it).
func TestActiveClearsWhenQueueEnds(t *testing.T) {
	t.Parallel()
	srv := &mockServer{}
	fp := &fakePlayer{finalPos: 10, durSec: 100}
	c := newTestController(srv, fp)
	if c.Active() {
		t.Fatal("new controller should be idle")
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c.dispatch(ctx, remote.Command{Type: remote.CmdPlay, Play: &remote.PlayRequest{
		ItemIDs: []string{"a"}, Command: remote.PlayNow,
	}})
	if !c.Active() {
		t.Fatal("controller should be active right after a play command")
	}
	deadline := time.Now().Add(2 * time.Second)
	for c.Active() {
		if time.Now().After(deadline) {
			t.Fatal("controller still active after the queue ended")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// controlPlayer records every player.Control so seek commands can be asserted.
type controlPlayer struct {
	started  chan struct{}
	controls chan player.Control
	release  chan struct{}
}

func (p *controlPlayer) Name() string { return "control" }
func (p *controlPlayer) Start(_ context.Context, req player.PlayRequest) (player.Handle, error) {
	select {
	case p.started <- struct{}{}:
	default:
	}
	return &controlHandle{controls: p.controls, release: p.release}, nil
}

type controlHandle struct {
	controls chan player.Control
	release  chan struct{}
}

func (h *controlHandle) Progress() (float64, float64, bool) { return 10, 100, true }
func (h *controlHandle) Paused() (bool, bool)               { return false, false }
func (h *controlHandle) Control(c player.Control) error {
	if h.controls != nil {
		h.controls <- c
	}
	return nil
}
func (h *controlHandle) Wait() (float64, error) {
	if h.release != nil {
		<-h.release
	}
	return 10, nil
}

// TestPlaystateAtSeek: PlaystateAt forwards seek ticks to the active player.
// mapPlaystate converts 120s of ticks into CtrlSeekAbsolute with SeekSec=120.
func TestPlaystateAtSeek(t *testing.T) {
	t.Parallel()
	srv := &mockServer{}
	release := make(chan struct{})
	controls := make(chan player.Control, 4)
	fp := &controlPlayer{started: make(chan struct{}, 2), controls: controls, release: release}
	c := newTestController(srv, fp)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	defer close(release)
	c.dispatch(ctx, remote.Command{Type: remote.CmdPlay, Play: &remote.PlayRequest{
		ItemIDs: []string{"a"}, Command: remote.PlayNow,
	}})
	select {
	case <-fp.started:
	case <-time.After(2 * time.Second):
		t.Fatal("player never started")
	}
	// The handle is attached just after Start() returns; wait for it so the
	// seek control is not dropped for a nil handle.
	deadline := time.Now().Add(2 * time.Second)
	for c.NowPlaying() == nil || c.NowPlaying().Position == 0 {
		if time.Now().After(deadline) {
			t.Fatal("player handle never attached")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if err := c.PlaystateAt(remote.StateSeek, 120*ticksPerSec); err != nil {
		t.Fatal(err)
	}
	select {
	case ctrl := <-controls:
		if ctrl.Cmd != player.CtrlSeekAbsolute || ctrl.SeekSec != 120 {
			t.Fatalf("control = %+v, want CtrlSeekAbsolute SeekSec=120", ctrl)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no control reached the player")
	}
}

// failingPlayer refuses to start, like mpv that exits before its IPC channel
// is up.
type failingPlayer struct{ err error }

func (f failingPlayer) Name() string { return "failing" }
func (f failingPlayer) Start(context.Context, player.PlayRequest) (player.Handle, error) {
	return nil, f.err
}

// TestPlayReportsStartFailure: the caller that asked for playback learns that
// the player refused the media, instead of a session that dies a second later.
func TestPlayReportsStartFailure(t *testing.T) {
	t.Parallel()
	want := errors.New("connect mpv ipc: mpv exited before its IPC server came up")
	srv := &mockServer{}
	c := newTestController(srv, failingPlayer{err: want})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go c.Consume(ctx, nil)
	waitUntil(t, func() bool {
		c.mu.Lock()
		defer c.mu.Unlock()
		return c.ctx != nil
	}, "controller never adopted the consume context")

	err := c.Play(&remote.PlayRequest{ItemIDs: []string{"a"}, Command: remote.PlayNow})
	if !errors.Is(err, want) {
		t.Fatalf("Play err = %v, want %v", err, want)
	}
	if len(srv.startedItems()) != 0 {
		t.Fatalf("a refused start must not report anything started: %v", srv.startedItems())
	}
}

// waitUntil polls cond until it holds or the deadline passes.
func waitUntil(t *testing.T, cond func() bool, msg string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal(msg)
}

func TestOnlyRemotePlayUsesCastSelectorAndOutcome(t *testing.T) {
	local := &fakePlayer{started: make(chan player.PlayRequest, 2)}
	cast := &fakePlayer{started: make(chan player.PlayRequest, 2)}
	c := newTestController(&mockServer{}, local)
	c.ctx = context.Background()
	var calls int
	results := make(chan string, 2)
	c.opts.BeginCast = func(id uint64) (PlayerSelector, func(string, string)) {
		calls++
		if id != 4 {
			t.Fatalf("id=%d", id)
		}
		return oneSelector{cast}, func(name, code string) { results <- name + code }
	}
	req := &remote.PlayRequest{ItemIDs: []string{"movie"}, Command: remote.PlayNow}
	if err := c.Play(req); err != nil {
		t.Fatal(err)
	}
	if len(local.started) != 1 || calls != 0 {
		t.Fatal("in-app Play counted as cast")
	}
	c.dispatch(context.Background(), remote.Command{ConnectionID: 4, Type: remote.CmdPlay, Play: req})
	select {
	case r := <-results:
		if r != "fake" || len(cast.started) != 1 || calls != 1 {
			t.Fatalf("unexpected cast: %s", r)
		}
	case <-time.After(time.Second):
		t.Fatal("missing remote result")
	}
}
