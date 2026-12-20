package scrape

import (
	"database/sql"
	"path/filepath"
	"testing"
	"time"
)

func TestStoreRoundTrip(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	lib, err := st.AddLibrary("/media/movies", "auto")
	if err != nil || lib.ID == 0 {
		t.Fatalf("add library: %+v %v", lib, err)
	}
	// Idempotent.
	again, _ := st.AddLibrary("/media/movies", "movies")
	if again.ID != lib.ID || again.Kind != "movies" {
		t.Fatalf("library not upserted: %+v", again)
	}

	items := []*Item{
		{Key: "m:1", Kind: KindMovie, Title: "Inception", Year: 2010, Paths: []string{"/a.mkv", "/b.mkv"}, State: MatchAuto, TMDBID: 27205, Rating: 8.4, Genres: []string{"Drama", "Action"}},
		{Key: "s:1", Kind: KindSeries, Title: "九门", SeriesKey: "s:1", Paths: []string{"/tv"}},
		{Key: "e:1", Kind: KindEpisode, Title: "第一集", Season: 1, Episode: 1, SeriesKey: "s:1", Paths: []string{"/tv/e1.mkv"}},
	}
	if err := st.ReplaceItems(lib.ID, items); err != nil {
		t.Fatal(err)
	}

	movies, total, err := st.ListItems(Query{Kind: KindMovie})
	if err != nil || total != 1 || len(movies) != 1 {
		t.Fatalf("movies: %v total=%d err=%v", movies, total, err)
	}
	if movies[0].TMDBID != 27205 || len(movies[0].Paths) != 2 || movies[0].State != MatchAuto {
		t.Fatalf("movie item = %+v", movies[0])
	}

	eps, _, err := st.ListItems(Query{Kind: KindEpisode, SeriesKey: "s:1", Sort: SortSeasonEp})
	if err != nil || len(eps) != 1 || eps[0].Episode != 1 {
		t.Fatalf("episodes: %+v %v", eps, err)
	}

	got, err := st.GetItem(movies[0].ID)
	if err != nil || got.Title != "Inception" {
		t.Fatalf("get: %+v %v", got, err)
	}

	counts, err := st.Counts(lib.ID)
	if err != nil || counts[KindMovie] != 1 || counts[KindSeries] != 1 || counts[KindEpisode] != 1 {
		t.Fatalf("counts: %v %v", counts, err)
	}

	// A rescan replaces, it does not duplicate.
	items = items[:1]
	if err := st.ReplaceItems(lib.ID, items); err != nil {
		t.Fatal(err)
	}
	_, total, _ = st.ListItems(Query{})
	if total != 1 {
		t.Fatalf("after rescan total = %d, want 1", total)
	}

	genres, err := st.Genres(lib.ID)
	if err != nil || len(genres) != 2 {
		t.Fatalf("genres = %v %v", genres, err)
	}
	byGenre, total, _ := st.ListItems(Query{Genre: "Action"})
	if total != 1 || len(byGenre) != 1 || byGenre[0].Title != "Inception" {
		t.Fatalf("genre filter = %+v total=%d", byGenre, total)
	}

	if err := st.DeleteLibrary(lib.ID); err != nil {
		t.Fatal(err)
	}
	if _, total, _ = st.ListItems(Query{}); total != 0 {
		t.Fatalf("delete library left %d items", total)
	}
}

func TestStoreRuns(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	lib, _ := st.AddLibrary("/x", "auto")
	r, err := st.StartRun(lib.ID)
	if err != nil {
		t.Fatal(err)
	}
	r.Status, r.Total, r.Matched = "done", 10, 8
	if err := st.FinishRun(r); err != nil {
		t.Fatal(err)
	}
	var status string
	var total int
	if err := st.DB().QueryRow(`SELECT status, total FROM scrape_runs WHERE id = ?`, r.ID).Scan(&status, &total); err != nil {
		t.Fatal(err)
	}
	if status != "done" || total != 10 {
		t.Fatalf("run = %s/%d", status, total)
	}
}

func TestProgressContinue(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	lib, _ := st.AddLibrary("/tv", "tv")
	items := []*Item{
		{Key: "s:show", Kind: KindSeries, Title: "Show", SeriesKey: "s:show", Paths: []string{"/tv/show"}},
		{Key: "e:s:show:1:2", Kind: KindEpisode, Title: "第二集", Season: 1, Episode: 2, SeriesKey: "s:show", Paths: []string{"/tv/show/e2.mkv"}},
	}
	if err := st.ReplaceItems(lib.ID, items); err != nil {
		t.Fatal(err)
	}
	ep, _, _ := st.ListItems(Query{Kind: KindEpisode})
	if len(ep) != 1 {
		t.Fatal("episode missing")
	}
	if err := st.SetProgress(ep[0].ID, 120, 2400); err != nil {
		t.Fatal(err)
	}
	cont, err := st.Continue(lib.ID, 5)
	if err != nil || len(cont) != 1 {
		t.Fatalf("continue = %+v %v", cont, err)
	}
	if cont[0].SeriesTitle != "Show" || cont[0].Position != 120 || cont[0].Duration != 2400 {
		t.Fatalf("continue item = %+v", cont[0])
	}
	// Finished playback drops out of continue watching.
	if err := st.SetProgress(ep[0].ID, 2380, 2400); err != nil {
		t.Fatal(err)
	}
	if cont, _ := st.Continue(lib.ID, 5); len(cont) != 0 {
		t.Fatalf("finished episode still listed: %+v", cont)
	}
}

// TestMissingMetadataQueries: the repair pass only picks matched rows with a
// missing core field, plus failed rows with paths.
func TestMissingMetadataQueries(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	lib, _ := st.AddLibrary("/media/repair", "movies")
	full := &Item{Key: "m:full", Kind: KindMovie, Title: "Full", Year: 2020,
		TMDBID: 1, State: MatchAuto, Poster: "/p.jpg", Backdrop: "/b.jpg",
		Overview: "x", Runtime: 100, Genres: []string{"动作"}, People: []Person{{Name: "Actor"}},
		CollectionChecked: true, Paths: []string{"/m/full.mkv"}}
	partial := &Item{Key: "m:partial", Kind: KindMovie, Title: "Partial", Year: 2021,
		TMDBID: 2, State: MatchAuto, Paths: []string{"/m/partial.mkv"}}
	failed := &Item{Key: "m:failed", Kind: KindMovie, Title: "Failed", Year: 2022,
		State: MatchFailed, Paths: []string{"/m/failed.mkv"}}
	// Series keep runtime=0 by design; that must not make them "missing".
	series := &Item{Key: "s:full", Kind: KindSeries, Title: "Show", Year: 2020,
		TMDBID: 3, State: MatchAuto, Poster: "/p.jpg", Backdrop: "/b.jpg",
		Overview: "x", Genres: []string{"剧情"}, People: []Person{{Name: "Actor"}},
		Paths: []string{"/m/show"}}
	if err := st.ReplaceItems(lib.ID, []*Item{full, partial, failed, series}); err != nil {
		t.Fatal(err)
	}
	missing, err := st.ItemsMissingMetadata(10)
	if err != nil || len(missing) != 1 || missing[0].Key != "m:partial" {
		t.Fatalf("missing = %+v (%v)", missing, err)
	}
	bad, err := st.ItemsFailed(10)
	if err != nil || len(bad) != 1 || bad[0].Key != "m:failed" {
		t.Fatalf("failed = %+v (%v)", bad, err)
	}
}

func TestWatchedState(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	lib, _ := st.AddLibrary("/media/watched", "movies")
	items := []*Item{
		{Key: "m:movie", Kind: KindMovie, Title: "Movie", Runtime: 100},
		{Key: "s:show", Kind: KindSeries, Title: "Show", SeriesKey: "s:show"},
		{Key: "e:s:show:1:1", Kind: KindEpisode, Title: "E1", Season: 1, Episode: 1, SeriesKey: "s:show", Runtime: 40},
		{Key: "e:s:show:1:2", Kind: KindEpisode, Title: "E2", Season: 1, Episode: 2, SeriesKey: "s:show", Runtime: 40},
	}
	if err := st.ReplaceItems(lib.ID, items); err != nil {
		t.Fatal(err)
	}
	all, _, _ := st.ListItems(Query{})
	byKey := map[string]Item{}
	for _, it := range all {
		byKey[it.Key] = it
	}
	movie, ep1 := byKey["m:movie"], byKey["e:s:show:1:1"]

	if err := st.SetItemWatched(movie.ID, true); err != nil {
		t.Fatal(err)
	}
	info, _ := st.ProgressBatch([]int64{movie.ID, ep1.ID})
	if !info[movie.ID].Played() || info[movie.ID].Duration != 6000 {
		t.Fatalf("movie watch info = %+v", info[movie.ID])
	}
	if _, ok := info[ep1.ID]; ok {
		t.Fatal("unwatched episode has progress")
	}
	if err := st.SetItemWatched(movie.ID, false); err != nil {
		t.Fatal(err)
	}
	if _, _, ok := st.Progress(movie.ID); ok {
		t.Fatal("unwatch left progress behind")
	}

	if err := st.SetSeriesWatched(lib.ID, "s:show", true); err != nil {
		t.Fatal(err)
	}
	played, err := st.SeriesPlayed(lib.ID, []string{"s:show"})
	if err != nil || !played["s:show"] {
		t.Fatalf("series played = %v (%v)", played, err)
	}
	if cont, _ := st.Continue(lib.ID, 10); len(cont) != 0 {
		t.Fatalf("watched series still in continue: %+v", cont)
	}
	if err := st.SetSeriesWatched(lib.ID, "s:show", false); err != nil {
		t.Fatal(err)
	}
	if played, _ := st.SeriesPlayed(lib.ID, []string{"s:show"}); played["s:show"] {
		t.Fatal("series still played after unwatch")
	}
}

func TestStoreCollections(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	lib, err := st.AddLibrary("/media/collections", "movies")
	if err != nil {
		t.Fatal(err)
	}
	items := []*Item{
		{Key: "m:fellowship", Kind: KindMovie, Title: "Fellowship", Year: 2001,
			CollectionID: 5, CollectionName: "The Lord of the Rings", CollectionPoster: "/p.jpg",
			CollectionBackdrop: "/b.jpg", CollectionChecked: true},
		{Key: "m:two-towers", Kind: KindMovie, Title: "Two Towers", Year: 2002,
			CollectionID: 5, CollectionName: "The Lord of the Rings", CollectionPoster: "/p.jpg",
			CollectionBackdrop: "/b.jpg", CollectionChecked: true},
		{Key: "m:standalone", Kind: KindMovie, Title: "Standalone", Year: 2010, CollectionChecked: true},
	}
	if err := st.ReplaceItems(lib.ID, items); err != nil {
		t.Fatal(err)
	}
	cols, err := st.Collections(0)
	if err != nil || len(cols) != 1 {
		t.Fatalf("collections = %+v (err %v)", cols, err)
	}
	c := cols[0]
	if c.ID != 5 || c.Name != "The Lord of the Rings" || c.Count != 2 ||
		c.Year != 2001 || c.EndYear != 2002 || c.Poster != "/p.jpg" || c.Backdrop != "/b.jpg" {
		t.Fatalf("collection = %+v", c)
	}
	if one, err := st.Collection(5); err != nil || one == nil || one.Count != 2 {
		t.Fatalf("collection by id = %+v (err %v)", one, err)
	}
	if none, _ := st.Collection(999); none != nil {
		t.Fatalf("missing collection = %+v", none)
	}
	in, total, err := st.ListItems(Query{Kind: KindMovie, CollectionID: 5})
	if err != nil || total != 2 || len(in) != 2 {
		t.Fatalf("collection items = %d/%d (err %v)", len(in), total, err)
	}
	got, err := st.GetItem(in[0].ID)
	if err != nil || got.CollectionID != 5 || got.CollectionName != "The Lord of the Rings" || !got.CollectionChecked {
		t.Fatalf("round-trip = %+v (err %v)", got, err)
	}
}

// TestOpenMigratesOldIndex opens an index created before collections existed
// and checks that Open adds the new columns without losing the rows.
func TestOpenMigratesOldIndex(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`CREATE TABLE items (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		library_id INTEGER NOT NULL,
		key TEXT NOT NULL,
		kind TEXT NOT NULL,
		title TEXT NOT NULL,
		year INTEGER NOT NULL DEFAULT 0,
		end_year INTEGER NOT NULL DEFAULT 0,
		status TEXT NOT NULL DEFAULT '',
		season INTEGER NOT NULL DEFAULT 0,
		episode INTEGER NOT NULL DEFAULT 0,
		series_key TEXT NOT NULL DEFAULT '',
		paths TEXT NOT NULL DEFAULT '[]',
		tmdb_id INTEGER NOT NULL DEFAULT 0,
		overview TEXT NOT NULL DEFAULT '',
		poster TEXT NOT NULL DEFAULT '',
		backdrop TEXT NOT NULL DEFAULT '',
		logo TEXT NOT NULL DEFAULT '',
		rating REAL NOT NULL DEFAULT 0,
		runtime INTEGER NOT NULL DEFAULT 0,
		genres TEXT NOT NULL DEFAULT '[]',
		people TEXT NOT NULL DEFAULT '[]',
		match_state TEXT NOT NULL DEFAULT 'unmatched',
		match_score REAL NOT NULL DEFAULT 0,
		updated_at INTEGER NOT NULL,
		UNIQUE (library_id, key)
	)`)
	if err != nil {
		t.Fatal(err)
	}
	_ = db.Close()

	st, err := Open(path)
	if err != nil {
		t.Fatalf("open old index: %v", err)
	}
	defer st.Close()
	if err := st.ReplaceItems(1, []*Item{
		{Key: "m:old", Kind: KindMovie, Title: "Old Movie", TMDBID: 123, State: MatchAuto},
	}); err != nil {
		t.Fatalf("insert after migration: %v", err)
	}
	missing, err := st.ItemsMissingCollection(10)
	if err != nil || len(missing) != 1 {
		t.Fatalf("missing collections = %d (err %v), want 1", len(missing), err)
	}
	if cols, err := st.Collections(0); err != nil || len(cols) != 0 {
		t.Fatalf("collections = %+v (err %v)", cols, err)
	}
}

func TestUpsertItemsKeepsRowIDAndProgress(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	lib, err := st.AddLibrary("/media/progressive", "movies")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.ReplaceItems(lib.ID, []*Item{
		{Key: "m:one", Kind: KindMovie, Title: "One", Paths: []string{"/one.mkv"}},
	}); err != nil {
		t.Fatal(err)
	}
	before, _, err := st.ListItems(Query{Kind: KindMovie})
	if err != nil || len(before) != 1 {
		t.Fatalf("initial items = %+v (err %v)", before, err)
	}
	id := before[0].ID
	if err := st.SetProgress(id, 30, 100); err != nil {
		t.Fatal(err)
	}

	// A progressive upsert updates metadata in place.
	if err := st.UpsertItems(lib.ID, []*Item{
		{Key: "m:one", Kind: KindMovie, Title: "One", Paths: []string{"/one.mkv"},
			Poster: "/p.jpg", TMDBID: 9, State: MatchAuto},
	}); err != nil {
		t.Fatal(err)
	}
	after, err := st.GetItem(id)
	if err != nil {
		t.Fatalf("item id changed after upsert: %v", err)
	}
	if after.Poster != "/p.jpg" || after.State != MatchAuto || after.TMDBID != 9 {
		t.Fatalf("upserted item = %+v", after)
	}
	if pos, dur, ok := st.Progress(id); !ok || pos != 30 || dur != 100 {
		t.Fatalf("play history after upsert = %v/%v/%v", pos, dur, ok)
	}

	// Replace removes keys that are no longer on disk.
	if err := st.ReplaceItems(lib.ID, []*Item{
		{Key: "m:two", Kind: KindMovie, Title: "Two", Paths: []string{"/two.mkv"}},
	}); err != nil {
		t.Fatal(err)
	}
	items, total, err := st.ListItems(Query{Kind: KindMovie})
	if err != nil || total != 1 || len(items) != 1 || items[0].Key != "m:two" {
		t.Fatalf("after replace = %+v total=%d (err %v)", items, total, err)
	}
	if _, err := st.GetItem(id); err == nil {
		t.Fatal("removed key still resolves by old id")
	}
}

func TestStoreFavoritesSurviveRescan(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	lib, err := st.AddLibrary("/media/favorites", "movies")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.ReplaceItems(lib.ID, []*Item{
		{Key: "m:one", Kind: KindMovie, Title: "One", Paths: []string{"/one.mkv"}},
	}); err != nil {
		t.Fatal(err)
	}
	list, _, _ := st.ListItems(Query{Kind: KindMovie})
	if len(list) != 1 {
		t.Fatalf("items = %+v", list)
	}
	id := list[0].ID
	if err := st.SetItemFavorite(id, true); err != nil {
		t.Fatal(err)
	}
	// A rescan upserts the same key; the favorite flag must survive.
	if err := st.ReplaceItems(lib.ID, []*Item{
		{Key: "m:one", Kind: KindMovie, Title: "One", Year: 2010, Paths: []string{"/one.mkv"}, State: MatchAuto},
	}); err != nil {
		t.Fatal(err)
	}
	got, err := st.GetItem(id)
	if err != nil || !got.Favorite || got.Year != 2010 {
		t.Fatalf("after rescan = %+v (err %v)", got, err)
	}
	favs, total, err := st.ListItems(Query{Kind: KindMovie, Favorite: true})
	if err != nil || total != 1 || len(favs) != 1 {
		t.Fatalf("favorites = %d/%d (err %v)", len(favs), total, err)
	}
	if err := st.SetItemFavorite(id, false); err != nil {
		t.Fatal(err)
	}
	if _, total, _ := st.ListItems(Query{Kind: KindMovie, Favorite: true}); total != 0 {
		t.Fatalf("favorite not cleared: %d", total)
	}
}

func TestListItemsByPerson(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	lib, err := st.AddLibrary("/media/movies", "movies")
	if err != nil {
		t.Fatal(err)
	}
	items := []*Item{
		{Key: "m:1", Kind: KindMovie, Title: "Toy Story", Year: 1995, Paths: []string{"/a.mkv"}, State: MatchAuto,
			People: []Person{{Name: "Tom Hanks", Role: "Woody"}}},
		{Key: "m:2", Kind: KindMovie, Title: "Big", Year: 1988, Paths: []string{"/b.mkv"}, State: MatchAuto,
			People: []Person{{Name: "Tom Hanks", Role: "Josh"}}},
		// A longer name that starts with the same letters must not match: the
		// needle includes the closing quote.
		{Key: "m:3", Kind: KindMovie, Title: "Other", Year: 2001, Paths: []string{"/c.mkv"}, State: MatchAuto,
			People: []Person{{Name: "Tommy Lee Jones", Role: "K"}}},
	}
	if err := st.ReplaceItems(lib.ID, items); err != nil {
		t.Fatal(err)
	}

	got, total, err := st.ListItems(Query{Kind: KindMovie, Person: "Tom Hanks", Sort: SortYear})
	if err != nil {
		t.Fatal(err)
	}
	if total != 2 || len(got) != 2 {
		t.Fatalf("person match = %d/%d, want 2", len(got), total)
	}
	for _, it := range got {
		if it.Title == "Other" {
			t.Fatalf("matched a longer name: %+v", it)
		}
	}
	// SortYear is newest first, which is what a filmography shows by default.
	if got[0].Year != 1995 || got[1].Year != 1988 {
		t.Fatalf("order = %d, %d", got[0].Year, got[1].Year)
	}
	if n, _, _ := st.ListItems(Query{Person: "Nobody Here"}); n != nil {
		t.Fatalf("unknown person matched %d items", len(n))
	}
}

func TestStoreSplitItemSurvivesRescan(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	lib, err := st.AddLibrary("/media/movies", "auto")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.ReplaceItems(lib.ID, []*Item{{
		Key: "m:1", Kind: KindMovie, Title: "Once Upon a Time in China",
		Year: 1992, Paths: []string{"/media/a.mkv", "/media/b.mkv"},
		State: MatchAuto, TMDBID: 1,
	}}); err != nil {
		t.Fatal(err)
	}
	movies, _, err := st.ListItems(Query{Kind: KindMovie})
	if err != nil || len(movies) != 1 {
		t.Fatalf("movies: %+v %v", movies, err)
	}
	original := movies[0]

	split, err := st.SplitItem(original.ID, "/media/b.mkv")
	if err != nil {
		t.Fatal(err)
	}
	if split.ID == 0 || split.State != MatchUnmatched || len(split.Paths) != 1 || split.Paths[0] != "/media/b.mkv" {
		t.Fatalf("split item = %+v", split)
	}
	got, err := st.GetItem(original.ID)
	if err != nil || len(got.Paths) != 1 || got.Paths[0] != "/media/a.mkv" {
		t.Fatalf("original after split: %+v %v", got, err)
	}
	overrides, err := st.OverriddenPaths(lib.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := overrides["/media/b.mkv"]; !ok {
		t.Fatalf("override missing: %+v", overrides)
	}

	// A complete rescan only contains the remaining version; the split row
	// must not be deleted.
	if err := st.ReplaceItems(lib.ID, []*Item{{
		Key: "m:1", Kind: KindMovie, Title: "Once Upon a Time in China",
		Year: 1992, Paths: []string{"/media/a.mkv"}, State: MatchAuto, TMDBID: 1,
	}}); err != nil {
		t.Fatal(err)
	}
	after, _, err := st.ListItems(Query{Kind: KindMovie})
	if err != nil || len(after) != 2 {
		t.Fatalf("split item deleted on rescan: %+v %v", after, err)
	}
}

func TestStoreCombineItemsSurvivesRescan(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	lib, err := st.AddLibrary("/media/movies", "auto")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.ReplaceItems(lib.ID, []*Item{
		{Key: "m:a", Kind: KindMovie, Title: "Once Upon a Time in China II", Year: 1992, Paths: []string{"/media/a.mkv"}, State: MatchAuto, TMDBID: 2},
		{Key: "m:b", Kind: KindMovie, Title: "Once Upon a Time in China III", Year: 1992, Paths: []string{"/media/b.mkv"}, State: MatchAuto, TMDBID: 3},
	}); err != nil {
		t.Fatal(err)
	}
	movies, _, err := st.ListItems(Query{Kind: KindMovie})
	if err != nil || len(movies) != 2 {
		t.Fatalf("movies: %+v %v", movies, err)
	}
	combined, err := st.CombineItems([]int64{movies[0].ID, movies[1].ID})
	if err != nil {
		t.Fatal(err)
	}
	if len(combined.Paths) != 2 {
		t.Fatalf("combined paths = %+v", combined.Paths)
	}
	overrides, err := st.OverriddenPaths(lib.ID)
	if err != nil || len(overrides) != 2 {
		t.Fatalf("overrides: %+v %v", overrides, err)
	}

	// Simulate the next complete scan: both files are split out, so the scan
	// result has no movie rows; the combined row must survive.
	scan := &ScanResult{Movies: []*Item{
		{Key: "m:a", Kind: KindMovie, Title: "Once Upon a Time in China II", Paths: []string{"/media/a.mkv"}},
		{Key: "m:b", Kind: KindMovie, Title: "Once Upon a Time in China III", Paths: []string{"/media/b.mkv"}},
	}}
	stripOverriddenPaths(scan, overrides)
	if len(scan.Movies) != 0 {
		t.Fatalf("scan not stripped: %+v", scan.Movies)
	}
	if err := st.ReplaceItems(lib.ID, scan.All()); err != nil {
		t.Fatal(err)
	}
	after, _, err := st.ListItems(Query{Kind: KindMovie})
	if err != nil || len(after) != 1 || len(after[0].Paths) != 2 {
		t.Fatalf("combined item lost: %+v %v", after, err)
	}
}

func TestStoreCombineAcrossLibraries(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	libA, _ := st.AddLibrary("/media/a", "auto")
	libB, _ := st.AddLibrary("/media/b", "auto")
	if err := st.ReplaceItems(libA.ID, []*Item{
		{Key: "m:a", Kind: KindMovie, Title: "Interstellar", Year: 2014, Paths: []string{"/media/a/i.mkv"}, State: MatchAuto, TMDBID: 157336},
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.ReplaceItems(libB.ID, []*Item{
		{Key: "m:b", Kind: KindMovie, Title: "星际穿越", Year: 2014, Paths: []string{"/media/b/i.mkv"}, State: MatchUnmatched},
	}); err != nil {
		t.Fatal(err)
	}
	movies, _, err := st.ListItems(Query{Kind: KindMovie})
	if err != nil || len(movies) != 2 {
		t.Fatalf("movies: %+v %v", movies, err)
	}
	// Put the matched row first so it becomes the target.
	var matched, unmatched int64
	for _, m := range movies {
		if m.TMDBID != 0 {
			matched = m.ID
		} else {
			unmatched = m.ID
		}
	}
	combined, err := st.CombineItems([]int64{unmatched, matched})
	if err != nil {
		t.Fatalf("combine across libraries: %v", err)
	}
	if combined.TMDBID != 157336 || len(combined.Paths) != 2 {
		t.Fatalf("combined = %+v", combined)
	}
	for _, lib := range []int64{libA.ID, libB.ID} {
		overrides, err := st.OverriddenPaths(lib)
		if err != nil || len(overrides) != 1 {
			t.Fatalf("library %d overrides: %+v %v", lib, overrides, err)
		}
	}
	all, _, err := st.ListItems(Query{Kind: KindMovie})
	if err != nil || len(all) != 1 {
		t.Fatalf("after combine: %+v %v", all, err)
	}
}

func TestStoreSetItemArtworkFillsOnlyEmptyFields(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	lib, err := st.AddLibrary("/media", "tv")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.ReplaceItems(lib.ID, []*Item{{
		Key: "s:a", Kind: KindSeries, Title: "A", State: MatchNFO, TMDBID: 1,
		Poster: "/manual.jpg",
	}}); err != nil {
		t.Fatal(err)
	}
	items, _, err := st.ListItems(Query{Kind: KindSeries})
	if err != nil || len(items) != 1 {
		t.Fatalf("items = %+v, %v", items, err)
	}
	if err := st.SetItemArtwork(items[0].ID, "/ignored.jpg", "/bd.jpg", "/logo.png"); err != nil {
		t.Fatal(err)
	}
	got, err := st.GetItem(items[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Poster != "/manual.jpg" || got.Backdrop != "/bd.jpg" || got.Logo != "/logo.png" {
		t.Fatalf("artwork = poster %q backdrop %q logo %q", got.Poster, got.Backdrop, got.Logo)
	}
}

func TestStoreSetItemMetadataAndImages(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	lib, err := st.AddLibrary("/media/movies", "auto")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.ReplaceItems(lib.ID, []*Item{{
		Key: "m:a", Kind: KindMovie, Title: "Old title", Year: 1999,
		Overview: "old", Poster: "/old.jpg", Backdrop: "/old-bd.jpg",
		People: []Person{{Name: "Old", Role: "Hero", Profile: "/p.jpg"}},
		Paths:  []string{"/media/a.mkv"}, State: MatchAuto, TMDBID: 42,
	}}); err != nil {
		t.Fatal(err)
	}
	movies, _, err := st.ListItems(Query{Kind: KindMovie})
	if err != nil || len(movies) != 1 {
		t.Fatalf("movies: %+v %v", movies, err)
	}
	id := movies[0].ID
	meta := ItemMetadata{
		Title: "New title", Year: 2001, EndYear: 2002, Status: "Ended",
		Overview: "new overview", Rating: 8.5, Runtime: 120,
		Certification: "PG-13", TMDBID: 42,
		Genres: []string{"Drama", "Drama", " Action "},
		People: []Person{{Name: "Old", Role: "Lead"}, {Name: "New", Role: "Writer"}},
	}
	if err := st.SetItemMetadata(id, meta); err != nil {
		t.Fatal(err)
	}
	if err := st.SetItemImages(id, "/new.jpg", "/new-bd.jpg"); err != nil {
		t.Fatal(err)
	}
	got, err := st.GetItem(id)
	if err != nil {
		t.Fatal(err)
	}
	if got.Title != "New title" || got.Year != 2001 || got.EndYear != 2002 ||
		got.Status != "Ended" || got.Overview != "new overview" || got.Rating != 8.5 ||
		got.Runtime != 120 || got.Certification != "PG-13" {
		t.Fatalf("metadata = %+v", got)
	}
	if len(got.Genres) != 2 || got.Genres[0] != "Drama" || got.Genres[1] != "Action" {
		t.Fatalf("genres = %v", got.Genres)
	}
	if len(got.People) != 2 || got.People[0].Profile != "/p.jpg" || got.People[1].Profile != "" {
		t.Fatalf("people = %+v", got.People)
	}
	if got.Poster != "/new.jpg" || got.Backdrop != "/new-bd.jpg" {
		t.Fatalf("images = %q %q", got.Poster, got.Backdrop)
	}
	// The TMDB identity and match state must survive a metadata edit.
	if got.TMDBID != 42 || got.State != MatchAuto {
		t.Fatalf("match changed: %+v", got)
	}
}

func TestStoreMergeDuplicatesAcrossLibraries(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	libA, err := st.AddLibrary("/media/a", "auto")
	if err != nil {
		t.Fatal(err)
	}
	libB, err := st.AddLibrary("/media/b", "auto")
	if err != nil {
		t.Fatal(err)
	}
	seriesKey := "s:test%20show"
	epKey := func(season int) string { return "e:" + seriesKey + ":" + itoa(season) + ":1" }
	if err := st.ReplaceItems(libA.ID, []*Item{
		{Key: "m:same:2020", Kind: KindMovie, Title: "Same", Year: 2020, Paths: []string{"/media/a/same.mkv"}, State: MatchAuto, TMDBID: 7},
		{Key: seriesKey, Kind: KindSeries, Title: "Test Show", SeriesKey: seriesKey, Paths: []string{"/media/a/show"}, State: MatchAuto, TMDBID: 9},
		{Key: epKey(1), Kind: KindEpisode, Title: "One", SeriesKey: seriesKey, Season: 1, Episode: 1, Paths: []string{"/media/a/s1e1.mkv"}},
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.ReplaceItems(libB.ID, []*Item{
		{Key: "m:same:2020", Kind: KindMovie, Title: "Same", Year: 2020, Paths: []string{"/media/b/same.mkv"}, State: MatchUnmatched},
		{Key: seriesKey, Kind: KindSeries, Title: "Test Show", SeriesKey: seriesKey, Paths: []string{"/media/b/show"}, State: MatchUnmatched},
		{Key: epKey(1), Kind: KindEpisode, Title: "One", SeriesKey: seriesKey, Season: 1, Episode: 1, Paths: []string{"/media/b/s1e1.mkv"}},
		{Key: epKey(2), Kind: KindEpisode, Title: "Two", SeriesKey: seriesKey, Season: 2, Episode: 1, Paths: []string{"/media/b/s2e1.mkv"}},
	}); err != nil {
		t.Fatal(err)
	}
	merged, err := st.MergeDuplicates()
	if err != nil {
		t.Fatal(err)
	}
	if merged != 3 { // movie, show and the duplicate s1e1
		t.Fatalf("merged = %d, want 3", merged)
	}
	movies, _, err := st.ListItems(Query{Kind: KindMovie})
	if err != nil || len(movies) != 1 || len(movies[0].Paths) != 2 {
		t.Fatalf("movies: %+v %v", movies, err)
	}
	series, _, err := st.ListItems(Query{Kind: KindSeries})
	if err != nil || len(series) != 1 {
		t.Fatalf("series: %+v %v", series, err)
	}
	eps, _, err := st.ListItems(Query{Kind: KindEpisode, SeriesKey: seriesKey, Sort: SortSeasonEp, Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	if len(eps) != 2 {
		t.Fatalf("episodes = %d, want 2 (both seasons): %+v", len(eps), eps)
	}
	if len(eps[0].Paths) != 2 {
		t.Fatalf("s1e1 paths = %+v, want two versions", eps[0].Paths)
	}
}

func TestStoreMergeDuplicatesByTMDB(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	libA, _ := st.AddLibrary("/media/a", "auto")
	libB, _ := st.AddLibrary("/media/b", "auto")
	showA, showB := "s:英文名", "s:中文名"
	ep := func(series string, season int) string {
		return "e:" + series + ":" + itoa(season) + ":1"
	}
	if err := st.ReplaceItems(libA.ID, []*Item{
		{Key: "m:bumblebee:2018", Kind: KindMovie, Title: "大黄蜂", Year: 2018, Paths: []string{"/a/b.mkv"}, State: MatchAuto, TMDBID: 42},
		{Key: "m:godzilla:2014", Kind: KindMovie, Title: "哥斯拉", Year: 2014, Paths: []string{"/a/g.mkv"}, State: MatchAuto, TMDBID: 1},
		{Key: showA, Kind: KindSeries, Title: "英文名", SeriesKey: showA, Paths: []string{"/a/show"}, State: MatchAuto, TMDBID: 99},
		{Key: ep(showA, 1), Kind: KindEpisode, Title: "One", SeriesKey: showA, Season: 1, Episode: 1, Paths: []string{"/a/s1e1.mkv"}},
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.ReplaceItems(libB.ID, []*Item{
		{Key: "m:大黄蜂:2018", Kind: KindMovie, Title: "大黄蜂", Year: 2018, Paths: []string{"/b/b.mkv"}, State: MatchAuto, TMDBID: 42},
		{Key: "m:godzilla:1998", Kind: KindMovie, Title: "哥斯拉", Year: 1998, Paths: []string{"/b/g.mkv"}, State: MatchAuto, TMDBID: 2},
		{Key: showB, Kind: KindSeries, Title: "中文名", SeriesKey: showB, Paths: []string{"/b/show"}, State: MatchAuto, TMDBID: 99},
		{Key: ep(showB, 1), Kind: KindEpisode, Title: "One", SeriesKey: showB, Season: 1, Episode: 1, Paths: []string{"/b/s1e1.mkv"}},
		{Key: ep(showB, 2), Kind: KindEpisode, Title: "Two", SeriesKey: showB, Season: 2, Episode: 1, Paths: []string{"/b/s2e1.mkv"}},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.MergeDuplicates(); err != nil {
		t.Fatal(err)
	}
	movies, _, err := st.ListItems(Query{Kind: KindMovie})
	if err != nil || len(movies) != 3 {
		t.Fatalf("movies = %d %v, want 3 (two Godzilla films + merged Bumblebee)", len(movies), err)
	}
	for _, m := range movies {
		if m.TMDBID == 42 && len(m.Paths) != 2 {
			t.Fatalf("bumblebee paths = %+v", m.Paths)
		}
	}
	series, _, err := st.ListItems(Query{Kind: KindSeries})
	if err != nil || len(series) != 1 {
		t.Fatalf("series = %+v %v", series, err)
	}
	mergedKey := series[0].Key
	eps, _, err := st.ListItems(Query{Kind: KindEpisode, SeriesKey: mergedKey, Sort: SortSeasonEp, Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	if len(eps) != 2 {
		t.Fatalf("episodes = %+v, want both seasons under %q", eps, mergedKey)
	}
	if eps[0].Season != 1 || len(eps[0].Paths) != 2 {
		t.Fatalf("s1e1 = %+v, want two versions", eps[0])
	}
}

func TestStoreCertificationRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "index.db")
	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	lib, err := st.AddLibrary("/media/movies", "auto")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.ReplaceItems(lib.ID, []*Item{
		{Key: "m:a:2020", Kind: KindMovie, Title: "A", Year: 2020, Paths: []string{"/a.mkv"}, State: MatchAuto, TMDBID: 1},
		{Key: "m:b:2021", Kind: KindMovie, Title: "B", Year: 2021, Paths: []string{"/b.mkv"}, State: MatchUnmatched},
	}); err != nil {
		t.Fatal(err)
	}
	movies, _, err := st.ListItems(Query{Kind: KindMovie})
	if err != nil {
		t.Fatal(err)
	}
	var matchedID int64
	for _, m := range movies {
		if m.TMDBID == 1 {
			matchedID = m.ID
		}
	}
	if matchedID == 0 {
		t.Fatal("matched item missing")
	}
	if err := st.SetItemCertification(matchedID, "PG-13"); err != nil {
		t.Fatal(err)
	}
	got, err := st.GetItem(matchedID)
	if err != nil || got.Certification != "PG-13" {
		t.Fatalf("certification = %q err=%v", got.Certification, err)
	}
	missing, err := st.ItemsMissingCertifications(10)
	if err != nil {
		t.Fatal(err)
	}
	if len(missing) != 0 {
		t.Fatalf("missing = %+v, want none (unmatched items have no TMDB id)", missing)
	}
	if err := st.SetItemCertification(matchedID, ""); err != nil {
		t.Fatal(err)
	}
	missing, err = st.ItemsMissingCertifications(10)
	if err != nil || len(missing) != 1 || missing[0].ID != matchedID {
		t.Fatalf("missing after clear = %+v %v", missing, err)
	}
}

func TestStoreCertificationMigration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "index.db")
	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB().Exec(`ALTER TABLE items DROP COLUMN certification`); err != nil {
		t.Skipf("sqlite build cannot drop column: %v", err)
	}
	if _, err := st.DB().Exec(`PRAGMA user_version=11`); err != nil {
		t.Fatal(err)
	}
	st.Close()

	st, err = Open(path)
	if err != nil {
		t.Fatalf("reopen old db: %v", err)
	}
	defer st.Close()
	lib, err := st.AddLibrary("/media/movies", "auto")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.ReplaceItems(lib.ID, []*Item{
		{Key: "m:a:2020", Kind: KindMovie, Title: "A", Paths: []string{"/a.mkv"}, State: MatchAuto, TMDBID: 1},
	}); err != nil {
		t.Fatal(err)
	}
	movies, _, err := st.ListItems(Query{Kind: KindMovie})
	if err != nil || len(movies) != 1 {
		t.Fatalf("movies after migration: %+v %v", movies, err)
	}
	if err := st.SetItemCertification(movies[0].ID, "R"); err != nil {
		t.Fatalf("certification column missing after migration: %v", err)
	}
}

func TestStoreSortRuntimeAndLastPlayed(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	lib, err := st.AddLibrary("/media/movies", "auto")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.ReplaceItems(lib.ID, []*Item{
		{Key: "m:a", Kind: KindMovie, Title: "A", Runtime: 120, Paths: []string{"/a.mkv"}, State: MatchAuto},
		{Key: "m:b", Kind: KindMovie, Title: "B", Runtime: 90, Paths: []string{"/b.mkv"}, State: MatchAuto},
		{Key: "m:c", Kind: KindMovie, Title: "C", Runtime: 0, Paths: []string{"/c.mkv"}, State: MatchAuto},
	}); err != nil {
		t.Fatal(err)
	}
	movies, _, err := st.ListItems(Query{Kind: KindMovie})
	if err != nil {
		t.Fatal(err)
	}
	byTitle := map[string]*Item{}
	for i := range movies {
		byTitle[movies[i].Title] = &movies[i]
	}
	if err := st.SetProgress(byTitle["A"].ID, 10, 100); err != nil {
		t.Fatal(err)
	}
	if err := st.SetProgress(byTitle["B"].ID, 20, 100); err != nil {
		t.Fatal(err)
	}
	// Make B the most recent play.
	if _, err := st.DB().Exec(`UPDATE play_history SET updated_at=? WHERE item_id=?`, time.Now().Add(time.Hour).Unix(), byTitle["B"].ID); err != nil {
		t.Fatal(err)
	}
	runtime, _, err := st.ListItems(Query{Kind: KindMovie, Sort: SortRuntime})
	if err != nil {
		t.Fatal(err)
	}
	if got := titles(runtime); len(got) != 3 || got[0] != "A" || got[1] != "B" || got[2] != "C" {
		t.Fatalf("runtime order = %v", got)
	}
	recent, _, err := st.ListItems(Query{Kind: KindMovie, Sort: SortLastPlayed})
	if err != nil {
		t.Fatal(err)
	}
	if got := titles(recent); len(got) != 3 || got[0] != "B" || got[1] != "A" || got[2] != "C" {
		t.Fatalf("last played order = %v", got)
	}
}

func TestStorePlayStatusFilter(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	lib, _ := st.AddLibrary("/media/movies", "auto")
	if err := st.ReplaceItems(lib.ID, []*Item{
		{Key: "m:none", Kind: KindMovie, Title: "None", Paths: []string{"/n.mkv"}, State: MatchAuto},
		{Key: "m:half", Kind: KindMovie, Title: "Half", Paths: []string{"/h.mkv"}, State: MatchAuto},
		{Key: "m:full", Kind: KindMovie, Title: "Full", Paths: []string{"/f.mkv"}, State: MatchAuto},
	}); err != nil {
		t.Fatal(err)
	}
	movies, _, _ := st.ListItems(Query{Kind: KindMovie})
	byTitle := map[string]*Item{}
	for i := range movies {
		byTitle[movies[i].Title] = &movies[i]
	}
	if err := st.SetProgress(byTitle["Half"].ID, 50, 100); err != nil {
		t.Fatal(err)
	}
	if err := st.SetProgress(byTitle["Full"].ID, 100, 100); err != nil {
		t.Fatal(err)
	}
	for status, want := range map[string]string{
		"unplayed": "None",
		"progress": "Half",
		"played":   "Full",
	} {
		items, _, err := st.ListItems(Query{Kind: KindMovie, PlayStatus: status})
		if err != nil {
			t.Fatal(err)
		}
		if len(items) != 1 || items[0].Title != want {
			t.Fatalf("%s = %v, want %s", status, titles(items), want)
		}
	}
}

func TestStorePlayStatusSeries(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	lib, _ := st.AddLibrary("/media/tv", "auto")
	sk := "s:show"
	if err := st.ReplaceItems(lib.ID, []*Item{
		{Key: sk, Kind: KindSeries, Title: "Show", SeriesKey: sk, Paths: []string{"/show"}, State: MatchAuto},
		{Key: "e1", Kind: KindEpisode, Title: "E1", SeriesKey: sk, Season: 1, Episode: 1, Paths: []string{"/e1.mkv"}, State: MatchAuto},
		{Key: "e2", Kind: KindEpisode, Title: "E2", SeriesKey: sk, Season: 1, Episode: 2, Paths: []string{"/e2.mkv"}, State: MatchAuto},
	}); err != nil {
		t.Fatal(err)
	}
	eps, _, _ := st.ListItems(Query{Kind: KindEpisode})
	if len(eps) != 2 {
		t.Fatalf("episodes = %+v", eps)
	}
	status := func() map[string]int {
		out := map[string]int{}
		for _, s := range []string{"unplayed", "progress", "played"} {
			items, _, err := st.ListItems(Query{Kind: KindSeries, PlayStatus: s})
			if err != nil {
				t.Fatal(err)
			}
			out[s] = len(items)
		}
		return out
	}
	if got := status(); got["unplayed"] != 1 || got["progress"] != 0 || got["played"] != 0 {
		t.Fatalf("fresh status = %v", got)
	}
	if err := st.SetProgress(eps[0].ID, 50, 100); err != nil {
		t.Fatal(err)
	}
	if got := status(); got["unplayed"] != 0 || got["progress"] != 1 || got["played"] != 0 {
		t.Fatalf("in-progress status = %v", got)
	}
	if err := st.SetProgress(eps[0].ID, 100, 100); err != nil {
		t.Fatal(err)
	}
	if err := st.SetProgress(eps[1].ID, 100, 100); err != nil {
		t.Fatal(err)
	}
	if got := status(); got["unplayed"] != 0 || got["progress"] != 0 || got["played"] != 1 {
		t.Fatalf("watched status = %v", got)
	}
}

// TestStorePlayStatusSeriesRewatchProgress: once every episode is watched, a
// rewatch progress row on one episode puts the series back in "progress" just
// like a movie with watched=1 and partial progress (and it stays "played").
func TestStorePlayStatusSeriesRewatchProgress(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	lib, _ := st.AddLibrary("/media/tv", "auto")
	sk := "s:show"
	if err := st.ReplaceItems(lib.ID, []*Item{
		{Key: sk, Kind: KindSeries, Title: "Show", SeriesKey: sk, Paths: []string{"/show"}, State: MatchAuto},
		{Key: "e1", Kind: KindEpisode, Title: "E1", SeriesKey: sk, Season: 1, Episode: 1, Paths: []string{"/e1.mkv"}, State: MatchAuto},
		{Key: "e2", Kind: KindEpisode, Title: "E2", SeriesKey: sk, Season: 1, Episode: 2, Paths: []string{"/e2.mkv"}, State: MatchAuto},
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.SetSeriesWatched(lib.ID, sk, true); err != nil {
		t.Fatal(err)
	}
	eps, _, _ := st.ListItems(Query{Kind: KindEpisode, SeriesKey: sk, Sort: SortSeasonEp})
	if len(eps) != 2 {
		t.Fatalf("episodes = %d, want 2", len(eps))
	}
	if err := st.SetProgress(eps[0].ID, 30, 100); err != nil {
		t.Fatal(err)
	}
	count := func(status string) int {
		items, _, err := st.ListItems(Query{Kind: KindSeries, PlayStatus: status})
		if err != nil {
			t.Fatal(err)
		}
		return len(items)
	}
	if got := count("progress"); got != 1 {
		t.Fatalf("progress series = %d, want 1 (all watched with one rewatch in progress)", got)
	}
	if got := count("played"); got != 1 {
		t.Fatalf("played series = %d, want 1 (all episodes watched)", got)
	}
	if got := count("unplayed"); got != 0 {
		t.Fatalf("unplayed series = %d, want 0", got)
	}
}

func TestStoreCertificationFilter(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	lib, _ := st.AddLibrary("/media/movies", "auto")
	if err := st.ReplaceItems(lib.ID, []*Item{
		{Key: "m:a", Kind: KindMovie, Title: "A", Paths: []string{"/a.mkv"}, State: MatchAuto},
		{Key: "m:b", Kind: KindMovie, Title: "B", Paths: []string{"/b.mkv"}, State: MatchAuto},
		{Key: "m:c", Kind: KindMovie, Title: "C", Paths: []string{"/c.mkv"}, State: MatchAuto},
	}); err != nil {
		t.Fatal(err)
	}
	movies, _, _ := st.ListItems(Query{Kind: KindMovie})
	for i := range movies {
		cert := ""
		switch movies[i].Title {
		case "A":
			cert = "PG-13"
		case "B":
			cert = "R"
		}
		if err := st.SetItemCertification(movies[i].ID, cert); err != nil {
			t.Fatal(err)
		}
	}
	got, _, err := st.ListItems(Query{Kind: KindMovie, Certification: "R"})
	if err != nil || len(got) != 1 || got[0].Title != "B" {
		t.Fatalf("certification filter = %v %v", titles(got), err)
	}
	distinct, err := st.Certifications(0, KindMovie)
	if err != nil {
		t.Fatal(err)
	}
	if len(distinct) != 2 || distinct[0] != "PG-13" || distinct[1] != "R" {
		t.Fatalf("certifications = %v", distinct)
	}
	if seriesCerts, _ := st.Certifications(0, KindSeries); len(seriesCerts) != 0 {
		t.Fatalf("series certifications = %v", seriesCerts)
	}
}

func TestStoreRandomItem(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	lib, _ := st.AddLibrary("/media/movies", "auto")
	if err := st.ReplaceItems(lib.ID, []*Item{
		{Key: "m:a", Kind: KindMovie, Title: "Action A", Genres: []string{"动作"}, Paths: []string{"/a.mkv"}, State: MatchAuto},
		{Key: "m:b", Kind: KindMovie, Title: "Drama B", Genres: []string{"剧情"}, Paths: []string{"/b.mkv"}, State: MatchAuto},
	}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 10; i++ {
		it, err := st.RandomItem(Query{Kind: KindMovie, Genre: "动作"})
		if err != nil {
			t.Fatal(err)
		}
		if it == nil || it.Title != "Action A" {
			t.Fatalf("random = %+v", it)
		}
	}
	none, err := st.RandomItem(Query{Kind: KindMovie, Genre: "不存在"})
	if err != nil || none != nil {
		t.Fatalf("empty random = %+v %v", none, err)
	}
}

// createV16DB builds an index with the schema-16 play_history table (no
// watched/watched_at columns) and two movies: A finished, B in progress.
func createV16DB(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "v16.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		`CREATE TABLE libraries (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			root TEXT NOT NULL UNIQUE,
			kind TEXT NOT NULL DEFAULT 'auto',
			name TEXT NOT NULL DEFAULT '',
			enabled INTEGER NOT NULL DEFAULT 1,
			created_at INTEGER NOT NULL
		)`,
		`CREATE TABLE items (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			library_id INTEGER NOT NULL,
			key TEXT NOT NULL,
			kind TEXT NOT NULL,
			title TEXT NOT NULL,
			year INTEGER NOT NULL DEFAULT 0,
			end_year INTEGER NOT NULL DEFAULT 0,
			status TEXT NOT NULL DEFAULT '',
			season INTEGER NOT NULL DEFAULT 0,
			episode INTEGER NOT NULL DEFAULT 0,
			series_key TEXT NOT NULL DEFAULT '',
			paths TEXT NOT NULL DEFAULT '[]',
			tmdb_id INTEGER NOT NULL DEFAULT 0,
			overview TEXT NOT NULL DEFAULT '',
			poster TEXT NOT NULL DEFAULT '',
			backdrop TEXT NOT NULL DEFAULT '',
			logo TEXT NOT NULL DEFAULT '',
			certification TEXT NOT NULL DEFAULT '',
			rating REAL NOT NULL DEFAULT 0,
			runtime INTEGER NOT NULL DEFAULT 0,
			genres TEXT NOT NULL DEFAULT '[]',
			people TEXT NOT NULL DEFAULT '[]',
			match_state TEXT NOT NULL DEFAULT 'unmatched',
			match_score REAL NOT NULL DEFAULT 0,
			updated_at INTEGER NOT NULL,
			created_at INTEGER NOT NULL DEFAULT 0,
			collection_id INTEGER NOT NULL DEFAULT 0,
			collection_name TEXT NOT NULL DEFAULT '',
			collection_poster TEXT NOT NULL DEFAULT '',
			collection_backdrop TEXT NOT NULL DEFAULT '',
			collection_checked INTEGER NOT NULL DEFAULT 0,
			favorite INTEGER NOT NULL DEFAULT 0,
			UNIQUE (library_id, key)
		)`,
		`CREATE TABLE play_history (
			item_id INTEGER PRIMARY KEY REFERENCES items(id) ON DELETE CASCADE,
			position REAL NOT NULL DEFAULT 0,
			duration REAL NOT NULL DEFAULT 0,
			updated_at INTEGER NOT NULL
		)`,
		`INSERT INTO libraries (id, root, kind, name, enabled, created_at) VALUES (1, '/media/movies', 'movies', 'movies', 1, 1700000000)`,
		`INSERT INTO items (id, library_id, key, kind, title, updated_at) VALUES (1, 1, 'm:a', 'movie', 'A', 1700000000)`,
		`INSERT INTO items (id, library_id, key, kind, title, updated_at) VALUES (2, 1, 'm:b', 'movie', 'B', 1700000000)`,
		`INSERT INTO play_history (item_id, position, duration, updated_at) VALUES (1, 100, 100, 1700000100)`,
		`INSERT INTO play_history (item_id, position, duration, updated_at) VALUES (2, 40, 100, 1700000200)`,
		`PRAGMA user_version=16`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			_ = db.Close()
			t.Fatalf("build v16 schema: %v", err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestSchemaV16ToV17MigratesWatched(t *testing.T) {
	st, err := Open(createV16DB(t))
	if err != nil {
		t.Fatalf("open v16 index: %v", err)
	}
	defer st.Close()

	var version int
	if err := st.DB().QueryRow(`PRAGMA user_version`).Scan(&version); err != nil {
		t.Fatal(err)
	}
	if version != schemaVersion {
		t.Fatalf("user_version = %d, want %d", version, schemaVersion)
	}

	info, err := st.ProgressBatch([]int64{1, 2})
	if err != nil {
		t.Fatal(err)
	}
	a := info[1]
	if !a.Watched || !a.Played() || a.WatchedAt != 1700000100 || a.Position != 0 || a.Duration != 100 {
		t.Fatalf("finished movie A = %+v, want watched at updated_at with position 0", a)
	}
	b := info[2]
	if b.Watched || b.Played() || b.WatchedAt != 0 || b.Position != 40 || b.Duration != 100 {
		t.Fatalf("unfinished movie B = %+v, want unwatched with position 40", b)
	}
	if pos, dur, ok := st.Progress(1); !ok || pos != 0 || dur != 100 {
		t.Fatalf("Progress(A) = %v/%v ok=%v, want 0/100 true", pos, dur, ok)
	}
	if pos, dur, ok := st.Progress(2); !ok || pos != 40 || dur != 100 {
		t.Fatalf("Progress(B) = %v/%v ok=%v, want 40/100 true", pos, dur, ok)
	}
}

// A v17 database that already holds synced remote progress at >=95% (watched
// stays 0) must keep it across reopens: the v16 legacy rewrite only runs on
// the upgrade, not on every Open.
func TestSchemaV17ReopenPreservesSyncedProgress(t *testing.T) {
	path := createV16DB(t)
	st, err := Open(path)
	if err != nil {
		t.Fatalf("open v16 index: %v", err)
	}
	// Simulate a remote 96% rewatch progress row written by the sync engine.
	if _, err := st.DB().Exec(`UPDATE play_history SET watched=0, watched_at=0, position=96, duration=100 WHERE item_id=2`); err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}

	for reopen := 0; reopen < 2; reopen++ {
		st, err := Open(path)
		if err != nil {
			t.Fatalf("reopen %d: %v", reopen, err)
		}
		var version int
		if err := st.DB().QueryRow(`PRAGMA user_version`).Scan(&version); err != nil {
			t.Fatal(err)
		}
		if version != schemaVersion {
			t.Fatalf("reopen %d: user_version = %d, want %d", reopen, version, schemaVersion)
		}
		info, err := st.ProgressBatch([]int64{2})
		if err != nil {
			t.Fatal(err)
		}
		w := info[2]
		if w.Watched || w.Played() || w.WatchedAt != 0 || w.Position != 96 || w.Duration != 100 {
			t.Fatalf("reopen %d: row = %+v, want watched=false position=96 duration=100", reopen, w)
		}
		if err := st.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestSetProgressMarksWatchedAtThreshold(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	lib, _ := st.AddLibrary("/media/movies", "movies")
	if err := st.ReplaceItems(lib.ID, []*Item{
		{Key: "m:movie", Kind: KindMovie, Title: "Movie", Runtime: 100},
	}); err != nil {
		t.Fatal(err)
	}
	it, err := st.ItemByKey(KindMovie, "m:movie")
	if err != nil || it == nil {
		t.Fatalf("movie = %+v (%v)", it, err)
	}

	if err := st.SetProgress(it.ID, 94, 100); err != nil {
		t.Fatal(err)
	}
	info, _ := st.ProgressBatch([]int64{it.ID})
	w := info[it.ID]
	if w.Watched || w.Played() || w.Position != 94 || w.Duration != 100 {
		t.Fatalf("94%% progress = %+v, want unwatched position 94", w)
	}
	if cont, _, _ := st.ContinuePage(lib.ID, 0, 10); len(cont) != 1 {
		t.Fatalf("94%% not in continue watching: %+v", cont)
	}

	if err := st.SetProgress(it.ID, 95, 100); err != nil {
		t.Fatal(err)
	}
	info, _ = st.ProgressBatch([]int64{it.ID})
	w = info[it.ID]
	if !w.Watched || !w.Played() || w.WatchedAt <= 0 || w.Position != 0 || w.Duration != 100 {
		t.Fatalf("95%% progress = %+v, want watched with position 0 and duration 100", w)
	}
	if cont, _, _ := st.ContinuePage(lib.ID, 0, 10); len(cont) != 0 {
		t.Fatalf("finished movie still in continue watching: %+v", cont)
	}
}

func TestRewatchKeepsWatchedAndProgress(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	lib, _ := st.AddLibrary("/media/movies", "movies")
	if err := st.ReplaceItems(lib.ID, []*Item{
		{Key: "m:rewatch", Kind: KindMovie, Title: "Rewatch", Runtime: 100},
	}); err != nil {
		t.Fatal(err)
	}
	it, _ := st.ItemByKey(KindMovie, "m:rewatch")

	if err := st.SetProgress(it.ID, 100, 100); err != nil {
		t.Fatal(err)
	}
	info, _ := st.ProgressBatch([]int64{it.ID})
	if !info[it.ID].Watched || info[it.ID].WatchedAt <= 0 {
		t.Fatalf("finished movie = %+v, want watched", info[it.ID])
	}
	watchedAt := info[it.ID].WatchedAt

	if err := st.SetProgress(it.ID, 30, 100); err != nil {
		t.Fatal(err)
	}
	info, _ = st.ProgressBatch([]int64{it.ID})
	w := info[it.ID]
	if !w.Watched || !w.Played() || w.Position != 30 || w.Duration != 100 || w.WatchedAt != watchedAt {
		t.Fatalf("rewatch progress = %+v, want watched with position 30 and original watched_at %d", w, watchedAt)
	}
	cont, total, err := st.ContinuePage(lib.ID, 0, 10)
	if err != nil || total != 1 || len(cont) != 1 || cont[0].ID != it.ID || cont[0].Position != 30 {
		t.Fatalf("continue watching = %+v total=%d err=%v, want rewatch item at 30", cont, total, err)
	}

	if err := st.SetItemWatched(it.ID, false); err != nil {
		t.Fatal(err)
	}
	info, _ = st.ProgressBatch([]int64{it.ID})
	w = info[it.ID]
	if w.Watched || w.Played() || w.Position != 0 || w.Duration != 0 {
		t.Fatalf("unwatched item = %+v, want watched=false and progress cleared", w)
	}
	if cont, _, _ := st.ContinuePage(lib.ID, 0, 10); len(cont) != 0 {
		t.Fatalf("unwatched item still in continue watching: %+v", cont)
	}
}

func TestSetItemWatchedDoesNotUseFullPosition(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	lib, _ := st.AddLibrary("/media/mixed", "auto")
	if err := st.ReplaceItems(lib.ID, []*Item{
		{Key: "m:movie", Kind: KindMovie, Title: "Movie", Runtime: 100},
		{Key: "s:show", Kind: KindSeries, Title: "Show", SeriesKey: "s:show"},
		{Key: "e:1", Kind: KindEpisode, Title: "E1", SeriesKey: "s:show", Season: 1, Episode: 1, Runtime: 40},
		{Key: "e:2", Kind: KindEpisode, Title: "E2", SeriesKey: "s:show", Season: 1, Episode: 2, Runtime: 40},
	}); err != nil {
		t.Fatal(err)
	}
	movie, _ := st.ItemByKey(KindMovie, "m:movie")
	if err := st.SetItemWatched(movie.ID, true); err != nil {
		t.Fatal(err)
	}
	info, _ := st.ProgressBatch([]int64{movie.ID})
	w := info[movie.ID]
	if !w.Watched || !w.Played() || w.Position != 0 || w.WatchedAt <= 0 || w.Duration != 6000 {
		t.Fatalf("watched movie = %+v, want watched with position 0 and runtime duration", w)
	}
	if cont, _, _ := st.ContinuePage(lib.ID, 0, 10); len(cont) != 0 {
		t.Fatalf("manually watched movie in continue watching: %+v", cont)
	}

	if err := st.SetSeriesWatched(lib.ID, "s:show", true); err != nil {
		t.Fatal(err)
	}
	eps, _, _ := st.ListItems(Query{Kind: KindEpisode, SeriesKey: "s:show", Sort: SortSeasonEp})
	if len(eps) != 2 {
		t.Fatalf("episodes = %d, want 2", len(eps))
	}
	info, _ = st.ProgressBatch([]int64{eps[0].ID, eps[1].ID})
	for _, ep := range eps {
		w := info[ep.ID]
		if !w.Watched || !w.Played() || w.Position != 0 || w.WatchedAt <= 0 || w.Duration != 2400 {
			t.Fatalf("series episode %d = %+v, want watched with position 0", ep.ID, w)
		}
	}
	if cont, _, _ := st.ContinuePage(lib.ID, 0, 10); len(cont) != 0 {
		t.Fatalf("watched series episodes in continue watching: %+v", cont)
	}

	// Rewatch progress on a watched episode; marking the series watched again
	// upserts the existing rows and clears that position.
	if err := st.SetProgress(eps[0].ID, 30, 100); err != nil {
		t.Fatal(err)
	}
	if err := st.SetSeriesWatched(lib.ID, "s:show", true); err != nil {
		t.Fatal(err)
	}
	info, _ = st.ProgressBatch([]int64{eps[0].ID})
	if w := info[eps[0].ID]; !w.Watched || w.Position != 0 {
		t.Fatalf("re-marked series episode = %+v, want watched with position 0", w)
	}
	// Rewatch progress, then ClearProgress keeps watched.
	if err := st.SetProgress(eps[0].ID, 30, 100); err != nil {
		t.Fatal(err)
	}
	if err := st.ClearProgress(eps[0].ID); err != nil {
		t.Fatal(err)
	}
	info, _ = st.ProgressBatch([]int64{eps[0].ID})
	w = info[eps[0].ID]
	if !w.Watched || !w.Played() || w.Position != 0 || w.Duration != 0 {
		t.Fatalf("ClearProgress on watched episode = %+v, want watched kept and progress cleared", w)
	}
	if cont, _, _ := st.ContinuePage(lib.ID, 0, 10); len(cont) != 0 {
		t.Fatalf("cleared rewatch progress still in continue watching: %+v", cont)
	}

	// Unwatching the series clears both watched and progress on every episode.
	if err := st.SetSeriesWatched(lib.ID, "s:show", false); err != nil {
		t.Fatal(err)
	}
	info, _ = st.ProgressBatch([]int64{eps[0].ID, eps[1].ID})
	for _, ep := range eps {
		if w := info[ep.ID]; w.Watched || w.Played() || w.Position != 0 || w.Duration != 0 {
			t.Fatalf("unwatched episode %d = %+v", ep.ID, w)
		}
	}
}

func titles(items []Item) []string {
	out := make([]string, len(items))
	for i := range items {
		out[i] = items[i].Title
	}
	return out
}

func TestEmbyServerAutoName(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	autoID, err := st.AddEmbyServer(EmbyServer{
		Name: "http://192.168.1.10:8096", Type: "emby",
		Address: "http://192.168.1.10:8096", NameAuto: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.UpdateEmbyServerAutoName(autoID, "Living Room"); err != nil {
		t.Fatal(err)
	}
	srv, err := st.EmbyServerByID(autoID)
	if err != nil || srv == nil {
		t.Fatalf("auto server: %+v %v", srv, err)
	}
	if srv.Name != "Living Room" || !srv.NameAuto {
		t.Fatalf("auto name = %q auto=%v", srv.Name, srv.NameAuto)
	}

	customID, err := st.AddEmbyServer(EmbyServer{
		Name: "My Server", Type: "emby", Address: "http://192.168.1.20:8096", NameAuto: false,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.UpdateEmbyServerAutoName(customID, "Other"); err != nil {
		t.Fatal(err)
	}
	custom, err := st.EmbyServerByID(customID)
	if err != nil || custom == nil {
		t.Fatalf("custom server: %+v %v", custom, err)
	}
	if custom.Name != "My Server" || custom.NameAuto {
		t.Fatalf("custom name = %q auto=%v", custom.Name, custom.NameAuto)
	}
}

func TestStoreNormalizeGenresMergesAliases(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	lib, err := st.AddLibrary("/media", "movies")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.ReplaceItems(lib.ID, []*Item{
		{Key: "m:a", Kind: KindMovie, Title: "A", State: MatchNFO, TMDBID: 1, Genres: []string{"Action", "动作", "Sci-Fi", "Science Fiction"}},
		{Key: "m:b", Kind: KindMovie, Title: "B", State: MatchAuto, TMDBID: 2, Genres: []string{"Drama"}},
	}); err != nil {
		t.Fatal(err)
	}
	before, _, _ := st.ListItems(Query{Kind: KindMovie, Sort: SortUpdated})
	updatedAt := map[string]time.Time{}
	for _, it := range before {
		updatedAt[it.Key] = it.UpdatedAt
	}
	n, err := st.NormalizeGenres("zh-CN")
	if err != nil || n != 2 {
		t.Fatalf("NormalizeGenres = %d, %v; want 2 changed", n, err)
	}
	items, _, _ := st.ListItems(Query{Kind: KindMovie, Sort: SortUpdated})
	byKey := map[string]*Item{}
	for i := range items {
		it := items[i]
		byKey[it.Key] = &it
		if it.UpdatedAt != updatedAt[it.Key] {
			t.Fatalf("%s updated_at changed from %v to %v", it.Key, updatedAt[it.Key], it.UpdatedAt)
		}
	}
	if got := byKey["m:a"].Genres; len(got) != 2 || got[0] != "动作" || got[1] != "科幻" {
		t.Fatalf("normalized genres = %v, want [动作 科幻]", got)
	}
	if got := byKey["m:b"].Genres; len(got) != 1 || got[0] != "剧情" {
		t.Fatalf("drama genres = %v, want [剧情]", got)
	}
	// Second pass is a no-op.
	if n, err := st.NormalizeGenres("zh-CN"); err != nil || n != 0 {
		t.Fatalf("second NormalizeGenres = %d, %v; want 0", n, err)
	}
}
