// Package app wires the pieces together and owns the process lifecycle.
package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"runtime/debug"
	"sync"
	"sync/atomic"
	"time"

	"github.com/EasyTidy/MeowFlix/internal/config"
	"github.com/EasyTidy/MeowFlix/pkg/mediaserver"
	"github.com/EasyTidy/MeowFlix/pkg/mediaserver/emby"
	"github.com/EasyTidy/MeowFlix/pkg/openlist"
	"github.com/EasyTidy/MeowFlix/pkg/playback"
	"github.com/EasyTidy/MeowFlix/pkg/player"
	"github.com/EasyTidy/MeowFlix/pkg/player/generic"
	"github.com/EasyTidy/MeowFlix/pkg/player/mpc"
	"github.com/EasyTidy/MeowFlix/pkg/player/mpv"
	"github.com/EasyTidy/MeowFlix/pkg/player/potplayer"
	"github.com/EasyTidy/MeowFlix/pkg/player/vlc"
	"github.com/EasyTidy/MeowFlix/pkg/remote"
	"github.com/EasyTidy/MeowFlix/pkg/resolver"
	"github.com/EasyTidy/MeowFlix/pkg/skip"
)

// App holds the assembled application dependencies.
type App struct {
	cfg      *config.Config
	log      *slog.Logger
	stateDir string
	ctrl     atomic.Pointer[playback.Controller]
	client   atomic.Pointer[emby.Client]
	players  atomic.Pointer[player.MapRegistry]
	cast     castState
	plugin   atomic.Value // pluginStatus

	localMu   sync.Mutex
	localSess *localSession

	// localPoll overrides the local progress poll interval (tests only).
	localPoll time.Duration

	// skipResolver is injected by the daemon to resolve cast skip markers.
	skipResolver playback.SkipResolver
	// observer is injected by the daemon for Emby library local watch history.
	observer playback.PlaybackObserver
}

// pluginStatus is the state of the optional Emby casting plugin, shown in
// the settings page. Local playback does not depend on it.
type pluginStatus struct {
	enabled bool
	state   string // starting | disabled | connecting | connected | error
	err     string
}

// localSession is one local-library playback (no Emby reporting).
type localSession struct {
	cancel context.CancelFunc
	handle player.Handle
	itemID string
	title  string
	player string

	mu      sync.Mutex
	pos     float64
	dur     float64
	paused  bool
	tracker *skip.Tracker
}

// PlayOptions carries optional per-playback features such as skip markers.
type PlayOptions struct {
	Tracker *skip.Tracker
	// HdrPassthrough plays with the external mpv HDR flags.
	HdrPassthrough bool
}

// PlayLocal plays a file from the local scraped library on this machine's
// player. It reports progress to onProgress (every few seconds and once at
// the end); the caller stores it.
func (a *App) PlayLocal(itemID string, paths []string, title string, startSec float64, audioTrack int,
	onProgress func(pos, dur float64), onDone func(pos, dur float64)) error {
	return a.PlayLocalWithOptions(itemID, paths, title, startSec, audioTrack, PlayOptions{}, onProgress, onDone)
}

// PlayLocalWithOptions is PlayLocal with optional skip-marker support.
func (a *App) PlayLocalWithOptions(itemID string, paths []string, title string, startSec float64, audioTrack int,
	opts PlayOptions, onProgress func(pos, dur float64), onDone func(pos, dur float64)) error {
	if len(paths) == 0 {
		return errors.New("no file to play")
	}
	reg := a.players.Load()
	if reg == nil {
		return ErrNotConnected
	}
	var pl player.Player
	var ok bool
	if opts.HdrPassthrough {
		pl, ok = reg.Get("mpv")
	}
	if !ok {
		pl, ok = reg.Select(paths[0])
	}
	if !ok {
		return fmt.Errorf("no player configured for %s", paths[0])
	}
	a.StopLocal()
	ctx, cancel := context.WithCancel(context.Background())
	h, err := pl.Start(ctx, player.PlayRequest{
		MediaPath: paths[0], StartSec: startSec, AudioIndex: audioTrack, Title: title,
		HdrPassthrough: opts.HdrPassthrough,
	})
	if err != nil {
		cancel()
		return err
	}
	sess := &localSession{cancel: cancel, handle: h, itemID: itemID, title: title, player: pl.Name(), pos: startSec, tracker: opts.Tracker}
	a.localMu.Lock()
	a.localSess = sess
	a.localMu.Unlock()

	exited := make(chan struct{})
	a.safeGo("local player wait", func() {
		_, _ = h.Wait()
		close(exited)
	})
	a.safeGo("local progress", func() {
		var lastPos, lastDur float64
		report := func() {
			if pos, dur, ok := h.Progress(); ok {
				lastPos, lastDur = pos, dur
				sess.mu.Lock()
				sess.pos, sess.dur = pos, dur
				sess.mu.Unlock()
				if onProgress != nil {
					onProgress(pos, dur)
				}
			}
		}
		finish := func() {
			if onDone != nil {
				onDone(lastPos, lastDur)
			}
		}
		interval := a.localPollEvery()
		ticker := time.NewTimer(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				report()
				a.clearLocal(sess) // before onDone: the bar hides at once
				finish()
				return
			case <-exited:
				report()
				a.clearLocal(sess)
				finish()
				return
			case <-ticker.C:
				report()
				interval = a.localPollEvery()
				if opts.Tracker != nil {
					sess.mu.Lock()
					pos, dur := sess.pos, sess.dur
					sess.mu.Unlock()
					if d := opts.Tracker.Observe(pos, dur); d.Kind != "" {
						applyLocalSkip(sess, d)
					}
					if opts.Tracker.FastPoll(pos) {
						fast := time.Second
						if interval > fast {
							interval = fast
						}
					}
				}
				ticker.Reset(interval)
			}
		}
	})
	return nil
}

// LocalNowPlaying describes local-library playback for the now-playing bar, or
// nil when nothing is playing locally.
func (a *App) LocalNowPlaying() *playback.NowPlaying {
	a.localMu.Lock()
	sess := a.localSess
	a.localMu.Unlock()
	if sess == nil {
		return nil
	}
	sess.mu.Lock()
	paused := sess.paused
	sess.mu.Unlock()
	// Prefer the player's own state: pausing with mpv/VLC's hotkeys must show
	// up in the shell instead of being overwritten by the last command.
	if p, ok := sess.handle.Paused(); ok {
		paused = p
	}
	sess.mu.Lock()
	defer sess.mu.Unlock()
	np := &playback.NowPlaying{
		ItemID:   sess.itemID,
		Title:    sess.title,
		Player:   sess.player,
		Position: sess.pos,
		Duration: sess.dur,
		Paused:   paused,
	}
	if sess.tracker != nil && sess.tracker.Markers().HasAny() {
		st := sess.tracker.Markers().Status(sess.tracker.Active(sess.pos))
		np.Skip = &st
	}
	return np
}

// localPollEvery is the local progress poll interval (5s by default).
func (a *App) localPollEvery() time.Duration {
	if a.localPoll > 0 {
		return a.localPoll
	}
	return 5 * time.Second
}

// applyLocalSkip seeks the local player and shows the skip notice.
func applyLocalSkip(sess *localSession, d skip.Decision) {
	_ = sess.handle.Control(player.Control{Cmd: player.CtrlSeekAbsolute, SeekSec: d.SeekTo})
	if d.Notify != "" {
		_ = sess.handle.Control(player.Control{Cmd: player.CtrlDisplayMsg, Text: d.Notify, TimeoutMs: 2000})
	}
	sess.mu.Lock()
	sess.pos = d.SeekTo
	sess.mu.Unlock()
}

// LocalSkip performs a manual skip on local-library playback. It returns an
// error when nothing is playing locally or the marker is missing.
func (a *App) LocalSkip(kind skip.Kind) error {
	a.localMu.Lock()
	sess := a.localSess
	a.localMu.Unlock()
	if sess == nil {
		return errors.New("nothing is playing locally")
	}
	if sess.tracker == nil {
		return errors.New("no skip markers for the current playback")
	}
	_, dur, ok := sess.handle.Progress()
	if !ok {
		sess.mu.Lock()
		dur = sess.dur
		sess.mu.Unlock()
	}
	d, ok := sess.tracker.Manual(kind, dur)
	if !ok {
		return fmt.Errorf("no %s marker for the current playback", kind)
	}
	applyLocalSkip(sess, d)
	return nil
}

// LocalPlaystate applies a transport command to local-library playback.
// command is PlayPause | Pause | Resume | Stop | Seek; position is seconds for
// Seek.
func (a *App) LocalPlaystate(command string, position float64) error {
	a.localMu.Lock()
	sess := a.localSess
	a.localMu.Unlock()
	if sess == nil {
		return errors.New("nothing is playing locally")
	}
	switch command {
	case "PlayPause":
		// Ask the player first; a pause made with its own hotkeys would make
		// an optimistic toggle send the opposite command.
		sess.mu.Lock()
		paused := sess.paused
		sess.mu.Unlock()
		if p, ok := sess.handle.Paused(); ok {
			paused = p
		}
		cmd := player.CtrlPause
		if paused {
			cmd = player.CtrlUnpause
		}
		if err := sess.handle.Control(player.Control{Cmd: cmd}); err != nil {
			return err
		}
		sess.mu.Lock()
		sess.paused = !paused
		sess.mu.Unlock()
		return nil
	case "Pause":
		if err := sess.handle.Control(player.Control{Cmd: player.CtrlPause}); err != nil {
			return err
		}
		sess.mu.Lock()
		sess.paused = true
		sess.mu.Unlock()
		return nil
	case "Resume":
		if err := sess.handle.Control(player.Control{Cmd: player.CtrlUnpause}); err != nil {
			return err
		}
		sess.mu.Lock()
		sess.paused = false
		sess.mu.Unlock()
		return nil
	case "Stop":
		a.StopLocal()
		return nil
	case "Seek":
		if position < 0 {
			position = 0
		}
		sess.mu.Lock()
		sess.pos = position
		sess.mu.Unlock()
		return sess.handle.Control(player.Control{Cmd: player.CtrlSeekAbsolute, SeekSec: position})
	}
	return fmt.Errorf("unsupported local playstate command %q", command)
}

// safeGo runs fn in a goroutine, turning a panic into a log line instead of
// taking down the daemon.
func (a *App) safeGo(task string, fn func()) {
	go func() {
		defer func() {
			if r := recover(); r != nil {
				a.log.Error("background task panicked", slog.String("task", task),
					slog.Any("panic", r), slog.String("stack", string(debug.Stack())))
			}
		}()
		fn()
	}()
}

// StopLocal stops local-library playback, if any.
func (a *App) StopLocal() {
	a.localMu.Lock()
	sess := a.localSess
	a.localSess = nil
	a.localMu.Unlock()
	if sess != nil {
		sess.cancel()
		if sess.handle != nil {
			_ = sess.handle.Control(player.Control{Cmd: player.CtrlStop})
		}
	}
}

func (a *App) clearLocal(sess *localSession) {
	a.localMu.Lock()
	if a.localSess == sess {
		a.localSess = nil
	}
	a.localMu.Unlock()
}

// ErrNotConnected means the app has not (yet) authenticated with the server.
var ErrNotConnected = errors.New("not connected to the media server")

// Library returns the library browser once authenticated, or nil.
func (a *App) Library() mediaserver.Browser {
	if c := a.client.Load(); c != nil {
		return c
	}
	return nil
}

// UserState writes favorites / played flags through the authenticated client.
func (a *App) UserState() mediaserver.UserState {
	if c := a.client.Load(); c != nil {
		return c
	}
	return nil
}

// Play casts a queue to the local player, like "Play On" from the web client.
func (a *App) Play(itemIDs []string, startIndex int, startTicks int64) error {
	c := a.ctrl.Load()
	if c == nil {
		return ErrNotConnected
	}
	return c.Play(&remote.PlayRequest{
		ItemIDs: itemIDs, StartIndex: startIndex, StartPositionTick: startTicks, Command: remote.PlayNow,
	})
}

// Playstate applies a transport command to local playback.
func (a *App) Playstate(cmd remote.PlaystateCommand) error {
	return a.PlaystateAt(cmd, 0)
}

// PlaystateAt applies a transport command with an explicit seek position in
// 100ns ticks; non-seek commands ignore seekTicks.
func (a *App) PlaystateAt(cmd remote.PlaystateCommand, seekTicks int64) error {
	c := a.ctrl.Load()
	if c == nil {
		return ErrNotConnected
	}
	return c.PlaystateAt(cmd, seekTicks)
}

// NowPlaying describes local playback, or nil when idle.
func (a *App) NowPlaying() *playback.NowPlaying {
	if c := a.ctrl.Load(); c != nil {
		return c.NowPlaying()
	}
	return nil
}

// Playing reports whether anything is playing, including local-library
// playback that is not reported to a media server. A config change must not
// kill a local movie just because no cast session is active.
func (a *App) Playing() bool {
	if c := a.ctrl.Load(); c != nil && c.Active() {
		return true
	}
	a.localMu.Lock()
	defer a.localMu.Unlock()
	return a.localSess != nil
}

// SetSkipResolver installs the skip-marker resolver for cast playback. Call
// before Run.
func (a *App) SetSkipResolver(r playback.SkipResolver) { a.skipResolver = r }

// SetPlaybackObserver installs the optional local-watch observer used for
// Emby library playback. Call before Run.
func (a *App) SetPlaybackObserver(o playback.PlaybackObserver) { a.observer = o }

// SkipActive performs a manual skip on whichever playback is active (local
// library playback first, then cast).
func (a *App) SkipActive(kind skip.Kind) error {
	if a.LocalNowPlaying() != nil {
		return a.LocalSkip(kind)
	}
	if c := a.ctrl.Load(); c != nil {
		return c.Skip(kind)
	}
	return errors.New("nothing is playing")
}

// New assembles an App from validated configuration. stateDir is where small
// persistent state (e.g. the device id) is stored; pass the config file's dir.
func New(cfg *config.Config, log *slog.Logger, stateDir string) *App {
	if stateDir == "" {
		stateDir = "."
	}
	a := &App{cfg: cfg, log: log, stateDir: filepath.Clean(stateDir)}
	a.plugin.Store(pluginStatus{enabled: cfg.Server.Enabled, state: "starting"})
	return a
}

// PluginStatus reports the optional Emby casting plugin: enabled, state
// (starting|disabled|connecting|connected|error) and the latest error.
func (a *App) PluginStatus() (bool, string, string) {
	v, _ := a.plugin.Load().(pluginStatus)
	return v.enabled, v.state, v.err
}

func (a *App) setPluginStatus(enabled bool, state, msg string) {
	a.plugin.Store(pluginStatus{enabled: enabled, state: state, err: msg})
	a.cast.changed()
}

// defaultCapabilities is what we advertise so the web client lists us under
// "Play On". SupportedCommands lists only what later milestones will implement.
func defaultCapabilities() mediaserver.Capabilities {
	return mediaserver.Capabilities{
		PlayableMediaTypes: []string{"Video", "Audio"},
		SupportedCommands: []string{
			"PlayPause", "Pause", "Unpause", "Stop", "Seek",
			"NextTrack", "PreviousTrack",
			"SetSubtitleStreamIndex", "SetAudioStreamIndex",
			"DisplayMessage", "SetVolume", "Mute", "Unmute",
		},
		SupportsMediaControl:         true,
		SupportsPersistentIdentifier: true,
	}
}

// flavorFor maps the configured server type to the emby client flavor.
func flavorFor(t config.ServerType) (emby.Flavor, error) {
	switch t {
	case config.ServerEmby:
		return emby.FlavorEmby, nil
	case config.ServerJellyfin:
		return emby.FlavorJellyfin, nil
	default:
		return 0, fmt.Errorf("server type %q not yet supported for remote sessions", t)
	}
}

// Run starts the daemon and blocks until ctx is cancelled.
//
// M3: authenticate, announce capabilities and open the remote WebSocket session
// so the client appears under "Play On", then consume inbound commands. Later
// milestones (M4/M5) replace the log-only consumer with resolve + play + report.
// castRetryDelay is how long the app waits before retrying a failed Emby
// session. Players stay available for local playback while it retries.
const castRetryDelay = 15 * time.Second

// Run starts the daemon and blocks until ctx is cancelled.
//
// The local player registry is built first, so the local library can play
// even when the Emby plugin is disabled or cannot connect. The Emby casting
// plugin then connects in the background and retries on failure.
func (a *App) Run(ctx context.Context) error {
	a.log.Info("MeowFlix starting",
		slog.String("server_type", string(a.cfg.Server.Type)),
		slog.String("device_name", a.cfg.Server.DeviceName),
		slog.Bool("emby_enabled", a.cfg.Server.Enabled),
	)

	players := a.buildPlayers()
	a.players.Store(players)
	defer a.players.Store(nil)
	defer a.StopLocal()

	if !a.cfg.Server.Enabled {
		a.log.Info("Emby casting plugin disabled; local library only")
		a.setPluginStatus(false, "disabled", "")
		<-ctx.Done()
		a.log.Info("MeowFlix shutting down")
		return nil
	}

	for {
		if ctx.Err() != nil {
			a.log.Info("MeowFlix shutting down")
			return nil
		}
		a.setPluginStatus(true, "connecting", "")
		err := a.runRemote(ctx)
		if ctx.Err() != nil {
			a.log.Info("MeowFlix shutting down")
			return nil
		}
		msg := "cast session ended"
		if err != nil {
			msg = err.Error()
		}
		a.setPluginStatus(true, "error", msg)
		a.log.Error("cast session failed; retrying",
			slog.String("err", msg), slog.Duration("in", castRetryDelay))
		select {
		case <-ctx.Done():
			a.log.Info("MeowFlix shutting down")
			return nil
		case <-time.After(castRetryDelay):
		}
	}
}

// runRemote authenticates with the media server and runs the remote-cast
// session until it fails or ctx is cancelled. The player registry is owned by
// Run and stays available for local playback.
func (a *App) runRemote(ctx context.Context) error {
	flavor, err := flavorFor(a.cfg.Server.Type)
	if err != nil {
		return err
	}
	deviceID := stableDeviceID(a.stateDir)

	client := emby.New(emby.Options{
		Address:       a.cfg.Server.Address,
		Username:      a.cfg.Server.Username,
		Password:      a.cfg.Server.Password,
		APIKey:        a.cfg.Server.APIKey,
		DeviceName:    a.cfg.Server.DeviceName,
		DeviceID:      deviceID,
		Flavor:        flavor,
		SkipTLSVerify: a.cfg.Server.SkipTLSVerify,
	})

	if err := client.Authenticate(ctx); err != nil {
		return err
	}
	a.log.Info("authenticated", slog.String("device_id", deviceID))
	a.client.Store(client)
	a.setPluginStatus(true, "connected", "")
	defer a.client.Store(nil)

	players := a.players.Load()
	if players == nil {
		return errors.New("player registry unavailable")
	}
	controller := playback.New(playback.Options{
		Server:        client,
		Resolver:      resolver.New(),
		Players:       players,
		Openlist:      a.buildOpenlist(),
		ResolverCfg:   a.resolverConfig(),
		DeviceID:      deviceID,
		Logger:        a.log,
		SkipResolver:  a.skipResolver,
		SkipAutoIntro: a.cfg.Playback.Skip.AutoIntroOn(),
		SkipAutoOutro: a.cfg.Playback.Skip.AutoOutroOn(),
		Observer:      a.observer,
		BeginCast:     a.beginCast,
	})
	a.ctrl.Store(controller)
	defer a.ctrl.Store(nil)

	session := client.NewSession(a.log, defaultCapabilities())
	session.SetConnectionObserver(a.castConnection)
	consumed := make(chan struct{})
	a.safeGo("cast consumer", func() {
		defer close(consumed)
		controller.Consume(ctx, session.Commands())
	})

	err = session.Run(ctx)
	<-consumed
	if err != nil {
		return fmt.Errorf("run: %w", err)
	}
	return errors.New("cast session ended")
}

// buildPlayers constructs the player registry from configuration. mpv is the
// first-class driver (full remote control); vlc and potplayer are also
// registered for by_path / default selection.
func (a *App) buildPlayers() *player.MapRegistry {
	// "builtin" is the Flutter shell's embedded player; external callers
	// (CLI, MCP, web settings, and the session fallback) still need a real
	// external player, so the registry falls back to mpv for that value.
	def := a.cfg.Players.Default
	if def == "builtin" {
		def = "mpv"
	}
	return a.playerRegistry(def, a.cfg.Players.Exe)
}

func (a *App) playerRegistry(def string, exePaths map[string]string) *player.MapRegistry {
	fsArgs := a.fullscreenArgs()
	players := []player.Player{
		mpv.New(mpv.Options{ExePath: exePaths["mpv"], ExtraArgs: fsArgs["mpv"]}),
		vlc.New(vlc.Options{ExePath: exePaths["vlc"], ExtraArgs: fsArgs["vlc"]}),
		potplayer.New(potplayer.Options{ExePath: exePaths["potplayer"], ExtraArgs: fsArgs["potplayer"]}),
		mpc.New(mpc.Options{ExePath: exePaths["mpc-hc"], ExtraArgs: fsArgs["mpc-hc"]}),
	}
	// A generic launch-only driver for any other configured executable.
	if exe := exePaths["generic"]; exe != "" {
		players = append(players, generic.New(generic.Options{ExePath: exe, ExtraArgs: fsArgs["generic"]}))
	}
	byPath := make([]player.PathRule, 0, len(a.cfg.Players.ByPath))
	for _, r := range a.cfg.Players.ByPath {
		byPath = append(byPath, player.PathRule{Player: r.Player, Match: r.Match})
	}
	return player.NewRegistry(players, def, byPath)
}

// fullscreenArgs returns the fullscreen CLI argument for each player type
// when players.fullscreen is enabled, or nil otherwise.
func (a *App) fullscreenArgs() map[string][]string {
	if !a.cfg.Players.Fullscreen {
		return nil
	}
	return map[string][]string{
		"mpv":       {"--fs"},
		"vlc":       {"-f"},
		"mpc-hc":    {"/fullscreen"},
		"potplayer": {"/fullscreen"},
	}
}

// buildOpenlist constructs the openlist client when configured, else nil.
func (a *App) buildOpenlist() *openlist.Client {
	if a.cfg.Openlist.Host == "" {
		return nil
	}
	a.log.Info("openlist enabled", slog.String("host", a.cfg.Openlist.Host))
	return openlist.New(openlist.Options{
		Host:          a.cfg.Openlist.Host,
		Token:         a.cfg.Openlist.Token,
		SkipTLSVerify: a.cfg.Server.SkipTLSVerify,
	})
}

// resolverConfig maps the app config into the resolver's decoupled config.
func (a *App) resolverConfig() resolver.Config {
	maps := make([]resolver.PathMap, 0, len(a.cfg.Playback.PathMaps))
	for _, m := range a.cfg.Playback.PathMaps {
		maps = append(maps, resolver.PathMap{Src: m.Src, Dst: m.Dst})
	}
	olMaps := make([]resolver.PathMap, 0, len(a.cfg.Openlist.PathMaps))
	for _, m := range a.cfg.Openlist.PathMaps {
		olMaps = append(olMaps, resolver.PathMap{Src: m.Src, Dst: m.Dst})
	}
	return resolver.Config{
		PathMaps:          maps,
		ForceDiskPrefixes: a.cfg.Playback.ForceDiskPrefixes,
		DirectURLHosts:    a.cfg.Playback.DirectURLHosts,
		PathCheck:         a.cfg.Playback.PathCheck,
		VersionPrefer:     a.cfg.Version.Prefer,
		SubtitlePriority:  a.cfg.Subtitle.Priority,
		OpenlistEnabled:   a.cfg.Openlist.Host != "",
		OpenlistPathMaps:  olMaps,
	}
}
