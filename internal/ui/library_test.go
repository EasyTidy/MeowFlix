package ui

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"sync"
	"testing"

	"github.com/EasyTidy/MeowFlix/internal/config"
	"github.com/EasyTidy/MeowFlix/pkg/mediaserver"
	"github.com/EasyTidy/MeowFlix/pkg/playback"
	"github.com/EasyTidy/MeowFlix/pkg/remote"
)

type resumeCall struct {
	start, limit int
}

type fakeLib struct {
	mediaserver.Browser
	items map[string]mediaserver.LibraryItem
	eps   []mediaserver.LibraryItem

	views       []mediaserver.LibraryView
	genres      []string
	nextup      []mediaserver.LibraryItem
	resume      []mediaserver.LibraryItem
	resumeTotal int
	onItems     func(mediaserver.ItemQuery) *mediaserver.ItemPage

	mu          *sync.Mutex
	queries     *[]mediaserver.ItemQuery
	resumeCalls *[]resumeCall
}

func (f fakeLib) Item(_ context.Context, id string) (*mediaserver.LibraryItem, error) {
	it := f.items[id]
	return &it, nil
}
func (f fakeLib) Episodes(context.Context, string, string) ([]mediaserver.LibraryItem, error) {
	return f.eps, nil
}
func (f fakeLib) Views(context.Context) ([]mediaserver.LibraryView, error) {
	return f.views, nil
}
func (f fakeLib) Genres(context.Context) ([]string, error) {
	return f.genres, nil
}
func (f fakeLib) NextUp(context.Context, int) ([]mediaserver.LibraryItem, error) {
	return f.nextup, nil
}
func (f fakeLib) Resume(context.Context, int) ([]mediaserver.LibraryItem, error) {
	return f.resume, nil
}
func (f fakeLib) ResumePage(_ context.Context, start, limit int) (*mediaserver.ItemPage, error) {
	if f.resumeCalls != nil {
		f.mu.Lock()
		*f.resumeCalls = append(*f.resumeCalls, resumeCall{start: start, limit: limit})
		f.mu.Unlock()
	}
	total := f.resumeTotal
	if total == 0 {
		total = len(f.resume)
	}
	return &mediaserver.ItemPage{Items: f.resume, Total: total}, nil
}
func (f fakeLib) Items(_ context.Context, q mediaserver.ItemQuery) (*mediaserver.ItemPage, error) {
	if f.queries != nil {
		f.mu.Lock()
		*f.queries = append(*f.queries, q)
		f.mu.Unlock()
	}
	if f.onItems != nil {
		if page := f.onItems(q); page != nil {
			return page, nil
		}
	}
	return &mediaserver.ItemPage{Items: []mediaserver.LibraryItem{}, Total: 0}, nil
}

type fakePlayer struct {
	ids     []string
	start   int
	ticks   int64
	now     *playback.NowPlaying
	lastAt  int64
	lastCmd remote.PlaystateCommand
}

func (p *fakePlayer) Play(ids []string, start int, ticks int64) error {
	p.ids, p.start, p.ticks = ids, start, ticks
	return nil
}
func (p *fakePlayer) Playstate(cmd remote.PlaystateCommand) error {
	p.lastCmd = cmd
	return nil
}
func (p *fakePlayer) PlaystateAt(cmd remote.PlaystateCommand, seekTicks int64) error {
	p.lastCmd, p.lastAt = cmd, seekTicks
	return nil
}
func (p *fakePlayer) NowPlaying() *playback.NowPlaying { return p.now }

type libBackend struct {
	fakeBackend
	lib fakeLib
	pl  *fakePlayer
}

func (b *libBackend) Library() mediaserver.Browser { return b.lib }
func (b *libBackend) Player() Player               { return b.pl }

func TestPlayBuildsSeasonQueue(t *testing.T) {
	eps := []mediaserver.LibraryItem{
		{ID: "e1", Type: "Episode", Played: true},
		{ID: "e2", Type: "Episode", PositionTicks: 500},
		{ID: "e3", Type: "Episode"},
	}
	b := &libBackend{
		lib: fakeLib{eps: eps, items: map[string]mediaserver.LibraryItem{
			"e3": {ID: "e3", Type: "Episode", SeriesID: "s", SeasonID: "ss"},
			"s":  {ID: "s", Type: "Series"},
			"m":  {ID: "m", Type: "Movie", PositionTicks: 900},
		}},
		pl: &fakePlayer{},
	}
	srv, err := Start("127.0.0.1:0", b, NewAuth(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar}
	if resp, err := c.Get(srv.LoginURL()); err != nil || resp.StatusCode != 200 {
		t.Fatalf("login: %v", err)
	}
	play := func(body string) {
		t.Helper()
		resp, err := c.Post(srv.URL()+"api/play", "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != 200 {
			t.Fatalf("play %s: %d", body, resp.StatusCode)
		}
	}

	play(`{"item_id":"e3"}`) // an episode queues its season, starting at itself
	if strings.Join(b.pl.ids, ",") != "e1,e2,e3" || b.pl.start != 2 {
		t.Fatalf("episode queue: %v start %d", b.pl.ids, b.pl.start)
	}
	play(`{"item_id":"s"}`) // a series resumes the half-watched episode
	if b.pl.start != 1 || b.pl.ticks != 500 {
		t.Fatalf("series start: %d ticks %d", b.pl.start, b.pl.ticks)
	}
	play(`{"item_id":"m","from_start":true}`)
	if strings.Join(b.pl.ids, ",") != "m" || b.pl.ticks != 0 {
		t.Fatalf("movie from start: %v ticks %d", b.pl.ids, b.pl.ticks)
	}
}

type homeBackend struct {
	*libBackend
	settings config.LibraryConfig
	nav      config.NavConfig
}

func (b *homeBackend) LocalSettings() config.LibraryConfig { return b.settings }
func (b *homeBackend) NavSettings() config.NavConfig       { return b.nav }

func makeItems(n int, prefix string) []mediaserver.LibraryItem {
	out := make([]mediaserver.LibraryItem, n)
	for i := range out {
		out[i] = mediaserver.LibraryItem{ID: prefix + string(rune('a'+i)), Name: prefix, Type: "Movie"}
	}
	return out
}

func TestLibHomeBuildsFeedParity(t *testing.T) {
	top := makeItems(12, "top")
	for i := range top {
		top[i].Overview = "overview"
		top[i].Backdrop = &mediaserver.ImageRef{ItemID: top[i].ID, Kind: "Backdrop", Tag: "t"}
	}
	recent := makeItems(7, "recent")
	recent[0].ID = "topa" // duplicate across shelves
	favorites := makeItems(6, "fav")
	collections := makeItems(2, "box")
	genreItems := makeItems(6, "genre")
	nextup := makeItems(1, "next")
	resume := makeItems(1, "resume")

	queries := []mediaserver.ItemQuery{}
	lib := fakeLib{
		views:       []mediaserver.LibraryView{{ID: "v1", Name: "电影", CollectionType: "movies"}},
		genres:      []string{"动作", "剧情", "科幻"},
		nextup:      nextup,
		resume:      resume,
		resumeTotal: 9,
		queries:     &queries,
		mu:          &sync.Mutex{},
		onItems: func(q mediaserver.ItemQuery) *mediaserver.ItemPage {
			switch {
			case q.Favorite != nil && *q.Favorite:
				return &mediaserver.ItemPage{Items: favorites, Total: len(favorites)}
			case len(q.Types) == 1 && q.Types[0] == "BoxSet":
				return &mediaserver.ItemPage{Items: collections, Total: len(collections)}
			case q.Genre == "动作":
				return &mediaserver.ItemPage{Items: genreItems, Total: 20}
			case q.SortBy == "CommunityRating":
				return &mediaserver.ItemPage{Items: top, Total: 40}
			case q.SortBy == "DateCreated":
				return &mediaserver.ItemPage{Items: recent, Total: 30}
			default:
				return nil
			}
		},
	}
	b := &homeBackend{
		libBackend: &libBackend{lib: lib, pl: &fakePlayer{}},
		settings: config.LibraryConfig{
			GenreShelves: true,
			GenreRows:    []string{"动作"},
			Ambient:      "theme",
			TopFade:      false,
		},
		nav: config.NavConfig{Genres: []string{"动作", "剧情"}},
	}
	srv, c := startContract(t, b)
	req, _ := http.NewRequest(http.MethodGet, srv.URL()+"api/library/home", nil)
	req.Header.Set(LangHeader, "en")
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("home status %d: %s", resp.StatusCode, body)
	}
	var doc homeDoc
	if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Featured) == 0 || len(doc.Featured) > 10 {
		t.Fatalf("featured = %d", len(doc.Featured))
	}
	if len(doc.Genres) != 3 || doc.Genres[0] != "动作" {
		t.Fatalf("genres = %v", doc.Genres)
	}
	if len(doc.NavGenres) != 2 || doc.NavGenres[0] != "动作" {
		t.Fatalf("nav_genres = %v", doc.NavGenres)
	}
	if doc.Ambient != "theme" || doc.TopFade {
		t.Fatalf("ambient=%q top_fade=%v", doc.Ambient, doc.TopFade)
	}
	kinds := map[string]homeRow{}
	for _, r := range doc.Rows {
		kinds[r.Kind] = r
	}
	for _, want := range []string{"continue", "nextup", "recent", "favorites", "collections", "genre", "top"} {
		if _, ok := kinds[want]; !ok {
			t.Fatalf("missing row %q in %+v", want, doc.Rows)
		}
	}
	g := kinds["genre"]
	if g.Genre != "动作" || g.Title != "动作" || g.Total != 20 || g.Rule == "" || len(g.Items) != 6 {
		t.Fatalf("genre row = %+v", g)
	}
	if kinds["collections"].Total != 2 || len(kinds["collections"].Items) != 2 {
		t.Fatalf("collections row = %+v", kinds["collections"])
	}
	for _, it := range kinds["top"].Items {
		if it.ID == "topa" {
			t.Fatalf("duplicate across shelves was not removed: %+v", kinds["top"].Items)
		}
	}
	if len(kinds["top"].Items) != 11 || len(kinds["recent"].Items) != 7 {
		t.Fatalf("dedupe counts: top=%d recent=%d", len(kinds["top"].Items), len(kinds["recent"].Items))
	}
	if kinds["continue"].Total != 9 {
		t.Fatalf("continue total = %d", kinds["continue"].Total)
	}
}

func TestLibHomeRespectsDisabledShelves(t *testing.T) {
	disabled := false
	queries := []mediaserver.ItemQuery{}
	lib := fakeLib{
		views:   []mediaserver.LibraryView{{ID: "v1", Name: "电影", CollectionType: "movies"}},
		genres:  []string{"动作"},
		queries: &queries,
		mu:      &sync.Mutex{},
		onItems: func(q mediaserver.ItemQuery) *mediaserver.ItemPage {
			return &mediaserver.ItemPage{Items: makeItems(3, "x"), Total: 3}
		},
	}
	b := &homeBackend{
		libBackend: &libBackend{lib: lib, pl: &fakePlayer{}},
		settings: config.LibraryConfig{Shelves: []config.ShelfConfig{
			{Kind: "recent", Enabled: &disabled},
			{Kind: "top"},
		}},
	}
	srv, c := startContract(t, b)
	req, _ := http.NewRequest(http.MethodGet, srv.URL()+"api/library/home", nil)
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var doc homeDoc
	if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil {
		t.Fatal(err)
	}
	for _, r := range doc.Rows {
		if r.Kind == "recent" {
			t.Fatalf("disabled recent shelf should be omitted: %+v", r)
		}
		if r.Kind == "genre" || r.Kind == "favorites" || r.Kind == "collections" {
			t.Fatalf("explicit shelf list should not add %q", r.Kind)
		}
	}
}

func TestLibGenresEndpoint(t *testing.T) {
	lib := fakeLib{genres: []string{"动作", "剧情"}}
	b := &libBackend{lib: lib, pl: &fakePlayer{}}
	srv, c := startContract(t, b)
	resp, err := c.Get(srv.URL() + "api/library/genres")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var doc struct {
		Genres []string `json:"genres"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Genres) != 2 || doc.Genres[1] != "剧情" {
		t.Fatalf("genres = %v", doc.Genres)
	}
}

func TestLibContinueEndpoint(t *testing.T) {
	calls := []resumeCall{}
	resume := makeItems(2, "c")
	lib := fakeLib{
		resume:      resume,
		resumeTotal: 21,
		resumeCalls: &calls,
		mu:          &sync.Mutex{},
	}
	b := &libBackend{lib: lib, pl: &fakePlayer{}}
	srv, c := startContract(t, b)
	resp, err := c.Get(srv.URL() + "api/library/continue?start=20&limit=10")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var doc struct {
		Items []mediaserver.LibraryItem `json:"items"`
		Total int                       `json:"total"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Items) != 2 || doc.Total != 21 {
		t.Fatalf("continue = %+v", doc)
	}
	if len(calls) != 1 || calls[0].start != 20 || calls[0].limit != 10 {
		t.Fatalf("resume calls = %+v", calls)
	}
}

func TestLibItemsParsesFilters(t *testing.T) {
	queries := []mediaserver.ItemQuery{}
	lib := fakeLib{queries: &queries, mu: &sync.Mutex{}}
	b := &libBackend{lib: lib, pl: &fakePlayer{}}
	srv, c := startContract(t, b)
	check := func(query string, verify func(mediaserver.ItemQuery)) {
		t.Helper()
		queries = nil
		if resp, err := c.Get(srv.URL() + "api/library/items?" + query); err != nil {
			t.Fatal(err)
		} else {
			resp.Body.Close()
		}
		if len(queries) != 1 {
			t.Fatalf("query %q made %d calls", query, len(queries))
		}
		verify(queries[0])
	}
	check("type=Movie,Series&year_from=2000&year_to=2010&rating_min=7.5&favorite=1&watch=inprogress", func(q mediaserver.ItemQuery) {
		if q.YearFrom != 2000 || q.YearTo != 2010 || q.RatingMin != 7.5 {
			t.Fatalf("year/rating filters = %+v", q)
		}
		if q.Favorite == nil || !*q.Favorite {
			t.Fatalf("favorite filter = %+v", q.Favorite)
		}
		if q.Resumable == nil || !*q.Resumable || q.Played != nil {
			t.Fatalf("progress filter = resumable %+v played %+v", q.Resumable, q.Played)
		}
	})
	check("watch=watched", func(q mediaserver.ItemQuery) {
		if q.Played == nil || !*q.Played || q.Resumable != nil {
			t.Fatalf("watched filter = %+v", q)
		}
	})
	check("play=unplayed", func(q mediaserver.ItemQuery) {
		if q.Played == nil || *q.Played || q.Resumable != nil {
			t.Fatalf("unplayed filter = %+v", q)
		}
	})
}

// TestLocalNowPlayingForwarding: the fake player exposes a now-playing
// snapshot through the Player interface so agent handlers can read it.
func TestLocalNowPlayingForwarding(t *testing.T) {
	want := &playback.NowPlaying{ItemID: "e1", Title: "Episode", QueueLen: 2}
	pl := &fakePlayer{now: want}
	var p Player = pl
	if got := p.NowPlaying(); got != want {
		t.Fatalf("NowPlaying = %+v, want %+v", got, want)
	}
}

// TestBuildPlayQueueShared: buildPlayQueue produces the same queue the
// /api/play handler uses, for an episode, a series and a movie.
func TestBuildPlayQueueShared(t *testing.T) {
	lib := fakeLib{items: map[string]mediaserver.LibraryItem{
		"e3": {ID: "e3", Type: "Episode", SeriesID: "s", SeasonID: "ss"},
		"s":  {ID: "s", Type: "Series"},
		"m":  {ID: "m", Type: "Movie", PositionTicks: 900},
	}}
	eps := []mediaserver.LibraryItem{
		{ID: "e1", Type: "Episode", Played: true},
		{ID: "e2", Type: "Episode", PositionTicks: 500},
		{ID: "e3", Type: "Episode"},
	}
	lib.eps = eps

	ids, start, ticks, err := buildPlayQueue(context.Background(), lib, lib.items["e3"])
	if err != nil || strings.Join(ids, ",") != "e1,e2,e3" || start != 2 || ticks != 0 {
		t.Fatalf("episode queue: %v start %d ticks %d err %v", ids, start, ticks, err)
	}
	ids, start, ticks, err = buildPlayQueue(context.Background(), lib, lib.items["s"])
	if err != nil || strings.Join(ids, ",") != "e1,e2,e3" || start != 1 || ticks != 500 {
		t.Fatalf("series queue: %v start %d ticks %d err %v", ids, start, ticks, err)
	}
	ids, start, ticks, err = buildPlayQueue(context.Background(), lib, lib.items["m"])
	if err != nil || strings.Join(ids, ",") != "m" || start != 0 || ticks != 900 {
		t.Fatalf("movie queue: %v start %d ticks %d err %v", ids, start, ticks, err)
	}
}
