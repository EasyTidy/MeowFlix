package daemon

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/EasyTidy/MeowFlix/internal/config"
	"github.com/EasyTidy/MeowFlix/internal/ffprobe"
	"github.com/EasyTidy/MeowFlix/internal/i18n"
	"github.com/EasyTidy/MeowFlix/internal/private"
	"github.com/EasyTidy/MeowFlix/internal/ui"
	"github.com/EasyTidy/MeowFlix/pkg/playback"
	"github.com/EasyTidy/MeowFlix/pkg/scrape"
	"github.com/EasyTidy/MeowFlix/pkg/skip"
)

// builtinSession is one playback owned by the desktop shell's embedded
// player (libmpv). The daemon keeps the queue, progress, watched threshold,
// Trakt hooks and skip markers; the shell only renders and reports position.
type builtinSession struct {
	id    string
	st    *scrape.Store
	ids   []int64
	index int
	opts  ui.LocalPlayOptions
	// vis is the visibility snapshotted when the session started; advancing
	// the queue keeps using it even if the private library locks midway.
	vis          scrape.Visibility
	target       *scrape.Item
	title        string
	paths        []string
	tracker      *skip.Tracker
	scrobble     *traktScrobble
	presence     *traktPresence
	syncState    *progressSyncState
	chapters     []ui.PlaybackChapter
	audio        int
	seriesKey    string
	externalSubs []ui.ExternalSubtitle

	// Cinema-mode pre-roll state. During "preroll", target stays the upcoming
	// main feature while title/paths/chapters/externalSubs describe the clip;
	// mainPrep holds the main feature's prepared data until enterMain.
	phase      string
	preroll    []scrape.CinemaClip
	prerollIdx int
	mainPrep   *localItemPrep

	mu        sync.Mutex
	saveMu    sync.Mutex
	position  float64
	duration  float64
	paused    bool
	lastSave  time.Time
	published bool
	finished  bool
	received  bool // at least one progress tick arrived
}

// localItemPrep is the renderer-independent half of starting local playback,
// shared by the external-player queue and the built-in session.
type localItemPrep struct {
	target  *scrape.Item
	title   string
	paths   []string
	start   float64
	audio   int
	tracker *skip.Tracker
}

var probeChaptersFile = func(ctx context.Context, path string) ([]ffprobe.Chapter, error) {
	if _, err := os.Stat(path); err != nil {
		return nil, err
	}
	return ffprobe.ProbeChapters(ctx, path)
}

func (d *Daemon) chaptersForPath(path string) []ui.PlaybackChapter {
	if strings.HasPrefix(path, "http://") || strings.HasPrefix(path, "https://") {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	chs, err := probeChaptersFile(ctx, path)
	if err != nil || len(chs) == 0 {
		return nil
	}
	out := make([]ui.PlaybackChapter, len(chs))
	for i, c := range chs {
		out[i] = ui.PlaybackChapter{Start: c.Start, End: c.End, Title: c.Title}
	}
	return out
}

func newBuiltinSessionID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("s%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b[:])
}

// prepareLocalItem resolves the concrete file, resume position, audio track
// and skip markers for one queue item. Callers that advance an already started
// queue pass the visibility snapshotted at queue start so a lock midway does
// not drop queued private items.
func (d *Daemon) prepareLocalItem(st *scrape.Store, itemID int64, first bool, opts ui.LocalPlayOptions, vis ...scrape.Visibility) (*localItemPrep, error) {
	v := d.localVisibility()
	if len(vis) > 0 {
		v = vis[0]
	}
	target, title, err := resolveLocalPlayTarget(st, itemID, v)
	if err != nil {
		return nil, err
	}
	paths := scrape.SortedPaths(target.Paths)
	if len(paths) == 0 {
		return nil, i18n.Errorf(i18n.KeyLibraryNoFile)
	}
	// A version picked on the detail page must be one of this item's files.
	if first && opts.Path != "" {
		for _, p := range target.Paths {
			if p == opts.Path {
				paths = []string{opts.Path}
				break
			}
		}
	}
	// Library items backed by a remote source play through the signed Stream
	// Bridge instead of a host filesystem path.
	if lib, lerr := st.LibraryByID(target.LibraryID); lerr == nil && lib.SourceID > 0 {
		base := d.sourceStreamBase()
		for i, p := range paths {
			token, terr := daemonSourceBridge.Sign(lib.SourceID, p, 2*time.Hour)
			if terr != nil {
				return nil, terr
			}
			paths[i] = base + "/api/stream/" + token
		}
	}
	start := 0.0
	if first && !opts.FromStart {
		if pos, dur, ok := st.Progress(target.ID); ok && pos > 0 && (dur <= 0 || pos < dur*0.95) {
			start = pos
		}
	}
	audio := 0
	if first {
		audio = opts.Audio
	}
	// Resolve skip markers before playback starts so the intro can be skipped
	// from the first tick. Failures only disable skipping for this playback.
	skipCfg := config.SkipConfig{}
	if cfg := d.config(); cfg != nil {
		skipCfg = cfg.Playback.Skip
	}
	var tracker *skip.Tracker
	rctx, rcancel := context.WithTimeout(context.Background(), 10*time.Second)
	if markers, rerr := d.buildSkipResolver(st).Resolve(rctx, localSkipTarget(st, target)); rerr == nil && markers.HasAny() {
		tracker = skip.NewTracker(markers, skipCfg.AutoIntroOn(), skipCfg.AutoOutroOn())
	}
	rcancel()
	return &localItemPrep{
		target: target, title: title, paths: paths, start: start, audio: audio, tracker: tracker,
	}, nil
}

// builtinHdrPassthrough reads the persisted HDR passthrough player preference.
func builtinHdrPassthrough(st *scrape.Store) bool {
	if st == nil {
		return false
	}
	kv, err := st.Settings()
	return err == nil && kv["playback.hdr_passthrough"] == "true"
}

// builtinMpvConfigured reports whether an external mpv executable is set in
// players.exe.mpv; the HDR handoff button is only offered in that case.
func (d *Daemon) builtinMpvConfigured() bool {
	cfg := d.config()
	return cfg != nil && strings.TrimSpace(cfg.Players.Exe["mpv"]) != ""
}

// builtinAutoNext reports the configured built-in auto-next setting.
func (d *Daemon) builtinAutoNext() bool {
	cfg := d.config()
	return cfg != nil && cfg.Playback.AutoNext
}

// builtinNextItemLocked finds the next visible queue item for the built-in
// player's up-next prompt. Caller holds sess.mu.
func (d *Daemon) builtinNextItemLocked(sess *builtinSession) *ui.PlaybackNextItem {
	if sess.st == nil {
		return nil
	}
	for i := sess.index + 1; i < len(sess.ids); i++ {
		it, err := sess.st.GetItem(sess.ids[i])
		if err != nil || it == nil || !itemVisible(it, sess.vis) {
			continue
		}
		poster := it.Poster
		if it.Kind == scrape.KindEpisode && it.SeriesKey != "" {
			if ser, serr := sess.st.ItemByKey(scrape.KindSeries, it.SeriesKey); serr == nil && ser != nil && ser.Poster != "" {
				poster = ser.Poster
			}
		}
		return &ui.PlaybackNextItem{
			ItemID: it.ID, Title: it.Title, Kind: string(it.Kind),
			Season: it.Season, Episode: it.Episode, Poster: poster,
		}
	}
	return nil
}

func (d *Daemon) builtinSessionDTO(sess *builtinSession) *ui.PlaybackSession {
	sess.mu.Lock()
	defer sess.mu.Unlock()
	dto := &ui.PlaybackSession{
		ID:                sess.id,
		ItemID:            sess.target.ID,
		Title:             sess.title,
		MediaURL:          sess.paths[0],
		Position:          sess.position,
		Duration:          sess.duration,
		Paused:            sess.paused,
		Player:            "builtin",
		QueueLen:          len(sess.ids),
		QueueIndex:        sess.index,
		Season:            sess.target.Season,
		Episode:           sess.target.Episode,
		AutoNext:          d.builtinAutoNext(),
		Next:              d.builtinNextItemLocked(sess),
		HdrPassthrough:    builtinHdrPassthrough(sess.st),
		MpvConfigured:     d.builtinMpvConfigured(),
		AudioTrack:        sess.audio,
		Chapters:          append([]ui.PlaybackChapter(nil), sess.chapters...),
		SeriesKey:         sess.seriesKey,
		ExternalSubtitles: append([]ui.ExternalSubtitle(nil), sess.externalSubs...),
		Phase:             sess.phase,
	}
	if sess.phase == "preroll" && len(sess.preroll) > 0 {
		idx := sess.prerollIdx
		if idx < 0 {
			idx = 0
		}
		if idx >= len(sess.preroll) {
			idx = len(sess.preroll) - 1
		}
		clip := sess.preroll[idx]
		dto.PreRoll = &ui.PlaybackPreRoll{
			Index: idx + 1, Total: len(sess.preroll),
			Title: sess.title, Kind: clip.ClipKind,
			Upcoming: &ui.PlaybackClip{
				Source: "local", ID: fmt.Sprint(sess.target.ID),
				Title: sess.target.Title, Kind: string(sess.target.Kind),
			},
		}
	}
	if sess.tracker != nil && sess.tracker.Markers().HasAny() {
		st := sess.tracker.Markers().Status(sess.tracker.Active(sess.position))
		dto.Skip = &st
	}
	return dto
}

// builtinNowPlaying describes the active built-in session, or nil.
func (d *Daemon) builtinNowPlaying() *playback.NowPlaying {
	d.builtinMu.Lock()
	sess := d.builtinSess
	d.builtinMu.Unlock()
	if sess == nil {
		return nil
	}
	sess.mu.Lock()
	defer sess.mu.Unlock()
	if sess.finished {
		return nil
	}
	np := &playback.NowPlaying{
		ItemID:     fmt.Sprint(sess.target.ID),
		Title:      sess.title,
		Player:     "builtin",
		Position:   sess.position,
		Duration:   sess.duration,
		Paused:     sess.paused,
		QueueIndex: sess.index,
		QueueLen:   len(sess.ids),
	}
	if sess.phase == "preroll" && len(sess.preroll) > 0 {
		idx := sess.prerollIdx
		if idx < 0 {
			idx = 0
		}
		if idx >= len(sess.preroll) {
			idx = len(sess.preroll) - 1
		}
		np.Phase = "preroll"
		np.ClipTitle = sess.title
		np.ClipKind = sess.preroll[idx].ClipKind
		np.ClipIndex = idx + 1
		np.ClipTotal = len(sess.preroll)
		np.UpcomingItemID = fmt.Sprint(sess.target.ID)
		np.UpcomingTitle = sess.target.Title
		np.UpcomingKind = string(sess.target.Kind)
	}
	if sess.tracker != nil && sess.tracker.Markers().HasAny() {
		st := sess.tracker.Markers().Status(sess.tracker.Active(sess.position))
		np.Skip = &st
	}
	return np
}

// keepDuration preserves the stored duration when a tick or stop has none
// (the player may not have reported it yet).
func (d *Daemon) keepDuration(st *scrape.Store, target *scrape.Item, dur float64) float64 {
	if dur > 0 || st == nil || target == nil {
		return dur
	}
	if _, old, ok := st.Progress(target.ID); ok && old > 0 {
		return old
	}
	return dur
}

// CreatePlaybackSession implements ui.Backend: start a built-in session for
// a local-library item, replacing any current local or cast playback.
func (d *Daemon) CreatePlaybackSession(req ui.PlaybackSessionRequest) (*ui.PlaybackSession, error) {
	st := d.local.Load()
	if st == nil {
		return nil, i18n.Errorf(i18n.KeyLibraryLocalDisabled)
	}
	// Locked private library: refuse a new session for a private item with
	// private_locked. Sessions already started stay untouched; only this new
	// playback entry point consults the unlock state.
	if !d.PrivateUnlocked() {
		if it, ierr := st.GetItem(req.ItemID); ierr == nil && it != nil && it.Private {
			return nil, fmt.Errorf("private_locked: %w", private.ErrLocked)
		}
	}
	opts := ui.LocalPlayOptions{
		FromStart: req.FromStart, FromHere: req.FromHere,
		PlaylistID: req.PlaylistID, Path: req.Path, Audio: req.Audio,
	}
	vis := d.localVisibility()
	ids, start, err := localBuiltinPlayQueue(st, req.ItemID, opts, vis)
	if err != nil {
		return nil, err
	}
	prep, err := d.prepareLocalItem(st, ids[start], true, opts, vis)
	if err != nil {
		return nil, err
	}
	// A new playback replaces whatever was active, external player included.
	d.LocalStop()

	var sess *builtinSession
	cfg := d.config()
	if d.prerollEligible(st, prep.target, opts, ids, start) {
		clips := d.buildPreRoll(st, prep.target, cfg)
		if len(clips) > 0 {
			if idx, clipTitle, clipPath, ok := d.pickInitialClip(clips); ok {
				clip := clips[idx]
				sess = &builtinSession{
					id: newBuiltinSessionID(), st: st, ids: ids, index: start, opts: opts, vis: vis,
					target: prep.target, title: clipTitle, paths: []string{clipPath},
					chapters: d.chaptersForPath(clipPath), audio: 0,
					seriesKey: "", externalSubs: d.externalSubtitlesFor(clipPath),
					syncState: &progressSyncState{},
					phase:     "preroll", preroll: clips, prerollIdx: idx, mainPrep: prep,
					position: 0, duration: float64(clip.DurationSeconds),
				}
				d.setScrobble(nil)
				d.setPresence(nil)
			}
		}
	}
	if sess == nil {
		sess = &builtinSession{
			id: newBuiltinSessionID(), st: st, ids: ids, index: start, opts: opts, vis: vis,
			target: prep.target, title: prep.title, paths: prep.paths, tracker: prep.tracker,
			chapters: d.chaptersForPath(prep.paths[0]), audio: prep.audio,
			seriesKey: prep.target.SeriesKey, externalSubs: d.externalSubtitlesFor(prep.paths[0]),
			syncState: &progressSyncState{resetPending: opts.FromStart},
			position:  prep.start,
		}
		sess.scrobble = d.startTraktScrobble(st, prep.target, prep.start)
		d.setScrobble(sess.scrobble)
		sess.presence = d.startTraktPresence(st, prep.target)
		d.setPresence(sess.presence)
	}

	d.builtinMu.Lock()
	d.builtinSess = sess
	if d.builtinSeen == nil {
		d.builtinSeen = map[string]struct{}{}
	}
	d.builtinSeen[sess.id] = struct{}{}
	d.builtinMu.Unlock()
	d.publishNowPlaying()
	return d.builtinSessionDTO(sess), nil
}

// PlaybackSession implements ui.Backend: the current built-in session.
func (d *Daemon) PlaybackSession(id string) (*ui.PlaybackSession, error) {
	d.builtinMu.Lock()
	sess := d.builtinSess
	d.builtinMu.Unlock()
	if sess == nil || sess.id != id {
		return nil, ui.ErrPlaybackSessionNotFound
	}
	return d.builtinSessionDTO(sess), nil
}

// ReportPlaybackProgress implements ui.Backend: one tick from the embedded
// player drives progress saving, skip markers and Trakt hooks.
func (d *Daemon) ReportPlaybackProgress(id string, req ui.PlaybackProgressRequest) (ui.PlaybackProgressResult, error) {
	d.builtinMu.Lock()
	sess := d.builtinSess
	if sess == nil || sess.id != id {
		_, seen := d.builtinSeen[id]
		_, done := d.builtinDone[id]
		d.builtinMu.Unlock()
		if seen || done {
			return ui.PlaybackProgressResult{}, ui.ErrPlaybackSessionStale
		}
		return ui.PlaybackProgressResult{}, ui.ErrPlaybackSessionNotFound
	}
	d.builtinMu.Unlock()

	pos, dur := req.Position, req.Duration
	if pos < 0 {
		pos = 0
	}
	if dur < 0 {
		dur = 0
	}
	sess.mu.Lock()
	preRoll := sess.phase == "preroll" && !sess.finished
	sess.mu.Unlock()
	if preRoll {
		if req.State == "ended" {
			d.advancePreRoll(sess)
			return ui.PlaybackProgressResult{}, nil
		}
		sess.mu.Lock()
		if sess.finished {
			sess.mu.Unlock()
			return ui.PlaybackProgressResult{}, ui.ErrPlaybackSessionStale
		}
		sess.position = pos
		if dur > 0 {
			sess.duration = dur
		}
		sess.paused = req.Paused || req.State == "paused"
		sess.mu.Unlock()
		d.publishNowPlaying()
		return ui.PlaybackProgressResult{}, nil
	}
	if req.State == "ended" {
		d.finishBuiltinSession(sess, pos, dur)
		return ui.PlaybackProgressResult{}, nil
	}

	sess.mu.Lock()
	if sess.finished {
		sess.mu.Unlock()
		return ui.PlaybackProgressResult{}, ui.ErrPlaybackSessionStale
	}
	sess.position = pos
	if dur > 0 {
		sess.duration = dur
	}
	sess.received = true
	sess.paused = req.Paused || req.State == "paused"
	curDur := sess.duration
	tracker, scrobble, presence := sess.tracker, sess.scrobble, sess.presence
	target, st, syncState := sess.target, sess.st, sess.syncState
	sess.mu.Unlock()

	var res ui.PlaybackProgressResult
	if scrobble != nil {
		scrobble.progress(pos, curDur)
	}
	if presence != nil {
		presence.progress(pos, curDur)
	}
	if tracker != nil {
		if dec := tracker.Observe(pos, curDur); dec.Kind != "" {
			res.Skip = &ui.PlaybackSkipAction{Kind: string(dec.Kind), SeekTo: dec.SeekTo, Notify: dec.Notify}
		}
		if tracker.FastPoll(pos) {
			res.PollMS = 1000
		}
	}

	now := time.Now()
	sess.mu.Lock()
	needSave := sess.lastSave.IsZero() || now.Sub(sess.lastSave) >= 3*time.Second || (curDur > 0 && pos >= curDur-1)
	sess.mu.Unlock()
	if needSave {
		saveDur := d.keepDuration(st, target, curDur)
		sess.saveMu.Lock()
		sess.mu.Lock()
		if sess.finished {
			sess.mu.Unlock()
			sess.saveMu.Unlock()
			return res, nil
		}
		sess.mu.Unlock()
		saved := d.saveLocalProgress(st, target, pos, saveDur, syncState, false, now)
		first := false
		sess.mu.Lock()
		if saved {
			sess.lastSave = now
			first = !sess.published
			sess.published = true
		}
		sess.mu.Unlock()
		sess.saveMu.Unlock()
		if saved && first {
			d.publishLibrary(target.ID)
		}
		d.publishNowPlaying()
	}
	return res, nil
}

// StopPlaybackSession implements ui.Backend: settle the session once. A
// repeated stop for an already finished session is a successful no-op.
func (d *Daemon) StopPlaybackSession(id string, position, duration float64) error {
	d.builtinMu.Lock()
	sess := d.builtinSess
	if sess == nil || sess.id != id {
		_, done := d.builtinDone[id]
		_, seen := d.builtinSeen[id]
		d.builtinMu.Unlock()
		if done {
			return nil
		}
		if seen {
			return ui.ErrPlaybackSessionStale
		}
		return ui.ErrPlaybackSessionNotFound
	}
	d.builtinMu.Unlock()
	d.finishBuiltinSession(sess, position, duration)
	return nil
}

func (d *Daemon) stopBuiltinCurrent() {
	d.builtinMu.Lock()
	sess := d.builtinSess
	d.builtinMu.Unlock()
	if sess != nil {
		d.finishBuiltinSession(sess, 0, 0)
	}
}

// HandoffPlaybackSession settles the built-in session at the given position
// and continues the same item in external mpv with HDR passthrough flags.
// Only available when players.exe.mpv is configured.
func (d *Daemon) HandoffPlaybackSession(id string, position, duration float64) error {
	if !d.builtinMpvConfigured() {
		return errors.New("mpv is not configured in players.exe.mpv")
	}
	d.builtinMu.Lock()
	sess := d.builtinSess
	d.builtinMu.Unlock()
	if sess == nil || sess.id != id {
		return ui.ErrPlaybackSessionNotFound
	}
	if sess.finished {
		return ui.ErrPlaybackSessionStale
	}
	sess.mu.Lock()
	targetID := sess.target.ID
	opts := sess.opts
	sess.mu.Unlock()
	if position < 0 {
		position = 0
	}
	opts.FromStart = false
	d.finishBuiltinSession(sess, position, duration)
	if err := d.localPlayWithHdr(targetID, opts, true); err != nil {
		return err
	}
	if st := d.local.Load(); st != nil {
		if err := st.SetSettings(map[string]string{"playback.hdr_passthrough": "true"}); err != nil && d.log != nil {
			d.log.Warn("save hdr passthrough preference failed", slog.String("err", err.Error()))
		}
	}
	return nil
}

// finishBuiltinSession saves the final position and clears the active
// session exactly once.
func (d *Daemon) finishBuiltinSession(sess *builtinSession, pos, dur float64) {
	// Serialize the finalization with in-flight progress ticks and queue
	// switches so the settled position always wins.
	sess.saveMu.Lock()
	sess.mu.Lock()
	if sess.finished {
		sess.mu.Unlock()
		sess.saveMu.Unlock()
		return
	}
	sess.finished = true
	hasProgress := pos > 0 || dur > 0 || sess.received
	if pos > 0 || dur > 0 {
		if pos < 0 {
			pos = 0
		}
		if dur <= 0 {
			dur = sess.duration
		}
		sess.position, sess.duration = pos, dur
	} else {
		pos, dur = sess.position, sess.duration
	}
	published := sess.published
	phase := sess.phase
	st, target, syncState := sess.st, sess.target, sess.syncState
	scrobble, presence := sess.scrobble, sess.presence
	sess.mu.Unlock()

	saveDur := d.keepDuration(st, target, dur)
	if hasProgress && phase != "preroll" && st != nil && target != nil {
		if d.saveLocalProgress(st, target, pos, saveDur, syncState, true, time.Now()) {
			published = true
		}
	}
	sess.saveMu.Unlock()
	if published && target != nil && hasProgress {
		d.publishLibrary(target.ID)
	}
	if scrobble != nil {
		scrobble.progress(pos, dur)
		scrobble.finish()
		d.setScrobble(nil)
	}
	if presence != nil {
		d.setPresence(nil)
	}

	d.builtinMu.Lock()
	if d.builtinSess == sess {
		d.builtinSess = nil
	}
	if d.builtinDone == nil {
		d.builtinDone = map[string]struct{}{}
	}
	d.builtinDone[sess.id] = struct{}{}
	d.builtinMu.Unlock()

	// Cancel realtime presence (if any) and push the final progress once
	// through the sync outbox as soon as the check-in cleanup finishes.
	if presence != nil {
		presence.finishAndThen(d.requestTraktSyncNow)
	} else {
		d.requestTraktSyncNow()
	}
	d.publishNowPlaying()
}

// activeBuiltin returns the current built-in session for id, mapping unknown
// and settled ids to the same errors as the progress endpoint.
func (d *Daemon) activeBuiltin(id string) (*builtinSession, error) {
	d.builtinMu.Lock()
	sess := d.builtinSess
	if sess == nil || sess.id != id {
		_, seen := d.builtinSeen[id]
		_, done := d.builtinDone[id]
		d.builtinMu.Unlock()
		if seen || done {
			return nil, ui.ErrPlaybackSessionStale
		}
		return nil, ui.ErrPlaybackSessionNotFound
	}
	d.builtinMu.Unlock()
	return sess, nil
}

// settleBuiltinItem saves the final progress of the current queue item and
// closes its Trakt hooks without clearing the session. The caller holds
// sess.saveMu.
func (d *Daemon) settleBuiltinItem(sess *builtinSession, pos, dur float64) {
	sess.mu.Lock()
	if sess.finished {
		sess.mu.Unlock()
		return
	}
	hasProgress := pos > 0 || dur > 0 || sess.received
	if pos > 0 || dur > 0 {
		if pos < 0 {
			pos = 0
		}
		if dur <= 0 {
			dur = sess.duration
		}
		sess.position, sess.duration = pos, dur
	} else {
		pos, dur = sess.position, sess.duration
	}
	published := sess.published
	st, target, syncState := sess.st, sess.target, sess.syncState
	scrobble, presence := sess.scrobble, sess.presence
	sess.scrobble, sess.presence = nil, nil
	sess.mu.Unlock()

	saveDur := d.keepDuration(st, target, dur)
	if hasProgress && st != nil && target != nil {
		if d.saveLocalProgress(st, target, pos, saveDur, syncState, true, time.Now()) {
			published = true
		}
	}
	if published && target != nil && hasProgress {
		d.publishLibrary(target.ID)
	}
	if scrobble != nil {
		scrobble.progress(pos, dur)
		scrobble.finish()
		d.setScrobble(nil)
	}
	if presence != nil {
		d.setPresence(nil)
		presence.finishAndThen(d.requestTraktSyncNow)
	} else {
		d.requestTraktSyncNow()
	}
}

// AdvancePlaybackSession implements ui.Backend: move within the built-in
// queue, settling the current item and keeping the same session id. A nil
// session means the queue is exhausted and playback ended.
func (d *Daemon) AdvancePlaybackSession(id string, delta int, pos, dur float64) (*ui.PlaybackSession, error) {
	sess, err := d.activeBuiltin(id)
	if err != nil {
		return nil, err
	}
	if delta == 0 {
		return nil, ui.ErrPlaybackSessionNoSibling
	}
	sess.mu.Lock()
	preRoll := sess.phase == "preroll" && !sess.finished
	finished := sess.finished
	sess.mu.Unlock()
	if preRoll {
		if delta < 0 {
			return nil, ui.ErrPlaybackSessionNoSibling
		}
		d.advancePreRoll(sess)
		if finished {
			return nil, ui.ErrPlaybackSessionStale
		}
		return d.builtinSessionDTO(sess), nil
	}
	if finished {
		return nil, ui.ErrPlaybackSessionStale
	}

	sess.saveMu.Lock()
	sess.mu.Lock()
	if sess.finished {
		sess.mu.Unlock()
		sess.saveMu.Unlock()
		return nil, ui.ErrPlaybackSessionStale
	}
	curIndex := sess.index
	st := sess.st
	opts := sess.opts
	vis := sess.vis
	sess.mu.Unlock()

	nextIndex := curIndex + delta
	if delta < 0 && nextIndex < 0 {
		sess.saveMu.Unlock()
		return nil, ui.ErrPlaybackSessionNoSibling
	}
	if nextIndex >= len(sess.ids) {
		sess.saveMu.Unlock()
		d.finishBuiltinSession(sess, pos, dur)
		return nil, nil
	}

	var prep *localItemPrep
	chosen := -1
	for i := nextIndex; i >= 0 && i < len(sess.ids); i += delta {
		p, perr := d.prepareLocalItem(st, sess.ids[i], true, opts, vis)
		if perr == nil {
			prep, chosen = p, i
			break
		}
		if d.log != nil {
			d.log.Warn("builtin queue item skipped", "index", i, "err", perr.Error())
		}
	}
	if chosen < 0 {
		sess.saveMu.Unlock()
		d.finishBuiltinSession(sess, pos, dur)
		return nil, nil
	}

	d.settleBuiltinItem(sess, pos, dur)

	sess.mu.Lock()
	if sess.finished {
		sess.mu.Unlock()
		sess.saveMu.Unlock()
		return nil, ui.ErrPlaybackSessionStale
	}
	sess.index = chosen
	sess.target = prep.target
	sess.title = prep.title
	sess.paths = prep.paths
	sess.tracker = prep.tracker
	sess.chapters = d.chaptersForPath(prep.paths[0])
	sess.audio = prep.audio
	sess.seriesKey = prep.target.SeriesKey
	sess.externalSubs = d.externalSubtitlesFor(prep.paths[0])
	sess.syncState = &progressSyncState{resetPending: opts.FromStart}
	sess.position = prep.start
	sess.duration = 0
	sess.paused = false
	sess.lastSave = time.Time{}
	sess.published = false
	sess.received = false
	sess.mu.Unlock()
	sess.saveMu.Unlock()

	scr := d.startTraktScrobble(st, prep.target, prep.start)
	d.setScrobble(scr)
	pres := d.startTraktPresence(st, prep.target)
	d.setPresence(pres)
	sess.mu.Lock()
	sess.scrobble, sess.presence = scr, pres
	sess.mu.Unlock()

	d.publishNowPlaying()
	return d.builtinSessionDTO(sess), nil
}

// SkipPlaybackSession implements ui.Backend: manual intro/outro skip for the
// active built-in session.
func (d *Daemon) SkipPlaybackSession(id, kind string) (ui.PlaybackSkipAction, error) {
	sess, err := d.activeBuiltin(id)
	if err != nil {
		return ui.PlaybackSkipAction{}, err
	}
	sess.mu.Lock()
	if sess.finished {
		sess.mu.Unlock()
		return ui.PlaybackSkipAction{}, ui.ErrPlaybackSessionStale
	}
	tracker, dur, pos := sess.tracker, sess.duration, sess.position
	sess.mu.Unlock()
	if tracker == nil {
		return ui.PlaybackSkipAction{}, ui.ErrPlaybackSessionNoSkip
	}
	dec, ok := tracker.Manual(skip.Kind(kind), dur)
	if !ok {
		return ui.PlaybackSkipAction{}, ui.ErrPlaybackSessionNoSkip
	}
	_ = pos
	return ui.PlaybackSkipAction{Kind: string(dec.Kind), SeekTo: dec.SeekTo, Notify: dec.Notify}, nil
}

// sourceStreamBase returns the loopback UI base URL used by stream bridge
// links handed to the player.
func (d *Daemon) sourceStreamBase() string {
	listen := strings.TrimSpace(d.uiListen)
	if listen == "" {
		return "http://127.0.0.1:18096"
	}
	if strings.HasPrefix(listen, ":") {
		listen = "127.0.0.1" + listen
	}
	host, port, err := net.SplitHostPort(listen)
	if err != nil {
		return "http://" + listen
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, port)
}
