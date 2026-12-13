package ui

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"testing"

	"github.com/EasyTidy/MeowFlix/pkg/mediaserver"
	"github.com/EasyTidy/MeowFlix/pkg/playback"
	"github.com/EasyTidy/MeowFlix/pkg/remote"
	"github.com/EasyTidy/MeowFlix/pkg/scrape"
)

var jsonHdr = map[string]string{"Content-Type": "application/json"}

type agentPlayBackend struct {
	libBackend
}

func agentPlayFixture(t *testing.T) (*Server, *agentPlayBackend) {
	t.Helper()
	b := &agentPlayBackend{
		libBackend: libBackend{
			fakeBackend: fakeBackend{
				path:       t.TempDir() + "/meowflix.yaml",
				playbackOn: true,
			},
			lib: fakeLib{items: map[string]mediaserver.LibraryItem{
				"em1": {ID: "em1", Name: "Emby Movie", Type: "Movie"},
			}},
			pl: &fakePlayer{},
		},
	}
	b.local = agentLib{items: []scrape.Item{
		{ID: 1, Kind: scrape.KindMovie, Title: "电影", Paths: []string{"/fake/1.mkv"}},
		{ID: 2, Kind: scrape.KindMovie, Title: "无文件"},
	}}
	s, err := Start("127.0.0.1:0", b, NewAuth(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	jar, _ := cookiejar.New(nil)
	client = &http.Client{Jar: jar}
	if code, _ := do(t, "GET", s.LoginURL(), "", nil); code != 200 {
		t.Fatalf("login: %d", code)
	}
	return s, b
}

func TestAgentPlaybackSwitchAndBusy(t *testing.T) {
	s, b := agentPlayFixture(t)

	// Switch off -> 403 playback_disabled on both write endpoints.
	b.playbackOn = false
	code, body := do(t, "POST", s.URL()+"api/agent/play", `{"source":"local","id":"1"}`, jsonHdr)
	if code != 403 || !strings.Contains(body, `"code":"playback_disabled"`) {
		t.Fatalf("disabled play: %d %s", code, body)
	}
	code, body = do(t, "POST", s.URL()+"api/agent/playback", `{"command":"pause"}`, jsonHdr)
	if code != 403 || !strings.Contains(body, `"code":"playback_disabled"`) {
		t.Fatalf("disabled control: %d %s", code, body)
	}

	b.playbackOn = true
	// Unknown local id -> 400 not_playable.
	code, body = do(t, "POST", s.URL()+"api/agent/play", `{"source":"local","id":"999"}`, jsonHdr)
	if code != 400 || !strings.Contains(body, `"code":"not_playable"`) {
		t.Fatalf("unknown id: %d %s", code, body)
	}
	// Local item with no playable file -> 400 not_playable.
	code, body = do(t, "POST", s.URL()+"api/agent/play", `{"source":"local","id":"2"}`, jsonHdr)
	if code != 400 || !strings.Contains(body, `"code":"not_playable"`) {
		t.Fatalf("no file: %d %s", code, body)
	}

	// Something is playing (cast session) -> 409 playback_busy with snapshot.
	b.pl.now = &playback.NowPlaying{ItemID: "cur", Title: "正在播放"}
	code, body = do(t, "POST", s.URL()+"api/agent/play", `{"source":"local","id":"1"}`, jsonHdr)
	if code != 409 || !strings.Contains(body, `"code":"playback_busy"`) || !strings.Contains(body, `"now_playing"`) {
		t.Fatalf("busy: %d %s", code, body)
	}

	// replace=true succeeds despite busy, returns a now_playing snapshot.
	code, body = do(t, "POST", s.URL()+"api/agent/play", `{"source":"local","id":"1","replace":true}`, jsonHdr)
	if code != 200 || !strings.Contains(body, `"playing"`) {
		t.Fatalf("replace: %d %s", code, body)
	}
}

func TestAgentControlWhitelistAndSeek(t *testing.T) {
	s, b := agentPlayFixture(t)
	b.pl.now = &playback.NowPlaying{ItemID: "cur", Title: "正在播放", Player: "mpv"}

	// Five whitelisted commands pass through the cast route.
	for _, cmd := range []string{"pause", "resume", "play_pause", "stop"} {
		code, body := do(t, "POST", s.URL()+"api/agent/playback", `{"command":"`+cmd+`"}`, jsonHdr)
		if code != 200 || !strings.Contains(body, `"playing"`) {
			t.Fatalf("control %s: %d %s", cmd, code, body)
		}
	}
	// A sixth, non-whitelisted command is rejected.
	code, body := do(t, "POST", s.URL()+"api/agent/playback", `{"command":"next_track"}`, jsonHdr)
	if code != 400 || !strings.Contains(body, `"code":"bad_request"`) {
		t.Fatalf("non-whitelist: %d %s", code, body)
	}
	// seek needs a non-negative position, converted to 100ns ticks.
	code, body = do(t, "POST", s.URL()+"api/agent/playback", `{"command":"seek"}`, jsonHdr)
	if code != 400 || !strings.Contains(body, `"code":"bad_request"`) {
		t.Fatalf("seek missing position: %d %s", code, body)
	}
	code, body = do(t, "POST", s.URL()+"api/agent/playback", `{"command":"seek","position":120}`, jsonHdr)
	if code != 200 || b.pl.lastCmd != remote.StateSeek || b.pl.lastAt != 120*10_000_000 {
		t.Fatalf("seek ticks: %d %s cmd=%s ticks=%d", code, body, b.pl.lastCmd, b.pl.lastAt)
	}
}

func TestAgentControlNothingPlaying(t *testing.T) {
	s, _ := agentPlayFixture(t)
	code, body := do(t, "POST", s.URL()+"api/agent/playback", `{"command":"pause"}`, jsonHdr)
	if code != 409 || !strings.Contains(body, `"code":"nothing_playing"`) || !strings.Contains(body, `"now_playing"`) {
		t.Fatalf("nothing playing: %d %s", code, body)
	}
}
