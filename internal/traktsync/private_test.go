package traktsync

import (
	"context"
	"testing"
	"time"

	"github.com/EasyTidy/MeowFlix/internal/trakt"
	"github.com/EasyTidy/MeowFlix/pkg/scrape"
)

func TestInitialSyncSkipsPrivateItems(t *testing.T) {
	env := initialEnv(t)
	ids := env.addItems(
		movieItem("m:pub", 501),
		movieItem("m:privlocal", 502),
		movieItem("m:privremote", 503),
		seriesItem("s:pub", 601),
		episodeItem("e:pub:1:1", "s:pub", 1, 1),
		seriesItem("s:priv", 602),
		episodeItem("e:priv:1:1", "s:priv", 1, 1),
	)
	if err := env.st.SetPrivate([]int64{ids["m:privlocal"], ids["m:privremote"], ids["s:priv"]}, true); err != nil {
		t.Fatal(err)
	}
	// Local state on hidden items must not be pushed.
	if err := env.st.SetItemWatched(ids["m:privlocal"], true); err != nil {
		t.Fatal(err)
	}
	if err := env.st.SetProgress(ids["m:privlocal"], 30, 100); err != nil {
		t.Fatal(err)
	}
	if err := env.st.SetUserRating(ids["m:privlocal"], 8); err != nil {
		t.Fatal(err)
	}
	if err := env.st.SetProgress(ids["e:priv:1:1"], 20, 100); err != nil {
		t.Fatal(err)
	}
	// One public watched movie proves the push path works; only its entity
	// may reach Trakt.
	if err := env.st.SetItemWatched(ids["m:pub"], true); err != nil {
		t.Fatal(err)
	}
	// Remote state on a hidden item must not be written back locally.
	env.fake.setHistory(trakt.HistoryEvent{Type: "movie", MovieTMDB: 503, PlayedAt: time.Unix(1_700_000_100, 0)})
	env.fake.setPlayback(trakt.PlaybackEntry{
		ID: 31, Type: "movie", Progress: 40, PausedAt: time.Unix(1_700_000_200, 0), MovieTMDB: 503,
	})
	env.fake.setRatings(trakt.RatingItem{
		Type: "movie", MovieTMDB: 503, Rating: 9, RatedAt: time.Unix(1_700_000_300, 0),
	})

	locals, unmatched, err := env.eng.localSyncState()
	if err != nil {
		t.Fatal(err)
	}
	for _, ent := range []string{"movie:502", "movie:503", "episode:602:1:1"} {
		if _, ok := locals[ent]; ok {
			t.Fatalf("localSyncState included hidden entity %s", ent)
		}
	}
	if _, ok := locals["movie:501"]; !ok {
		t.Fatalf("localSyncState missing public movie: %+v", locals)
	}
	if unmatched != 0 {
		t.Fatalf("unmatched = %d, hidden items must not be counted", unmatched)
	}

	if err := env.eng.ConfirmInitial(context.Background(), DefaultSettings()); err != nil {
		t.Fatalf("ConfirmInitial: %v", err)
	}
	histories := env.fake.addHistories()
	if len(histories) != 1 {
		t.Fatalf("initial push histories = %+v, want only the public movie", histories)
	}
	for _, h := range histories {
		for _, movie := range h.Movies {
			if movie != 501 {
				t.Fatalf("initial push included hidden movie %d: %+v", movie, h)
			}
		}
		if len(h.Shows) != 0 {
			t.Fatalf("initial push included hidden show: %+v", h)
		}
	}
	if n := env.fake.writeCallCount(); n != 1 {
		t.Fatalf("initial sync remote writes = %d, want 1 (public watched only)", n)
	}
	if scrobs := env.fake.scrobbles(); len(scrobs) != 0 {
		t.Fatalf("initial sync scrobbled hidden progress: %+v", scrobs)
	}
	if sets := env.fake.setRatingCalls(); len(sets) != 0 {
		t.Fatalf("initial sync pushed hidden rating: %+v", sets)
	}

	info, err := env.st.ProgressBatch([]int64{ids["m:privremote"]})
	if err != nil {
		t.Fatal(err)
	}
	if w := info[ids["m:privremote"]]; w.Watched || w.Position != 0 {
		t.Fatalf("hidden movie received remote watched/progress: %+v", w)
	}
	if r, err := env.st.UserRating(ids["m:privremote"]); err != nil || r != 0 {
		t.Fatalf("hidden movie received remote rating = %d %v, want 0", r, err)
	}
	items, err := env.st.ListSyncItems()
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range items {
		switch it.Entity {
		case "movie:502", "movie:503", "episode:602:1:1":
			t.Fatalf("hidden entity created sync state: %+v", it)
		}
	}
}

func TestSyncRoundSkipsPrivatePullAndStaleOutbox(t *testing.T) {
	env := newEngineEnv(t)
	eps := addSeriesWithEpisodes(t, env, "s:show", 801, []epSpec{{1, 1}, {1, 2}})
	movieIDs := env.addItems(movieItem("m:pub", 701), movieItem("m:priv", 702))
	if err := env.st.SetPrivate([]int64{movieIDs["m:priv"], eps[epSpec{1, 2}]}, true); err != nil {
		t.Fatal(err)
	}
	env.fake.setHistory(
		trakt.HistoryEvent{Type: "movie", MovieTMDB: 702, PlayedAt: time.Unix(1_700_000_100, 0)},
		trakt.HistoryEvent{Type: "show", ShowTMDB: 801, PlayedAt: time.Unix(1_700_000_200, 0)},
	)
	env.fake.setPlayback(trakt.PlaybackEntry{
		ID: 31, Type: "movie", Progress: 40, PausedAt: time.Unix(1_700_000_300, 0), MovieTMDB: 702,
	})
	env.fake.setRatings(trakt.RatingItem{
		Type: "movie", MovieTMDB: 702, Rating: 9, RatedAt: time.Unix(1_700_000_400, 0),
	})
	// A stale outbox row left from before the item became private must not be
	// pushed either.
	engEnqueue(t, env.st, "movie:702", "watched", "set", 1, 100, movieIDs["m:priv"])

	if _, err := env.run(DefaultSettings()); err != nil {
		t.Fatalf("RunOnce: %v", err)
	}
	if n := env.fake.writeCallCount(); n != 0 {
		t.Fatalf("round remote writes = %d, want 0 for private items", n)
	}
	if w := engWatch(t, env.st, movieIDs["m:priv"]); w.Watched || w.Position != 0 {
		t.Fatalf("private movie received remote state: %+v", w)
	}
	if r, err := env.st.UserRating(movieIDs["m:priv"]); err != nil || r != 0 {
		t.Fatalf("private movie received remote rating = %d %v, want 0", r, err)
	}
	if w := engWatch(t, env.st, eps[epSpec{1, 1}]); !w.Watched {
		t.Fatalf("public episode did not receive remote show history: %+v", w)
	}
	if w := engWatch(t, env.st, eps[epSpec{1, 2}]); w.Watched {
		t.Fatalf("private episode received remote watched: %+v", w)
	}
	if it := env.syncItem("movie:702"); it != nil {
		t.Fatalf("private movie created sync state: %+v", it)
	}
	if it := env.syncItem("episode:801:1:2"); it != nil {
		t.Fatalf("private episode created sync state: %+v", it)
	}
}

func TestApplyLocalSkipsPrivateTargets(t *testing.T) {
	env := newEngineEnv(t)
	ids := env.addItems(movieItem("m:priv", 711), movieItem("m:pub", 712))
	if err := env.st.SetPrivate([]int64{ids["m:priv"]}, true); err != nil {
		t.Fatal(err)
	}
	watched := true
	it := &scrape.SyncItem{Entity: "movie:711", Kind: "movie"}
	applied, err := env.eng.applyLocal(it, []int64{ids["m:priv"], ids["m:pub"]}, LocalApply{Watched: &watched}, false)
	if err != nil || !applied {
		t.Fatalf("applyLocal = %v %v, want applied for the public id", applied, err)
	}
	if w := engWatch(t, env.st, ids["m:priv"]); w.Watched {
		t.Fatalf("applyLocal wrote remote state to private item: %+v", w)
	}
	if w := engWatch(t, env.st, ids["m:pub"]); !w.Watched {
		t.Fatalf("applyLocal skipped public item: %+v", w)
	}
	applied, err = env.eng.applyLocal(it, []int64{ids["m:priv"]}, LocalApply{Watched: &watched}, false)
	if err != nil || applied {
		t.Fatalf("applyLocal private-only = %v %v, want not applied", applied, err)
	}
}

func TestBackfillSkipsPrivateEpisodes(t *testing.T) {
	env := newEngineEnv(t)
	eps := addSeriesWithEpisodes(t, env, "s:bk", 900, []epSpec{{1, 1}, {1, 2}, {1, 3}, {1, 4}})
	if err := env.st.SetPrivate([]int64{eps[epSpec{1, 1}]}, true); err != nil {
		t.Fatal(err)
	}
	if err := env.st.SetItemWatched(eps[epSpec{1, 4}], true); err != nil {
		t.Fatal(err)
	}

	cand, err := DetectBackfill(env.st, eps[epSpec{1, 4}], DefaultSettings())
	if err != nil {
		t.Fatal(err)
	}
	if cand == nil {
		t.Fatal("DetectBackfill returned nil for a public watched episode")
	}
	want := map[int64]bool{eps[epSpec{1, 2}]: true, eps[epSpec{1, 3}]: true}
	if len(cand.Earlier) != len(want) {
		t.Fatalf("backfill Earlier = %v, want only public E2/E3", cand.Earlier)
	}
	for _, id := range cand.Earlier {
		if !want[id] {
			t.Fatalf("backfill Earlier included hidden/wrong episode %d: %v", id, cand.Earlier)
		}
	}

	// A private episode itself is never a backfill trigger.
	if cand, err := DetectBackfill(env.st, eps[epSpec{1, 1}], DefaultSettings()); err != nil || cand != nil {
		t.Fatalf("DetectBackfill(private episode) = %+v %v, want nil", cand, err)
	}

	// A stale candidate that still lists a now-private episode must not mark
	// or enqueue it.
	stale := BackfillCandidate{
		LibraryID: env.libID, SeriesKey: "s:bk", SeriesTMDB: 900,
		WatermarkSeason: 1, WatermarkEpisode: 4,
		Earlier: []int64{eps[epSpec{1, 1}], eps[epSpec{1, 2}]},
	}
	if _, err := applyBackfillStore(env.st, stale, "sync", env.now.Unix()); err != nil {
		t.Fatal(err)
	}
	if w := engWatch(t, env.st, eps[epSpec{1, 1}]); w.Watched {
		t.Fatalf("backfill marked a private episode watched: %+v", w)
	}
	if w := engWatch(t, env.st, eps[epSpec{1, 2}]); !w.Watched {
		t.Fatalf("backfill skipped the public episode: %+v", w)
	}
	for _, ob := range engOutbox(t, env.st) {
		if ob.Entity == "episode:900:1:1" {
			t.Fatalf("backfill enqueued a private episode: %+v", ob)
		}
	}
}
