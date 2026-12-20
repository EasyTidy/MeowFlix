package ui

import (
	"strings"
	"testing"
)

func TestSubtitleMountRoute(t *testing.T) {
	s, _ := startTest(t)
	hdr := map[string]string{"Content-Type": "application/json"}
	code, body := do(t, "POST", s.URL()+"api/local/subtitles/mount", `{"path":"/tmp/Movie.zh.srt"}`, hdr)
	if code != 200 || !strings.Contains(body, `"cache_path":"/cache/utf8.srt"`) {
		t.Fatalf("mount: %d %s", code, body)
	}
	if code, _ := do(t, "POST", s.URL()+"api/local/subtitles/mount", `{}`, hdr); code != 400 {
		t.Fatalf("missing path: %d", code)
	}
}
