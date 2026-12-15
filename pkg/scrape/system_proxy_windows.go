//go:build windows

package scrape

import (
	"net/url"

	"golang.org/x/sys/windows/registry"
)

// systemProxyURL reads the current user's WinINET proxy settings (the ones
// browsers and most Windows desktop apps use).
func systemProxyURL() *url.URL {
	key, err := registry.OpenKey(registry.CURRENT_USER,
		`Software\Microsoft\Windows\CurrentVersion\Internet Settings`, registry.QUERY_VALUE)
	if err != nil {
		return nil
	}
	defer key.Close()
	enabled, _, err := key.GetIntegerValue("ProxyEnable")
	if err != nil || enabled == 0 {
		return nil
	}
	server, _, err := key.GetStringValue("ProxyServer")
	if err != nil || server == "" {
		return nil
	}
	return parseWindowsProxyServer(server)
}
