package app

import (
	"maps"
	"os/exec"
	"sync"

	"github.com/EasyTidy/MeowFlix/internal/config"
	"github.com/EasyTidy/MeowFlix/pkg/playback"
)

// CastStatus never includes credentials, executable paths or playback URLs.
// Ready means capabilities were registered and the socket is connected.
type CastStatus struct {
	SessionID       uint64 `json:"session_id"`
	Ready           bool   `json:"ready"`
	DeviceName      string `json:"device_name"`
	Player          string `json:"player"`
	PlayerAvailable bool   `json:"player_available"`
	AttemptSeq      uint64 `json:"attempt_seq"`
	Result          string `json:"result,omitempty"`
	ActualPlayer    string `json:"actual_player,omitempty"`
	ErrorCode       string `json:"error_code,omitempty"`
}

type castState struct {
	mu      sync.Mutex
	status  CastStatus
	players playback.PlayerSelector
	notify  func()
}

func (a *App) CastStatus() *CastStatus {
	if a == nil {
		return nil
	}
	a.cast.mu.Lock()
	defer a.cast.mu.Unlock()
	snapshot := a.cast.status
	return &snapshot
}

// SetCastNotifier must be called before Run. Notifications are coalesced by
// the daemon; the playback goroutine never waits for SSE or database reads.
func (a *App) SetCastNotifier(f func()) { a.cast.notify = f }
func (c *castState) changed() {
	if c.notify != nil {
		c.notify()
	}
}

// selectCastPlayer only modifies a copy. A configured path takes precedence
// over detection, including when it is stale: never replace it behind the user's back.
func selectCastPlayer(cfg config.PlayersConfig, detected map[string]string, lookup func(string) (string, error)) (string, map[string]string, bool) {
	if cfg.Cast == "" {
		name := cfg.Default
		if name == "builtin" {
			name = "mpv"
		}
		exe := cfg.Exe[name]
		if exe == "" {
			exe = map[string]string{"mpv": "mpv", "vlc": "vlc", "mpc-hc": "mpc-hc64.exe", "potplayer": "PotPlayerMini64.exe"}[name]
		}
		_, err := lookup(exe)
		return name, cfg.Exe, exe != "" && err == nil
	}
	paths := maps.Clone(cfg.Exe)
	if paths == nil {
		paths = make(map[string]string)
	}
	selected := ""
	for _, name := range []string{"mpv", "vlc", "mpc-hc", "potplayer"} {
		path := paths[name]
		if path == "" {
			path = detected[name]
		}
		if path == "" {
			continue
		}
		resolved, err := lookup(path)
		if err != nil {
			continue
		}
		paths[name] = resolved
		if selected == "" && (cfg.Cast == "auto" || cfg.Cast == name) {
			selected = name
		}
	}
	return selected, paths, selected != ""
}

// RefreshCastPlayers affects future remote queues only. Local callers keep
// their shared registry, and ongoing queues retain the policy they started with.
func (a *App) RefreshCastPlayers(detected map[string]string) {
	name, paths, available := selectCastPlayer(a.cfg.Players, detected, exec.LookPath)
	var selector playback.PlayerSelector
	if a.cfg.Players.Cast != "" {
		selector = a.playerRegistry(name, paths)
	}
	a.cast.mu.Lock()
	a.cast.players = selector
	st := &a.cast.status
	st.DeviceName = a.cfg.Server.DeviceName
	st.Player, st.PlayerAvailable = name, available
	if !available && a.cfg.Players.Cast != "auto" && a.cfg.Players.Cast != "" {
		st.Player = a.cfg.Players.Cast
	}
	a.cast.mu.Unlock()
	a.cast.changed()
}

func (a *App) castConnection(id uint64, ready bool) {
	c := &a.cast
	c.mu.Lock()
	st := &c.status
	if ready || st.SessionID == id {
		st.SessionID, st.Ready = id, ready
		st.AttemptSeq = 0
		st.Result, st.ActualPlayer, st.ErrorCode = "", "", ""
	}
	c.mu.Unlock()
	c.changed()
}

func (a *App) beginCast(id uint64) (playback.PlayerSelector, func(string, string)) {
	c := &a.cast
	c.mu.Lock()
	players := c.players
	st := &c.status
	if !st.Ready || st.SessionID != id {
		c.mu.Unlock()
		return players, nil
	}
	st.AttemptSeq++
	seq := st.AttemptSeq
	st.Result, st.ActualPlayer, st.ErrorCode = "starting", "", ""
	c.mu.Unlock()
	c.changed()
	return players, func(driver, code string) {
		c.mu.Lock()
		if !st.Ready || st.SessionID != id || st.AttemptSeq != seq {
			c.mu.Unlock()
			return
		}
		st.Result = "started"
		if code != "" {
			st.Result = "failed"
		}
		st.ActualPlayer, st.ErrorCode = driver, code
		c.mu.Unlock()
		c.changed()
	}
}
