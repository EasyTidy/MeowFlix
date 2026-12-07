package scrape

import (
	"context"
	"fmt"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
)

type fakeMatcher struct {
	movieHits []SearchResult
	tvHits    []SearchResult
	episodes  map[int][]EpisodeInfo
}

func (f *fakeMatcher) SearchMovie(context.Context, string, int) ([]SearchResult, error) {
	return f.movieHits, nil
}
func (f *fakeMatcher) SearchTV(context.Context, string, int) ([]SearchResult, error) {
	return f.tvHits, nil
}
func (f *fakeMatcher) Movie(_ context.Context, id int64) (*MovieDetail, error) {
	return &MovieDetail{ID: id, Title: "Inception", Overview: "A dream heist.", PosterPath: "/inc.jpg", Backdrop: "/inc-b.jpg", Runtime: 148, Rating: 8.4, Genres: []Genre{{Name: "科幻"}, {Name: "动作"}}}, nil
}
func (f *fakeMatcher) TV(_ context.Context, id int64) (*TVDetail, error) {
	return &TVDetail{ID: id, Name: "九门", Overview: "九门故事", PosterPath: "/jm.jpg", Backdrop: "/jm-b.jpg", Rating: 9, Genres: []Genre{{Name: "剧情"}}}, nil
}
func (f *fakeMatcher) Season(_ context.Context, _ int64, season int) ([]EpisodeInfo, error) {
	return f.episodes[season], nil
}

func TestEngineScanMatchStore(t *testing.T) {
	root := t.TempDir()
	touch(t, filepath.Join(root, "Movies", "Inception (2010)", "Inception.2010.1080p.mkv"))
	touch(t, filepath.Join(root, "TV", "九门", "Season 1", "九门.S01E01.mkv"))
	touch(t, filepath.Join(root, "TV", "九门", "Season 1", "九门.S01E02.mkv"))

	st, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	m := &fakeMatcher{
		movieHits: []SearchResult{{ID: 27205, Title: "Inception", ReleaseDate: "2010-07-15", VoteAverage: 8.4}},
		tvHits:    []SearchResult{{ID: 999, Name: "九门", FirstAirDate: "2026-07-29"}},
		episodes: map[int][]EpisodeInfo{1: {
			{Number: 1, Name: "第一集", Overview: "第一集简介", Still: "/e1.jpg"},
			{Number: 2, Name: "第二集", Overview: "第二集简介", Still: "/e2.jpg"},
		}},
	}
	e := &Engine{Store: st}
	res, err := e.Run(context.Background(), RunOptions{Root: root, Matcher: m})
	if err != nil {
		t.Fatal(err)
	}
	if res.Run.Status != "done" || res.Run.Total != 4 || res.Run.Matched != 4 {
		t.Fatalf("run = %+v", res.Run)
	}

	movies, _, _ := st.ListItems(Query{Kind: KindMovie})
	if len(movies) != 1 || movies[0].TMDBID != 27205 || movies[0].State != MatchAuto || movies[0].Runtime != 148 {
		t.Fatalf("movie = %+v", movies)
	}
	episodes, _, _ := st.ListItems(Query{Kind: KindEpisode, Sort: SortSeasonEp})
	if len(episodes) != 2 {
		t.Fatalf("episodes = %+v", episodes)
	}
	if len(movies[0].Genres) != 2 || episodes[0].Title != "第一集" || episodes[0].Poster != "/e1.jpg" || episodes[0].State != MatchAuto {
		t.Fatalf("episode 1 = %+v (movie genres %v)", episodes[0], movies[0].Genres)
	}
}

// countingMatcher returns a unique TMDB hit for every query so concurrent
// matching can be checked without items collapsing in dedupeByTMDB.
type countingMatcher struct {
	fakeMatcher
	next atomic.Int64
}

func (m *countingMatcher) SearchMovie(_ context.Context, q string, _ int) ([]SearchResult, error) {
	return []SearchResult{{ID: m.next.Add(1), Title: q, ReleaseDate: "2010-01-01"}}, nil
}

func TestEngineMatchesManyItems(t *testing.T) {
	root := t.TempDir()
	const n = 24
	for i := 1; i <= n; i++ {
		name := fmt.Sprintf("Movie %02d (2010)", i)
		touch(t, filepath.Join(root, name, name+".mkv"))
	}
	st, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	sawScan, sawMatch := false, false
	res, err := (&Engine{Store: st}).Run(context.Background(), RunOptions{
		Root: root, Matcher: &countingMatcher{},
		Progress: func(p Progress) {
			switch p.Phase {
			case "scan":
				sawScan = true
				if p.Dirs == 0 && p.Total == 0 {
					t.Errorf("scan progress without dirs or total: %+v", p)
				}
			case "match":
				sawMatch = true
				if p.Total != n || p.Done > n {
					t.Errorf("match progress = %+v", p)
				}
			}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !sawScan || !sawMatch {
		t.Fatalf("progress phases: scan=%v match=%v", sawScan, sawMatch)
	}
	if res.Run.Total != n || res.Run.Matched != n || res.Run.Failed != 0 {
		t.Fatalf("run = %+v", res.Run)
	}
	movies, _, err := st.ListItems(Query{Kind: KindMovie})
	if err != nil || len(movies) != n {
		t.Fatalf("movies = %d (err %v), want %d", len(movies), err, n)
	}
}

// collectionMatcher matches every movie to a single franchise, so the stored
// collection fields can be checked.
type collectionMatcher struct{ fakeMatcher }

func (m *collectionMatcher) Movie(_ context.Context, id int64) (*MovieDetail, error) {
	return &MovieDetail{
		ID: id, Title: "Inception", Release: "2010-07-15",
		Collection: &CollectionRef{ID: 42, Name: "Inception Collection", PosterPath: "/c.jpg", BackdropPath: "/cb.jpg"},
	}, nil
}

func TestEngineStoresMovieCollection(t *testing.T) {
	root := t.TempDir()
	touch(t, filepath.Join(root, "Inception (2010)", "Inception.2010.1080p.mkv"))
	st, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	m := &collectionMatcher{fakeMatcher{movieHits: []SearchResult{{ID: 7, Title: "Inception", ReleaseDate: "2010-07-15"}}}}
	if _, err := (&Engine{Store: st}).Run(context.Background(), RunOptions{Root: root, Matcher: m}); err != nil {
		t.Fatal(err)
	}
	movies, _, _ := st.ListItems(Query{Kind: KindMovie})
	if len(movies) != 1 {
		t.Fatalf("movies = %d", len(movies))
	}
	got := movies[0]
	if got.CollectionID != 42 || got.CollectionName != "Inception Collection" ||
		got.CollectionPoster != "/c.jpg" || got.CollectionBackdrop != "/cb.jpg" || !got.CollectionChecked {
		t.Fatalf("collection fields = %+v", got)
	}
	cols, err := st.Collections(0)
	if err != nil || len(cols) != 1 || cols[0].ID != 42 || cols[0].Count != 1 {
		t.Fatalf("collections = %+v (err %v)", cols, err)
	}
	in, _, err := st.ListItems(Query{Kind: KindMovie, CollectionID: 42})
	if err != nil || len(in) != 1 {
		t.Fatalf("collection items = %d (err %v)", len(in), err)
	}
}

func TestBackfillCollections(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	lib, err := st.AddLibrary(t.TempDir(), "movies")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.ReplaceItems(lib.ID, []*Item{
		{Key: "m:inception", Kind: KindMovie, Title: "Inception", Year: 2010, TMDBID: 7, State: MatchAuto},
	}); err != nil {
		t.Fatal(err)
	}
	if missing, _ := st.ItemsMissingCollection(10); len(missing) != 1 {
		t.Fatalf("missing before backfill = %d, want 1", len(missing))
	}
	n, err := BackfillCollections(context.Background(), st, &collectionMatcher{}, 10)
	if err != nil || n != 1 {
		t.Fatalf("backfill = %d, %v", n, err)
	}
	// The lookup ran: no item may be retried, even if it had no collection.
	if missing, _ := st.ItemsMissingCollection(10); len(missing) != 0 {
		t.Fatalf("missing after backfill = %d, want 0", len(missing))
	}
	it, err := st.GetItem(1)
	if err != nil {
		t.Fatal(err)
	}
	if it.CollectionID != 42 || !it.CollectionChecked {
		t.Fatalf("backfilled item = %+v", it)
	}
	// A movie with no franchise is marked checked as well.
	if err := st.ReplaceItems(lib.ID, []*Item{
		{Key: "m:tenet", Kind: KindMovie, Title: "Tenet", Year: 2020, TMDBID: 8, State: MatchAuto},
	}); err != nil {
		t.Fatal(err)
	}
	if n, err := BackfillCollections(context.Background(), st, &fakeMatcher{}, 10); err != nil || n != 0 {
		t.Fatalf("no-collection backfill = %d, %v", n, err)
	}
	if missing, _ := st.ItemsMissingCollection(10); len(missing) != 0 {
		t.Fatalf("no-collection item was not marked checked")
	}
}

// blockingMatcher blocks inside the first search until release, so the test
// can observe the index while matching is still in progress.
type blockingMatcher struct {
	fakeMatcher
	started chan struct{}
	release chan struct{}
	once    sync.Once
}

func (m *blockingMatcher) SearchMovie(ctx context.Context, q string, year int) ([]SearchResult, error) {
	m.once.Do(func() { close(m.started) })
	select {
	case <-m.release:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return m.fakeMatcher.SearchMovie(ctx, q, year)
}

func TestEnginePublishesScanBeforeMatching(t *testing.T) {
	root := t.TempDir()
	touch(t, filepath.Join(root, "One (2010)", "One.2010.mkv"))
	touch(t, filepath.Join(root, "Two (2011)", "Two.2011.mkv"))
	st, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	m := &blockingMatcher{
		fakeMatcher: fakeMatcher{movieHits: []SearchResult{{ID: 1, Title: "One", ReleaseDate: "2010-01-01"}}},
		started:     make(chan struct{}),
		release:     make(chan struct{}),
	}
	done := make(chan error, 1)
	go func() {
		_, err := (&Engine{Store: st}).Run(context.Background(), RunOptions{Root: root, Matcher: m})
		done <- err
	}()
	<-m.started // matching has started, which means the scan was published
	items, total, err := st.ListItems(Query{Kind: KindMovie})
	if err != nil || total != 2 || len(items) != 2 {
		t.Fatalf("items while matching = %d/%d (err %v), want 2", len(items), total, err)
	}
	close(m.release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestEngineWithoutMatcherStillIndexes(t *testing.T) {
	root := t.TempDir()
	touch(t, filepath.Join(root, "Inception.2010.1080p.mkv"))
	st, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	res, err := (&Engine{Store: st}).Run(context.Background(), RunOptions{Root: root})
	if err != nil {
		t.Fatal(err)
	}
	if res.Run.Total != 1 || res.Run.Matched != 0 {
		t.Fatalf("run = %+v", res.Run)
	}
	movies, _, _ := st.ListItems(Query{Kind: KindMovie})
	if len(movies) != 1 || movies[0].State != MatchUnmatched {
		t.Fatalf("movies = %+v", movies)
	}
}

func TestScoreMatch(t *testing.T) {
	exact := SearchResult{Title: "Inception", ReleaseDate: "2010-07-15"}
	if s := scoreMatch("Inception", 2010, exact, false); s < 0.99 {
		t.Fatalf("exact match score = %v", s)
	}
	remake := SearchResult{Title: "Inception", ReleaseDate: "2020-01-01"}
	if s := scoreMatch("Inception", 2010, remake, false); s >= MatchThreshold {
		t.Fatalf("wrong year should not match: %v", s)
	}
	other := SearchResult{Title: "Tenet", ReleaseDate: "2010-01-01"}
	if s := scoreMatch("Inception", 2010, other, false); s >= MatchThreshold {
		t.Fatalf("different title should not match: %v", s)
	}
	// Series: a season-pack year must not veto an exact title.
	series := SearchResult{Name: "The Rings of Power", FirstAirDate: "2022-09-01"}
	if s := scoreMatch("The Rings of Power", 2024, series, true); s < MatchThreshold {
		t.Fatalf("lenient year should keep exact title: %v", s)
	}
}

func TestTitleVariants(t *testing.T) {
	vs := TitleVariants("知否知否应是绿肥红瘦 The Story of Ming Lan V2 SUBBED")
	has := func(want string) bool {
		for _, v := range vs {
			if v == want {
				return true
			}
		}
		return false
	}
	if !has("知否知否应是绿肥红瘦") || !has("The Story of Ming Lan") {
		t.Fatalf("variants = %q", vs)
	}
}
