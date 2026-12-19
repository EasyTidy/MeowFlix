package traktsync

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/EasyTidy/MeowFlix/internal/trakt"
	"github.com/EasyTidy/MeowFlix/pkg/scrape"
)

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
		trakt.RatingItem{Type: "movie", MovieTMDB: 407, Rating: 9, RatedAt: time.Unix(1_700_000_100, 0)},
		trakt.RatingItem{Type: "movie", MovieTMDB: 408, Rating: 9, RatedAt: time.Unix(1_800_000_500, 0)},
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
