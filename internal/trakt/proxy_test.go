package trakt

import (
	"net/http"
	"net/url"
	"testing"
)

func TestSetProxyInstallsTransportProxy(t *testing.T) {
	c := New("id", "", Tokens{}, nil)
	want, err := url.Parse("http://127.0.0.1:7890")
	if err != nil {
		t.Fatal(err)
	}
	c.SetProxy(http.ProxyURL(want))
	tr, ok := c.hc.Transport.(*http.Transport)
	if !ok {
		t.Fatalf("transport = %T, want *http.Transport", c.hc.Transport)
	}
	req, err := http.NewRequest(http.MethodGet, "https://api.trakt.tv/users/settings", nil)
	if err != nil {
		t.Fatal(err)
	}
	got, err := tr.Proxy(req)
	if err != nil || got == nil || got.String() != want.String() {
		t.Fatalf("proxy = %v, err = %v, want %s", got, err, want)
	}
}
