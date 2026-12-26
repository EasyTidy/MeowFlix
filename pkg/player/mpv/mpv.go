package mpv

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/EasyTidy/MeowFlix/pkg/player"
)

// observe ids for property-change events.
const (
	obsTimePos  int64 = 1
	obsDuration int64 = 2
	obsPause    int64 = 3
)

// Player launches mpv and controls it over JSON IPC. It implements player.Player.
type Player struct {
	exePath string
	// extraArgs are appended to every launch (e.g. --profile=...); optional.
	extraArgs   []string
	dialTimeout time.Duration
}

// Options configures the mpv Player.
type Options struct {
	// ExePath is the mpv executable path. Defaults to "mpv" (found on PATH).
	ExePath string
	// ExtraArgs are appended to each launch.
	ExtraArgs []string
	// DialTimeout bounds how long to wait for mpv's IPC socket after launch.
	DialTimeout time.Duration
}

// New builds an mpv Player.
func New(opts Options) *Player {
	exe := opts.ExePath
	if exe == "" {
		exe = "mpv"
	}
	dt := opts.DialTimeout
	if dt == 0 {
		dt = 10 * time.Second
	}
	return &Player{exePath: exe, extraArgs: opts.ExtraArgs, dialTimeout: dt}
}

// Name is the registry key.
func (p *Player) Name() string { return "mpv" }

// Start launches mpv on the request's media and connects the IPC channel.
func (p *Player) Start(ctx context.Context, req player.PlayRequest) (player.Handle, error) {
	id := randomID()
	ipcArg, dialAddr := ipcServerName(id)
	args := p.startArgs(req, ipcArg)

	cmd := exec.CommandContext(ctx, p.exePath, args...)
	// A player that dies during startup explains itself on its terminal output
	// ("Failed to open ...", "Error parsing option ..."). mpv picks stdout or
	// stderr depending on what is a terminal, so capture both and keep the
	// tail: otherwise the failure reaches the log as a bare "exited".
	var output tailBuffer
	cmd.Stdout = &output
	cmd.Stderr = &output
	if err := cmd.Start(); err != nil {
		return nil, player.WrapLaunchError("mpv", err)
	}

	h := &handle{cmd: cmd, canSeek: true, done: make(chan struct{}), lastEntry: len(req.Playlist)}
	// Reap the process even if the IPC handshake never succeeds, so a failed
	// start does not leave a zombie and does not wait out the full timeout.
	go h.watch()
	conn, err := dialWithRetry(ctx, dialAddr, p.dialTimeout, h.done)
	if err != nil {
		_ = cmd.Process.Kill()
		<-h.done
		return nil, fmt.Errorf("connect mpv ipc: %w%s", err, h.startupReport(output.String()))
	}
	h.mu.Lock()
	h.ipc = newIPCClient(conn, h.onEvent)
	h.mu.Unlock()

	// Observe playback properties for progress reporting.
	obsCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = h.ipc.observeProperty(obsCtx, obsTimePos, "time-pos")
	_ = h.ipc.observeProperty(obsCtx, obsDuration, "duration")
	_ = h.ipc.observeProperty(obsCtx, obsPause, "pause")

	return h, nil
}

// startArgs builds mpv's command line. mpv's own resume is switched off so the
// position the app asks for is the only starting point: mpv keeps its own
// watch-later state (--save-position-on-quit), and without this a request that
// passes no --start ("play from the start") silently resumes wherever mpv last
// left that file, ignoring the app's progress.
func (p *Player) startArgs(req player.PlayRequest, ipcArg string) []string {
	args := []string{
		"--input-ipc-server=" + ipcArg,
		"--no-resume-playback",
		"--force-window=yes",
		"--keep-open=no",
		// A user mpv.conf with idle=yes keeps mpv running after the file
		// ends; the app decides when playback is over, so override it.
		"--idle=no",
	}
	if req.HdrPassthrough {
		args = append(args,
			"--vo=gpu-next",
			"--hwdec=auto-copy-safe",
			"--target-colorspace-hint=yes",
		)
	}
	if req.StartSec > 0 {
		args = append(args, "--start="+strconv.FormatFloat(req.StartSec, 'f', 3, 64))
	}
	if req.Title != "" {
		args = append(args, "--force-media-title="+req.Title)
	}
	if req.SubFile != "" {
		args = append(args, "--sub-file="+req.SubFile)
	}
	if req.SubIndex > 0 {
		args = append(args, "--sid="+strconv.Itoa(req.SubIndex))
	}
	if req.AudioIndex > 0 {
		args = append(args, "--aid="+strconv.Itoa(req.AudioIndex))
	}
	args = append(args, p.extraArgs...)
	args = append(args, "--", req.MediaPath)
	for _, q := range req.Playlist {
		args = append(args, q.MediaPath)
	}
	return args
}

// randomID returns a short random hex id for the IPC endpoint name.
func randomID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// tailBuffer keeps the last few KB a child process wrote, so a player that
// died during startup can say why.
type tailBuffer struct {
	mu  sync.Mutex
	buf []byte
}

const tailLimit = 2048

func (b *tailBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.buf = append(b.buf, p...)
	if len(b.buf) > tailLimit {
		b.buf = b.buf[len(b.buf)-tailLimit:]
	}
	return len(p), nil
}

func (b *tailBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return strings.TrimSpace(string(b.buf))
}

// handle observes and controls a running mpv instance. Implements player.Handle.
type handle struct {
	cmd *exec.Cmd
	ipc *ipcClient

	mu      sync.RWMutex
	posSec  float64
	durSec  float64
	paused  bool
	canSeek bool
	// lastEntry is the playlist index of the last file handed to mpv; an
	// end-file event for an earlier entry only advances mpv's own playlist.
	lastEntry int

	doneOnce sync.Once
	done     chan struct{}

	endedOnce sync.Once
	ended     chan struct{}
}

var _ player.Handle = (*handle)(nil)

// onEvent caches property-change values pushed by mpv and finishes playback
// when mpv reports that the last file ended.
func (h *handle) onEvent(ev ipcEvent) {
	if ev.Event == "end-file" {
		if endsPlayback(ev.PlaylistEntryID, h.lastEntry) {
			h.signalEnded()
			h.quitAfterEnd()
		}
		return
	}
	if ev.Event != "property-change" || len(ev.Data) == 0 {
		return
	}
	if ev.ID == obsPause {
		var paused bool
		if err := json.Unmarshal(ev.Data, &paused); err == nil {
			h.mu.Lock()
			h.paused = paused
			h.mu.Unlock()
		}
		return
	}
	var f float64
	if err := jsonNumber(ev.Data, &f); err == nil {
		h.mu.Lock()
		switch ev.ID {
		case obsTimePos:
			h.posSec = f
		case obsDuration:
			h.durSec = f
		}
		h.mu.Unlock()
	}
}

// watch waits for the process to exit and signals done.
func (h *handle) watch() {
	_ = h.cmd.Wait()
	h.signalDone()
}

// startupReport explains a failed start with the exit code and whatever mpv
// printed before it died, or an empty string when it gave no clue at all.
func (h *handle) startupReport(output string) string {
	var parts []string
	if st := h.cmd.ProcessState; st != nil {
		parts = append(parts, fmt.Sprintf("exit %d", st.ExitCode()))
	}
	if tail := strings.TrimSpace(output); tail != "" {
		parts = append(parts, tail)
	}
	if len(parts) == 0 {
		return ""
	}
	return " (" + strings.Join(parts, ": ") + ")"
}

func (h *handle) signalDone() {
	h.doneOnce.Do(func() {
		close(h.done)
		h.mu.RLock()
		ipc := h.ipc
		h.mu.RUnlock()
		if ipc != nil {
			_ = ipc.Close()
		}
	})
}

// Progress returns the last observed position and duration.
func (h *handle) Progress() (posSec, durSec float64, ok bool) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.posSec, h.durSec, true
}

// Paused returns the property observed from mpv, so a pause made with mpv's
// own hotkey is reflected in the shell.
func (h *handle) Paused() (paused, ok bool) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.paused, true
}

// Control forwards a transport command over IPC.
func (h *handle) Control(c player.Control) error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	switch c.Cmd {
	case player.CtrlPause:
		return h.ipc.setProperty(ctx, "pause", true)
	case player.CtrlUnpause:
		return h.ipc.setProperty(ctx, "pause", false)
	case player.CtrlPlayPause:
		_, err := h.ipc.command(ctx, "cycle", "pause")
		return err
	case player.CtrlStop:
		_, err := h.ipc.command(ctx, "quit")
		return err
	case player.CtrlNextTrack:
		_, err := h.ipc.command(ctx, "playlist-next", "force")
		return err
	case player.CtrlPreviousTrack:
		_, err := h.ipc.command(ctx, "playlist-prev", "force")
		return err
	case player.CtrlSeekAbsolute:
		_, err := h.ipc.command(ctx, "seek", c.SeekSec, "absolute")
		return err
	case player.CtrlSeekRelative:
		_, err := h.ipc.command(ctx, "seek", c.SeekSec, "relative")
		return err
	case player.CtrlSetVolume:
		return h.ipc.setProperty(ctx, "volume", clampVolume(c.Volume))
	case player.CtrlMute:
		return h.ipc.setProperty(ctx, "mute", true)
	case player.CtrlUnmute:
		return h.ipc.setProperty(ctx, "mute", false)
	case player.CtrlToggleMute:
		_, err := h.ipc.command(ctx, "cycle", "mute")
		return err
	case player.CtrlSetSubtitle:
		if c.TrackIndex < 0 {
			return h.ipc.setProperty(ctx, "sub-visibility", false)
		}
		_ = h.ipc.setProperty(ctx, "sub-visibility", true)
		return h.selectTrack(ctx, "sub", "sid", c.TrackIndex)
	case player.CtrlSetAudio:
		return h.selectTrack(ctx, "audio", "aid", c.TrackIndex)
	case player.CtrlDisplayMsg:
		text := c.Header
		if c.Text != "" {
			if text != "" {
				text += ": "
			}
			text += c.Text
		}
		ms := c.TimeoutMs
		if ms <= 0 {
			ms = 4000
		}
		_, err := h.ipc.command(ctx, "show-text", text, ms)
		return err
	default:
		return fmt.Errorf("mpv: unsupported control %d", c.Cmd)
	}
}

// selectTrack sets mpv's aid/sid property to the track whose ffmpeg stream
// index (ff-index) equals embyIndex. Emby reports absolute MediaStream indices
// (matching ffprobe), whereas mpv numbers aid/sid per track type — so we look
// up the mpv track id by ff-index. Falls back to setting the property to the
// raw index if the track-list can't be read.
func (h *handle) selectTrack(ctx context.Context, typ, prop string, embyIndex int) error {
	resp, err := h.ipc.command(ctx, "get_property", "track-list")
	if err != nil {
		return h.ipc.setProperty(ctx, prop, embyIndex)
	}
	var tracks []struct {
		ID      int    `json:"id"`
		Type    string `json:"type"`
		FFIndex int    `json:"ff-index"`
	}
	if json.Unmarshal(resp.Data, &tracks) != nil {
		return h.ipc.setProperty(ctx, prop, embyIndex)
	}
	for _, t := range tracks {
		if t.Type == typ && t.FFIndex == embyIndex {
			return h.ipc.setProperty(ctx, prop, t.ID)
		}
	}
	return fmt.Errorf("mpv: no %s track with ff-index %d", typ, embyIndex)
}

// clampVolume bounds an incoming volume to mpv's 0-100 range.
func clampVolume(v int) int {
	if v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return v
}

// endsPlayback reports whether an end-file event finished everything mpv was
// asked to play: an earlier entry only advances mpv's own playlist.
func endsPlayback(entryID *int, lastEntry int) bool {
	if entryID == nil {
		return lastEntry == 0
	}
	return *entryID >= lastEntry
}

// endedChan returns the channel closed when playback ends, creating it for a
// handle that was built without Start.
func (h *handle) endedChan() chan struct{} {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.ended == nil {
		h.ended = make(chan struct{})
	}
	return h.ended
}

// signalEnded marks playback as over without waiting for mpv to exit.
func (h *handle) signalEnded() {
	h.endedOnce.Do(func() { close(h.endedChan()) })
}

// quitAfterEnd asks mpv to exit once playback is over, so a player that keeps
// running after the last file (an open IPC client is enough) does not leave a
// window behind for the next item. onEvent runs on the IPC read loop, which
// must stay free to deliver the reply, so the command goes out on its own
// goroutine.
func (h *handle) quitAfterEnd() {
	h.mu.RLock()
	ipc := h.ipc
	h.mu.RUnlock()
	if ipc == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_, _ = ipc.command(ctx, "quit")
	}()
}

// Wait blocks until playback is over — mpv exited, or mpv reported that the
// last file ended — and returns the last observed position.
func (h *handle) Wait() (stopSec float64, err error) {
	select {
	case <-h.done:
	case <-h.endedChan():
	}
	h.mu.RLock()
	pos := h.posSec
	h.mu.RUnlock()
	return pos, nil
}

// Ensure Player satisfies the interface at compile time.
var _ player.Player = (*Player)(nil)
