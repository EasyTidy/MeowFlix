package app

import (
	"errors"
	"os"
	"testing"

	"github.com/EasyTidy/MeowFlix/internal/config"
)

func TestSelectCastPlayer(t *testing.T) {
	lookup := func(path string) (string, error) {
		if path == "stale" {
			return "", errors.New("missing")
		}
		return path, nil
	}
	for _, tc := range []struct {
		mode  string
		paths map[string]string
		want  string
	}{
		{"auto", nil, ""}, {"auto", map[string]string{"vlc": "v"}, "vlc"},
		{"auto", map[string]string{"potplayer": "p"}, "potplayer"},
		{"auto", map[string]string{"mpv": "m", "vlc": "v", "potplayer": "p"}, "mpv"},
		{"auto", map[string]string{"mpc-hc": "c", "potplayer": "p"}, "mpc-hc"},
		{"vlc", map[string]string{"mpv": "m"}, ""},
		{"", map[string]string{"vlc": "v"}, "mpv"},
	} {
		cfg := config.Default().Players
		cfg.Cast = tc.mode
		got, _, available := selectCastPlayer(cfg, tc.paths, lookup)
		if got != tc.want || available != (tc.want != "") || len(cfg.Exe) != 0 {
			t.Fatalf("%+v got %q available=%v", tc, got, available)
		}
	}
	cfg := config.Default().Players
	cfg.Cast = "mpv"
	cfg.Exe["mpv"] = "stale"
	if _, _, ok := selectCastPlayer(cfg, map[string]string{"mpv": "found", "vlc": "v"}, lookup); ok {
		t.Fatal("stale manual path was overridden")
	}
}

func TestCastSessionIsolation(t *testing.T) {
	cfg := config.Default()
	cfg.Players.Cast = "auto"
	cfg.Players.ByPath = []config.PlayerByPath{{Player: "potplayer", Match: []string{"special"}}}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	a := New(cfg, nil, t.TempDir())
	a.RefreshCastPlayers(map[string]string{"vlc": exe})
	a.castConnection(1, true)
	selector, first := a.beginCast(1)
	if p, ok := selector.Select("movie"); !ok || p.Name() != "vlc" {
		t.Fatal("remote did not select VLC")
	}
	if p, ok := selector.Select("special"); !ok || p.Name() != "potplayer" {
		t.Fatal("by_path lost priority")
	}
	if p, ok := a.buildPlayers().Select("movie"); !ok || p.Name() != "mpv" {
		t.Fatal("local registry changed")
	}
	_, second := a.beginCast(1)
	second("vlc", "launch")
	first("mpv", "")
	if st := a.CastStatus(); st.Result != "failed" || st.ErrorCode != "launch" || st.AttemptSeq != 2 {
		t.Fatalf("%+v", st)
	}
	a.castConnection(1, false)
	a.castConnection(2, true)
	second("vlc", "")
	if st := a.CastStatus(); st.Result != "" || st.AttemptSeq != 0 || !st.Ready {
		t.Fatalf("stale result %+v", st)
	}
	_, last := a.beginCast(2)
	last("vlc", "")
	if st := a.CastStatus(); st.Result != "started" || st.ActualPlayer != "vlc" {
		t.Fatalf("%+v", st)
	}
	a.RefreshCastPlayers(nil)
	if a.CastStatus().PlayerAvailable {
		t.Fatal("redetection did not refresh availability")
	}
	a.castConnection(2, false)
	if a.CastStatus().Ready {
		t.Fatal("stale ready after disconnect")
	}
}
