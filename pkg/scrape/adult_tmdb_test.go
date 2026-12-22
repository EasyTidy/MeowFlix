package scrape

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestTMDBAdultProviderUsesIncludeAdult(t *testing.T) {
	var mu sync.Mutex
	var searchAdult, searchQuery, regularAdult string
	var detailCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		switch r.URL.Path {
		case "/search/movie":
			if q.Get("query") == "Regular Query" {
				mu.Lock()
				regularAdult = q.Get("include_adult")
				mu.Unlock()
				fmt.Fprint(w, `{"results":[]}`)
				return
			}
			mu.Lock()
			searchAdult = q.Get("include_adult")
			searchQuery = q.Get("query")
			mu.Unlock()
			fmt.Fprint(w, `{"results":[{
				"id":42,"title":"Example Adult Title","original_title":"Original Adult Title",
				"release_date":"2020-01-02","poster_path":"/p.jpg","backdrop_path":"/b.jpg",
				"overview":"Short overview","vote_average":7.25
			}]}`)
		case "/movie/42":
			detailCalls.Add(1)
			fmt.Fprint(w, `{
				"id":42,"title":"Example Adult Title","original_title":"Original Adult Title",
				"overview":"Full overview","runtime":105,"vote_average":7.25,
				"release_date":"2020-01-02","poster_path":"/p.jpg","backdrop_path":"/b.jpg",
				"genres":[{"name":"Drama"},{"name":"Romance"}],
				"credits":{
					"cast":[{"name":"Actor One"},{"name":"Actor Two"}],
					"crew":[{"job":"Director","name":"Director One"},{"job":"Writer","name":"Writer One"}]
				}
			}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	sc, err := NewAdultScraper(AdultOptions{
		Provider:   "tmdb",
		APIKey:     "tmdb-key",
		APIBase:    srv.URL,
		ImageBase:  "https://img.example.com/t/p",
		Language:   "zh-CN",
		Timeout:    2 * time.Second,
		HTTPClient: srv.Client(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if sc.Name() != "tmdb" {
		t.Fatalf("name = %q", sc.Name())
	}

	// Even with an injected HTTPClient the TMDB client keeps its polite pacing:
	// the second request (Detail after Search) waits ~100ms.
	start := time.Now()
	cands, err := sc.Search(context.Background(), AdultQuery{Number: "ABC-123"})
	if err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	gotAdult, gotQuery := searchAdult, searchQuery
	mu.Unlock()
	if gotAdult != "true" || gotQuery != "ABC-123" {
		t.Fatalf("search include_adult=%q query=%q", gotAdult, gotQuery)
	}
	if len(cands) != 1 {
		t.Fatalf("candidates = %+v", cands)
	}
	c := cands[0]
	if c.Provider != "tmdb" || c.ID != "42" || c.Title != "Example Adult Title" || c.Number != "" {
		t.Fatalf("candidate = %+v", c)
	}

	d, err := sc.Detail(context.Background(), c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if elapsed := time.Since(start); elapsed < 80*time.Millisecond {
		t.Fatalf("TMDB pacing was skipped for an injected HTTPClient: Search+Detail took %v, want >= 80ms", elapsed)
	}
	if d.Title != "Example Adult Title" || d.OriginalTitle != "Original Adult Title" ||
		d.Outline != "Full overview" || d.ReleaseDate != "2020-01-02" ||
		d.Runtime != 105 || d.Rating != 7.25 || d.Provider != "tmdb" {
		t.Fatalf("detail = %+v", d)
	}
	if d.Cover != "https://img.example.com/t/p/original/p.jpg" ||
		d.Fanart != "https://img.example.com/t/p/original/b.jpg" {
		t.Fatalf("images cover=%q fanart=%q", d.Cover, d.Fanart)
	}
	if len(d.Actors) != 2 || d.Actors[0] != "Actor One" || d.Actors[1] != "Actor Two" {
		t.Fatalf("actors = %v", d.Actors)
	}
	if len(d.Tags) != 2 || d.Tags[0] != "Drama" || d.Tags[1] != "Romance" {
		t.Fatalf("tags = %v", d.Tags)
	}
	if d.Director != "Director One" {
		t.Fatalf("director = %q", d.Director)
	}
	if d.UniqueIDs["tmdb#42"] != "42" {
		t.Fatalf("uniqueids = %v", d.UniqueIDs)
	}

	// Detail is cached for a short TTL.
	if _, err := sc.Detail(context.Background(), "tmdb#42"); err != nil {
		t.Fatal(err)
	}
	if got := detailCalls.Load(); got != 1 {
		t.Fatalf("detail requests = %d, want 1 (cached)", got)
	}

	// Ordinary TMDB searches must still exclude adult titles.
	plain, err := NewTMDB(TMDBOptions{APIKey: "tmdb-key", APIBase: srv.URL, Client: srv.Client(), Delay: time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := plain.SearchMovie(context.Background(), "Regular Query", 0); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	gotRegular := regularAdult
	mu.Unlock()
	if gotRegular != "false" {
		t.Fatalf("regular SearchMovie include_adult = %q, want false", gotRegular)
	}
}

func TestTMDBAdultSearchMovieIncludeAdultFlag(t *testing.T) {
	gotAdult := make(chan string, 2)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAdult <- r.URL.Query().Get("include_adult")
		fmt.Fprint(w, `{"results":[]}`)
	}))
	defer srv.Close()
	c, err := NewTMDB(TMDBOptions{APIKey: "k", APIBase: srv.URL, Client: srv.Client(), Delay: time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.SearchMovieAdult(context.Background(), "x", 0, false); err != nil {
		t.Fatal(err)
	}
	if adult := <-gotAdult; adult != "false" {
		t.Fatalf("SearchMovieAdult(false) include_adult = %q", adult)
	}
	if _, err := c.SearchMovieAdult(context.Background(), "x", 0, true); err != nil {
		t.Fatal(err)
	}
	if adult := <-gotAdult; adult != "true" {
		t.Fatalf("SearchMovieAdult(true) include_adult = %q", adult)
	}
}

func TestTMDBAdultTimeoutWithInjectedClient(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer srv.Close()
	sc, err := NewAdultScraper(AdultOptions{
		Provider: "tmdb", APIKey: "tmdb-key", APIBase: srv.URL,
		Timeout: 40 * time.Millisecond, HTTPClient: srv.Client(),
	})
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	_, err = sc.Search(context.Background(), AdultQuery{Number: "ABC-123"})
	if err == nil {
		t.Fatal("timeout must return an error")
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("error = %v, want context deadline exceeded", err)
	}
	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Fatalf("timeout took too long: %v", elapsed)
	}
}
