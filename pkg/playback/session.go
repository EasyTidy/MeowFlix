package playback

import (
	"context"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/EasyTidy/MeowFlix/pkg/mediaserver"
	"github.com/EasyTidy/MeowFlix/pkg/player"
	"github.com/EasyTidy/MeowFlix/pkg/resolver"
	"github.com/EasyTidy/MeowFlix/pkg/skip"
)

// autoNextThreshold is the fraction of runtime past which a natural player exit
// is treated as "finished" and the next queue item auto-plays.
const autoNextThreshold = 0.9

// session drives one Play request's queue from index to end. One session runs
// at a time per controller; a new Play cancels the previous.
type session struct {
	ctrl   *Controller
	ctx    context.Context
	cancel context.CancelFunc

	queue     []string
	index     int
	startTick int64

	// firstStart carries the first item's outcome to a waiting Play(); buffered
	// so a cast-started session (nobody waiting) never blocks.
	firstStart  chan error
	castPlayers PlayerSelector
	castOutcome func(string, string)

	mu          sync.Mutex
	handle      player.Handle
	itemID      string // item currently playing (for NowPlaying)
	title       string
	playerName  string
	curIndex    int // queue index of itemID (index itself is owned by run)
	userStopped bool
	paused      bool
	stepDelta   int // set by advance(): +1 next, -1 prev, 0 natural
	tracker     *skip.Tracker
}

// run plays queue items until the queue is exhausted, stopped, or ctx is done.
func (s *session) run() {
	for {
		// The queue can grow from enqueue() (PlayNext/PlayLast).
		s.mu.Lock()
		if s.ctx.Err() != nil || s.index < 0 || s.index >= len(s.queue) {
			s.mu.Unlock()
			return
		}
		itemID := s.queue[s.index]
		startTick := s.startTick
		s.startTick = 0 // only the first item honours the resume position
		s.mu.Unlock()

		next := s.playItem(itemID, startTick)
		if next == 0 {
			return // stopped or fatal error
		}
		s.index += next
	}
}

// enqueue appends items to the running queue: PlayLast appends at the end,
// PlayNext inserts right after the item playing now.
func (s *session) enqueue(ids []string, last bool) {
	if len(ids) == 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if last || s.curIndex >= len(s.queue)-1 {
		s.queue = append(s.queue, ids...)
		return
	}
	at := s.curIndex + 1
	q := make([]string, 0, len(s.queue)+len(ids))
	q = append(q, s.queue[:at]...)
	q = append(q, ids...)
	q = append(q, s.queue[at:]...)
	s.queue = q
}

// playItem resolves, plays and reports one item. It returns the queue step to
// apply next: +1 to advance, -1 to go back, 0 to stop the session.
func (s *session) playItem(itemID string, startTick int64) int {
	log := s.ctrl.log.With(slog.String("item_id", itemID))

	item, dec, err := s.resolve(itemID)
	if err != nil {
		log.Error("resolve failed", slog.String("err", err.Error()))
		s.signalStart(err, "", "resolve")
		return +1 // skip to next item rather than stalling the queue
	}
	dec = s.finalizeOpenlist(log, item, dec)

	players := s.ctrl.opts.Players
	if s.castPlayers != nil {
		players = s.castPlayers
	}
	pl, ok := players.Select(dec.MediaPath)
	if !ok {
		err := fmt.Errorf("no player available for %s", dec.Method)
		log.Error("no player available for media", slog.String("path", dec.MediaPath))
		s.signalStart(err, "", "no_player")
		return 0
	}

	tracker := s.resolveSkipTracker(item)

	req := player.PlayRequest{
		MediaPath: dec.MediaPath,
		MountDisk: dec.MountDisk,
		StartSec:  ticksToSec(startTick),
		SubFile:   dec.SubFile,
		SubIndex:  dec.SubIndex,
		Title:     titleFor(item),
	}
	handle, err := pl.Start(s.ctx, req)
	if err != nil {
		log.Error("player start failed", slog.String("err", err.Error()))
		s.signalStart(err, pl.Name(), "launch")
		return 0
	}
	log.Info("playing", slog.String("method", dec.Method.String()),
		slog.String("player", pl.Name()), slog.String("play_method", dec.PlayMethod))

	s.mu.Lock()
	s.itemID, s.title, s.playerName, s.curIndex = itemID, req.Title, pl.Name(), s.index
	s.paused = false
	s.tracker = tracker
	s.mu.Unlock()
	s.setHandle(handle)
	s.signalStart(nil, pl.Name(), "")
	s.observe(PlaybackStart, item, req.StartSec, ticksToSec(item.RunTimeTicks), false)
	return s.reportUntilExit(item, dec, handle, req.StartSec)
}

// signalStart reports the first item's outcome to a Play() waiting on it. Only
// the first report counts; later queue items run with nobody listening.
func (s *session) signalStart(err error, driver, code string) {
	if cb := s.castOutcome; cb != nil {
		s.castOutcome = nil
		cb(driver, code)
	}
	if s.firstStart == nil {
		return
	}
	select {
	case s.firstStart <- err:
	default:
	}
}

// resolve fetches playback info and runs the resolver decision for itemID.
func (s *session) resolve(itemID string) (*mediaserver.MediaItem, resolver.Decision, error) {
	item, err := s.ctrl.opts.Server.ResolveItem(s.ctx, itemID)
	if err != nil {
		return nil, resolver.Decision{}, err
	}
	item.ID = itemID
	dec, err := s.ctrl.opts.Resolver.Resolve(item, s.ctrl.opts.Server, s.ctrl.opts.ResolverCfg)
	return item, dec, err
}

// finalizeOpenlist resolves a MethodOpenlist decision to a cloud-direct raw URL
// via the openlist API. On any failure (or no resolver configured) it falls
// back to an HTTP stream from the media server so playback still succeeds.
func (s *session) finalizeOpenlist(log *slog.Logger, item *mediaserver.MediaItem, dec resolver.Decision) resolver.Decision {
	if dec.Method != resolver.MethodOpenlist {
		return dec
	}
	if s.ctrl.opts.Openlist != nil {
		raw, err := s.ctrl.opts.Openlist.RawURL(s.ctx, dec.OpenlistPath)
		if err == nil {
			dec.MediaPath = raw
			log.Info("openlist resolved", slog.String("path", dec.OpenlistPath))
			return dec
		}
		log.Warn("openlist resolve failed, falling back to http stream",
			slog.String("path", dec.OpenlistPath), slog.String("err", err.Error()))
	}
	// Fallback: stream from the server.
	dec.Method = resolver.MethodHTTPStream
	dec.MediaPath = s.ctrl.opts.Server.StreamURL(item, dec.Source)
	dec.MountDisk = false
	dec.PlayMethod = "DirectStream"
	return dec
}

// reportUntilExit sends start/progress/stop check-ins while the player runs,
// then returns the next queue step based on how playback ended.
func (s *session) reportUntilExit(item *mediaserver.MediaItem, dec resolver.Decision, h player.Handle, startPos float64) int {
	srv := s.ctrl.opts.Server
	base := s.baseState(item, dec)

	_ = srv.ReportStart(s.ctx, base)

	s.mu.Lock()
	tracker := s.tracker
	s.mu.Unlock()
	interval := s.ctrl.opts.ProgressEvery
	ticker := time.NewTimer(interval)
	defer ticker.Stop()
	done := make(chan float64, 1)
	go func() { pos, _ := h.Wait(); done <- pos }()

	// Seed with the resume position: stopping within the first tick (or a
	// player that cannot report progress) must still report where playback
	// started, not 0.
	lastPos, lastDur := startPos, 0.0
	for {
		select {
		case <-s.ctx.Done():
			// Stop may have been requested mid-tick; take one last reading.
			if pos, dur, ok := h.Progress(); ok {
				if pos > 0 {
					lastPos = pos
				}
				if dur > 0 {
					lastDur = dur
				}
			}
			s.observe(PlaybackStopped, item, lastPos, lastDur, s.isPaused())
			s.reportStop(base, lastPos)
			return 0
		case <-ticker.C:
			if pos, dur, ok := h.Progress(); ok {
				lastPos, lastDur = pos, dur
				st := base
				st.PositionTicks = secToTicks(pos)
				paused := s.isPaused()
				st.IsPaused = paused
				_ = srv.ReportProgress(s.ctx, st)
				s.observe(PlaybackProgress, item, pos, dur, paused)
				if tracker != nil {
					if d := tracker.Observe(pos, dur); d.Kind != "" {
						applySkipDecision(h, d)
						s.ctrl.log.Info("skipped segment", slog.String("kind", string(d.Kind)), slog.Float64("seek_to", d.SeekTo))
					}
				}
				interval = s.ctrl.opts.ProgressEvery
				if tracker != nil && tracker.FastPoll(pos) {
					fast := time.Second
					if interval < fast {
						fast = interval
					}
					interval = fast
				}
			}
			ticker.Reset(interval)
		case pos := <-done:
			// Take a final reading so short items (no ticker tick yet) still get
			// an accurate position/duration for the auto-next decision.
			if p, d, ok := h.Progress(); ok {
				lastPos, lastDur = p, d
			}
			if pos > 0 {
				lastPos = pos
			}
			s.observe(PlaybackStopped, item, lastPos, lastDur, s.isPaused())
			s.reportStop(base, lastPos)
			return s.nextStep(lastPos, lastDur)
		}
	}
}

// nextStep decides the queue movement after the player exits.
func (s *session) nextStep(lastPos, lastDur float64) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.userStopped {
		return 0
	}
	if s.stepDelta != 0 {
		d := s.stepDelta
		s.stepDelta = 0
		return d
	}
	// Natural exit: auto-advance only if we finished (watched ≥ threshold).
	if lastDur > 0 && lastPos >= autoNextThreshold*lastDur {
		return +1
	}
	return 0
}

// baseState builds the PlaybackState template for reports.
func (s *session) baseState(item *mediaserver.MediaItem, dec resolver.Decision) mediaserver.PlaybackState {
	msID := ""
	if dec.Source != nil {
		msID = dec.Source.ID
	}
	// Report the Emby stream index, not mpv's per-type ordinal.
	subIdx := -1
	if dec.SubEmbyIndex > 0 {
		subIdx = dec.SubEmbyIndex
	} else if dec.SubIndex > 0 {
		subIdx = dec.SubIndex
	}
	return mediaserver.PlaybackState{
		ItemID:              item.ID,
		PlaySessionID:       item.PlaySessionID,
		MediaSourceID:       msID,
		CanSeek:             true,
		PlayMethod:          dec.PlayMethod,
		SubtitleStreamIndex: subIdx,
	}
}

// observe delivers one lifecycle event to the configured observer. A panic in
// an observer must never break playback or media-server reporting.
func (s *session) observe(phase PlaybackPhase, item *mediaserver.MediaItem, pos, dur float64, paused bool) {
	obs := s.ctrl.opts.Observer
	if obs == nil || item == nil {
		return
	}
	defer func() {
		if r := recover(); r != nil {
			s.ctrl.log.Error("playback observer panicked", slog.Any("panic", r))
		}
	}()
	obs.ObservePlayback(PlaybackEvent{
		Phase: phase, Item: item, Position: pos, Duration: dur, Paused: paused,
	})
}

func (s *session) reportStop(base mediaserver.PlaybackState, pos float64) {
	st := base
	st.PositionTicks = secToTicks(pos)
	// Use a short detached context so stop still reports after ctx cancel.
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = s.ctrl.opts.Server.ReportStopped(ctx, st)
}

// titleFor picks the best available display title for the player window.
func titleFor(item *mediaserver.MediaItem) string {
	if item.SeriesName != "" && item.Name != "" {
		return item.SeriesName + " - " + item.Name
	}
	if item.Name != "" {
		return item.Name
	}
	if len(item.Sources) > 0 {
		return item.Sources[0].Name
	}
	return ""
}

// --- handle/state accessors used by the controller from other goroutines ---

func (s *session) nowPlaying() *NowPlaying {
	s.mu.Lock()
	np := &NowPlaying{ItemID: s.itemID, Title: s.title, Player: s.playerName, QueueIndex: s.curIndex, QueueLen: len(s.queue)}
	h := s.handle
	tr := s.tracker
	s.mu.Unlock()
	if h != nil {
		if pos, dur, ok := h.Progress(); ok {
			np.Position, np.Duration = pos, dur
		}
	}
	np.Paused = s.isPaused()
	if tr != nil && tr.Markers().HasAny() {
		st := tr.Markers().Status(tr.Active(np.Position))
		np.Skip = &st
	}
	return np
}

// resolveSkipTracker resolves markers for the item and builds a fresh
// tracker. Any failure is logged and disables skipping for this item only.
func (s *session) resolveSkipTracker(item *mediaserver.MediaItem) *skip.Tracker {
	res := s.ctrl.opts.SkipResolver
	if res == nil {
		return nil
	}
	target := SkipTargetFor(item)
	if target.Key == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(s.ctx, 10*time.Second)
	defer cancel()
	m, err := res.Resolve(ctx, target)
	if err != nil {
		s.ctrl.log.Warn("resolve skip markers failed", slog.String("err", err.Error()))
		return nil
	}
	if !m.HasAny() {
		return nil
	}
	return skip.NewTracker(m, s.ctrl.opts.SkipAutoIntro, s.ctrl.opts.SkipAutoOutro)
}

// SkipTargetFor builds the marker target of a cast item from its provider ids
// and season/episode numbers.
func SkipTargetFor(item *mediaserver.MediaItem) skip.Target {
	t := skip.Target{}
	if item == nil {
		return t
	}
	for k, v := range item.ProviderIDs {
		switch strings.ToLower(k) {
		case "tmdb":
			if id, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64); err == nil && id > 0 {
				t.TMDBID = id
			}
		case "imdb":
			t.ImdbID = strings.TrimSpace(v)
		}
	}
	if item.Type == "Episode" || item.SeasonNumber > 0 || item.EpisodeNumber > 0 {
		t.Season, t.Episode = item.SeasonNumber, item.EpisodeNumber
	}
	if item.RunTimeTicks > 0 {
		t.Runtime = ticksToSec(item.RunTimeTicks)
	}
	t.Key = skip.TargetKey(t)
	return t
}

// applySkipDecision seeks the player and shows the player's own message.
func applySkipDecision(h player.Handle, d skip.Decision) {
	_ = h.Control(player.Control{Cmd: player.CtrlSeekAbsolute, SeekSec: d.SeekTo})
	if d.Notify != "" {
		_ = h.Control(player.Control{Cmd: player.CtrlDisplayMsg, Text: d.Notify, TimeoutMs: 2000})
	}
}

// manualSkip jumps to the end of kind's interval for the current item.
func (s *session) manualSkip(kind skip.Kind) error {
	s.mu.Lock()
	tr, h := s.tracker, s.handle
	s.mu.Unlock()
	if tr == nil || h == nil {
		return ErrNoSkip
	}
	_, dur, _ := h.Progress()
	d, ok := tr.Manual(kind, dur)
	if !ok {
		return ErrNoSkip
	}
	applySkipDecision(h, d)
	return nil
}

func (s *session) setHandle(h player.Handle) {
	s.mu.Lock()
	s.handle = h
	s.mu.Unlock()
}

func (s *session) control(c player.Control) {
	s.mu.Lock()
	switch c.Cmd {
	case player.CtrlPause:
		s.paused = true
	case player.CtrlUnpause:
		s.paused = false
	case player.CtrlPlayPause:
		s.paused = !s.paused
	}
	h := s.handle
	s.mu.Unlock()
	if h != nil {
		if err := h.Control(c); err != nil {
			s.ctrl.log.Warn("player control failed", slog.String("err", err.Error()))
		}
	}
}

func (s *session) isPaused() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.paused
}

// advance requests moving to another queue item: it records the delta and quits
// the current player so the run loop applies it.
func (s *session) advance(delta int) {
	s.mu.Lock()
	// With nothing playing the request has no effect and must not be
	// remembered for the next item. "Previous" on the first item is a no-op,
	// not a request to end the whole session.
	if s.handle == nil || (delta < 0 && s.curIndex == 0) {
		s.mu.Unlock()
		return
	}
	s.stepDelta = delta
	h := s.handle
	s.mu.Unlock()
	_ = h.Control(player.Control{Cmd: player.CtrlStop})
}

// stop marks the session as user-stopped and tears down the player + context.
func (s *session) stop() {
	s.mu.Lock()
	s.userStopped = true
	h := s.handle
	s.mu.Unlock()
	if h != nil {
		_ = h.Control(player.Control{Cmd: player.CtrlStop})
	}
	s.cancel()
}
