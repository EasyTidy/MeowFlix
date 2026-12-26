package daemon

import (
	"testing"

	"github.com/EasyTidy/MeowFlix/internal/config"
	"github.com/EasyTidy/MeowFlix/pkg/tmdbproxy"
)

func TestDaemonTMDBProxyFallbackAndUserOverride(t *testing.T) {
	old := tmdbproxy.DefaultURL
	tmdbproxy.DefaultURL = "https://tmdb.proxy.example/3"
	t.Cleanup(func() { tmdbproxy.DefaultURL = old })

	// No key + default public API base -> built-in proxy.
	c := config.ScrapeConfig{TMDB: config.TMDBConfig{APIBase: config.DefaultTMDBAPI, Language: "zh-CN"}}
	if !tmdbAvailable(c) {
		t.Fatal("built-in proxy should make TMDB available without a key")
	}
	opts, ok := tmdbOptions(c)
	if !ok || !opts.UseProxy || opts.APIBase != tmdbproxy.DefaultURL {
		t.Fatalf("proxy options = %+v ok=%v", opts, ok)
	}

	// User's own key and mirror must bypass the built-in proxy.
	c.TMDB.APIKey = "own-key"
	c.TMDB.APIBase = "https://mirror.example/3"
	opts, ok = tmdbOptions(c)
	if !ok || opts.UseProxy || opts.APIBase != "https://mirror.example/3" || opts.APIKey != "own-key" {
		t.Fatalf("user options = %+v ok=%v", opts, ok)
	}
}
