package ui

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"testing"

	"github.com/EasyTidy/MeowFlix/pkg/mediaserver"
	"github.com/EasyTidy/MeowFlix/pkg/playback"
	"github.com/EasyTidy/MeowFlix/pkg/remote"
)

type fakeLib struct {
	mediaserver.Browser
	items map[string]mediaserver.LibraryItem
	eps   []mediaserver.LibraryItem
}

func (f fakeLib) Item(_ context.Context, id string) (*mediaserver.LibraryItem, error) {
	it := f.items[id]
	return &it, nil
}
func (f fakeLib) Episodes(context.Context, string, string) ([]mediaserver.LibraryItem, error) {
	return f.eps, nil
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
