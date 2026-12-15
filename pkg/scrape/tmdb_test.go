package scrape

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestTMDBClientV3(t *testing.T) {
	var gotPath, gotQuery, gotKey, gotLang string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotQuery = r.URL.Path, r.URL.RawQuery
		q := r.URL.Query()
		gotKey, gotLang = q.Get("api_key"), q.Get("language")
		switch r.URL.Path {
		case "/search/movie":
			w.Write([]byte(`{"results":[{"id":27205,"title":"Inception","release_date":"2010-07-15","poster_path":"/p.jpg","vote_average":8.4}]}`))
		case "/movie/27205":
			w.Write([]byte(`{"id":27205,"title":"Inception","overview":"Heist","runtime":148}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c, err := NewTMDB(TMDBOptions{APIKey: "k3", APIBase: srv.URL, Language: "zh-CN", Delay: time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	hits, err := c.SearchMovie(context.Background(), "Inception", 2010)
	if err != nil || len(hits) != 1 || hits[0].ID != 27205 {
		t.Fatalf("search: %+v %v", hits, err)
	}
	if gotPath != "/search/movie" || gotKey != "k3" || gotLang != "zh-CN" {
		t.Fatalf("request: path=%s key=%s lang=%s (%s)", gotPath, gotKey, gotLang, gotQuery)
	}
	d, err := c.Movie(context.Background(), 27205)
	if err != nil || d.Runtime != 148 {
		t.Fatalf("movie: %+v %v", d, err)
	}
	if got := c.ImageURL("/p.jpg", "w342"); got != DefaultTMDBImages+"/w342/p.jpg" {
		t.Fatalf("image url = %s", got)
	}
}

func TestSearchRetriesWithoutYear(t *testing.T) {
	var calls []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		calls = append(calls, q.Get("year")+"|"+q.Get("first_air_date_year"))
		if q.Get("first_air_date_year") != "" {
			w.Write([]byte(`{"results":[]}`))
			return
		}
		w.Write([]byte(`{"results":[{"id":1,"name":"The Rings of Power","first_air_date":"2022-09-01"}]}`))
	}))
	defer srv.Close()
	c, _ := NewTMDB(TMDBOptions{APIKey: "k", APIBase: srv.URL, Delay: time.Millisecond})
	hits, err := c.SearchTV(context.Background(), "The Rings of Power", 2024)
	if err != nil || len(hits) != 1 || hits[0].ID != 1 {
		t.Fatalf("hits=%v err=%v", hits, err)
	}
	if len(calls) != 2 || calls[0] != "|2024" || calls[1] != "|" {
		t.Fatalf("calls = %v", calls)
	}
}

// TestSearchMovieYearAndEnglish: movies filter with primary_release_year
// (the "year" parameter was ignored by the configured mirror), and the
// English fallback searches with language=en-US.
func TestSearchMovieYearAndEnglish(t *testing.T) {
	var lang, primary, year string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		lang, primary, year = q.Get("language"), q.Get("primary_release_year"), q.Get("year")
		w.Write([]byte(`{"results":[{"id":1,"title":"x","release_date":"2019-01-01"}]}`))
	}))
	defer srv.Close()
	c, _ := NewTMDB(TMDBOptions{APIKey: "k", APIBase: srv.URL, Language: "zh-CN", Delay: time.Millisecond})
	if _, err := c.SearchMovie(context.Background(), "The Captain", 2019); err != nil {
		t.Fatal(err)
	}
	if primary != "2019" || year != "" || lang != "zh-CN" {
		t.Fatalf("movie search: primary=%q year=%q lang=%q", primary, year, lang)
	}
	if _, err := c.SearchMovieEnglish(context.Background(), "The Captain", 2019); err != nil {
		t.Fatal(err)
	}
	if lang != "en-US" {
		t.Fatalf("English search language = %q", lang)
	}
}

func TestTMDBClientV4Token(t *testing.T) {
	var auth, key string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth, key = r.Header.Get("Authorization"), r.URL.Query().Get("api_key")
		w.Write([]byte(`{"results":[]}`))
	}))
	defer srv.Close()
	c, _ := NewTMDB(TMDBOptions{APIKey: "eyJhbGciOiJIUzI1NiJ9.x.y", APIBase: srv.URL, Delay: time.Millisecond})
	if _, err := c.SearchTV(context.Background(), "x", 0); err != nil {
		t.Fatal(err)
	}
	if auth != "Bearer eyJhbGciOiJIUzI1NiJ9.x.y" || key != "" {
		t.Fatalf("v4 auth=%q api_key=%q", auth, key)
	}
}

func TestTMDBNeedsKey(t *testing.T) {
	if _, err := NewTMDB(TMDBOptions{}); err == nil {
		t.Fatal("missing key must be an error")
	}
}

func TestPickLogo(t *testing.T) {
	logos := []Image{
		{FilePath: "/en.png", ISO6391: "en", VoteAverage: 5},
		{FilePath: "/zh.png", ISO6391: "zh", VoteAverage: 2},
		{FilePath: "/none.png", VoteAverage: 9},
	}
	if got := pickLogo(logos, "zh-CN"); got != "/zh.png" {
		t.Fatalf("zh pick = %q", got)
	}
	if got := pickLogo(logos, "fr-FR"); got != "/en.png" {
		t.Fatalf("fallback pick = %q", got)
	}
	if got := pickLogo(nil, "zh-CN"); got != "" {
		t.Fatalf("empty pick = %q", got)
	}
}

func TestTMDBCertificationUS(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/movie/1":
			if !strings.Contains(r.URL.Query().Get("append_to_response"), "release_dates") {
				t.Errorf("movie detail did not request release_dates: %s", r.URL.RawQuery)
			}
			w.Write([]byte(`{"id":1,"title":"X","release_dates":{"results":[
				{"iso_3166_1":"GB","release_dates":[{"certification":"15"}]},
				{"iso_3166_1":"US","release_dates":[
					{"certification":""},
					{"certification":"PG-13"}
				]}
			]}}`))
		case "/tv/2":
			if !strings.Contains(r.URL.Query().Get("append_to_response"), "content_ratings") {
				t.Errorf("tv detail did not request content_ratings: %s", r.URL.RawQuery)
			}
			w.Write([]byte(`{"id":2,"name":"Y","content_ratings":{"results":[
				{"iso_3166_1":"US","rating":"TV-14"},
				{"iso_3166_1":"GB","rating":"15"}
			]}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c, err := NewTMDB(TMDBOptions{APIKey: "k", APIBase: srv.URL, Delay: time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	m, err := c.Movie(context.Background(), 1)
	if err != nil || m.Certification != "PG-13" {
		t.Fatalf("movie certification = %q err=%v", m.Certification, err)
	}
	tv, err := c.TV(context.Background(), 2)
	if err != nil || tv.Certification != "TV-14" {
		t.Fatalf("tv certification = %q err=%v", tv.Certification, err)
	}
}

func TestTMDBExternalIMDB(t *testing.T) {
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		switch r.URL.Path {
		case "/movie/27205/external_ids":
			w.Write([]byte(`{"id":27205,"imdb_id":"tt1375666"}`))
		case "/tv/1396/external_ids":
			w.Write([]byte(`{"id":1396,"imdb_id":"tt0903747"}`))
		case "/tv/9/external_ids":
			w.Write([]byte(`{"id":9,"imdb_id":null}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c, err := NewTMDB(TMDBOptions{APIKey: "k", APIBase: srv.URL, Delay: time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := c.ExternalIMDB(context.Background(), "movie", 27205); err != nil || got != "tt1375666" {
		t.Fatalf("movie imdb = %q %v", got, err)
	}
	if got, err := c.ExternalIMDB(context.Background(), "tv", 1396); err != nil || got != "tt0903747" {
		t.Fatalf("tv imdb = %q %v", got, err)
	}
	if got, err := c.ExternalIMDB(context.Background(), "tv", 9); err != nil || got != "" {
		t.Fatalf("missing imdb = %q %v", got, err)
	}
	if len(paths) != 3 || paths[0] != "/movie/27205/external_ids" || paths[1] != "/tv/1396/external_ids" {
		t.Fatalf("paths = %v", paths)
	}
}
