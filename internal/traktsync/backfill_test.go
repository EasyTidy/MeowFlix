package traktsync

import (
	"context"
	"fmt"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/EasyTidy/MeowFlix/internal/trakt"
	"github.com/EasyTidy/MeowFlix/pkg/scrape"
)

type epSpec struct {
	season  int
	episode int
}

// addSeriesWithEpisodes seeds one matched series and its episodes.
func addSeriesWithEpisodes(t *testing.T, env *engineEnv, seriesKey string, tmdb int64, eps []epSpec) map[epSpec]int64 {
	t.Helper()
	items := []*scrape.Item{seriesItem(seriesKey, tmdb)}
	keys := make(map[epSpec]string, len(eps))
	for _, ep := range eps {
		key := fmt.Sprintf("e:%s:%d:%d", seriesKey, ep.season, ep.episode)
		keys[ep] = key
		items = append(items, episodeItem(key, seriesKey, ep.season, ep.episode))
	}
	byKey := env.addItems(items...)
	out := make(map[epSpec]int64, len(eps))
	for ep, key := range keys {
		out[ep] = byKey[key]
	}
	return out
}

func episodeIDs(ids map[epSpec]int64, eps ...epSpec) []int64 {
	out := make([]int64, 0, len(eps))
	for _, ep := range eps {
		out = append(out, ids[ep])
	}
	return out
}

func seasonOne(n int) []epSpec {
	eps := make([]epSpec, 0, n)
	for i := 1; i <= n; i++ {
		eps = append(eps, epSpec{1, i})
	}
	return eps
}

func requireBackfillRecord(t *testing.T, st *scrape.Store, libraryID int64, seriesKey, state string, season, episode int) scrape.BackfillRecord {
	t.Helper()
	recs, err := st.ListBackfill()
	if err != nil {
		t.Fatal(err)
	}
	for _, rec := range recs {
		if rec.LibraryID == libraryID && rec.SeriesKey == seriesKey {
			if rec.State != state || rec.WatermarkSeason != season || rec.WatermarkEpisode != episode {
				t.Fatalf("backfill record = %+v, want state=%s watermark=S%02dE%02d", rec, state, season, episode)
			}
			return rec
		}
	}
	t.Fatalf("backfill record for (%d, %q) missing: %+v", libraryID, seriesKey, recs)
	return scrape.BackfillRecord{}
}

func TestBackfillDetectsEarlierUnwatchedEpisodes(t *testing.T) {
	t.Run("earlier unwatched excludes specials", func(t *testing.T) {
		env := newEngineEnv(t)
		ids := addSeriesWithEpisodes(t, env, "s:500", 500, []epSpec{
			{0, 1}, {1, 1}, {1, 2}, {1, 3}, {1, 4}, {1, 5},
		})
		if err := env.st.SetItemWatched(ids[epSpec{1, 5}], true); err != nil {
			t.Fatal(err)
		}
		cand, err := DetectBackfill(env.st, ids[epSpec{1, 5}], DefaultSettings())
		if err != nil {
			t.Fatalf("DetectBackfill: %v", err)
		}
		if cand == nil {
			t.Fatal("DetectBackfill returned nil candidate")
		}
		if cand.LibraryID != env.libID || cand.SeriesKey != "s:500" || cand.SeriesTMDB != 500 ||
			cand.WatermarkSeason != 1 || cand.WatermarkEpisode != 5 {
			t.Fatalf("candidate = %+v, want library=%d series=s:500 tmdb=500 watermark=S01E05", cand, env.libID)
		}
		want := episodeIDs(ids, epSpec{1, 1}, epSpec{1, 2}, epSpec{1, 3}, epSpec{1, 4})
		if !reflect.DeepEqual(cand.Earlier, want) {
			t.Fatalf("Earlier = %v, want %v (specials excluded)", cand.Earlier, want)
		}
	})

	t.Run("already watched earlier episodes excluded", func(t *testing.T) {
		env := newEngineEnv(t)
		ids := addSeriesWithEpisodes(t, env, "s:500", 500, seasonOne(5))
		if err := env.st.SetItemWatched(ids[epSpec{1, 1}], true); err != nil {
			t.Fatal(err)
		}
		if err := env.st.SetItemWatched(ids[epSpec{1, 5}], true); err != nil {
			t.Fatal(err)
		}
		cand, err := DetectBackfill(env.st, ids[epSpec{1, 5}], DefaultSettings())
		if err != nil {
			t.Fatalf("DetectBackfill: %v", err)
		}
		if cand == nil {
			t.Fatal("DetectBackfill returned nil candidate")
		}
		want := episodeIDs(ids, epSpec{1, 2}, epSpec{1, 3}, epSpec{1, 4})
		if !reflect.DeepEqual(cand.Earlier, want) {
			t.Fatalf("Earlier = %v, want %v", cand.Earlier, want)
		}
	})

	t.Run("first episode has no earlier candidate", func(t *testing.T) {
		env := newEngineEnv(t)
		ids := addSeriesWithEpisodes(t, env, "s:500", 500, seasonOne(3))
		if err := env.st.SetItemWatched(ids[epSpec{1, 1}], true); err != nil {
			t.Fatal(err)
		}
		cand, err := DetectBackfill(env.st, ids[epSpec{1, 1}], DefaultSettings())
		if err != nil {
			t.Fatalf("DetectBackfill: %v", err)
		}
		if cand != nil {
			t.Fatalf("candidate = %+v, want nil", cand)
		}
		if recs, err := env.st.ListBackfill(); err != nil || len(recs) != 0 {
			t.Fatalf("backfill records = %+v, %v; want none", recs, err)
		}
	})
}

func TestBackfillAskOnlyRegistersPending(t *testing.T) {
	t.Run("ask only registers pending", func(t *testing.T) {
		env := newEngineEnv(t)
		ids := addSeriesWithEpisodes(t, env, "s:500", 500, seasonOne(5))
		env.fake.setHistory(trakt.HistoryEvent{
			Type: "episode", ShowTMDB: 500, Season: 1, Episode: 5, PlayedAt: time.Unix(1_700_010_000, 0),
		})
		s := DefaultSettings()
		s.SeriesBackfill = BackfillAsk
		if _, err := env.run(s); err != nil {
			t.Fatalf("RunOnce: %v", err)
		}
		if w := engWatch(t, env.st, ids[epSpec{1, 5}]); !w.Watched {
			t.Fatalf("E05 watched = %+v, want watched from remote", w)
		}
		for i := 1; i <= 4; i++ {
			if w := engWatch(t, env.st, ids[epSpec{1, i}]); w.Watched {
				t.Fatalf("E%02d watched = %+v, want untouched", i, w)
			}
		}
		requireBackfillRecord(t, env.st, env.libID, "s:500", "pending", 1, 5)
		recs, err := env.st.ListBackfill()
		if err != nil || len(recs) != 1 || recs[0].SeriesTMDB != 500 {
			t.Fatalf("backfill records = %+v, %v; want one record with tmdb 500", recs, err)
		}
		if out := engOutbox(t, env.st); len(out) != 0 {
			t.Fatalf("outbox = %+v, want empty", out)
		}
		if n := env.fake.writeCallCount(); n != 0 {
			t.Fatalf("remote write calls = %d, want 0", n)
		}
		cands, err := env.eng.BackfillCandidates()
		if err != nil {
			t.Fatalf("BackfillCandidates: %v", err)
		}
		want := episodeIDs(ids, epSpec{1, 1}, epSpec{1, 2}, epSpec{1, 3}, epSpec{1, 4})
		if len(cands) != 1 || !reflect.DeepEqual(cands[0].Earlier, want) {
			t.Fatalf("BackfillCandidates = %+v, want one candidate with Earlier=%v", cands, want)
		}
	})

	t.Run("off writes nothing", func(t *testing.T) {
		env := newEngineEnv(t)
		ids := addSeriesWithEpisodes(t, env, "s:500", 500, seasonOne(5))
		env.fake.setHistory(trakt.HistoryEvent{
			Type: "episode", ShowTMDB: 500, Season: 1, Episode: 5, PlayedAt: time.Unix(1_700_010_000, 0),
		})
		s := DefaultSettings()
		s.SeriesBackfill = BackfillOff
		if _, err := env.run(s); err != nil {
			t.Fatalf("RunOnce: %v", err)
		}
		if w := engWatch(t, env.st, ids[epSpec{1, 5}]); !w.Watched {
			t.Fatalf("E05 watched = %+v, want watched from remote", w)
		}
		for i := 1; i <= 4; i++ {
			if w := engWatch(t, env.st, ids[epSpec{1, i}]); w.Watched {
				t.Fatalf("E%02d watched = %+v, want untouched", i, w)
			}
		}
		if recs, err := env.st.ListBackfill(); err != nil || len(recs) != 0 {
			t.Fatalf("backfill records = %+v, %v; want none", recs, err)
		}
		if out := engOutbox(t, env.st); len(out) != 0 {
			t.Fatalf("outbox = %+v, want empty", out)
		}
		cand, err := DetectBackfill(env.st, ids[epSpec{1, 5}], s)
		if err != nil || cand != nil {
			t.Fatalf("DetectBackfill off = %+v, %v; want nil, nil", cand, err)
		}
		if recs, err := env.st.ListBackfill(); err != nil || len(recs) != 0 {
			t.Fatalf("backfill records after off detect = %+v, %v; want none", recs, err)
		}
	})
}

func TestBackfillLocalMarksWithoutPush(t *testing.T) {
	env := newEngineEnv(t)
	ids := addSeriesWithEpisodes(t, env, "s:500", 500, seasonOne(5))
	if err := env.st.SetItemWatched(ids[epSpec{1, 5}], true); err != nil {
		t.Fatal(err)
	}
	cand, err := DetectBackfill(env.st, ids[epSpec{1, 5}], DefaultSettings())
	if err != nil || cand == nil {
		t.Fatalf("DetectBackfill = %+v, %v; want candidate", cand, err)
	}
	if err := env.eng.ResolveBackfill(context.Background(), env.libID, "s:500", "local"); err != nil {
		t.Fatalf("ResolveBackfill local: %v", err)
	}
	requireBackfillRecord(t, env.st, env.libID, "s:500", "done_local", 1, 5)
	for i := 1; i <= 4; i++ {
		if w := engWatch(t, env.st, ids[epSpec{1, i}]); !w.Watched {
			t.Fatalf("E%02d watched = %+v, want watched", i, w)
		}
		entity := fmt.Sprintf("episode:500:1:%d", i)
		it := env.syncItem(entity)
		if it == nil || !it.LocalOnlyWatched || !it.BaseWatched || it.RemoteWatched {
			t.Fatalf("%s sync item = %+v, want local_only base watched remote unwatched", entity, it)
		}
	}
	if out := engOutbox(t, env.st); len(out) != 0 {
		t.Fatalf("outbox = %+v, want empty", out)
	}

	// A remote pull that does not contain these episodes (remote watched=false)
	// must not clear the locally backfilled watched state or its local-only flag.
	sum, err := env.run(DefaultSettings())
	if err != nil {
		t.Fatalf("RunOnce after local backfill: %v", err)
	}
	if sum.Applied != 0 || sum.Pushed != 0 {
		t.Fatalf("summary = %+v, want Applied=0 Pushed=0", sum)
	}
	for i := 1; i <= 4; i++ {
		if w := engWatch(t, env.st, ids[epSpec{1, i}]); !w.Watched {
			t.Fatalf("E%02d watched cleared by remote pull: %+v", i, w)
		}
		entity := fmt.Sprintf("episode:500:1:%d", i)
		if it := env.syncItem(entity); it == nil || !it.LocalOnlyWatched || !it.BaseWatched || it.RemoteWatched {
			t.Fatalf("%s sync item after remote pull = %+v", entity, it)
		}
	}
	if out := engOutbox(t, env.st); len(out) != 0 {
		t.Fatalf("outbox after remote pull = %+v, want empty", out)
	}
	if n := env.fake.writeCallCount(); n != 0 {
		t.Fatalf("remote write calls = %d, want 0", n)
	}

	// A local unwatch clears the watched state and the local-only flag.
	if err := env.st.SetItemWatched(ids[epSpec{1, 1}], false); err != nil {
		t.Fatal(err)
	}
	if w := engWatch(t, env.st, ids[epSpec{1, 1}]); w.Watched {
		t.Fatalf("E01 watched after local unwatch = %+v, want false", w)
	}
	if it := env.syncItem("episode:500:1:1"); it == nil || it.LocalOnlyWatched {
		t.Fatalf("episode:500:1:1 sync item = %+v, want LocalOnlyWatched=false", it)
	}
	if _, err := env.run(DefaultSettings()); err != nil {
		t.Fatalf("RunOnce after local unwatch: %v", err)
	}
	if w := engWatch(t, env.st, ids[epSpec{1, 1}]); w.Watched {
		t.Fatalf("E01 watched after remote pull = %+v, want still false", w)
	}
	for i := 2; i <= 4; i++ {
		if w := engWatch(t, env.st, ids[epSpec{1, i}]); !w.Watched {
			t.Fatalf("E%02d watched = %+v, want still watched", i, w)
		}
	}
}

func TestBackfillClearsPendingProgressOutbox(t *testing.T) {
	for _, choice := range []string{"local", "sync"} {
		t.Run(choice, func(t *testing.T) {
			env := newEngineEnv(t)
			ids := addSeriesWithEpisodes(t, env, "s:500", 500, seasonOne(4))
			if err := env.st.SetItemWatched(ids[epSpec{1, 4}], true); err != nil {
				t.Fatal(err)
			}
			cand, err := DetectBackfill(env.st, ids[epSpec{1, 4}], DefaultSettings())
			if err != nil || cand == nil {
				t.Fatalf("DetectBackfill = %+v, %v; want candidate", cand, err)
			}
			// Earlier episodes carry a pending rewatch progress row; an
			// unrelated entity's progress outbox must be kept.
			engEnqueue(t, env.st, "movie:501", "progress", "set", 10, 50, 0)
			for i := 1; i <= 3; i++ {
				entity := fmt.Sprintf("episode:500:1:%d", i)
				engEnqueue(t, env.st, entity, "progress", "set", 40, 50, ids[epSpec{1, i}])
			}
			if err := env.eng.ResolveBackfill(context.Background(), env.libID, "s:500", choice); err != nil {
				t.Fatalf("ResolveBackfill %s: %v", choice, err)
			}
			entries := map[string]scrape.OutboxEntry{}
			for _, ob := range engOutbox(t, env.st) {
				entries[ob.Entity+"|"+ob.Field] = ob
			}
			if _, ok := entries["movie:501|progress"]; !ok {
				t.Fatalf("unrelated progress outbox deleted: %+v", entries)
			}
			for i := 1; i <= 3; i++ {
				entity := fmt.Sprintf("episode:500:1:%d", i)
				if _, ok := entries[entity+"|progress"]; ok {
					t.Fatalf("%s progress outbox survived backfill %s: %+v", entity, choice, entries)
				}
				_, hasWatched := entries[entity+"|watched"]
				if choice == "sync" && !hasWatched {
					t.Fatalf("%s missing watched.set after sync backfill: %+v", entity, entries)
				}
				if choice == "local" && hasWatched {
					t.Fatalf("%s unexpected watched outbox after local backfill: %+v", entity, entries)
				}
			}
		})
	}
}

func TestBackfillSyncMarksAndPushes(t *testing.T) {
	env := newEngineEnv(t)
	ids := addSeriesWithEpisodes(t, env, "s:500", 500, seasonOne(5))
	if err := env.st.SetItemWatched(ids[epSpec{1, 5}], true); err != nil {
		t.Fatal(err)
	}
	cand, err := DetectBackfill(env.st, ids[epSpec{1, 5}], DefaultSettings())
	if err != nil || cand == nil {
		t.Fatalf("DetectBackfill = %+v, %v; want candidate", cand, err)
	}
	if err := env.eng.ResolveBackfill(context.Background(), env.libID, "s:500", "sync"); err != nil {
		t.Fatalf("ResolveBackfill sync: %v", err)
	}
	requireBackfillRecord(t, env.st, env.libID, "s:500", "done_sync", 1, 5)

	entries := map[string]scrape.OutboxEntry{}
	for _, ob := range engOutbox(t, env.st) {
		entries[ob.Entity+"|"+ob.Field] = ob
	}
	if len(entries) != 4 {
		t.Fatalf("outbox = %+v, want 4 watched.set rows", entries)
	}
	for i := 1; i <= 4; i++ {
		if w := engWatch(t, env.st, ids[epSpec{1, i}]); !w.Watched {
			t.Fatalf("E%02d watched = %+v, want watched", i, w)
		}
		entity := fmt.Sprintf("episode:500:1:%d", i)
		it := env.syncItem(entity)
		if it == nil || it.LocalOnlyWatched || it.BaseWatched || it.RemoteWatched {
			t.Fatalf("%s sync item = %+v, want baseline preserved (unwatched) and not local-only", entity, it)
		}
		ob, ok := entries[entity+"|watched"]
		if !ok || ob.Op != "set" || ob.Value != 1 || ob.LocalItemID != ids[epSpec{1, i}] {
			t.Fatalf("%s outbox = %+v (ok=%v), want watched.set value=1 item=%d", entity, ob, ok, ids[epSpec{1, i}])
		}
	}

	sum, err := env.run(DefaultSettings())
	if err != nil {
		t.Fatalf("RunOnce: %v", err)
	}
	if sum.Pushed != 4 {
		t.Fatalf("Pushed = %d, want 4", sum.Pushed)
	}
	if sum.Conflicts != 0 {
		t.Fatalf("Conflicts = %d, want 0", sum.Conflicts)
	}
	if conflicts, err := env.st.ListConflicts(50); err != nil || len(conflicts) != 0 {
		t.Fatalf("conflict records = %+v, %v; want none", conflicts, err)
	}
	if out := engOutbox(t, env.st); len(out) != 0 {
		t.Fatalf("outbox = %+v, want empty", out)
	}
	adds := env.fake.addHistories()
	want := trakt.History{
		Shows: []trakt.Show{{TMDB: 500, Seasons: []trakt.Season{{Number: 1, Episodes: []int{1, 2, 3, 4}}}}},
	}
	if len(adds) != 1 || !reflect.DeepEqual(adds[0], want) {
		t.Fatalf("AddHistory = %+v, want [%+v]", adds, want)
	}
	if got := env.fake.removeHistories(); len(got) != 0 {
		t.Fatalf("RemoveHistory = %+v, want none", got)
	}
	for i := 1; i <= 4; i++ {
		entity := fmt.Sprintf("episode:500:1:%d", i)
		it := env.syncItem(entity)
		if it == nil || !it.BaseWatched || !it.RemoteWatched || it.LocalOnlyWatched {
			t.Fatalf("%s sync item = %+v, want baseline consistent watched/remote", entity, it)
		}
	}
	writes := env.fake.writeCallCount()
	sum2, err := env.run(DefaultSettings())
	if err != nil {
		t.Fatalf("second RunOnce: %v", err)
	}
	if sum2 != (Summary{}) || env.fake.writeCallCount() != writes {
		t.Fatalf("second RunOnce = %+v, writes %d -> %d; want no-op", sum2, writes, env.fake.writeCallCount())
	}

	t.Run("watched_policy_remote still pushes and keeps local watched", func(t *testing.T) {
		env := newEngineEnv(t)
		ids := addSeriesWithEpisodes(t, env, "s:500", 500, seasonOne(5))
		if err := env.st.SetItemWatched(ids[epSpec{1, 5}], true); err != nil {
			t.Fatal(err)
		}
		cand, err := DetectBackfill(env.st, ids[epSpec{1, 5}], DefaultSettings())
		if err != nil || cand == nil {
			t.Fatalf("DetectBackfill = %+v, %v; want candidate", cand, err)
		}
		if err := env.eng.ResolveBackfill(context.Background(), env.libID, "s:500", "sync"); err != nil {
			t.Fatalf("ResolveBackfill sync: %v", err)
		}
		s := DefaultSettings()
		s.Watched = WatchedRemote
		sum, err := env.run(s)
		if err != nil {
			t.Fatalf("RunOnce: %v", err)
		}
		if sum.Pushed != 4 || sum.Conflicts != 0 {
			t.Fatalf("summary = %+v, want Pushed=4 Conflicts=0", sum)
		}
		for i := 1; i <= 4; i++ {
			if w := engWatch(t, env.st, ids[epSpec{1, i}]); !w.Watched {
				t.Fatalf("E%02d watched = %+v, want still watched under remote policy", i, w)
			}
			entity := fmt.Sprintf("episode:500:1:%d", i)
			it := env.syncItem(entity)
			if it == nil || !it.BaseWatched || !it.RemoteWatched || it.LocalOnlyWatched {
				t.Fatalf("%s sync item = %+v, want pushed baseline/remote watched", entity, it)
			}
		}
		adds := env.fake.addHistories()
		want := trakt.History{
			Shows: []trakt.Show{{TMDB: 500, Seasons: []trakt.Season{{Number: 1, Episodes: []int{1, 2, 3, 4}}}}},
		}
		if len(adds) != 1 || !reflect.DeepEqual(adds[0], want) {
			t.Fatalf("AddHistory = %+v, want [%+v]", adds, want)
		}
		if out := engOutbox(t, env.st); len(out) != 0 {
			t.Fatalf("outbox = %+v, want empty", out)
		}
	})
}

func TestBackfillDismissAndWatermark(t *testing.T) {
	env := newEngineEnv(t)
	ids := addSeriesWithEpisodes(t, env, "s:500", 500, seasonOne(8))
	if err := env.st.SetItemWatched(ids[epSpec{1, 5}], true); err != nil {
		t.Fatal(err)
	}
	if cand, err := DetectBackfill(env.st, ids[epSpec{1, 5}], DefaultSettings()); err != nil || cand == nil {
		t.Fatalf("DetectBackfill E05 = %+v, %v; want candidate", cand, err)
	}
	if err := env.eng.ResolveBackfill(context.Background(), env.libID, "s:500", "dismiss"); err != nil {
		t.Fatalf("ResolveBackfill dismiss: %v", err)
	}
	requireBackfillRecord(t, env.st, env.libID, "s:500", "dismissed", 1, 5)
	if out := engOutbox(t, env.st); len(out) != 0 {
		t.Fatalf("outbox = %+v, want empty", out)
	}
	for i := 1; i <= 4; i++ {
		if w := engWatch(t, env.st, ids[epSpec{1, i}]); w.Watched {
			t.Fatalf("E%02d watched after dismiss = %+v, want untouched", i, w)
		}
	}

	// Same watermark after dismiss does not prompt again.
	if cand, err := DetectBackfill(env.st, ids[epSpec{1, 5}], DefaultSettings()); err != nil || cand != nil {
		t.Fatalf("DetectBackfill same watermark = %+v, %v; want nil, nil", cand, err)
	}
	requireBackfillRecord(t, env.st, env.libID, "s:500", "dismissed", 1, 5)
	if cands, err := env.eng.BackfillCandidates(); err != nil || len(cands) != 0 {
		t.Fatalf("BackfillCandidates after dismiss = %+v, %v; want none", cands, err)
	}
	if err := env.eng.ResolveBackfill(context.Background(), env.libID, "s:500", "local"); err == nil {
		t.Fatal("ResolveBackfill on dismissed record must fail")
	}
	if err := env.eng.ResolveBackfill(context.Background(), env.libID, "s:nope", "local"); err == nil {
		t.Fatal("ResolveBackfill on unknown series must fail")
	}

	// Earlier episodes were manually handled; a higher watermark prompts again.
	for i := 1; i <= 4; i++ {
		if err := env.st.SetItemWatched(ids[epSpec{1, i}], true); err != nil {
			t.Fatal(err)
		}
	}
	if err := env.st.SetItemWatched(ids[epSpec{1, 8}], true); err != nil {
		t.Fatal(err)
	}
	cand, err := DetectBackfill(env.st, ids[epSpec{1, 8}], DefaultSettings())
	if err != nil || cand == nil {
		t.Fatalf("DetectBackfill E08 = %+v, %v; want candidate", cand, err)
	}
	if cand.WatermarkSeason != 1 || cand.WatermarkEpisode != 8 {
		t.Fatalf("candidate watermark = S%02dE%02d, want S01E08", cand.WatermarkSeason, cand.WatermarkEpisode)
	}
	want := episodeIDs(ids, epSpec{1, 6}, epSpec{1, 7})
	if !reflect.DeepEqual(cand.Earlier, want) {
		t.Fatalf("Earlier = %v, want %v", cand.Earlier, want)
	}
	requireBackfillRecord(t, env.st, env.libID, "s:500", "pending", 1, 8)
	cands, err := env.eng.BackfillCandidates()
	if err != nil || len(cands) != 1 || !reflect.DeepEqual(cands[0].Earlier, want) ||
		cands[0].WatermarkEpisode != 8 {
		t.Fatalf("BackfillCandidates = %+v, %v; want one candidate S01E08 Earlier=%v", cands, err, want)
	}
}

func TestBackfillPolicyAuto(t *testing.T) {
	t.Run("local policy applies after remote watched", func(t *testing.T) {
		env := newEngineEnv(t)
		ids := addSeriesWithEpisodes(t, env, "s:500", 500, seasonOne(5))
		env.fake.setHistory(trakt.HistoryEvent{
			Type: "episode", ShowTMDB: 500, Season: 1, Episode: 5, PlayedAt: time.Unix(1_700_010_000, 0),
		})
		s := DefaultSettings()
		s.SeriesBackfill = BackfillLocal
		sum, err := env.run(s)
		if err != nil {
			t.Fatalf("RunOnce: %v", err)
		}
		if sum.Skipped != 0 {
			t.Fatalf("Skipped = %d, want 0", sum.Skipped)
		}
		if w := engWatch(t, env.st, ids[epSpec{1, 5}]); !w.Watched {
			t.Fatalf("E05 watched = %+v, want watched", w)
		}
		for i := 1; i <= 4; i++ {
			if w := engWatch(t, env.st, ids[epSpec{1, i}]); !w.Watched {
				t.Fatalf("E%02d watched = %+v, want auto local watched", i, w)
			}
			entity := fmt.Sprintf("episode:500:1:%d", i)
			if it := env.syncItem(entity); it == nil || !it.LocalOnlyWatched || !it.BaseWatched {
				t.Fatalf("%s sync item = %+v, want local-only base watched", entity, it)
			}
		}
		requireBackfillRecord(t, env.st, env.libID, "s:500", "done_local", 1, 5)
		if out := engOutbox(t, env.st); len(out) != 0 {
			t.Fatalf("outbox = %+v, want empty", out)
		}
		if n := env.fake.writeCallCount(); n != 0 {
			t.Fatalf("remote write calls = %d, want 0", n)
		}
	})

	t.Run("local policy applies from local watched outbox", func(t *testing.T) {
		env := newEngineEnv(t)
		ids := addSeriesWithEpisodes(t, env, "s:500", 500, seasonOne(5))
		e5 := ids[epSpec{1, 5}]
		if err := env.st.SetItemWatched(e5, true); err != nil {
			t.Fatal(err)
		}
		engEnqueue(t, env.st, "episode:500:1:5", "watched", "set", 1, env.now.Unix(), e5)
		s := DefaultSettings()
		s.SeriesBackfill = BackfillLocal
		if _, err := env.run(s); err != nil {
			t.Fatalf("RunOnce: %v", err)
		}
		for i := 1; i <= 4; i++ {
			if w := engWatch(t, env.st, ids[epSpec{1, i}]); !w.Watched {
				t.Fatalf("E%02d watched = %+v, want auto local watched", i, w)
			}
			entity := fmt.Sprintf("episode:500:1:%d", i)
			if it := env.syncItem(entity); it == nil || !it.LocalOnlyWatched {
				t.Fatalf("%s sync item = %+v, want local-only", entity, it)
			}
		}
		requireBackfillRecord(t, env.st, env.libID, "s:500", "done_local", 1, 5)
		if out := engOutbox(t, env.st); len(out) != 0 {
			t.Fatalf("outbox = %+v, want empty", out)
		}
	})

	t.Run("sync policy applies and pushes", func(t *testing.T) {
		env := newEngineEnv(t)
		ids := addSeriesWithEpisodes(t, env, "s:500", 500, seasonOne(5))
		env.fake.setHistory(trakt.HistoryEvent{
			Type: "episode", ShowTMDB: 500, Season: 1, Episode: 5, PlayedAt: time.Unix(1_700_010_000, 0),
		})
		s := DefaultSettings()
		s.SeriesBackfill = BackfillSync
		sum1, err := env.run(s)
		if err != nil {
			t.Fatalf("first RunOnce: %v", err)
		}
		if sum1.Pushed != 0 {
			t.Fatalf("first Pushed = %d, want 0 (backfill enqueued for next round)", sum1.Pushed)
		}
		if sum1.Conflicts != 0 {
			t.Fatalf("first Conflicts = %d, want 0", sum1.Conflicts)
		}
		for i := 1; i <= 4; i++ {
			if w := engWatch(t, env.st, ids[epSpec{1, i}]); !w.Watched {
				t.Fatalf("E%02d watched = %+v, want auto sync watched", i, w)
			}
			entity := fmt.Sprintf("episode:500:1:%d", i)
			it := env.syncItem(entity)
			if it == nil || it.LocalOnlyWatched || it.BaseWatched || it.RemoteWatched {
				t.Fatalf("%s sync item = %+v, want baseline preserved (unwatched) before push", entity, it)
			}
		}
		requireBackfillRecord(t, env.st, env.libID, "s:500", "done_sync", 1, 5)
		if out := engOutbox(t, env.st); len(out) != 4 {
			t.Fatalf("outbox = %+v, want 4 watched.set rows", out)
		}
		sum2, err := env.run(s)
		if err != nil {
			t.Fatalf("second RunOnce: %v", err)
		}
		if sum2.Pushed != 4 {
			t.Fatalf("second Pushed = %d, want 4", sum2.Pushed)
		}
		if sum2.Conflicts != 0 {
			t.Fatalf("second Conflicts = %d, want 0", sum2.Conflicts)
		}
		adds := env.fake.addHistories()
		want := trakt.History{
			Shows: []trakt.Show{{TMDB: 500, Seasons: []trakt.Season{{Number: 1, Episodes: []int{1, 2, 3, 4}}}}},
		}
		if len(adds) != 1 || !reflect.DeepEqual(adds[0], want) {
			t.Fatalf("AddHistory = %+v, want [%+v]", adds, want)
		}
		for i := 1; i <= 4; i++ {
			entity := fmt.Sprintf("episode:500:1:%d", i)
			it := env.syncItem(entity)
			if it == nil || !it.BaseWatched || !it.RemoteWatched || it.LocalOnlyWatched {
				t.Fatalf("%s sync item = %+v, want pushed baseline/remote watched", entity, it)
			}
		}
		if out := engOutbox(t, env.st); len(out) != 0 {
			t.Fatalf("outbox after push = %+v, want empty", out)
		}
	})

	for _, policy := range []BackfillPolicy{BackfillLocal, BackfillSync} {
		t.Run(fmt.Sprintf("%s policy marks unmatched series locally and counts skipped", policy), func(t *testing.T) {
			env := newEngineEnv(t)
			ids := addSeriesWithEpisodes(t, env, "s:unmatched", 0, seasonOne(4))
			e4 := ids[epSpec{1, 4}]
			if err := env.st.SetItemWatched(e4, true); err != nil {
				t.Fatal(err)
			}
			s := DefaultSettings()
			s.SeriesBackfill = policy
			var sum Summary
			if err := env.eng.handleBackfillEvents(context.Background(), s, []int64{e4}, &sum); err != nil {
				t.Fatalf("handleBackfillEvents: %v", err)
			}
			if sum.Skipped != 3 {
				t.Fatalf("Skipped = %d, want 3 unmatched earlier episodes", sum.Skipped)
			}
			for i := 1; i <= 3; i++ {
				if w := engWatch(t, env.st, ids[epSpec{1, i}]); !w.Watched {
					t.Fatalf("E%02d watched = %+v, want locally marked", i, w)
				}
			}
			if out := engOutbox(t, env.st); len(out) != 0 {
				t.Fatalf("outbox = %+v, want empty for unmatched series", out)
			}
			if items, err := env.st.ListSyncItems(); err != nil || len(items) != 0 {
				t.Fatalf("sync items = %+v, %v; want none for unmatched series", items, err)
			}
			if n := env.fake.writeCallCount(); n != 0 {
				t.Fatalf("remote write calls = %d, want 0", n)
			}
		})
	}
}

func TestBackfillOnFirstSyncConfirm(t *testing.T) {
	t.Run("remote history candidate previewed and registered pending", func(t *testing.T) {
		env := initialEnv(t)
		ids := addSeriesWithEpisodes(t, env, "s:500", 500, seasonOne(5))
		env.fake.setHistory(trakt.HistoryEvent{
			Type: "episode", ShowTMDB: 500, Season: 1, Episode: 5, PlayedAt: time.Unix(1_700_020_000, 0),
		})
		pv, err := env.eng.Preview(context.Background(), DefaultSettings())
		if err != nil {
			t.Fatalf("Preview: %v", err)
		}
		if pv.BackfillSeries != 1 || pv.BackfillEpisodes != 4 {
			t.Fatalf("Preview backfill = %d/%d, want 1/4", pv.BackfillSeries, pv.BackfillEpisodes)
		}
		if recs, err := env.st.ListBackfill(); err != nil || len(recs) != 0 {
			t.Fatalf("Preview wrote backfill records = %+v, %v", recs, err)
		}
		if err := env.eng.ConfirmInitial(context.Background(), DefaultSettings()); err != nil {
			t.Fatalf("ConfirmInitial: %v", err)
		}
		if w := engWatch(t, env.st, ids[epSpec{1, 5}]); !w.Watched {
			t.Fatalf("E05 watched = %+v, want watched", w)
		}
		for i := 1; i <= 4; i++ {
			if w := engWatch(t, env.st, ids[epSpec{1, i}]); w.Watched {
				t.Fatalf("E%02d watched = %+v, want untouched by ask policy", i, w)
			}
		}
		requireBackfillRecord(t, env.st, env.libID, "s:500", "pending", 1, 5)
		if out := engOutbox(t, env.st); len(out) != 0 {
			t.Fatalf("outbox = %+v, want empty", out)
		}
		if n := env.fake.writeCallCount(); n != 0 {
			t.Fatalf("remote write calls = %d, want 0", n)
		}
		cands, err := env.eng.BackfillCandidates()
		if err != nil || len(cands) != 1 {
			t.Fatalf("BackfillCandidates = %+v, %v; want one candidate", cands, err)
		}
		want := episodeIDs(ids, epSpec{1, 1}, epSpec{1, 2}, epSpec{1, 3}, epSpec{1, 4})
		if !reflect.DeepEqual(cands[0].Earlier, want) {
			t.Fatalf("Earlier = %v, want %v", cands[0].Earlier, want)
		}
	})

	t.Run("local watched candidate previewed and registered pending", func(t *testing.T) {
		env := initialEnv(t)
		ids := addSeriesWithEpisodes(t, env, "s:500", 500, seasonOne(5))
		if err := env.st.SetItemWatched(ids[epSpec{1, 5}], true); err != nil {
			t.Fatal(err)
		}
		pv, err := env.eng.Preview(context.Background(), DefaultSettings())
		if err != nil {
			t.Fatalf("Preview: %v", err)
		}
		if pv.BackfillSeries != 1 || pv.BackfillEpisodes != 4 {
			t.Fatalf("Preview backfill = %d/%d, want 1/4", pv.BackfillSeries, pv.BackfillEpisodes)
		}
		if err := env.eng.ConfirmInitial(context.Background(), DefaultSettings()); err != nil {
			t.Fatalf("ConfirmInitial: %v", err)
		}
		for i := 1; i <= 4; i++ {
			if w := engWatch(t, env.st, ids[epSpec{1, i}]); w.Watched {
				t.Fatalf("E%02d watched = %+v, want untouched by ask policy", i, w)
			}
		}
		requireBackfillRecord(t, env.st, env.libID, "s:500", "pending", 1, 5)
		adds := env.fake.addHistories()
		wantHist := trakt.History{
			Shows: []trakt.Show{{TMDB: 500, Seasons: []trakt.Season{{Number: 1, Episodes: []int{5}}}}},
		}
		if len(adds) != 1 || !reflect.DeepEqual(adds[0], wantHist) {
			t.Fatalf("AddHistory = %+v, want [%+v]", adds, wantHist)
		}
	})

	t.Run("preview excludes dismissed watermark until a higher one appears", func(t *testing.T) {
		env := initialEnv(t)
		addSeriesWithEpisodes(t, env, "s:500", 500, seasonOne(8))
		if err := env.st.UpsertBackfill(scrape.BackfillRecord{
			LibraryID: env.libID, SeriesKey: "s:500", SeriesTMDB: 500,
			WatermarkSeason: 1, WatermarkEpisode: 5, State: "dismissed", UpdatedAt: env.now.Unix(),
		}); err != nil {
			t.Fatal(err)
		}
		env.fake.setHistory(trakt.HistoryEvent{
			Type: "episode", ShowTMDB: 500, Season: 1, Episode: 5, PlayedAt: time.Unix(1_700_020_000, 0),
		})
		pv, err := env.eng.Preview(context.Background(), DefaultSettings())
		if err != nil {
			t.Fatalf("Preview: %v", err)
		}
		if pv.BackfillSeries != 0 || pv.BackfillEpisodes != 0 {
			t.Fatalf("Preview backfill = %d/%d, want 0/0 for dismissed watermark", pv.BackfillSeries, pv.BackfillEpisodes)
		}
		env.fake.setHistory(
			trakt.HistoryEvent{Type: "episode", ShowTMDB: 500, Season: 1, Episode: 5, PlayedAt: time.Unix(1_700_020_000, 0)},
			trakt.HistoryEvent{Type: "episode", ShowTMDB: 500, Season: 1, Episode: 8, PlayedAt: time.Unix(1_700_021_000, 0)},
		)
		pv, err = env.eng.Preview(context.Background(), DefaultSettings())
		if err != nil {
			t.Fatalf("Preview higher watermark: %v", err)
		}
		if pv.BackfillSeries != 1 || pv.BackfillEpisodes != 6 {
			t.Fatalf("Preview backfill = %d/%d, want 1/6 for higher watermark", pv.BackfillSeries, pv.BackfillEpisodes)
		}
	})

	t.Run("off skips preview and confirm", func(t *testing.T) {
		env := initialEnv(t)
		ids := addSeriesWithEpisodes(t, env, "s:500", 500, seasonOne(5))
		env.fake.setHistory(trakt.HistoryEvent{
			Type: "episode", ShowTMDB: 500, Season: 1, Episode: 5, PlayedAt: time.Unix(1_700_020_000, 0),
		})
		s := DefaultSettings()
		s.SeriesBackfill = BackfillOff
		pv, err := env.eng.Preview(context.Background(), s)
		if err != nil {
			t.Fatalf("Preview: %v", err)
		}
		if pv.BackfillSeries != 0 || pv.BackfillEpisodes != 0 {
			t.Fatalf("Preview backfill = %d/%d, want 0/0 for off", pv.BackfillSeries, pv.BackfillEpisodes)
		}
		if err := env.eng.ConfirmInitial(context.Background(), s); err != nil {
			t.Fatalf("ConfirmInitial: %v", err)
		}
		if w := engWatch(t, env.st, ids[epSpec{1, 5}]); !w.Watched {
			t.Fatalf("E05 watched = %+v, want watched", w)
		}
		for i := 1; i <= 4; i++ {
			if w := engWatch(t, env.st, ids[epSpec{1, i}]); w.Watched {
				t.Fatalf("E%02d watched = %+v, want untouched", i, w)
			}
		}
		if recs, err := env.st.ListBackfill(); err != nil || len(recs) != 0 {
			t.Fatalf("backfill records = %+v, %v; want none", recs, err)
		}
	})
}

func TestBackfillApplyRollsBackOnFailureAndRetries(t *testing.T) {
	env := newEngineEnv(t)
	ids := addSeriesWithEpisodes(t, env, "s:500", 500, seasonOne(5))
	if err := env.st.SetItemWatched(ids[epSpec{1, 5}], true); err != nil {
		t.Fatal(err)
	}
	cand, err := DetectBackfill(env.st, ids[epSpec{1, 5}], DefaultSettings())
	if err != nil || cand == nil {
		t.Fatalf("DetectBackfill = %+v, %v; want candidate", cand, err)
	}
	requireBackfillRecord(t, env.st, env.libID, "s:500", "pending", 1, 5)

	if _, err := env.st.DB().Exec(`CREATE TRIGGER fail_outbox BEFORE INSERT ON trakt_outbox
		WHEN NEW.entity = 'episode:500:1:4'
		BEGIN SELECT RAISE(ABORT, 'injected outbox failure'); END`); err != nil {
		t.Fatalf("create failure trigger: %v", err)
	}
	if err := env.eng.ResolveBackfill(context.Background(), env.libID, "s:500", "sync"); err == nil {
		t.Fatal("ResolveBackfill sync succeeded despite injected outbox failure")
	}
	// Everything written before the failure must have been rolled back.
	requireBackfillRecord(t, env.st, env.libID, "s:500", "pending", 1, 5)
	for i := 1; i <= 4; i++ {
		if w := engWatch(t, env.st, ids[epSpec{1, i}]); w.Watched {
			t.Fatalf("E%02d watched after rollback = %+v, want untouched", i, w)
		}
	}
	if out := engOutbox(t, env.st); len(out) != 0 {
		t.Fatalf("outbox after rollback = %+v, want empty", out)
	}
	if items, err := env.st.ListSyncItems(); err != nil || len(items) != 0 {
		t.Fatalf("sync items after rollback = %+v, %v; want none", items, err)
	}

	if _, err := env.st.DB().Exec(`DROP TRIGGER fail_outbox`); err != nil {
		t.Fatalf("drop failure trigger: %v", err)
	}
	if err := env.eng.ResolveBackfill(context.Background(), env.libID, "s:500", "sync"); err != nil {
		t.Fatalf("ResolveBackfill sync after retry: %v", err)
	}
	requireBackfillRecord(t, env.st, env.libID, "s:500", "done_sync", 1, 5)
	if out := engOutbox(t, env.st); len(out) != 4 {
		t.Fatalf("outbox after retry = %+v, want 4 watched.set rows", out)
	}
	for i := 1; i <= 4; i++ {
		if w := engWatch(t, env.st, ids[epSpec{1, i}]); !w.Watched {
			t.Fatalf("E%02d watched after retry = %+v, want watched", i, w)
		}
	}
}

func TestBackfillReturnsDatabaseErrorsWithoutWritingDone(t *testing.T) {
	env := newEngineEnv(t)
	ids := addSeriesWithEpisodes(t, env, "s:500", 500, seasonOne(5))
	if err := env.st.SetItemWatched(ids[epSpec{1, 5}], true); err != nil {
		t.Fatal(err)
	}
	cand, err := DetectBackfill(env.st, ids[epSpec{1, 5}], DefaultSettings())
	if err != nil || cand == nil {
		t.Fatalf("DetectBackfill = %+v, %v; want candidate", cand, err)
	}
	requireBackfillRecord(t, env.st, env.libID, "s:500", "pending", 1, 5)

	if _, err := env.st.DB().Exec(`ALTER TABLE items RENAME TO items_unavailable`); err != nil {
		t.Fatalf("hide items table: %v", err)
	}
	if err := ApplyBackfill(context.Background(), env.eng, *cand, "sync"); err == nil {
		t.Fatal("ApplyBackfill succeeded despite unavailable items table")
	}
	requireBackfillRecord(t, env.st, env.libID, "s:500", "pending", 1, 5)
	if out := engOutbox(t, env.st); len(out) != 0 {
		t.Fatalf("outbox = %+v, want empty", out)
	}
	if items, err := env.st.ListSyncItems(); err != nil || len(items) != 0 {
		t.Fatalf("sync items = %+v, %v; want none", items, err)
	}
	if _, err := env.st.DB().Exec(`ALTER TABLE items_unavailable RENAME TO items`); err != nil {
		t.Fatalf("restore items table: %v", err)
	}
	if err := ApplyBackfill(context.Background(), env.eng, *cand, "sync"); err != nil {
		t.Fatalf("ApplyBackfill after restoring items: %v", err)
	}
	requireBackfillRecord(t, env.st, env.libID, "s:500", "done_sync", 1, 5)
}

func TestBackfillDetectReturnsStoreErrors(t *testing.T) {
	path := filepath.Join(t.TempDir(), "backfill_closed.db")
	st, err := scrape.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	lib, err := st.AddLibrary(filepath.Join(t.TempDir(), "media"), "tv")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertItems(lib.ID, []*scrape.Item{
		seriesItem("s:500", 500),
		episodeItem("e:s:500:1:1", "s:500", 1, 1),
		episodeItem("e:s:500:1:2", "s:500", 1, 2),
	}); err != nil {
		t.Fatal(err)
	}
	byKey, err := st.ItemsByLibrary(lib.ID)
	if err != nil {
		t.Fatal(err)
	}
	e2 := byKey["e:s:500:1:2"].ID
	if err := st.SetItemWatched(e2, true); err != nil {
		t.Fatal(err)
	}
	cand, err := DetectBackfill(st, e2, DefaultSettings())
	if err != nil || cand == nil {
		t.Fatalf("DetectBackfill = %+v, %v; want candidate", cand, err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	if got, err := DetectBackfill(st, e2, DefaultSettings()); err == nil || got != nil {
		t.Fatalf("DetectBackfill on closed store = %+v, %v; want error", got, err)
	}
	if err := ApplyBackfill(context.Background(), New(Options{Store: st}), *cand, "sync"); err == nil {
		t.Fatal("ApplyBackfill on closed store succeeded")
	}

	reopened, err := scrape.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = reopened.Close() }()
	rec, err := reopened.GetBackfill(lib.ID, "s:500")
	if err != nil || rec == nil || rec.State != "pending" {
		t.Fatalf("backfill record = %+v, %v; want pending after failed apply", rec, err)
	}
	if w, err := reopened.WatchedState(byKey["e:s:500:1:1"].ID); err != nil || w {
		t.Fatalf("E01 watched = %v, %v; want false", w, err)
	}
	if items, err := reopened.ListSyncItems(); err != nil || len(items) != 0 {
		t.Fatalf("sync items = %+v, %v; want none", items, err)
	}
}
