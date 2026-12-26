package ui

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/EasyTidy/MeowFlix/internal/config"
	"github.com/EasyTidy/MeowFlix/pkg/scrape"
)

func TestLocalClearProgressRoute(t *testing.T) {
	s, b := startTest(t)
	hdr := map[string]string{"Content-Type": "application/json"}

	code, body := do(t, "POST", s.URL()+"api/local/clear-progress", `{"id":42}`, hdr)
	if code != http.StatusOK {
		t.Fatalf("clear progress = %d %s", code, body)
	}
	if b.clearProgID != 42 {
		t.Fatalf("backend clear id = %d, want 42", b.clearProgID)
	}
	var got struct {
		ID int64 `json:"id"`
	}
	if err := json.Unmarshal([]byte(body), &got); err != nil || got.ID != 42 {
		t.Fatalf("response = %s (%v), want id 42", body, err)
	}

	// Missing/malformed/non-positive ids are rejected before the backend.
	b.clearProgID = 0
	for _, payload := range []string{`{}`, `{"id":0}`, `{"id":-3}`, `not-json`} {
		code, body := do(t, "POST", s.URL()+"api/local/clear-progress", payload, hdr)
		if code != http.StatusBadRequest {
			t.Fatalf("payload %q: status = %d %s, want 400", payload, code, body)
		}
	}
	if b.clearProgID != 0 {
		t.Fatalf("invalid payload reached backend with id %d", b.clearProgID)
	}

	b.clearProgErr = errors.New("clear failed")
	code, _ = do(t, "POST", s.URL()+"api/local/clear-progress", `{"id":7}`, hdr)
	if code != http.StatusBadGateway {
		t.Fatalf("backend failure = %d, want 502", code)
	}
}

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

func (l *queryLib) Certifications(int64, scrape.Kind, ...scrape.Visibility) ([]string, error) {
	return l.certs, nil
}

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

// TestHomeShelvesConfig checks that library.shelves sets both the build order
// and which rows are shown: enabled: false keeps a shelf in the list (so the
// settings page can offer it again) but it must not reach the home page.
func TestHomeShelvesConfig(t *testing.T) {
	off := false
	got := homeShelves(config.LibraryConfig{Shelves: []config.ShelfConfig{
		{Kind: "recent", Enabled: &off},
		{Kind: "genre", Genre: "动作"},
		{Kind: "favorites", Limit: 6},
	}}, nil)
	want := []shelfSpec{
		{kind: "recent", enabled: false},
		{kind: "genre", genre: "动作", enabled: true},
		{kind: "favorites", limit: 6, enabled: true},
	}
	if len(got) != len(want) {
		t.Fatalf("shelves = %+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("shelf %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

// TestHomeShelvesLegacy checks the old genre_shelves / genre_rows keys still
// produce the default order and pick genres when none are named.
func TestHomeShelvesLegacy(t *testing.T) {
	got := homeShelves(config.LibraryConfig{GenreShelves: true}, []string{"动作", "剧情", "喜剧"})
	kinds := make([]string, 0, len(got))
	for _, s := range got {
		kinds = append(kinds, s.kind)
		if !s.enabled {
			t.Fatalf("legacy shelf %q disabled", s.kind)
		}
	}
	wantKinds := []string{"continue", "recent", "favorites", "collections", "genre", "genre", "top"}
	if strings.Join(kinds, ",") != strings.Join(wantKinds, ",") {
		t.Fatalf("kinds = %v, want %v", kinds, wantKinds)
	}
	if got[4].genre != "动作" || got[5].genre != "剧情" {
		t.Fatalf("genre picks = %q,%q", got[4].genre, got[5].genre)
	}
}

// shelfCountBackend overrides the library section so the shelves endpoint can
// be exercised against a known config.
type shelfCountBackend struct {
	*fakeBackend
	cfg config.LibraryConfig
}

func (b *shelfCountBackend) LocalSettings() config.LibraryConfig { return b.cfg }

func TestLocalShelvesEndpoint(t *testing.T) {
	off := false
	b := &shelfCountBackend{
		fakeBackend: &fakeBackend{},
		cfg: config.LibraryConfig{Shelves: []config.ShelfConfig{
			{Kind: "recent", Enabled: &off},
			{Kind: "genre", Genre: "动作"},
		}},
	}
	b.local = fixtureLib{}
	h := &handler{b: b}
	rec := httptest.NewRecorder()
	h.localShelves(rec, httptest.NewRequest("GET", "/api/local/shelves", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	var out struct {
		Shelves []struct {
			Kind    string `json:"kind"`
			Genre   string `json:"genre"`
			Enabled bool   `json:"enabled"`
			Total   int    `json:"total"`
		} `json:"shelves"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("body = %s err=%v", rec.Body.String(), err)
	}
	if len(out.Shelves) != 2 {
		t.Fatalf("shelves = %s", rec.Body.String())
	}
	if out.Shelves[0].Kind != "recent" || out.Shelves[0].Enabled {
		t.Fatalf("hidden recent = %+v", out.Shelves[0])
	}
	if s := out.Shelves[1]; s.Kind != "genre" || s.Genre != "动作" || !s.Enabled {
		t.Fatalf("genre shelf = %+v", s)
	}
}

// ratingLib exposes personal ratings from a map so the JSON handlers can be
// tested without opening a real scrape.Store.
type ratingLib struct {
	fixtureLib
	items   []scrape.Item
	ratings map[int64]int
}

func (l *ratingLib) ListItems(scrape.Query) ([]scrape.Item, int, error) {
	return l.items, len(l.items), nil
}

func (l *ratingLib) GetItem(id int64) (*scrape.Item, error) {
	for i := range l.items {
		if l.items[i].ID == id {
			return &l.items[i], nil
		}
	}
	return nil, nil
}

func (l *ratingLib) UserRating(id int64) (int, error) {
	return l.ratings[id], nil
}

func TestLocalItemJSONIncludesUserRating(t *testing.T) {
	s, b := startTest(t)
	lib := &ratingLib{
		items: []scrape.Item{
			{ID: 7, Kind: scrape.KindMovie, Title: "Rated", Rating: 8.5},
			{ID: 8, Kind: scrape.KindMovie, Title: "Unrated", Rating: 7.1},
		},
		ratings: map[int64]int{7: 8},
	}
	b.local = lib

	code, body := do(t, "GET", s.URL()+"api/local/items", "", nil)
	if code != http.StatusOK {
		t.Fatalf("items status %d: %s", code, body)
	}
	var list struct {
		Items []map[string]any `json:"items"`
	}
	if err := json.Unmarshal([]byte(body), &list); err != nil {
		t.Fatalf("items JSON: %v (%s)", err, body)
	}
	if len(list.Items) != 2 {
		t.Fatalf("items = %s", body)
	}
	if got, ok := list.Items[0]["user_rating"]; !ok || got != float64(8) {
		t.Fatalf("rated item user_rating = %v (present=%v), want 8: %s", got, ok, body)
	}
	if got, ok := list.Items[0]["rating"]; !ok || got != 8.5 {
		t.Fatalf("rated item TMDB rating = %v (present=%v), want 8.5", got, ok)
	}
	if got, ok := list.Items[1]["user_rating"]; !ok || got != float64(0) {
		t.Fatalf("unrated item user_rating = %v (present=%v), want 0: %s", got, ok, body)
	}

	code, body = do(t, "GET", s.URL()+"api/local/item/7", "", nil)
	if code != http.StatusOK {
		t.Fatalf("detail status %d: %s", code, body)
	}
	var detail struct {
		Item map[string]any `json:"item"`
	}
	if err := json.Unmarshal([]byte(body), &detail); err != nil {
		t.Fatalf("detail JSON: %v (%s)", err, body)
	}
	if got, ok := detail.Item["user_rating"]; !ok || got != float64(8) {
		t.Fatalf("detail user_rating = %v (present=%v), want 8: %s", got, ok, body)
	}
}

func TestEditMetadataUserRatingOnly(t *testing.T) {
	s, b := startTest(t)
	b.local = fixtureLib{}
	hdr := map[string]string{"Content-Type": "application/json"}

	code, body := do(t, "POST", s.URL()+"api/local/item/metadata",
		`{"id":7,"title":"X","rating":8.5,"user_rating":8}`, hdr)
	if code != http.StatusOK {
		t.Fatalf("status %d: %s", code, body)
	}
	if b.editMeta.Rating != 8.5 {
		t.Fatalf("TMDB rating overwritten: %v", b.editMeta.Rating)
	}
	if b.editMeta.UserRating == nil || *b.editMeta.UserRating != 8 {
		t.Fatalf("user_rating = %v, want 8", b.editMeta.UserRating)
	}

	// 0 clears the personal rating but still leaves the TMDB rating alone.
	code, body = do(t, "POST", s.URL()+"api/local/item/metadata",
		`{"id":7,"title":"X","rating":8.5,"user_rating":0}`, hdr)
	if code != http.StatusOK {
		t.Fatalf("clear status %d: %s", code, body)
	}
	if b.editMeta.UserRating == nil || *b.editMeta.UserRating != 0 {
		t.Fatalf("cleared user_rating = %v, want pointer to 0", b.editMeta.UserRating)
	}
	if b.editMeta.Rating != 8.5 {
		t.Fatalf("TMDB rating changed on clear: %v", b.editMeta.Rating)
	}

	// Omitting or nulling user_rating leaves it untouched (nil pointer).
	for _, raw := range []string{
		`{"id":7,"title":"X","rating":8.5}`,
		`{"id":7,"title":"X","rating":8.5,"user_rating":null}`,
	} {
		b.editMeta = scrape.ItemMetadata{}
		code, body = do(t, "POST", s.URL()+"api/local/item/metadata", raw, hdr)
		if code != http.StatusOK {
			t.Fatalf("%s: status %d: %s", raw, code, body)
		}
		if b.editMeta.UserRating != nil {
			t.Fatalf("%s: user_rating = %v, want nil", raw, *b.editMeta.UserRating)
		}
		if b.editMeta.Rating != 8.5 {
			t.Fatalf("%s: TMDB rating = %v, want 8.5", raw, b.editMeta.Rating)
		}
	}
}

type genreFixtureLib struct {
	fixtureLib
	genres []string
}

func (l genreFixtureLib) Genres(int64, ...scrape.Visibility) ([]string, error) {
	return l.genres, nil
}

type visCaptureLib struct {
	fixtureLib
	vis *[]scrape.Visibility
}

func (l visCaptureLib) Genres(_ int64, vis ...scrape.Visibility) ([]string, error) {
	*l.vis = vis
	return nil, nil
}

func TestConfigDocUsesUIVisibilityForGenres(t *testing.T) {
	for _, unlocked := range []bool{false, true} {
		var got []scrape.Visibility
		b := &fakeBackend{
			path:            filepath.Join(t.TempDir(), "meowflix.yaml"),
			local:           visCaptureLib{vis: &got},
			privateUnlocked: unlocked,
		}
		h := &handler{b: b}
		_ = h.configDoc()
		if len(got) != 1 || got[0].IncludePrivate != unlocked || !got[0].IncludeAdult {
			t.Fatalf("unlocked=%v configDoc genres visibility = %+v, want private=%v adult=true", unlocked, got, unlocked)
		}
	}
}

func TestConfigDocIncludesResolvedLegacyShelves(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "meowflix.yaml")
	if err := os.WriteFile(path, []byte("library:\n  genre_shelves: true\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	b := &fakeBackend{path: path, local: genreFixtureLib{genres: []string{"Action", "动作", "剧情"}}}
	h := &handler{b: b}
	doc := h.configDoc()
	shelves := doc.Config.Library.Shelves
	if len(shelves) != 7 {
		t.Fatalf("resolved shelves = %+v, want 7 rows", shelves)
	}
	if shelves[4].Kind != "genre" || shelves[4].Genre != "Action" ||
		shelves[5].Kind != "genre" || shelves[5].Genre != "动作" ||
		shelves[6].Kind != "top" {
		t.Fatalf("resolved shelves = %+v", shelves)
	}
	// The file itself is untouched until the settings page saves.
	raw, err := os.ReadFile(path)
	if err != nil || strings.Contains(string(raw), "\n  shelves:") {
		t.Fatalf("config file changed by GET: %q (%v)", raw, err)
	}
}

func TestLocalDetailEpisodesIncludePlayedAndProgress(t *testing.T) {
	st, err := scrape.Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	lib, err := st.AddLibrary("/media/tv", "tv")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.ReplaceItems(lib.ID, []*scrape.Item{
		{Key: "s:show", Kind: scrape.KindSeries, Title: "Show", SeriesKey: "s:show", Paths: []string{"/show"}},
		{Key: "e1", Kind: scrape.KindEpisode, Title: "E1", SeriesKey: "s:show", Season: 1, Episode: 1, Paths: []string{"/show/e1.mkv"}},
		{Key: "e2", Kind: scrape.KindEpisode, Title: "E2", SeriesKey: "s:show", Season: 1, Episode: 2, Paths: []string{"/show/e2.mkv"}},
	}); err != nil {
		t.Fatal(err)
	}
	all, _, err := st.ListItems(scrape.Query{Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]int64{}
	for _, it := range all {
		ids[it.Key] = it.ID
	}
	if err := st.SetProgress(ids["e1"], 30, 100); err != nil {
		t.Fatal(err)
	}
	if err := st.SetItemWatched(ids["e2"], true); err != nil {
		t.Fatal(err)
	}
	s, b := startTest(t)
	b.local = st
	code, body := do(t, "GET", s.URL()+"api/local/item/"+itoaTest(ids["s:show"]), "", nil)
	if code != http.StatusOK {
		t.Fatalf("detail status %d: %s", code, body)
	}
	var doc struct {
		Episodes []localItem `json:"episodes"`
	}
	if err := json.Unmarshal([]byte(body), &doc); err != nil {
		t.Fatalf("detail JSON: %v (%s)", err, body)
	}
	if len(doc.Episodes) != 2 {
		t.Fatalf("episodes = %+v", doc.Episodes)
	}
	if ep := doc.Episodes[0]; ep.Played || ep.Position != 30 || ep.Duration != 100 || ep.Progress != 30 {
		t.Fatalf("progress episode = %+v", ep)
	}
	if ep := doc.Episodes[1]; !ep.Played {
		t.Fatalf("watched episode missing played flag: %+v", ep)
	}
}

func itoaTest(v int64) string {
	return strconv.FormatInt(v, 10)
}

func TestLocalPrefsHdrPassthroughPersists(t *testing.T) {
	st, err := scrape.Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	s, b := startTest(t)
	b.local = st
	hdr := map[string]string{"Content-Type": "application/json"}
	code, body := do(t, "PUT", s.URL()+"api/local/prefs", `{"hdr_passthrough":true}`, hdr)
	if code != http.StatusOK || !strings.Contains(body, `"hdr_passthrough":true`) {
		t.Fatalf("set hdr: %d %s", code, body)
	}
	code, body = do(t, "GET", s.URL()+"api/local/prefs", "", nil)
	if code != http.StatusOK || !strings.Contains(body, `"hdr_passthrough":true`) {
		t.Fatalf("get hdr: %d %s", code, body)
	}
	// Updating only the sort must not clear the HDR preference.
	code, body = do(t, "PUT", s.URL()+"api/local/prefs", `{"sort":"runtime"}`, hdr)
	if code != http.StatusOK || !strings.Contains(body, `"hdr_passthrough":true`) || !strings.Contains(body, `"sort":"runtime"`) {
		t.Fatalf("sort update: %d %s", code, body)
	}
	code, body = do(t, "PUT", s.URL()+"api/local/prefs", `{"hdr_passthrough":false}`, hdr)
	if code != http.StatusOK || !strings.Contains(body, `"hdr_passthrough":false`) {
		t.Fatalf("clear hdr: %d %s", code, body)
	}
}
