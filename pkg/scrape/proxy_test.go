package scrape

import (
	"net/http"
	"net/url"
	"testing"
)

func TestProxyManualModes(t *testing.T) {
	req, _ := http.NewRequest(http.MethodGet, "https://api.themoviedb.org/3/search/movie", nil)

	fn, err := NewProxyFunc(ProxyConfig{Mode: ProxyModeHTTP, URL: "127.0.0.1:7890"})
	if err != nil {
		t.Fatal(err)
	}
	u, err := fn(req)
	if err != nil || u == nil || u.String() != "http://127.0.0.1:7890" {
		t.Fatalf("http host:port proxy = %v, %v", u, err)
	}

	fn, err = NewProxyFunc(ProxyConfig{Mode: ProxyModeSOCKS5, URL: "127.0.0.1:1080"})
	if err != nil {
		t.Fatal(err)
	}
	if u, _ = fn(req); u == nil || u.String() != "socks5://127.0.0.1:1080" {
		t.Fatalf("socks5 proxy = %v", u)
	}

	if _, err := NewProxyFunc(ProxyConfig{Mode: ProxyModeHTTP, URL: "socks5://127.0.0.1:1080"}); err == nil {
		t.Fatal("http mode must reject socks5 scheme")
	}
	if _, err := NewProxyFunc(ProxyConfig{Mode: ProxyModeHTTP, URL: ""}); err == nil {
		t.Fatal("manual mode without URL must fail")
	}
	if _, err := NewProxyFunc(ProxyConfig{Mode: "bogus"}); err == nil {
		t.Fatal("unknown mode must fail")
	}
}

func TestProxyNoneIgnoresEnvironment(t *testing.T) {
	t.Setenv("HTTP_PROXY", "http://127.0.0.1:9")
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:9")
	fn, err := NewProxyFunc(ProxyConfig{Mode: ProxyModeNone})
	if err != nil {
		t.Fatal(err)
	}
	req, _ := http.NewRequest(http.MethodGet, "https://api.themoviedb.org/3", nil)
	if u, err := fn(req); err != nil || u != nil {
		t.Fatalf("none mode proxy = %v, %v; want direct", u, err)
	}
}

func TestParseWindowsProxyServer(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"127.0.0.1:7890", "http://127.0.0.1:7890"},
		{"http=127.0.0.1:7890;https=127.0.0.1:7891;socks=127.0.0.1:7892", "http://127.0.0.1:7891"},
		{"socks=127.0.0.1:7892", "socks5://127.0.0.1:7892"},
		{"", ""},
	}
	for _, c := range cases {
		got := parseWindowsProxyServer(c.in)
		if c.want == "" {
			if got != nil {
				t.Errorf("%q: got %v, want nil", c.in, got)
			}
			continue
		}
		if got == nil || got.String() != c.want {
			t.Errorf("%q: got %v, want %s", c.in, got, c.want)
		}
	}
	if _, err := url.Parse("http://x"); err != nil {
		t.Fatal(err)
	}
}

func TestNewTMDBRejectsInvalidProxy(t *testing.T) {
	if _, err := NewTMDB(TMDBOptions{APIKey: "k", Proxy: ProxyConfig{Mode: ProxyModeHTTP, URL: "socks5://127.0.0.1:1080"}}); err == nil {
		t.Fatal("NewTMDB must reject an invalid proxy address")
	}
}
