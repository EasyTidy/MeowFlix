package scrape

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// TestMetatubeUsesConfiguredProxy sends the request to a non-resolvable host;
// it can only succeed when the configured HTTP proxy answers it.
func TestMetatubeUsesConfiguredProxy(t *testing.T) {
	var proxied atomic.Int32
	var host atomic.Value
	proxySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		proxied.Add(1)
		host.Store(r.Host)
		if !strings.HasSuffix(r.URL.Path, "/v1/movies/search") {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, `{"data":[]}`)
	}))
	defer proxySrv.Close()

	sc, err := NewAdultScraper(AdultOptions{
		Provider: "metatube",
		APIBase:  "http://adult.example.invalid",
		Timeout:  2 * time.Second,
		Proxy:    ProxyConfig{Mode: ProxyModeHTTP, URL: proxySrv.URL},
	})
	if err != nil {
		t.Fatal(err)
	}
	cands, err := sc.Search(context.Background(), AdultQuery{Number: "ABC-123"})
	if err != nil {
		t.Fatalf("search through configured proxy: %v", err)
	}
	if len(cands) != 0 {
		t.Fatalf("candidates = %+v, want none", cands)
	}
	if proxied.Load() == 0 {
		t.Fatal("adult metatube request did not go through the configured HTTP proxy")
	}
	if got, _ := host.Load().(string); got != "adult.example.invalid" {
		t.Fatalf("proxy saw host %q, want adult.example.invalid", got)
	}
}

func TestTMDBAdultProviderUsesConfiguredProxy(t *testing.T) {
	var proxied atomic.Int32
	proxySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		proxied.Add(1)
		if !strings.HasSuffix(r.URL.Path, "/search/movie") {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, `{"results":[{"id":42,"title":"Proxied Adult Title"}]}`)
	}))
	defer proxySrv.Close()

	sc, err := NewAdultScraper(AdultOptions{
		Provider: "tmdb",
		APIKey:   "test-key",
		APIBase:  "http://tmdb.example.invalid",
		Timeout:  2 * time.Second,
		Proxy:    ProxyConfig{Mode: ProxyModeHTTP, URL: proxySrv.URL},
	})
	if err != nil {
		t.Fatal(err)
	}
	cands, err := sc.Search(context.Background(), AdultQuery{Number: "ABC-123"})
	if err != nil {
		t.Fatalf("tmdb adult search through configured proxy: %v", err)
	}
	if len(cands) != 1 || cands[0].ID != "42" {
		t.Fatalf("candidates = %+v, want id 42 from proxy", cands)
	}
	if proxied.Load() == 0 {
		t.Fatal("tmdb adult request did not go through the configured HTTP proxy")
	}
}

func TestAdultProxyNoneDisablesEnvironmentProxy(t *testing.T) {
	o := AdultOptions{
		Provider: "metatube",
		APIBase:  "http://adult.example.invalid",
		Timeout:  time.Second,
		Proxy:    ProxyConfig{Mode: ProxyModeNone},
	}
	hc, _, err := adultClientAndTimeout(o)
	if err != nil {
		t.Fatal(err)
	}
	tr, ok := hc.Transport.(*http.Transport)
	if !ok {
		t.Fatalf("transport = %T, want *http.Transport", hc.Transport)
	}
	if tr.Proxy == nil {
		t.Fatal("mode none transport has no proxy callback; expected it to return nil")
	}
	req, _ := http.NewRequest(http.MethodGet, "http://adult.example.invalid/v1/movies/search", nil)
	u, err := tr.Proxy(req)
	if err != nil || u != nil {
		t.Fatalf("mode none proxy = %v, %v; want direct (environment ignored)", u, err)
	}

	// The TMDB adult provider builds its own client and must disable the
	// environment proxy as well.
	sc, err := NewAdultScraper(AdultOptions{
		Provider: "tmdb",
		APIKey:   "test-key",
		APIBase:  "http://tmdb.example.invalid",
		Timeout:  time.Second,
		Proxy:    ProxyConfig{Mode: ProxyModeNone},
	})
	if err != nil {
		t.Fatal(err)
	}
	ts := sc.(*tmdbAdultScraper)
	tr2, ok := ts.tmdb.hc.Transport.(*http.Transport)
	if !ok {
		t.Fatalf("tmdb adult transport = %T, want *http.Transport", ts.tmdb.hc.Transport)
	}
	if tr2.Proxy == nil {
		t.Fatal("tmdb adult mode none transport has no proxy callback")
	}
	if u, err := tr2.Proxy(req); err != nil || u != nil {
		t.Fatalf("tmdb adult mode none proxy = %v, %v; want direct", u, err)
	}
}
