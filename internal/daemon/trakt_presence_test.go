package daemon

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/EasyTidy/MeowFlix/internal/traktsync"
	"github.com/EasyTidy/MeowFlix/pkg/scrape"
)

func presenceWatch(t *testing.T, st *scrape.Store, itemID int64) scrape.WatchInfo {
	t.Helper()
	m, err := st.ProgressBatch([]int64{itemID})
	if err != nil {
		t.Fatal(err)
	}
	return m[itemID]
}

type presenceRequest struct {
	method string
	path   string
	body   map[string]any
}

type presenceServer struct {
	t        *testing.T
	mu       sync.Mutex
	requests []presenceRequest
	ch       chan presenceRequest
	conflict bool
}

func newPresenceServer(t *testing.T) (*presenceServer, *httptest.Server) {
	t.Helper()
	ps := &presenceServer{t: t, ch: make(chan presenceRequest, 16)}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		req := presenceRequest{method: r.Method, path: r.URL.Path, body: body}
		ps.mu.Lock()
		ps.requests = append(ps.requests, req)
		conflict := ps.conflict
		ps.mu.Unlock()
		select {
		case ps.ch <- req:
		default:
		}
		if r.Method == http.MethodDelete && r.URL.Path == "/checkin" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if r.Method == http.MethodPost && r.URL.Path == "/checkin" {
			if conflict {
				w.WriteHeader(http.StatusConflict)
				_, _ = w.Write([]byte(`{"expires_at":"2026-12-19T12:00:00Z"}`))
				return
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id":123}`))
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)
	return ps, srv
}

func (ps *presenceServer) count() int {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	return len(ps.requests)
}

func newPresenceTestDaemon(t *testing.T) (*Daemon, *scrape.Store, map[string]*scrape.Item, *presenceServer) {
	t.Helper()
	d, st := newSyncTestDaemon(t)
	byKey := seedSyncTestItems(t, st)
	if err := st.SetSettings(map[string]string{
		keyTraktClientID: "cid",
		keyTraktAccess:   "at",
		keyTraktExpires:  strconv.FormatInt(time.Now().Add(time.Hour).Unix(), 10),
	}); err != nil {
		t.Fatal(err)
	}
	ps, srv := newPresenceServer(t)
	d.traktAPIBase = srv.URL
	return d, st, byKey, ps
}

func waitPresenceRequest(t *testing.T, ch <-chan presenceRequest, method, path string) presenceRequest {
	t.Helper()
	deadline := time.After(3 * time.Second)
	for {
		select {
		case req := <-ch:
			if req.method == method && req.path == path {
				return req
			}
		case <-deadline:
			t.Fatalf("timed out waiting for %s %s", method, path)
			return presenceRequest{}
		}
	}
}

func waitPresenceEcho(t *testing.T, d *Daemon, entity string, want bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if d.hasTraktPlaybackEcho(entity) == want {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("playback echo for %s = %v, want %v", entity, d.hasTraktPlaybackEcho(entity), want)
}

func waitPresenceDone(t *testing.T, p *traktPresence) {
	t.Helper()
	select {
	case <-p.done:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for presence cleanup")
	}
}

func TestTraktPresenceCheckinAndCancel(t *testing.T) {
	d, st, byKey, ps := newPresenceTestDaemon(t)
	movie := byKey["m:movie"]
	p := d.startTraktPresence(st, movie)
	if p == nil {
		t.Fatal("presence not started for a matched movie")
	}
	d.setPresence(p)
	// Starting playback does not write local state or outbox rows.
	if out := syncOutbox(t, st); len(out) != 0 {
		t.Fatalf("presence created outbox rows: %+v", out)
	}
	select {
	case req := <-ps.ch:
		t.Fatalf("presence checked in before first progress: %+v", req)
	case <-time.After(60 * time.Millisecond):
	}

	p.progress(5, 100)
	req := waitPresenceRequest(t, ps.ch, http.MethodPost, "/checkin")
	movieID := req.body["movie"].(map[string]any)["ids"].(map[string]any)["tmdb"]
	if movieID != float64(101) {
		t.Fatalf("movie checkin body = %v", req.body)
	}
	if _, ok := req.body["progress"]; ok {
		t.Fatalf("checkin carried progress: %v", req.body)
	}
	if out := syncOutbox(t, st); len(out) != 0 {
		t.Fatalf("presence created outbox rows: %+v", out)
	}
	if pos, _, _ := st.Progress(movie.ID); pos != 0 {
		t.Fatalf("presence wrote local progress %v", pos)
	}

	// Repeated progress ticks do not check in again.
	p.progress(20, 100)
	select {
	case extra := <-ps.ch:
		t.Fatalf("unexpected extra presence request: %+v", extra)
	case <-time.After(60 * time.Millisecond):
	}

	called := make(chan struct{})
	p.finishAndThen(func() { close(called) })
	waitPresenceRequest(t, ps.ch, http.MethodDelete, "/checkin")
	select {
	case <-called:
	case <-time.After(3 * time.Second):
		t.Fatal("finishAndThen callback did not run after cleanup")
	}
	waitPresenceDone(t, p)
	if got := ps.count(); got != 2 {
		t.Fatalf("presence requests = %d, want 2 (checkin + delete)", got)
	}
}

func TestTraktPresenceEpisodeBody(t *testing.T) {
	d, st, byKey, ps := newPresenceTestDaemon(t)
	ep := byKey["e:s:show:1:1"]
	p := d.startTraktPresence(st, ep)
	if p == nil {
		t.Fatal("presence not started for an episode")
	}
	p.progress(5, 100)
	req := waitPresenceRequest(t, ps.ch, http.MethodPost, "/checkin")
	show := req.body["show"].(map[string]any)["ids"].(map[string]any)["tmdb"]
	epBody := req.body["episode"].(map[string]any)
	if show != float64(202) || epBody["season"] != float64(1) || epBody["number"] != float64(1) {
		t.Fatalf("episode checkin body = %v", req.body)
	}
	p.finish()
	waitPresenceRequest(t, ps.ch, http.MethodDelete, "/checkin")
	waitPresenceDone(t, p)
}

func TestTraktPresenceDisabled(t *testing.T) {
	t.Run("setting off", func(t *testing.T) {
		d, st, byKey, ps := newPresenceTestDaemon(t)
		s := traktsync.DefaultSettings()
		s.RealtimeStatus = false
		if err := d.TraktSaveSyncSettings(s); err != nil {
			t.Fatal(err)
		}
		if p := d.startTraktPresence(st, byKey["m:movie"]); p != nil {
			p.finish()
			t.Fatal("presence started with realtime_status disabled")
		}
		if ps.count() != 0 {
			t.Fatalf("presence requests with setting off: %d", ps.count())
		}
	})

	t.Run("sync disabled", func(t *testing.T) {
		d, st, byKey, _ := newPresenceTestDaemon(t)
		s := traktsync.DefaultSettings()
		s.Enabled = false
		if err := d.TraktSaveSyncSettings(s); err != nil {
			t.Fatal(err)
		}
		if p := d.startTraktPresence(st, byKey["m:movie"]); p != nil {
			p.finish()
			t.Fatal("presence started with two-way sync disabled")
		}
	})

	t.Run("first sync not confirmed", func(t *testing.T) {
		d, st, byKey, _ := newPresenceTestDaemon(t)
		if err := st.SetSyncMeta(metaFirstSyncDone, "0"); err != nil {
			t.Fatal(err)
		}
		if p := d.startTraktPresence(st, byKey["m:movie"]); p != nil {
			p.finish()
			t.Fatal("presence started before first sync confirmation")
		}
	})

	t.Run("unmatched item", func(t *testing.T) {
		d, st, byKey, _ := newPresenceTestDaemon(t)
		if p := d.startTraktPresence(st, byKey["m:unmatched"]); p != nil {
			p.finish()
			t.Fatal("presence started for an unmatched item")
		}
	})
}

func TestTraktPresenceConflictLeavesOtherCheckinAlone(t *testing.T) {
	d, st, byKey, ps := newPresenceTestDaemon(t)
	ps.mu.Lock()
	ps.conflict = true
	ps.mu.Unlock()
	p := d.startTraktPresence(st, byKey["m:movie"])
	if p == nil {
		t.Fatal("presence not started")
	}
	p.progress(5, 100)
	waitPresenceRequest(t, ps.ch, http.MethodPost, "/checkin")
	p.finish()
	waitPresenceDone(t, p)
	select {
	case req := <-ps.ch:
		t.Fatalf("presence touched another active checkin: %+v", req)
	case <-time.After(80 * time.Millisecond):
	}
}

func TestSaveLocalProgressWatchedCancelsPresence(t *testing.T) {
	d, st, byKey, ps := newPresenceTestDaemon(t)
	movie := byKey["m:movie"]
	p := d.startTraktPresence(st, movie)
	if p == nil {
		t.Fatal("presence not started")
	}
	d.setPresence(p)
	p.progress(5, 100)
	waitPresenceRequest(t, ps.ch, http.MethodPost, "/checkin")
	waitPresenceEcho(t, d, "movie:101", true)

	if !d.saveLocalProgress(st, movie, 96, 100, &progressSyncState{}, false, time.Now()) {
		t.Fatal("saveLocalProgress failed")
	}
	waitPresenceRequest(t, ps.ch, http.MethodDelete, "/checkin")
	waitPresenceDone(t, p)
	requireOutbox(t, st, "movie:101", "watched", "set", 1)
	// The check-in may leave an elapsed-time playback entry on Trakt; watched
	// completion queues a clear so it cannot return as rewatch progress.
	requireOutbox(t, st, "movie:101", "progress", "clear", 0)
	if w := presenceWatch(t, st, movie.ID); !w.Watched || w.Position != 0 {
		t.Fatalf("local watched state = %+v, want watched with cleared position", w)
	}
}

func TestSaveLocalProgressRewatchCompletionClearsPendingProgress(t *testing.T) {
	d, st, byKey, _ := newPresenceTestDaemon(t)
	movie := byKey["m:movie"]
	if err := st.SetItemWatched(movie.ID, true); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertSyncItem(scrape.SyncItem{
		Entity: "movie:101", LocalItemID: movie.ID, Kind: "movie", TMDBID: 101, TraktID: 77,
		BaseWatched: true, BaseWatchedAt: 100, RemoteWatched: true, RemoteWatchedAt: 100,
	}); err != nil {
		t.Fatal(err)
	}
	state := &progressSyncState{}
	if !d.saveLocalProgress(st, movie, 30, 100, state, true, time.Now()) {
		t.Fatal("saveLocalProgress rewatch tick failed")
	}
	requireOutbox(t, st, "movie:101", "progress", "set", 30)

	if !d.saveLocalProgress(st, movie, 96, 100, state, true, time.Now()) {
		t.Fatal("saveLocalProgress rewatch completion failed")
	}
	// The pending rewatch progress is dropped and a single clear is queued;
	// watched state stays untouched and no new watched row is created.
	e := requireOutbox(t, st, "movie:101", "progress", "clear", 0)
	_ = e
	if out := syncOutbox(t, st); len(out) != 1 {
		t.Fatalf("outbox after rewatch completion = %+v, want only progress clear", out)
	}
	if w := presenceWatch(t, st, movie.ID); !w.Watched || w.Position != 0 {
		t.Fatalf("local rewatch completion state = %+v, want watched with no position", w)
	}
}

func TestRequestTraktSyncNowRunsWithoutDebounce(t *testing.T) {
	h := newSyncSchedulerHarness(t)
	s := traktsync.DefaultSettings()
	s.IntervalMinutes = 0
	mustSaveSyncSettings(t, h.d, s)
	_ = waitSyncTimer(t, h) // startup debounce; never fired
	select {
	case <-h.afterRun:
		t.Fatal("sync ran before immediate trigger")
	default:
	}
	h.d.requestTraktSyncNow()
	res := waitSyncResult(t, h)
	if res.err != nil {
		t.Fatalf("immediate sync failed: %v", res.err)
	}
	if got := h.fake.counts(); got != 1 {
		t.Fatalf("sync runs = %d, want 1", got)
	}
	if out := syncOutbox(t, h.st); len(out) != 0 {
		t.Fatalf("outbox after immediate sync = %+v", out)
	}
}

func TestTraktPresenceNotLoggedAsError(t *testing.T) {
	// A failed presence request is best-effort and must not pollute the Trakt
	// status error shown in settings.
	d, st := newSyncTestDaemon(t)
	byKey := seedSyncTestItems(t, st)
	if err := st.SetSettings(map[string]string{
		keyTraktClientID: "cid",
		keyTraktAccess:   "at",
		keyTraktExpires:  strconv.FormatInt(time.Now().Add(time.Hour).Unix(), 10),
	}); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer srv.Close()
	d.traktAPIBase = srv.URL
	p := d.startTraktPresence(st, byKey["m:movie"])
	if p == nil {
		t.Fatal("presence not started")
	}
	p.progress(5, 100)
	waitPresenceDone(t, p)
	if st := d.TraktStatus(); st.Error != "" {
		t.Fatalf("trakt status error = %q, want empty", st.Error)
	}
}

func TestTraktPresenceMarksPlaybackEchoUntilSync(t *testing.T) {
	d, st, byKey, ps := newPresenceTestDaemon(t)
	movie := byKey["m:movie"]
	if d.shouldIgnoreRemotePlayback("movie:101") {
		t.Fatal("echo suppression set before any check-in")
	}
	p := d.startTraktPresence(st, movie)
	if p == nil {
		t.Fatal("presence not started")
	}
	p.progress(5, 100)
	waitPresenceRequest(t, ps.ch, http.MethodPost, "/checkin")
	waitPresenceEcho(t, d, "movie:101", true)

	// A successful sync while still checking in keeps the active entity
	// suppressed.
	d.clearTraktPlaybackEchoesAfterSync()
	if !d.shouldIgnoreRemotePlayback("movie:101") {
		t.Fatal("active check-in echo cleared by sync")
	}

	p.finish()
	waitPresenceRequest(t, ps.ch, http.MethodDelete, "/checkin")
	waitPresenceDone(t, p)
	if !d.shouldIgnoreRemotePlayback("movie:101") {
		t.Fatal("echo cleared before the stop sync pushed local progress")
	}
	d.clearTraktPlaybackEchoesAfterSync()
	if d.shouldIgnoreRemotePlayback("movie:101") {
		t.Fatal("echo still suppressed after successful sync")
	}
}

func TestTraktPresenceConflictDoesNotSetEcho(t *testing.T) {
	d, st, byKey, ps := newPresenceTestDaemon(t)
	ps.mu.Lock()
	ps.conflict = true
	ps.mu.Unlock()
	p := d.startTraktPresence(st, byKey["m:movie"])
	if p == nil {
		t.Fatal("presence not started")
	}
	p.progress(5, 100)
	waitPresenceRequest(t, ps.ch, http.MethodPost, "/checkin")
	waitPresenceDone(t, p)
	if d.shouldIgnoreRemotePlayback("movie:101") {
		t.Fatal("409 conflict must not mark playback echo")
	}
}

func TestLocalProgressSkipsInPlaybackOutboxInRealtimeMode(t *testing.T) {
	d, st, byKey, _ := newPresenceTestDaemon(t)
	movie := byKey["m:movie"]
	now := time.Unix(1_700_000_000, 0)
	state := &progressSyncState{}
	if !d.saveLocalProgress(st, movie, 10, 100, state, false, now) {
		t.Fatal("saveLocalProgress failed")
	}
	requireNoOutbox(t, st, "movie:101", "progress")
	if pos, _, _ := st.Progress(movie.ID); pos != 10 {
		t.Fatalf("local progress = %v, want 10", pos)
	}
	if !d.saveLocalProgress(st, movie, 20, 100, state, true, now.Add(time.Second)) {
		t.Fatal("saveLocalProgress final failed")
	}
	requireOutbox(t, st, "movie:101", "progress", "set", 20)
}
