package scrape

import (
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
