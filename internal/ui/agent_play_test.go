package ui

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"testing"

	"github.com/EasyTidy/MeowFlix/internal/agent"
	"github.com/EasyTidy/MeowFlix/internal/i18n"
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

// When no external local player is configured (the built-in player cannot be
// started by MCP), the agent gets an actionable hint instead of a bare
// not_playable error.
func TestAgentLocalPlayPlayerNotConfiguredHint(t *testing.T) {
	s, b := agentPlayFixture(t)
	b.localPlayErr = &agent.PlayerNotConfiguredError{
		Player: "mpv",
		Msg:    i18n.Errorf(i18n.KeyPlayerNotFound, "mpv"),
	}
	code, body := do(t, "POST", s.URL()+"api/agent/play", `{"source":"local","id":"1"}`, jsonHdr)
	if code != 400 || !strings.Contains(body, `"code":"player_not_configured"`) {
		t.Fatalf("player_not_configured: %d %s", code, body)
	}
	for _, want := range []string{"built-in player", "Settings", "Playback", "mpv", `target=\"device\"`} {
		if !strings.Contains(body, want) {
			t.Fatalf("hint missing %q: %s", want, body)
		}
	}
	if strings.Contains(body, `"code":"not_playable"`) {
		t.Fatalf("missing-player error fell back to not_playable: %s", body)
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

// TestAgentControlRoutesLocalSession: a session the cast façade does not report
// belongs to the local player, so transport commands must reach LocalPlaystate
// instead of disappearing into the cast controller.
func TestAgentControlRoutesLocalSession(t *testing.T) {
	s, b := agentPlayFixture(t)
	b.localNow = &playback.NowPlaying{ItemID: "1", Title: "电影", Position: 30, Duration: 600}

	code, body := do(t, "POST", s.URL()+"api/agent/playback", `{"command":"stop"}`, jsonHdr)
	if code != 200 {
		t.Fatalf("local stop: %d %s", code, body)
	}
	if b.localCmd != "Stop" {
		t.Fatalf("local stop reached %q, want Stop", b.localCmd)
	}
	if b.pl.lastCmd != "" {
		t.Fatalf("local stop also hit the cast controller: %q", b.pl.lastCmd)
	}
	if !strings.Contains(body, `"source":"local"`) {
		t.Fatalf("stop snapshot: %s", body)
	}

	// seek carries seconds, not ticks.
	code, body = do(t, "POST", s.URL()+"api/agent/playback", `{"command":"seek","position":95}`, jsonHdr)
	if code != 200 || b.localCmd != "Seek" || b.localPos != 95 {
		t.Fatalf("local seek: %d %s cmd=%q pos=%v", code, body, b.localCmd, b.localPos)
	}
	if b.pl.lastAt != 0 {
		t.Fatalf("local seek also hit the cast controller: ticks=%d", b.pl.lastAt)
	}
}

// TestAgentControlPrefersCast: when both exist the cast session keeps priority.
func TestAgentControlPrefersCast(t *testing.T) {
	s, b := agentPlayFixture(t)
	b.localNow = &playback.NowPlaying{ItemID: "1", Title: "电影"}
	b.pl.now = &playback.NowPlaying{ItemID: "cur", Title: "正在播放", Player: "mpv"}

	code, body := do(t, "POST", s.URL()+"api/agent/playback", `{"command":"pause"}`, jsonHdr)
	if code != 200 || b.pl.lastCmd != remote.StatePause {
		t.Fatalf("cast pause: %d %s cmd=%q", code, body, b.pl.lastCmd)
	}
	if b.localCmd != "" {
		t.Fatalf("cast pause also hit the local player: %q", b.localCmd)
	}
	if !strings.Contains(body, `"source":"emby"`) {
		t.Fatalf("cast snapshot: %s", body)
	}
}

// TestAgentNowPlayingSourceLabel: now_playing names the session it reports, so a
// local item is never described as an emby one.
func TestAgentNowPlayingSourceLabel(t *testing.T) {
	s, b := agentPlayFixture(t)

	b.localNow = &playback.NowPlaying{ItemID: "1", Title: "电影", Player: "mpv"}
	code, body := do(t, "GET", s.URL()+"api/agent/now_playing", "", nil)
	if code != 200 || !strings.Contains(body, `"source":"local"`) {
		t.Fatalf("local now_playing: %d %s", code, body)
	}

	b.pl.now = &playback.NowPlaying{ItemID: "em1", Title: "Emby Movie"}
	code, body = do(t, "GET", s.URL()+"api/agent/now_playing", "", nil)
	if code != 200 || !strings.Contains(body, `"source":"emby"`) || !strings.Contains(body, `"id":"em1"`) {
		t.Fatalf("cast now_playing: %d %s", code, body)
	}

	// Idle reports nothing playing, with no source at all.
	b.pl.now = nil
	b.localNow = nil
	code, body = do(t, "GET", s.URL()+"api/agent/now_playing", "", nil)
	if code != 200 || strings.Contains(body, `"source"`) || strings.Contains(body, `"playing":true`) {
		t.Fatalf("idle now_playing: %d %s", code, body)
	}
}
