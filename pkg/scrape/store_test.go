package scrape

import (
	"database/sql"
	"path/filepath"
	"testing"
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
