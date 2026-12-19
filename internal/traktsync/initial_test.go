package traktsync

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/EasyTidy/MeowFlix/internal/trakt"
	"github.com/EasyTidy/MeowFlix/pkg/scrape"
)

// orderRemote wraps a Remote and records the order of read calls.
type orderRemote struct {
	Remote
	mu    sync.Mutex
	order []string
}

func (o *orderRemote) note(name string) {
	o.mu.Lock()
	o.order = append(o.order, name)
	o.mu.Unlock()
}

func (o *orderRemote) calls() []string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return append([]string(nil), o.order...)
}

func (o *orderRemote) AccountID(ctx context.Context) (string, error) {
	o.note("account")
	return o.Remote.AccountID(ctx)
}

func (o *orderRemote) LastActivities(ctx context.Context) (*trakt.LastActivities, error) {
	o.note("last_activities")
	return o.Remote.LastActivities(ctx)
}

func (o *orderRemote) HistorySince(ctx context.Context, page, limit int, startAt time.Time) ([]trakt.HistoryEvent, int, error) {
	o.note("history")
	return o.Remote.HistorySince(ctx, page, limit, startAt)
}

func (o *orderRemote) Playback(ctx context.Context, page, limit int) ([]trakt.PlaybackEntry, int, error) {
	o.note("playback")
	return o.Remote.Playback(ctx, page, limit)
}

func (o *orderRemote) Ratings(ctx context.Context, page, limit int) ([]trakt.RatingItem, error) {
	o.note("ratings")
	return o.Remote.Ratings(ctx, page, limit)
}

func (e *engineEnv) rebuildEngineWithRemote(remote Remote) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	e.eng = New(Options{
		Store:        e.st,
		Remote:       remote,
		Now:          func() time.Time { return e.now },
		Log:          logger,
		ActiveEntity: func() string { return e.active },
	})
}

// initialEnv builds an engine whose first sync has not been confirmed yet.
func initialEnv(t *testing.T) *engineEnv {
	t.Helper()
	env := newEngineEnv(t)
	if err := env.st.SetSyncMeta("first_sync_done", "0"); err != nil {
		t.Fatal(err)
	}
	return env
}

func metaKeys(t *testing.T, st *scrape.Store) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, k := range []string{
		"first_sync_done", "last_activities", "last_sync_at", "last_error",
		"backoff_failures", "next_retry_at", "device_id", "trakt_account_id",
	} {
		v, err := st.SyncMeta(k)
		if err != nil {
			t.Fatal(err)
		}
		out[k] = v
	}
	return out
}

func TestInitialPreviewDoesNotMutate(t *testing.T) {
	env := initialEnv(t)
	ids := env.addItems(
		movieItem("m:301", 301),
		movieItem("m:302", 302),
		movieItem("m:303", 303),
		movieItem("m:304", 304),
		movieItem("m:305", 0),
	)
	if err := env.st.SetItemWatched(ids["m:301"], true); err != nil {
		t.Fatal(err)
	}
	if err := env.st.SetProgress(ids["m:303"], 5, 100); err != nil {
		t.Fatal(err)
	}
	if err := env.st.SetUserRating(ids["m:304"], 7); err != nil {
		t.Fatal(err)
	}
	env.fake.setHistory(trakt.HistoryEvent{Type: "movie", MovieTMDB: 302, PlayedAt: time.Unix(1_700_000_100, 0)})
	env.fake.setPlayback(trakt.PlaybackEntry{
		ID: 31, Type: "movie", Progress: 10, PausedAt: time.Unix(1_700_000_200, 0), MovieTMDB: 303,
	})
	env.fake.setRatings(trakt.RatingItem{
		Type: "movie", MovieTMDB: 304, Rating: 9, RatedAt: time.Unix(1_700_000_300, 0),
	})

	metaBefore := metaKeys(t, env.st)
	kvBefore, err := env.st.Settings()
	if err != nil {
		t.Fatal(err)
	}
	outBefore := engOutbox(t, env.st)
	itemsBefore, err := env.st.ListSyncItems()
	if err != nil {
		t.Fatal(err)
	}
	conflictsBefore, err := env.st.ListConflicts(50)
	if err != nil {
		t.Fatal(err)
	}
	watchBefore := engWatch(t, env.st, ids["m:301"])

	pv, err := env.eng.Preview(context.Background(), DefaultSettings())
	if err != nil {
		t.Fatalf("Preview: %v", err)
	}
	if pv.WatchedRemote != 1 {
		t.Errorf("WatchedRemote = %d, want 1", pv.WatchedRemote)
	}
	if pv.WatchedLocal != 1 {
		t.Errorf("WatchedLocal = %d, want 1", pv.WatchedLocal)
	}
	if pv.ProgressConflicts != 1 {
		t.Errorf("ProgressConflicts = %d, want 1", pv.ProgressConflicts)
	}
	if pv.RatingConflicts != 1 {
		t.Errorf("RatingConflicts = %d, want 1", pv.RatingConflicts)
	}
	if pv.Unmatched != 1 {
		t.Errorf("Unmatched = %d, want 1", pv.Unmatched)
	}
	if pv.BackfillSeries != 0 || pv.BackfillEpisodes != 0 {
		t.Errorf("backfill = %d/%d, want 0/0", pv.BackfillSeries, pv.BackfillEpisodes)
	}
	if len(pv.Examples) < 2 {
		t.Errorf("Examples = %v, want at least progress+rating examples", pv.Examples)
	}

	if got := metaKeys(t, env.st); !mapsEqual(got, metaBefore) {
		t.Fatalf("sync meta mutated by Preview: before=%v after=%v", metaBefore, got)
	}
	kvAfter, err := env.st.Settings()
	if err != nil {
		t.Fatal(err)
	}
	if !mapsEqual(kvAfter, kvBefore) {
		t.Fatalf("settings mutated by Preview: before=%v after=%v", kvBefore, kvAfter)
	}
	if out := engOutbox(t, env.st); len(out) != len(outBefore) {
		t.Fatalf("outbox mutated by Preview: %+v", out)
	}
	itemsAfter, err := env.st.ListSyncItems()
	if err != nil {
		t.Fatal(err)
	}
	if len(itemsAfter) != len(itemsBefore) {
		t.Fatalf("sync items mutated by Preview: %+v", itemsAfter)
	}
	conflictsAfter, err := env.st.ListConflicts(50)
	if err != nil {
		t.Fatal(err)
	}
	if len(conflictsAfter) != len(conflictsBefore) {
		t.Fatalf("conflicts mutated by Preview: %+v", conflictsAfter)
	}
	if watchAfter := engWatch(t, env.st, ids["m:301"]); watchAfter != watchBefore {
		t.Fatalf("local watched mutated by Preview: %+v -> %+v", watchBefore, watchAfter)
	}
	if pos, dur, ok := env.st.Progress(ids["m:303"]); !ok || pos != 5 || dur != 100 {
		t.Fatalf("local progress mutated by Preview: %v/%v ok=%v", pos, dur, ok)
	}
	if r, err := env.st.UserRating(ids["m:304"]); err != nil || r != 7 {
		t.Fatalf("local rating mutated by Preview: %d, %v", r, err)
	}
	if n := env.fake.writeCallCount(); n != 0 {
		t.Fatalf("remote write calls = %d, want 0", n)
	}

	if _, err := env.run(DefaultSettings()); !errors.Is(err, ErrInitialSyncPending) {
		t.Fatalf("RunOnce before confirm: err = %v, want ErrInitialSyncPending", err)
	}
}

func TestInitialPreviewMissingAccountIDDoesNotWrite(t *testing.T) {
	env := initialEnv(t)
	env.addItems(movieItem("m:311", 311))
	if err := env.st.SetSettings(map[string]string{"trakt.account_id": ""}); err != nil {
		t.Fatal(err)
	}
	pv, err := env.eng.Preview(context.Background(), DefaultSettings())
	if err != nil {
		t.Fatalf("Preview: %v", err)
	}
	if pv == nil {
		t.Fatal("Preview returned nil")
	}
	kv, err := env.st.Settings()
	if err != nil {
		t.Fatal(err)
	}
	if kv["trakt.account_id"] != "" {
		t.Fatalf("Preview wrote account id %q, want still empty", kv["trakt.account_id"])
	}
}

func mapsEqual(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

func TestConfirmInitialMergesUnionAndPushesLocalOnly(t *testing.T) {
	env := initialEnv(t)
	ids := env.addItems(
		movieItem("m:401", 401),
		movieItem("m:402", 402),
		movieItem("m:403", 403),
		movieItem("m:404", 404),
		movieItem("m:405", 405),
		movieItem("m:406", 406),
		movieItem("m:407", 407),
		movieItem("m:408", 408),
	)
	if err := env.st.SetItemWatched(ids["m:401"], true); err != nil {
		t.Fatal(err)
	}
	if err := env.st.SetProgress(ids["m:403"], 30, 100); err != nil {
		t.Fatal(err)
	}
	if err := env.st.SetProgress(ids["m:404"], 10, 100); err != nil {
		t.Fatal(err)
	}
	if err := env.st.SetUserRating(ids["m:405"], 8); err != nil {
		t.Fatal(err)
	}
	if err := env.st.SetUserRating(ids["m:407"], 7); err != nil {
		t.Fatal(err)
	}
	if err := env.st.SetUserRating(ids["m:408"], 7); err != nil {
		t.Fatal(err)
	}
	env.fake.setHistory(trakt.HistoryEvent{Type: "movie", MovieTMDB: 402, PlayedAt: time.Unix(1_700_000_300, 0)})
	env.fake.setPlayback(
		trakt.PlaybackEntry{ID: 41, Type: "movie", Progress: 10, PausedAt: time.Unix(1_700_000_200, 0), MovieTMDB: 403},
		trakt.PlaybackEntry{ID: 42, Type: "movie", Progress: 30, PausedAt: time.Unix(1_700_000_200, 0), MovieTMDB: 404},
	)
	env.fake.setRatings(
		trakt.RatingItem{Type: "movie", MovieTMDB: 406, Rating: 9, RatedAt: time.Unix(1_700_000_100, 0)},
		trakt.RatingItem{Type: "movie", MovieTMDB: 407, Rating: 9, RatedAt: time.Now().Add(-time.Hour)},
		trakt.RatingItem{Type: "movie", MovieTMDB: 408, Rating: 9, RatedAt: time.Now().Add(time.Hour)},
	)

	if err := env.eng.ConfirmInitial(context.Background(), DefaultSettings()); err != nil {
		t.Fatalf("ConfirmInitial: %v", err)
	}

	for _, key := range []string{"m:401", "m:402"} {
		if w := engWatch(t, env.st, ids[key]); !w.Watched {
			t.Fatalf("%s watched = %+v, want watched", key, w)
		}
	}
	if pos, dur, ok := env.st.Progress(ids["m:403"]); !ok || pos != 30 || dur != 100 {
		t.Fatalf("m:403 local progress = %v/%v ok=%v, want 30/100", pos, dur, ok)
	}
	if pos, dur, ok := env.st.Progress(ids["m:404"]); !ok || pos != 30 || dur != 100 {
		t.Fatalf("m:404 local progress = %v/%v ok=%v, want 30/100", pos, dur, ok)
	}
	for key, want := range map[string]int{"m:405": 8, "m:406": 9, "m:407": 7, "m:408": 9} {
		if r, err := env.st.UserRating(ids[key]); err != nil || r != want {
			t.Fatalf("%s local rating = %d, %v; want %d", key, r, err, want)
		}
	}

	// Only local-only watched A (401) is pushed to Trakt; B (402) already exists.
	adds := env.fake.addHistories()
	if len(adds) != 1 || len(adds[0].Movies) != 1 || adds[0].Movies[0] != 401 {
		t.Fatalf("AddHistory calls = %+v, want one call with movie 401", adds)
	}
	if got := env.fake.removeHistories(); len(got) != 0 {
		t.Fatalf("RemoveHistory calls = %+v, want none", got)
	}
	// Progress farthest: local 30 beats remote 10 (push 403), remote 30 beats local 10 (404).
	scrobs := env.fake.scrobbles()
	wantScrob := fakeScrobble{media: trakt.Media{MovieTMDB: 403}, action: "pause", progress: 30}
	if len(scrobs) != 1 || scrobs[0] != wantScrob {
		t.Fatalf("scrobbles = %+v, want [%+v]", scrobs, wantScrob)
	}
	// Rating latest: local-only 405 and newer local 407 are pushed; 406 pulled; 408 remote newer.
	sets := env.fake.setRatingCalls()
	if len(sets) != 1 {
		t.Fatalf("SetRatings calls = %+v, want one batched call", sets)
	}
	gotRatings := map[int64]int{}
	for _, u := range sets[0] {
		gotRatings[u.MovieTMDB] = u.Rating
	}
	if len(gotRatings) != 2 || gotRatings[405] != 8 || gotRatings[407] != 7 {
		t.Fatalf("SetRatings updates = %+v, want 405=8 and 407=7", sets[0])
	}
	if got := env.fake.removeRatingCalls(); len(got) != 0 {
		t.Fatalf("RemoveRatings calls = %+v, want none", got)
	}

	checks := []struct {
		entity  string
		baseW   bool
		baseP   float64
		baseR   int
		remoteW bool
		remoteP float64
		remoteR int
	}{
		{"movie:401", true, 0, 0, true, 0, 0},
		{"movie:402", true, 0, 0, true, 0, 0},
		{"movie:403", false, 30, 0, false, 30, 0},
		{"movie:404", false, 30, 0, false, 30, 0},
		{"movie:405", false, 0, 8, false, 0, 8},
		{"movie:406", false, 0, 9, false, 0, 9},
		{"movie:407", false, 0, 7, false, 0, 7},
		{"movie:408", false, 0, 9, false, 0, 9},
	}
	for _, c := range checks {
		it := env.syncItem(c.entity)
		if it == nil {
			t.Fatalf("%s sync item missing", c.entity)
		}
		if it.BaseWatched != c.baseW || it.BaseProgress != c.baseP || it.BaseRating != c.baseR ||
			it.RemoteWatched != c.remoteW || it.RemoteProgress != c.remoteP || it.RemoteRating != c.remoteR {
			t.Fatalf("%s sync item = %+v, want base(%v,%v,%v) remote(%v,%v,%v)",
				c.entity, it, c.baseW, c.baseP, c.baseR, c.remoteW, c.remoteP, c.remoteR)
		}
	}

	if v, _ := env.st.SyncMeta("first_sync_done"); v != "1" {
		t.Fatalf("first_sync_done = %q, want 1", v)
	}
	for _, k := range []string{"last_sync_at", "last_activities"} {
		if v, _ := env.st.SyncMeta(k); v == "" {
			t.Fatalf("meta %s empty after ConfirmInitial", k)
		}
	}
	if v, _ := env.st.SyncMeta("last_error"); v != "" {
		t.Fatalf("last_error = %q, want empty", v)
	}
	if out := engOutbox(t, env.st); len(out) != 0 {
		t.Fatalf("outbox = %+v, want empty", out)
	}
	if status := env.eng.Status(); !status.FirstSyncDone || status.NeedsInitialSync {
		t.Fatalf("Status() = %+v, want first sync done", status)
	}

	writes := env.fake.writeCallCount()
	sum, err := env.run(DefaultSettings())
	if err != nil {
		t.Fatalf("RunOnce after ConfirmInitial: %v", err)
	}
	if sum.Pushed != 0 || env.fake.writeCallCount() != writes {
		t.Fatalf("RunOnce after confirm pushed again: sum=%+v writes %d -> %d", sum, writes, env.fake.writeCallCount())
	}
}

func TestConfirmInitialHandlesSubOnePercentProgress(t *testing.T) {
	env := initialEnv(t)
	ids := env.addItems(
		movieItem("m:901", 901),
		movieItem("m:902", 902),
		movieItem("m:903", 903),
	)
	if err := env.st.SetProgress(ids["m:901"], 0.5, 100); err != nil { // 0.5%, no remote
		t.Fatal(err)
	}
	if err := env.st.SetProgress(ids["m:902"], 1, 100); err != nil { // 1%, pushable
		t.Fatal(err)
	}
	if err := env.st.SetProgress(ids["m:903"], 0.5, 100); err != nil { // tiny, remote farther
		t.Fatal(err)
	}
	env.fake.setPlayback(trakt.PlaybackEntry{
		ID: 93, Type: "movie", Progress: 30, PausedAt: time.Unix(1_700_000_200, 0), MovieTMDB: 903,
	})

	if err := env.eng.ConfirmInitial(context.Background(), DefaultSettings()); err != nil {
		t.Fatalf("ConfirmInitial with sub-1%% progress: %v", err)
	}
	scrobs := env.fake.scrobbles()
	want := fakeScrobble{media: trakt.Media{MovieTMDB: 902}, action: "pause", progress: 1}
	if len(scrobs) != 1 || scrobs[0] != want {
		t.Fatalf("scrobbles = %+v, want [%+v] (no sub-1%% push)", scrobs, want)
	}
	if got := env.fake.deletedPlaybacks(); len(got) != 0 {
		t.Fatalf("DeletePlayback calls = %v, want none", got)
	}
	if pos, dur, ok := env.st.Progress(ids["m:901"]); !ok || pos != 0.5 || dur != 100 {
		t.Fatalf("m:901 local progress = %v/%v ok=%v, want unchanged 0.5/100", pos, dur, ok)
	}
	it901 := env.syncItem("movie:901")
	if it901 == nil || it901.BaseProgress != 0 || it901.RemoteProgress != 0 {
		t.Fatalf("movie:901 sync item = %+v, want base/remote progress 0", it901)
	}
	it902 := env.syncItem("movie:902")
	if it902 == nil || it902.BaseProgress != 1 || it902.RemoteProgress != 1 {
		t.Fatalf("movie:902 sync item = %+v, want base/remote progress 1", it902)
	}
	if pos, dur, ok := env.st.Progress(ids["m:903"]); !ok || pos != 30 || dur != 100 {
		t.Fatalf("m:903 local progress = %v/%v ok=%v, want remote 30/100", pos, dur, ok)
	}
}

func TestConfirmInitialSubOnePercentLocalWinsClearsRemotePlayback(t *testing.T) {
	env := initialEnv(t)
	ids := env.addItems(movieItem("m:904", 904))
	if err := env.st.SetProgress(ids["m:904"], 0.5, 100); err != nil {
		t.Fatal(err)
	}
	env.fake.setPlayback(trakt.PlaybackEntry{
		ID: 94, Type: "movie", Progress: 30, PausedAt: time.Unix(1_700_000_200, 0), MovieTMDB: 904,
	})
	s := DefaultSettings()
	s.Progress = ProgressLocal
	if err := env.eng.ConfirmInitial(context.Background(), s); err != nil {
		t.Fatalf("ConfirmInitial: %v", err)
	}
	if got := env.fake.scrobbles(); len(got) != 0 {
		t.Fatalf("scrobbles = %+v, want none", got)
	}
	if got := env.fake.deletedPlaybacks(); len(got) != 1 || got[0] != 94 {
		t.Fatalf("DeletePlayback calls = %v, want [94]", got)
	}
	it := env.syncItem("movie:904")
	if it == nil || it.BaseProgress != 0 || it.RemoteProgress != 0 || it.TraktID != 0 {
		t.Fatalf("movie:904 sync item = %+v, want cleared progress and playback id", it)
	}
	if pos, dur, ok := env.st.Progress(ids["m:904"]); !ok || pos != 0.5 || dur != 100 {
		t.Fatalf("local progress = %v/%v ok=%v, want unchanged 0.5/100", pos, dur, ok)
	}
}

func TestConfirmInitialProgressRoundingDoesNotConflict(t *testing.T) {
	env := initialEnv(t)
	ids := env.addItems(movieItem("m:906", 906))
	if err := env.st.SetProgress(ids["m:906"], 1.1004766654295788, 100); err != nil {
		t.Fatal(err)
	}
	env.fake.setPlayback(trakt.PlaybackEntry{
		ID: 96, Type: "movie", Progress: 1.10048, PausedAt: time.Unix(1_700_000_200, 0), MovieTMDB: 906,
	})
	if err := env.eng.ConfirmInitial(context.Background(), DefaultSettings()); err != nil {
		t.Fatalf("ConfirmInitial: %v", err)
	}
	conflicts, err := env.st.ListConflicts(10)
	if err != nil || len(conflicts) != 0 {
		t.Fatalf("conflicts = %+v, %v; want none for rounding-only difference", conflicts, err)
	}
	if got := env.fake.scrobbles(); len(got) != 0 {
		t.Fatalf("scrobbles = %+v, want none", got)
	}
	if got := env.fake.deletedPlaybacks(); len(got) != 0 {
		t.Fatalf("DeletePlayback calls = %v, want none", got)
	}
	it := env.syncItem("movie:906")
	if it == nil || it.BaseProgress != 1.10048 || it.RemoteProgress != 1.10048 {
		t.Fatalf("sync item = %+v, want base/remote progress 1.10048", it)
	}
}

func TestConfirmInitialAskConflictKeepsPending(t *testing.T) {
	env := initialEnv(t)
	ids := env.addItems(movieItem("m:411", 411))
	if err := env.st.SetProgress(ids["m:411"], 20, 100); err != nil {
		t.Fatal(err)
	}
	env.fake.setPlayback(trakt.PlaybackEntry{
		ID: 51, Type: "movie", Progress: 40, PausedAt: time.Unix(1_700_000_200, 0), MovieTMDB: 411,
	})
	s := DefaultSettings()
	s.Progress = ProgressAsk
	if err := env.eng.ConfirmInitial(context.Background(), s); err != nil {
		t.Fatalf("ConfirmInitial: %v", err)
	}
	pending, err := env.st.PendingConflicts()
	if err != nil || len(pending) != 1 || pending[0].Field != "progress" {
		t.Fatalf("pending = %+v, %v; want one progress conflict", pending, err)
	}
	if pos, dur, ok := env.st.Progress(ids["m:411"]); !ok || pos != 20 || dur != 100 {
		t.Fatalf("local progress = %v/%v ok=%v, want untouched 20/100", pos, dur, ok)
	}
	if n := env.fake.writeCallCount(); n != 0 {
		t.Fatalf("remote write calls = %d, want 0", n)
	}
	if v, _ := env.st.SyncMeta("first_sync_done"); v != "1" {
		t.Fatalf("first_sync_done = %q, want 1", v)
	}
	if out := engOutbox(t, env.st); len(out) != 1 || out[0].Field != "progress" {
		t.Fatalf("outbox = %+v, want the pending progress retained", out)
	}
	it := env.syncItem("movie:411")
	if it == nil || it.BaseProgress != 0 || it.RemoteProgress != 40 {
		t.Fatalf("sync item = %+v, want baseline 0 remote 40", it)
	}

	// Resolve using the local value and converge on the next round.
	if err := env.eng.ResolveConflict(context.Background(), pending[0].ID, "local"); err != nil {
		t.Fatalf("ResolveConflict: %v", err)
	}
	if pending, _ := env.st.PendingConflicts(); len(pending) != 0 {
		t.Fatalf("pending after resolve = %+v, want empty", pending)
	}
	if scrobs := env.fake.scrobbles(); len(scrobs) != 1 || scrobs[0].progress != 20 {
		t.Fatalf("scrobbles = %+v, want one pause at 20", scrobs)
	}
	writes := env.fake.writeCallCount()
	sum, err := env.run(s)
	if err != nil {
		t.Fatalf("RunOnce after resolve: %v", err)
	}
	if sum.Pushed != 0 || env.fake.writeCallCount() != writes {
		t.Fatalf("RunOnce after resolve pushed again: sum=%+v", sum)
	}
	if pending, _ := env.st.PendingConflicts(); len(pending) != 0 {
		t.Fatalf("pending recreated after resolve: %+v", pending)
	}
}

func TestAskConflictBlocksOnlyThatField(t *testing.T) {
	setup := func(t *testing.T) (*engineEnv, int64, int64, Settings) {
		t.Helper()
		env := newEngineEnv(t)
		ids := env.addItems(movieItem("m:501", 501), movieItem("m:502", 502))
		if err := env.st.SetProgress(ids["m:501"], 20, 100); err != nil {
			t.Fatal(err)
		}
		engEnqueue(t, env.st, "movie:501", "progress", "set", 20, 100, ids["m:501"])
		if err := env.st.SetItemWatched(ids["m:502"], true); err != nil {
			t.Fatal(err)
		}
		engEnqueue(t, env.st, "movie:502", "watched", "set", 1, 100, ids["m:502"])
		env.fake.setPlayback(trakt.PlaybackEntry{
			ID: 61, Type: "movie", Progress: 40, PausedAt: time.Unix(1_700_000_200, 0), MovieTMDB: 501,
		})
		s := DefaultSettings()
		s.Progress = ProgressAsk
		return env, ids["m:501"], ids["m:502"], s
	}

	t.Run("resolve remote", func(t *testing.T) {
		env, conflictID, otherID, s := setup(t)
		if _, err := env.run(s); err != nil {
			t.Fatalf("RunOnce: %v", err)
		}
		pending, err := env.st.PendingConflicts()
		if err != nil || len(pending) != 1 || pending[0].Entity != "movie:501" || pending[0].Field != "progress" {
			t.Fatalf("pending = %+v, %v; want one movie:501 progress conflict", pending, err)
		}
		if pos, dur, ok := env.st.Progress(conflictID); !ok || pos != 20 || dur != 100 {
			t.Fatalf("conflicted local progress = %v/%v ok=%v, want untouched 20/100", pos, dur, ok)
		}
		if scrobs := env.fake.scrobbles(); len(scrobs) != 0 {
			t.Fatalf("scrobbles = %+v, want none for conflicted field", scrobs)
		}
		adds := env.fake.addHistories()
		if len(adds) != 1 || len(adds[0].Movies) != 1 || adds[0].Movies[0] != 502 {
			t.Fatalf("AddHistory = %+v, want movie 502 pushed", adds)
		}
		if w := engWatch(t, env.st, otherID); !w.Watched {
			t.Fatalf("other entity local watched = %+v, want pushed", w)
		}
		if out := engOutbox(t, env.st); len(out) != 1 || out[0].Entity != "movie:501" {
			t.Fatalf("outbox = %+v, want only conflicted field retained", out)
		}

		// A second round while suspended must not duplicate the pending conflict.
		writesBeforeRerun := env.fake.writeCallCount()
		if _, err := env.run(s); err != nil {
			t.Fatalf("second RunOnce while pending: %v", err)
		}
		if again, _ := env.st.PendingConflicts(); len(again) != 1 || again[0].ID != pending[0].ID {
			t.Fatalf("pending after rerun = %+v, want the same single conflict", again)
		}
		if conflicts, _ := env.st.ListConflicts(10); len(conflicts) != 1 {
			t.Fatalf("conflicts after rerun = %+v, want no duplicate", conflicts)
		}
		if out := engOutbox(t, env.st); len(out) != 1 {
			t.Fatalf("outbox after rerun = %+v, want retained", out)
		}
		if env.fake.writeCallCount() != writesBeforeRerun {
			t.Fatalf("rerun while pending wrote to remote")
		}

		if err := env.eng.ResolveConflict(context.Background(), pending[0].ID, "remote"); err != nil {
			t.Fatalf("ResolveConflict remote: %v", err)
		}
		if pos, dur, ok := env.st.Progress(conflictID); !ok || pos != 40 || dur != 100 {
			t.Fatalf("local progress after remote resolve = %v/%v ok=%v, want 40/100", pos, dur, ok)
		}
		if out := engOutbox(t, env.st); len(out) != 0 {
			t.Fatalf("outbox after resolve = %+v, want empty", out)
		}
		if pending, _ := env.st.PendingConflicts(); len(pending) != 0 {
			t.Fatalf("pending after resolve = %+v, want empty", pending)
		}
		it := env.syncItem("movie:501")
		if it == nil || it.BaseProgress != 40 || it.RemoteProgress != 40 {
			t.Fatalf("sync item after remote resolve = %+v, want 40/40", it)
		}
		conflicts, err := env.st.ListConflicts(10)
		if err != nil || len(conflicts) == 0 {
			t.Fatalf("conflict records = %+v, %v", conflicts, err)
		}
		if conflicts[0].ID != pending[0].ID || conflicts[0].Resolution != "remote" ||
			conflicts[0].ResolvedValue != "40" || conflicts[0].ResolvedAt == 0 {
			t.Fatalf("resolved conflict record = %+v", conflicts[0])
		}

		writes := env.fake.writeCallCount()
		sum, err := env.run(s)
		if err != nil {
			t.Fatalf("RunOnce after resolve: %v", err)
		}
		if sum.Pushed != 0 || env.fake.writeCallCount() != writes {
			t.Fatalf("RunOnce after remote resolve wrote again: sum=%+v", sum)
		}
		if pending, _ := env.st.PendingConflicts(); len(pending) != 0 {
			t.Fatalf("pending recreated after resolve: %+v", pending)
		}
		if conflicts, _ := env.st.ListConflicts(10); len(conflicts) != 1 {
			t.Fatalf("conflict log after run = %+v, want no new conflict", conflicts)
		}
	})

	t.Run("resolve local", func(t *testing.T) {
		env, conflictID, _, s := setup(t)
		if _, err := env.run(s); err != nil {
			t.Fatalf("RunOnce: %v", err)
		}
		pending, err := env.st.PendingConflicts()
		if err != nil || len(pending) != 1 {
			t.Fatalf("pending = %+v, %v; want 1", pending, err)
		}
		if err := env.eng.ResolveConflict(context.Background(), pending[0].ID, "local"); err != nil {
			t.Fatalf("ResolveConflict local: %v", err)
		}
		if pos, dur, ok := env.st.Progress(conflictID); !ok || pos != 20 || dur != 100 {
			t.Fatalf("local progress after local resolve = %v/%v ok=%v, want 20/100", pos, dur, ok)
		}
		scrobs := env.fake.scrobbles()
		want := fakeScrobble{media: trakt.Media{MovieTMDB: 501}, action: "pause", progress: 20}
		if len(scrobs) != 1 || scrobs[0] != want {
			t.Fatalf("scrobbles = %+v, want [%+v]", scrobs, want)
		}
		if out := engOutbox(t, env.st); len(out) != 0 {
			t.Fatalf("outbox after resolve = %+v, want empty", out)
		}
		if pending, _ := env.st.PendingConflicts(); len(pending) != 0 {
			t.Fatalf("pending after resolve = %+v, want empty", pending)
		}
		it := env.syncItem("movie:501")
		if it == nil || it.BaseProgress != 20 || it.RemoteProgress != 20 {
			t.Fatalf("sync item after local resolve = %+v, want 20/20", it)
		}
		conflicts, _ := env.st.ListConflicts(10)
		if len(conflicts) == 0 || conflicts[0].Resolution != "local" || conflicts[0].ResolvedValue != "20" {
			t.Fatalf("resolved conflict record = %+v", conflicts)
		}
		writes := env.fake.writeCallCount()
		sum, err := env.run(s)
		if err != nil {
			t.Fatalf("RunOnce after resolve: %v", err)
		}
		if sum.Pushed != 0 || env.fake.writeCallCount() != writes {
			t.Fatalf("RunOnce after local resolve wrote again: sum=%+v writes %d -> %d", sum, writes, env.fake.writeCallCount())
		}
		if pending, _ := env.st.PendingConflicts(); len(pending) != 0 {
			t.Fatalf("pending recreated after resolve: %+v", pending)
		}
	})

	t.Run("policy choices and validation", func(t *testing.T) {
		env, conflictID, _, s := setup(t)
		if _, err := env.run(s); err != nil {
			t.Fatalf("RunOnce: %v", err)
		}
		pending, _ := env.st.PendingConflicts()
		if len(pending) != 1 {
			t.Fatalf("pending = %+v, want 1", pending)
		}
		id := pending[0].ID
		if err := env.eng.ResolveConflict(context.Background(), id, "bogus"); err == nil {
			t.Fatal("ResolveConflict with invalid choice returned nil, want error")
		}
		if err := env.eng.ResolveConflict(context.Background(), 999999, "remote"); err == nil {
			t.Fatal("ResolveConflict with unknown id returned nil, want error")
		}
		// farthest picks the higher percentage: remote 40 > local 20.
		if err := env.eng.ResolveConflict(context.Background(), id, "farthest"); err != nil {
			t.Fatalf("ResolveConflict farthest: %v", err)
		}
		if pos, dur, ok := env.st.Progress(conflictID); !ok || pos != 40 || dur != 100 {
			t.Fatalf("local progress after farthest = %v/%v ok=%v, want 40/100", pos, dur, ok)
		}
		if pending, _ := env.st.PendingConflicts(); len(pending) != 0 {
			t.Fatalf("pending after farthest = %+v, want empty", pending)
		}
	})
}

func TestConflictLogRecordsAutomaticResolution(t *testing.T) {
	env := newEngineEnv(t)
	ids := env.addItems(movieItem("m:601", 601))
	if err := env.st.SetProgress(ids["m:601"], 5, 100); err != nil {
		t.Fatal(err)
	}
	engEnqueue(t, env.st, "movie:601", "progress", "set", 5, 100, ids["m:601"])
	env.fake.setPlayback(trakt.PlaybackEntry{
		ID: 71, Type: "movie", Progress: 10, PausedAt: time.Unix(1_700_000_200, 0), MovieTMDB: 601,
	})

	if _, err := env.run(DefaultSettings()); err != nil {
		t.Fatalf("RunOnce: %v", err)
	}
	conflicts, err := env.st.ListConflicts(10)
	if err != nil {
		t.Fatal(err)
	}
	if len(conflicts) != 1 {
		t.Fatalf("conflicts = %+v, want 1 auto resolution record", conflicts)
	}
	c := conflicts[0]
	if c.Entity != "movie:601" || c.Field != "progress" || c.Resolution != "auto:farthest" || c.ResolvedValue != "10" {
		t.Fatalf("conflict record = %+v, want movie:601 progress auto:farthest resolved 10", c)
	}
	if pos, _, ok := env.st.Progress(ids["m:601"]); !ok || pos != 10 {
		t.Fatalf("local progress after auto resolve = %v ok=%v, want 10", pos, ok)
	}
}

func TestAccountSwitchResetsSyncState(t *testing.T) {
	env := newEngineEnv(t)
	ids := env.addItems(movieItem("m:701", 701))
	id := ids["m:701"]
	if err := env.st.SetItemWatched(id, true); err != nil {
		t.Fatal(err)
	}
	if err := env.st.SetProgress(id, 40, 100); err != nil {
		t.Fatal(err)
	}
	if err := env.st.SetUserRating(id, 8); err != nil {
		t.Fatal(err)
	}
	if err := env.st.UpsertSyncItem(scrape.SyncItem{
		Entity: "movie:701", LocalItemID: id, Kind: "movie", TMDBID: 701,
		BaseWatched: true, BaseWatchedAt: 100, BaseProgress: 40, BaseRating: 8,
		RemoteWatched: true, RemoteWatchedAt: 100, RemoteProgress: 40, RemoteRating: 8,
	}); err != nil {
		t.Fatal(err)
	}
	engEnqueue(t, env.st, "movie:701", "watched", "set", 1, 110, id)
	if _, err := env.st.AddConflict(scrape.ConflictRecord{
		Entity: "movie:701", Field: "progress", LocalValue: "5", RemoteValue: "10",
		LocalAt: 100, RemoteAt: 200, Resolution: "pending",
	}); err != nil {
		t.Fatal(err)
	}
	if err := env.st.SetSyncMeta("last_activities", `{"all":"2026-01-01T00:00:00Z"}`); err != nil {
		t.Fatal(err)
	}
	if err := env.st.SetSyncMeta("last_sync_at", "123"); err != nil {
		t.Fatal(err)
	}
	if err := env.st.SetSyncMeta("last_error", "old failure"); err != nil {
		t.Fatal(err)
	}

	env.fake.setAccountID("acct-2")
	if _, err := env.eng.Preview(context.Background(), DefaultSettings()); !errors.Is(err, ErrInitialSyncPending) {
		t.Fatalf("Preview on account switch: err = %v, want ErrInitialSyncPending", err)
	}
	if it := env.syncItem("movie:701"); it != nil {
		t.Fatalf("old sync item leaked into new account: %+v", it)
	}
	if out := engOutbox(t, env.st); len(out) != 0 {
		t.Fatalf("old outbox leaked into new account: %+v", out)
	}
	if conflicts, _ := env.st.ListConflicts(10); len(conflicts) != 0 {
		t.Fatalf("old conflicts leaked into new account: %+v", conflicts)
	}
	for _, k := range []string{"last_activities", "last_sync_at", "last_error"} {
		if v, _ := env.st.SyncMeta(k); v != "" {
			t.Fatalf("old meta %s = %q, want cleared", k, v)
		}
	}
	if v, _ := env.st.SyncMeta("first_sync_done"); v != "0" {
		t.Fatalf("first_sync_done = %q, want 0", v)
	}
	kv, err := env.st.Settings()
	if err != nil {
		t.Fatal(err)
	}
	if kv["trakt.account_id"] != "acct-2" {
		t.Fatalf("trakt.account_id = %q, want acct-2", kv["trakt.account_id"])
	}
	if n := env.fake.writeCallCount(); n != 0 {
		t.Fatalf("remote write calls = %d, want 0", n)
	}
	// Local library state survives the reset.
	if w := engWatch(t, env.st, id); !w.Watched {
		t.Fatalf("local watched lost after account switch: %+v", w)
	}
	if pos, dur, ok := env.st.Progress(id); !ok || pos != 40 || dur != 100 {
		t.Fatalf("local progress lost after account switch: %v/%v ok=%v", pos, dur, ok)
	}
	if r, _ := env.st.UserRating(id); r != 8 {
		t.Fatalf("local rating lost after account switch: %d", r)
	}
	status := env.eng.Status()
	if !status.NeedsInitialSync || status.FirstSyncDone || status.Pending != 0 || status.PendingConflicts != 0 {
		t.Fatalf("Status() = %+v, want clean needs-initial", status)
	}

	// The new account starts from a fresh preview; nothing from the old baseline.
	env.fake.setHistory(trakt.HistoryEvent{Type: "movie", MovieTMDB: 702, PlayedAt: time.Unix(1_700_000_500, 0)})
	env.addItems(movieItem("m:702", 702))
	pv, err := env.eng.Preview(context.Background(), DefaultSettings())
	if err != nil {
		t.Fatalf("Preview for new account: %v", err)
	}
	if pv.WatchedRemote != 1 || pv.WatchedLocal != 1 {
		t.Fatalf("Preview new account = %+v, want WatchedRemote=1 WatchedLocal=1", pv)
	}
	if err := env.eng.ConfirmInitial(context.Background(), DefaultSettings()); err != nil {
		t.Fatalf("ConfirmInitial for new account: %v", err)
	}
	if v, _ := env.st.SyncMeta("first_sync_done"); v != "1" {
		t.Fatalf("first_sync_done = %q, want 1", v)
	}
}

func TestDisconnectClearsSyncMetadata(t *testing.T) {
	env := newEngineEnv(t)
	ids := env.addItems(movieItem("m:801", 801))
	id := ids["m:801"]
	if err := env.st.SetItemWatched(id, true); err != nil {
		t.Fatal(err)
	}
	if err := env.st.SetProgress(id, 25, 100); err != nil {
		t.Fatal(err)
	}
	if err := env.st.SetUserRating(id, 8); err != nil {
		t.Fatal(err)
	}
	if err := env.st.SetSettings(map[string]string{
		"trakt.client_id": "cid", "trakt.refresh": "refresh-token",
	}); err != nil {
		t.Fatal(err)
	}
	if err := env.st.UpsertSyncItem(scrape.SyncItem{
		Entity: "movie:801", LocalItemID: id, Kind: "movie", TMDBID: 801,
		BaseWatched: true, BaseWatchedAt: 100, BaseProgress: 25, BaseRating: 8,
	}); err != nil {
		t.Fatal(err)
	}
	engEnqueue(t, env.st, "movie:801", "watched", "set", 1, 110, id)
	if _, err := env.st.AddConflict(scrape.ConflictRecord{
		Entity: "movie:801", Field: "rating", LocalValue: "8", RemoteValue: "9",
		LocalAt: 100, RemoteAt: 200, Resolution: "pending",
	}); err != nil {
		t.Fatal(err)
	}
	if err := env.st.SetSyncMeta("last_activities", `{"all":"2026-01-01T00:00:00Z"}`); err != nil {
		t.Fatal(err)
	}
	if err := env.st.SetSyncMeta("last_sync_at", "123"); err != nil {
		t.Fatal(err)
	}

	if err := env.eng.ResetAll(); err != nil {
		t.Fatalf("ResetAll: %v", err)
	}
	if meta := metaKeys(t, env.st); !mapsEqual(meta, map[string]string{
		"first_sync_done": "", "last_activities": "", "last_sync_at": "", "last_error": "",
		"backoff_failures": "", "next_retry_at": "", "device_id": "", "trakt_account_id": "",
	}) {
		t.Fatalf("sync meta after ResetAll = %v, want empty", meta)
	}
	if items, err := env.st.ListSyncItems(); err != nil || len(items) != 0 {
		t.Fatalf("sync items after ResetAll = %+v, %v", items, err)
	}
	if out := engOutbox(t, env.st); len(out) != 0 {
		t.Fatalf("outbox after ResetAll = %+v, want empty", out)
	}
	if conflicts, _ := env.st.ListConflicts(10); len(conflicts) != 0 {
		t.Fatalf("conflicts after ResetAll = %+v, want empty", conflicts)
	}
	if backfill, _ := env.st.ListBackfill(); len(backfill) != 0 {
		t.Fatalf("backfill after ResetAll = %+v, want empty", backfill)
	}
	status := env.eng.Status()
	if !status.NeedsInitialSync || status.FirstSyncDone || status.Pending != 0 ||
		status.PendingConflicts != 0 || status.LastSyncAt != 0 || status.LastError != "" {
		t.Fatalf("Status() after ResetAll = %+v, want clean needs-initial", status)
	}
	// Local media state and user ratings survive; credentials survive too.
	if w := engWatch(t, env.st, id); !w.Watched {
		t.Fatalf("local watched lost after disconnect: %+v", w)
	}
	if pos, dur, ok := env.st.Progress(id); !ok || pos != 25 || dur != 100 {
		t.Fatalf("local progress lost after disconnect: %v/%v ok=%v", pos, dur, ok)
	}
	if r, _ := env.st.UserRating(id); r != 8 {
		t.Fatalf("local rating lost after disconnect: %d", r)
	}
	kv, err := env.st.Settings()
	if err != nil {
		t.Fatal(err)
	}
	if kv["trakt.client_id"] != "cid" || kv["trakt.refresh"] != "refresh-token" {
		t.Fatalf("credentials lost after disconnect: %v", kv)
	}

	// Reconnect (same account): the next run must ask for initial confirmation again.
	if err := env.st.SetSettings(map[string]string{"trakt.account_id": ""}); err != nil {
		t.Fatal(err)
	}
	if _, err := env.run(DefaultSettings()); !errors.Is(err, ErrInitialSyncPending) {
		t.Fatalf("RunOnce after reconnect: err = %v, want ErrInitialSyncPending", err)
	}
	if err := env.eng.ConfirmInitial(context.Background(), DefaultSettings()); err != nil {
		t.Fatalf("ConfirmInitial after reconnect: %v", err)
	}
	if v, _ := env.st.SyncMeta("first_sync_done"); v != "1" {
		t.Fatalf("first_sync_done = %q, want 1", v)
	}
}

func TestResolveConflictWatchedAndRating(t *testing.T) {
	t.Run("rating remote", func(t *testing.T) {
		env := newEngineEnv(t)
		ids := env.addItems(movieItem("m:901", 901))
		if err := env.st.SetUserRating(ids["m:901"], 8); err != nil {
			t.Fatal(err)
		}
		engEnqueue(t, env.st, "movie:901", "rating", "set", 8, 100, ids["m:901"])
		env.fake.setRatings(trakt.RatingItem{
			Type: "movie", MovieTMDB: 901, Rating: 9, RatedAt: time.Unix(1_700_000_200, 0),
		})
		s := DefaultSettings()
		s.Rating = RatingAsk
		if _, err := env.run(s); err != nil {
			t.Fatalf("RunOnce: %v", err)
		}
		pending, err := env.st.PendingConflicts()
		if err != nil || len(pending) != 1 || pending[0].Field != "rating" {
			t.Fatalf("pending = %+v, %v; want one rating conflict", pending, err)
		}
		if err := env.eng.ResolveConflict(context.Background(), pending[0].ID, "remote"); err != nil {
			t.Fatalf("ResolveConflict: %v", err)
		}
		if got, _ := env.st.UserRating(ids["m:901"]); got != 9 {
			t.Fatalf("local rating = %d, want 9", got)
		}
		it := env.syncItem("movie:901")
		if it == nil || it.BaseRating != 9 || it.RemoteRating != 9 {
			t.Fatalf("sync item = %+v, want rating 9/9", it)
		}
		if pending, _ := env.st.PendingConflicts(); len(pending) != 0 {
			t.Fatalf("pending after resolve = %+v, want empty", pending)
		}
		writes := env.fake.writeCallCount()
		if _, err := env.run(s); err != nil {
			t.Fatalf("RunOnce after resolve: %v", err)
		}
		if env.fake.writeCallCount() != writes {
			t.Fatalf("RunOnce after resolve wrote again")
		}
	})

	t.Run("rating local", func(t *testing.T) {
		env := newEngineEnv(t)
		ids := env.addItems(movieItem("m:902", 902))
		if err := env.st.SetUserRating(ids["m:902"], 8); err != nil {
			t.Fatal(err)
		}
		engEnqueue(t, env.st, "movie:902", "rating", "set", 8, 100, ids["m:902"])
		env.fake.setRatings(trakt.RatingItem{
			Type: "movie", MovieTMDB: 902, Rating: 9, RatedAt: time.Unix(1_700_000_200, 0),
		})
		s := DefaultSettings()
		s.Rating = RatingAsk
		if _, err := env.run(s); err != nil {
			t.Fatalf("RunOnce: %v", err)
		}
		pending, _ := env.st.PendingConflicts()
		if len(pending) != 1 {
			t.Fatalf("pending = %+v, want 1", pending)
		}
		if err := env.eng.ResolveConflict(context.Background(), pending[0].ID, "local"); err != nil {
			t.Fatalf("ResolveConflict: %v", err)
		}
		sets := env.fake.setRatingCalls()
		if len(sets) != 1 || len(sets[0]) != 1 || sets[0][0].MovieTMDB != 902 || sets[0][0].Rating != 8 {
			t.Fatalf("SetRatings = %+v, want movie 902 rating 8", sets)
		}
		it := env.syncItem("movie:902")
		if it == nil || it.BaseRating != 8 || it.RemoteRating != 8 {
			t.Fatalf("sync item = %+v, want rating 8/8", it)
		}
		if pending, _ := env.st.PendingConflicts(); len(pending) != 0 {
			t.Fatalf("pending after resolve = %+v, want empty", pending)
		}
	})

	t.Run("watched local clear", func(t *testing.T) {
		env := newEngineEnv(t)
		ids := env.addItems(movieItem("m:903", 903))
		engEnqueue(t, env.st, "movie:903", "watched", "clear", 0, 100, ids["m:903"])
		env.fake.setHistory(trakt.HistoryEvent{Type: "movie", MovieTMDB: 903, PlayedAt: time.Unix(1_700_000_200, 0)})
		s := DefaultSettings()
		s.Watched = WatchedAsk
		if _, err := env.run(s); err != nil {
			t.Fatalf("RunOnce: %v", err)
		}
		pending, _ := env.st.PendingConflicts()
		if len(pending) != 1 || pending[0].Field != "watched" {
			t.Fatalf("pending = %+v, want one watched conflict", pending)
		}
		if w := engWatch(t, env.st, ids["m:903"]); w.Watched {
			t.Fatalf("local watched changed while pending: %+v", w)
		}
		if err := env.eng.ResolveConflict(context.Background(), pending[0].ID, "local"); err != nil {
			t.Fatalf("ResolveConflict: %v", err)
		}
		removes := env.fake.removeHistories()
		if len(removes) != 1 || len(removes[0].Movies) != 1 || removes[0].Movies[0] != 903 {
			t.Fatalf("RemoveHistory = %+v, want movie 903 removed", removes)
		}
		it := env.syncItem("movie:903")
		if it == nil || it.BaseWatched || it.RemoteWatched || it.BaseWatchedAt != 0 {
			t.Fatalf("sync item = %+v, want unwatched baseline", it)
		}
		if pending, _ := env.st.PendingConflicts(); len(pending) != 0 {
			t.Fatalf("pending after resolve = %+v, want empty", pending)
		}
	})

	t.Run("watched remote", func(t *testing.T) {
		env := newEngineEnv(t)
		ids := env.addItems(movieItem("m:904", 904))
		engEnqueue(t, env.st, "movie:904", "watched", "clear", 0, 100, ids["m:904"])
		env.fake.setHistory(trakt.HistoryEvent{Type: "movie", MovieTMDB: 904, PlayedAt: time.Unix(1_700_000_200, 0)})
		s := DefaultSettings()
		s.Watched = WatchedAsk
		if _, err := env.run(s); err != nil {
			t.Fatalf("RunOnce: %v", err)
		}
		pending, _ := env.st.PendingConflicts()
		if len(pending) != 1 {
			t.Fatalf("pending = %+v, want 1", pending)
		}
		if err := env.eng.ResolveConflict(context.Background(), pending[0].ID, "remote"); err != nil {
			t.Fatalf("ResolveConflict: %v", err)
		}
		if w := engWatch(t, env.st, ids["m:904"]); !w.Watched {
			t.Fatalf("local watched = %+v, want watched", w)
		}
		it := env.syncItem("movie:904")
		if it == nil || !it.BaseWatched || !it.RemoteWatched || it.RemoteWatchedAt != 1_700_000_200 {
			t.Fatalf("sync item = %+v, want watched baseline at remote time", it)
		}
		if pending, _ := env.st.PendingConflicts(); len(pending) != 0 {
			t.Fatalf("pending after resolve = %+v, want empty", pending)
		}
	})
}

func TestConfirmInitialLocalTimestamps(t *testing.T) {
	t.Run("rating remote newer wins latest", func(t *testing.T) {
		env := initialEnv(t)
		ids := env.addItems(movieItem("m:1001", 1001))
		if err := env.st.SetUserRating(ids["m:1001"], 8); err != nil {
			t.Fatal(err)
		}
		ratedAt := time.Now().Add(time.Hour)
		env.fake.setRatings(trakt.RatingItem{
			Type: "movie", MovieTMDB: 1001, Rating: 9, RatedAt: ratedAt,
		})
		if err := env.eng.ConfirmInitial(context.Background(), DefaultSettings()); err != nil {
			t.Fatalf("ConfirmInitial: %v", err)
		}
		if r, _ := env.st.UserRating(ids["m:1001"]); r != 9 {
			t.Fatalf("local rating = %d, want remote 9 (newer rated_at)", r)
		}
		if sets := env.fake.setRatingCalls(); len(sets) != 0 {
			t.Fatalf("SetRatings = %+v, want no push when remote wins", sets)
		}
		it := env.syncItem("movie:1001")
		if it == nil || it.BaseRating != 9 || it.RemoteRating != 9 {
			t.Fatalf("sync item = %+v, want rating 9/9", it)
		}
		conflicts, err := env.st.ListConflicts(10)
		if err != nil || len(conflicts) != 1 || conflicts[0].Resolution != "auto:latest" ||
			conflicts[0].ResolvedValue != "9" || conflicts[0].LocalAt <= 0 || conflicts[0].RemoteAt != ratedAt.Unix() {
			t.Fatalf("conflicts = %+v, %v; want auto:latest resolved 9 with real local time", conflicts, err)
		}
	})

	t.Run("rating local newer wins latest", func(t *testing.T) {
		env := initialEnv(t)
		ids := env.addItems(movieItem("m:1002", 1002))
		if err := env.st.SetUserRating(ids["m:1002"], 8); err != nil {
			t.Fatal(err)
		}
		env.fake.setRatings(trakt.RatingItem{
			Type: "movie", MovieTMDB: 1002, Rating: 9, RatedAt: time.Now().Add(-time.Hour),
		})
		if err := env.eng.ConfirmInitial(context.Background(), DefaultSettings()); err != nil {
			t.Fatalf("ConfirmInitial: %v", err)
		}
		if r, _ := env.st.UserRating(ids["m:1002"]); r != 8 {
			t.Fatalf("local rating = %d, want local 8", r)
		}
		sets := env.fake.setRatingCalls()
		if len(sets) != 1 || len(sets[0]) != 1 || sets[0][0].MovieTMDB != 1002 || sets[0][0].Rating != 8 {
			t.Fatalf("SetRatings = %+v, want local rating 8 pushed", sets)
		}
		it := env.syncItem("movie:1002")
		if it == nil || it.BaseRating != 8 || it.RemoteRating != 8 {
			t.Fatalf("sync item = %+v, want rating 8/8", it)
		}
		conflicts, _ := env.st.ListConflicts(10)
		if len(conflicts) != 1 || conflicts[0].Resolution != "auto:latest" || conflicts[0].ResolvedValue != "8" {
			t.Fatalf("conflicts = %+v, want auto:latest resolved 8", conflicts)
		}
	})

	t.Run("progress latest remote newer wins", func(t *testing.T) {
		env := initialEnv(t)
		ids := env.addItems(movieItem("m:1003", 1003))
		if err := env.st.SetProgress(ids["m:1003"], 20, 100); err != nil {
			t.Fatal(err)
		}
		pausedAt := time.Now().Add(time.Hour)
		env.fake.setPlayback(trakt.PlaybackEntry{
			ID: 101, Type: "movie", Progress: 40, PausedAt: pausedAt, MovieTMDB: 1003,
		})
		s := DefaultSettings()
		s.Progress = ProgressLatest
		if err := env.eng.ConfirmInitial(context.Background(), s); err != nil {
			t.Fatalf("ConfirmInitial: %v", err)
		}
		if pos, dur, ok := env.st.Progress(ids["m:1003"]); !ok || pos != 40 || dur != 100 {
			t.Fatalf("local progress = %v/%v ok=%v, want remote 40/100", pos, dur, ok)
		}
		if scrobs := env.fake.scrobbles(); len(scrobs) != 0 {
			t.Fatalf("scrobbles = %+v, want none when remote wins", scrobs)
		}
		it := env.syncItem("movie:1003")
		if it == nil || it.BaseProgress != 40 || it.RemoteProgress != 40 {
			t.Fatalf("sync item = %+v, want progress 40/40", it)
		}
		conflicts, _ := env.st.ListConflicts(10)
		if len(conflicts) != 1 || conflicts[0].Resolution != "auto:latest" ||
			conflicts[0].ResolvedValue != "40" || conflicts[0].LocalAt <= 0 || conflicts[0].RemoteAt != pausedAt.Unix() {
			t.Fatalf("conflicts = %+v, want auto:latest resolved 40", conflicts)
		}
	})

	t.Run("progress latest local newer wins", func(t *testing.T) {
		env := initialEnv(t)
		ids := env.addItems(movieItem("m:1004", 1004))
		if err := env.st.SetProgress(ids["m:1004"], 20, 100); err != nil {
			t.Fatal(err)
		}
		env.fake.setPlayback(trakt.PlaybackEntry{
			ID: 102, Type: "movie", Progress: 40, PausedAt: time.Now().Add(-time.Hour), MovieTMDB: 1004,
		})
		s := DefaultSettings()
		s.Progress = ProgressLatest
		if err := env.eng.ConfirmInitial(context.Background(), s); err != nil {
			t.Fatalf("ConfirmInitial: %v", err)
		}
		if pos, dur, ok := env.st.Progress(ids["m:1004"]); !ok || pos != 20 || dur != 100 {
			t.Fatalf("local progress = %v/%v ok=%v, want local 20/100", pos, dur, ok)
		}
		scrobs := env.fake.scrobbles()
		want := fakeScrobble{media: trakt.Media{MovieTMDB: 1004}, action: "pause", progress: 20}
		if len(scrobs) != 1 || scrobs[0] != want {
			t.Fatalf("scrobbles = %+v, want [%+v]", scrobs, want)
		}
		it := env.syncItem("movie:1004")
		if it == nil || it.BaseProgress != 20 || it.RemoteProgress != 20 {
			t.Fatalf("sync item = %+v, want progress 20/20", it)
		}
		conflicts, _ := env.st.ListConflicts(10)
		if len(conflicts) != 1 || conflicts[0].Resolution != "auto:latest" || conflicts[0].ResolvedValue != "20" {
			t.Fatalf("conflicts = %+v, want auto:latest resolved 20", conflicts)
		}
	})
}

func TestConfirmInitialFetchesCursorBeforeSnapshots(t *testing.T) {
	env := initialEnv(t)
	env.addItems(movieItem("m:1101", 1101))
	env.fake.setHistory(trakt.HistoryEvent{Type: "movie", MovieTMDB: 1101, PlayedAt: time.Unix(1_700_000_100, 0)})
	rec := &orderRemote{Remote: env.fake}
	env.rebuildEngineWithRemote(rec)

	if err := env.eng.ConfirmInitial(context.Background(), DefaultSettings()); err != nil {
		t.Fatalf("ConfirmInitial: %v", err)
	}
	calls := rec.calls()
	if len(calls) < 5 || calls[0] != "account" || calls[1] != "last_activities" {
		t.Fatalf("call order = %v, want account then last_activities first", calls)
	}
	pos := map[string]int{}
	for i, c := range calls {
		if _, exists := pos[c]; !exists {
			pos[c] = i
		}
	}
	for _, snap := range []string{"history", "playback", "ratings"} {
		if p, ok := pos[snap]; !ok || p < pos["last_activities"] {
			t.Fatalf("call order = %v, want %s after last_activities", calls, snap)
		}
	}
	if env.fake.readSummary().lastActivitiesCalls != 1 {
		t.Fatalf("last_activities calls = %d, want 1", env.fake.readSummary().lastActivitiesCalls)
	}
	meta, _ := env.st.SyncMeta("last_activities")
	if meta == "" {
		t.Fatal("last_activities cursor not stored")
	}
}

func TestResolveConflictStaleOutbox(t *testing.T) {
	env := newEngineEnv(t)
	ids := env.addItems(movieItem("m:1201", 1201))
	id := ids["m:1201"]
	if err := env.st.SetProgress(id, 20, 100); err != nil {
		t.Fatal(err)
	}
	engEnqueue(t, env.st, "movie:1201", "progress", "set", 20, 100, id)
	env.fake.setPlayback(trakt.PlaybackEntry{
		ID: 111, Type: "movie", Progress: 40, PausedAt: time.Unix(1_700_000_200, 0), MovieTMDB: 1201,
	})
	s := DefaultSettings()
	s.Progress = ProgressAsk
	if _, err := env.run(s); err != nil {
		t.Fatalf("RunOnce: %v", err)
	}
	pending, err := env.st.PendingConflicts()
	if err != nil || len(pending) != 1 {
		t.Fatalf("pending = %+v, %v; want 1", pending, err)
	}
	idConflict := pending[0].ID
	itemBefore := env.syncItem("movie:1201")
	if itemBefore == nil {
		t.Fatal("sync item missing before stale check")
	}

	// A newer local edit lands while the conflict is pending.
	if err := env.st.SetProgress(id, 50, 100); err != nil {
		t.Fatal(err)
	}
	engEnqueue(t, env.st, "movie:1201", "progress", "set", 50, 200, id)

	if err := env.eng.ResolveConflict(context.Background(), idConflict, "remote"); !errors.Is(err, ErrConflictStale) {
		t.Fatalf("ResolveConflict with newer outbox: err = %v, want ErrConflictStale", err)
	}
	out := engOutbox(t, env.st)
	if len(out) != 1 || out[0].Value != 50 || out[0].ChangedAt != 200 {
		t.Fatalf("outbox after stale resolve = %+v, want newer 50@200 retained", out)
	}
	if pos, dur, ok := env.st.Progress(id); !ok || pos != 50 || dur != 100 {
		t.Fatalf("local progress after stale resolve = %v/%v ok=%v, want untouched 50/100", pos, dur, ok)
	}
	if pending, _ := env.st.PendingConflicts(); len(pending) != 1 || pending[0].ID != idConflict {
		t.Fatalf("pending after stale resolve = %+v, want original still pending", pending)
	}
	itemAfter := env.syncItem("movie:1201")
	if itemAfter == nil || *itemAfter != *itemBefore {
		t.Fatalf("sync item changed by stale resolve: before=%+v after=%+v", itemBefore, itemAfter)
	}
	if n := env.fake.writeCallCount(); n != 0 {
		t.Fatalf("remote writes after stale resolve = %d, want 0", n)
	}

	// Same/older timestamp but mismatched local value is stale as well.
	engEnqueue(t, env.st, "movie:1201", "progress", "set", 60, 50, id)
	if err := env.eng.ResolveConflict(context.Background(), idConflict, "local"); !errors.Is(err, ErrConflictStale) {
		t.Fatalf("ResolveConflict with mismatched value: err = %v, want ErrConflictStale", err)
	}
	if out := engOutbox(t, env.st); len(out) != 1 || out[0].Value != 60 || out[0].ChangedAt != 50 {
		t.Fatalf("outbox after mismatched resolve = %+v, want 60@50 retained", out)
	}
	if pending, _ := env.st.PendingConflicts(); len(pending) != 1 {
		t.Fatalf("pending after mismatched resolve = %+v, want still pending", pending)
	}
	if n := env.fake.writeCallCount(); n != 0 {
		t.Fatalf("remote writes after mismatched resolve = %d, want 0", n)
	}
}

// TestPendingConflictSupersededByNewerLocalChange: a pending ask conflict is
// tied to the outbox row that produced it. A newer local edit supersedes the
// old pending record; the old id can no longer resolve, while the new pending
// record resolves and converges. A deleted outbox also makes resolution stale.
func TestPendingConflictSupersededByNewerLocalChange(t *testing.T) {
	t.Run("progress", func(t *testing.T) {
		env := newEngineEnv(t)
		ids := env.addItems(movieItem("m:1701", 1701))
		id := ids["m:1701"]
		if err := env.st.SetProgress(id, 20, 100); err != nil {
			t.Fatal(err)
		}
		engEnqueue(t, env.st, "movie:1701", "progress", "set", 20, 100, id)
		env.fake.setPlayback(trakt.PlaybackEntry{
			ID: 401, Type: "movie", Progress: 40, PausedAt: time.Unix(1_700_000_200, 0), MovieTMDB: 1701,
		})
		s := DefaultSettings()
		s.Progress = ProgressAsk
		if _, err := env.run(s); err != nil {
			t.Fatalf("RunOnce: %v", err)
		}
		pending, err := env.st.PendingConflicts()
		if err != nil || len(pending) != 1 || pending[0].LocalValue != "20" || pending[0].LocalAt != 100 {
			t.Fatalf("pending = %+v, %v; want one progress conflict 20@100", pending, err)
		}
		oldID := pending[0].ID

		// Local changes again while the first conflict is pending.
		if err := env.st.SetProgress(id, 50, 100); err != nil {
			t.Fatal(err)
		}
		engEnqueue(t, env.st, "movie:1701", "progress", "set", 50, 200, id)
		if _, err := env.run(s); err != nil {
			t.Fatalf("RunOnce after local edit: %v", err)
		}
		pending, err = env.st.PendingConflicts()
		if err != nil || len(pending) != 1 {
			t.Fatalf("pending after local edit = %+v, %v; want 1", pending, err)
		}
		newRec := pending[0]
		if newRec.ID == oldID || newRec.LocalValue != "50" || newRec.LocalAt != 200 {
			t.Fatalf("new pending = %+v, want new record for 50@200 (old id %d)", newRec, oldID)
		}
		all, err := env.st.ListConflicts(10)
		if err != nil {
			t.Fatal(err)
		}
		oldResolution := ""
		for _, rec := range all {
			if rec.ID == oldID {
				oldResolution = rec.Resolution
			}
		}
		if oldResolution != "superseded" {
			t.Fatalf("old conflict resolution = %q, want superseded (all %+v)", oldResolution, all)
		}
		if st := env.eng.Status(); st.PendingConflicts != 1 {
			t.Fatalf("Status.PendingConflicts = %d, want 1", st.PendingConflicts)
		}

		itemBefore := env.syncItem("movie:1701")
		// Resolving the superseded conflict is stale and must not write.
		if err := env.eng.ResolveConflict(context.Background(), oldID, "remote"); !errors.Is(err, ErrConflictStale) {
			t.Fatalf("resolve old conflict: err = %v, want ErrConflictStale", err)
		}
		if pos, dur, ok := env.st.Progress(id); !ok || pos != 50 || dur != 100 {
			t.Fatalf("local progress after stale resolve = %v/%v ok=%v, want 50/100", pos, dur, ok)
		}
		if got := env.syncItem("movie:1701"); got == nil || *got != *itemBefore {
			t.Fatalf("sync item changed by stale resolve: before=%+v after=%+v", itemBefore, got)
		}
		if n := env.fake.writeCallCount(); n != 0 {
			t.Fatalf("remote writes after stale resolve = %d, want 0", n)
		}

		// Resolving the current conflict works and converges.
		if err := env.eng.ResolveConflict(context.Background(), newRec.ID, "local"); err != nil {
			t.Fatalf("resolve new conflict: %v", err)
		}
		if pending, _ := env.st.PendingConflicts(); len(pending) != 0 {
			t.Fatalf("pending after resolve = %+v, want empty", pending)
		}
		scrobs := env.fake.scrobbles()
		if len(scrobs) != 1 || scrobs[0].progress != 50 {
			t.Fatalf("scrobbles = %+v, want one pause at 50", scrobs)
		}
		it := env.syncItem("movie:1701")
		if it == nil || it.BaseProgress != 50 || it.RemoteProgress != 50 {
			t.Fatalf("sync item = %+v, want baseline/remote 50", it)
		}
		writes := env.fake.writeCallCount()
		if _, err := env.run(s); err != nil {
			t.Fatalf("RunOnce after resolve: %v", err)
		}
		if env.fake.writeCallCount() != writes {
			t.Fatal("RunOnce after resolve wrote again")
		}
	})

	t.Run("rating superseded and outbox deleted stale", func(t *testing.T) {
		env := newEngineEnv(t)
		ids := env.addItems(movieItem("m:1702", 1702), movieItem("m:1703", 1703))
		id := ids["m:1702"]
		if err := env.st.SetUserRating(id, 8); err != nil {
			t.Fatal(err)
		}
		engEnqueue(t, env.st, "movie:1702", "rating", "set", 8, 100, id)
		env.fake.setRatings(trakt.RatingItem{
			Type: "movie", MovieTMDB: 1702, Rating: 9, RatedAt: time.Unix(1_700_000_200, 0),
		})
		s := DefaultSettings()
		s.Rating = RatingAsk
		if _, err := env.run(s); err != nil {
			t.Fatalf("RunOnce: %v", err)
		}
		pending, err := env.st.PendingConflicts()
		if err != nil || len(pending) != 1 || pending[0].Field != "rating" {
			t.Fatalf("pending = %+v, %v; want one rating conflict", pending, err)
		}
		oldID := pending[0].ID

		// Newer local rating.
		if err := env.st.SetUserRating(id, 5); err != nil {
			t.Fatal(err)
		}
		engEnqueue(t, env.st, "movie:1702", "rating", "set", 5, 300, id)
		if _, err := env.run(s); err != nil {
			t.Fatalf("RunOnce after local rating change: %v", err)
		}
		pending, err = env.st.PendingConflicts()
		if err != nil || len(pending) != 1 || pending[0].ID == oldID || pending[0].LocalValue != "5" {
			t.Fatalf("pending after rating change = %+v, %v; want new pending for 5", pending, err)
		}
		if err := env.eng.ResolveConflict(context.Background(), oldID, "remote"); !errors.Is(err, ErrConflictStale) {
			t.Fatalf("resolve superseded rating: err = %v, want ErrConflictStale", err)
		}
		if got, _ := env.st.UserRating(id); got != 5 {
			t.Fatalf("local rating after stale resolve = %d, want 5", got)
		}
		if n := env.fake.writeCallCount(); n != 0 {
			t.Fatalf("remote writes after stale rating resolve = %d, want 0", n)
		}
		if err := env.eng.ResolveConflict(context.Background(), pending[0].ID, "local"); err != nil {
			t.Fatalf("resolve new rating: %v", err)
		}
		sets := env.fake.setRatingCalls()
		if len(sets) != 1 || len(sets[0]) != 1 || sets[0][0].Rating != 5 {
			t.Fatalf("SetRatings = %+v, want rating 5", sets)
		}

		// A pending conflict whose outbox row was deleted is stale too.
		id3 := ids["m:1703"]
		if err := env.st.SetProgress(id3, 20, 100); err != nil {
			t.Fatal(err)
		}
		engEnqueue(t, env.st, "movie:1703", "progress", "set", 20, 100, id3)
		env.fake.setPlayback(trakt.PlaybackEntry{
			ID: 402, Type: "movie", Progress: 40, PausedAt: time.Unix(1_700_000_200, 0), MovieTMDB: 1703,
		})
		env.fake.bumpLastActivities(time.Second)
		s.Progress = ProgressAsk
		if _, err := env.run(s); err != nil {
			t.Fatalf("RunOnce progress: %v", err)
		}
		pending, _ = env.st.PendingConflicts()
		var progressRec *scrape.ConflictRecord
		for i := range pending {
			if pending[i].Entity == "movie:1703" {
				progressRec = &pending[i]
			}
		}
		if progressRec == nil {
			t.Fatalf("missing progress pending for 1703: %+v", pending)
		}
		if err := env.st.DeleteOutbox("movie:1703", "progress"); err != nil {
			t.Fatal(err)
		}
		writes := env.fake.writeCallCount()
		itemBefore := env.syncItem("movie:1703")
		if err := env.eng.ResolveConflict(context.Background(), progressRec.ID, "remote"); !errors.Is(err, ErrConflictStale) {
			t.Fatalf("resolve with deleted outbox: err = %v, want ErrConflictStale", err)
		}
		if pos, dur, ok := env.st.Progress(id3); !ok || pos != 20 || dur != 100 {
			t.Fatalf("local progress after deleted-outbox stale = %v/%v ok=%v, want 20/100", pos, dur, ok)
		}
		if got := env.syncItem("movie:1703"); got == nil || *got != *itemBefore {
			t.Fatalf("sync item changed by deleted-outbox stale: before=%+v after=%+v", itemBefore, got)
		}
		if env.fake.writeCallCount() != writes {
			t.Fatal("deleted-outbox stale resolve wrote to remote")
		}
	})
}

func TestResetAllWaitsForInflightSync(t *testing.T) {
	env := newEngineEnv(t)
	ids := env.addItems(movieItem("m:1301", 1301))
	env.fake.setHistory(trakt.HistoryEvent{Type: "movie", MovieTMDB: 1301, PlayedAt: time.Unix(1_700_000_100, 0)})
	entered := make(chan struct{})
	gate := make(chan struct{})
	env.fake.mu.Lock()
	env.fake.enteredLastActs = entered
	env.fake.blockLastActs = gate
	env.fake.mu.Unlock()

	runDone := make(chan error, 1)
	go func() {
		_, err := env.run(DefaultSettings())
		runDone <- err
	}()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("RunOnce did not reach LastActivities")
	}

	resetStarted := make(chan struct{})
	resetDone := make(chan error, 1)
	go func() {
		close(resetStarted)
		resetDone <- env.eng.ResetAll()
	}()
	<-resetStarted
	select {
	case err := <-resetDone:
		t.Fatalf("ResetAll returned before in-flight RunOnce finished: %v", err)
	case <-time.After(100 * time.Millisecond):
	}

	close(gate)
	select {
	case err := <-runDone:
		if err != nil {
			t.Fatalf("RunOnce: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("RunOnce did not finish")
	}
	select {
	case err := <-resetDone:
		if err != nil {
			t.Fatalf("ResetAll: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("ResetAll did not finish after RunOnce")
	}

	if items, err := env.st.ListSyncItems(); err != nil || len(items) != 0 {
		t.Fatalf("sync items after ResetAll = %+v, %v; want empty", items, err)
	}
	if meta := metaKeys(t, env.st); !mapsEqual(meta, map[string]string{
		"first_sync_done": "", "last_activities": "", "last_sync_at": "", "last_error": "",
		"backoff_failures": "", "next_retry_at": "", "device_id": "", "trakt_account_id": "",
	}) {
		t.Fatalf("sync meta after ResetAll = %v, want empty", meta)
	}
	if out := engOutbox(t, env.st); len(out) != 0 {
		t.Fatalf("outbox after ResetAll = %+v, want empty", out)
	}
	if w := engWatch(t, env.st, ids["m:1301"]); !w.Watched {
		t.Fatalf("local watched from finished run lost: %+v", w)
	}
	status := env.eng.Status()
	if status.Syncing || !status.NeedsInitialSync || status.FirstSyncDone {
		t.Fatalf("Status() after ResetAll = %+v, want not syncing and needs initial", status)
	}
}

func TestResolveConflictChecksAccount(t *testing.T) {
	env := newEngineEnv(t)
	ids := env.addItems(movieItem("m:1401", 1401))
	id := ids["m:1401"]
	if err := env.st.SetProgress(id, 20, 100); err != nil {
		t.Fatal(err)
	}
	engEnqueue(t, env.st, "movie:1401", "progress", "set", 20, 100, id)
	env.fake.setPlayback(trakt.PlaybackEntry{
		ID: 121, Type: "movie", Progress: 40, PausedAt: time.Unix(1_700_000_200, 0), MovieTMDB: 1401,
	})
	s := DefaultSettings()
	s.Progress = ProgressAsk
	if _, err := env.run(s); err != nil {
		t.Fatalf("RunOnce: %v", err)
	}
	pending, err := env.st.PendingConflicts()
	if err != nil || len(pending) != 1 {
		t.Fatalf("pending = %+v, %v; want 1", pending, err)
	}

	env.fake.setAccountID("acct-2")
	if err := env.eng.ResolveConflict(context.Background(), pending[0].ID, "remote"); !errors.Is(err, ErrInitialSyncPending) {
		t.Fatalf("ResolveConflict after account switch: err = %v, want ErrInitialSyncPending", err)
	}
	if pending, _ := env.st.PendingConflicts(); len(pending) != 0 {
		t.Fatalf("old account pending conflicts survived switch: %+v", pending)
	}
	if it := env.syncItem("movie:1401"); it != nil {
		t.Fatalf("old account sync item survived switch: %+v", it)
	}
	if out := engOutbox(t, env.st); len(out) != 0 {
		t.Fatalf("old outbox survived switch: %+v", out)
	}
	kv, _ := env.st.Settings()
	if kv["trakt.account_id"] != "acct-2" {
		t.Fatalf("trakt.account_id = %q, want acct-2", kv["trakt.account_id"])
	}
	if v, _ := env.st.SyncMeta("first_sync_done"); v != "0" {
		t.Fatalf("first_sync_done = %q, want 0", v)
	}
	if pos, dur, ok := env.st.Progress(id); !ok || pos != 20 || dur != 100 {
		t.Fatalf("local progress after reset = %v/%v ok=%v, want 20/100", pos, dur, ok)
	}
	if n := env.fake.writeCallCount(); n != 0 {
		t.Fatalf("remote writes = %d, want 0", n)
	}
}

func TestInitialSyncEpisodes(t *testing.T) {
	t.Run("single episode history pushes nested local episode", func(t *testing.T) {
		env := initialEnv(t)
		ids := env.addItems(
			seriesItem("s:900", 900),
			episodeItem("e:900:1:1", "s:900", 1, 1),
			episodeItem("e:900:1:2", "s:900", 1, 2),
			episodeItem("e:900:1:3", "s:900", 1, 3),
		)
		if err := env.st.SetItemWatched(ids["e:900:1:2"], true); err != nil {
			t.Fatal(err)
		}
		if err := env.st.SetProgress(ids["e:900:1:3"], 0, 100); err != nil {
			t.Fatal(err)
		}
		playedAt := time.Unix(1_700_003_000, 0)
		pauseAt := time.Unix(1_700_004_000, 0)
		rateAt := time.Unix(1_700_005_000, 0)
		env.fake.setHistory(trakt.HistoryEvent{Type: "episode", ShowTMDB: 900, Season: 1, Episode: 1, PlayedAt: playedAt})
		env.fake.setPlayback(trakt.PlaybackEntry{
			ID: 91, Type: "episode", ShowTMDB: 900, Season: 1, Episode: 3, Progress: 40, PausedAt: pauseAt,
		})
		env.fake.setRatings(trakt.RatingItem{
			Type: "episode", ShowTMDB: 900, Season: 1, Episode: 3, Rating: 8, RatedAt: rateAt,
		})

		pv, err := env.eng.Preview(context.Background(), DefaultSettings())
		if err != nil {
			t.Fatalf("Preview: %v", err)
		}
		if pv.WatchedRemote != 1 || pv.WatchedLocal != 1 || pv.Unmatched != 0 ||
			pv.ProgressConflicts != 0 || pv.RatingConflicts != 0 {
			t.Fatalf("Preview = %+v, want WatchedRemote=1 WatchedLocal=1 no conflicts", pv)
		}

		if err := env.eng.ConfirmInitial(context.Background(), DefaultSettings()); err != nil {
			t.Fatalf("ConfirmInitial: %v", err)
		}
		if w := engWatch(t, env.st, ids["e:900:1:1"]); !w.Watched {
			t.Fatalf("e1 local watched = %+v, want watched from remote episode history", w)
		}
		if w := engWatch(t, env.st, ids["e:900:1:2"]); !w.Watched {
			t.Fatalf("e2 local watched = %+v, want preserved local watched", w)
		}
		if w := engWatch(t, env.st, ids["e:900:1:3"]); w.Watched {
			t.Fatalf("e3 local watched = %+v, want unwatched", w)
		}
		if pos, dur, ok := env.st.Progress(ids["e:900:1:3"]); !ok || pos != 40 || dur != 100 {
			t.Fatalf("e3 local progress = %v/%v ok=%v, want 40/100", pos, dur, ok)
		}
		if r, _ := env.st.UserRating(ids["e:900:1:3"]); r != 8 {
			t.Fatalf("e3 local rating = %d, want 8", r)
		}

		adds := env.fake.addHistories()
		wantHist := trakt.History{
			Shows: []trakt.Show{{TMDB: 900, Seasons: []trakt.Season{{Number: 1, Episodes: []int{2}}}}},
		}
		if len(adds) != 1 || !reflect.DeepEqual(adds[0], wantHist) {
			t.Fatalf("AddHistory = %+v, want [%+v]", adds, wantHist)
		}
		if got := env.fake.scrobbles(); len(got) != 0 {
			t.Fatalf("scrobbles = %+v, want none", got)
		}
		if got := env.fake.setRatingCalls(); len(got) != 0 {
			t.Fatalf("SetRatings = %+v, want none", got)
		}

		it1 := env.syncItem("episode:900:1:1")
		if it1 == nil || !it1.BaseWatched || !it1.RemoteWatched ||
			it1.BaseWatchedAt != playedAt.Unix() || it1.RemoteWatchedAt != playedAt.Unix() {
			t.Fatalf("e1 sync item = %+v, want watched baseline at remote time", it1)
		}
		it2 := env.syncItem("episode:900:1:2")
		if it2 == nil || !it2.BaseWatched || !it2.RemoteWatched || it2.BaseWatchedAt == 0 {
			t.Fatalf("e2 sync item = %+v, want watched baseline after local push", it2)
		}
		it3 := env.syncItem("episode:900:1:3")
		if it3 == nil || it3.BaseWatched || it3.BaseProgress != 40 || it3.RemoteProgress != 40 ||
			it3.BaseRating != 8 || it3.RemoteRating != 8 || it3.TraktID != 91 ||
			it3.RemoteProgressAt != pauseAt.Unix() || it3.RemoteRatedAt != rateAt.Unix() {
			t.Fatalf("e3 sync item = %+v, want progress/rating baseline+remote on episode entity", it3)
		}
	})

	t.Run("whole show history expands local episodes", func(t *testing.T) {
		env := initialEnv(t)
		ids := env.addItems(
			seriesItem("s:901", 901),
			episodeItem("e:901:1:1", "s:901", 1, 1),
			episodeItem("e:901:1:2", "s:901", 1, 2),
			episodeItem("e:901:0:1", "s:901", 0, 1),
		)
		playedAt := time.Unix(1_700_006_000, 0)
		env.fake.setHistory(trakt.HistoryEvent{Type: "show", ShowTMDB: 901, PlayedAt: playedAt})

		pv, err := env.eng.Preview(context.Background(), DefaultSettings())
		if err != nil {
			t.Fatalf("Preview: %v", err)
		}
		if pv.WatchedRemote != 2 || pv.WatchedLocal != 0 || pv.Unmatched != 0 {
			t.Fatalf("Preview = %+v, want WatchedRemote=2 WatchedLocal=0", pv)
		}
		if err := env.eng.ConfirmInitial(context.Background(), DefaultSettings()); err != nil {
			t.Fatalf("ConfirmInitial: %v", err)
		}
		for _, key := range []string{"e:901:1:1", "e:901:1:2"} {
			if w := engWatch(t, env.st, ids[key]); !w.Watched {
				t.Fatalf("%s watched = %+v, want watched", key, w)
			}
		}
		if w := engWatch(t, env.st, ids["e:901:0:1"]); w.Watched {
			t.Fatalf("special S00E01 watched = %+v, want unwatched", w)
		}
		if got := env.fake.addHistories(); len(got) != 0 {
			t.Fatalf("AddHistory = %+v, want none (remote already covers both)", got)
		}
		for _, entity := range []string{"episode:901:1:1", "episode:901:1:2"} {
			it := env.syncItem(entity)
			if it == nil || !it.BaseWatched || !it.RemoteWatched || it.BaseWatchedAt != playedAt.Unix() {
				t.Fatalf("%s sync item = %+v, want watched baseline at remote time", entity, it)
			}
		}
		if it := env.syncItem("episode:901:0:1"); it != nil {
			t.Fatalf("special sync item = %+v, want none", it)
		}
	})
}

func TestPickConflictWinnerTable(t *testing.T) {
	type row struct {
		name      string
		field     string
		local     string
		remote    string
		mode      string
		localAt   int64
		remoteAt  int64
		wantLocal bool
		wantErr   bool
	}
	rows := []row{
		// watched
		{"watched local true -> local", "watched", "true", "false", "local", 100, 200, true, false},
		{"watched local true -> remote", "watched", "true", "false", "remote", 100, 200, false, false},
		{"watched farthest true wins", "watched", "true", "false", "farthest", 100, 200, true, false},
		{"watched farthest false loses", "watched", "false", "true", "farthest", 200, 100, false, false},
		{"watched latest local newer", "watched", "false", "true", "latest", 200, 100, true, false},
		{"watched latest remote newer", "watched", "true", "false", "latest", 100, 200, false, false},
		{"watched latest tie local", "watched", "true", "false", "latest", 100, 100, true, false},
		{"watched latest local unknown remote", "watched", "true", "false", "latest", 0, 100, false, false},
		// progress
		{"progress local farther", "progress", "30", "10", "farthest", 100, 200, true, false},
		{"progress remote farther", "progress", "10", "40", "farthest", 200, 100, false, false},
		{"progress local wins local", "progress", "30", "10", "local", 100, 200, true, false},
		{"progress remote wins remote", "progress", "30", "10", "remote", 100, 200, false, false},
		{"progress latest local newer", "progress", "10", "40", "latest", 300, 200, true, false},
		{"progress latest remote newer", "progress", "30", "10", "latest", 100, 200, false, false},
		{"progress latest tie local", "progress", "30", "10", "latest", 200, 200, true, false},
		{"progress latest local unknown remote", "progress", "30", "10", "latest", 0, 0, false, false},
		{"progress farthest equal local newer", "progress", "20", "20", "farthest", 300, 100, true, false},
		{"progress farthest equal remote newer", "progress", "20", "20", "farthest", 100, 300, false, false},
		// rating
		{"rating farthest higher wins", "rating", "8", "9", "farthest", 300, 100, false, false},
		{"rating farthest local higher wins", "rating", "9", "8", "farthest", 100, 300, true, false},
		{"rating local choice", "rating", "8", "9", "local", 100, 200, true, false},
		{"rating remote choice", "rating", "8", "9", "remote", 200, 100, false, false},
		{"rating latest local newer", "rating", "8", "9", "latest", 300, 100, true, false},
		{"rating latest remote newer", "rating", "8", "9", "latest", 100, 300, false, false},
		{"rating latest tie local", "rating", "8", "9", "latest", 100, 100, true, false},
		{"rating latest local unknown remote", "rating", "8", "9", "latest", 0, 100, false, false},
		{"rating clear local wins local", "rating", "0", "9", "local", 100, 200, true, false},
		{"rating clear remote farthest", "rating", "0", "9", "farthest", 200, 100, false, false},
		{"rating clear latest local unknown remote", "rating", "0", "9", "latest", 0, 100, false, false},
		// errors
		{"invalid mode", "progress", "10", "20", "bogus", 100, 100, false, true},
		{"unknown field", "foo", "1", "2", "farthest", 100, 100, false, true},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			lv, err := parseConflictValue(r.field, r.local)
			if err != nil && !r.wantErr {
				t.Fatalf("parse local: %v", err)
			}
			rv, err := parseConflictValue(r.field, r.remote)
			if err != nil && !r.wantErr {
				t.Fatalf("parse remote: %v", err)
			}
			rec := scrape.ConflictRecord{Entity: "movie:1", Field: r.field, LocalValue: r.local, RemoteValue: r.remote, LocalAt: r.localAt, RemoteAt: r.remoteAt}
			got, err := pickConflictWinner(rec, lv, rv, r.mode)
			if r.wantErr {
				if err == nil {
					t.Fatalf("pickConflictWinner(%s, %s) = %v, nil; want error", r.field, r.mode, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("pickConflictWinner: %v", err)
			}
			if got != r.wantLocal {
				t.Fatalf("pickConflictWinner(%s, %s, local=%s/%d, remote=%s/%d) = %v, want %v",
					r.field, r.mode, r.local, r.localAt, r.remote, r.remoteAt, got, r.wantLocal)
			}
		})
	}
}

func TestResolveConflictRatingClearLocal(t *testing.T) {
	env := newEngineEnv(t)
	ids := env.addItems(movieItem("m:1501", 1501))
	id := ids["m:1501"]
	engEnqueue(t, env.st, "movie:1501", "rating", "clear", 0, 100, id)
	env.fake.setRatings(trakt.RatingItem{
		Type: "movie", MovieTMDB: 1501, Rating: 9, RatedAt: time.Unix(1_700_000_200, 0),
	})
	s := DefaultSettings()
	s.Rating = RatingAsk
	if _, err := env.run(s); err != nil {
		t.Fatalf("RunOnce: %v", err)
	}
	pending, err := env.st.PendingConflicts()
	if err != nil || len(pending) != 1 || pending[0].Field != "rating" ||
		pending[0].LocalValue != "0" || pending[0].RemoteValue != "9" {
		t.Fatalf("pending = %+v, %v; want rating 0 vs 9", pending, err)
	}
	if err := env.eng.ResolveConflict(context.Background(), pending[0].ID, "local"); err != nil {
		t.Fatalf("ResolveConflict local clear: %v", err)
	}
	removes := env.fake.removeRatingCalls()
	if len(removes) != 1 || len(removes[0]) != 1 || removes[0][0].MovieTMDB != 1501 || removes[0][0].Rating != 0 {
		t.Fatalf("RemoveRatings = %+v, want movie 1501 clear", removes)
	}
	if r, _ := env.st.UserRating(id); r != 0 {
		t.Fatalf("local rating = %d, want cleared 0", r)
	}
	it := env.syncItem("movie:1501")
	if it == nil || it.BaseRating != 0 || it.RemoteRating != 0 {
		t.Fatalf("sync item = %+v, want rating 0/0", it)
	}
	conflicts, _ := env.st.ListConflicts(10)
	if len(conflicts) == 0 || conflicts[0].Resolution != "local" || conflicts[0].ResolvedValue != "0" {
		t.Fatalf("conflict records = %+v, want resolved local 0", conflicts)
	}
	if pending, _ := env.st.PendingConflicts(); len(pending) != 0 {
		t.Fatalf("pending after resolve = %+v, want empty", pending)
	}
}
