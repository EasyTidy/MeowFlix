package scrape

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// recordingMatcher wraps fakeMatcher and records every search/detail request so
// tests can assert that adult items never reach the regular TMDB matcher.
type recordingMatcher struct {
	fakeMatcher
	mu         sync.Mutex
	searches   []string
	movies     []int64
	tvSearches []string
	seasons    []string
}

func (m *recordingMatcher) SearchMovie(ctx context.Context, q string, year int) ([]SearchResult, error) {
	m.mu.Lock()
	m.searches = append(m.searches, q)
	m.mu.Unlock()
	return m.fakeMatcher.SearchMovie(ctx, q, year)
}

func (m *recordingMatcher) SearchTV(ctx context.Context, q string, year int) ([]SearchResult, error) {
	m.mu.Lock()
	m.tvSearches = append(m.tvSearches, q)
	m.mu.Unlock()
	return m.fakeMatcher.SearchTV(ctx, q, year)
}

func (m *recordingMatcher) Movie(ctx context.Context, id int64) (*MovieDetail, error) {
	m.mu.Lock()
	m.movies = append(m.movies, id)
	m.mu.Unlock()
	return m.fakeMatcher.Movie(ctx, id)
}

func (m *recordingMatcher) Season(ctx context.Context, tvID int64, season int) ([]EpisodeInfo, error) {
	m.mu.Lock()
	m.seasons = append(m.seasons, fmt.Sprintf("%d:%d", tvID, season))
	m.mu.Unlock()
	return m.fakeMatcher.Season(ctx, tvID, season)
}

func (m *recordingMatcher) calls() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.searches) + len(m.movies) + len(m.tvSearches) + len(m.seasons)
}

func (m *recordingMatcher) seasonCalls() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.seasons)
}

func (m *recordingMatcher) searchQueries() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]string(nil), m.searches...)
}

func (m *recordingMatcher) movieIDs() []int64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]int64(nil), m.movies...)
}

// adultEngineServer is a minimal Metatube-compatible metadata service used by
// the engine tests.
type adultEngineServer struct {
	srv      *httptest.Server
	fail     atomic.Bool
	empty    atomic.Bool
	searches atomic.Int64
	requests atomic.Int64
	mu       sync.Mutex
	queries  []string
}

func newAdultEngineServer(t *testing.T) *adultEngineServer {
	t.Helper()
	s := &adultEngineServer{}
	s.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.requests.Add(1)
		if s.empty.Load() {
			if r.URL.Path == "/v1/movies/search" {
				fmt.Fprint(w, `{"data":[]}`)
				return
			}
			http.NotFound(w, r)
			return
		}
		if s.fail.Load() {
			http.Error(w, `{"error":"upstream down"}`, http.StatusInternalServerError)
			return
		}
		switch r.URL.Path {
		case "/v1/movies/search":
			s.searches.Add(1)
			q := r.URL.Query().Get("q")
			s.mu.Lock()
			s.queries = append(s.queries, q)
			s.mu.Unlock()
			fmt.Fprint(w, `{"data":[{"provider":"PROV","id":"one","number":"ABC-123","title":"Example Release"}]}`)
		case "/v1/movies/PROV/one":
			fmt.Fprint(w, `{
				"provider":"PROV","id":"one","number":"ABC-123",
				"title":"Scraped Adult Title","outline":"Scraped outline",
				"release_date":"2021-05-01","rating":8.5,
				"cover":"https://img.example/cover.jpg",
				"backdrop":"https://img.example/fanart.jpg"
			}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(s.srv.Close)
	return s
}

func (s *adultEngineServer) searchQueries() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.queries...)
}

func (s *adultEngineServer) options() *AdultOptions {
	return &AdultOptions{
		Enabled:     true,
		Provider:    "metatube",
		APIBase:     s.srv.URL,
		Timeout:     2 * time.Second,
		HTTPClient:  s.srv.Client(),
		Concurrency: 1,
	}
}

func TestEngineAdultOnlyFlagged(t *testing.T) {
	srv := newAdultEngineServer(t)
	root := t.TempDir()
	touch(t, filepath.Join(root, "ABC-123.mkv"))
	touch(t, filepath.Join(root, "Normal.Film.{tmdb-11}.2020.mkv"))

	st, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	eng := &Engine{Store: st}

	// First scan flags one of the two items as adult.
	first, err := eng.Run(context.Background(), RunOptions{Root: root, Kind: "movies"})
	if err != nil {
		t.Fatal(err)
	}
	adultID := itemIDByPath(t, st, first.Library.ID, "ABC-123.mkv")
	normalID := itemIDByPath(t, st, first.Library.ID, "Normal.Film.{tmdb-11}.2020.mkv")
	if err := st.SetAdult([]int64{adultID}, true); err != nil {
		t.Fatal(err)
	}

	m := &recordingMatcher{fakeMatcher: fakeMatcher{
		movieHits: []SearchResult{{ID: 99, Title: "Something", ReleaseDate: "2020-01-01"}},
	}}
	if _, err := eng.Run(context.Background(), RunOptions{
		Root: root, Kind: "movies", Matcher: m, AdultOptions: srv.options(),
	}); err != nil {
		t.Fatal(err)
	}

	// The adult item is scraped by the adult scraper only.
	adult, err := st.GetItem(adultID)
	if err != nil {
		t.Fatal(err)
	}
	if !adult.Adult || adult.State != MatchAuto {
		t.Fatalf("adult item flags/state = adult:%v state:%s, want true/auto", adult.Adult, adult.State)
	}
	if adult.Title != "Scraped Adult Title" || adult.Overview != "Scraped outline" ||
		adult.Poster != "https://img.example/cover.jpg" || adult.Backdrop != "https://img.example/fanart.jpg" ||
		adult.Year != 2021 || adult.Rating != 8.5 {
		t.Fatalf("adult item fields = %+v", adult)
	}
	provider, payload, err := st.AdultMeta(adultID)
	if err != nil {
		t.Fatal(err)
	}
	if provider != "PROV" || !strings.Contains(payload, "Scraped Adult Title") {
		t.Fatalf("adult_meta = provider %q payload %q", provider, payload)
	}
	var detail AdultDetail
	if err := json.Unmarshal([]byte(payload), &detail); err != nil || detail.Num != "ABC-123" || detail.Title != "Scraped Adult Title" {
		t.Fatalf("adult_meta payload = %q err=%v", payload, err)
	}
	if got := srv.searchQueries(); len(got) != 1 || got[0] != "ABC-123" {
		t.Fatalf("adult scraper queries = %v, want only ABC-123", got)
	}

	// The ordinary item goes to the regular matcher and gets no adult_meta.
	normal, err := st.GetItem(normalID)
	if err != nil {
		t.Fatal(err)
	}
	if normal.Adult || normal.State != MatchAuto || normal.Title != "Inception" || normal.TMDBID != 11 {
		t.Fatalf("normal item = %+v", normal)
	}
	if _, p, _ := st.AdultMeta(normalID); p != "" {
		t.Fatalf("normal item must not get adult_meta: %q", p)
	}
	if ids := m.movieIDs(); len(ids) != 1 || ids[0] != 11 {
		t.Fatalf("matcher Movie ids = %v, want [11]", ids)
	}
	if len(m.searchQueries()) != 0 {
		t.Fatalf("regular matcher searches = %v, want none (adult item must not use it)", m.searchQueries())
	}
}

func TestEngineAdultScrapesWithoutMatcher(t *testing.T) {
	srv := newAdultEngineServer(t)
	root := t.TempDir()
	touch(t, filepath.Join(root, "ABC-123.mkv"))

	st, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	eng := &Engine{Store: st}

	// An adult root with adult scraping enabled and no TMDB matcher: new items
	// inherit is_adult=1 and are still scraped by the adult provider.
	if _, err := eng.Run(context.Background(), RunOptions{
		Root: root, Kind: "movies", Adult: true, AdultOptions: srv.options(),
	}); err != nil {
		t.Fatal(err)
	}
	items, _, err := st.ListItems(Query{Kind: KindMovie, Visibility: Visibility{IncludeAdult: true}})
	if err != nil || len(items) != 1 {
		t.Fatalf("items = %+v err=%v", items, err)
	}
	it := items[0]
	if !it.Adult || it.State != MatchAuto || it.Title != "Scraped Adult Title" || it.Year != 2021 {
		t.Fatalf("item = %+v", it)
	}
	if _, payload, err := st.AdultMeta(it.ID); err != nil || !strings.Contains(payload, "Scraped Adult Title") {
		t.Fatalf("adult_meta payload = %q err=%v", payload, err)
	}
}

func TestEngineAdultNoFallback(t *testing.T) {
	t.Run("fresh failure", func(t *testing.T) {
		srv := newAdultEngineServer(t)
		srv.fail.Store(true)
		root := t.TempDir()
		touch(t, filepath.Join(root, "ABC-123.mkv"))

		st, err := Open(filepath.Join(t.TempDir(), "index.db"))
		if err != nil {
			t.Fatal(err)
		}
		defer st.Close()
		eng := &Engine{Store: st}
		m := &recordingMatcher{fakeMatcher: fakeMatcher{
			movieHits: []SearchResult{{ID: 27205, Title: "Inception", ReleaseDate: "2010-07-15"}},
		}}
		if _, err := eng.Run(context.Background(), RunOptions{
			Root: root, Kind: "movies", Adult: true, Matcher: m, AdultOptions: srv.options(),
		}); err != nil {
			t.Fatal(err)
		}
		if got := m.calls(); got != 0 {
			t.Fatalf("regular matcher called %d times for an adult item, want 0", got)
		}
		items, _, err := st.ListItems(Query{Kind: KindMovie, Visibility: Visibility{IncludeAdult: true}})
		if err != nil || len(items) != 1 {
			t.Fatalf("items = %+v err=%v", items, err)
		}
		it := items[0]
		if !it.Adult || it.State != MatchFailed {
			t.Fatalf("item state = %s adult=%v, want failed/true", it.State, it.Adult)
		}
		if it.Title == "Inception" || it.TMDBID != 0 {
			t.Fatalf("failed adult item fell back to the regular matcher: %+v", it)
		}
		if _, payload, err := st.AdultMeta(it.ID); err != nil || payload != "" {
			t.Fatalf("failed adult item adult_meta = %q err=%v, want empty", payload, err)
		}
	})

	t.Run("previous value kept", func(t *testing.T) {
		good := newAdultEngineServer(t)
		root := t.TempDir()
		touch(t, filepath.Join(root, "ABC-123.mkv"))

		st, err := Open(filepath.Join(t.TempDir(), "index.db"))
		if err != nil {
			t.Fatal(err)
		}
		defer st.Close()
		eng := &Engine{Store: st}
		if _, err := eng.Run(context.Background(), RunOptions{
			Root: root, Kind: "movies", Adult: true, AdultOptions: good.options(),
		}); err != nil {
			t.Fatal(err)
		}
		items, _, err := st.ListItems(Query{Kind: KindMovie, Visibility: Visibility{IncludeAdult: true}})
		if err != nil || len(items) != 1 {
			t.Fatalf("items = %+v err=%v", items, err)
		}
		id := items[0].ID
		if items[0].Title != "Scraped Adult Title" || items[0].State != MatchAuto {
			t.Fatalf("setup item = %+v", items[0])
		}

		bad := newAdultEngineServer(t)
		bad.fail.Store(true)
		m := &recordingMatcher{fakeMatcher: fakeMatcher{
			movieHits: []SearchResult{{ID: 27205, Title: "Inception", ReleaseDate: "2010-07-15"}},
		}}
		if _, err := eng.Run(context.Background(), RunOptions{
			Root: root, Kind: "movies", Adult: true, Matcher: m, AdultOptions: bad.options(),
		}); err != nil {
			t.Fatal(err)
		}
		if got := m.calls(); got != 0 {
			t.Fatalf("regular matcher called %d times for an adult item, want 0", got)
		}
		after, err := st.GetItem(id)
		if err != nil {
			t.Fatal(err)
		}
		if after.State != MatchAuto || after.Title != "Scraped Adult Title" ||
			after.Overview != "Scraped outline" || after.Poster != "https://img.example/cover.jpg" ||
			after.Year != 2021 || after.Rating != 8.5 {
			t.Fatalf("previous adult metadata was not kept: %+v", after)
		}
		if _, payload, err := st.AdultMeta(id); err != nil || !strings.Contains(payload, "Scraped Adult Title") {
			t.Fatalf("stored adult_meta lost after failed rescrape: %q err=%v", payload, err)
		}
	})
}

// A provider that keeps failing (5xx) must not keep a scan busy for hours:
// after maxConsecutiveErrors adult service failures the remaining adult items
// are skipped, a warning is set, and ordinary items are still matched.
func TestEngineAdultCircuitBreaker(t *testing.T) {
	srv := newAdultEngineServer(t)
	srv.fail.Store(true)
	root := t.TempDir()
	for i := 0; i < 5; i++ {
		touch(t, filepath.Join(root, fmt.Sprintf("ABC-%03d.mkv", 100+i)))
	}
	touch(t, filepath.Join(root, "Normal.Film.{tmdb-11}.2020.mkv"))

	st, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	eng := &Engine{Store: st}
	// Index first without matching, then mark only the ABC files adult so the
	// ordinary item exercises the regular matcher.
	if _, err := eng.Run(context.Background(), RunOptions{Root: root, Kind: "movies"}); err != nil {
		t.Fatal(err)
	}
	indexed, _, err := st.ListItems(Query{Kind: KindMovie, Visibility: Visibility{IncludeAdult: true}})
	if err != nil {
		t.Fatal(err)
	}
	var adultIDs []int64
	for i := range indexed {
		if strings.HasPrefix(filepath.Base(indexed[i].Title), "ABC-") {
			adultIDs = append(adultIDs, indexed[i].ID)
		}
	}
	if len(adultIDs) != 5 {
		t.Fatalf("indexed adult ids = %v, want 5", adultIDs)
	}
	if err := st.SetAdult(adultIDs, true); err != nil {
		t.Fatal(err)
	}
	m := &recordingMatcher{fakeMatcher: fakeMatcher{
		movieHits: []SearchResult{{ID: 11, Title: "Inception", ReleaseDate: "2010-07-15"}},
	}}
	res, err := eng.Run(context.Background(), RunOptions{
		Root: root, Kind: "movies", Matcher: m, AdultOptions: srv.options(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if res == nil || !strings.Contains(res.Warning, "成人刮削连续请求失败") {
		t.Fatalf("warning = %q, want adult circuit-breaker notice", res.Warning)
	}
	if got := srv.requests.Load(); got != 2 {
		t.Fatalf("adult provider requests = %d, want 2 (stopped after threshold)", got)
	}
	if got := m.calls(); got == 0 {
		t.Fatal("ordinary item matching stopped when the adult provider failed")
	}
	items, _, err := st.ListItems(Query{Kind: KindMovie, Visibility: Visibility{IncludeAdult: true}})
	if err != nil || len(items) != 6 {
		t.Fatalf("items = %d err=%v, want 6", len(items), err)
	}
	var normal *Item
	adultStates := map[MatchState]int{}
	for i := range items {
		it := &items[i]
		if it.Adult {
			adultStates[it.State]++
			continue
		}
		normal = it
	}
	if normal == nil || normal.State != MatchAuto || normal.TMDBID != 11 || normal.Title != "Inception" {
		t.Fatalf("ordinary item = %+v, want matched Inception", normal)
	}
	// The first two adult items were tried and failed; the rest were left
	// untouched for a later manual scrape.
	if adultStates[MatchFailed] != 2 || adultStates[MatchUnmatched] != 3 {
		t.Fatalf("adult states = %v, want 2 failed and 3 unmatched", adultStates)
	}
}

// An empty search result is not a service failure: every adult item is still
// processed and no circuit-breaker warning is emitted.
func TestEngineAdultNoCandidatesDoesNotTripBreaker(t *testing.T) {
	srv := newAdultEngineServer(t)
	srv.empty.Store(true)
	root := t.TempDir()
	for i := 0; i < 4; i++ {
		touch(t, filepath.Join(root, fmt.Sprintf("ABC-%03d.mkv", 200+i)))
	}
	st, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	eng := &Engine{Store: st}
	res, err := eng.Run(context.Background(), RunOptions{
		Root: root, Kind: "movies", Adult: true, AdultOptions: srv.options(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Warning != "" {
		t.Fatalf("warning = %q, want none for empty candidate results", res.Warning)
	}
	if got := srv.requests.Load(); got != 4 {
		t.Fatalf("adult provider requests = %d, want 4 (empty results must not trip the breaker)", got)
	}
}

func TestEngineAdultDisabledSkips(t *testing.T) {
	root := t.TempDir()
	touch(t, filepath.Join(root, "ABC-123.mkv"))
	writeNFO(t, filepath.Join(root, "ABC-123.nfo"), `<movie><title>Local NFO Title</title></movie>`)

	st, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	eng := &Engine{Store: st}

	// Adult root, adult scraping off: only indexing + local NFO reuse.
	if _, err := eng.Run(context.Background(), RunOptions{Root: root, Kind: "movies", Adult: true}); err != nil {
		t.Fatal(err)
	}
	m := &recordingMatcher{fakeMatcher: fakeMatcher{
		movieHits: []SearchResult{{ID: 27205, Title: "Inception", ReleaseDate: "2010-07-15"}},
	}}
	if _, err := eng.Run(context.Background(), RunOptions{Root: root, Kind: "movies", Adult: true, Matcher: m}); err != nil {
		t.Fatal(err)
	}
	if got := m.calls(); got != 0 {
		t.Fatalf("regular matcher called %d times for an adult item with adult scraping off, want 0", got)
	}
	items, _, err := st.ListItems(Query{Kind: KindMovie, Visibility: Visibility{IncludeAdult: true}})
	if err != nil || len(items) != 1 {
		t.Fatalf("items = %+v err=%v", items, err)
	}
	it := items[0]
	if !it.Adult || it.State != MatchNFO || it.Title != "Local NFO Title" {
		t.Fatalf("adult item with local NFO = %+v, want nfo/adult/Local NFO Title", it)
	}

	// Explicitly disabled options never call the adult provider either.
	srv := newAdultEngineServer(t)
	disabled := srv.options()
	disabled.Enabled = false
	m2 := &recordingMatcher{fakeMatcher: fakeMatcher{
		movieHits: []SearchResult{{ID: 27205, Title: "Inception", ReleaseDate: "2010-07-15"}},
	}}
	if _, err := eng.Run(context.Background(), RunOptions{
		Root: root, Kind: "movies", Matcher: m2, AdultOptions: disabled, NoNFOReuse: true,
	}); err != nil {
		t.Fatal(err)
	}
	if got := srv.searches.Load(); got != 0 {
		t.Fatalf("disabled adult scraper was called %d times", got)
	}
	if got := m2.calls(); got != 0 {
		t.Fatalf("regular matcher called %d times with adult scraping disabled, want 0", got)
	}
	again, _, err := st.ListItems(Query{Kind: KindMovie, Visibility: Visibility{IncludeAdult: true}})
	if err != nil || len(again) != 1 || !again[0].Adult {
		t.Fatalf("item disappeared or lost adult flag when disabled: %+v err=%v", again, err)
	}
}

// An already TMDB-matched series that the user marks adult must not be sent to
// the regular Matcher (including Season enrichment) on a later scan.
func TestEngineAdultSeriesSkipsEpisodeEnrich(t *testing.T) {
	root := t.TempDir()
	touch(t, filepath.Join(root, "TV", "Show (2020)", "Season 1", "Show.S01E01.mkv"))

	st, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	eng := &Engine{Store: st}
	newMatcher := func() *recordingMatcher {
		return &recordingMatcher{fakeMatcher: fakeMatcher{
			tvHits:   []SearchResult{{ID: 999, Name: "Show", FirstAirDate: "2020-01-01"}},
			episodes: map[int][]EpisodeInfo{1: {{Number: 1, Name: "第一集"}}},
		}}
	}

	m1 := newMatcher()
	res, err := eng.Run(context.Background(), RunOptions{Root: root, Kind: "tv", Matcher: m1})
	if err != nil {
		t.Fatal(err)
	}
	if got := m1.seasonCalls(); got != 1 {
		t.Fatalf("setup: Season calls = %d, want 1", got)
	}
	var seriesID int64
	items, err := st.ItemsByLibrary(res.Library.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range items {
		if it.Kind == KindSeries {
			seriesID = it.ID
		}
	}
	if seriesID == 0 {
		t.Fatal("setup: no series item")
	}
	if err := st.SetAdult([]int64{seriesID}, true); err != nil {
		t.Fatal(err)
	}

	m2 := newMatcher()
	if _, err := eng.Run(context.Background(), RunOptions{Root: root, Kind: "tv", Matcher: m2}); err != nil {
		t.Fatal(err)
	}
	if got := m2.seasonCalls(); got != 0 {
		t.Fatalf("adult series triggered Matcher.Season %d times, want 0", got)
	}
	if got := m2.calls(); got != 0 {
		t.Fatalf("regular matcher called %d times for an adult series/episode, want 0", got)
	}
}

func TestApplyAdultDetailPreservesExistingOnEmpty(t *testing.T) {
	it := &Item{Title: "Old Title", Overview: "old plot", Poster: "old.jpg", Backdrop: "old-b.jpg", Year: 2020, Rating: 7.5}
	applyAdultDetail(it, &AdultDetail{})
	if it.Title != "Old Title" || it.Overview != "old plot" || it.Poster != "old.jpg" ||
		it.Backdrop != "old-b.jpg" || it.Year != 2020 || it.Rating != 7.5 {
		t.Fatalf("empty detail wiped existing fields: %+v", it)
	}
	applyAdultDetail(it, &AdultDetail{
		Title: "New Title", Outline: "new plot", Cover: "new.jpg", Fanart: "new-b.jpg",
		ReleaseDate: "2021-05-01", Rating: 8.5,
	})
	if it.Title != "New Title" || it.Overview != "new plot" || it.Poster != "new.jpg" ||
		it.Backdrop != "new-b.jpg" || it.Year != 2021 || it.Rating != 8.5 {
		t.Fatalf("non-empty detail not applied: %+v", it)
	}
}
