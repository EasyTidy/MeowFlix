package scrape

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestMetatubeClientSearchDetail(t *testing.T) {
	var searchCalls, detailCalls atomic.Int32
	var mu sync.Mutex
	var lastAuth, lastLang string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		lastAuth = r.Header.Get("Authorization")
		lastLang = r.Header.Get("Accept-Language")
		mu.Unlock()
		switch r.URL.Path {
		case "/v1/movies/search":
			searchCalls.Add(1)
			if got := r.URL.Query().Get("q"); got != "ABC-123" {
				t.Errorf("search q = %q, want ABC-123", got)
			}
			fmt.Fprint(w, `{"data":[
				{"provider":"PROV1","id":"abc123","number":"ABC-123","title":"Example Release One","release_date":"2021-05-01"},
				{"provider":"PROV2","id":"zzz9","number":"ABC-123","title":"Other Site Result"}
			]}`)
		case "/v1/movies/PROV1/abc123":
			detailCalls.Add(1)
			if got := r.URL.Query().Get("lazy"); got != "false" {
				t.Errorf("detail lazy = %q, want false", got)
			}
			fmt.Fprint(w, `{
				"provider":"PROV1","id":"abc123","number":"ABC-123",
				"title":"Example Release One","original_title":"Original Title",
				"outline":"Plot summary","actors":["Actor One","Actor Two"],
				"tags":["Tag A","Tag B"],"director":"Director One",
				"studio":"Studio One","label":"Label One","publisher":"Publisher One",
				"series":"Series One","release_date":"2021-05-01",
				"runtime":"120","rating":8.5,
				"cover":"https://img.example.com/cover.jpg",
				"backdrop":"https://img.example.com/fanart.jpg",
				"trailer":"https://example.com/trailer.mp4",
				"source_url":"https://source.example/item/abc123"
			}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	sc, err := NewAdultScraper(AdultOptions{
		Provider:   "metatube",
		APIBase:    srv.URL,
		APIKey:     "tok-secret",
		Providers:  []string{"prov1"}, // case-insensitive filter
		Language:   "zh-CN",
		Timeout:    2 * time.Second,
		HTTPClient: srv.Client(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if sc.Name() != "metatube" {
		t.Fatalf("name = %q", sc.Name())
	}

	cands, err := sc.Search(context.Background(), AdultQuery{Number: "ABC-123"})
	if err != nil {
		t.Fatal(err)
	}
	if len(cands) != 1 {
		t.Fatalf("candidates = %+v, want only PROV1 after providers filter", cands)
	}
	c := cands[0]
	if c.Provider != "PROV1" || c.ID != "PROV1#abc123" || c.Title != "Example Release One" || c.Number != "ABC-123" {
		t.Fatalf("candidate = %+v", c)
	}
	mu.Lock()
	gotAuth, gotLang := lastAuth, lastLang
	mu.Unlock()
	if gotAuth != "Bearer tok-secret" {
		t.Fatalf("Authorization = %q", gotAuth)
	}
	if gotLang != "zh-CN" {
		t.Fatalf("Accept-Language = %q", gotLang)
	}

	d, err := sc.Detail(context.Background(), c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if d.Num != "ABC-123" || d.Title != "Example Release One" || d.OriginalTitle != "Original Title" ||
		d.Outline != "Plot summary" || d.Director != "Director One" || d.Studio != "Studio One" ||
		d.Label != "Label One" || d.Publisher != "Publisher One" || d.Series != "Series One" ||
		d.ReleaseDate != "2021-05-01" || d.Runtime != 120 || d.Rating != 8.5 ||
		d.Cover != "https://img.example.com/cover.jpg" || d.Fanart != "https://img.example.com/fanart.jpg" ||
		d.Trailer != "https://example.com/trailer.mp4" || d.Provider != "PROV1" ||
		d.SourceURL != "https://source.example/item/abc123" {
		t.Fatalf("detail = %+v", d)
	}
	if len(d.Actors) != 2 || d.Actors[0] != "Actor One" || d.Actors[1] != "Actor Two" {
		t.Fatalf("actors = %v", d.Actors)
	}
	if len(d.Tags) != 2 || d.Tags[0] != "Tag A" || d.Tags[1] != "Tag B" {
		t.Fatalf("tags = %v", d.Tags)
	}
	if d.UniqueIDs["num"] != "ABC-123" || d.UniqueIDs["PROV1#abc123"] != "abc123" {
		t.Fatalf("uniqueids = %v", d.UniqueIDs)
	}

	// Detail is cached for a short TTL: a second call must not hit the server.
	d2, err := sc.Detail(context.Background(), "PROV1#abc123")
	if err != nil {
		t.Fatal(err)
	}
	if d2.Title != d.Title {
		t.Fatalf("cached detail = %+v", d2)
	}
	if got := detailCalls.Load(); got != 1 {
		t.Fatalf("detail requests = %d, want 1 (cached)", got)
	}

	// Without a providers filter all candidates are returned.
	all, err := NewAdultScraper(AdultOptions{
		Provider: "metatube", APIBase: srv.URL, HTTPClient: srv.Client(), Timeout: 2 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	cands, err = all.Search(context.Background(), AdultQuery{Number: "ABC-123"})
	if err != nil || len(cands) != 2 {
		t.Fatalf("unfiltered candidates = %+v err=%v", cands, err)
	}
	if got := searchCalls.Load(); got != 2 {
		t.Fatalf("search requests = %d, want 2", got)
	}
}

func TestMetatubeLooseFieldFallbacks(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/movies/search":
			// Top-level array and nested actor objects are tolerated.
			fmt.Fprint(w, `[{"provider":"PROV1","id":"x1","num":"XYZ-999","title":"Loose","actresses":[{"name":"Actor One"}]}]`)
		case "/v1/movies/PROV1/x1":
			fmt.Fprint(w, `{"data":{"num":"XYZ-999","title":"Loose","plot":"Plot from fallback",
				"makers":"Maker","actresses":[{"name":"Actor One"},{"title":"Actor Two"}],
				"genres":["Drama"],"duration":"95 min","score":"6.5",
				"cover_url":"https://img.example.com/c.jpg","fanart_url":"https://img.example.com/f.jpg"}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	sc, err := NewAdultScraper(AdultOptions{Provider: "metatube", APIBase: srv.URL, HTTPClient: srv.Client(), Timeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	cands, err := sc.Search(context.Background(), AdultQuery{Title: "Loose"})
	if err != nil || len(cands) != 1 || cands[0].Number != "XYZ-999" {
		t.Fatalf("candidates = %+v err=%v", cands, err)
	}
	d, err := sc.Detail(context.Background(), cands[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if d.Num != "XYZ-999" || d.Outline != "Plot from fallback" || d.Studio != "Maker" ||
		d.Runtime != 95 || d.Rating != 6.5 || d.Cover != "https://img.example.com/c.jpg" ||
		d.Fanart != "https://img.example.com/f.jpg" {
		t.Fatalf("detail = %+v", d)
	}
	if len(d.Actors) != 2 || d.Actors[1] != "Actor Two" {
		t.Fatalf("actors = %v", d.Actors)
	}
	if len(d.Tags) != 1 || d.Tags[0] != "Drama" {
		t.Fatalf("tags = %v", d.Tags)
	}
}

func TestMetatubeTokenNotLeaked(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "denied for "+r.Header.Get("Authorization"), http.StatusUnauthorized)
	}))
	defer srv.Close()
	sc, err := NewAdultScraper(AdultOptions{
		Provider: "metatube", APIBase: srv.URL, APIKey: "secret-token",
		Timeout: time.Second, HTTPClient: srv.Client(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sc.Search(context.Background(), AdultQuery{Number: "ABC-123"}); err == nil {
		t.Fatal("non-200 search must fail")
	} else if strings.Contains(err.Error(), "secret-token") {
		t.Fatalf("search error leaked token: %v", err)
	}
	if _, err := sc.Detail(context.Background(), "PROV1#abc123"); err == nil {
		t.Fatal("non-200 detail must fail")
	} else if strings.Contains(err.Error(), "secret-token") {
		t.Fatalf("detail error leaked token: %v", err)
	}
}

func TestMetatubeTimeout(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}))
	defer func() {
		close(release)
		srv.Close()
	}()
	sc, err := NewAdultScraper(AdultOptions{
		Provider: "metatube", APIBase: srv.URL, APIKey: "secret-token",
		Timeout: 40 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	_, err = sc.Search(context.Background(), AdultQuery{Number: "ABC-123"})
	if err == nil {
		t.Fatal("timeout must return an error")
	}
	if strings.Contains(err.Error(), "secret-token") {
		t.Fatalf("timeout error leaked token: %v", err)
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Fatalf("timeout took too long: %v", d)
	}
}
