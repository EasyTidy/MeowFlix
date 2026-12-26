package daemon

// Two-way Trakt sync hooks: settings stored in SQLite (trakt.sync.*), local
// change capture into the sync outbox, and ownership hand-off from the legacy
// real-time scrobble/direct watched push to the sync engine.

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"sync"
	"time"

	"github.com/EasyTidy/MeowFlix/internal/i18n"
	"github.com/EasyTidy/MeowFlix/internal/trakt"
	"github.com/EasyTidy/MeowFlix/internal/traktsync"
	"github.com/EasyTidy/MeowFlix/internal/ui"
	"github.com/EasyTidy/MeowFlix/pkg/scrape"
)

// progressSyncThrottle bounds how often progress ticks are written to the
// outbox during playback (see design §4.3).
const progressSyncThrottle = 10 * time.Second

// metaFirstSyncDone mirrors the sync meta key that records whether the user
// confirmed the initial merge.
const metaFirstSyncDone = "first_sync_done"

// TraktSyncSettings returns the stored two-way sync settings, falling back to
// the defaults when no local library is open or the stored values are invalid.
func (d *Daemon) TraktSyncSettings() traktsync.Settings {
	return d.syncSettings(d.local.Load())
}

func (d *Daemon) syncSettings(st *scrape.Store) traktsync.Settings {
	if st == nil {
		return traktsync.DefaultSettings()
	}
	kv, err := st.Settings()
	if err != nil {
		return traktsync.DefaultSettings()
	}
	s, err := traktsync.ParseSettings(kv)
	if err != nil {
		return traktsync.DefaultSettings()
	}
	return s
}

// syncOwnsWrites reports whether two-way sync currently owns Trakt writes.
// Sync must be enabled AND the initial merge confirmed (first_sync_done=1).
// Until confirmation the legacy real-time scrobble / direct watched push keep
// working and local hooks do not enqueue (ConfirmInitial merges the current
// local state anyway). Disconnect, credential change and account reset clear
// first_sync_done and restore the legacy behavior when still connected.
func (d *Daemon) syncOwnsWrites(st *scrape.Store) bool {
	if st == nil || !d.syncSettings(st).Enabled {
		return false
	}
	v, err := st.SyncMeta(metaFirstSyncDone)
	return err == nil && v == "1"
}

// TraktSaveSyncSettings validates and stores the trakt.sync.* settings and
// reconfigures the scheduler (enable switch / interval).
func (d *Daemon) TraktSaveSyncSettings(s traktsync.Settings) error {
	st := d.local.Load()
	if st == nil {
		return i18n.Errorf(i18n.KeyLibraryLocalDisabled)
	}
	if err := traktsync.ValidateSettings(s); err != nil {
		return err
	}
	if err := st.SetSettings(traktsync.FormatSettings(s)); err != nil {
		return err
	}
	if !s.RealtimeStatus || !s.Enabled {
		d.stopPresence()
	}
	d.configureTraktSync()
	d.wakeEmbyWatch()
	d.publishTrakt()
	return nil
}

// SaveTraktSyncSettings implements ui.Backend.
func (d *Daemon) SaveTraktSyncSettings(s traktsync.Settings) error {
	return d.TraktSaveSyncSettings(s)
}

// traktEntityFor maps a local item to its Trakt sync entity key. Movies use
// their TMDB id; episodes use the parent series' TMDB id plus season/episode.
// Private items are never read from or written to Trakt, so they map to no
// entity even when the rest of the library is unlocked.
func traktEntityFor(st *scrape.Store, it *scrape.Item) (string, bool) {
	if st == nil || hiddenFromTrakt(it) {
		return "", false
	}
	switch it.Kind {
	case scrape.KindMovie:
		if it.TMDBID > 0 {
			return traktsync.MovieEntity(it.TMDBID), true
		}
	case scrape.KindEpisode:
		if it.SeriesKey == "" || it.Season < 0 || it.Episode <= 0 {
			return "", false
		}
		ser, err := st.ItemByKey(scrape.KindSeries, it.SeriesKey)
		if err != nil || ser == nil || ser.TMDBID <= 0 || hiddenFromTrakt(ser) {
			return "", false
		}
		return traktsync.EpisodeEntity(ser.TMDBID, it.Season, it.Episode), true
	}
	return "", false
}

// enqueueTraktChange records a local change in the sync outbox when two-way
// sync is enabled. It returns the mapped entity and whether a row was written;
// disabled sync, private items, items without a TMDB match, and store errors
// return ok=false so callers can count skipped changes.
func (d *Daemon) enqueueTraktChange(st *scrape.Store, it *scrape.Item, field, op string, value float64, at int64) (string, bool) {
	if st == nil || hiddenFromTrakt(it) || !d.syncOwnsWrites(st) {
		return "", false
	}
	return d.enqueueTraktRow(st, it, field, op, value, at)
}

// enqueueTraktRow is enqueueTraktChange without the sync-enabled check, for
// callers that already checked once (e.g. a series expanded to its episodes).
func (d *Daemon) enqueueTraktRow(st *scrape.Store, it *scrape.Item, field, op string, value float64, at int64) (string, bool) {
	if hiddenFromTrakt(it) {
		return "", false
	}
	entity, ok := traktEntityFor(st, it)
	if !ok {
		if d.log != nil {
			d.log.Debug("trakt sync: item skipped (no TMDB match)",
				slog.String("field", field), slog.String("kind", string(it.Kind)), slog.Int64("item_id", it.ID))
		}
		return "", false
	}
	if err := st.EnqueueOutbox(entity, field, op, value, at, it.ID); err != nil {
		if d.log != nil {
			d.log.Warn("trakt sync: enqueue failed",
				slog.String("entity", entity), slog.String("field", field), slog.String("err", err.Error()))
		}
		return entity, false
	}
	return entity, true
}

// deletePendingProgress removes a stale pending progress outbox row for one
// entity (e.g. after unwatching or backfilling watched).
func (d *Daemon) deletePendingProgress(st *scrape.Store, entity string) {
	if st == nil || entity == "" {
		return
	}
	if err := st.DeleteOutbox(entity, "progress"); err != nil && d.log != nil {
		d.log.Warn("trakt sync: clear progress outbox failed",
			slog.String("entity", entity), slog.String("err", err.Error()))
	}
}

// clearPendingProgressForItem drops pending progress outbox rows for every
// entity the item maps to (a series expands to its locally known episodes).
func (d *Daemon) clearPendingProgressForItem(st *scrape.Store, it *scrape.Item) {
	if st == nil || hiddenFromTrakt(it) {
		return
	}
	if it.Kind != scrape.KindSeries {
		if entity, ok := traktEntityFor(st, it); ok {
			d.deletePendingProgress(st, entity)
		}
		return
	}
	eps, _, err := st.ListItems(scrape.Query{
		Kind: scrape.KindEpisode, LibraryID: it.LibraryID, SeriesKey: it.Key,
		Sort: scrape.SortSeasonEp, Limit: 5000,
		// Trakt sync never reads private or adult items.
		Visibility: scrape.Visibility{},
	})
	if err != nil {
		if d.log != nil {
			d.log.Warn("trakt sync: list series episodes failed",
				slog.String("series", it.Key), slog.String("err", err.Error()))
		}
		return
	}
	for i := range eps {
		if entity, ok := traktEntityFor(st, &eps[i]); ok {
			d.deletePendingProgress(st, entity)
		}
	}
}

// enqueueWatchedChange records a manual watched/unwatched change in the sync
// outbox. A series expands into one entry per locally known episode. Clearing
// watched also drops any pending progress outbox for those entities so an old
// rewatch position cannot be pushed back after the unwatch.
func (d *Daemon) enqueueWatchedChange(st *scrape.Store, it *scrape.Item, watched bool, at int64) {
	if hiddenFromTrakt(it) || !d.syncOwnsWrites(st) {
		return
	}
	op, value := "clear", 0.0
	if watched {
		op, value = "set", 1
	}
	if it.Kind != scrape.KindSeries {
		entity, _ := d.enqueueTraktRow(st, it, "watched", op, value, at)
		if !watched && entity != "" {
			d.deletePendingProgress(st, entity)
		}
		return
	}
	eps, _, err := st.ListItems(scrape.Query{
		Kind: scrape.KindEpisode, LibraryID: it.LibraryID, SeriesKey: it.Key,
		Sort: scrape.SortSeasonEp, Limit: 5000,
		// Trakt sync never reads private or adult items.
		Visibility: scrape.Visibility{},
	})
	if err != nil {
		if d.log != nil {
			d.log.Warn("trakt sync: list series episodes failed",
				slog.String("series", it.Key), slog.String("err", err.Error()))
		}
		return
	}
	skipped := 0
	for i := range eps {
		entity, ok := d.enqueueTraktRow(st, &eps[i], "watched", op, value, at)
		if !ok {
			skipped++
		}
		if !watched && entity != "" {
			d.deletePendingProgress(st, entity)
		}
	}
	if skipped > 0 && d.log != nil {
		d.log.Debug("trakt sync: series episodes skipped",
			slog.String("series", it.Key), slog.Int("skipped", skipped))
	}
}

// detectBackfillOnWatched runs series-backfill detection for a locally watched
// item when two-way sync owns Trakt writes. Matched episodes are also detected
// by the sync engine when their outbox is pushed; running it here handles local
// events immediately and covers unmatched series, which never enter the
// outbox. Episodes auto-marked locally without a TMDB mapping are counted as
// skipped.
func (d *Daemon) detectBackfillOnWatched(st *scrape.Store, itemID int64) {
	if st == nil || !d.syncOwnsWrites(st) {
		return
	}
	s := d.syncSettings(st)
	if s.SeriesBackfill == traktsync.BackfillOff {
		return
	}
	cand, err := traktsync.DetectBackfill(st, itemID, s)
	if err != nil {
		if d.log != nil {
			d.log.Warn("trakt sync: backfill detection failed",
				slog.Int64("item_id", itemID), slog.String("err", err.Error()))
		}
		return
	}
	if cand == nil {
		return
	}
	if cand.Skipped > 0 {
		total := d.backfillSkipped.Add(int64(cand.Skipped))
		if d.log != nil {
			d.log.Info("trakt sync: backfill skipped unmatched episodes",
				slog.Int64("item_id", itemID), slog.Int("skipped", cand.Skipped), slog.Int64("total_skipped", total))
		}
	}
	d.publishTrakt()
}

// TraktBackfillSkipped reports how many automatically backfilled episodes could
// not be mapped to Trakt (and so were only marked locally) since the daemon
// started.
func (d *Daemon) TraktBackfillSkipped() int64 {
	return d.backfillSkipped.Load()
}

// progressSyncState tracks one item's playback session for outbox capture:
// whether an explicit "play from start" still owes its first reset_progress,
// and when progress was last enqueued (throttle).
type progressSyncState struct {
	resetPending bool
	resetSent    bool
	lastEnqueue  time.Time
}

// saveLocalProgress stores playback progress locally and, when two-way sync
// owns Trakt writes, records the resulting Trakt change in the outbox. Below
// the watched threshold it enqueues progress.set (or progress.reset_progress
// for the first save of an explicit play-from-start session); at >= 95% the
// local store has marked the item watched, and only the false->true transition
// enqueues watched.set, clears pending progress and triggers a sync. Repeated
// >=95% ticks stay idempotent. final bypasses the in-playback throttle (e.g.
// on stop). It reports whether the local save succeeded.
func (d *Daemon) saveLocalProgress(st *scrape.Store, it *scrape.Item, pos, dur float64, state *progressSyncState, final bool, now time.Time) bool {
	if st == nil || it == nil {
		return false
	}
	// Private items keep local progress only: nothing about them is read from
	// or written to Trakt (no outbox, watched transition, presence or backfill).
	owns := !hiddenFromTrakt(it) && d.syncOwnsWrites(st)
	reached := dur > 0 && pos >= dur*0.95
	wasWatched := false
	if owns && reached {
		if info, err := st.ProgressBatch([]int64{it.ID}); err == nil {
			wasWatched = info[it.ID].Watched
		}
	}
	if err := st.SetProgress(it.ID, pos, dur); err != nil {
		return false
	}
	if !owns {
		return true
	}
	if state == nil {
		state = &progressSyncState{}
	}
	at := now.Unix()
	if reached {
		// The playback is effectively at its end: stop the realtime check-in
		// before Trakt's own runtime timer could auto-mark it watched.
		d.cancelPresenceForItem(it.ID)
		if !wasWatched {
			entity, ok := d.enqueueTraktChange(st, it, "watched", "set", 1, at)
			if ok {
				if err := st.DeleteOutbox(entity, "progress"); err != nil && d.log != nil {
					d.log.Warn("trakt sync: clear progress outbox failed",
						slog.String("entity", entity), slog.String("err", err.Error()))
				}
				// A Check-in may have saved an elapsed-time playback entry on
				// Trakt when it was cancelled; clear it through the outbox so
				// the finished item does not come back as rewatch progress.
				if d.hasTraktPlaybackEcho(entity) {
					_, _ = d.enqueueTraktRow(st, it, "progress", "clear", 0, at)
				}
				state.resetPending = false
				d.requestTraktSync()
			}
			d.detectBackfillOnWatched(st, it.ID)
		} else if entity, ok := traktEntityFor(st, it); ok {
			// Rewatch finished on an already watched item: drop the pending
			// rewatch progress and clear any remote playback position once,
			// while keeping the watched flag and history untouched.
			d.deletePendingProgress(st, entity)
			clear := false
			if syncIt, serr := st.GetSyncItem(entity); serr == nil && syncIt != nil &&
				(syncIt.RemoteProgress > 0 || syncIt.TraktID > 0 || d.hasTraktPlaybackEcho(entity)) {
				if _, ok := d.enqueueTraktRow(st, it, "progress", "clear", 0, at); ok {
					clear = true
				}
			}
			state.resetPending = false
			if clear {
				d.requestTraktSync()
			}
		}
		return true
	}
	if dur <= 0 {
		return true
	}
	// While realtime Check-in status owns the session, in-playback ticks stay
	// local only; the final save on stop pushes progress once through the
	// outbox (which also avoids conflicting with Trakt's elapsed-time check-in
	// progress).
	if !final && d.syncSettings(st).RealtimeStatus {
		return true
	}
	if !final && !state.lastEnqueue.IsZero() && now.Sub(state.lastEnqueue) < progressSyncThrottle {
		return true
	}
	op := "set"
	reset := state.resetPending && !state.resetSent
	if reset {
		op = "reset_progress"
	}
	pct := pos / dur * 100
	if _, ok := d.enqueueTraktChange(st, it, "progress", op, pct, at); ok {
		state.lastEnqueue = now
		if reset {
			state.resetSent = true
		}
		if final && pct < 1 {
			// Trakt cannot store sub-1% progress. If a Check-in had created or
			// updated a playback entry, clear that side effect instead.
			if entity, ok := traktEntityFor(st, it); ok && d.hasTraktPlaybackEcho(entity) {
				_, _ = d.enqueueTraktRow(st, it, "progress", "clear", 0, at)
			}
		}
		// Pauses/stops flush immediately (debounced); in-playback ticks wait for
		// the interval trigger so Trakt is not hit on every throttle window.
		if final {
			d.requestTraktSync()
		}
	}
	return true
}

// ---- sync scheduler lifecycle (design §5.1, §8.3) --------------------------

const (
	defaultTraktSyncDebounce = 4 * time.Second
	traktSyncRunTimeout      = 5 * time.Minute
	traktResetWaitTimeout    = 10 * time.Second
)

// traktSyncScheduler is one running sync scheduler goroutine. The goroutine
// also exits when its context, derived from the daemon's Run context, is
// cancelled.
//
// Stopping is two-tiered: stopSmooth asks the loop to exit without cancelling
// an in-flight sync round (reconfiguration/disable lets the current round
// finish normally), while cancelHard also cancels the context for credential
// resets/disconnect/shutdown. Both are followed by waiting on done.
type traktSyncScheduler struct {
	stop      chan struct{}
	trigger   chan struct{}
	immediate chan struct{}
	done      chan struct{}
	cancel    context.CancelFunc
	once      sync.Once
}

func (s *traktSyncScheduler) stopSmooth() {
	s.once.Do(func() { close(s.stop) })
}

func (s *traktSyncScheduler) cancelHard() {
	s.once.Do(func() { close(s.stop) })
	if s.cancel != nil {
		s.cancel()
	}
}

func waitSchedulerStop(s *traktSyncScheduler) {
	if s != nil {
		<-s.done
	}
}

// syncBaseContext is the daemon Run context, or Background for daemons that
// were not started through Run (unit tests exercise individual methods).
func (d *Daemon) syncBaseContext() context.Context {
	if d.ctx != nil {
		return d.ctx
	}
	return context.Background()
}

// traktConnected reports whether a Trakt access token is stored.
func (d *Daemon) traktConnected(st *scrape.Store) bool {
	if st == nil {
		return false
	}
	kv, err := st.Settings()
	if err != nil {
		return false
	}
	return kv[keyTraktAccess] != ""
}

// configureTraktSync starts, restarts or stops the sync scheduler based on the
// local library, Trakt connection and sync settings. It is called after daemon
// startup/config reload and whenever Trakt credentials or sync settings change.
func (d *Daemon) configureTraktSync() {
	d.traktSyncOpsMu.Lock()
	defer d.traktSyncOpsMu.Unlock()
	d.configureTraktSyncLocked()
}

func (d *Daemon) configureTraktSyncLocked() {
	st := d.local.Load()
	settings := d.syncSettings(st)
	shouldRun := st != nil && d.ctx != nil && d.syncOwnsWrites(st) && d.traktConnected(st)
	if !shouldRun {
		d.stopTraktSyncScheduler() // smooth: let an in-flight round finish
		return
	}
	engine := d.syncEngineFor(st)
	if engine == nil {
		d.stopTraktSyncScheduler()
		return
	}
	var interval time.Duration
	if settings.IntervalMinutes > 0 {
		interval = time.Duration(settings.IntervalMinutes) * time.Minute
	}

	d.traktSyncMu.Lock()
	same := d.traktSyncSched != nil && d.traktSyncSchedEngine == engine && d.traktSyncSchedInterval == interval
	if same {
		d.traktSyncMu.Unlock()
		// A hot reload / settings change is still a sync trigger (design §5.1).
		d.requestTraktSync()
		return
	}
	old := d.traktSyncSched
	d.traktSyncSched = nil
	d.traktSyncSchedEngine = nil
	d.traktSyncSchedInterval = 0
	d.traktSyncMu.Unlock()
	if old != nil {
		// Reconfiguration (interval change / engine rebuild) is smooth: the
		// round in flight finishes normally instead of being cancelled and
		// recording a context-canceled failure/backoff.
		old.stopSmooth()
		waitSchedulerStop(old)
	}

	ctx, cancel := context.WithCancel(d.ctx)
	s := &traktSyncScheduler{
		stop:      make(chan struct{}),
		trigger:   make(chan struct{}, 1),
		immediate: make(chan struct{}, 1),
		done:      make(chan struct{}),
		cancel:    cancel,
	}
	d.traktSyncMu.Lock()
	d.traktSyncSched = s
	d.traktSyncSchedEngine = engine
	d.traktSyncSchedInterval = interval
	d.traktSyncMu.Unlock()
	// Trading/daemon start, connection and config reload are sync triggers
	// (design §5.1); the debounce coalesces them with immediate local changes.
	d.requestTraktSync()
	d.safeGo("trakt sync scheduler", func() {
		d.runTraktSyncScheduler(ctx, s, engine, interval)
	})
}

// takeTraktSyncScheduler detaches the current scheduler without stopping it.
func (d *Daemon) takeTraktSyncScheduler() *traktSyncScheduler {
	d.traktSyncMu.Lock()
	defer d.traktSyncMu.Unlock()
	s := d.traktSyncSched
	d.traktSyncSched = nil
	d.traktSyncSchedEngine = nil
	d.traktSyncSchedInterval = 0
	return s
}

// stopTraktSyncScheduler smoothly stops the scheduler goroutine and drops any
// pending debounce timer. An in-flight sync round is NOT cancelled: it runs to
// completion and only then does the scheduler exit. It is safe to call when no
// scheduler is running.
func (d *Daemon) stopTraktSyncScheduler() {
	s := d.takeTraktSyncScheduler()
	if s != nil {
		s.stopSmooth()
		waitSchedulerStop(s)
	}
}

// cancelTraktSyncScheduler hard-stops the scheduler for resets (disconnect,
// credential change, shutdown): it cancels an in-flight round's context and
// waits for the goroutine to exit.
func (d *Daemon) cancelTraktSyncScheduler() {
	_ = d.cancelTraktSyncSchedulerCtx(context.Background())
}

// cancelTraktSyncSchedulerCtx is cancelTraktSyncScheduler with a bounded wait,
// so disconnect cannot hang behind a wedged sync round.
func (d *Daemon) cancelTraktSyncSchedulerCtx(ctx context.Context) error {
	s := d.takeTraktSyncScheduler()
	if s == nil {
		return nil
	}
	s.cancelHard()
	if ctx == nil {
		ctx = context.Background()
	}
	select {
	case <-s.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// syncEngineFor returns the cached sync engine, building it when the local
// library changed or it was invalidated (credentials/disconnect).
func (d *Daemon) syncEngineFor(st *scrape.Store) *traktsync.Engine {
	if st == nil {
		return nil
	}
	d.traktSyncMu.Lock()
	defer d.traktSyncMu.Unlock()
	if d.traktSyncEngine != nil && d.traktSyncEngineStore == st {
		return d.traktSyncEngine
	}
	engine := d.buildTraktSyncEngine(st)
	d.traktSyncEngine = engine
	d.traktSyncEngineStore = st
	return engine
}

// peekTraktSyncEngine returns the cached engine without building one.
func (d *Daemon) peekTraktSyncEngine() *traktsync.Engine {
	d.traktSyncMu.Lock()
	defer d.traktSyncMu.Unlock()
	if d.traktSyncEngine != nil && d.traktSyncEngineStore == d.local.Load() {
		return d.traktSyncEngine
	}
	return nil
}

func (d *Daemon) buildTraktSyncEngine(st *scrape.Store) *traktsync.Engine {
	if st == nil {
		return nil
	}
	var remote traktsync.Remote
	if d.traktSyncRemote != nil {
		remote = d.traktSyncRemote(st)
	} else if c := d.traktClient(st); c != nil {
		remote = traktsync.NewRemote(c)
	}
	if remote == nil {
		return nil
	}
	opts := traktsync.Options{
		Store:                st,
		Remote:               remote,
		Now:                  d.traktSyncNow,
		Log:                  d.log,
		ActiveEntity:         d.traktActiveEntity,
		IgnoreRemoteProgress: d.shouldIgnoreRemotePlayback,
	}
	return traktsync.New(opts)
}

func (d *Daemon) invalidateTraktSyncEngine() {
	d.traktSyncMu.Lock()
	d.traktSyncEngine = nil
	d.traktSyncEngineStore = nil
	d.traktSyncMu.Unlock()
}

// reconnectTraktSync rebuilds the engine with fresh credentials and restarts
// the scheduler after a successful Trakt authorization.
func (d *Daemon) reconnectTraktSync() {
	d.traktSyncOpsMu.Lock()
	defer d.traktSyncOpsMu.Unlock()
	d.cancelTraktOperations()
	d.cancelTraktSyncScheduler()
	d.invalidateTraktSyncEngine()
	d.configureTraktSyncLocked()
	d.wakeEmbyWatch()
}

// resetTraktSyncState stops the scheduler and clears every piece of Trakt sync
// state while keeping local media, ratings and settings. It waits for an
// in-flight sync round before clearing (Engine.ResetAll acquires the
// single-flight slot).
func (d *Daemon) resetTraktSyncState(st *scrape.Store) error {
	d.traktSyncOpsMu.Lock()
	defer d.traktSyncOpsMu.Unlock()
	// Cancel in-flight manual sync / preview / confirm requests first; their
	// requests inherit traktOpCtx and stop promptly instead of blocking the
	// reset until a slow network timeout.
	d.cancelTraktOperations()
	d.cancelEmbyWatchOp()
	if st != nil {
		if err := st.ClearEmbyWatchPushes(); err != nil && d.log != nil {
			d.log.Warn("clear emby watch push queue failed", slog.String("err", err.Error()))
		}
	}
	ctx, cancel := context.WithTimeout(d.syncBaseContext(), traktResetWaitTimeout)
	defer cancel()
	if err := d.cancelTraktSyncSchedulerCtx(ctx); err != nil {
		return err
	}
	d.traktSyncMu.Lock()
	engine := d.traktSyncEngine
	d.traktSyncEngine = nil
	d.traktSyncEngineStore = nil
	d.traktSyncMu.Unlock()
	if engine != nil {
		return engine.ResetAllContext(ctx)
	}
	if st != nil {
		return st.ResetTraktSyncState()
	}
	return nil
}

// traktActiveEntity returns the sync entity of the item currently playing
// locally, or "" when nothing is playing. The engine defers applying remote
// progress to it while playback continues (design §5.2 step 4).
func (d *Daemon) traktActiveEntity() string {
	st := d.local.Load()
	if st == nil {
		return ""
	}
	np := d.LocalNowPlaying()
	if np == nil || np.ItemID == "" {
		return ""
	}
	id, err := strconv.ParseInt(np.ItemID, 10, 64)
	if err != nil || id <= 0 {
		return ""
	}
	it, err := st.GetItem(id)
	if err != nil || it == nil {
		return ""
	}
	entity, ok := traktEntityFor(st, it)
	if !ok {
		return ""
	}
	return entity
}

// requestTraktSync notifies the scheduler that a local change was recorded.
func (d *Daemon) requestTraktSync() {
	d.traktSyncMu.Lock()
	s := d.traktSyncSched
	d.traktSyncMu.Unlock()
	if s == nil {
		return
	}
	select {
	case s.trigger <- struct{}{}:
	default:
	}
}

// requestTraktSyncNow asks the scheduler for one immediate sync round,
// bypassing the debounce/interval wait (e.g. after playback stops). It still
// runs through the normal outbox/engine/single-flight paths.
func (d *Daemon) requestTraktSyncNow() {
	d.traktSyncMu.Lock()
	s := d.traktSyncSched
	d.traktSyncMu.Unlock()
	if s == nil {
		return
	}
	select {
	case s.immediate <- struct{}{}:
	default:
	}
}

func (d *Daemon) traktSyncDebounceDelay() time.Duration {
	if d.traktSyncDebounce > 0 {
		return d.traktSyncDebounce
	}
	return defaultTraktSyncDebounce
}

func (d *Daemon) newTraktSyncTimer(delay time.Duration) (<-chan time.Time, func()) {
	if d.traktSyncTimerFn != nil {
		return d.traktSyncTimerFn(delay)
	}
	t := time.NewTimer(delay)
	return t.C, func() {
		if !t.Stop() {
			select {
			case <-t.C:
			default:
			}
		}
	}
}

func (d *Daemon) newTraktSyncTicker(interval time.Duration) (<-chan time.Time, func()) {
	if d.traktSyncTickerFn != nil {
		return d.traktSyncTickerFn(interval)
	}
	t := time.NewTicker(interval)
	return t.C, t.Stop
}

// runTraktSyncScheduler coalesces local-change triggers with a debounce window
// and runs a round on each interval tick (if configured) until stopped or the
// daemon context is cancelled.
func (d *Daemon) runTraktSyncScheduler(ctx context.Context, s *traktSyncScheduler, engine *traktsync.Engine, interval time.Duration) {
	defer close(s.done)
	var tickerC <-chan time.Time
	stopTicker := func() {}
	if interval > 0 {
		if ch, stop := d.newTraktSyncTicker(interval); stop != nil || ch != nil {
			tickerC = ch
			if stop != nil {
				stopTicker = stop
			}
		}
	}
	defer stopTicker()

	var debounceC <-chan time.Time
	var cancelDebounce func()
	clearDebounce := func() {
		if debounceC != nil && cancelDebounce != nil {
			cancelDebounce()
		}
		debounceC = nil
		cancelDebounce = nil
	}
	defer clearDebounce()

	for {
		select {
		case <-ctx.Done():
			return
		case <-s.stop:
			return
		case <-s.trigger:
			if debounceC != nil {
				continue // coalesce changes inside the debounce window
			}
			debounceC, cancelDebounce = d.newTraktSyncTimer(d.traktSyncDebounceDelay())
		case <-debounceC:
			debounceC = nil
			cancelDebounce = nil
			d.runScheduledTraktSync(ctx, s, engine, "local change", false)
		case <-s.immediate:
			// A pending debounced trigger would otherwise run a second round
			// right after this one; the immediate round covers it.
			select {
			case <-s.trigger:
			default:
			}
			clearDebounce()
			d.runScheduledTraktSync(ctx, s, engine, "playback stop", true)
		case <-tickerC:
			d.runScheduledTraktSync(ctx, s, engine, "interval", false)
		}
	}
}

func (d *Daemon) runScheduledTraktSync(ctx context.Context, s *traktSyncScheduler, engine *traktsync.Engine, reason string, wait bool) {
	select {
	case <-ctx.Done():
		return
	case <-s.stop:
		return
	default:
	}
	st := d.local.Load()
	if st == nil || engine == nil {
		return
	}
	settings := d.syncSettings(st)
	if !settings.Enabled || !d.syncOwnsWrites(st) {
		return
	}
	runCtx, cancel := context.WithTimeout(ctx, traktSyncRunTimeout)
	defer cancel()
	var (
		sum traktsync.Summary
		err error
	)
	if wait {
		sum, err = engine.RunOnceWait(runCtx, settings)
	} else {
		sum, err = engine.RunOnce(runCtx, settings)
	}
	if err == nil {
		d.clearTraktPlaybackEchoesAfterSync()
	}
	switch {
	case err == nil:
		if d.log != nil && sum.Skipped != 1 {
			d.log.Info("trakt sync round completed",
				slog.String("trigger", reason), slog.Int("pulled", sum.Pulled),
				slog.Int("applied", sum.Applied), slog.Int("pushed", sum.Pushed),
				slog.Int("conflicts", sum.Conflicts), slog.Int("skipped", sum.Skipped))
		}
	case errors.Is(err, traktsync.ErrBackoff), errors.Is(err, traktsync.ErrInitialSyncPending),
		errors.Is(err, context.Canceled):
		// Expected states (or a hard reset cancelling this round); the engine
		// does not persist cancelled rounds as errors/backoff.
	default:
		if d.log != nil {
			d.log.Warn("trakt sync failed", slog.String("trigger", reason), slog.String("err", err.Error()))
		}
	}
	d.publishTrakt()
	if err == nil && sum.Applied > 0 {
		d.publishLibrary()
	}
	if hook := d.traktSyncAfterRun; hook != nil {
		hook(sum, err)
	}
}

// ---- sync Backend methods ---------------------------------------------------

// requireTraktSyncEngine returns the cached engine for the current local store.
func (d *Daemon) requireTraktSyncEngine() (*traktsync.Engine, *scrape.Store, error) {
	st := d.local.Load()
	if st == nil {
		return nil, nil, i18n.Errorf(i18n.KeyLibraryLocalDisabled)
	}
	engine := d.syncEngineFor(st)
	if engine == nil {
		return nil, nil, traktsync.ErrEngineNotConfigured
	}
	return engine, st, nil
}

// TraktSyncRun implements ui.Backend: run one sync round now. If a round is
// already in flight, the manual request queues behind it (bounded by the run
// timeout) and then executes once, so the click gets a fresh round instead of
// a false success (design §5.1).
func (d *Daemon) TraktSyncRun() error {
	st := d.local.Load()
	if st == nil {
		return i18n.Errorf(i18n.KeyLibraryLocalDisabled)
	}
	settings := d.syncSettings(st)
	if !settings.Enabled {
		return traktsync.ErrSyncDisabled
	}
	if !d.traktConnected(st) {
		return trakt.ErrNotConnected
	}
	engine := d.syncEngineFor(st)
	if engine == nil {
		return traktsync.ErrEngineNotConfigured
	}
	ctx, cancel := d.traktOpContext(d.syncBaseContext(), traktSyncRunTimeout)
	defer cancel()
	sum, err := engine.RunOnceWait(ctx, settings)
	if err == nil {
		d.clearTraktPlaybackEchoesAfterSync()
	}
	d.publishTrakt()
	if err == nil && sum.Applied > 0 {
		d.publishLibrary()
	}
	return err
}

// TraktSyncPreview implements ui.Backend: summarize the first-sync merge
// without writing anything.
func (d *Daemon) TraktSyncPreview(ctx context.Context) (*traktsync.Preview, error) {
	st := d.local.Load()
	if st == nil {
		return nil, i18n.Errorf(i18n.KeyLibraryLocalDisabled)
	}
	if !d.traktConnected(st) {
		return nil, trakt.ErrNotConnected
	}
	engine := d.syncEngineFor(st)
	if engine == nil {
		return nil, traktsync.ErrEngineNotConfigured
	}
	if ctx == nil {
		ctx = d.syncBaseContext()
	}
	ctx, cancel := d.traktOpContext(ctx, traktSyncRunTimeout)
	defer cancel()
	pv, err := engine.Preview(ctx, d.syncSettings(st))
	d.publishTrakt()
	return pv, err
}

// TraktConfirmInitialSync implements ui.Backend.
func (d *Daemon) TraktConfirmInitialSync(ctx context.Context) error {
	st := d.local.Load()
	if st == nil {
		return i18n.Errorf(i18n.KeyLibraryLocalDisabled)
	}
	if !d.traktConnected(st) {
		return trakt.ErrNotConnected
	}
	engine := d.syncEngineFor(st)
	if engine == nil {
		return traktsync.ErrEngineNotConfigured
	}
	if ctx == nil {
		ctx = d.syncBaseContext()
	}
	ctx, cancel := d.traktOpContext(ctx, traktSyncRunTimeout)
	defer cancel()
	err := engine.ConfirmInitial(ctx, d.syncSettings(st))
	if err == nil {
		// Ownership of Trakt writes switches to sync only after confirmation:
		// start the scheduler (and trigger a round) now that first_sync_done=1.
		d.configureTraktSync()
		d.publishLibrary()
	}
	d.publishTrakt()
	return err
}

// TraktSyncConflicts implements ui.Backend: recent conflicts, pending and
// resolved.
func (d *Daemon) TraktSyncConflicts() ([]traktsync.Conflict, error) {
	engine, _, err := d.requireTraktSyncEngine()
	if err != nil {
		return nil, err
	}
	return engine.Conflicts(50)
}

// ResolveTraktSyncConflict implements ui.Backend.
func (d *Daemon) ResolveTraktSyncConflict(id int64, choice string) error {
	if id <= 0 {
		return fmt.Errorf("trakt sync: invalid conflict id %d", id)
	}
	switch choice {
	case "local", "remote", "farthest", "latest":
	default:
		return fmt.Errorf("trakt sync: invalid conflict choice %q (expected local, remote, farthest or latest)", choice)
	}
	engine, _, err := d.requireTraktSyncEngine()
	if err != nil {
		return err
	}
	ctx, cancel := d.traktOpContext(d.syncBaseContext(), traktSyncRunTimeout)
	defer cancel()
	err = engine.ResolveConflict(ctx, id, choice)
	if err == nil {
		d.publishLibrary()
	}
	d.publishTrakt()
	return err
}

// TraktBackfillCandidates implements ui.Backend.
func (d *Daemon) TraktBackfillCandidates() ([]traktsync.BackfillCandidate, error) {
	engine, _, err := d.requireTraktSyncEngine()
	if err != nil {
		return nil, err
	}
	return engine.BackfillCandidates()
}

// ResolveTraktBackfill implements ui.Backend.
func (d *Daemon) ResolveTraktBackfill(libraryID int64, seriesKey, choice string) error {
	if libraryID < 0 {
		return fmt.Errorf("trakt sync: invalid library id %d", libraryID)
	}
	if seriesKey == "" {
		return errors.New("trakt sync: series key is required")
	}
	switch choice {
	case "local", "sync", "dismiss":
	default:
		return fmt.Errorf("trakt sync: invalid backfill choice %q (expected local, sync or dismiss)", choice)
	}
	engine, _, err := d.requireTraktSyncEngine()
	if err != nil {
		return err
	}
	ctx, cancel := d.traktOpContext(d.syncBaseContext(), traktSyncRunTimeout)
	defer cancel()
	err = engine.ResolveBackfill(ctx, libraryID, seriesKey, choice)
	if err == nil {
		if choice == "sync" {
			// "Mark and sync" enqueues watched.set rows; trigger a round even
			// when the interval is manual (0) so they push promptly.
			d.requestTraktSync()
		}
		d.publishLibrary()
	}
	d.publishTrakt()
	return err
}

// traktSyncSummary builds the sync part of TraktStatus. It reads the cached
// engine when present (accurate Syncing flag) and otherwise a lightweight
// store-only engine so status never creates a cached engine or hits the network.
func (d *Daemon) traktSyncSummary(st *scrape.Store) *ui.SyncSummary {
	if st == nil {
		return nil
	}
	settings := d.syncSettings(st)
	engine := d.peekTraktSyncEngine()
	if engine == nil {
		engine = traktsync.New(traktsync.Options{Store: st, Log: d.log})
	}
	ss := engine.Status()
	backfill := 0
	if cands, err := engine.BackfillCandidates(); err == nil {
		backfill = len(cands)
	}
	return &ui.SyncSummary{
		Enabled:            settings.Enabled,
		Syncing:            ss.Syncing,
		LastSyncAt:         ss.LastSyncAt,
		LastError:          ss.LastError,
		Pending:            ss.Pending,
		PendingConflicts:   ss.PendingConflicts,
		BackfillCandidates: backfill,
		NeedsInitialSync:   ss.NeedsInitialSync,
		FirstSyncDone:      ss.FirstSyncDone,
		NextRetryAt:        ss.NextRetryAt,
		BackfillSkipped:    d.TraktBackfillSkipped(),
	}
}
