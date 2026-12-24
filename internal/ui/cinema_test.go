package ui

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/EasyTidy/MeowFlix/pkg/playback"
	"github.com/EasyTidy/MeowFlix/pkg/scrape"
)

func TestPreRollNowPlayingMasksPrivateUpcoming(t *testing.T) {
	s, b := startTest(t)
	agentFixture(b)
	b.local = agentLib{items: []scrape.Item{
		{ID: 1, Kind: scrape.KindMovie, Title: "Main Movie", Paths: []string{"/main.mkv"}},
		{ID: 2, Kind: scrape.KindMovie, Title: "Secret Movie", Private: true, Paths: []string{"/secret.mkv"}},
	}}
	b.localNow = &playback.NowPlaying{
		ItemID: "1", Title: "Trailer One", Player: "builtin", Position: 5, Duration: 60,
		Phase: "preroll", ClipTitle: "Trailer One", ClipKind: "trailer", ClipIndex: 1, ClipTotal: 2,
		UpcomingItemID: "2", UpcomingTitle: "Secret Movie", UpcomingKind: "movie",
	}
	code, body := do(t, "GET", s.URL()+"api/agent/now_playing", "", nil)
	if code != 200 {
		t.Fatalf("now playing: %d %s", code, body)
	}
	if !strings.Contains(body, `"private":true`) {
		t.Fatalf("private upcoming not masked: %s", body)
	}
	for _, leak := range []string{"Secret Movie", "Trailer One", `"phase":"preroll"`, `"upcoming"`} {
		if strings.Contains(body, leak) {
			t.Fatalf("masked now_playing leaked %q: %s", leak, body)
		}
	}
	var np struct {
		Playing bool `json:"playing"`
		Private bool `json:"private"`
	}
	if err := json.Unmarshal([]byte(body), &np); err != nil || !np.Playing || !np.Private {
		t.Fatalf("masked now_playing = %+v (%s)", np, body)
	}

	// Non-private upcoming exposes phase, clip and upcoming.
	b.localNow.UpcomingItemID = "1"
	b.localNow.UpcomingTitle = "Main Movie"
	code, body = do(t, "GET", s.URL()+"api/agent/now_playing", "", nil)
	if code != 200 {
		t.Fatalf("now playing public: %d %s", code, body)
	}
	if !strings.Contains(body, `"phase":"preroll"`) || !strings.Contains(body, `"clip"`) ||
		!strings.Contains(body, `"upcoming"`) || !strings.Contains(body, "Main Movie") ||
		!strings.Contains(body, `"kind":"trailer"`) {
		t.Fatalf("public preroll now_playing = %s", body)
	}

	// The local UI PlaybackSession keeps the real upcoming data.
	b.playSessionRes = &PlaybackSession{
		ID: "s1", ItemID: 1, Title: "Trailer One", MediaURL: "/trailer.mkv", Player: "builtin",
		Phase: "preroll",
		PreRoll: &PlaybackPreRoll{
			Index: 1, Total: 2, Title: "Trailer One", Kind: "trailer",
			Upcoming: &PlaybackClip{Source: "local", ID: "2", Title: "Secret Movie", Kind: "movie"},
		},
	}
	code, body = do(t, "GET", s.URL()+"api/playback/sessions/s1", "", nil)
	if code != 200 || !strings.Contains(body, `"phase":"preroll"`) || !strings.Contains(body, "Secret Movie") {
		t.Fatalf("local session preroll = %d %s", code, body)
	}
}

func TestSkipPreRollEndpoint(t *testing.T) {
	s, b := startTest(t)
	b.playSessionRes = &PlaybackSession{ID: "s1", ItemID: 1, Title: "Movie 1", MediaURL: "/m1.mkv", Player: "builtin"}
	code, body := do(t, "POST", s.URL()+"api/playback/sessions/s1/skip-preroll", `{}`, jsonHdr)
	if code != 200 || !strings.Contains(body, `"media_url":"/m1.mkv"`) {
		t.Fatalf("skip-preroll: %d %s", code, body)
	}
	if b.playSkipPreRollID != "s1" {
		t.Fatalf("skip-preroll backend id = %q", b.playSkipPreRollID)
	}
	// Unknown session maps to 404.
	b.playSkipPreRollErr = ErrPlaybackSessionNotFound
	code, body = do(t, "POST", s.URL()+"api/playback/sessions/missing/skip-preroll", `{}`, jsonHdr)
	if code != 404 {
		t.Fatalf("missing skip-preroll: %d %s", code, body)
	}
	// LAN does not expose the local playback route.
	lan, _ := newStreamLANServer(t, LANOptions{Token: "secret"}, nil)
	lcode, _, _ := lanStreamRequest(t, lan.URL+"/api/playback/sessions/s1/skip-preroll", "POST", "secret", `{}`, "")
	if lcode != 404 {
		t.Fatalf("LAN skip-preroll route = %d, want 404", lcode)
	}
}

func TestCinemaClipEndpoints(t *testing.T) {
	s, b := startTest(t)
	b.cinemaClips = []scrape.CinemaClip{
		{ID: 1, ItemID: 5, Path: "/media/clip.mkv", ClipKind: "trailer", Title: "Trailer", DurationSeconds: 42},
	}
	code, body := do(t, "GET", s.URL()+"api/cinema/clips", "", nil)
	if code != 200 || !strings.Contains(body, "Trailer") || !strings.Contains(body, `"total":1`) {
		t.Fatalf("list clips: %d %s", code, body)
	}
	code, body = do(t, "PATCH", s.URL()+"api/cinema/clips/1", `{"adult":true,"private":false}`, jsonHdr)
	if code != 200 || len(b.cinemaClipUpdated) != 1 || b.cinemaClipUpdated[0] != 1 ||
		b.cinemaClipFlags.adult == nil || !*b.cinemaClipFlags.adult ||
		b.cinemaClipFlags.private == nil || *b.cinemaClipFlags.private {
		t.Fatalf("patch clip: %d %s flags=%+v", code, body, b.cinemaClipFlags)
	}
	code, body = do(t, "DELETE", s.URL()+"api/cinema/clips/1", "", nil)
	if code != 200 || b.cinemaDeleted != 1 {
		t.Fatalf("delete clip: %d %s deleted=%d", code, body, b.cinemaDeleted)
	}
	b.cinemaClipErr = scrape.ErrCinemaClipNotFound
	code, body = do(t, "POST", s.URL()+"api/cinema/clips/rescan", `{}`, jsonHdr)
	if code != 422 {
		t.Fatalf("rescan error: %d %s", code, body)
	}
	b.cinemaClipErr = nil
	code, body = do(t, "POST", s.URL()+"api/cinema/clips/rescan", `{}`, jsonHdr)
	if code != 200 || b.cinemaRescans != 1 {
		t.Fatalf("rescan: %d %s rescans=%d", code, body, b.cinemaRescans)
	}
	// LAN listener must not expose the local clip management routes.
	lan, _ := newStreamLANServer(t, LANOptions{Token: "secret"}, nil)
	lcode, _, _ := lanStreamRequest(t, lan.URL+"/api/cinema/clips", "GET", "secret", "", "")
	if lcode != 404 {
		t.Fatalf("LAN clips route = %d, want 404", lcode)
	}
}
