package ui

import (
	"strings"
	"testing"
)

func TestSourceRoutes(t *testing.T) {
	s, _ := startTest(t)
	hdr := map[string]string{"Content-Type": "application/json"}
	code, body := do(t, "GET", s.URL()+"api/local/sources", "", nil)
	if code != 200 || !strings.Contains(body, `"name":"NAS"`) {
		t.Fatalf("list: %d %s", code, body)
	}
	code, body = do(t, "POST", s.URL()+"api/local/sources", `{"kind":"webdav","name":"NAS","config_json":"{}"}`, hdr)
	if code != 200 || !strings.Contains(body, `"id":1`) {
		t.Fatalf("save: %d %s", code, body)
	}
	if code, body := do(t, "POST", s.URL()+"api/local/sources", `{"kind":"","name":""}`, hdr); code != 400 {
		t.Fatalf("bad save: %d %s", code, body)
	}
	if code, body := do(t, "POST", s.URL()+"api/local/sources/test", `{"kind":"webdav","name":"NAS"}`, hdr); code != 200 {
		t.Fatalf("test: %d %s", code, body)
	}
	if code, _ := do(t, "DELETE", s.URL()+"api/local/sources/1", "", nil); code != 200 {
		t.Fatalf("delete: %d", code)
	}
	if code, body := do(t, "GET", s.URL()+"api/local/sources/1/browse?path=/", "", nil); code != 200 || !strings.Contains(body, `"name":"Movies"`) {
		t.Fatalf("browse: %d %s", code, body)
	}
	if code, _ := do(t, "POST", s.URL()+"api/local/sources/1/test", "{}", hdr); code != 200 {
		t.Fatalf("test stored: %d", code)
	}
	if code, body := do(t, "POST", s.URL()+"api/local/sources/1/stream-token", `{"path":"/a.mkv"}`, hdr); code != 200 || !strings.Contains(body, `/api/stream/abc.def`) {
		t.Fatalf("stream token: %d %s", code, body)
	}
	// Stream route is public (signed token) and forwards to the backend.
	if code, body := do(t, "GET", s.URL()+"api/stream/abc.def", "", nil); code != 200 || body != "stream:abc.def" {
		t.Fatalf("stream: %d %s", code, body)
	}
}
