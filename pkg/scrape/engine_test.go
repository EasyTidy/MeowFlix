package scrape

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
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
	return &MovieDetail{ID: id, Title: "Inception", Overview: "A dream heist.", PosterPath: "/inc.jpg", Backdrop: "/inc-b.jpg", Runtime: 148, Rating: 8.4, Certification: "PG-13", Genres: []Genre{{Name: "科幻"}, {Name: "动作"}}}, nil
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
	res, err := (&Engine{Store: st}).Run(context.Background(), RunOptions{Root: root, Matcher: m})
	if err != nil {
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
	// One movie is not a collection.
	if cols, err := st.Collections(0); err != nil || len(cols) != 0 {
		t.Fatalf("single-movie franchise listed as a collection: %+v (err %v)", cols, err)
	}
	if c, err := st.Collection(42); err != nil || c != nil {
		t.Fatalf("Collection(42) = %+v (err %v), want nil for one movie", c, err)
	}
	// Add a second film of the same franchise: the collection appears.
	if err := st.UpsertItems(res.Library.ID, []*Item{{
		Key: "m:second", Kind: KindMovie, Title: "Second", Year: 2011,
		CollectionID: 42, CollectionName: "Inception Collection", CollectionChecked: true,
	}}); err != nil {
		t.Fatal(err)
	}
	cols, err := st.Collections(0)
	if err != nil || len(cols) != 1 || cols[0].ID != 42 || cols[0].Count != 2 {
		t.Fatalf("collections = %+v (err %v)", cols, err)
	}
	in, _, err := st.ListItems(Query{Kind: KindMovie, CollectionID: 42})
	if err != nil || len(in) != 2 {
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
	// An entry without a release date is not evidence for the year.
	noDate := SearchResult{Title: "The Captain"}
	if s := scoreMatch("The Captain", 2019, noDate, false); s >= MatchThreshold {
		t.Fatalf("dateless exact title should not match: %v", s)
	}
	// English connectors differ: "...In China America" vs "...in China and
	// America" is the same film (Once Upon a Time in China and America).
	once := SearchResult{Title: "Once Upon a Time in China and America", ReleaseDate: "1997-02-01"}
	for _, q := range []string{
		// The engine tries this Latin-only variant (TitleVariants).
		"Once Upon A Time In China America",
		"Once.Upon.A.Time.In.ChinaAmerica",
	} {
		if s := scoreMatch(q, 1997, once, false); s < 0.99 {
			t.Errorf("scoreMatch(%q) = %v, want >= 0.99", q, s)
		}
	}
	// Series: a season-pack year must not veto an exact title.
	series := SearchResult{Name: "The Rings of Power", FirstAirDate: "2022-09-01"}
	if s := scoreMatch("The Rings of Power", 2024, series, true); s < MatchThreshold {
		t.Fatalf("lenient year should keep exact title: %v", s)
	}
}

// TestRescanCancelledKeepsLibrary is the C1 regression: a cancelled scan
// returns almost nothing, and the engine must not treat that as "all files
// were deleted".
func TestRescanCancelledKeepsLibrary(t *testing.T) {
	root := t.TempDir()
	touch(t, filepath.Join(root, "Inception.2010.1080p.mkv"))
	st, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	e := &Engine{Store: st}
	if _, err := e.Run(context.Background(), RunOptions{Root: root}); err != nil {
		t.Fatal(err)
	}
	before, _, _ := st.ListItems(Query{Kind: KindMovie})
	if len(before) != 1 {
		t.Fatalf("initial items = %d", len(before))
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := e.Run(ctx, RunOptions{Root: root}); err != nil {
		t.Fatalf("cancelled scan returned error: %v", err)
	}
	after, _, _ := st.ListItems(Query{Kind: KindMovie})
	if len(after) != 1 || after[0].Title != "Inception" {
		t.Fatalf("cancelled scan changed the library: %+v", after)
	}
}

// TestRescanKeepsManualMatch is the H1 regression: a rescan must not replace a
// hand-picked match with a new automatic result (or wipe it on failure).
func TestRescanKeepsManualMatch(t *testing.T) {
	root := t.TempDir()
	touch(t, filepath.Join(root, "Inception.2010.1080p.mkv"))
	st, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	e := &Engine{Store: st}
	auto := &fakeMatcher{movieHits: []SearchResult{{ID: 111, Title: "Wrong Movie", ReleaseDate: "2010-01-01"}}}
	if _, err := e.Run(context.Background(), RunOptions{Root: root, Matcher: auto}); err != nil {
		t.Fatal(err)
	}
	items, _, _ := st.ListItems(Query{Kind: KindMovie})
	if len(items) != 1 {
		t.Fatalf("items = %d", len(items))
	}
	id := items[0].ID
	if err := st.UpdateMatch(id, MatchUpdate{
		Title: "盗梦空间", Year: 2010, TMDBID: 27205, State: MatchManual, Score: 1,
		Poster: "/manual.jpg", Overview: "manual",
	}); err != nil {
		t.Fatal(err)
	}

	// The rescan would pick the wrong automatic hit if the manual state were
	// not respected.
	if _, err := e.Run(context.Background(), RunOptions{Root: root, Matcher: auto}); err != nil {
		t.Fatal(err)
	}
	got, err := st.GetItem(id)
	if err != nil {
		t.Fatal(err)
	}
	if got.State != MatchManual || got.TMDBID != 27205 || got.Title != "盗梦空间" || got.Poster != "/manual.jpg" {
		t.Fatalf("manual match was lost: %+v", got)
	}
}

// failingMatcher simulates TMDB being down during a rescan.
type failingMatcher struct{ fakeMatcher }

func (failingMatcher) SearchMovie(context.Context, string, int) ([]SearchResult, error) {
	return nil, fmt.Errorf("network down")
}

// TestRescanFailedLookupKeepsMetadata is the other half of H1: a temporary
// TMDB outage must not clear an existing automatic match.
func TestRescanFailedLookupKeepsMetadata(t *testing.T) {
	root := t.TempDir()
	touch(t, filepath.Join(root, "Inception.2010.1080p.mkv"))
	st, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	e := &Engine{Store: st}
	good := &fakeMatcher{movieHits: []SearchResult{{ID: 27205, Title: "Inception", ReleaseDate: "2010-07-15"}}}
	if _, err := e.Run(context.Background(), RunOptions{Root: root, Matcher: good}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Run(context.Background(), RunOptions{Root: root, Matcher: &failingMatcher{}}); err != nil {
		t.Fatal(err)
	}
	items, _, _ := st.ListItems(Query{Kind: KindMovie})
	if len(items) != 1 || items[0].State != MatchAuto || items[0].TMDBID != 27205 || items[0].Poster == "" {
		t.Fatalf("metadata lost after failed lookup: %+v", items)
	}
}

func TestApplyPreviousMatchesCarriesFlags(t *testing.T) {
	prev := map[string]*Item{
		"m:old":  {Key: "m:old", Kind: KindMovie, Paths: []string{"/m/x.mkv"}, Private: true, Adult: true, State: MatchAuto, TMDBID: 1},
		"m:same": {Key: "m:same", Kind: KindMovie, Paths: []string{"/m/y.mkv"}, Private: true},
	}
	items := []*Item{
		{Key: "m:new", Kind: KindMovie, Paths: []string{"/m/x.mkv"}},
		{Key: "m:same", Kind: KindMovie, Paths: []string{"/m/y.mkv"}},
	}
	renames := applyPreviousMatches(items, prev)
	if renames["m:old"] != "m:new" {
		t.Fatalf("renames = %v, want m:old -> m:new", renames)
	}
	if !items[0].Private || !items[0].Adult {
		t.Fatalf("renamed item flags = private %v adult %v, want both", items[0].Private, items[0].Adult)
	}
	if !items[1].Private || items[1].Adult {
		t.Fatalf("same-key item flags = private %v adult %v, want private only", items[1].Private, items[1].Adult)
	}
}

// TestMigrateRenamedItems: a parse fix that changes an item's key must move
// the favorite flag and playback position instead of losing them with the old
// row.
func TestMigrateRenamedItems(t *testing.T) {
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
		{Key: "m:old", Kind: KindMovie, Title: "Old", Paths: []string{"/m/x.mkv"}},
	}); err != nil {
		t.Fatal(err)
	}
	old, _, _ := st.ListItems(Query{Kind: KindMovie})
	if len(old) != 1 {
		t.Fatalf("old items = %d", len(old))
	}
	if err := st.SetItemFavorite(old[0].ID, true); err != nil {
		t.Fatal(err)
	}
	if err := st.SetProgress(old[0].ID, 120, 600); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertItems(lib.ID, []*Item{
		{Key: "m:new", Kind: KindMovie, Title: "New", Paths: []string{"/m/x.mkv"}},
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.MigrateRenamedItems(lib.ID, map[string]string{"m:old": "m:new"}); err != nil {
		t.Fatal(err)
	}
	var newItem *Item
	if items, _, _ := st.ListItems(Query{Kind: KindMovie}); len(items) == 2 {
		for i := range items {
			if items[i].Key == "m:new" {
				newItem = &items[i]
			}
		}
	}
	if newItem == nil {
		t.Fatal("new item not found")
	}
	if !newItem.Favorite {
		t.Error("favorite flag not migrated")
	}
	if pos, dur, ok := st.Progress(newItem.ID); !ok || pos != 120 || dur != 600 {
		t.Errorf("progress = %v/%v ok=%v, want 120/600", pos, dur, ok)
	}
}

// englishMatcher returns localized hits for the normal search and English
// hits for the fallback, like TMDB with language=zh-CN.
type englishMatcher struct {
	fakeMatcher
	enMovies []SearchResult
	enTV     []SearchResult
}

func (m *englishMatcher) SearchMovieEnglish(context.Context, string, int) ([]SearchResult, error) {
	return m.enMovies, nil
}
func (m *englishMatcher) SearchTVEnglish(context.Context, string, int) ([]SearchResult, error) {
	return m.enTV, nil
}

// TestEnglishTitleFallback: the localized result ("中国机长") does not score
// against the English release name, but the en-US search does.
func TestEnglishTitleFallback(t *testing.T) {
	root := t.TempDir()
	touch(t, filepath.Join(root, "The.Captain.2019.WEB-DL", "The.Captain.2019.WEB-DL.mkv"))
	st, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	m := &englishMatcher{
		fakeMatcher: fakeMatcher{movieHits: []SearchResult{{
			ID: 589712, Title: "中国机长", OriginalTitle: "中国机长", ReleaseDate: "2019-09-30",
		}}},
		enMovies: []SearchResult{{
			ID: 589712, Title: "The Captain", OriginalTitle: "中国机长", ReleaseDate: "2019-09-30",
		}},
	}
	if _, err := (&Engine{Store: st}).Run(context.Background(), RunOptions{Root: root, Matcher: m}); err != nil {
		t.Fatal(err)
	}
	items, _, _ := st.ListItems(Query{Kind: KindMovie})
	if len(items) != 1 || items[0].TMDBID != 589712 || items[0].State != MatchAuto {
		t.Fatalf("movie = %+v", items)
	}
}

// TestWrongYearExactTitleRejected: an exact title from a different year must
// not match just because the server ignores the year filter.
func TestWrongYearExactTitleRejected(t *testing.T) {
	root := t.TempDir()
	touch(t, filepath.Join(root, "The.Captain.2019.WEB-DL", "The.Captain.2019.WEB-DL.mkv"))
	st, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	m := &fakeMatcher{movieHits: []SearchResult{{
		ID: 211785, Title: "The Captain", OriginalTitle: "The Captain", ReleaseDate: "2013-08-08",
	}}}
	if _, err := (&Engine{Store: st}).Run(context.Background(), RunOptions{Root: root, Matcher: m}); err != nil {
		t.Fatal(err)
	}
	items, _, _ := st.ListItems(Query{Kind: KindMovie})
	if len(items) != 1 || items[0].State != MatchFailed || items[0].TMDBID != 0 {
		t.Fatalf("wrong-year title matched: %+v", items)
	}
}

// hintMatcher records searches so the {tmdb-...} fast path can be checked.
type hintMatcher struct {
	fakeMatcher
	searches atomic.Int32
}

func (m *hintMatcher) SearchTV(ctx context.Context, q string, y int) ([]SearchResult, error) {
	m.searches.Add(1)
	return m.fakeMatcher.SearchTV(ctx, q, y)
}
func (m *hintMatcher) TV(context.Context, int64) (*TVDetail, error) {
	return &TVDetail{ID: 71712, Name: "医者", FirstAir: "2017-10-12"}, nil
}

// cityHunterMatcher returns the 1993 film for its parsed title and nothing for
// the title of the wrong previous match.
type cityHunterMatcher struct{ fakeMatcher }

func (m *cityHunterMatcher) SearchMovie(_ context.Context, q string, _ int) ([]SearchResult, error) {
	if strings.Contains(strings.ToLower(q), "city hunter") && !strings.Contains(q, "盗ま") {
		return []SearchResult{{ID: 11198, Title: "City Hunter", ReleaseDate: "1993-01-14"}}, nil
	}
	return nil, nil
}

func (m *cityHunterMatcher) Movie(_ context.Context, id int64) (*MovieDetail, error) {
	return &MovieDetail{ID: id, Title: "城市猎人", Release: "1993-01-14"}, nil
}

// TestRescanCorrectsWrongMatch: a rescan must search with the freshly parsed
// file name, not the wrong title carried over from the previous match. Before
// this, re-matching searched "CITY HUNTER-盗まれたXYZ-" and kept the wrong
// anime entry forever.
func TestRescanCorrectsWrongMatch(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "City.Hunter.1993.mkv")
	touch(t, file)
	st, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	lib, err := st.AddLibrary(root, "movies")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.ReplaceItems(lib.ID, []*Item{{
		Key: "m:cityhunter:1993", Kind: KindMovie,
		Title: "CITY HUNTER－盗まれたXYZ－/ Fire Fever!", Year: 2021,
		TMDBID: 1090849, State: MatchAuto, Score: 1, Poster: "/wrong.jpg",
		Paths: []string{file},
	}}); err != nil {
		t.Fatal(err)
	}
	if _, err := (&Engine{Store: st}).Run(context.Background(), RunOptions{Root: root, Matcher: &cityHunterMatcher{}}); err != nil {
		t.Fatal(err)
	}
	items, _, _ := st.ListItems(Query{Kind: KindMovie})
	if len(items) != 1 || items[0].TMDBID != 11198 || items[0].Title != "城市猎人" || items[0].State != MatchAuto {
		t.Fatalf("rescan kept the wrong match: %+v", items)
	}
}

// TestTMDBHintSkipsSearch: a "{tmdb-71712}" folder annotation is used
// directly, without a title search.
func TestTMDBHintSkipsSearch(t *testing.T) {
	root := t.TempDir()
	touch(t, filepath.Join(root, "医者 (2017) {tmdb-71712}", "Season 1", "医者.S01E01.mkv"))
	st, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	m := &hintMatcher{}
	if _, err := (&Engine{Store: st}).Run(context.Background(), RunOptions{Root: root, Matcher: m}); err != nil {
		t.Fatal(err)
	}
	series, _, _ := st.ListItems(Query{Kind: KindSeries})
	if len(series) != 1 || series[0].TMDBID != 71712 || series[0].State != MatchAuto {
		t.Fatalf("series = %+v", series)
	}
	if n := m.searches.Load(); n != 0 {
		t.Fatalf("title search ran %d times despite the tmdb hint", n)
	}
}

func TestTitleVariantsNumberingAndArtifacts(t *testing.T) {
	has := func(title, want string) bool {
		for _, v := range TitleVariants(title) {
			if v == want {
				return true
			}
		}
		return false
	}
	cases := []struct{ in, want string }{
		{"04 Thunderball", "Thunderball"},
		{"16 Licence To K i l l", "Licence To Kill"},
		{"Mission Impossible 7", "Mission Impossible"},
		{"黑衣人：全球追缉 4KH265版 Men in Black International HD4K X265 AAC English&Mandarin CHS-ENG Mp4Ba", "Men in Black International"},
	}
	for _, c := range cases {
		if !has(c.in, c.want) {
			t.Errorf("TitleVariants(%q) = %q, missing %q", c.in, TitleVariants(c.in), c.want)
		}
	}
}

// missionMatcher only knows the real Dead Reckoning title (without the "7").
type missionMatcher struct{ fakeMatcher }

func (m *missionMatcher) SearchMovie(_ context.Context, q string, year int) ([]SearchResult, error) {
	if strings.EqualFold(strings.TrimSpace(q), "Mission Impossible") && year == 2023 {
		return []SearchResult{{ID: 575264, Title: "Mission: Impossible - Dead Reckoning Part One", ReleaseDate: "2023-07-08"}}, nil
	}
	return nil, nil
}
func (m *missionMatcher) Movie(_ context.Context, id int64) (*MovieDetail, error) {
	return &MovieDetail{ID: id, Title: "碟中谍7：致命清算（上）", Release: "2023-07-08"}, nil
}

func TestSequelNumberVariant(t *testing.T) {
	root := t.TempDir()
	touch(t, filepath.Join(root, "Mission.Impossible.7.2023.mkv"))
	st, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if _, err := (&Engine{Store: st}).Run(context.Background(), RunOptions{Root: root, Matcher: &missionMatcher{}}); err != nil {
		t.Fatal(err)
	}
	items, _, _ := st.ListItems(Query{Kind: KindMovie})
	if len(items) != 1 || items[0].TMDBID != 575264 || items[0].State != MatchAuto {
		t.Fatalf("movie = %+v", items)
	}
}

// nameMatcher lets a test return different hits per query and language.
type nameMatcher struct {
	fakeMatcher
	localized func(q string) []SearchResult
	english   func(q string) []SearchResult
}

func (m *nameMatcher) SearchMovie(_ context.Context, q string, _ int) ([]SearchResult, error) {
	return m.localized(q), nil
}
func (m *nameMatcher) SearchMovieEnglish(_ context.Context, q string, _ int) ([]SearchResult, error) {
	return m.english(q), nil
}
func (m *nameMatcher) SearchTVEnglish(context.Context, string, int) ([]SearchResult, error) {
	return nil, nil
}
func (m *nameMatcher) Movie(_ context.Context, id int64) (*MovieDetail, error) {
	return &MovieDetail{ID: id, Title: "matched", Release: "2016-01-01"}, nil
}

// TestEnglishContainsFallback: a localized containment hit ("What's Your
// Name?") must be checked against the exact en-US title ("Your Name.").
func TestEnglishContainsFallback(t *testing.T) {
	root := t.TempDir()
	touch(t, filepath.Join(root, "Your.Name.2016.mkv"))
	st, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	m := &nameMatcher{
		localized: func(q string) []SearchResult {
			if strings.EqualFold(q, "Your Name") {
				return []SearchResult{{ID: 777507, Title: "What's Your Name?", ReleaseDate: "2016-02-12", Popularity: 0.1}}
			}
			return nil
		},
		english: func(q string) []SearchResult {
			if strings.EqualFold(q, "Your Name") {
				return []SearchResult{{ID: 372058, Title: "Your Name.", ReleaseDate: "2016-07-01", Popularity: 28}}
			}
			return nil
		},
	}
	if _, err := (&Engine{Store: st}).Run(context.Background(), RunOptions{Root: root, Matcher: m}); err != nil {
		t.Fatal(err)
	}
	items, _, _ := st.ListItems(Query{Kind: KindMovie})
	if len(items) != 1 || items[0].TMDBID != 372058 {
		t.Fatalf("movie = %+v", items)
	}
}

// TestMixedTitlePopularityTieBreak: a short Chinese segment ("战斗天使") can
// match an obscure film exactly; the full bilingual release name plus the
// English title must win by popularity.
func TestMixedTitlePopularityTieBreak(t *testing.T) {
	root := t.TempDir()
	touch(t, filepath.Join(root, "阿丽塔.战斗天使.Alita.Battle.Angel.2019.mkv"))
	st, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	wrong := SearchResult{ID: 745970, Title: "战斗天使", ReleaseDate: "2019-10-14", Popularity: 0.27}
	right := SearchResult{ID: 399579, Title: "阿丽塔：战斗天使", OriginalTitle: "Alita: Battle Angel", ReleaseDate: "2019-01-31", Popularity: 15.7}
	m := &nameMatcher{
		localized: func(q string) []SearchResult {
			switch {
			case strings.Contains(q, "战斗天使"):
				return []SearchResult{wrong}
			case strings.Contains(q, "阿丽塔"):
				return []SearchResult{right}
			}
			return nil
		},
		english: func(q string) []SearchResult {
			if strings.EqualFold(strings.TrimSpace(q), "Alita Battle Angel") {
				return []SearchResult{{
					ID: 399579, Title: "Alita: Battle Angel", ReleaseDate: "2019-01-31", Popularity: 15.7,
				}}
			}
			return nil
		},
	}
	if _, err := (&Engine{Store: st}).Run(context.Background(), RunOptions{Root: root, Matcher: m}); err != nil {
		t.Fatal(err)
	}
	items, _, _ := st.ListItems(Query{Kind: KindMovie})
	if len(items) != 1 || items[0].TMDBID != 399579 {
		t.Fatalf("movie = %+v", items)
	}
}

// TestSegmentDoesNotBeatFullTitle: the segmented query "方世玉" is as good as
// the full "方世玉 续集" by score, but the full title must win (the sequel, not
// the more popular original).
func TestSegmentDoesNotBeatFullTitle(t *testing.T) {
	root := t.TempDir()
	touch(t, filepath.Join(root, "方世玉 续集.mkv"))
	st, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	m := &nameMatcher{
		localized: func(q string) []SearchResult {
			switch {
			case strings.Contains(q, "续集"):
				return []SearchResult{{ID: 17811, Title: "方世玉续集", ReleaseDate: "1993-01-01", Popularity: 1}}
			case strings.Contains(q, "方世玉"):
				return []SearchResult{{ID: 17653, Title: "方世玉", ReleaseDate: "1993-01-01", Popularity: 50}}
			}
			return nil
		},
	}
	if _, err := (&Engine{Store: st}).Run(context.Background(), RunOptions{Root: root, Matcher: m}); err != nil {
		t.Fatal(err)
	}
	items, _, _ := st.ListItems(Query{Kind: KindMovie})
	if len(items) != 1 || items[0].TMDBID != 17811 {
		t.Fatalf("movie = %+v", items)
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

func TestBackfillArtworkFillsNfoItemsWithoutOverwriting(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	lib, err := st.AddLibrary("/media", "auto")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.ReplaceItems(lib.ID, []*Item{
		{Key: "s:show", Kind: KindSeries, Title: "Show", Paths: []string{"/tv/show"}, State: MatchNFO, TMDBID: 999},
		{Key: "m:movie", Kind: KindMovie, Title: "Movie", Paths: []string{"/movies/m.mkv"}, State: MatchNFO, TMDBID: 27205, Poster: "/kept.jpg"},
		{Key: "m:none", Kind: KindMovie, Title: "None", Paths: []string{"/movies/n.mkv"}, State: MatchUnmatched},
	}); err != nil {
		t.Fatal(err)
	}
	n, err := BackfillArtwork(context.Background(), st, &fakeMatcher{}, 10)
	if err != nil || n != 2 {
		t.Fatalf("BackfillArtwork = %d, %v; want 2", n, err)
	}
	items, _, err := st.ListItems(Query{Limit: 20})
	if err != nil {
		t.Fatal(err)
	}
	byKey := map[string]*Item{}
	for i := range items {
		byKey[items[i].Key] = &items[i]
	}
	if s := byKey["s:show"]; s == nil || s.Poster != "/jm.jpg" || s.Backdrop != "/jm-b.jpg" {
		t.Fatalf("series artwork = %+v, want poster/backdrop filled", s)
	}
	if m := byKey["m:movie"]; m == nil || m.Poster != "/kept.jpg" || m.Backdrop != "/inc-b.jpg" {
		t.Fatalf("movie artwork = %+v, want existing poster kept and backdrop filled", m)
	}
	if n := byKey["m:none"]; n == nil || n.Poster != "" || n.Backdrop != "" {
		t.Fatalf("unmatched item artwork = %+v, want untouched", n)
	}
}

func TestBackfillCertifications(t *testing.T) {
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
		{Key: "m:a:2010", Kind: KindMovie, Title: "Inception", Year: 2010, Paths: []string{"/a.mkv"}, State: MatchAuto, TMDBID: 1},
		{Key: "m:b:2011", Kind: KindMovie, Title: "Unmatched", Year: 2011, Paths: []string{"/b.mkv"}, State: MatchUnmatched},
	}); err != nil {
		t.Fatal(err)
	}
	n, err := BackfillCertifications(context.Background(), st, &fakeMatcher{}, 10)
	if err != nil || n != 1 {
		t.Fatalf("backfilled = %d err=%v", n, err)
	}
	movies, _, err := st.ListItems(Query{Kind: KindMovie})
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range movies {
		if m.TMDBID == 1 && m.Certification != "PG-13" {
			t.Fatalf("certification = %q", m.Certification)
		}
		if m.TMDBID == 0 && m.Certification != "" {
			t.Fatalf("unmatched item got certification %q", m.Certification)
		}
	}
	if missing, _ := st.ItemsMissingCertifications(10); len(missing) != 0 {
		t.Fatalf("still missing: %+v", missing)
	}
}

func TestCopyMatchFieldsKeepsCertification(t *testing.T) {
	dst := &Item{Title: "fresh"}
	src := &Item{Title: "old", Certification: "PG-13", TMDBID: 1, Rating: 8, Runtime: 100}
	copyMatchFields(dst, src)
	if dst.Certification != "PG-13" {
		t.Fatalf("certification = %q, want PG-13", dst.Certification)
	}
}
