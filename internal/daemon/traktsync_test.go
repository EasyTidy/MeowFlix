package daemon

import (
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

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
	if syncKeys != 7 {
		t.Fatalf("stored trakt.sync.* keys = %d (%v), want 7", syncKeys, kv)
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

	// In-playback throttle: at most one enqueue per 10 seconds; final saves
	// bypass the throttle.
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
