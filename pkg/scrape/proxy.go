package scrape

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Proxy modes accepted by ProxyConfig.Mode.
const (
	ProxyModeSystem = "system" // follow the OS system proxy (env vars as fallback)
	ProxyModeNone   = "none"   // connect directly, ignore env/system proxy
	ProxyModeHTTP   = "http"   // manual HTTP/HTTPS proxy
	ProxyModeSOCKS5 = "socks5" // manual SOCKS5 proxy
)

// ProxyConfig selects how scraper HTTP requests reach TMDB. Mode empty is
// treated as ProxyModeSystem.
type ProxyConfig struct {
	Mode string
	URL  string // host:port or full URL for http/socks5 modes
}

// NormalizeProxyMode returns the canonical mode name. Accepted aliases:
// direct/off -> none, socks/socks5h -> socks5, "" -> system.
func NormalizeProxyMode(mode string) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "", "system", "auto", "env", "system-proxy":
		return ProxyModeSystem
	case "none", "direct", "off", "no":
		return ProxyModeNone
	case "http", "https":
		return ProxyModeHTTP
	case "socks", "socks5", "socks5h":
		return ProxyModeSOCKS5
	default:
		return strings.ToLower(strings.TrimSpace(mode))
	}
}

// ValidateProxyConfig checks mode and manual proxy address.
func ValidateProxyConfig(cfg ProxyConfig) error {
	_, err := NewProxyFunc(cfg)
	return err
}

// NewProxyFunc builds the *http.Request proxy callback for a Transport.
// Manual modes parse the address eagerly so invalid settings fail on save.
func NewProxyFunc(cfg ProxyConfig) (func(*http.Request) (*url.URL, error), error) {
	mode := NormalizeProxyMode(cfg.Mode)
	switch mode {
	case ProxyModeSystem:
		return func(req *http.Request) (*url.URL, error) {
			if u := systemProxyURL(); u != nil {
				return u, nil
			}
			return http.ProxyFromEnvironment(req)
		}, nil
	case ProxyModeNone:
		return func(*http.Request) (*url.URL, error) { return nil, nil }, nil
	case ProxyModeHTTP:
		u, err := parseManualProxy(cfg.URL, "http", "http", "https")
		if err != nil {
			return nil, err
		}
		return http.ProxyURL(u), nil
	case ProxyModeSOCKS5:
		u, err := parseManualProxy(cfg.URL, "socks5", "socks5", "socks5h")
		if err != nil {
			return nil, err
		}
		return http.ProxyURL(u), nil
	default:
		return nil, fmt.Errorf("scrape: invalid proxy mode %q", cfg.Mode)
	}
}

func parseManualProxy(raw, defaultScheme string, allowed ...string) (*url.URL, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil, fmt.Errorf("scrape: proxy URL is empty")
	}
	if !strings.Contains(s, "://") {
		s = defaultScheme + "://" + s
	}
	u, err := url.Parse(s)
	if err != nil {
		return nil, fmt.Errorf("scrape: invalid proxy URL: %w", err)
	}
	scheme := strings.ToLower(u.Scheme)
	ok := false
	for _, a := range allowed {
		if scheme == a {
			ok = true
			break
		}
	}
	if !ok {
		return nil, fmt.Errorf("scrape: unsupported proxy scheme %q", u.Scheme)
	}
	if u.Host == "" {
		return nil, fmt.Errorf("scrape: proxy URL has no host")
	}
	u.Scheme = scheme
	return u, nil
}

// newHTTPClient builds a scraper HTTP client with the configured proxy.
// proxyFn may be nil, in which case the default environment proxy is used.
func newHTTPClient(timeout time.Duration, proxyFn func(*http.Request) (*url.URL, error)) *http.Client {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	if proxyFn != nil {
		tr.Proxy = proxyFn
	}
	return &http.Client{Timeout: timeout, Transport: tr}
}

// proxyFuncFor is a small helper for callers that already validated the config.
func proxyFuncFor(cfg ProxyConfig) func(*http.Request) (*url.URL, error) {
	fn, err := NewProxyFunc(cfg)
	if err != nil {
		return http.ProxyFromEnvironment
	}
	return fn
}

// parseWindowsProxyServer extracts a proxy URL from the WinINET ProxyServer
// registry value. It may be "host:port" or a semicolon list such as
// "http=host:1;https=host:2;socks=host:3". Preference: https, http, socks.
func parseWindowsProxyServer(server string) *url.URL {
	server = strings.TrimSpace(server)
	if server == "" {
		return nil
	}
	byScheme := map[string]string{}
	hasAssign := false
	for _, part := range strings.Split(server, ";") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if k, v, ok := strings.Cut(part, "="); ok {
			hasAssign = true
			byScheme[strings.ToLower(strings.TrimSpace(k))] = strings.TrimSpace(v)
		}
	}
	raw := ""
	scheme := "http"
	if hasAssign {
		for _, pref := range []struct{ key, scheme string }{
			{"https", "http"}, {"http", "http"}, {"socks", "socks5"},
		} {
			if v := byScheme[pref.key]; v != "" {
				raw, scheme = v, pref.scheme
				break
			}
		}
	} else {
		raw = server
	}
	if raw == "" {
		return nil
	}
	if !strings.Contains(raw, "://") {
		raw = scheme + "://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return nil
	}
	return u
}
