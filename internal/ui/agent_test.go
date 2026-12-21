package ui

import (
	"context"
	"strings"
	"testing"

	"github.com/EasyTidy/MeowFlix/internal/trakt"
	"github.com/EasyTidy/MeowFlix/pkg/mediaserver"
	"github.com/EasyTidy/MeowFlix/pkg/scrape"
)

// agentLib is a local library with two movies; id 2 counts as watched.
type agentLib struct {
	fixtureLib
	items []scrape.Item
}

func (l agentLib) ListItems(q scrape.Query) ([]scrape.Item, int, error) {
	out := []scrape.Item{}
	for _, it := range l.items {
		if q.PlayStatus == "unplayed" && it.ID == 2 {
			continue
		}
		if q.PlayStatus == "played" && it.ID != 2 {
			continue
		}
		out = append(out, it)
	}
	return out, len(out), nil
}

func (l agentLib) GetItem(id int64) (*scrape.Item, error) {
	for _, it := range l.items {
		if it.ID == id {
			c := it
			return &c, nil
		}
	}
	return nil, nil
}

func (l agentLib) Counts(int64, ...scrape.Visibility) (map[scrape.Kind]int, error) {
	return map[scrape.Kind]int{scrape.KindMovie: len(l.items)}, nil
}

func (l agentLib) GenreCounts(int64, ...scrape.Visibility) ([]scrape.GenreCount, error) {
	return []scrape.GenreCount{{Name: "科幻", Count: 2}}, nil
}

func (l agentLib) ProgressBatch([]int64) (map[int64]scrape.WatchInfo, error) {
	return map[int64]scrape.WatchInfo{2: {Position: 900, Duration: 1000}}, nil
}

func (l agentLib) Progress(id int64) (float64, float64, bool) { return 900, 1000, id == 2 }

// agentBrowser is a media server with one movie.
type agentBrowser struct {
	items []mediaserver.LibraryItem
	views []mediaserver.LibraryView
	err   error
}

func (b agentBrowser) Views(context.Context) ([]mediaserver.LibraryView, error) {
	return b.views, b.err
}
func (b agentBrowser) Resume(context.Context, int) ([]mediaserver.LibraryItem, error) {
	return nil, nil
}
func (b agentBrowser) ResumePage(context.Context, int, int) (*mediaserver.ItemPage, error) {
	return &mediaserver.ItemPage{}, nil
}
func (b agentBrowser) Genres(context.Context) ([]string, error) {
	return nil, nil
}
func (b agentBrowser) NextUp(context.Context, int) ([]mediaserver.LibraryItem, error) {
	return nil, nil
}
func (b agentBrowser) Latest(context.Context, string, int) ([]mediaserver.LibraryItem, error) {
	return nil, nil
}
func (b agentBrowser) Items(context.Context, mediaserver.ItemQuery) (*mediaserver.ItemPage, error) {
	if b.err != nil {
		return nil, b.err
	}
	return &mediaserver.ItemPage{Items: b.items, Total: len(b.items)}, nil
}
func (b agentBrowser) Persons(context.Context, string, int) ([]mediaserver.Person, error) {
	return nil, nil
}
func (b agentBrowser) Item(context.Context, string) (*mediaserver.LibraryItem, error) {
	if len(b.items) == 0 {
		return nil, nil
	}
	return &b.items[0], nil
}
func (b agentBrowser) Seasons(context.Context, string) ([]mediaserver.LibraryItem, error) {
	return nil, nil
}
func (b agentBrowser) Episodes(context.Context, string, string) ([]mediaserver.LibraryItem, error) {
	return nil, nil
}
func (b agentBrowser) Image(context.Context, mediaserver.ImageRef, int, int, int) (*mediaserver.Image, error) {
	return nil, nil
}

func agentFixture(b *fakeBackend) {
	b.local = agentLib{items: []scrape.Item{
		{ID: 1, Kind: scrape.KindMovie, Title: "未看", Year: 2010, Rating: 8.4, Runtime: 148,
			Genres: []string{"科幻"}, Paths: []string{"/secret/path.mkv"}, TMDBID: 27205,
			Overview: strings.Repeat("概", 1200)},
		{ID: 2, Kind: scrape.KindMovie, Title: "看过", Year: 2010, Rating: 7.0, Runtime: 120},
	}}
	b.lib = agentBrowser{items: []mediaserver.LibraryItem{
		{ID: "e1", Name: "Emby 片", Type: "Movie", Year: 2019, Rating: 8.0,
			ProviderIDs: map[string]string{"tmdb": "27205"}},
	}}
}

func TestAgentCandidates(t *testing.T) {
	s, b := startTest(t)
	agentFixture(b)

	code, body := do(t, "GET", s.URL()+"api/agent/candidates?source=local", "", nil)
	if code != 200 {
		t.Fatalf("candidates: %d %s", code, body)
	}
	if strings.Contains(body, "/secret/path.mkv") || strings.Contains(body, "paths") {
		t.Fatalf("response leaks a file path: %s", body)
	}
	if !strings.Contains(body, "未看") || strings.Contains(body, "看过") {
		t.Fatalf("unwatched default broken: %s", body)
	}
	if code, body = do(t, "GET", s.URL()+"api/agent/candidates?source=all", "", nil); code != 200 || !strings.Contains(body, "Emby 片") {
		t.Fatalf("all sources: %d %s", code, body)
	}
	if code, _ = do(t, "GET", s.URL()+"api/agent/candidates?limit=51", "", nil); code != 400 {
		t.Fatalf("limit 51: %d, want 400", code)
	}
	if code, _ = do(t, "POST", s.URL()+"api/agent/candidates", "{}", map[string]string{"Content-Type": "application/json"}); code != 405 {
		t.Fatalf("POST on a read endpoint: %d, want 405", code)
	}
}

func TestAgentOverviewItemAndNowPlaying(t *testing.T) {
	s, b := startTest(t)
	agentFixture(b)

	code, body := do(t, "GET", s.URL()+"api/agent/overview", "", nil)
	if code != 200 || !strings.Contains(body, `"playback_control":"disabled"`) {
		t.Fatalf("overview: %d %s", code, body)
	}
	if strings.Contains(body, "root") {
		t.Fatalf("overview leaks a library root: %s", body)
	}
	if code, body = do(t, "GET", s.URL()+"api/agent/now_playing", "", nil); code != 200 || !strings.Contains(body, `"playing":false`) {
		t.Fatalf("now_playing: %d %s", code, body)
	}
	if code, _ = do(t, "GET", s.URL()+"api/agent/item?source=local&id=1", "", nil); code != 200 {
		t.Fatalf("item: %d", code)
	}
	if code, _ = do(t, "GET", s.URL()+"api/agent/item?source=local&id=99", "", nil); code != 404 {
		t.Fatalf("missing item: %d, want 404", code)
	}
	if code, _ = do(t, "GET", s.URL()+"api/agent/search", "", nil); code != 400 {
		t.Fatalf("search without a query: %d, want 400", code)
	}
}

func TestAgentHistoryAndTaste(t *testing.T) {
	s, b := startTest(t)
	agentFixture(b)
	b.traktHist = []trakt.HistoryItem{
		{Type: "episode", ShowTMDB: 95396, Title: "Severance", Year: 2022},
		{Type: "movie", MovieTMDB: 27205, Title: "Inception", Year: 2010},
	}
	b.traktRates = []trakt.RatingItem{{Rating: 9, MovieTMDB: 27205}, {Rating: 8, ShowTMDB: 95396}}

	code, body := do(t, "GET", s.URL()+"api/agent/history?limit=50&fresh=true", "", nil)
	if code != 200 || !strings.Contains(body, `"in_library":true`) || !strings.Contains(body, `"in_library":false`) {
		t.Fatalf("history: %d %s", code, body)
	}
	code, body = do(t, "GET", s.URL()+"api/agent/taste?source=all", "", nil)
	if code != 200 || !strings.Contains(body, `"insufficient_data":true`) {
		t.Fatalf("taste: %d %s", code, body)
	}
	if code, _ = do(t, "POST", s.URL()+"api/agent/taste", "{}", map[string]string{"Content-Type": "application/json"}); code != 405 {
		t.Fatalf("POST taste = %d", code)
	}
}

func TestAgentNoSecretLeak(t *testing.T) {
	s, b := startTest(t)
	agentFixture(b)
	b.traktHist = []trakt.HistoryItem{{Type: "movie", MovieTMDB: 27205, Title: "Inception"}}
	b.traktRates = []trakt.RatingItem{{Rating: 9, MovieTMDB: 27205}}
	for _, path := range []string{
		"api/agent/overview", "api/agent/search?search=%E6%9C%AA%E7%9C%8B", "api/agent/candidates",
		"api/agent/taste", "api/agent/history", "api/agent/item?source=local&id=1", "api/agent/now_playing",
	} {
		code, body := do(t, "GET", s.URL()+path, "", nil)
		if code != 200 {
			t.Fatalf("%s: %d %s", path, code, body)
		}
		for _, banned := range []string{"/secret/path.mkv", `"paths"`, `"token"`, `"poster"`, `"backdrop"`, "http://secret"} {
			if strings.Contains(body, banned) {
				t.Fatalf("%s leaks %q: %s", path, banned, body)
			}
		}
	}
}

func TestAgentPartialSourcesAndCap(t *testing.T) {
	s, b := startTest(t)
	agentFixture(b)
	b.traktErr = context.DeadlineExceeded

	code, body := do(t, "GET", s.URL()+"api/agent/history", "", nil)
	if code != 200 || !strings.Contains(body, `"ok":false`) {
		t.Fatalf("history with failing Trakt: %d %s", code, body)
	}
	b.lib = agentBrowser{err: context.DeadlineExceeded}
	code, body = do(t, "GET", s.URL()+"api/agent/candidates?source=all", "", nil)
	if code != 200 || !strings.Contains(body, `"ok":false`) || !strings.Contains(body, "未看") {
		t.Fatalf("partial sources: %d %s", code, body)
	}

	code, body = do(t, "GET", s.URL()+"api/agent/item?source=local&id=1", "", nil)
	if code != 200 || !strings.Contains(body, `"overview":"`+strings.Repeat("概", 1000)+`"`) {
		t.Fatalf("overview was not capped to 1000 runes: %d %s", code, body)
	}
}
