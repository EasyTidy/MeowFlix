package ui

import (
	"strings"
	"testing"
)

func TestEmbyServerDiscoveryAndTestRoutes(t *testing.T) {
	s, _ := startTest(t)
	hdr := map[string]string{"Content-Type": "application/json"}

	code, body := do(t, "GET", s.URL()+"api/emby/servers/discover", "", hdr)
	if code != 200 || !strings.Contains(body, `"servers":[]`) {
		t.Fatalf("discover = %d %s", code, body)
	}
	code, body = do(t, "POST", s.URL()+"api/emby/servers/test",
		`{"address":"http://192.168.1.5:8096"}`, hdr)
	if code != 200 || !strings.Contains(body, `"ok":true`) {
		t.Fatalf("test = %d %s", code, body)
	}
	code, body = do(t, "DELETE", s.URL()+"api/emby/servers/0", "", hdr)
	if code != 200 || !strings.Contains(body, `"deleted"`) {
		t.Fatalf("delete config server = %d %s", code, body)
	}
}
