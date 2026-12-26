package daemon

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/EasyTidy/MeowFlix/internal/trakt"
	"github.com/EasyTidy/MeowFlix/internal/traktsync"
	"github.com/EasyTidy/MeowFlix/internal/ui"
	"github.com/EasyTidy/MeowFlix/pkg/scrape"
)

func newSyncTestDaemon(t *testing.T) (*Daemon, *scrape.Store) {
	t.Helper()
	st, err := scrape.Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	d := &Daemon{log: slog.New(slog.NewTextHandler(io.Discard, nil)), events: ui.NewEventHub()}
	d.local.Store(st)
	// Tests that exercise the sync hooks run after the first merge confirmed;
	// pre-confirmation ownership is covered explicitly by its own tests.
	if err := st.SetSyncMeta(metaFirstSyncDone, "1"); err != nil {
		t.Fatal(err)
	}
	return d, st
}

// seedSyncTestItems creates a small local library: a matched movie, an
// unmatched movie, a series with two episodes.
func seedSyncTestItems(t *testing.T, st *scrape.Store) map[string]*scrape.Item {
	t.Helper()
	lib, err := st.AddLibrary(filepath.Join(t.TempDir(), "media"), "tv")
	if err != nil {
		t.Fatal(err)
	}
	items := []*scrape.Item{
		{Key: "m:movie", Kind: scrape.KindMovie, Title: "Movie", TMDBID: 101},
		{Key: "m:unmatched", Kind: scrape.KindMovie, Title: "Unmatched"},
		{Key: "s:show", Kind: scrape.KindSeries, Title: "Show", TMDBID: 202, SeriesKey: "s:show"},
		{Key: "e:s:show:1:1", Kind: scrape.KindEpisode, Title: "E1", SeriesKey: "s:show", Season: 1, Episode: 1},
		{Key: "e:s:show:1:2", Kind: scrape.KindEpisode, Title: "E2", SeriesKey: "s:show", Season: 1, Episode: 2},
	}
	if err := st.ReplaceItems(lib.ID, items); err != nil {
		t.Fatal(err)
	}
	all, _, err := st.ListItems(scrape.Query{Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	byKey := make(map[string]*scrape.Item, len(all))
	for i := range all {
		byKey[all[i].Key] = &all[i]
	}
	if len(byKey) != len(items) {
		t.Fatalf("seeded %d items, got %d", len(items), len(byKey))
	}
	return byKey
}

func syncOutbox(t *testing.T, st *scrape.Store) map[string]scrape.OutboxEntry {
	t.Helper()
	rows, err := st.Outbox()
	if err != nil {
		t.Fatal(err)
	}
	out := make(map[string]scrape.OutboxEntry, len(rows))
	for _, e := range rows {
		out[e.Entity+"|"+e.Field] = e
	}
	return out
}

func requireOutbox(t *testing.T, st *scrape.Store, entity, field, op string, value float64) scrape.OutboxEntry {
	t.Helper()
	entries := syncOutbox(t, st)
	e, ok := entries[entity+"|"+field]
	if !ok {
		t.Fatalf("outbox missing %s|%s: %+v", entity, field, entries)
	}
	if e.Op != op || math.Abs(e.Value-value) > 1e-9 {
		t.Fatalf("outbox %s|%s = op %q value %v, want op %q value %v", entity, field, e.Op, e.Value, op, value)
	}
	return e
}

func requireNoOutbox(t *testing.T, st *scrape.Store, entity, field string) {
	t.Helper()
	if e, ok := syncOutbox(t, st)[entity+"|"+field]; ok {
		t.Fatalf("unexpected outbox %s|%s: %+v", entity, field, e)
	}
}

func mustSaveSyncSettings(t *testing.T, d *Daemon, s traktsync.Settings) {
	t.Helper()
	if err := d.TraktSaveSyncSettings(s); err != nil {
		t.Fatal(err)
	}
}

func disabledSyncSettings() traktsync.Settings {
	s := traktsync.DefaultSettings()
	s.Enabled = false
	return s
}

func waitSyncPath(t *testing.T, paths <-chan string, want string) {
	t.Helper()
	deadline := time.After(3 * time.Second)
	for {
		select {
		case p := <-paths:
			if p == want {
				return
			}
		case <-deadline:
			t.Fatalf("timed out waiting for Trakt request %s", want)
		}
	}
}

func TestSyncSettingsDefaultsAndSave(t *testing.T) {
	d, st := newSyncTestDaemon(t)

	want := traktsync.DefaultSettings()
	if got := d.TraktSyncSettings(); got != want {
		t.Fatalf("defaults = %+v, want %+v", got, want)
	}
	if got := (&Daemon{}).TraktSyncSettings(); got != want {
		t.Fatalf("defaults without local store = %+v, want %+v", got, want)
	}
	if err := (&Daemon{}).TraktSaveSyncSettings(want); err == nil {
		t.Fatal("save without local store must fail")
	}

	custom := traktsync.Settings{
		Enabled:         false,
		IntervalMinutes: 30,
		Progress:        traktsync.ProgressLocal,
		Watched:         traktsync.WatchedAsk,
		Rating:          traktsync.RatingRemote,
		AllowReset:      false,
		SeriesBackfill:  traktsync.BackfillOff,
	}
	if err := d.TraktSaveSyncSettings(custom); err != nil {
		t.Fatal(err)
	}
	if got := d.TraktSyncSettings(); got != custom {
		t.Fatalf("round trip = %+v, want %+v", got, custom)
	}
	kv, err := st.Settings()
	if err != nil {
		t.Fatal(err)
	}
	syncKeys := 0
	for k := range kv {
		if strings.HasPrefix(k, "trakt.sync.") {
			syncKeys++
		}
	}
	if syncKeys != 8 {
		t.Fatalf("stored trakt.sync.* keys = %d (%v), want 8", syncKeys, kv)
	}

	badInterval := traktsync.DefaultSettings()
	badInterval.IntervalMinutes = 7
	if err := d.TraktSaveSyncSettings(badInterval); err == nil {
		t.Fatal("unsupported interval 7 accepted")
	}
	badPolicy := traktsync.DefaultSettings()
	badPolicy.Progress = "bogus"
	if err := d.TraktSaveSyncSettings(badPolicy); err == nil {
		t.Fatal("invalid progress policy accepted")
	}
	if got := d.TraktSyncSettings(); got != custom {
		t.Fatalf("failed save changed settings: %+v", got)
	}
}

func TestLocalWatchedEnqueuesOutbox(t *testing.T) {
	d, st := newSyncTestDaemon(t)
	byKey := seedSyncTestItems(t, st)
	movie := byKey["m:movie"]

	if err := d.LocalWatched(movie.ID, true); err != nil {
		t.Fatal(err)
	}
	e := requireOutbox(t, st, "movie:101", "watched", "set", 1)
	if e.LocalItemID != movie.ID {
		t.Fatalf("local item id = %d, want %d", e.LocalItemID, movie.ID)
	}
	if e.ChangedAt <= 0 {
		t.Fatalf("changed_at = %d", e.ChangedAt)
	}

	if err := d.LocalWatched(movie.ID, false); err != nil {
		t.Fatal(err)
	}
	requireOutbox(t, st, "movie:101", "watched", "clear", 0)

	// Episodes map through their series' TMDB id.
	ep := byKey["e:s:show:1:1"]
	if err := d.LocalWatched(ep.ID, true); err != nil {
		t.Fatal(err)
	}
	requireOutbox(t, st, "episode:202:1:1", "watched", "set", 1)

	// Unmatched items are skipped.
	before := len(syncOutbox(t, st))
	if err := d.LocalWatched(byKey["m:unmatched"].ID, true); err != nil {
		t.Fatal(err)
	}
	if after := len(syncOutbox(t, st)); after != before {
		t.Fatalf("unmatched item enqueued: %+v", syncOutbox(t, st))
	}

	// A series expands into every locally known episode.
	if err := st.ClearOutbox(); err != nil {
		t.Fatal(err)
	}
	if err := d.LocalWatched(byKey["s:show"].ID, true); err != nil {
		t.Fatal(err)
	}
	entries := syncOutbox(t, st)
	if len(entries) != 2 {
		t.Fatalf("series watch outbox = %+v", entries)
	}
	for _, entity := range []string{"episode:202:1:1", "episode:202:1:2"} {
		e, ok := entries[entity+"|watched"]
		if !ok || e.Op != "set" || e.Value != 1 {
			t.Fatalf("%s = %+v (ok=%v)", entity, e, ok)
		}
	}
	if err := st.ClearOutbox(); err != nil {
		t.Fatal(err)
	}
	if err := d.LocalWatched(byKey["s:show"].ID, false); err != nil {
		t.Fatal(err)
	}
	entries = syncOutbox(t, st)
	if len(entries) != 2 {
		t.Fatalf("series unwatch outbox = %+v", entries)
	}
	for _, entity := range []string{"episode:202:1:1", "episode:202:1:2"} {
		e, ok := entries[entity+"|watched"]
		if !ok || e.Op != "clear" || e.Value != 0 {
			t.Fatalf("%s = %+v (ok=%v)", entity, e, ok)
		}
	}

	// Sync disabled: local changes stay local.
	mustSaveSyncSettings(t, d, disabledSyncSettings())
	if err := st.ClearOutbox(); err != nil {
		t.Fatal(err)
	}
	if err := d.LocalWatched(movie.ID, true); err != nil {
		t.Fatal(err)
	}
	if entries := syncOutbox(t, st); len(entries) != 0 {
		t.Fatalf("disabled sync enqueued: %+v", entries)
	}
}

func TestLocalProgressEnqueuesOutbox(t *testing.T) {
	d, st := newSyncTestDaemon(t)
	byKey := seedSyncTestItems(t, st)
	movie := byKey["m:movie"]
	now := time.Unix(1_700_000_000, 0)

	// Below threshold: progress.set stores the completion percentage.
	state := &progressSyncState{}
	if !d.saveLocalProgress(st, movie, 30, 100, state, true, now) {
		t.Fatal("saveLocalProgress failed")
	}
	requireOutbox(t, st, "movie:101", "progress", "set", 30)
	pos, dur, ok := st.Progress(movie.ID)
	if !ok || pos != 30 || dur != 100 {
		t.Fatalf("local progress = %v/%v ok=%v", pos, dur, ok)
	}

	// Explicit play-from-start: the first saved progress is a reset, later
	// saves in the same playback session are plain sets.
	if err := st.ClearOutbox(); err != nil {
		t.Fatal(err)
	}
	ep := byKey["e:s:show:1:1"]
	resetState := &progressSyncState{resetPending: true}
	if !d.saveLocalProgress(st, ep, 5, 100, resetState, true, now) {
		t.Fatal("saveLocalProgress failed")
	}
	requireOutbox(t, st, "episode:202:1:1", "progress", "reset_progress", 5)
	if !d.saveLocalProgress(st, ep, 6, 100, resetState, true, now.Add(11*time.Second)) {
		t.Fatal("saveLocalProgress failed")
	}
	requireOutbox(t, st, "episode:202:1:1", "progress", "set", 6)

	// With realtime status enabled (default), in-playback ticks stay local
	// only; the final stop save enqueues progress once.
	if err := st.ClearOutbox(); err != nil {
		t.Fatal(err)
	}
	state = &progressSyncState{}
	if !d.saveLocalProgress(st, movie, 10, 100, state, false, now) {
		t.Fatal("saveLocalProgress failed")
	}
	requireNoOutbox(t, st, "movie:101", "progress")
	if !d.saveLocalProgress(st, movie, 40, 100, state, true, now.Add(11*time.Second)) {
		t.Fatal("saveLocalProgress failed")
	}
	requireOutbox(t, st, "movie:101", "progress", "set", 40)

	// With realtime status disabled, restore the in-playback 10-second
	// throttle; final saves bypass it.
	realtimeOff := traktsync.DefaultSettings()
	realtimeOff.RealtimeStatus = false
	if err := d.TraktSaveSyncSettings(realtimeOff); err != nil {
		t.Fatal(err)
	}
	if err := st.ClearOutbox(); err != nil {
		t.Fatal(err)
	}
	state = &progressSyncState{}
	if !d.saveLocalProgress(st, movie, 10, 100, state, false, now) {
		t.Fatal("saveLocalProgress failed")
	}
	requireOutbox(t, st, "movie:101", "progress", "set", 10)
	if !d.saveLocalProgress(st, movie, 20, 100, state, false, now.Add(5*time.Second)) {
		t.Fatal("saveLocalProgress failed")
	}
	requireOutbox(t, st, "movie:101", "progress", "set", 10)
	if !d.saveLocalProgress(st, movie, 25, 100, state, false, now.Add(10*time.Second)) {
		t.Fatal("saveLocalProgress failed")
	}
	requireOutbox(t, st, "movie:101", "progress", "set", 25)
	if !d.saveLocalProgress(st, movie, 40, 100, state, true, now.Add(11*time.Second)) {
		t.Fatal("saveLocalProgress failed")
	}
	requireOutbox(t, st, "movie:101", "progress", "set", 40)

	// Reaching 95% marks the item watched locally, drops the pending progress
	// and enqueues watched.set instead.
	if !d.saveLocalProgress(st, movie, 95, 100, state, true, now.Add(12*time.Second)) {
		t.Fatal("saveLocalProgress failed")
	}
	requireNoOutbox(t, st, "movie:101", "progress")
	requireOutbox(t, st, "movie:101", "watched", "set", 1)
	info, err := st.ProgressBatch([]int64{movie.ID})
	if err != nil {
		t.Fatal(err)
	}
	if !info[movie.ID].Watched {
		t.Fatalf("local watched not set: %+v", info[movie.ID])
	}

	// Sync disabled: local progress is still saved, nothing is enqueued.
	mustSaveSyncSettings(t, d, disabledSyncSettings())
	if err := st.ClearOutbox(); err != nil {
		t.Fatal(err)
	}
	state = &progressSyncState{}
	if !d.saveLocalProgress(st, movie, 20, 100, state, true, now) {
		t.Fatal("saveLocalProgress failed")
	}
	if entries := syncOutbox(t, st); len(entries) != 0 {
		t.Fatalf("disabled sync enqueued: %+v", entries)
	}
	if pos, _, _ := st.Progress(movie.ID); pos != 20 {
		t.Fatalf("local progress = %v, want 20", pos)
	}
}

func TestLocalUserRatingEnqueuesOutbox(t *testing.T) {
	d, st := newSyncTestDaemon(t)
	byKey := seedSyncTestItems(t, st)
	movie := byKey["m:movie"]

	meta := scrape.ItemMetadata{Title: "Movie Edited", Rating: 7.5, TMDBID: 101}
	r8 := 8
	meta.UserRating = &r8
	if err := d.EditLocalItem(movie.ID, meta); err != nil {
		t.Fatal(err)
	}
	requireOutbox(t, st, "movie:101", "rating", "set", 8)
	if got, err := st.UserRating(movie.ID); err != nil || got != 8 {
		t.Fatalf("user rating = %d (err %v), want 8", got, err)
	}
	if refreshed, err := st.GetItem(movie.ID); err != nil || refreshed.Rating != 7.5 {
		t.Fatalf("TMDB rating = %v (err %v), want 7.5", refreshed, err)
	}

	// An unchanged personal rating does not enqueue.
	if err := st.ClearOutbox(); err != nil {
		t.Fatal(err)
	}
	if err := d.EditLocalItem(movie.ID, meta); err != nil {
		t.Fatal(err)
	}
	if entries := syncOutbox(t, st); len(entries) != 0 {
		t.Fatalf("unchanged rating enqueued: %+v", entries)
	}

	r5 := 5
	meta.UserRating = &r5
	if err := d.EditLocalItem(movie.ID, meta); err != nil {
		t.Fatal(err)
	}
	requireOutbox(t, st, "movie:101", "rating", "set", 5)

	r0 := 0
	meta.UserRating = &r0
	if err := d.EditLocalItem(movie.ID, meta); err != nil {
		t.Fatal(err)
	}
	requireOutbox(t, st, "movie:101", "rating", "clear", 0)
	if got, _ := st.UserRating(movie.ID); got != 0 {
		t.Fatalf("user rating after clear = %d", got)
	}

	r6 := 6
	meta.UserRating = &r6
	if err := d.EditLocalItem(movie.ID, meta); err != nil {
		t.Fatal(err)
	}
	if err := st.ClearOutbox(); err != nil {
		t.Fatal(err)
	}
	meta.UserRating = nil
	if err := d.EditLocalItem(movie.ID, meta); err != nil {
		t.Fatal(err)
	}
	if got, _ := st.UserRating(movie.ID); got != 6 {
		t.Fatalf("nil UserRating changed rating to %d", got)
	}
	if entries := syncOutbox(t, st); len(entries) != 0 {
		t.Fatalf("nil UserRating enqueued: %+v", entries)
	}

	// Episodes map to their episode entity.
	ep := byKey["e:s:show:1:1"]
	epMeta := scrape.ItemMetadata{Title: ep.Title, TMDBID: ep.TMDBID}
	r7 := 7
	epMeta.UserRating = &r7
	if err := d.EditLocalItem(ep.ID, epMeta); err != nil {
		t.Fatal(err)
	}
	requireOutbox(t, st, "episode:202:1:1", "rating", "set", 7)

	// Out-of-range ratings are rejected before anything is written.
	bad := 11
	meta.UserRating = &bad
	if err := d.EditLocalItem(movie.ID, meta); err == nil {
		t.Fatal("rating 11 accepted")
	}
	if got, _ := st.UserRating(movie.ID); got != 6 {
		t.Fatalf("bad rating changed store to %d", got)
	}

	// Sync disabled: the local rating is saved, nothing is enqueued.
	mustSaveSyncSettings(t, d, disabledSyncSettings())
	if err := st.ClearOutbox(); err != nil {
		t.Fatal(err)
	}
	r9 := 9
	meta.UserRating = &r9
	if err := d.EditLocalItem(movie.ID, meta); err != nil {
		t.Fatal(err)
	}
	if got, _ := st.UserRating(movie.ID); got != 9 {
		t.Fatalf("rating = %d, want 9", got)
	}
	if entries := syncOutbox(t, st); len(entries) != 0 {
		t.Fatalf("disabled sync enqueued: %+v", entries)
	}
}

func TestSyncOwnsScrobble(t *testing.T) {
	d, st := newSyncTestDaemon(t)
	byKey := seedSyncTestItems(t, st)
	movie := byKey["m:movie"]

	paths := make(chan string, 16)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case paths <- r.URL.Path:
		default:
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	d.traktAPIBase = srv.URL
	if err := st.SetSettings(map[string]string{
		keyTraktClientID: "cid",
		keyTraktAccess:   "at",
		keyTraktExpires:  strconv.FormatInt(time.Now().Add(time.Hour).Unix(), 10),
	}); err != nil {
		t.Fatal(err)
	}

	// Sync enabled (default): the sync engine owns Trakt writes, so the legacy
	// real-time scrobble and direct watched push stay idle.
	if scr := d.startTraktScrobble(st, movie, 0); scr != nil {
		scr.finish()
		t.Fatal("startTraktScrobble started while two-way sync is enabled")
	}
	d.traktPushWatched(st, movie, true)
	select {
	case p := <-paths:
		t.Fatalf("unexpected Trakt request while sync enabled: %s", p)
	case <-time.After(150 * time.Millisecond):
	}

	// Sync disabled: legacy scrobble start/stop and watched push resume.
	mustSaveSyncSettings(t, d, disabledSyncSettings())
	scr := d.startTraktScrobble(st, movie, 0)
	if scr == nil {
		t.Fatal("startTraktScrobble did not start with sync disabled")
	}
	scr.progress(30, 100)
	waitSyncPath(t, paths, "/scrobble/start")
	scr.finish()
	waitSyncPath(t, paths, "/scrobble/stop")

	d.traktPushWatched(st, movie, true)
	waitSyncPath(t, paths, "/sync/history")
}

func TestSyncOwnershipRequiresConfirmedFirstSync(t *testing.T) {
	d, st := newSyncTestDaemon(t)
	byKey := seedSyncTestItems(t, st)
	movie := byKey["m:movie"]
	if err := st.SetSyncMeta(metaFirstSyncDone, "0"); err != nil {
		t.Fatal(err)
	}
	paths := make(chan string, 32)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case paths <- r.URL.Path:
		default:
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	d.traktAPIBase = srv.URL
	if err := st.SetSettings(map[string]string{
		keyTraktClientID: "cid",
		keyTraktAccess:   "at",
		keyTraktExpires:  strconv.FormatInt(time.Now().Add(time.Hour).Unix(), 10),
	}); err != nil {
		t.Fatal(err)
	}

	// Enabled=true but first_sync_done=0: legacy writes still own Trakt and
	// local hooks do not enqueue.
	if d.syncOwnsWrites(st) {
		t.Fatal("syncOwnsWrites true before first sync confirmation")
	}
	scr := d.startTraktScrobble(st, movie, 0)
	if scr == nil {
		t.Fatal("legacy scrobble did not start before confirmation")
	}
	scr.progress(30, 100)
	waitSyncPath(t, paths, "/scrobble/start")
	scr.finish()
	waitSyncPath(t, paths, "/scrobble/stop")

	d.traktPushWatched(st, movie, true)
	waitSyncPath(t, paths, "/sync/history")
	if err := d.LocalWatched(movie.ID, true); err != nil {
		t.Fatal(err)
	}
	waitSyncPath(t, paths, "/sync/history")
	if out := syncOutbox(t, st); len(out) != 0 {
		t.Fatalf("unconfirmed sync enqueued outbox: %+v", out)
	}
	if !d.saveLocalProgress(st, movie, 30, 100, &progressSyncState{}, true, time.Now()) {
		t.Fatal("saveLocalProgress failed")
	}
	if out := syncOutbox(t, st); len(out) != 0 {
		t.Fatalf("unconfirmed progress tick enqueued outbox: %+v", out)
	}

	// Confirmation switches ownership: legacy stops, hooks enqueue.
	if err := st.SetSyncMeta(metaFirstSyncDone, "1"); err != nil {
		t.Fatal(err)
	}
	if !d.syncOwnsWrites(st) {
		t.Fatal("syncOwnsWrites false after confirmation")
	}
	if scr := d.startTraktScrobble(st, movie, 0); scr != nil {
		scr.finish()
		t.Fatal("legacy scrobble started after confirmation")
	}
	d.traktPushWatched(st, movie, false)
	select {
	case p := <-paths:
		t.Fatalf("legacy request after confirmation: %s", p)
	case <-time.After(120 * time.Millisecond):
	}
	if err := d.LocalWatched(movie.ID, false); err != nil {
		t.Fatal(err)
	}
	requireOutbox(t, st, "movie:101", "watched", "clear", 0)
	if d.saveLocalProgress(st, movie, 40, 100, &progressSyncState{}, true, time.Now()) &&
		len(syncOutbox(t, st)) == 0 {
		t.Fatal("confirmed progress tick enqueued nothing")
	}
	requireOutbox(t, st, "movie:101", "progress", "set", 40)

	// Disabling sync (cancel) restores legacy behavior and stops enqueuing.
	if err := st.ClearOutbox(); err != nil {
		t.Fatal(err)
	}
	mustSaveSyncSettings(t, d, disabledSyncSettings())
	if d.syncOwnsWrites(st) {
		t.Fatal("syncOwnsWrites true with sync disabled")
	}
	scr = d.startTraktScrobble(st, movie, 0)
	if scr == nil {
		t.Fatal("legacy scrobble did not resume after disabling sync")
	}
	scr.finish()
	waitSyncPath(t, paths, "/scrobble/stop")
	if err := d.LocalWatched(movie.ID, true); err != nil {
		t.Fatal(err)
	}
	waitSyncPath(t, paths, "/sync/history")
	if out := syncOutbox(t, st); len(out) != 0 {
		t.Fatalf("disabled sync enqueued outbox: %+v", out)
	}

	// Re-enabling with first_sync_done reset (account reset) also restores
	// legacy writes until a new confirmation.
	mustSaveSyncSettings(t, d, traktsync.DefaultSettings())
	if err := st.SetSyncMeta(metaFirstSyncDone, "0"); err != nil {
		t.Fatal(err)
	}
	if d.syncOwnsWrites(st) {
		t.Fatal("syncOwnsWrites true after first_sync_done reset")
	}
	scr = d.startTraktScrobble(st, movie, 0)
	if scr == nil {
		t.Fatal("legacy scrobble did not resume after account reset")
	}
	scr.finish()
	waitSyncPath(t, paths, "/scrobble/stop")
	if err := d.LocalWatched(movie.ID, false); err != nil {
		t.Fatal(err)
	}
	waitSyncPath(t, paths, "/sync/history/remove")
	if out := syncOutbox(t, st); len(out) != 0 {
		t.Fatalf("account-reset sync enqueued outbox: %+v", out)
	}
}

func TestSyncOwnershipSwitchesOnConfirm(t *testing.T) {
	h := newSyncSchedulerHarness(t)
	if err := h.st.SetSyncMeta(metaFirstSyncDone, "0"); err != nil {
		t.Fatal(err)
	}
	s := traktsync.DefaultSettings()
	s.IntervalMinutes = 0
	mustSaveSyncSettings(t, h.d, s)
	if schedulerRunning(h.d) {
		t.Fatal("scheduler started before first sync confirmation")
	}
	if err := h.d.TraktConfirmInitialSync(context.Background()); err != nil {
		t.Fatalf("TraktConfirmInitialSync: %v", err)
	}
	if !h.d.syncOwnsWrites(h.st) {
		t.Fatal("sync does not own writes after confirmation")
	}
	if !schedulerRunning(h.d) {
		t.Fatal("scheduler not started after confirmation")
	}
	_ = waitSyncTimer(t, h) // startup trigger of the newly owned scheduler
}

func TestLocalClearProgressPushesClearKeepsWatched(t *testing.T) {
	d, st := newSyncTestDaemon(t)
	byKey := seedSyncTestItems(t, st)
	movie := byKey["m:movie"]
	if err := st.SetItemWatched(movie.ID, true); err != nil {
		t.Fatal(err)
	}
	if err := st.SetProgress(movie.ID, 30, 100); err != nil {
		t.Fatal(err)
	}
	info, err := st.ProgressBatch([]int64{movie.ID})
	if err != nil || !info[movie.ID].Watched || info[movie.ID].Position != 30 {
		t.Fatalf("setup watched+rewatch progress = %+v, %v", info, err)
	}
	if err := st.SetSettings(map[string]string{keyTraktAccess: "at", "trakt.account_id": "acct-1"}); err != nil {
		t.Fatal(err)
	}
	if err := st.SetSyncMeta("last_activities", "{}"); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertSyncItem(scrape.SyncItem{
		Entity: "movie:101", LocalItemID: movie.ID, Kind: "movie", TMDBID: 101, TraktID: 77,
		BaseWatched: true, BaseWatchedAt: 100, RemoteWatched: true, RemoteWatchedAt: 100,
		BaseProgress: 0, RemoteProgress: 30, RemoteProgressAt: 100,
	}); err != nil {
		t.Fatal(err)
	}
	fake := &fakeSyncRemote{}
	d.traktSyncRemote = func(*scrape.Store) traktsync.Remote { return fake }
	d.traktSyncNow = func() time.Time { return time.Unix(1_800_000_000, 0) }

	if err := d.LocalClearProgress(movie.ID); err != nil {
		t.Fatalf("LocalClearProgress: %v", err)
	}
	requireOutbox(t, st, "movie:101", "progress", "clear", 0)
	info, err = st.ProgressBatch([]int64{movie.ID})
	if err != nil || !info[movie.ID].Watched || info[movie.ID].Position != 0 || info[movie.ID].Duration != 0 {
		t.Fatalf("after clear: local watched/rewatch = %+v, %v; want watched with no progress", info, err)
	}

	if err := d.TraktSyncRun(); err != nil {
		t.Fatalf("TraktSyncRun: %v", err)
	}
	deleted := fake.deleted()
	if len(deleted) != 1 || deleted[0] != 77 {
		t.Fatalf("DeletePlayback calls = %v, want [77]", deleted)
	}
	if got := fake.removed(); len(got) != 0 {
		t.Fatalf("RemoveHistory calls = %+v, want none", got)
	}
	if got := fake.added(); len(got) != 0 {
		t.Fatalf("AddHistory calls = %+v, want none", got)
	}
	info, err = st.ProgressBatch([]int64{movie.ID})
	if err != nil || !info[movie.ID].Watched || info[movie.ID].Position != 0 {
		t.Fatalf("after sync: local watched/rewatch = %+v, %v; want still watched", info, err)
	}
	it, err := st.GetSyncItem("movie:101")
	if err != nil || it == nil || !it.BaseWatched || !it.RemoteWatched || it.BaseProgress != 0 || it.RemoteProgress != 0 {
		t.Fatalf("sync item after clear = %+v, %v; want watched preserved and progress 0", it, err)
	}
	if out := syncOutbox(t, st); len(out) != 0 {
		t.Fatalf("outbox after sync = %+v, want empty", out)
	}

	// With sync disabled the clear stays local-only and still keeps watched.
	mustSaveSyncSettings(t, d, disabledSyncSettings())
	if err := st.SetProgress(movie.ID, 20, 100); err != nil {
		t.Fatal(err)
	}
	if err := d.LocalClearProgress(movie.ID); err != nil {
		t.Fatal(err)
	}
	if out := syncOutbox(t, st); len(out) != 0 {
		t.Fatalf("disabled LocalClearProgress enqueued: %+v", out)
	}
	info, _ = st.ProgressBatch([]int64{movie.ID})
	if !info[movie.ID].Watched || info[movie.ID].Position != 0 {
		t.Fatalf("disabled clear changed watched/local progress: %+v", info[movie.ID])
	}
}

func TestLocalUnwatchedDropsPendingProgressOutbox(t *testing.T) {
	d, st := newSyncTestDaemon(t)
	byKey := seedSyncTestItems(t, st)
	movie := byKey["m:movie"]
	ep1 := byKey["e:s:show:1:1"]
	ep2 := byKey["e:s:show:1:2"]
	now := time.Unix(1_700_000_000, 0)
	for _, it := range []*scrape.Item{movie, ep1, ep2} {
		if !d.saveLocalProgress(st, it, 30, 100, &progressSyncState{}, true, now) {
			t.Fatalf("saveLocalProgress(%s) failed", it.Key)
		}
	}
	for _, entity := range []string{"movie:101", "episode:202:1:1", "episode:202:1:2"} {
		requireOutbox(t, st, entity, "progress", "set", 30)
	}

	if err := d.LocalWatched(movie.ID, false); err != nil {
		t.Fatal(err)
	}
	requireNoOutbox(t, st, "movie:101", "progress")
	requireOutbox(t, st, "movie:101", "watched", "clear", 0)

	// A series expands to its episodes: all progress outbox rows are dropped.
	if err := d.LocalWatched(byKey["s:show"].ID, false); err != nil {
		t.Fatal(err)
	}
	for _, entity := range []string{"episode:202:1:1", "episode:202:1:2"} {
		requireNoOutbox(t, st, entity, "progress")
		requireOutbox(t, st, entity, "watched", "clear", 0)
	}
}

func TestLocalProgressThresholdIdempotent(t *testing.T) {
	d, st := newSyncTestDaemon(t)
	byKey := seedSyncTestItems(t, st)
	movie := byKey["m:movie"]
	now := time.Unix(1_700_000_000, 0)

	// Install a fake scheduler so requestTraktSync can be observed without a
	// running goroutine.
	sched := &traktSyncScheduler{trigger: make(chan struct{}, 1)}
	d.traktSyncMu.Lock()
	d.traktSyncSched = sched
	d.traktSyncMu.Unlock()
	takeTrigger := func() bool {
		select {
		case <-sched.trigger:
			return true
		default:
			return false
		}
	}

	state := &progressSyncState{}
	if !d.saveLocalProgress(st, movie, 30, 100, state, true, now) {
		t.Fatal("saveLocalProgress 30% failed")
	}
	requireOutbox(t, st, "movie:101", "progress", "set", 30)
	_ = takeTrigger() // drain any early trigger

	if !d.saveLocalProgress(st, movie, 95, 100, state, true, now.Add(30*time.Second)) {
		t.Fatal("saveLocalProgress 95% failed")
	}
	requireNoOutbox(t, st, "movie:101", "progress")
	watched := requireOutbox(t, st, "movie:101", "watched", "set", 1)
	if !takeTrigger() {
		t.Fatal("95% transition did not request a sync")
	}

	// Pin watched_at/updated_at to sentinel values so we can detect rewrites.
	if _, err := st.DB().Exec(`UPDATE play_history SET watched_at=12345, updated_at=67890 WHERE item_id=?`, movie.ID); err != nil {
		t.Fatal(err)
	}
	for i, pos := range []float64{96, 97, 100} {
		if !d.saveLocalProgress(st, movie, pos, 100, state, true, now.Add(time.Duration(60+i*3)*time.Second)) {
			t.Fatalf("repeated threshold save %v failed", pos)
		}
		if takeTrigger() {
			t.Fatalf("repeated threshold save %v (%d) requested a sync", pos, i)
		}
	}
	info, err := st.ProgressBatch([]int64{movie.ID})
	if err != nil {
		t.Fatal(err)
	}
	w := info[movie.ID]
	if !w.Watched || w.Position != 0 || w.WatchedAt != 12345 {
		t.Fatalf("repeated >=95%% save refreshed watched state: %+v, want watched_at 12345", w)
	}
	var updatedAt int64
	if err := st.DB().QueryRow(`SELECT updated_at FROM play_history WHERE item_id=?`, movie.ID).Scan(&updatedAt); err != nil {
		t.Fatal(err)
	}
	if updatedAt != 67890 {
		t.Fatalf("repeated >=95%% save refreshed updated_at = %d, want 67890", updatedAt)
	}
	after := syncOutbox(t, st)
	got, ok := after["movie:101|watched"]
	if !ok || len(after) != 1 || got.ChangedAt != watched.ChangedAt {
		t.Fatalf("repeated >=95%% saves changed outbox: %+v, want single watched row at %d", after, watched.ChangedAt)
	}

	// Enqueue failure must not delete the pending progress outbox.
	ep := byKey["e:s:show:1:1"]
	epState := &progressSyncState{}
	now2 := now.Add(2 * time.Hour)
	if !d.saveLocalProgress(st, ep, 40, 100, epState, true, now2) {
		t.Fatal("saveLocalProgress ep 40% failed")
	}
	requireOutbox(t, st, "episode:202:1:1", "progress", "set", 40)
	if _, err := st.DB().Exec(`CREATE TRIGGER fail_watched_outbox BEFORE INSERT ON trakt_outbox
		WHEN NEW.field = 'watched' BEGIN SELECT RAISE(ABORT, 'outbox failure'); END`); err != nil {
		t.Fatal(err)
	}
	if !d.saveLocalProgress(st, ep, 96, 100, epState, true, now2.Add(30*time.Second)) {
		t.Fatal("saveLocalProgress ep 96% failed after trigger")
	}
	requireNoOutbox(t, st, "episode:202:1:1", "watched")
	requireOutbox(t, st, "episode:202:1:1", "progress", "set", 40)
	if info, err := st.ProgressBatch([]int64{ep.ID}); err != nil || !info[ep.ID].Watched {
		t.Fatalf("local watched not set after threshold: %+v, %v", info, err)
	}
}

func TestLocalWatchedTriggersSeriesBackfill(t *testing.T) {
	d, st := newSyncTestDaemon(t)
	byKey := seedSyncTestItems(t, st)
	if err := d.LocalWatched(byKey["e:s:show:1:2"].ID, true); err != nil {
		t.Fatal(err)
	}
	recs, err := st.ListBackfill()
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 1 || recs[0].SeriesKey != "s:show" || recs[0].State != "pending" ||
		recs[0].WatermarkSeason != 1 || recs[0].WatermarkEpisode != 2 {
		t.Fatalf("backfill records = %+v, want one pending S01E02 record", recs)
	}
	if info, err := st.ProgressBatch([]int64{byKey["e:s:show:1:1"].ID}); err != nil || info[byKey["e:s:show:1:1"].ID].Watched {
		t.Fatalf("episode 1 watched state = %+v, %v; want untouched by ask policy", info, err)
	}
}

func TestLocalWatchedAutoBackfillUnmatchedSeriesCountsSkipped(t *testing.T) {
	for _, policy := range []traktsync.BackfillPolicy{traktsync.BackfillLocal, traktsync.BackfillSync} {
		t.Run(string(policy), func(t *testing.T) {
			d, st := newSyncTestDaemon(t)
			lib, err := st.AddLibrary(filepath.Join(t.TempDir(), "unmatched"), "tv")
			if err != nil {
				t.Fatal(err)
			}
			items := []*scrape.Item{
				{Key: "s:unmatched", Kind: scrape.KindSeries, Title: "Unmatched", SeriesKey: "s:unmatched"},
				{Key: "e:s:unmatched:1:1", Kind: scrape.KindEpisode, Title: "E1", SeriesKey: "s:unmatched", Season: 1, Episode: 1},
				{Key: "e:s:unmatched:1:2", Kind: scrape.KindEpisode, Title: "E2", SeriesKey: "s:unmatched", Season: 1, Episode: 2},
				{Key: "e:s:unmatched:1:3", Kind: scrape.KindEpisode, Title: "E3", SeriesKey: "s:unmatched", Season: 1, Episode: 3},
			}
			if err := st.ReplaceItems(lib.ID, items); err != nil {
				t.Fatal(err)
			}
			byKey, err := st.ItemsByLibrary(lib.ID)
			if err != nil {
				t.Fatal(err)
			}
			s := traktsync.DefaultSettings()
			s.SeriesBackfill = policy
			mustSaveSyncSettings(t, d, s)
			if err := d.LocalWatched(byKey["e:s:unmatched:1:3"].ID, true); err != nil {
				t.Fatal(err)
			}
			for _, key := range []string{"e:s:unmatched:1:1", "e:s:unmatched:1:2"} {
				if info, err := st.ProgressBatch([]int64{byKey[key].ID}); err != nil || !info[byKey[key].ID].Watched {
					t.Fatalf("%s watched state = %+v, %v; want watched locally", key, info, err)
				}
			}
			if out := syncOutbox(t, st); len(out) != 0 {
				t.Fatalf("outbox = %+v, want empty for unmatched series", out)
			}
			if items, err := st.ListSyncItems(); err != nil || len(items) != 0 {
				t.Fatalf("sync items = %+v, %v; want none for unmatched series", items, err)
			}
			if got := d.TraktBackfillSkipped(); got != 2 {
				t.Fatalf("TraktBackfillSkipped = %d, want 2", got)
			}
			recs, err := st.ListBackfill()
			wantState := "done_" + string(policy)
			if err != nil || len(recs) != 1 || recs[0].State != wantState || recs[0].WatermarkEpisode != 3 {
				t.Fatalf("backfill records = %+v, %v; want one %s S01E03 record", recs, err, wantState)
			}
		})
	}
}

func TestResolveBackfillSyncTriggersSync(t *testing.T) {
	h := newSyncSchedulerHarness(t)
	s := traktsync.DefaultSettings()
	s.IntervalMinutes = 0 // manual-only: only requestTraktSync schedules runs
	s.SeriesBackfill = traktsync.BackfillAsk
	mustSaveSyncSettings(t, h.d, s)
	startup := waitSyncTimer(t, h)
	startup.fire <- time.Now()
	if res := waitSyncResult(t, h); res.err != nil {
		t.Fatalf("startup sync failed: %v", res.err)
	}

	ep2 := h.byKey["e:s:show:1:2"]
	if err := h.d.LocalWatched(ep2.ID, true); err != nil {
		t.Fatal(err)
	}
	req1 := waitSyncTimer(t, h)
	req1.fire <- time.Now()
	if res := waitSyncResult(t, h); res.err != nil {
		t.Fatalf("watched sync failed: %v", res.err)
	}
	cands, err := h.d.TraktBackfillCandidates()
	if err != nil || len(cands) != 1 {
		t.Fatalf("backfill candidates = %+v, %v; want 1", cands, err)
	}
	beforeAdds := len(h.fake.added())

	if err := h.d.ResolveTraktBackfill(ep2.LibraryID, "s:show", "sync"); err != nil {
		t.Fatalf("ResolveTraktBackfill: %v", err)
	}
	// "Mark and sync" must request a round even with IntervalMinutes=0.
	req2 := waitSyncTimer(t, h)
	req2.fire <- time.Now()
	if res := waitSyncResult(t, h); res.err != nil {
		t.Fatalf("backfill sync failed: %v", res.err)
	}
	adds := h.fake.added()
	if len(adds) <= beforeAdds {
		t.Fatalf("AddHistory calls = %d, want more than %d after backfill", len(adds), beforeAdds)
	}
	found := false
	for _, add := range adds[beforeAdds:] {
		for _, show := range add.Shows {
			if show.TMDB != 202 {
				continue
			}
			for _, season := range show.Seasons {
				if season.Number != 1 {
					continue
				}
				for _, ep := range season.Episodes {
					if ep == 1 {
						found = true
					}
				}
			}
		}
	}
	if !found {
		t.Fatalf("AddHistory after backfill = %+v, want episode 202 S01E01", adds[beforeAdds:])
	}
}

// ---- sync scheduler lifecycle (task 9) -------------------------------------

// fakeSyncRemote is a minimal in-memory traktsync.Remote that counts sync
// rounds (one AccountID call per RunOnce round) and records writes.
type fakeSyncRemote struct {
	mu               sync.Mutex
	accounts         int
	deletedPlaybacks []int64
	addHistories     []trakt.History
	removeHistories  []trakt.History
}

func (f *fakeSyncRemote) AccountID(context.Context) (string, error) {
	f.mu.Lock()
	f.accounts++
	f.mu.Unlock()
	return "acct-1", nil
}

func (f *fakeSyncRemote) counts() (accounts int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.accounts
}

func (f *fakeSyncRemote) deleted() []int64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]int64(nil), f.deletedPlaybacks...)
}

func (f *fakeSyncRemote) added() []trakt.History {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]trakt.History(nil), f.addHistories...)
}

func (f *fakeSyncRemote) removed() []trakt.History {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]trakt.History(nil), f.removeHistories...)
}

func (f *fakeSyncRemote) LastActivities(context.Context) (*trakt.LastActivities, error) {
	return &trakt.LastActivities{}, nil
}
func (f *fakeSyncRemote) HistorySince(context.Context, int, int, time.Time) ([]trakt.HistoryEvent, int, error) {
	return nil, 0, nil
}
func (f *fakeSyncRemote) Playback(context.Context, int, int) ([]trakt.PlaybackEntry, int, error) {
	return nil, 0, nil
}
func (f *fakeSyncRemote) DeletePlayback(_ context.Context, id int64) error {
	f.mu.Lock()
	f.deletedPlaybacks = append(f.deletedPlaybacks, id)
	f.mu.Unlock()
	return nil
}
func (f *fakeSyncRemote) Ratings(context.Context, int, int) ([]trakt.RatingItem, error) {
	return nil, nil
}
func (f *fakeSyncRemote) AddHistory(_ context.Context, h trakt.History) error {
	f.mu.Lock()
	f.addHistories = append(f.addHistories, h)
	f.mu.Unlock()
	return nil
}
func (f *fakeSyncRemote) RemoveHistory(_ context.Context, h trakt.History) error {
	f.mu.Lock()
	f.removeHistories = append(f.removeHistories, h)
	f.mu.Unlock()
	return nil
}
func (f *fakeSyncRemote) SetRatings(context.Context, []trakt.RatingUpdate) error {
	return nil
}
func (f *fakeSyncRemote) RemoveRatings(context.Context, []trakt.RatingUpdate) error {
	return nil
}
func (f *fakeSyncRemote) Scrobble(context.Context, trakt.Media, string, float64) error {
	return nil
}

type syncRunResult struct {
	sum traktsync.Summary
	err error
}

type syncTimerRequest struct {
	delay time.Duration
	fire  chan time.Time
}

type syncTestHarness struct {
	d        *Daemon
	st       *scrape.Store
	byKey    map[string]*scrape.Item
	fake     *fakeSyncRemote
	afterRun chan syncRunResult
	timers   chan syncTimerRequest
	tickers  chan time.Duration
	tickerCh chan time.Time
}

// newSyncSchedulerHarness prepares a daemon with a connected Trakt account,
// a fake remote and injectable debounce timers / interval tickers, so tests
// never wait for real 15-minute intervals or 4-second debounce windows.
func newSyncSchedulerHarness(t *testing.T) *syncTestHarness {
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
	if err := st.SetSyncMeta("first_sync_done", "1"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	d.ctx = ctx
	h := &syncTestHarness{
		d:        d,
		st:       st,
		byKey:    byKey,
		fake:     &fakeSyncRemote{},
		afterRun: make(chan syncRunResult, 16),
		timers:   make(chan syncTimerRequest, 8),
		tickers:  make(chan time.Duration, 8),
		tickerCh: make(chan time.Time, 8),
	}
	d.traktSyncRemote = func(*scrape.Store) traktsync.Remote { return h.fake }
	d.traktSyncAfterRun = func(sum traktsync.Summary, err error) {
		h.afterRun <- syncRunResult{sum: sum, err: err}
	}
	d.traktSyncTimerFn = func(delay time.Duration) (<-chan time.Time, func()) {
		ch := make(chan time.Time, 1)
		h.timers <- syncTimerRequest{delay: delay, fire: ch}
		return ch, func() {}
	}
	d.traktSyncTickerFn = func(interval time.Duration) (<-chan time.Time, func()) {
		h.tickers <- interval
		return h.tickerCh, func() {}
	}
	t.Cleanup(func() {
		d.cancelTraktSyncScheduler()
		cancel()
	})
	return h
}

func waitSyncTimer(t *testing.T, h *syncTestHarness) syncTimerRequest {
	t.Helper()
	select {
	case req := <-h.timers:
		return req
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for debounce timer")
		return syncTimerRequest{}
	}
}

func waitSyncResult(t *testing.T, h *syncTestHarness) syncRunResult {
	t.Helper()
	select {
	case res := <-h.afterRun:
		return res
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for sync run")
		return syncRunResult{}
	}
}

func schedulerRunning(d *Daemon) bool {
	d.traktSyncMu.Lock()
	defer d.traktSyncMu.Unlock()
	return d.traktSyncSched != nil
}

func TestSyncTriggerDebounceAndInterval(t *testing.T) {
	t.Run("debounce coalesces local changes", func(t *testing.T) {
		h := newSyncSchedulerHarness(t)
		s := traktsync.DefaultSettings()
		s.IntervalMinutes = 0
		mustSaveSyncSettings(t, h.d, s)
		select {
		case iv := <-h.tickers:
			t.Fatalf("interval=0 started a %v ticker", iv)
		case <-time.After(60 * time.Millisecond):
		}
		if !schedulerRunning(h.d) {
			t.Fatal("scheduler not running for enabled connected sync")
		}

		// Starting the scheduler itself is a trigger (design §5.1).
		startup := waitSyncTimer(t, h)
		if startup.delay < 3*time.Second || startup.delay > 5*time.Second {
			t.Fatalf("startup debounce delay = %v, want 3-5s", startup.delay)
		}
		movie := h.byKey["m:movie"]
		if err := h.d.LocalWatched(movie.ID, true); err != nil {
			t.Fatal(err)
		}
		// Status reflects the pending outbox immediately.
		if st := h.d.TraktStatus(); st.Sync == nil || st.Sync.Pending != 1 || !st.Sync.Enabled {
			t.Fatalf("status sync after watched = %+v", st.Sync)
		}
		// Further changes inside the debounce window are coalesced.
		if err := h.d.LocalWatched(movie.ID, false); err != nil {
			t.Fatal(err)
		}
		if err := h.d.LocalWatched(movie.ID, true); err != nil {
			t.Fatal(err)
		}
		select {
		case extra := <-h.timers:
			t.Fatalf("second debounce timer scheduled inside the window: %v", extra.delay)
		case extra := <-h.afterRun:
			t.Fatalf("sync ran before the debounce timer fired: %+v", extra)
		case <-time.After(80 * time.Millisecond):
		}

		startup.fire <- time.Now()
		res := waitSyncResult(t, h)
		if res.err != nil {
			t.Fatalf("scheduled sync failed: %v", res.err)
		}
		if got := h.fake.counts(); got != 1 {
			t.Fatalf("sync runs = %d, want 1", got)
		}
		// No second run follows from the coalesced triggers.
		select {
		case extra := <-h.afterRun:
			t.Fatalf("unexpected extra sync run: %+v", extra)
		case extra := <-h.timers:
			t.Fatalf("unexpected extra debounce timer: %v", extra.delay)
		case <-time.After(80 * time.Millisecond):
		}

		// A local change after the window schedules one new debounced run.
		if err := h.d.LocalWatched(movie.ID, false); err != nil {
			t.Fatal(err)
		}
		req := waitSyncTimer(t, h)
		if req.delay < 3*time.Second || req.delay > 5*time.Second {
			t.Fatalf("debounce delay = %v, want 3-5s", req.delay)
		}
		req.fire <- time.Now()
		if res := waitSyncResult(t, h); res.err != nil {
			t.Fatalf("local change sync failed: %v", res.err)
		}
		if got := h.fake.counts(); got != 2 {
			t.Fatalf("sync runs after local change = %d, want 2", got)
		}

		// Disabling sync stops the scheduler: local changes no longer schedule.
		disabled := traktsync.DefaultSettings()
		disabled.Enabled = false
		mustSaveSyncSettings(t, h.d, disabled)
		if schedulerRunning(h.d) {
			t.Fatal("scheduler still running after disabling sync")
		}
		r9 := 9
		meta := scrape.ItemMetadata{Title: "Movie Edited", TMDBID: 101, UserRating: &r9}
		if err := h.d.EditLocalItem(movie.ID, meta); err != nil {
			t.Fatal(err)
		}
		select {
		case req := <-h.timers:
			t.Fatalf("disabled sync scheduled a debounce timer %v", req.delay)
		case <-time.After(80 * time.Millisecond):
		}
	})

	t.Run("interval ticks drive scheduled runs", func(t *testing.T) {
		h := newSyncSchedulerHarness(t)
		s := traktsync.DefaultSettings()
		s.IntervalMinutes = 5
		mustSaveSyncSettings(t, h.d, s)
		select {
		case iv := <-h.tickers:
			if iv != 5*time.Minute {
				t.Fatalf("ticker interval = %v, want 5m", iv)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("scheduler did not start a ticker")
		}
		// Consume the startup debounce timer; it is never fired in this test.
		_ = waitSyncTimer(t, h)
		// No local change: each timer tick runs one round.
		h.tickerCh <- time.Now()
		res := waitSyncResult(t, h)
		if res.err != nil {
			t.Fatalf("first interval sync failed: %v", res.err)
		}
		if got := h.fake.counts(); got != 1 {
			t.Fatalf("sync runs after first tick = %d, want 1", got)
		}
		h.tickerCh <- time.Now()
		res = waitSyncResult(t, h)
		if res.err != nil {
			t.Fatalf("second interval sync failed: %v", res.err)
		}
		if got := h.fake.counts(); got != 2 {
			t.Fatalf("sync runs after second tick = %d, want 2", got)
		}
		st := h.d.TraktStatus()
		if st.Sync == nil || st.Sync.LastSyncAt == 0 || !st.Sync.FirstSyncDone || st.Sync.NeedsInitialSync {
			t.Fatalf("status after interval sync = %+v", st.Sync)
		}
	})

	t.Run("interval zero is manual and event driven", func(t *testing.T) {
		h := newSyncSchedulerHarness(t)
		s := traktsync.DefaultSettings()
		s.IntervalMinutes = 0
		mustSaveSyncSettings(t, h.d, s)
		select {
		case iv := <-h.tickers:
			t.Fatalf("interval=0 started a %v ticker", iv)
		case <-time.After(80 * time.Millisecond):
		}
		// Only the startup trigger's debounce timer exists; nothing runs
		// until it fires (or a manual run is requested).
		startup := waitSyncTimer(t, h)
		select {
		case res := <-h.afterRun:
			t.Fatalf("interval=0 ran without firing a trigger: %+v", res)
		case <-time.After(80 * time.Millisecond):
		}

		// Manual run works immediately, without waiting for the timer.
		if err := h.d.TraktSyncRun(); err != nil {
			t.Fatalf("manual run: %v", err)
		}
		if got := h.fake.counts(); got != 1 {
			t.Fatalf("manual sync runs = %d, want 1", got)
		}
		st := h.d.TraktStatus()
		if st.Sync == nil || st.Sync.LastSyncAt == 0 || st.Sync.Pending != 0 {
			t.Fatalf("status after manual run = %+v", st.Sync)
		}

		// A local change inside the pending window coalesces into it.
		movie := h.byKey["m:movie"]
		if err := h.d.LocalWatched(movie.ID, true); err != nil {
			t.Fatal(err)
		}
		select {
		case extra := <-h.timers:
			t.Fatalf("local change scheduled a second timer inside the window: %v", extra.delay)
		case <-time.After(80 * time.Millisecond):
		}
		startup.fire <- time.Now()
		if res := waitSyncResult(t, h); res.err != nil {
			t.Fatalf("event sync failed: %v", res.err)
		}
		if got := h.fake.counts(); got != 2 {
			t.Fatalf("sync runs after event = %d, want 2", got)
		}
	})

	t.Run("manual run requires enabled and connected", func(t *testing.T) {
		h := newSyncSchedulerHarness(t)
		s := traktsync.DefaultSettings()
		s.Enabled = false
		mustSaveSyncSettings(t, h.d, s)
		if err := h.d.TraktSyncRun(); err == nil {
			t.Fatal("manual run succeeded with sync disabled")
		}
		// Disconnected (tokens gone) also refuses manual runs.
		s.Enabled = true
		mustSaveSyncSettings(t, h.d, s)
		if err := h.st.SetSettings(map[string]string{keyTraktAccess: ""}); err != nil {
			t.Fatal(err)
		}
		if err := h.d.TraktSyncRun(); err == nil {
			t.Fatal("manual run succeeded without Trakt tokens")
		}
		if got := h.fake.counts(); got != 0 {
			t.Fatalf("unexpected remote calls: %d", got)
		}
		if err := (&Daemon{}).TraktSyncRun(); err == nil {
			t.Fatal("manual run succeeded without a local store")
		}
	})
}

func TestTraktDisconnectClearsSync(t *testing.T) {
	h := newSyncSchedulerHarness(t)
	s := traktsync.DefaultSettings()
	s.IntervalMinutes = 30
	s.Progress = traktsync.ProgressLocal
	mustSaveSyncSettings(t, h.d, s)
	select {
	case iv := <-h.tickers:
		if iv != 30*time.Minute {
			t.Fatalf("ticker interval = %v, want 30m", iv)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("scheduler ticker did not start")
	}

	movie := h.byKey["m:movie"]
	if err := h.d.LocalWatched(movie.ID, true); err != nil {
		t.Fatal(err)
	}
	r8 := 8
	meta := scrape.ItemMetadata{Title: "Movie Edited", TMDBID: 101, UserRating: &r8}
	if err := h.d.EditLocalItem(movie.ID, meta); err != nil {
		t.Fatal(err)
	}
	if _, err := h.st.AddConflict(scrape.ConflictRecord{
		Entity: "movie:101", Field: "rating", LocalValue: "8", RemoteValue: "6",
		LocalAt: 100, RemoteAt: 200, Resolution: "pending", CreatedAt: 300,
	}); err != nil {
		t.Fatal(err)
	}
	if err := h.st.UpsertBackfill(scrape.BackfillRecord{
		LibraryID: 1, SeriesKey: "s:show", SeriesTMDB: 202,
		WatermarkSeason: 1, WatermarkEpisode: 2, State: "pending", UpdatedAt: 100,
	}); err != nil {
		t.Fatal(err)
	}
	if err := h.st.UpsertSyncItem(scrape.SyncItem{Entity: "movie:101", Kind: "movie", TMDBID: 101, BaseWatched: true}); err != nil {
		t.Fatal(err)
	}
	if err := h.st.SetSyncMeta("last_sync_at", "1700"); err != nil {
		t.Fatal(err)
	}
	if !schedulerRunning(h.d) || h.d.peekTraktSyncEngine() == nil {
		t.Fatal("sync scheduler/engine not running before disconnect")
	}
	beforeCalls := h.fake.counts()

	if err := h.d.TraktDisconnect(); err != nil {
		t.Fatalf("TraktDisconnect: %v", err)
	}

	// Scheduler and engine are stopped and the in-memory engine is cleared.
	if schedulerRunning(h.d) {
		t.Fatal("scheduler still running after disconnect")
	}
	if e := h.d.peekTraktSyncEngine(); e != nil {
		t.Fatalf("engine cached after disconnect: %p", e)
	}
	h.d.requestTraktSync()
	select {
	case res := <-h.afterRun:
		t.Fatalf("sync ran after disconnect: %+v", res)
	case <-time.After(80 * time.Millisecond):
	}
	if got := h.fake.counts(); got != beforeCalls {
		t.Fatalf("remote calls after disconnect = %d, want %d", got, beforeCalls)
	}

	// Tokens/account are cleared; credentials and sync settings are kept.
	kv, err := h.st.Settings()
	if err != nil {
		t.Fatal(err)
	}
	if kv[keyTraktAccess] != "" || kv[keyTraktRefresh] != "" || kv[keyTraktExpires] != "" || kv[keyTraktAccountID] != "" {
		t.Fatalf("tokens not cleared: %v", kv)
	}
	if kv[keyTraktClientID] != "cid" {
		t.Fatalf("client id = %q, want cid", kv[keyTraktClientID])
	}
	if kv["trakt.sync.interval_minutes"] != "30" || kv["trakt.sync.progress_policy"] != "local" {
		t.Fatalf("sync settings lost: %v", kv)
	}

	// Sync metadata, items, outbox, conflicts and backfill are cleared.
	for name, got := range map[string]int{
		"outbox":    len(mustSyncOutbox(t, h.st)),
		"conflicts": len(mustListConflicts(t, h.st)),
		"backfill":  len(mustListBackfill(t, h.st)),
		"items":     len(mustSyncItems(t, h.st)),
	} {
		if got != 0 {
			t.Fatalf("%s rows after disconnect = %d, want 0", name, got)
		}
	}
	if pending, err := h.st.PendingConflicts(); err != nil || len(pending) != 0 {
		t.Fatalf("pending conflicts = %+v, %v", pending, err)
	}
	for _, key := range []string{"first_sync_done", "last_sync_at", "last_activities", "last_error", "next_retry_at"} {
		if v, err := h.st.SyncMeta(key); err != nil || v != "" {
			t.Fatalf("sync meta %q = %q, %v; want cleared", key, v, err)
		}
	}

	// Local media state and ratings are preserved.
	info, err := h.st.ProgressBatch([]int64{movie.ID})
	if err != nil || !info[movie.ID].Watched {
		t.Fatalf("local watched state lost: %+v, %v", info, err)
	}
	if r, err := h.st.UserRating(movie.ID); err != nil || r != 8 {
		t.Fatalf("local rating lost: %d, %v", r, err)
	}
	if it, err := h.st.GetItem(movie.ID); err != nil || it == nil {
		t.Fatalf("local item lost: %+v, %v", it, err)
	}

	// Status reports the reset state.
	status := h.d.TraktStatus()
	if status.Sync == nil || status.Sync.Pending != 0 || status.Sync.PendingConflicts != 0 ||
		status.Sync.BackfillCandidates != 0 || !status.Sync.NeedsInitialSync || !status.Sync.Enabled {
		t.Fatalf("status after disconnect = %+v", status.Sync)
	}
}

func mustSyncOutbox(t *testing.T, st *scrape.Store) []scrape.OutboxEntry {
	t.Helper()
	list, err := st.Outbox()
	if err != nil {
		t.Fatal(err)
	}
	return list
}

func mustListConflicts(t *testing.T, st *scrape.Store) []scrape.ConflictRecord {
	t.Helper()
	list, err := st.ListConflicts(50)
	if err != nil {
		t.Fatal(err)
	}
	return list
}

func mustListBackfill(t *testing.T, st *scrape.Store) []scrape.BackfillRecord {
	t.Helper()
	list, err := st.ListBackfill()
	if err != nil {
		t.Fatal(err)
	}
	return list
}

func mustSyncItems(t *testing.T, st *scrape.Store) []scrape.SyncItem {
	t.Helper()
	list, err := st.ListSyncItems()
	if err != nil {
		t.Fatal(err)
	}
	return list
}

func TestTraktSaveSettingsCredentialChangeClearsSync(t *testing.T) {
	h := newSyncSchedulerHarness(t)
	s := traktsync.DefaultSettings()
	mustSaveSyncSettings(t, h.d, s)
	select {
	case <-h.tickers:
	case <-time.After(3 * time.Second):
		t.Fatal("scheduler ticker did not start")
	}
	movie := h.byKey["m:movie"]
	if err := h.d.LocalWatched(movie.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := h.st.AddConflict(scrape.ConflictRecord{
		Entity: "movie:101", Field: "watched", LocalValue: "true", RemoteValue: "false",
		Resolution: "pending", CreatedAt: 1,
	}); err != nil {
		t.Fatal(err)
	}
	if err := h.st.SetSyncMeta("last_sync_at", "1700"); err != nil {
		t.Fatal(err)
	}

	// Changing the Trakt application credentials drops tokens and sync state.
	if err := h.d.TraktSaveSettings("cid-new", "secret"); err != nil {
		t.Fatalf("TraktSaveSettings: %v", err)
	}
	if schedulerRunning(h.d) {
		t.Fatal("scheduler still running after credential change")
	}
	if e := h.d.peekTraktSyncEngine(); e != nil {
		t.Fatalf("engine cached after credential change: %p", e)
	}
	kv, err := h.st.Settings()
	if err != nil {
		t.Fatal(err)
	}
	if kv[keyTraktClientID] != "cid-new" || kv[keyTraktAccess] != "" {
		t.Fatalf("credentials/tokens after change: client=%q token=%q", kv[keyTraktClientID], kv[keyTraktAccess])
	}
	if list, err := h.st.ListConflicts(10); err != nil || len(list) != 0 {
		t.Fatalf("conflicts after credential change = %+v, %v", list, err)
	}
	if list, err := h.st.Outbox(); err != nil || len(list) != 0 {
		t.Fatalf("outbox after credential change = %+v, %v", list, err)
	}
	if v, err := h.st.SyncMeta("last_sync_at"); err != nil || v != "" {
		t.Fatalf("last_sync_at after credential change = %q, %v", v, err)
	}
	if info, err := h.st.ProgressBatch([]int64{movie.ID}); err != nil || !info[movie.ID].Watched {
		t.Fatalf("local watched lost: %+v, %v", info, err)
	}
}

// ---- task 9 review fixes ----------------------------------------------------

// gatedSyncRemote blocks the first N AccountID calls until release is closed or
// the round's context is cancelled, then delegates to the embedded counter.
type gatedSyncRemote struct {
	*fakeSyncRemote
	block       int32
	calls       atomic.Int32
	started     chan struct{}
	release     chan struct{}
	startOnce   sync.Once
	releaseOnce sync.Once
}

func newGatedSyncRemote(t *testing.T, block int32) *gatedSyncRemote {
	t.Helper()
	g := &gatedSyncRemote{
		fakeSyncRemote: &fakeSyncRemote{},
		block:          block,
		started:        make(chan struct{}),
		release:        make(chan struct{}),
	}
	t.Cleanup(g.closeRelease)
	return g
}

func (g *gatedSyncRemote) closeRelease() {
	g.releaseOnce.Do(func() { close(g.release) })
}

func (g *gatedSyncRemote) AccountID(ctx context.Context) (string, error) {
	n := g.calls.Add(1)
	if n <= g.block {
		g.startOnce.Do(func() { close(g.started) })
		select {
		case <-g.release:
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	return g.fakeSyncRemote.AccountID(ctx)
}

func requireNoSyncFailureMeta(t *testing.T, st *scrape.Store) {
	t.Helper()
	for _, key := range []string{"last_error", "next_retry_at", "backoff_failures"} {
		if v, err := st.SyncMeta(key); err != nil || v != "" {
			t.Fatalf("sync meta %q = %q, %v; want empty (no recorded failure/backoff)", key, v, err)
		}
	}
}

func TestTraktSyncRunQueuesBehindInFlight(t *testing.T) {
	h := newSyncSchedulerHarness(t)
	gated := newGatedSyncRemote(t, 1)
	h.d.traktSyncRemote = func(*scrape.Store) traktsync.Remote { return gated }
	s := traktsync.DefaultSettings()
	s.IntervalMinutes = 0
	mustSaveSyncSettings(t, h.d, s)
	// Drain the startup debounce timer so only the manual runs execute.
	_ = waitSyncTimer(t, h)

	firstErr := make(chan error, 1)
	go func() { firstErr <- h.d.TraktSyncRun() }()
	select {
	case <-gated.started:
	case <-time.After(3 * time.Second):
		t.Fatal("first manual run did not reach the remote")
	}

	// A second manual run while the first is in flight must wait and then run.
	secondErr := make(chan error, 1)
	go func() { secondErr <- h.d.TraktSyncRun() }()
	select {
	case err := <-secondErr:
		t.Fatalf("queued manual run returned before the in-flight round finished: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	if !h.d.peekTraktSyncEngine().Status().Syncing {
		t.Fatal("engine not marked syncing while first manual run is blocked")
	}

	gated.closeRelease()
	select {
	case err := <-firstErr:
		if err != nil {
			t.Fatalf("first manual run: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("first manual run did not finish")
	}
	select {
	case err := <-secondErr:
		if err != nil {
			t.Fatalf("queued manual run: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("queued manual run did not execute after the in-flight round")
	}
	if got := gated.calls.Load(); got != 2 {
		t.Fatalf("remote sync rounds = %d, want 2 (in-flight + queued)", got)
	}
	if got := gated.fakeSyncRemote.counts(); got != 2 {
		t.Fatalf("completed remote AccountID calls = %d, want 2", got)
	}
	status := h.d.TraktStatus()
	if status.Sync == nil || status.Sync.LastSyncAt == 0 || status.Sync.LastError != "" ||
		status.Sync.NextRetryAt != 0 || status.Sync.Syncing || status.Sync.Pending != 0 {
		t.Fatalf("status after queued manual runs = %+v", status.Sync)
	}
	requireNoSyncFailureMeta(t, h.st)
}

func TestSchedulerSmoothReconfigureDoesNotCancelInFlight(t *testing.T) {
	h := newSyncSchedulerHarness(t)
	gated := newGatedSyncRemote(t, 1)
	h.d.traktSyncRemote = func(*scrape.Store) traktsync.Remote { return gated }
	s := traktsync.DefaultSettings()
	s.IntervalMinutes = 5
	mustSaveSyncSettings(t, h.d, s)
	select {
	case iv := <-h.tickers:
		if iv != 5*time.Minute {
			t.Fatalf("ticker interval = %v, want 5m", iv)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("scheduler ticker did not start")
	}
	_ = waitSyncTimer(t, h) // startup debounce, never fired

	// Drive an in-flight round from the scheduler's interval tick.
	h.tickerCh <- time.Now()
	select {
	case <-gated.started:
	case <-time.After(3 * time.Second):
		t.Fatal("scheduled run did not reach the remote")
	}

	// Changing the interval reconfigured smoothly: it waits for the current
	// round to finish and must not cancel it.
	next := s
	next.IntervalMinutes = 30
	confDone := make(chan error, 1)
	go func() { confDone <- h.d.TraktSaveSyncSettings(next) }()
	select {
	case err := <-confDone:
		t.Fatalf("reconfigure returned while the round was still in flight: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	select {
	case res := <-h.afterRun:
		t.Fatalf("in-flight round ended before release (cancelled?): %+v", res)
	default:
	}

	gated.closeRelease()
	select {
	case res := <-h.afterRun:
		if res.err != nil {
			t.Fatalf("in-flight round failed during smooth reconfigure: %v", res.err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("in-flight round did not finish")
	}
	select {
	case err := <-confDone:
		if err != nil {
			t.Fatalf("TraktSaveSyncSettings: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("reconfigure did not complete after the round finished")
	}
	requireNoSyncFailureMeta(t, h.st)
	select {
	case iv := <-h.tickers:
		if iv != 30*time.Minute {
			t.Fatalf("reconfigured ticker interval = %v, want 30m", iv)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("scheduler did not restart with the new interval")
	}
	_ = waitSyncTimer(t, h) // startup debounce of the new scheduler
	status := h.d.TraktStatus()
	if status.Sync == nil || status.Sync.LastError != "" || status.Sync.NextRetryAt != 0 || status.Sync.Syncing {
		t.Fatalf("status after smooth reconfigure = %+v", status.Sync)
	}
}

func TestSchedulerSmoothDisableAndReenableNotBackoff(t *testing.T) {
	h := newSyncSchedulerHarness(t)
	gated := newGatedSyncRemote(t, 1)
	h.d.traktSyncRemote = func(*scrape.Store) traktsync.Remote { return gated }
	s := traktsync.DefaultSettings()
	s.IntervalMinutes = 5
	mustSaveSyncSettings(t, h.d, s)
	select {
	case <-h.tickers:
	case <-time.After(3 * time.Second):
		t.Fatal("scheduler ticker did not start")
	}
	_ = waitSyncTimer(t, h)

	h.tickerCh <- time.Now()
	select {
	case <-gated.started:
	case <-time.After(3 * time.Second):
		t.Fatal("scheduled run did not reach the remote")
	}

	// Disabling sync while a round is in flight stops the scheduler smoothly.
	disabled := s
	disabled.Enabled = false
	confDone := make(chan error, 1)
	go func() { confDone <- h.d.TraktSaveSyncSettings(disabled) }()
	select {
	case err := <-confDone:
		t.Fatalf("disable returned while the round was in flight: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	gated.closeRelease()
	select {
	case res := <-h.afterRun:
		if res.err != nil {
			t.Fatalf("in-flight round failed when disabling sync: %v", res.err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("in-flight round did not finish")
	}
	select {
	case err := <-confDone:
		if err != nil {
			t.Fatalf("disable sync: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("disable did not complete")
	}
	requireNoSyncFailureMeta(t, h.st)
	if schedulerRunning(h.d) {
		t.Fatal("scheduler still running after disabling sync")
	}

	// Re-enabling and running manually must not hit a backoff from the stop.
	enabled := traktsync.DefaultSettings()
	enabled.IntervalMinutes = 0
	if err := h.d.TraktSaveSyncSettings(enabled); err != nil {
		t.Fatal(err)
	}
	_ = waitSyncTimer(t, h) // startup debounce of re-enabled scheduler
	if err := h.d.TraktSyncRun(); err != nil {
		t.Fatalf("manual sync after re-enable failed (backoff?): %v", err)
	}
	if got := gated.calls.Load(); got != 2 {
		t.Fatalf("remote rounds after re-enable = %d, want 2", got)
	}
	status := h.d.TraktStatus()
	if status.Sync == nil || status.Sync.LastError != "" || status.Sync.NextRetryAt != 0 || status.Sync.LastSyncAt == 0 {
		t.Fatalf("status after re-enable = %+v", status.Sync)
	}
	requireNoSyncFailureMeta(t, h.st)
}

func TestSchedulerHardResetCancelsInFlightWithoutPoisoning(t *testing.T) {
	h := newSyncSchedulerHarness(t)
	gated := newGatedSyncRemote(t, 1)
	h.d.traktSyncRemote = func(*scrape.Store) traktsync.Remote { return gated }
	s := traktsync.DefaultSettings()
	s.IntervalMinutes = 5
	mustSaveSyncSettings(t, h.d, s)
	select {
	case <-h.tickers:
	case <-time.After(3 * time.Second):
		t.Fatal("scheduler ticker did not start")
	}
	_ = waitSyncTimer(t, h)

	h.tickerCh <- time.Now()
	select {
	case <-gated.started:
	case <-time.After(3 * time.Second):
		t.Fatal("scheduled run did not reach the remote")
	}

	discDone := make(chan error, 1)
	go func() { discDone <- h.d.TraktDisconnect() }()
	select {
	case err := <-discDone:
		if err != nil {
			t.Fatalf("TraktDisconnect: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("TraktDisconnect did not cancel the in-flight round")
	}
	select {
	case res := <-h.afterRun:
		if !errors.Is(res.err, context.Canceled) {
			t.Fatalf("hard-reset round error = %v, want context.Canceled", res.err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("cancelled round did not report completion")
	}
	if schedulerRunning(h.d) || h.d.peekTraktSyncEngine() != nil {
		t.Fatal("scheduler/engine not cleared by hard reset")
	}
	requireNoSyncFailureMeta(t, h.st)
	status := h.d.TraktStatus()
	if status.Sync == nil || status.Sync.LastError != "" || status.Sync.NextRetryAt != 0 ||
		status.Sync.Pending != 0 || status.Sync.NeedsInitialSync == false {
		t.Fatalf("status after hard reset = %+v", status.Sync)
	}
}

func TestTraktDisconnectCancelsInFlightManualRun(t *testing.T) {
	h := newSyncSchedulerHarness(t)
	gated := newGatedSyncRemote(t, 1)
	h.d.traktSyncRemote = func(*scrape.Store) traktsync.Remote { return gated }
	s := traktsync.DefaultSettings()
	s.IntervalMinutes = 0
	mustSaveSyncSettings(t, h.d, s)
	// Drain the startup debounce timer so only the manual run executes.
	_ = waitSyncTimer(t, h)

	runErr := make(chan error, 1)
	go func() { runErr <- h.d.TraktSyncRun() }()
	select {
	case <-gated.started:
	case <-time.After(3 * time.Second):
		t.Fatal("manual run did not reach the remote")
	}

	discDone := make(chan error, 1)
	go func() { discDone <- h.d.TraktDisconnect() }()
	select {
	case err := <-discDone:
		if err != nil {
			t.Fatalf("TraktDisconnect: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("TraktDisconnect hung waiting for the in-flight manual run")
	}
	select {
	case err := <-runErr:
		if err != nil && !errors.Is(err, context.Canceled) {
			t.Fatalf("manual run error = %v, want nil or context.Canceled", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("manual run did not stop after disconnect")
	}
	if st := h.d.TraktStatus(); st.Connected {
		t.Fatal("Trakt still connected after disconnect")
	}
	if h.d.peekTraktSyncEngine() != nil {
		t.Fatal("sync engine cached after disconnect")
	}
	requireNoSyncFailureMeta(t, h.st)
}
