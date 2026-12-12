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

// queryLib records the query handed to the handler and answers the new random
// and certification endpoints.
type queryLib struct {
	fixtureLib
	last     scrape.Query
	certs    []string
	random   *scrape.Item
	progress map[int64]scrape.WatchInfo
}

func (l *queryLib) ListItems(q scrape.Query) ([]scrape.Item, int, error) {
	l.last = q
	return nil, 0, nil
}

func (l *queryLib) RandomItem(q scrape.Query) (*scrape.Item, error) {
	l.last = q
	return l.random, nil
}

func (l *queryLib) Certifications(int64, scrape.Kind) ([]string, error) { return l.certs, nil }

func (l *queryLib) ProgressBatch([]int64) (map[int64]scrape.WatchInfo, error) {
	return l.progress, nil
}

func TestLocalItemsQueryParams(t *testing.T) {
	s, b := startTest(t)
	lib := &queryLib{}
	b.local = lib
	code, body := do(t, "GET",
		s.URL()+"api/local/items?kind=movie&play=progress&certification=PG-13&sort=runtime&year_from=2000&year_to=2010&rating_min=7&favorite=1",
		"", nil)
	if code != http.StatusOK {
		t.Fatalf("status %d: %s", code, body)
	}
	q := lib.last
	if q.Kind != scrape.KindMovie || q.PlayStatus != "progress" || q.Certification != "PG-13" ||
		q.Sort != scrape.SortRuntime || q.YearFrom != 2000 || q.YearTo != 2010 ||
		q.RatingMin != 7 || !q.Favorite {
		t.Fatalf("query = %+v", q)
	}
}

func TestLocalRandomRespectsFilters(t *testing.T) {
	s, b := startTest(t)
	lib := &queryLib{
		random: &scrape.Item{ID: 3, Kind: scrape.KindMovie, Title: "Pick me"},
		progress: map[int64]scrape.WatchInfo{
			3: {Position: 30, Duration: 100},
		},
	}
	b.local = lib
	code, body := do(t, "GET", s.URL()+"api/local/random?kind=movie&genre=%E5%8A%A8%E4%BD%9C&play=played", "", nil)
	if code != http.StatusOK {
		t.Fatalf("status %d: %s", code, body)
	}
	if lib.last.Genre != "动作" || lib.last.PlayStatus != "played" || lib.last.Kind != scrape.KindMovie {
		t.Fatalf("query = %+v", lib.last)
	}
	var out struct {
		Name     string  `json:"name"`
		Position float64 `json:"position"`
		Duration float64 `json:"duration"`
	}
	if err := json.Unmarshal([]byte(body), &out); err != nil || out.Name != "Pick me" {
		t.Fatalf("body = %s err=%v", body, err)
	}
	// Shuffle must carry playback progress so the player resumes instead of
	// restarting.
	if out.Position != 30 || out.Duration != 100 {
		t.Fatalf("progress not decorated: %s", body)
	}

	lib.random = nil
	code, _ = do(t, "GET", s.URL()+"api/local/random?kind=movie", "", nil)
	if code != http.StatusNotFound {
		t.Fatalf("empty random status = %d, want 404", code)
	}
}

func TestLocalCertificationsList(t *testing.T) {
	s, b := startTest(t)
	lib := &queryLib{certs: []string{"PG-13", "R"}}
	b.local = lib
	code, body := do(t, "GET", s.URL()+"api/local/certifications", "", nil)
	if code != http.StatusOK {
		t.Fatalf("status %d: %s", code, body)
	}
	var out struct {
		Certifications []string `json:"certifications"`
	}
	if err := json.Unmarshal([]byte(body), &out); err != nil || len(out.Certifications) != 2 {
		t.Fatalf("body = %s err=%v", body, err)
	}
}

func TestLocalPrefsSortValidation(t *testing.T) {
	s, b := startTest(t)
	b.local = fixtureLib{}
	code, body := do(t, "PUT", s.URL()+"api/local/prefs", `{"sort":"runtime"}`, map[string]string{"Content-Type": "application/json"})
	if code != http.StatusOK {
		t.Fatalf("runtime sort rejected: %d %s", code, body)
	}
	code, _ = do(t, "PUT", s.URL()+"api/local/prefs", `{"sort":"bogus"}`, map[string]string{"Content-Type": "application/json"})
	if code != http.StatusBadRequest {
		t.Fatalf("bogus sort status = %d, want 400", code)
	}
}
