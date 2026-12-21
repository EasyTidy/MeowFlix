package ui

import (
	"encoding/json"
	"flag"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/EasyTidy/MeowFlix/pkg/scrape"
)

var updateGolden = flag.Bool("update", false, "rewrite testdata/api/*.json from the current handlers")

// fixtureLib is an empty local library. The empty state is where the contract
// used to break: nil slices encoded as null and the pages threw on .length.
type fixtureLib struct {
	LocalLibrary
	// ratings maps item ids to personal ratings for tests that exercise
	// user_rating in the local item JSON.
	ratings map[int64]int
}

func (fixtureLib) ListItems(scrape.Query) ([]scrape.Item, int, error) { return nil, 0, nil }
func (fixtureLib) GetItem(int64) (*scrape.Item, error)                { return nil, nil }
func (fixtureLib) SplitItem(int64, string) (*scrape.Item, error)      { return nil, nil }
func (fixtureLib) CombineItems([]int64) (*scrape.Item, error)         { return nil, nil }
func (fixtureLib) Genres(int64) ([]string, error)                     { return nil, nil }
func (fixtureLib) GenreCounts(int64, ...scrape.Visibility) ([]scrape.GenreCount, error) {
	return nil, nil
}
func (fixtureLib) Collections(int64, ...scrape.Visibility) ([]scrape.Collection, error) {
	return nil, nil
}
func (fixtureLib) Collection(int64, ...scrape.Visibility) (*scrape.Collection, error) {
	return nil, nil
}
func (fixtureLib) Continue(int64, int, ...scrape.Visibility) ([]scrape.ContinueItem, error) {
	return nil, nil
}
func (fixtureLib) ContinuePage(int64, int, int, ...scrape.Visibility) ([]scrape.ContinueItem, int, error) {
	return nil, 0, nil
}
func (fixtureLib) RandomFeatured(int) ([]scrape.Item, error) { return nil, nil }
func (fixtureLib) IndexSignature() (int, int64, error)       { return 0, 0, nil }
func (fixtureLib) Progress(int64) (float64, float64, bool)   { return 0, 0, false }
func (fixtureLib) ProgressBatch([]int64) (map[int64]scrape.WatchInfo, error) {
	return nil, nil
}
func (fixtureLib) SeriesPlayed(int64, []string) (map[string]bool, error) { return nil, nil }
func (fixtureLib) ResumeEpisode(int64, string) (scrape.Item, float64, float64, bool, error) {
	return scrape.Item{}, 0, 0, false, nil
}
func (fixtureLib) ItemByKey(scrape.Kind, string) (*scrape.Item, error) { return nil, nil }
func (fixtureLib) Counts(int64, ...scrape.Visibility) (map[scrape.Kind]int, error) {
	return nil, nil
}
func (fixtureLib) SetItemFavorite(int64, bool) error                   { return nil }
func (fixtureLib) SetItemWatched(int64, bool) error                    { return nil }
func (fixtureLib) SetSeriesWatched(int64, string, bool) error          { return nil }
func (fixtureLib) SetItemMetadata(int64, scrape.ItemMetadata) error    { return nil }
func (l fixtureLib) UserRating(id int64) (int, error)                  { return l.ratings[id], nil }
func (fixtureLib) SetItemImages(int64, string, string) error           { return nil }
func (fixtureLib) RandomItem(scrape.Query) (*scrape.Item, error)       { return nil, nil }
func (fixtureLib) Certifications(int64, scrape.Kind) ([]string, error) { return nil, nil }
func (fixtureLib) Settings() (map[string]string, error)                { return nil, nil }
func (fixtureLib) SetSettings(map[string]string) error                 { return nil }

// contractCases are the responses the shell depends on. They run against a
// backend with a known state and are compared with testdata/api/<name>.json,
// so a shape change shows up as a diff instead of a broken page. Regenerate
// with: go test ./internal/ui -run TestAPIContract -update
func contractCases() []struct {
	name    string
	path    string
	status  int
	backend func() Backend
} {
	plain := func() Backend { return &fakeBackend{} }
	withLocal := func() Backend { return &fakeBackend{local: fixtureLib{}} }
	return []struct {
		name    string
		path    string
		status  int
		backend func() Backend
	}{
		{"status", "/api/status", 200, plain},
		{"local_home_empty", "/api/local/home", 200, withLocal},
		{"local_items_empty", "/api/local/items", 200, withLocal},
		{"local_search_empty", "/api/local/search?q=", 200, withLocal},
		{"scrape_items_empty", "/api/scrape/items", 200, withLocal},
		{"libraries_empty", "/api/libraries", 200, plain},
		{"fs_dirs_empty", "/api/fs/dirs", 200, plain},
		{"emby_servers_empty", "/api/emby/servers", 200, plain},
		{"error_local_disabled", "/api/local/home", 503, plain},
	}
}

func TestAPIContract(t *testing.T) {
	for _, tc := range contractCases() {
		t.Run(tc.name, func(t *testing.T) {
			srv, c := startContract(t, tc.backend())
			req, err := http.NewRequest(http.MethodGet, srv.URL()+tc.path, nil)
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set(LangHeader, "en") // the goldens are written in English
			resp, err := c.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			body, _ := io.ReadAll(resp.Body)
			if resp.StatusCode != tc.status {
				t.Fatalf("%s: status %d, want %d: %s", tc.path, resp.StatusCode, tc.status, body)
			}
			if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
				t.Fatalf("%s: content type %q", tc.path, ct)
			}

			var got any
			if err := json.Unmarshal(body, &got); err != nil {
				t.Fatalf("%s: invalid JSON: %v", tc.path, err)
			}
			assertNoNull(t, got, tc.path)

			path := filepath.Join("testdata", "api", tc.name+".json")
			if *updateGolden {
				out, _ := json.MarshalIndent(got, "", "  ")
				if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, append(out, '\n'), 0o644); err != nil {
					t.Fatal(err)
				}
				return
			}

			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("%s: %v (run with -update to create it)", path, err)
			}
			var want any
			if err := json.Unmarshal(raw, &want); err != nil {
				t.Fatalf("%s: %v", path, err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("%s changed.\n got: %s\nwant: %s\nIf this is intended, re-run with -update and review the diff.",
					tc.path, pretty(got), pretty(want))
			}
		})
	}
}

// assertNoNull fails on any null in the response: every list is an array, and a
// null makes the page throw and keep the previous rows on screen (M25).
func assertNoNull(t *testing.T, v any, path string) {
	t.Helper()
	switch x := v.(type) {
	case nil:
		t.Errorf("%s: response contains null", path)
	case map[string]any:
		for k, child := range x {
			if child == nil {
				t.Errorf("%s: %q is null", path, k)
				continue
			}
			assertNoNull(t, child, path+"."+k)
		}
	case []any:
		for i, child := range x {
			assertNoNull(t, child, path+"["+strconv.Itoa(i)+"]")
		}
	}
}

func pretty(v any) string {
	out, _ := json.Marshal(v)
	return string(out)
}

func startContract(t *testing.T, b Backend) (*Server, *http.Client) {
	t.Helper()
	s, err := Start("127.0.0.1:0", b, NewAuth(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar}
	resp, err := c.Get(s.LoginURL())
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("login: %d", resp.StatusCode)
	}
	return s, c
}
