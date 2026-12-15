//go:build darwin

package scrape

import (
	"net/url"
	"os/exec"
	"strings"
)

// systemProxyURL asks macOS for the active network proxy via scutil.
func systemProxyURL() *url.URL {
	out, err := exec.Command("scutil", "--proxy").Output()
	if err != nil {
		return nil
	}
	vals := map[string]string{}
	for _, line := range strings.Split(string(out), "\n") {
		if k, v, ok := strings.Cut(strings.TrimSpace(line), ":"); ok {
			vals[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}
	pick := func(enableKey, hostKey, portKey, scheme string) *url.URL {
		if vals[enableKey] != "1" || vals[hostKey] == "" {
			return nil
		}
		host := vals[hostKey]
		if p := vals[portKey]; p != "" {
			host += ":" + p
		}
		return &url.URL{Scheme: scheme, Host: host}
	}
	if u := pick("HTTPSEnable", "HTTPSProxy", "HTTPSPort", "http"); u != nil {
		return u
	}
	if u := pick("HTTPEnable", "HTTPProxy", "HTTPPort", "http"); u != nil {
		return u
	}
	if u := pick("SOCKSEnable", "SOCKSProxy", "SOCKSPort", "socks5"); u != nil {
		return u
	}
	return nil
}
