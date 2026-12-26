package scrape

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/EasyTidy/MeowFlix/pkg/tmdbproxy"
)

func TestTMDBProxyResolvePrecedence(t *testing.T) {
	old := tmdbproxy.DefaultURL
	tmdbproxy.DefaultURL = "https://tmdb.proxy.example/3"
	t.Cleanup(func() { tmdbproxy.DefaultURL = old })

	if !tmdbproxy.Enabled() || !tmdbproxy.Available("", "https://api.themoviedb.org/3") {
		t.Fatal("built-in proxy should make TMDB available without a key")
	}
	if base, use := tmdbproxy.Resolve("", "https://api.themoviedb.org/3"); !use || base != tmdbproxy.DefaultURL {
		t.Fatalf("default base resolve = %q use=%v", base, use)
	}
	if base, use := tmdbproxy.Resolve("", ""); !use || base != tmdbproxy.DefaultURL {
		t.Fatalf("empty base resolve = %q use=%v", base, use)
	}
	if base, use := tmdbproxy.Resolve("my-key", "https://api.themoviedb.org/3"); use || base != "https://api.themoviedb.org/3" {
		t.Fatalf("own key must use direct TMDB: %q use=%v", base, use)
	}
	if base, use := tmdbproxy.Resolve("my-key", "https://mirror.example/3"); use || base != "https://mirror.example/3" {
		t.Fatalf("own mirror must win: %q use=%v", base, use)
	}
	if base, use := tmdbproxy.Resolve("", "https://mirror.example/3"); use || base != "https://mirror.example/3" {
		t.Fatalf("explicit custom mirror must not be replaced: %q use=%v", base, use)
	}
}

func TestTMDBProxyClientAuthRetryAndWhitelist(t *testing.T) {
	var tokenCalls, apiCalls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/challenge":
			_ = json.NewEncoder(w).Encode(map[string]any{"challenge": "challenge-1", "difficulty": 4})
		case "/v1/token":
			var req struct {
				Challenge string `json:"challenge"`
				Nonce     string `json:"nonce"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Challenge != "challenge-1" {
				http.Error(w, "bad token request", http.StatusBadRequest)
				return
			}
			n := tokenCalls.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"token":      fmt.Sprintf("tok%d", n),
				"expires_at": time.Now().Add(time.Minute).Unix(),
			})
		case "/3/search/movie":
			apiCalls.Add(1)
			if r.Header.Get("Authorization") != "Bearer tok2" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			if r.Header.Get("X-MeowFlix-Client") != "1" || r.Header.Get("User-Agent") != "MeowFlix-scraper" {
				t.Errorf("missing proxy client headers: %v", r.Header)
			}
			if r.URL.Query().Get("api_key") != "" {
				t.Errorf("proxy request must not carry api_key: %s", r.URL.RawQuery)
			}
			_, _ = io.WriteString(w, `{"results":[{"id":1,"title":"Dune"}]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	client, err := NewTMDB(TMDBOptions{
		UseProxy: true,
		APIBase:  server.URL + "/3",
		Language: "zh-CN",
		Delay:    time.Millisecond,
		Client:   server.Client(),
	})
	if err != nil {
		t.Fatal(err)
	}
	hits, err := client.SearchMovie(context.Background(), "Dune", 2021)
	if err != nil {
		t.Fatalf("SearchMovie: %v", err)
	}
	if len(hits) != 1 || hits[0].Title != "Dune" {
		t.Fatalf("hits = %+v", hits)
	}
	if tokenCalls.Load() != 2 || apiCalls.Load() != 2 {
		t.Fatalf("tokenCalls=%d apiCalls=%d, want 2 and 2 (401 refresh)", tokenCalls.Load(), apiCalls.Load())
	}
}

func TestNewTMDBUseProxyRequiresBase(t *testing.T) {
	old := tmdbproxy.DefaultURL
	tmdbproxy.DefaultURL = ""
	t.Cleanup(func() { tmdbproxy.DefaultURL = old })
	if _, err := NewTMDB(TMDBOptions{UseProxy: true}); err == nil || !strings.Contains(err.Error(), "proxy") {
		t.Fatalf("expected missing proxy error, got %v", err)
	}
	// Keep the sha256 import used by future proof-of-work assertions.
	_ = sha256.Sum256(nil)
}
