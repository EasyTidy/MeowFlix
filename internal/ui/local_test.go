package ui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/EasyTidy/MeowFlix/pkg/scrape"
)

// kindLib answers one item per kind it was asked for and records the kinds, so
// a test can tell which types the search actually queried.
type kindLib struct {
	fixtureLib
	kinds []scrape.Kind
}

func (l *kindLib) ListItems(q scrape.Query) ([]scrape.Item, int, error) {
	l.kinds = append(l.kinds, q.Kind)
	it := scrape.Item{ID: int64(len(l.kinds)), Title: string(q.Kind), Kind: q.Kind}
	return []scrape.Item{it}, 1, nil
}

// TestLocalSearchKinds checks the type filter from the search bar: the kinds
// asked for are the kinds queried, and nothing is queried at all when every box
// is unticked.
func TestLocalSearchKinds(t *testing.T) {
	s, b := startTest(t)
	lib := &kindLib{}
	b.local = lib

	cases := []struct {
		name  string
		query string
		want  []scrape.Kind
	}{
		{"filter", "?q=x&kind=movie,series", []scrape.Kind{scrape.KindMovie, scrape.KindSeries}},
		{"single", "?q=x&kind=episode", []scrape.Kind{scrape.KindEpisode}},
		{"person keeps the filter", "?q=x&by=person&kind=series,episode", []scrape.Kind{scrape.KindSeries, scrape.KindEpisode}},
		// A person search without a filter stays on movies and series.
		{"person default", "?q=x&by=person", []scrape.Kind{scrape.KindMovie, scrape.KindSeries}},
		{"unknown falls back", "?q=x&kind=boxset", []scrape.Kind{scrape.KindMovie, scrape.KindSeries, scrape.KindEpisode}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			lib.kinds = nil
			code, body := do(t, "GET", s.URL()+"api/local/search"+tc.query, "", nil)
			if code != http.StatusOK {
				t.Fatalf("status %d: %s", code, body)
			}
			if len(lib.kinds) != len(tc.want) {
				t.Fatalf("queried %v, want %v", lib.kinds, tc.want)
			}
			for i, kind := range tc.want {
				if lib.kinds[i] != kind {
					t.Fatalf("queried %v, want %v", lib.kinds, tc.want)
				}
			}
			var out struct {
				Items []struct {
					Name string `json:"name"`
				} `json:"items"`
				Total int `json:"total"`
			}
			if err := json.Unmarshal([]byte(body), &out); err != nil {
				t.Fatal(err)
			}
			if out.Total != len(tc.want) || len(out.Items) != len(tc.want) {
				t.Fatalf("got %d items, want %d: %s", out.Total, len(tc.want), body)
			}
		})
	}
}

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
