package scrape

import (
	"errors"
	"path/filepath"
	"testing"
)

// newTestStore opens a fresh index with one library for visibility tests.
func newTestStore(t *testing.T) *Store {
	t.Helper()
	st, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if _, err := st.AddLibrary("/media/test", "movies"); err != nil {
		t.Fatal(err)
	}
	return st
}

// mustInsert upserts one item into the first library and returns its row id.
func mustInsert(t *testing.T, st *Store, it Item) int64 {
	t.Helper()
	libs, err := st.Libraries()
	if err != nil || len(libs) == 0 {
		t.Fatalf("no library configured: %v", err)
	}
	insert := it
	if insert.Paths == nil {
		insert.Paths = []string{"/media/test/" + insert.Key + ".mkv"}
	}
	if insert.State == "" {
		insert.State = MatchAuto
	}
	if err := st.UpsertItems(libs[0].ID, []*Item{&insert}); err != nil {
		t.Fatal(err)
	}
	var id int64
	if err := st.DB().QueryRow(`SELECT id FROM items WHERE library_id = ? AND key = ?`, libs[0].ID, it.Key).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestVisibilityFilters(t *testing.T) {
	st := newTestStore(t)
	libs, err := st.Libraries()
	if err != nil || len(libs) == 0 {
		t.Fatalf("libraries: %+v %v", libs, err)
	}
	libID := libs[0].ID
	idA := mustInsert(t, st, Item{Key: "a", Kind: KindMovie, Title: "Normal", Genres: []string{"Drama"}})
	idB := mustInsert(t, st, Item{Key: "b", Kind: KindMovie, Title: "Secret", Private: true, Genres: []string{"Drama"}})
	idC := mustInsert(t, st, Item{Key: "c", Kind: KindMovie, Title: "Adult", Adult: true, Genres: []string{"Drama"}})
	for _, id := range []int64{idA, idB, idC} {
		if err := st.SetProgress(id, 10, 100); err != nil {
			t.Fatal(err)
		}
	}

	both := Visibility{IncludePrivate: true, IncludeAdult: true}
	priv := Visibility{IncludePrivate: true}

	items, total, err := st.ListItems(Query{})
	if err != nil || total != 1 || len(items) != 1 || items[0].Title != "Normal" {
		t.Fatalf("default ListItems = %+v total=%d err=%v, want only Normal", items, total, err)
	}
	items, total, err = st.ListItems(Query{Visibility: both})
	if err != nil || total != 3 || len(items) != 3 {
		t.Fatalf("both ListItems = %+v total=%d err=%v, want 3", items, total, err)
	}
	items, total, err = st.ListItems(Query{Visibility: priv})
	if err != nil || total != 2 || len(items) != 2 {
		t.Fatalf("private ListItems = %+v total=%d err=%v, want 2", items, total, err)
	}

	// Flags round-trip through itemColumns/scanItem.
	got, err := st.GetItem(idB)
	if err != nil || !got.Private || got.Adult {
		t.Fatalf("GetItem(secret) = %+v %v, want private only", got, err)
	}
	got, err = st.GetItem(idC)
	if err != nil || got.Private || !got.Adult {
		t.Fatalf("GetItem(adult) = %+v %v, want adult only", got, err)
	}

	// RandomItem honours the same visibility filter.
	for i := 0; i < 20; i++ {
		it, err := st.RandomItem(Query{})
		if err != nil || it == nil || it.Key != "a" {
			t.Fatalf("default RandomItem = %+v %v, want a", it, err)
		}
	}
	for i := 0; i < 20; i++ {
		it, err := st.RandomItem(Query{Visibility: priv})
		if err != nil || it == nil || (it.Key != "a" && it.Key != "b") {
			t.Fatalf("private RandomItem = %+v %v, want a or b", it, err)
		}
	}

	// Counts default hides both, variadic visibility opts in.
	counts, err := st.Counts(libID)
	if err != nil || counts[KindMovie] != 1 {
		t.Fatalf("default Counts = %v %v, want 1 movie", counts, err)
	}
	counts, err = st.Counts(libID, priv)
	if err != nil || counts[KindMovie] != 2 {
		t.Fatalf("private Counts = %v %v, want 2 movies", counts, err)
	}
	counts, err = st.Counts(libID, both)
	if err != nil || counts[KindMovie] != 3 {
		t.Fatalf("both Counts = %v %v, want 3 movies", counts, err)
	}
	counts, err = st.Counts(0)
	if err != nil || counts[KindMovie] != 1 {
		t.Fatalf("default all-libraries Counts = %v %v, want 1 movie", counts, err)
	}

	// GenreCounts follows the same rules.
	gc, err := st.GenreCounts(libID)
	if err != nil || len(gc) != 1 || gc[0].Name != "Drama" || gc[0].Count != 1 {
		t.Fatalf("default GenreCounts = %+v %v, want Drama=1", gc, err)
	}
	gc, err = st.GenreCounts(libID, priv)
	if err != nil || len(gc) != 1 || gc[0].Count != 2 {
		t.Fatalf("private GenreCounts = %+v %v, want Drama=2", gc, err)
	}
	gc, err = st.GenreCounts(libID, both)
	if err != nil || len(gc) != 1 || gc[0].Count != 3 {
		t.Fatalf("both GenreCounts = %+v %v, want Drama=3", gc, err)
	}

	// Continue / ContinuePage filter hidden items out of both list and total.
	cont, total, err := st.ContinuePage(libID, 0, 10)
	if err != nil || total != 1 || len(cont) != 1 || cont[0].Title != "Normal" {
		t.Fatalf("default ContinuePage = %+v total=%d err=%v, want only Normal", cont, total, err)
	}
	cont, total, err = st.ContinuePage(libID, 0, 10, priv)
	if err != nil || total != 2 || len(cont) != 2 {
		t.Fatalf("private ContinuePage = %+v total=%d err=%v, want 2", cont, total, err)
	}
	cont, total, err = st.ContinuePage(libID, 0, 10, both)
	if err != nil || total != 3 || len(cont) != 3 {
		t.Fatalf("both ContinuePage = %+v total=%d err=%v, want 3", cont, total, err)
	}
	cont, err = st.Continue(libID, 10)
	if err != nil || len(cont) != 1 || cont[0].Title != "Normal" {
		t.Fatalf("default Continue = %+v %v, want only Normal", cont, err)
	}
	cont, err = st.Continue(libID, 10, both)
	if err != nil || len(cont) != 3 {
		t.Fatalf("both Continue = %+v %v, want 3", cont, err)
	}
}

func TestGenresHonorVisibility(t *testing.T) {
	st := newTestStore(t)
	libs, err := st.Libraries()
	if err != nil || len(libs) == 0 {
		t.Fatalf("libraries: %+v %v", libs, err)
	}
	libID := libs[0].ID
	mustInsert(t, st, Item{Key: "pub", Kind: KindMovie, Title: "Pub", Genres: []string{"Drama"}})
	mustInsert(t, st, Item{Key: "priv", Kind: KindMovie, Title: "Priv", Private: true, Genres: []string{"Secret"}})
	mustInsert(t, st, Item{Key: "adult", Kind: KindMovie, Title: "Adult", Adult: true, Genres: []string{"Late"}})

	got, err := st.Genres(libID)
	if err != nil || len(got) != 1 || got[0] != "Drama" {
		t.Fatalf("default Genres = %v %v, want [Drama]", got, err)
	}
	got, err = st.Genres(libID, Visibility{IncludeAdult: true})
	if err != nil || len(got) != 2 || got[0] != "Drama" || got[1] != "Late" {
		t.Fatalf("adult Genres = %v %v, want [Drama Late]", got, err)
	}
	got, err = st.Genres(libID, Visibility{IncludePrivate: true, IncludeAdult: true})
	if err != nil || len(got) != 3 {
		t.Fatalf("all Genres = %v %v, want 3 genres", got, err)
	}
}

func TestMigrateRenamedItemsPreservesFlags(t *testing.T) {
	st := newTestStore(t)
	libs, err := st.Libraries()
	if err != nil || len(libs) == 0 {
		t.Fatalf("libraries: %+v %v", libs, err)
	}
	mustInsert(t, st, Item{Key: "m:old", Kind: KindMovie, Title: "Old", Private: true, Adult: true})
	mustInsert(t, st, Item{Key: "m:new", Kind: KindMovie, Title: "New"})
	if err := st.MigrateRenamedItems(libs[0].ID, map[string]string{"m:old": "m:new"}); err != nil {
		t.Fatal(err)
	}
	it, err := st.ItemByKey(KindMovie, "m:new")
	if err != nil || it == nil || !it.Private || !it.Adult {
		t.Fatalf("renamed item = %+v %v, want private+adult", it, err)
	}
}

func TestSplitItemPreservesFlags(t *testing.T) {
	st := newTestStore(t)
	id := mustInsert(t, st, Item{
		Key: "m:multi", Kind: KindMovie, Title: "Multi", Private: true, Adult: true,
		Paths: []string{"/media/test/a.mkv", "/media/test/b.mkv"},
	})
	split, err := st.SplitItem(id, "/media/test/b.mkv")
	if err != nil {
		t.Fatal(err)
	}
	if !split.Private || !split.Adult {
		t.Fatalf("returned split item flags = %+v", split)
	}
	stored, err := st.GetItem(split.ID)
	if err != nil || !stored.Private || !stored.Adult {
		t.Fatalf("stored split item = %+v %v, want private+adult", stored, err)
	}
	orig, err := st.GetItem(id)
	if err != nil || !orig.Private || !orig.Adult {
		t.Fatalf("original item = %+v %v, want flags kept", orig, err)
	}
}

func TestCombineItemsPreservesFlags(t *testing.T) {
	st := newTestStore(t)
	// The matched public row is the target; the marked version is folded in.
	pubID := mustInsert(t, st, Item{Key: "m:pub", Kind: KindMovie, Title: "Pub", TMDBID: 42, State: MatchAuto})
	privID := mustInsert(t, st, Item{Key: "m:priv", Kind: KindMovie, Title: "Priv", Private: true, Adult: true})
	combined, err := st.CombineItems([]int64{pubID, privID})
	if err != nil {
		t.Fatal(err)
	}
	if combined.ID != pubID || !combined.Private || !combined.Adult {
		t.Fatalf("combined = %+v, want target with private+adult", combined)
	}
	got, err := st.GetItem(pubID)
	if err != nil || !got.Private || !got.Adult || len(got.Paths) != 2 {
		t.Fatalf("stored combined = %+v %v, want private+adult with 2 paths", got, err)
	}
}

func TestMergeDuplicatesPreservesFlags(t *testing.T) {
	st := newTestStore(t)
	libs, err := st.Libraries()
	if err != nil || len(libs) == 0 {
		t.Fatalf("libraries: %+v %v", libs, err)
	}
	if err := st.ReplaceItems(libs[0].ID, []*Item{
		{Key: "s:en", Kind: KindSeries, Title: "Show", SeriesKey: "s:en", TMDBID: 99, State: MatchAuto, Paths: []string{"/media/en"}},
		{Key: "e:s:en:1:1", Kind: KindEpisode, Title: "E1", SeriesKey: "s:en", Season: 1, Episode: 1, Paths: []string{"/media/a/s1e1.mkv"}},
		{Key: "s:zh", Kind: KindSeries, Title: "Show", SeriesKey: "s:zh", TMDBID: 99, State: MatchAuto, Paths: []string{"/media/zh"}, Private: true},
		{Key: "e:s:zh:1:1", Kind: KindEpisode, Title: "E1", SeriesKey: "s:zh", Season: 1, Episode: 1, Paths: []string{"/media/zh/s1e1.mkv"}, Adult: true},
		{Key: "e:s:zh:2:1", Kind: KindEpisode, Title: "E2", SeriesKey: "s:zh", Season: 2, Episode: 1, Paths: []string{"/media/zh/s2e1.mkv"}, Adult: true},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.MergeDuplicates(); err != nil {
		t.Fatal(err)
	}
	series, err := st.ItemByKey(KindSeries, "s:en")
	if err != nil || series == nil || !series.Private {
		t.Fatalf("surviving series = %+v %v, want private", series, err)
	}
	ep1, err := st.ItemByKey(KindEpisode, "e:s:en:1:1")
	if err != nil || ep1 == nil || !ep1.Private || !ep1.Adult || len(ep1.Paths) != 2 {
		t.Fatalf("folded episode = %+v %v, want private+adult with 2 paths", ep1, err)
	}
	ep2, err := st.ItemByKey(KindEpisode, "e:s:en:2:1")
	if err != nil || ep2 == nil || !ep2.Private || !ep2.Adult {
		t.Fatalf("re-keyed episode = %+v %v, want private+adult", ep2, err)
	}
}

func TestItemFlagsAndSetters(t *testing.T) {
	st := newTestStore(t)
	idA := mustInsert(t, st, Item{Key: "a", Kind: KindMovie, Title: "A"})
	idB := mustInsert(t, st, Item{Key: "b", Kind: KindMovie, Title: "B"})

	private, adult, err := st.ItemFlags(idA)
	if err != nil || private || adult {
		t.Fatalf("initial flags = %v/%v %v, want false/false", private, adult, err)
	}

	if err := st.SetPrivate([]int64{idA, idB}, true); err != nil {
		t.Fatal(err)
	}
	for _, id := range []int64{idA, idB} {
		private, adult, err = st.ItemFlags(id)
		if err != nil || !private || adult {
			t.Fatalf("flags after SetPrivate = %v/%v %v, want true/false", private, adult, err)
		}
	}
	if err := st.SetPrivate([]int64{idB}, false); err != nil {
		t.Fatal(err)
	}
	if private, _, _ = st.ItemFlags(idA); !private {
		t.Fatal("SetPrivate on idB cleared idA")
	}
	if private, _, _ = st.ItemFlags(idB); private {
		t.Fatal("SetPrivate(false) did not clear idB")
	}

	if err := st.SetAdult([]int64{idA, idB}, true); err != nil {
		t.Fatal(err)
	}
	private, adult, err = st.ItemFlags(idA)
	if err != nil || !private || !adult {
		t.Fatalf("flags after SetAdult = %v/%v %v, want true/true", private, adult, err)
	}
	if err := st.SetAdult([]int64{idB}, false); err != nil {
		t.Fatal(err)
	}
	if _, adult, _ = st.ItemFlags(idB); adult {
		t.Fatal("SetAdult(false) did not clear idB")
	}

	if _, _, err := st.ItemFlags(999999); !errors.Is(err, ErrItemNotFound) {
		t.Fatalf("ItemFlags(missing) err = %v, want ErrItemNotFound", err)
	}
}

func TestSeriesFlagCascade(t *testing.T) {
	st := newTestStore(t)
	seriesID := mustInsert(t, st, Item{Key: "s:show", Kind: KindSeries, Title: "Show", SeriesKey: "s:show"})
	ep1ID := mustInsert(t, st, Item{Key: "e:s:show:1:1", Kind: KindEpisode, Title: "E1", SeriesKey: "s:show", Season: 1, Episode: 1})
	ep2ID := mustInsert(t, st, Item{Key: "e:s:show:1:2", Kind: KindEpisode, Title: "E2", SeriesKey: "s:show", Season: 1, Episode: 2})
	epOtherID := mustInsert(t, st, Item{Key: "e:s:other:1:1", Kind: KindEpisode, Title: "Other E1", SeriesKey: "s:other", Season: 1, Episode: 1})
	both := Visibility{IncludePrivate: true, IncludeAdult: true}

	// Marking a series private must hide its episodes from search/listings too.
	if err := st.SetPrivate([]int64{seriesID}, true); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		id   int64
		want bool
	}{
		{seriesID, true}, {ep1ID, true}, {ep2ID, true}, {epOtherID, false},
	} {
		private, adult, err := st.ItemFlags(tc.id)
		if err != nil || private != tc.want || adult {
			t.Fatalf("flags after SetPrivate(series) id=%d = %v/%v %v, want private=%v adult=false", tc.id, private, adult, err, tc.want)
		}
	}
	if eps, total, err := st.ListItems(Query{Kind: KindEpisode}); err != nil || total != 1 || len(eps) != 1 || eps[0].ID != epOtherID {
		t.Fatalf("default episode list after series private = %+v total=%d err=%v, want only the other show", eps, total, err)
	}
	if eps, total, err := st.ListItems(Query{Kind: KindEpisode, SeriesKey: "s:show"}); err != nil || total != 0 || len(eps) != 0 {
		t.Fatalf("default episodes of private series = %+v total=%d err=%v, want none", eps, total, err)
	}
	if eps, total, err := st.ListItems(Query{Kind: KindEpisode, SeriesKey: "s:show", Visibility: both}); err != nil || total != 2 || len(eps) != 2 {
		t.Fatalf("visible episodes of private series = %+v total=%d err=%v, want 2", eps, total, err)
	}

	// Clearing the series flag restores the episodes as well.
	if err := st.SetPrivate([]int64{seriesID}, false); err != nil {
		t.Fatal(err)
	}
	for _, id := range []int64{seriesID, ep1ID, ep2ID} {
		if private, _, err := st.ItemFlags(id); err != nil || private {
			t.Fatalf("flags after clearing series private id=%d = private %v err=%v, want false", id, private, err)
		}
	}

	// The same cascade applies to the adult flag.
	if err := st.SetAdult([]int64{seriesID}, true); err != nil {
		t.Fatal(err)
	}
	for _, id := range []int64{seriesID, ep1ID, ep2ID} {
		if _, adult, err := st.ItemFlags(id); err != nil || !adult {
			t.Fatalf("flags after SetAdult(series) id=%d = adult %v err=%v, want true", id, adult, err)
		}
	}
	if eps, total, err := st.ListItems(Query{Kind: KindEpisode, SeriesKey: "s:show"}); err != nil || total != 0 || len(eps) != 0 {
		t.Fatalf("default episodes of adult series = %+v total=%d err=%v, want none", eps, total, err)
	}
	if err := st.SetAdult([]int64{seriesID}, false); err != nil {
		t.Fatal(err)
	}
	for _, id := range []int64{seriesID, ep1ID, ep2ID} {
		if _, adult, err := st.ItemFlags(id); err != nil || adult {
			t.Fatalf("flags after clearing series adult id=%d = adult %v err=%v, want false", id, adult, err)
		}
	}
}

func TestUpsertPreservesFlags(t *testing.T) {
	st := newTestStore(t)
	id := mustInsert(t, st, Item{Key: "a", Kind: KindMovie, Title: "A"})
	if err := st.SetPrivate([]int64{id}, true); err != nil {
		t.Fatal(err)
	}
	if err := st.SetAdult([]int64{id}, true); err != nil {
		t.Fatal(err)
	}

	// A rescan upserts without the flags; existing flags must survive.
	mustInsert(t, st, Item{Key: "a", Kind: KindMovie, Title: "A renamed"})

	private, adult, err := st.ItemFlags(id)
	if err != nil || !private || !adult {
		t.Fatalf("flags after upsert = %v/%v %v, want true/true", private, adult, err)
	}
	got, err := st.GetItem(id)
	if err != nil || got.Title != "A renamed" {
		t.Fatalf("title after upsert = %+v %v, want renamed", got, err)
	}
}

func TestSyncMappingAndOutboxExcludeHidden(t *testing.T) {
	st := newTestStore(t)
	pubID := mustInsert(t, st, Item{Key: "m:pub", Kind: KindMovie, Title: "Public", TMDBID: 101})
	privID := mustInsert(t, st, Item{Key: "m:priv", Kind: KindMovie, Title: "Secret", TMDBID: 102})
	seriesID := mustInsert(t, st, Item{Key: "s:show", Kind: KindSeries, Title: "Show", SeriesKey: "s:show", TMDBID: 202})
	ep1ID := mustInsert(t, st, Item{Key: "e:s:show:1:1", Kind: KindEpisode, Title: "E1", SeriesKey: "s:show", Season: 1, Episode: 1})
	ep2ID := mustInsert(t, st, Item{Key: "e:s:show:1:2", Kind: KindEpisode, Title: "E2", SeriesKey: "s:show", Season: 1, Episode: 2})
	if err := st.SetPrivate([]int64{privID, ep2ID}, true); err != nil {
		t.Fatal(err)
	}

	// TMDB -> local id mapping skips private items and private episodes.
	if ids, err := st.LocalItemsForEntity("movie:102"); err != nil || len(ids) != 0 {
		t.Fatalf("private movie mapping = %v %v, want none", ids, err)
	}
	if ids, err := st.LocalItemsForEntity("movie:101"); err != nil || len(ids) != 1 || ids[0] != pubID {
		t.Fatalf("public movie mapping = %v %v, want [%d]", ids, err, pubID)
	}
	if ids, err := st.LocalItemsForEntity("episode:202:1:1"); err != nil || len(ids) != 1 || ids[0] != ep1ID {
		t.Fatalf("public episode mapping = %v %v, want [%d]", ids, err, ep1ID)
	}
	if ids, err := st.LocalItemsForEntity("episode:202:1:2"); err != nil || len(ids) != 0 {
		t.Fatalf("private episode mapping = %v %v, want none", ids, err)
	}
	eps, err := st.EpisodesForShowTMDB(202)
	if err != nil || len(eps) != 1 || eps[0].ID != ep1ID {
		t.Fatalf("EpisodesForShowTMDB = %+v %v, want only public episode", eps, err)
	}

	// Marking a series private cascades to episodes in the mapping helpers too.
	if err := st.SetPrivate([]int64{seriesID}, true); err != nil {
		t.Fatal(err)
	}
	if ids, err := st.LocalItemsForEntity("episode:202:1:1"); err != nil || len(ids) != 0 {
		t.Fatalf("episode mapping after series private = %v %v, want none", ids, err)
	}
	if eps, err := st.EpisodesForShowTMDB(202); err != nil || len(eps) != 0 {
		t.Fatalf("EpisodesForShowTMDB after series private = %+v %v, want none", eps, err)
	}

	// Marking items private clears pending Trakt outbox rows, including rows
	// inherited by series cascade.
	for _, entry := range []struct {
		entity, field string
		item          int64
	}{
		{"movie:101", "watched", pubID},
		{"movie:102", "watched", privID},
		{"episode:202:1:1", "watched", ep1ID},
	} {
		if err := st.EnqueueOutbox(entry.entity, entry.field, "set", 1, 100, entry.item); err != nil {
			t.Fatal(err)
		}
	}
	// Marking the public movie & private movie hidden removes their rows.
	if err := st.SetPrivate([]int64{pubID, privID}, true); err != nil {
		t.Fatal(err)
	}
	out, err := st.Outbox()
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 1 || out[0].Entity != "episode:202:1:1" {
		t.Fatalf("outbox after movie SetPrivate = %+v, want only episode row", out)
	}
	// Re-marking the series (already private) drops the episode row too.
	if err := st.SetPrivate([]int64{seriesID}, true); err != nil {
		t.Fatal(err)
	}
	if out, err = st.Outbox(); err != nil || len(out) != 0 {
		t.Fatalf("outbox after series SetPrivate = %+v %v, want empty", out, err)
	}
}

func TestDisplayTitleMasksPrivate(t *testing.T) {
	if got := (&Item{Title: "Secret Movie", Private: true}).DisplayTitle(); got != "[私密]" {
		t.Fatalf("private DisplayTitle = %q, want placeholder", got)
	}
	if got := (&Item{Title: "Public Movie"}).DisplayTitle(); got != "Public Movie" {
		t.Fatalf("public DisplayTitle = %q", got)
	}
	var nilItem *Item
	if got := nilItem.DisplayTitle(); got != "" {
		t.Fatalf("nil DisplayTitle = %q, want empty", got)
	}
}
