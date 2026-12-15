//go:build !windows && !darwin

package scrape

import "net/url"

// systemProxyURL falls back to HTTP(S)_PROXY environment variables on
// platforms without a desktop system-proxy API.
func systemProxyURL() *url.URL { return nil }
