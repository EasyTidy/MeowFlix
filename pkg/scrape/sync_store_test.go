package scrape

import (
	"path/filepath"
	"reflect"
	"sort"
	"testing"
)

func openSyncStore(t *testing.T) *Store {
	t.Helper()
	st, err := Open(filepath.Join(t.TempDir(), "sync.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

func TestUserRatingRoundTrip(t *testing.T) {
	st := openSyncStore(t)

	if got, err := st.UserRating(1); err != nil || got != 0 {
		t.Fatalf("missing rating = %d, %v; want 0, nil", got, err)
	}
	if err := st.SetUserRating(1, 9); err != nil {
		t.Fatalf("set rating: %v", err)
	}
	if got, err := st.UserRating(1); err != nil || got != 9 {
		t.Fatalf("rating = %d, %v; want 9", got, err)
	}
	if err := st.SetUserRating(1, 3); err != nil {
		t.Fatalf("update rating: %v", err)
	}
	if err := st.SetUserRating(2, 7); err != nil {
		t.Fatalf("set second rating: %v", err)
	}
	got, err := st.UserRatings([]int64{1, 2, 3})
	if err != nil {
		t.Fatalf("ratings batch: %v", err)
	}
	if !reflect.DeepEqual(got, map[int64]int{1: 3, 2: 7}) {
		t.Fatalf("ratings batch = %v", got)
	}
	if got, err := st.UserRatings(nil); err != nil || len(got) != 0 {
		t.Fatalf("empty ratings batch = %v, %v", got, err)
	}

	if err := st.SetUserRating(1, 0); err != nil {
		t.Fatalf("clear rating: %v", err)
	}
	if got, err := st.UserRating(1); err != nil || got != 0 {
		t.Fatalf("cleared rating = %d, %v; want 0", got, err)
	}

	for _, bad := range []int{-1, 11} {
		if err := st.SetUserRating(2, bad); err == nil {
			t.Fatalf("SetUserRating(%d) accepted out-of-range value", bad)
		}
	}
	if got, err := st.UserRating(2); err != nil || got != 7 {
		t.Fatalf("rating changed by rejected values: %d, %v", got, err)
	}
}

func TestOutboxCoalescesByEntityField(t *testing.T) {
	st := openSyncStore(t)

	if err := st.EnqueueOutbox("movie:123", "progress", "set", 5, 100, 1); err != nil {
		t.Fatalf("enqueue first: %v", err)
	}
	if err := st.EnqueueOutbox("movie:123", "progress", "set", 10, 200, 2); err != nil {
		t.Fatalf("enqueue second: %v", err)
	}
	list, err := st.Outbox()
	if err != nil {
		t.Fatalf("outbox: %v", err)
	}
	if len(list) != 1 {
		t.Fatalf("outbox len = %d, want 1: %+v", len(list), list)
	}
	e := list[0]
	if e.Entity != "movie:123" || e.Field != "progress" || e.Op != "set" || e.Value != 10 ||
		e.ChangedAt != 200 || e.LocalItemID != 2 || e.ID == 0 {
		t.Fatalf("coalesced entry = %+v", e)
	}

	if err := st.EnqueueOutbox("movie:123", "watched", "set", 1, 300, 2); err != nil {
		t.Fatalf("enqueue other field: %v", err)
	}
	if list, err = st.Outbox(); err != nil || len(list) != 2 {
		t.Fatalf("outbox after second field = %d, %v", len(list), err)
	}
	if err := st.DeleteOutbox("movie:123", "progress"); err != nil {
		t.Fatalf("delete outbox: %v", err)
	}
	if list, err = st.Outbox(); err != nil || len(list) != 1 || list[0].Field != "watched" {
		t.Fatalf("outbox after delete = %+v, %v", list, err)
	}
	if err := st.ClearOutbox(); err != nil {
		t.Fatalf("clear outbox: %v", err)
	}
	if list, err = st.Outbox(); err != nil || len(list) != 0 {
		t.Fatalf("outbox after clear = %d, %v", len(list), err)
	}
}

func TestSyncStateResetClearsOnlyTraktTables(t *testing.T) {
	st := openSyncStore(t)
	lib, err := st.AddLibrary("/media/movies", "movies")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.ReplaceItems(lib.ID, []*Item{
		{Key: "m:1", Kind: KindMovie, Title: "Film", TMDBID: 123, Paths: []string{"/a.mkv"}, State: MatchAuto},
	}); err != nil {
		t.Fatal(err)
	}
	items, err := st.ItemsByLibrary(lib.ID)
	if err != nil {
		t.Fatal(err)
	}
	itemID := items["m:1"].ID
	if err := st.SetItemWatched(itemID, true); err != nil {
		t.Fatal(err)
	}
	if err := st.SetUserRating(itemID, 8); err != nil {
		t.Fatal(err)
	}
	if err := st.SetSettings(map[string]string{
		"trakt.account_id": "acct-1", "trakt.access_token": "tok",
	}); err != nil {
		t.Fatal(err)
	}

	if err := st.SetSyncMeta("device_id", "dev-1"); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertSyncItem(SyncItem{Entity: "movie:123", LocalItemID: itemID, Kind: "movie", TMDBID: 123}); err != nil {
		t.Fatal(err)
	}
	if err := st.EnqueueOutbox("movie:123", "watched", "set", 1, 100, itemID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.AddConflict(ConflictRecord{Entity: "movie:123", Field: "rating", CreatedAt: 100}); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertBackfill(BackfillRecord{
		LibraryID: lib.ID, SeriesKey: "s:1", SeriesTMDB: 456, State: "pending", UpdatedAt: 100,
	}); err != nil {
		t.Fatal(err)
	}

	if err := st.ResetTraktSyncState(); err != nil {
		t.Fatalf("reset: %v", err)
	}

	if got, err := st.SyncMeta("device_id"); err != nil || got != "" {
		t.Fatalf("meta after reset = %q, %v", got, err)
	}
	if it, err := st.GetSyncItem("movie:123"); err != nil || it != nil {
		t.Fatalf("sync item after reset = %+v, %v", it, err)
	}
	if list, err := st.Outbox(); err != nil || len(list) != 0 {
		t.Fatalf("outbox after reset = %d, %v", len(list), err)
	}
	if list, err := st.PendingConflicts(); err != nil || len(list) != 0 {
		t.Fatalf("pending conflicts after reset = %d, %v", len(list), err)
	}
	if list, err := st.ListConflicts(10); err != nil || len(list) != 0 {
		t.Fatalf("conflicts after reset = %d, %v", len(list), err)
	}
	if list, err := st.ListBackfill(); err != nil || len(list) != 0 {
		t.Fatalf("backfill after reset = %d, %v", len(list), err)
	}

	// Local media state and credentials are kept.
	if got, err := st.GetItem(itemID); err != nil || got.ID != itemID {
		t.Fatalf("item after reset = %+v, %v", got, err)
	}
	watch, err := st.ProgressBatch([]int64{itemID})
	if err != nil {
		t.Fatal(err)
	}
	if w, ok := watch[itemID]; !ok || !w.Watched {
		t.Fatalf("play history after reset = %+v, %v", watch, err)
	}
	if got, err := st.UserRating(itemID); err != nil || got != 8 {
		t.Fatalf("user rating after reset = %d, %v", got, err)
	}
	settings, err := st.Settings()
	if err != nil {
		t.Fatal(err)
	}
	if settings["trakt.account_id"] != "acct-1" || settings["trakt.access_token"] != "tok" {
		t.Fatalf("settings changed by reset: %v", settings)
	}
}

func TestStoreSyncMappingMultipleCopies(t *testing.T) {
	st := openSyncStore(t)
	libA, err := st.AddLibrary("/media/a", "auto")
	if err != nil {
		t.Fatal(err)
	}
	libB, err := st.AddLibrary("/media/b", "auto")
	if err != nil {
		t.Fatal(err)
	}
	itemsA := []*Item{
		{Key: "m:film", Kind: KindMovie, Title: "Film", TMDBID: 123, Paths: []string{"/a/film.mkv"}, State: MatchAuto},
		{Key: "m:other", Kind: KindMovie, Title: "Other", TMDBID: 999, Paths: []string{"/a/other.mkv"}, State: MatchAuto},
		{Key: "s:showA", Kind: KindSeries, Title: "Show", SeriesKey: "s:showA", TMDBID: 456, Paths: []string{"/a/show"}, State: MatchAuto},
		{Key: "e:showA:1:2", Kind: KindEpisode, Title: "S1E2", SeriesKey: "s:showA", Season: 1, Episode: 2, Paths: []string{"/a/s01e02.mkv"}},
		{Key: "e:showA:1:3", Kind: KindEpisode, Title: "S1E3", SeriesKey: "s:showA", Season: 1, Episode: 3, Paths: []string{"/a/s01e03.mkv"}},
	}
	itemsB := []*Item{
		{Key: "m:film", Kind: KindMovie, Title: "Film", TMDBID: 123, Paths: []string{"/b/film.mkv"}, State: MatchAuto},
		{Key: "s:showB", Kind: KindSeries, Title: "Show", SeriesKey: "s:showB", TMDBID: 456, Paths: []string{"/b/show"}, State: MatchAuto},
		{Key: "e:showB:1:2", Kind: KindEpisode, Title: "S1E2", SeriesKey: "s:showB", Season: 1, Episode: 2, Paths: []string{"/b/s01e02.mkv"}},
		{Key: "e:showB:2:2", Kind: KindEpisode, Title: "S2E2", SeriesKey: "s:showB", Season: 2, Episode: 2, Paths: []string{"/b/s02e02.mkv"}},
		{Key: "s:other", Kind: KindSeries, Title: "Other Show", SeriesKey: "s:other", TMDBID: 789, Paths: []string{"/b/other"}, State: MatchAuto},
		{Key: "e:other:1:2", Kind: KindEpisode, Title: "Other S1E2", SeriesKey: "s:other", Season: 1, Episode: 2, Paths: []string{"/b/other-s01e02.mkv"}},
	}
	if err := st.ReplaceItems(libA.ID, itemsA); err != nil {
		t.Fatal(err)
	}
	if err := st.ReplaceItems(libB.ID, itemsB); err != nil {
		t.Fatal(err)
	}
	byA, err := st.ItemsByLibrary(libA.ID)
	if err != nil {
		t.Fatal(err)
	}
	byB, err := st.ItemsByLibrary(libB.ID)
	if err != nil {
		t.Fatal(err)
	}

	assertIDs := func(name string, got []int64, want ...int64) {
		t.Helper()
		sort.Slice(got, func(i, j int) bool { return got[i] < got[j] })
		sort.Slice(want, func(i, j int) bool { return want[i] < want[j] })
		if len(got) == 0 && len(want) == 0 {
			return
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("%s = %v, want %v", name, got, want)
		}
	}

	got, err := st.LocalItemsForEntity("movie:123")
	if err != nil {
		t.Fatal(err)
	}
	assertIDs("movie:123", got, byA["m:film"].ID, byB["m:film"].ID)

	got, err = st.LocalItemsForEntity("episode:456:1:2")
	if err != nil {
		t.Fatal(err)
	}
	assertIDs("episode:456:1:2", got, byA["e:showA:1:2"].ID, byB["e:showB:1:2"].ID)

	got, err = st.LocalItemsForEntity("episode:456:1:3")
	if err != nil {
		t.Fatal(err)
	}
	assertIDs("episode:456:1:3", got, byA["e:showA:1:3"].ID)

	got, err = st.LocalItemsForEntity("episode:456:2:2")
	if err != nil {
		t.Fatal(err)
	}
	assertIDs("episode:456:2:2", got, byB["e:showB:2:2"].ID)

	got, err = st.LocalItemsForEntity("movie:999")
	if err != nil {
		t.Fatal(err)
	}
	assertIDs("movie:999", got, byA["m:other"].ID)

	for _, missing := range []string{"movie:404", "episode:456:1:9", "episode:789:1:3", "bogus"} {
		got, err = st.LocalItemsForEntity(missing)
		if err != nil {
			t.Fatalf("%s: %v", missing, err)
		}
		if len(got) != 0 {
			t.Fatalf("%s = %v, want none", missing, got)
		}
	}
}

func TestBackfillStateRoundTrip(t *testing.T) {
	st := openSyncStore(t)

	first := BackfillRecord{
		LibraryID: 7, SeriesKey: "s:1", SeriesTMDB: 456,
		WatermarkSeason: 1, WatermarkEpisode: 5, State: "pending", UpdatedAt: 100,
	}
	if err := st.UpsertBackfill(first); err != nil {
		t.Fatal(err)
	}
	list, err := st.ListBackfill()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0] != first {
		t.Fatalf("backfill after insert = %+v, %v", list, err)
	}

	second := first
	second.WatermarkEpisode = 6
	second.State = "done_local"
	second.UpdatedAt = 200
	if err := st.UpsertBackfill(second); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertBackfill(BackfillRecord{
		LibraryID: 8, SeriesKey: "s:1", SeriesTMDB: 789, State: "dismissed", UpdatedAt: 300,
	}); err != nil {
		t.Fatal(err)
	}
	list, err = st.ListBackfill()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 {
		t.Fatalf("backfill len = %d, want 2: %+v", len(list), list)
	}
	byKey := map[[2]any]BackfillRecord{}
	for _, b := range list {
		byKey[[2]any{b.LibraryID, b.SeriesKey}] = b
	}
	if got := byKey[[2]any{int64(7), "s:1"}]; got != second {
		t.Fatalf("upserted backfill = %+v, want %+v", got, second)
	}
	if got := byKey[[2]any{int64(8), "s:1"}]; got.State != "dismissed" || got.SeriesTMDB != 789 || got.UpdatedAt != 300 {
		t.Fatalf("dismissed backfill = %+v", got)
	}
}

func TestSyncMetaRoundTrip(t *testing.T) {
	st := openSyncStore(t)
	if got, err := st.SyncMeta("device_id"); err != nil || got != "" {
		t.Fatalf("missing meta = %q, %v", got, err)
	}
	if err := st.SetSyncMeta("device_id", "abc"); err != nil {
		t.Fatal(err)
	}
	if err := st.SetSyncMeta("device_id", "def"); err != nil {
		t.Fatal(err)
	}
	if got, err := st.SyncMeta("device_id"); err != nil || got != "def" {
		t.Fatalf("meta = %q, %v", got, err)
	}
	if err := st.DeleteSyncMeta("device_id"); err != nil {
		t.Fatal(err)
	}
	if got, err := st.SyncMeta("device_id"); err != nil || got != "" {
		t.Fatalf("deleted meta = %q, %v", got, err)
	}
}

func TestSyncItemRoundTrip(t *testing.T) {
	st := openSyncStore(t)
	if it, err := st.GetSyncItem("movie:1"); err != nil || it != nil {
		t.Fatalf("missing sync item = %+v, %v", it, err)
	}
	want := SyncItem{
		Entity: "episode:456:1:2", LocalItemID: 11, Kind: "episode", TMDBID: 456, Season: 1, Episode: 2, TraktID: 99,
		BaseWatched: true, BaseWatchedAt: 105, BaseProgress: 42.5, BaseRating: 8, BaseSyncedAt: 100,
		RemoteWatched: true, RemoteWatchedAt: 110, RemoteProgress: 50, RemoteProgressAt: 120,
		RemoteRating: 9, RemoteRatedAt: 130, LocalOnlyWatched: true, UpdatedAt: 140,
	}
	if err := st.UpsertSyncItem(want); err != nil {
		t.Fatal(err)
	}
	got, err := st.GetSyncItem(want.Entity)
	if err != nil || got == nil {
		t.Fatalf("get sync item = %+v, %v", got, err)
	}
	if *got != want {
		t.Fatalf("sync item = %+v, want %+v", *got, want)
	}

	want.BaseWatched = false
	want.RemoteProgress = 60
	want.UpdatedAt = 150
	if err := st.UpsertSyncItem(want); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertSyncItem(SyncItem{Entity: "movie:1", Kind: "movie", TMDBID: 1}); err != nil {
		t.Fatal(err)
	}
	list, err := st.ListSyncItems()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list[0] != want || list[1].Entity != "movie:1" {
		t.Fatalf("sync items = %+v, %v", list, err)
	}
	if err := st.DeleteSyncItem(want.Entity); err != nil {
		t.Fatal(err)
	}
	if it, err := st.GetSyncItem(want.Entity); err != nil || it != nil {
		t.Fatalf("deleted sync item = %+v, %v", it, err)
	}
}

func TestConflictLifecycle(t *testing.T) {
	st := openSyncStore(t)
	pendingID, err := st.AddConflict(ConflictRecord{
		Entity: "movie:1", Field: "progress", LocalValue: "5", RemoteValue: "10",
		LocalAt: 100, RemoteAt: 200, CreatedAt: 1000,
	})
	if err != nil || pendingID == 0 {
		t.Fatalf("add pending conflict = %d, %v", pendingID, err)
	}
	autoID, err := st.AddConflict(ConflictRecord{
		Entity: "movie:2", Field: "rating", LocalValue: "8", RemoteValue: "9",
		LocalAt: 300, RemoteAt: 400, Resolution: "auto:farthest", ResolvedValue: "9",
		CreatedAt: 2000, ResolvedAt: 2000,
	})
	if err != nil || autoID == 0 {
		t.Fatalf("add resolved conflict = %d, %v", autoID, err)
	}

	pending, err := st.PendingConflicts()
	if err != nil || len(pending) != 1 {
		t.Fatalf("pending conflicts = %+v, %v", pending, err)
	}
	p := pending[0]
	if p.ID != pendingID || p.Resolution != "pending" || p.LocalValue != "5" || p.RemoteValue != "10" ||
		p.LocalAt != 100 || p.RemoteAt != 200 || p.CreatedAt != 1000 {
		t.Fatalf("pending conflict = %+v", p)
	}

	all, err := st.ListConflicts(10)
	if err != nil || len(all) != 2 || all[0].ID != autoID || all[1].ID != pendingID {
		t.Fatalf("list conflicts = %+v, %v", all, err)
	}
	if limited, err := st.ListConflicts(1); err != nil || len(limited) != 1 || limited[0].ID != autoID {
		t.Fatalf("limited conflicts = %+v, %v", limited, err)
	}

	if err := st.ResolveConflict(pendingID, "remote", "10", 3000); err != nil {
		t.Fatalf("resolve conflict: %v", err)
	}
	if pending, err = st.PendingConflicts(); err != nil || len(pending) != 0 {
		t.Fatalf("pending after resolve = %+v, %v", pending, err)
	}
	all, err = st.ListConflicts(10)
	if err != nil || len(all) != 2 {
		t.Fatalf("list after resolve = %+v, %v", all, err)
	}
	var resolved ConflictRecord
	for _, c := range all {
		if c.ID == pendingID {
			resolved = c
		}
	}
	if resolved.Resolution != "remote" || resolved.ResolvedValue != "10" || resolved.ResolvedAt != 3000 {
		t.Fatalf("resolved conflict = %+v", resolved)
	}
}

func TestEpisodesForShowTMDB(t *testing.T) {
	st := openSyncStore(t)
	lib, err := st.AddLibrary("/media/tv", "tv")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.ReplaceItems(lib.ID, []*Item{
		{Key: "s:1", Kind: KindSeries, Title: "Show", TMDBID: 800, Paths: []string{"/s1"}, State: MatchAuto},
		{Key: "e:1:1:2", Kind: KindEpisode, Title: "E2", SeriesKey: "s:1", Season: 1, Episode: 2, Paths: []string{"/s1e2.mkv"}, State: MatchAuto},
		{Key: "e:1:1:1", Kind: KindEpisode, Title: "E1", SeriesKey: "s:1", Season: 1, Episode: 1, Paths: []string{"/s1e1.mkv"}, State: MatchAuto},
		{Key: "e:1:0:1", Kind: KindEpisode, Title: "Special", SeriesKey: "s:1", Season: 0, Episode: 1, Paths: []string{"/s0e1.mkv"}, State: MatchAuto},
		{Key: "s:2", Kind: KindSeries, Title: "Other", TMDBID: 801, Paths: []string{"/s2"}, State: MatchAuto},
		{Key: "e:2:1:1", Kind: KindEpisode, Title: "Other E1", SeriesKey: "s:2", Season: 1, Episode: 1, Paths: []string{"/s2e1.mkv"}, State: MatchAuto},
	}); err != nil {
		t.Fatal(err)
	}
	eps, err := st.EpisodesForShowTMDB(800)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, ep := range eps {
		got = append(got, ep.Key)
	}
	want := []string{"e:1:1:1", "e:1:1:2"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("EpisodesForShowTMDB(800) = %v, want %v", got, want)
	}
	if eps, err := st.EpisodesForShowTMDB(0); err != nil || len(eps) != 0 {
		t.Fatalf("EpisodesForShowTMDB(0) = %+v, %v; want empty", eps, err)
	}
}

func TestDeleteOutboxIfIsConditional(t *testing.T) {
	st := openSyncStore(t)
	if err := st.EnqueueOutbox("movie:1", "watched", "set", 1, 100, 1); err != nil {
		t.Fatal(err)
	}
	if ok, err := st.DeleteOutboxIf("movie:1", "watched", "set", 2, 100); err != nil || ok {
		t.Fatalf("mismatched value deleted = %v, %v; want false", ok, err)
	}
	if ok, err := st.DeleteOutboxIf("movie:1", "watched", "set", 1, 101); err != nil || ok {
		t.Fatalf("mismatched changed_at deleted = %v, %v; want false", ok, err)
	}
	if list, err := st.Outbox(); err != nil || len(list) != 1 {
		t.Fatalf("outbox after mismatches = %+v, %v; want 1", list, err)
	}
	if ok, err := st.DeleteOutboxIf("movie:1", "watched", "set", 1, 100); err != nil || !ok {
		t.Fatalf("matching delete = %v, %v; want true", ok, err)
	}
	if list, err := st.Outbox(); err != nil || len(list) != 0 {
		t.Fatalf("outbox after delete = %+v, %v; want empty", list, err)
	}

	if err := st.EnqueueOutbox("movie:2", "progress", "set", 20, 100, 1); err != nil {
		t.Fatal(err)
	}
	if err := st.EnqueueOutbox("movie:2", "progress", "set", 30, 200, 1); err != nil {
		t.Fatal(err)
	}
	if ok, err := st.DeleteOutboxIf("movie:2", "progress", "set", 20, 100); err != nil || ok {
		t.Fatalf("stale snapshot delete = %v, %v; want false", ok, err)
	}
	list, err := st.Outbox()
	if err != nil || len(list) != 1 || list[0].Value != 30 || list[0].ChangedAt != 200 {
		t.Fatalf("outbox after stale delete = %+v, %v; want newer edit", list, err)
	}
	if ok, err := st.DeleteOutboxIf("movie:2", "progress", "set", 30, 200); err != nil || !ok {
		t.Fatalf("newer delete = %v, %v; want true", ok, err)
	}
}

func TestSetSyncedProgressKeepsWatchedFlag(t *testing.T) {
	st := openSyncStore(t)
	lib, err := st.AddLibrary("/media/syncprogress", "movies")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.ReplaceItems(lib.ID, []*Item{
		{Key: "m:1", Kind: KindMovie, Title: "One", TMDBID: 1, Paths: []string{"/1.mkv"}, State: MatchAuto},
		{Key: "m:2", Kind: KindMovie, Title: "Two", TMDBID: 2, Paths: []string{"/2.mkv"}, State: MatchAuto},
	}); err != nil {
		t.Fatal(err)
	}
	items, err := st.ItemsByLibrary(lib.ID)
	if err != nil {
		t.Fatal(err)
	}
	id1, id2 := items["m:1"].ID, items["m:2"].ID

	if err := st.SetSyncedProgress(id1, 96, 100); err != nil {
		t.Fatal(err)
	}
	info, err := st.ProgressBatch([]int64{id1, id2})
	if err != nil {
		t.Fatal(err)
	}
	w := info[id1]
	if w.Watched || w.Position != 96 || w.Duration != 100 {
		t.Fatalf("new synced progress = %+v, want unwatched 96/100", w)
	}
	if err := st.SetItemWatched(id1, true); err != nil {
		t.Fatal(err)
	}
	if err := st.SetSyncedProgress(id1, 40, 100); err != nil {
		t.Fatal(err)
	}
	info, err = st.ProgressBatch([]int64{id1, id2})
	if err != nil {
		t.Fatal(err)
	}
	if w = info[id1]; !w.Watched || w.Position != 40 || w.Duration != 100 {
		t.Fatalf("rewatch synced progress = %+v, want watched preserved at 40/100", w)
	}
	if err := st.SetSyncedProgress(id1, 99, 100); err != nil {
		t.Fatal(err)
	}
	info, err = st.ProgressBatch([]int64{id1})
	if err != nil {
		t.Fatal(err)
	}
	if w = info[id1]; !w.Watched || w.Position != 99 {
		t.Fatalf("watched synced progress at 99%% = %+v, want watched preserved", w)
	}
	if err := st.SetSyncedProgress(id2, 96, 100); err != nil {
		t.Fatal(err)
	}
	info, err = st.ProgressBatch([]int64{id2})
	if err != nil {
		t.Fatal(err)
	}
	if w = info[id2]; w.Watched || w.Position != 96 {
		t.Fatalf("new item synced progress at 96%% = %+v, want unwatched", w)
	}
}

func TestLocalUpdatedAtQueries(t *testing.T) {
	st := openSyncStore(t)
	lib, err := st.AddLibrary("/media/sync", "movies")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertItems(lib.ID, []*Item{{
		Key: "m:10", Kind: KindMovie, Title: "m:10", Paths: []string{"/m:10.mkv"}, State: MatchAuto,
	}}); err != nil {
		t.Fatal(err)
	}
	byKey, err := st.ItemsByLibrary(lib.ID)
	if err != nil || byKey["m:10"] == nil {
		t.Fatalf("items = %+v, %v", byKey, err)
	}
	id := byKey["m:10"].ID

	if at, ok, err := st.ProgressUpdatedAt(id); err != nil || ok || at != 0 {
		t.Fatalf("missing progress timestamp = %d, %v, %v; want 0, false, nil", at, ok, err)
	}
	if at, ok, err := st.UserRatingUpdatedAt(id); err != nil || ok || at != 0 {
		t.Fatalf("missing rating timestamp = %d, %v, %v; want 0, false, nil", at, ok, err)
	}

	if err := st.SetProgress(id, 30, 100); err != nil {
		t.Fatalf("SetProgress: %v", err)
	}
	at, ok, err := st.ProgressUpdatedAt(id)
	if err != nil || !ok || at <= 0 {
		t.Fatalf("progress timestamp = %d, %v, %v; want positive ok", at, ok, err)
	}

	if err := st.SetUserRating(id, 8); err != nil {
		t.Fatalf("SetUserRating: %v", err)
	}
	ratAt, ok, err := st.UserRatingUpdatedAt(id)
	if err != nil || !ok || ratAt <= 0 {
		t.Fatalf("rating timestamp = %d, %v, %v; want positive ok", ratAt, ok, err)
	}

	if err := st.SetUserRating(id, 0); err != nil {
		t.Fatalf("clear rating: %v", err)
	}
	if at, ok, err := st.UserRatingUpdatedAt(id); err != nil || ok || at != 0 {
		t.Fatalf("cleared rating timestamp = %d, %v, %v; want 0, false, nil", at, ok, err)
	}
}
