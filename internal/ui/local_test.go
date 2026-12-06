package ui

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestLocalImageProxy makes sure a short upstream body never becomes a
// successful (and therefore cacheable) image response. A truncated JPEG was
// previously cached for a week and painted as a half-height backdrop.
func TestLocalImageProxy(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/short.jpg") {
			w.Header().Set("Content-Type", "image/jpeg")
			w.Header().Set("Content-Length", "100")
			_, _ = w.Write([]byte("short"))
			return
		}
		w.Header().Set("Content-Type", "image/jpeg")
		_, _ = w.Write([]byte("JPEGDATA"))
	}))
	defer upstream.Close()

	s, b := startTest(t)
	b.imageBase = upstream.URL

	code, body := do(t, "GET", s.URL()+"api/local/image?size=w780&path=/good.jpg&v=2", "", nil)
	if code != http.StatusOK || body != "JPEGDATA" {
		t.Fatalf("good image: %d %q", code, body)
	}

	code, _ = do(t, "GET", s.URL()+"api/local/image?size=w780&path=/short.jpg&v=2", "", nil)
	if code != http.StatusBadGateway {
		t.Fatalf("truncated image: %d, want %d", code, http.StatusBadGateway)
	}
}
