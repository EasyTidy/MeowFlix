package traktsync

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/EasyTidy/MeowFlix/internal/trakt"
	"github.com/EasyTidy/MeowFlix/pkg/scrape"
)

// ErrInitialSyncPending is returned when two-way sync has not completed its
// first-run confirmation yet, or when the connected Trakt account changed and
// the sync metadata was reset.
var ErrInitialSyncPending = errors.New("trakt: initial sync confirmation required")

// ErrBackoff is returned by RunOnce when a previous failure scheduled a retry
// in the future (see design §10). No Remote method is called while backing off.
var ErrBackoff = errors.New("trakt: sync backing off after failure")

// ErrConflictStale is returned by ResolveConflict when a newer local change
// superseded the pending conflict. The new outbox row, the pending conflict
// and the stored baseline are left untouched.
var ErrConflictStale = errors.New("trakt sync: conflict superseded by a newer local change")

// Stable sentinel errors for state conditions the UI maps to localized
// messages and codes instead of exposing raw English text.
var (
	ErrSyncDisabled        = errors.New("trakt sync: two-way sync is disabled")
	ErrSyncBusy            = errors.New("trakt sync: sync already in progress")
	ErrEngineNotConfigured = errors.New("trakt sync: engine not configured")
)

const (
	metaFirstSyncDone   = "first_sync_done"
	metaLastActivities  = "last_activities"
	metaLastSyncAt      = "last_sync_at"
	metaLastError       = "last_error"
	metaBackoffFailures = "backoff_failures"
	metaNextRetryAt     = "next_retry_at"

	settingTraktAccountID = "trakt.account_id"

	syncPageLimit    = 100
	syncMaxPages     = 1000
	historyBatchSize = 100
)

// backoffDelays is the failure retry schedule from design §10:
// 1m, 5m, 15m, 30m, then capped at 1h.
var backoffDelays = []time.Duration{
	time.Minute,
	5 * time.Minute,
	15 * time.Minute,
	30 * time.Minute,
	time.Hour,
}

// SyncStatus is the observable state of the sync engine (design §8.3).
type SyncStatus struct {
	LastSyncAt       int64  `json:"last_sync_at"`
	LastError        string `json:"last_error"`
	Pending          int    `json:"pending"`
	PendingConflicts int    `json:"pending_conflicts"`
	Syncing          bool   `json:"syncing"`
	FirstSyncDone    bool   `json:"first_sync_done"`
	NeedsInitialSync bool   `json:"needs_initial_sync"`
	NextRetryAt      int64  `json:"next_retry_at,omitempty"`
}

// Options configures an Engine.
type Options struct {
	Store        *scrape.Store
	Remote       Remote
	Now          func() time.Time
	Log          *slog.Logger
	ActiveEntity func() string
	// IgnoreRemoteProgress reports whether remote playback progress changes
	// for entity must be left out of this round (e.g. a Trakt Check-in session
	// whose elapsed-time progress is an echo of local playback, not a remote
	// edit). Other remote fields are still merged normally.
	IgnoreRemoteProgress func(entity string) bool
}

// Summary reports the work done by one RunOnce call. Pulled counts remote
// snapshot entries observed or changed; Applied counts entities whose local
// state changed; Pushed counts push operations sent successfully; Conflicts
// counts conflicts recorded; Skipped counts unmatched/skipped entries and
// local-only fallbacks. A concurrent RunOnce call that finds a run already in
// flight returns Summary{Skipped: 1} and a nil error.
type Summary struct {
	Pulled    int
	Applied   int
	Pushed    int
	Conflicts int
	Skipped   int
}

// Engine runs incremental two-way sync rounds between the local store and
// Trakt. It is safe for concurrent use; only one RunOnce executes at a time.
type Engine struct {
	store                *scrape.Store
	remote               Remote
	now                  func() time.Time
	log                  *slog.Logger
	activeEntity         func() string
	ignoreRemoteProgress func(entity string) bool
	maxPages             int // pagination cap; 0 = syncMaxPages (tests inject smaller)

	mu      sync.Mutex
	syncing bool
	done    chan struct{}
}

// New builds an Engine from opts. Missing Now/Log fall back to time.Now and
// slog.Default.
func New(opts Options) *Engine {
	e := &Engine{
		store:                opts.Store,
		remote:               opts.Remote,
		now:                  opts.Now,
		log:                  opts.Log,
		activeEntity:         opts.ActiveEntity,
		ignoreRemoteProgress: opts.IgnoreRemoteProgress,
	}
	if e.now == nil {
		e.now = time.Now
	}
	if e.log == nil {
		e.log = slog.Default()
	}
	return e
}

// acquire marks a sync operation in flight. It reports false when another
// operation is already running.
func (e *Engine) acquire() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.syncing {
		return false
	}
	e.syncing = true
	e.done = make(chan struct{})
	return true
}

// acquireWait claims the single-flight slot, waiting for an in-flight sync
// operation to finish first. ResetAll uses it so a running round cannot write
// stale sync state back after the reset.
func (e *Engine) acquireWait() {
	_ = e.acquireWaitContext(context.Background())
}

// acquireWaitContext is acquireWait with cancellation, so a reset can stop
// waiting when its caller (disconnect) cancels in-flight operations.
func (e *Engine) acquireWaitContext(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	for {
		e.mu.Lock()
		if !e.syncing {
			e.syncing = true
			e.done = make(chan struct{})
			e.mu.Unlock()
			return nil
		}
		ch := e.done
		e.mu.Unlock()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ch:
		}
	}
}

func (e *Engine) release() {
	e.mu.Lock()
	e.syncing = false
	if e.done != nil {
		close(e.done)
		e.done = nil
	}
	e.mu.Unlock()
}

// RunOnce executes one incremental sync round: pull remote changes, merge,
// apply locally, push pending local changes and update the cursor/baseline.
//
// If another RunOnce is already in flight it is skipped immediately and
// Summary{Skipped: 1} is returned with a nil error.
func (e *Engine) RunOnce(ctx context.Context, s Settings) (Summary, error) {
	if e == nil || e.store == nil || e.remote == nil {
		return Summary{}, ErrEngineNotConfigured
	}
	if !e.acquire() {
		return Summary{Skipped: 1}, nil
	}
	defer e.release()
	return e.runOnce(ctx, s)
}

// RunOnceWait executes one sync round after any in-flight operation finishes.
// Unlike RunOnce it never silently skips: a concurrent caller queues behind
// the running round (waiting at most until ctx is done) and then runs once
// itself. Manual "sync now" uses it so a click during an in-flight round is
// guaranteed a fresh round after the current one completes (design §5.1).
func (e *Engine) RunOnceWait(ctx context.Context, s Settings) (Summary, error) {
	if e == nil || e.store == nil || e.remote == nil {
		return Summary{}, ErrEngineNotConfigured
	}
	if ctx == nil {
		ctx = context.Background()
	}
	for {
		e.mu.Lock()
		if !e.syncing {
			e.syncing = true
			e.done = make(chan struct{})
			e.mu.Unlock()
			break
		}
		ch := e.done
		e.mu.Unlock()
		select {
		case <-ctx.Done():
			return Summary{}, ctx.Err()
		case <-ch:
		}
	}
	defer e.release()
	return e.runOnce(ctx, s)
}

// runOnce runs one round while the single-flight slot is held. A round
// cancelled by a caller (e.g. disconnect/reset) must not persist last_error or
// backoff state: those are user-visible and would poison the next sync.
func (e *Engine) runOnce(ctx context.Context, s Settings) (Summary, error) {
	if waiting, next := e.inBackoff(); waiting {
		if e.log != nil {
			e.log.Info("trakt sync skipped: backing off", slog.Int64("next_retry_at", next))
		}
		return Summary{}, ErrBackoff
	}

	sum, err := e.run(ctx, s)
	if err != nil {
		if !errors.Is(err, ErrInitialSyncPending) && !errors.Is(err, context.Canceled) {
			e.recordError(err)
			e.scheduleBackoff(err)
		}
		if e.log != nil {
			e.log.Info("trakt sync round finished", slog.Int("pulled", sum.Pulled), slog.Int("applied", sum.Applied),
				slog.Int("pushed", sum.Pushed), slog.Int("conflicts", sum.Conflicts), slog.Int("skipped", sum.Skipped),
				slog.Bool("ok", false))
		}
		return sum, err
	}
	if e.log != nil {
		e.log.Info("trakt sync round finished", slog.Int("pulled", sum.Pulled), slog.Int("applied", sum.Applied),
			slog.Int("pushed", sum.Pushed), slog.Int("conflicts", sum.Conflicts), slog.Int("skipped", sum.Skipped),
			slog.Bool("ok", true))
	}
	return sum, nil
}

func (e *Engine) run(ctx context.Context, s Settings) (Summary, error) {
	var sum Summary
	if err := e.checkAccount(ctx); err != nil {
		return sum, err
	}
	done, err := e.store.SyncMeta(metaFirstSyncDone)
	if err != nil {
		return sum, err
	}
	if done != "1" {
		return sum, ErrInitialSyncPending
	}

	prev, err := e.loadLastActivities()
	if err != nil {
		return sum, err
	}
	cur, err := e.remote.LastActivities(ctx)
	if err != nil {
		return sum, fmt.Errorf("trakt sync: last activities: %w", err)
	}
	if cur == nil {
		cur = &trakt.LastActivities{}
	}

	for round := 0; round < 2; round++ {
		histCh, pbCh, ratCh := diffActivities(prev, cur)
		changed := histCh || pbCh || ratCh
		rsum, err := e.round(ctx, s, histCh, pbCh, ratCh)
		addSummary(&sum, rsum)
		if err != nil {
			return sum, err
		}
		if err := e.saveSuccess(cur); err != nil {
			return sum, err
		}
		if round >= 1 || (!changed && rsum.Pushed == 0 && rsum.Applied == 0) {
			return sum, nil
		}
		next, err := e.remote.LastActivities(ctx)
		if err != nil {
			if e.log != nil {
				e.log.Warn("trakt sync: convergence check failed", slog.String("err", err.Error()))
			}
			return sum, nil
		}
		if next == nil || sameActivities(cur, next) {
			return sum, nil
		}
		prev = cur
		cur = next
	}
	return sum, nil
}

func addSummary(dst *Summary, src Summary) {
	dst.Pulled += src.Pulled
	dst.Applied += src.Applied
	dst.Pushed += src.Pushed
	dst.Conflicts += src.Conflicts
	dst.Skipped += src.Skipped
}

func (e *Engine) checkAccount(ctx context.Context) error {
	return e.checkAccountMode(ctx, true)
}

// checkAccountReadOnly validates the account without writing a missing
// account id, so Preview stays write-free for a fresh connection.
func (e *Engine) checkAccountReadOnly(ctx context.Context) error {
	return e.checkAccountMode(ctx, false)
}

func (e *Engine) checkAccountMode(ctx context.Context, writeMissing bool) error {
	remoteID, err := e.remote.AccountID(ctx)
	if err != nil {
		return fmt.Errorf("trakt sync: account id: %w", err)
	}
	kv, err := e.store.Settings()
	if err != nil {
		return err
	}
	localID := kv[settingTraktAccountID]
	switch {
	case localID == "":
		if writeMissing {
			if err := e.store.SetSettings(map[string]string{settingTraktAccountID: remoteID}); err != nil {
				return err
			}
		}
	case localID != remoteID:
		if err := e.store.ResetTraktSyncState(); err != nil {
			return err
		}
		if err := e.store.SetSettings(map[string]string{settingTraktAccountID: remoteID}); err != nil {
			return err
		}
		if err := e.store.SetSyncMeta(metaFirstSyncDone, "0"); err != nil {
			return err
		}
		return ErrInitialSyncPending
	}
	return nil
}

func (e *Engine) loadLastActivities() (*trakt.LastActivities, error) {
	raw, err := e.store.SyncMeta(metaLastActivities)
	if err != nil {
		return nil, err
	}
	if raw == "" {
		return nil, nil
	}
	var la trakt.LastActivities
	if err := json.Unmarshal([]byte(raw), &la); err != nil {
		// A corrupt cursor is treated as absent so the next round re-pulls.
		return nil, nil
	}
	return &la, nil
}

func (e *Engine) saveSuccess(la *trakt.LastActivities) error {
	data, err := json.Marshal(la)
	if err != nil {
		return err
	}
	if err := e.store.SetSyncMeta(metaLastActivities, string(data)); err != nil {
		return err
	}
	if err := e.store.SetSyncMeta(metaLastSyncAt, strconv.FormatInt(e.now().Unix(), 10)); err != nil {
		return err
	}
	if err := e.store.DeleteSyncMeta(metaLastError); err != nil {
		return err
	}
	if err := e.store.DeleteSyncMeta(metaBackoffFailures); err != nil {
		return err
	}
	return e.store.DeleteSyncMeta(metaNextRetryAt)
}

// inBackoff reports whether the stored next_retry_at is still in the future.
func (e *Engine) inBackoff() (bool, int64) {
	raw, err := e.store.SyncMeta(metaNextRetryAt)
	if err != nil || raw == "" {
		return false, 0
	}
	at, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || at <= 0 {
		return false, 0
	}
	return e.now().Unix() < at, at
}

// scheduleBackoff persists the incremented failure count and the next retry
// time. An error exposing RetryAfter() time.Duration overrides the default
// 1m/5m/15m/30m/1h schedule.
func (e *Engine) scheduleBackoff(err error) {
	if e == nil || e.store == nil {
		return
	}
	failures := 0
	if raw, serr := e.store.SyncMeta(metaBackoffFailures); serr == nil && raw != "" {
		if n, perr := strconv.Atoi(raw); perr == nil && n > 0 {
			failures = n
		}
	}
	failures++
	delay := backoffDelay(failures)
	var ra interface{ RetryAfter() time.Duration }
	if errors.As(err, &ra) {
		if d := ra.RetryAfter(); d > 0 {
			delay = d
		}
	}
	next := e.now().Add(delay).Unix()
	if serr := e.store.SetSyncMeta(metaBackoffFailures, strconv.Itoa(failures)); serr != nil && e.log != nil {
		e.log.Warn("trakt sync: store backoff failures failed", slog.String("err", serr.Error()))
	}
	if serr := e.store.SetSyncMeta(metaNextRetryAt, strconv.FormatInt(next, 10)); serr != nil && e.log != nil {
		e.log.Warn("trakt sync: store next_retry_at failed", slog.String("err", serr.Error()))
	}
}

func backoffDelay(failures int) time.Duration {
	if failures <= 0 {
		return 0
	}
	if failures > len(backoffDelays) {
		failures = len(backoffDelays)
	}
	return backoffDelays[failures-1]
}

func (e *Engine) recordError(err error) {
	if e.store != nil {
		if serr := e.store.SetSyncMeta(metaLastError, err.Error()); serr != nil && e.log != nil {
			e.log.Warn("trakt sync: store last_error failed", slog.String("err", serr.Error()))
		}
	}
}

// diffActivities reports which remote categories changed since prev.
func diffActivities(prev, cur *trakt.LastActivities) (history, playback, ratings bool) {
	if cur == nil {
		cur = &trakt.LastActivities{}
	}
	if prev == nil {
		return true, true, true
	}
	history = !prev.Movies.WatchedAt.Equal(cur.Movies.WatchedAt) ||
		!prev.Episodes.WatchedAt.Equal(cur.Episodes.WatchedAt) ||
		!prev.Shows.WatchedAt.Equal(cur.Shows.WatchedAt)
	playback = !prev.Movies.PlaybackAt.Equal(cur.Movies.PlaybackAt) ||
		!prev.Episodes.PlaybackAt.Equal(cur.Episodes.PlaybackAt) ||
		!prev.Shows.PlaybackAt.Equal(cur.Shows.PlaybackAt)
	ratings = !prev.Movies.RatedAt.Equal(cur.Movies.RatedAt) ||
		!prev.Episodes.RatedAt.Equal(cur.Episodes.RatedAt) ||
		!prev.Shows.RatedAt.Equal(cur.Shows.RatedAt)
	return history, playback, ratings
}

func sameActivities(a, b *trakt.LastActivities) bool {
	if a == nil || b == nil {
		return a == b
	}
	h, p, r := diffActivities(a, b)
	return !h && !p && !r
}

// Status reports the current sync status from stored metadata and tables.
func (e *Engine) Status() SyncStatus {
	var st SyncStatus
	if e == nil {
		return st
	}
	e.mu.Lock()
	st.Syncing = e.syncing
	e.mu.Unlock()
	if e.store == nil {
		return st
	}
	if v, err := e.store.SyncMeta(metaLastSyncAt); err == nil && v != "" {
		if n, perr := strconv.ParseInt(v, 10, 64); perr == nil {
			st.LastSyncAt = n
		}
	}
	if v, err := e.store.SyncMeta(metaLastError); err == nil {
		st.LastError = v
	}
	if v, err := e.store.SyncMeta(metaNextRetryAt); err == nil && v != "" {
		if n, perr := strconv.ParseInt(v, 10, 64); perr == nil {
			st.NextRetryAt = n
		}
	}
	if v, err := e.store.SyncMeta(metaFirstSyncDone); err == nil {
		st.FirstSyncDone = v == "1"
	}
	st.NeedsInitialSync = !st.FirstSyncDone
	if list, err := e.store.Outbox(); err == nil {
		st.Pending = len(list)
	}
	if list, err := e.store.PendingConflicts(); err == nil {
		st.PendingConflicts = len(list)
	}
	return st
}

// Conflicts returns up to limit recorded conflicts (pending and historical),
// newest first. A limit <= 0 defaults to 50.
func (e *Engine) Conflicts(limit int) ([]Conflict, error) {
	if e == nil || e.store == nil {
		return nil, ErrEngineNotConfigured
	}
	recs, err := e.store.ListConflicts(limit)
	if err != nil {
		return nil, err
	}
	out := make([]Conflict, 0, len(recs))
	for _, r := range recs {
		out = append(out, Conflict{
			ID: r.ID, Entity: r.Entity, Field: r.Field,
			LocalValue: r.LocalValue, RemoteValue: r.RemoteValue,
			LocalAt: r.LocalAt, RemoteAt: r.RemoteAt,
			Resolution: r.Resolution, ResolvedValue: r.ResolvedValue,
			CreatedAt: r.CreatedAt, ResolvedAt: r.ResolvedAt,
		})
	}
	return out, nil
}

// ---- initial sync (preview / confirm) --------------------------------------

// Preview summarizes the first-sync merge without modifying local or remote
// state. Backfill counts are populated by the series-backfill stage.
type Preview struct {
	WatchedRemote     int      `json:"watched_remote"`
	WatchedLocal      int      `json:"watched_local"`
	ProgressConflicts int      `json:"progress_conflicts"`
	RatingConflicts   int      `json:"rating_conflicts"`
	Unmatched         int      `json:"unmatched"`
	BackfillSeries    int      `json:"backfill_series"`
	BackfillEpisodes  int      `json:"backfill_episodes"`
	Examples          []string `json:"examples"`
}

// Preview pulls the remote state and compares it with the local library to
// report what the first sync would merge. It performs no writes; a changed
// Trakt account is the sole exception (the old sync state is reset and
// ErrInitialSyncPending is returned so the caller can preview again).
func (e *Engine) Preview(ctx context.Context, s Settings) (*Preview, error) {
	if e == nil || e.store == nil || e.remote == nil {
		return nil, ErrEngineNotConfigured
	}
	if err := e.checkAccountReadOnly(ctx); err != nil {
		return nil, err
	}
	now := e.now().Unix()
	histEvents, err := e.fetchHistory(ctx)
	if err != nil {
		return nil, fmt.Errorf("trakt sync: preview history: %w", err)
	}
	hist, err := e.historySnapshot(histEvents, now)
	if err != nil {
		return nil, err
	}
	pbEntries, err := e.fetchPlayback(ctx)
	if err != nil {
		return nil, fmt.Errorf("trakt sync: preview playback: %w", err)
	}
	pb := playbackSnapshot(pbEntries, now)
	ratItems, err := e.fetchRatings(ctx)
	if err != nil {
		return nil, fmt.Errorf("trakt sync: preview ratings: %w", err)
	}
	ratings := ratingsSnapshot(ratItems, now)
	locals, unmatched, err := e.localSyncState()
	if err != nil {
		return nil, err
	}

	pv := &Preview{WatchedRemote: len(hist), Unmatched: unmatched}
	for _, entity := range sortedKeys(locals) {
		ls := locals[entity]
		if ls.watched {
			pv.WatchedLocal++
		}
		if ls.progress > progressEpsilon {
			if r, ok := pb[entity]; ok && r.progress > progressEpsilon && math.Abs(ls.progress-r.progress) > progressTolerance {
				pv.ProgressConflicts++
				pv.Examples = append(pv.Examples, fmt.Sprintf("%s progress: local %s vs trakt %s",
					entity, formatPercent(ls.progress), formatPercent(r.progress)))
			}
		}
		if ls.rating > 0 {
			if r, ok := ratings[entity]; ok && r.rating > 0 && ls.rating != r.rating {
				pv.RatingConflicts++
				pv.Examples = append(pv.Examples, fmt.Sprintf("%s rating: local %s vs trakt %s",
					entity, formatRating(ls.rating), formatRating(r.rating)))
			}
		}
	}
	if normalizeBackfillPolicy(s) != BackfillOff {
		bs, be, err := e.previewBackfill(hist)
		if err != nil {
			return nil, err
		}
		pv.BackfillSeries, pv.BackfillEpisodes = bs, be
	}
	return pv, nil
}

type localEntityState struct {
	entity     string
	watched    bool
	watchedAt  int64
	progress   float64
	progressAt int64
	rating     int
	ratingAt   int64
	itemIDs    []int64
}

// localSyncState reads the current watched/progress/rating state of every
// locally mapped movie and episode. Local media items without a usable TMDB
// mapping are counted as unmatched instead.
func (e *Engine) localSyncState() (map[string]*localEntityState, int, error) {
	libs, err := e.store.Libraries()
	if err != nil {
		return nil, 0, err
	}
	out := map[string]*localEntityState{}
	unmatched := 0
	for _, lib := range libs {
		items, err := e.store.ItemsByLibrary(lib.ID)
		if err != nil {
			return nil, 0, err
		}
		seriesTMDB := map[string]int64{}
		for _, it := range items {
			if it != nil && it.Kind == scrape.KindSeries && it.TMDBID > 0 && !it.Private && !it.Adult {
				seriesTMDB[it.Key] = it.TMDBID
			}
		}
		keys := make([]string, 0, len(items))
		for k := range items {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		var media []*scrape.Item
		var ids []int64
		for _, k := range keys {
			it := items[k]
			if it == nil || (it.Kind != scrape.KindMovie && it.Kind != scrape.KindEpisode) {
				continue
			}
			// Private and adult items are never read or synced with Trakt.
			if it.Private || it.Adult {
				continue
			}
			media = append(media, it)
			ids = append(ids, it.ID)
		}
		watchInfo, err := e.store.ProgressBatch(ids)
		if err != nil {
			return nil, 0, err
		}
		ratings, err := e.store.UserRatings(ids)
		if err != nil {
			return nil, 0, err
		}
		for _, it := range media {
			var entity string
			switch it.Kind {
			case scrape.KindMovie:
				if it.TMDBID <= 0 {
					unmatched++
					continue
				}
				entity = MovieEntity(it.TMDBID)
			case scrape.KindEpisode:
				if it.SeriesKey == "" || it.Season < 0 || it.Episode <= 0 {
					unmatched++
					continue
				}
				tmdb := seriesTMDB[it.SeriesKey]
				if tmdb <= 0 {
					ser, serr := e.store.ItemByKey(scrape.KindSeries, it.SeriesKey)
					if serr != nil {
						return nil, 0, serr
					}
					if ser != nil && !ser.Private && !ser.Adult {
						tmdb = ser.TMDBID
					}
				}
				if tmdb <= 0 {
					unmatched++
					continue
				}
				entity = EpisodeEntity(tmdb, it.Season, it.Episode)
			}
			st := out[entity]
			if st == nil {
				st = &localEntityState{entity: entity}
				out[entity] = st
			}
			st.itemIDs = append(st.itemIDs, it.ID)
			w := watchInfo[it.ID]
			if w.Watched {
				st.watched = true
				if w.WatchedAt > st.watchedAt {
					st.watchedAt = w.WatchedAt
				}
			}
			if w.Duration > 0 && w.Position > 0 {
				pct := clampPercent(w.Position / w.Duration * 100)
				if pct > st.progress {
					st.progress = pct
				}
				at, ok, serr := e.store.ProgressUpdatedAt(it.ID)
				if serr != nil {
					return nil, 0, serr
				}
				if ok && at > st.progressAt {
					st.progressAt = at
				}
			}
			if r := ratings[it.ID]; r > 0 {
				at, ok, serr := e.store.UserRatingUpdatedAt(it.ID)
				if serr != nil {
					return nil, 0, serr
				}
				if !ok {
					at = 0
				}
				if st.rating == 0 || at >= st.ratingAt {
					st.rating = r
					st.ratingAt = at
				}
			}
		}
	}
	return out, unmatched, nil
}

type initialPlan struct {
	it  *scrape.SyncItem
	ids []int64

	localApply LocalApply

	baseWatched   bool
	baseWatchedAt int64
	remWatched    bool
	remWatchedAt  int64
	pushWatched   bool

	baseProgress      float64
	remProgress       float64
	remProgressAt     int64
	traktID           int64
	pushProgress      bool
	pushProgressVal   float64
	pushProgressClear bool
	pendingProgress   bool

	baseRating    int
	remRating     int
	remRatedAt    int64
	pushRating    bool
	pushRatingVal int
	pendingRating bool

	localProgress   float64
	localRating     int
	localProgressAt int64
	localRatingAt   int64

	conflicts []scrape.ConflictRecord
}

// ConfirmInitial merges the current local state with Trakt for the first time
// and records the resulting baseline: watched is a union, progress follows the
// progress policy, rating follows the rating policy, and only local-only
// fields are pushed to Trakt (existing Trakt history is never removed).
// Pending "ask" conflicts are recorded and their field stays untouched.
func (e *Engine) ConfirmInitial(ctx context.Context, s Settings) error {
	if e == nil || e.store == nil || e.remote == nil {
		return ErrEngineNotConfigured
	}
	if !e.acquire() {
		return ErrSyncBusy
	}
	defer e.release()
	if err := e.checkAccount(ctx); err != nil {
		return err
	}
	if done, err := e.store.SyncMeta(metaFirstSyncDone); err != nil {
		return err
	} else if done == "1" {
		return nil
	}
	s = normalizeSyncPolicies(s)
	now := e.now().Unix()

	// Fetch the cursor before the snapshots (same order as run) so changes
	// that happen while the initial snapshot is being pulled are picked up by
	// the next incremental round instead of being skipped permanently.
	lastActs, err := e.remote.LastActivities(ctx)
	if err != nil {
		return fmt.Errorf("trakt sync: last activities: %w", err)
	}
	if lastActs == nil {
		lastActs = &trakt.LastActivities{}
	}

	histEvents, err := e.fetchHistory(ctx)
	if err != nil {
		return fmt.Errorf("trakt sync: initial history: %w", err)
	}
	hist, err := e.historySnapshot(histEvents, now)
	if err != nil {
		return err
	}
	pbEntries, err := e.fetchPlayback(ctx)
	if err != nil {
		return fmt.Errorf("trakt sync: initial playback: %w", err)
	}
	pb := playbackSnapshot(pbEntries, now)
	ratItems, err := e.fetchRatings(ctx)
	if err != nil {
		return fmt.Errorf("trakt sync: initial ratings: %w", err)
	}
	ratings := ratingsSnapshot(ratItems, now)
	locals, _, err := e.localSyncState()
	if err != nil {
		return err
	}

	// Start the initial baseline from a clean sync state; local media state
	// and credentials are untouched.
	if err := e.store.ResetTraktSyncState(); err != nil {
		return err
	}

	entitySet := map[string]bool{}
	for ent := range locals {
		entitySet[ent] = true
	}
	for ent := range hist {
		entitySet[ent] = true
	}
	for ent := range pb {
		entitySet[ent] = true
	}
	for ent := range ratings {
		entitySet[ent] = true
	}

	var plans []*initialPlan
	for _, entity := range sortedKeys(entitySet) {
		ids, err := e.store.LocalItemsForEntity(entity)
		if err != nil {
			return err
		}
		loc := locals[entity]
		if len(ids) == 0 {
			if loc == nil || len(loc.itemIDs) == 0 {
				continue
			}
			ids = append([]int64(nil), loc.itemIDs...)
		}
		it, ok := newSyncItem(entity, ids)
		if !ok {
			continue
		}
		lw, lwat, lp, lr := false, int64(0), 0.0, 0
		lpat, lrat := int64(0), int64(0)
		if loc != nil {
			lw, lwat = loc.watched, loc.watchedAt
			lp, lr = clampPercent(loc.progress), clampRating(loc.rating)
			lpat, lrat = loc.progressAt, loc.ratingAt
		}
		rw, rwat := false, int64(0)
		if ts, ok := hist[entity]; ok {
			rw, rwat = true, ts
		}
		rp, rpat, traktID := 0.0, int64(0), int64(0)
		if entry, ok := pb[entity]; ok {
			rp, rpat, traktID = clampPercent(entry.progress), entry.at, entry.id
		}
		rr, rrat := 0, int64(0)
		if entry, ok := ratings[entity]; ok {
			rr, rrat = clampRating(entry.rating), entry.at
		}
		if !lw && lp <= progressEpsilon && lr == 0 && !rw && rp <= progressEpsilon && rr == 0 {
			continue
		}
		p := &initialPlan{
			it: it, ids: ids, traktID: traktID,
			remWatched: rw, remWatchedAt: rwat,
			remProgress: rp, remProgressAt: rpat,
			remRating: rr, remRatedAt: rrat,
			localProgress: lp, localRating: lr,
			localProgressAt: lpat, localRatingAt: lrat,
		}

		// Watched: first-sync union. Local-only watched is pushed; remote-only
		// watched is applied locally; agreeing watched needs no write.
		switch {
		case lw && rw:
			if rwat == 0 {
				rwat = lwat
			}
			p.baseWatched = true
			p.baseWatchedAt = rwat
			p.remWatchedAt = rwat
		case lw && !rw:
			at := now
			if lwat > at {
				at = lwat
			}
			p.pushWatched = true
			p.baseWatched = true
			p.baseWatchedAt = at
			p.remWatched = true
			p.remWatchedAt = at
		case !lw && rw:
			p.localApply.Watched = boolPtr(true)
			p.baseWatched = true
			p.baseWatchedAt = rwat
		}

		// Progress: both sides present and different is a policy conflict.
		switch {
		case lp <= progressEpsilon && rp <= progressEpsilon:
		case lp > progressEpsilon && rp <= progressEpsilon:
			if target, clear := traktProgressTarget(lp); clear {
				// Trakt cannot store sub-1% progress; leave both baselines at 0.
				p.baseProgress = 0
				p.remProgress = 0
			} else {
				p.pushProgress = true
				p.pushProgressVal = target
				p.baseProgress = target
				p.remProgress = target
				p.remProgressAt = now
			}
		case lp <= progressEpsilon && rp > progressEpsilon:
			pct := rp
			p.localApply.ProgressPercent = &pct
			p.baseProgress = rp
		case math.Abs(lp-rp) <= progressTolerance:
			p.baseProgress = rp
		default:
			if s.Progress == ProgressAsk {
				p.pendingProgress = true
				p.baseProgress = 0
				p.conflicts = append(p.conflicts, scrape.ConflictRecord{
					Entity: entity, Field: "progress",
					LocalValue: formatPercent(lp), RemoteValue: formatPercent(rp),
					LocalAt: lpat, RemoteAt: rpat, Resolution: "pending", CreatedAt: now,
				})
			} else {
				winnerLocal := false
				switch s.Progress {
				case ProgressFarthest:
					if math.Abs(lp-rp) > progressTolerance {
						winnerLocal = lp > rp
					} else {
						winnerLocal = lpat > 0 && lpat >= rpat
					}
				case ProgressLatest:
					winnerLocal = lpat > 0 && lpat >= rpat
				case ProgressLocal:
					winnerLocal = true
				}
				rec := scrape.ConflictRecord{
					Entity: entity, Field: "progress",
					LocalValue: formatPercent(lp), RemoteValue: formatPercent(rp),
					LocalAt: lpat, RemoteAt: rpat,
					Resolution: "auto:" + string(s.Progress), CreatedAt: now, ResolvedAt: now,
				}
				if winnerLocal {
					rec.ResolvedValue = formatPercent(lp)
					if target, clear := traktProgressTarget(lp); clear {
						p.baseProgress = 0
						p.remProgress = 0
						p.remProgressAt = now
						if rp > progressEpsilon {
							p.pushProgressClear = true
						}
					} else {
						p.pushProgress = true
						p.pushProgressVal = target
						p.baseProgress = target
						p.remProgress = target
						p.remProgressAt = now
					}
				} else {
					rec.ResolvedValue = formatPercent(rp)
					pct := rp
					p.localApply.ProgressPercent = &pct
					p.baseProgress = rp
				}
				p.conflicts = append(p.conflicts, rec)
			}
		}

		// Rating: both sides rated differently is a policy conflict.
		switch {
		case lr == 0 && rr == 0:
		case lr > 0 && rr == 0:
			p.pushRating = true
			p.pushRatingVal = lr
			p.baseRating = lr
			p.remRating = lr
			p.remRatedAt = now
		case lr == 0 && rr > 0:
			rating := rr
			p.localApply.Rating = &rating
			p.baseRating = rr
		case lr == rr:
			p.baseRating = rr
		default:
			if s.Rating == RatingAsk {
				p.pendingRating = true
				p.baseRating = 0
				p.conflicts = append(p.conflicts, scrape.ConflictRecord{
					Entity: entity, Field: "rating",
					LocalValue: formatRating(lr), RemoteValue: formatRating(rr),
					LocalAt: lrat, RemoteAt: rrat, Resolution: "pending", CreatedAt: now,
				})
			} else {
				winnerLocal := false
				switch s.Rating {
				case RatingLatest:
					winnerLocal = lrat > 0 && lrat >= rrat
				case RatingLocal:
					winnerLocal = true
				}
				rec := scrape.ConflictRecord{
					Entity: entity, Field: "rating",
					LocalValue: formatRating(lr), RemoteValue: formatRating(rr),
					LocalAt: lrat, RemoteAt: rrat,
					Resolution: "auto:" + string(s.Rating), CreatedAt: now, ResolvedAt: now,
				}
				if winnerLocal {
					rec.ResolvedValue = formatRating(lr)
					p.pushRating = true
					p.pushRatingVal = lr
					p.baseRating = lr
					p.remRating = lr
					p.remRatedAt = now
				} else {
					rec.ResolvedValue = formatRating(rr)
					rating := rr
					p.localApply.Rating = &rating
					p.baseRating = rr
				}
				p.conflicts = append(p.conflicts, rec)
			}
		}
		plans = append(plans, p)
	}

	for _, p := range plans {
		if _, err := e.applyLocal(p.it, p.ids, p.localApply, false); err != nil {
			return err
		}
	}

	var watchedPlans []*entityPlan
	for _, p := range plans {
		if p.pushWatched {
			watchedPlans = append(watchedPlans, &entityPlan{entity: p.it.Entity})
		}
	}
	if len(watchedPlans) > 0 {
		if err := e.remote.AddHistory(ctx, buildHistory(watchedPlans)); err != nil {
			return fmt.Errorf("trakt sync: initial push watched: %w", err)
		}
	}

	var pushErrs []error
	for _, p := range plans {
		if p.pushProgressClear {
			if p.traktID > 0 {
				if err := e.remote.DeletePlayback(ctx, p.traktID); err != nil && !isNotFound(err) {
					pushErrs = append(pushErrs, fmt.Errorf("%s: %w", p.it.Entity, err))
					continue
				}
				p.traktID = 0
			}
			continue
		}
		if !p.pushProgress || p.pushProgressVal <= progressEpsilon {
			continue
		}
		media, ok := mediaForEntity(p.it.Entity)
		if !ok {
			return fmt.Errorf("trakt sync: invalid entity %q", p.it.Entity)
		}
		if err := e.remote.Scrobble(ctx, media, "pause", p.pushProgressVal); err != nil {
			pushErrs = append(pushErrs, fmt.Errorf("%s: %w", p.it.Entity, err))
		}
	}
	if len(pushErrs) > 0 {
		return fmt.Errorf("trakt sync: initial push progress: %w", errors.Join(pushErrs...))
	}

	var ratingUpdates []trakt.RatingUpdate
	for _, p := range plans {
		if !p.pushRating {
			continue
		}
		u, ok := ratingUpdateForEntity(p.it.Entity, float64(p.pushRatingVal))
		if !ok {
			return fmt.Errorf("trakt sync: invalid entity %q", p.it.Entity)
		}
		ratingUpdates = append(ratingUpdates, u)
	}
	if len(ratingUpdates) > 0 {
		if err := e.remote.SetRatings(ctx, ratingUpdates); err != nil {
			return fmt.Errorf("trakt sync: initial push ratings: %w", err)
		}
	}

	for _, p := range plans {
		it := p.it
		if len(p.ids) > 0 {
			it.LocalItemID = p.ids[0]
		}
		it.TraktID = p.traktID
		it.BaseWatched = p.baseWatched
		it.BaseWatchedAt = p.baseWatchedAt
		it.BaseProgress = p.baseProgress
		it.BaseRating = p.baseRating
		it.BaseSyncedAt = now
		it.RemoteWatched = p.remWatched
		it.RemoteWatchedAt = p.remWatchedAt
		it.RemoteProgress = p.remProgress
		it.RemoteProgressAt = p.remProgressAt
		it.RemoteRating = p.remRating
		it.RemoteRatedAt = p.remRatedAt
		it.UpdatedAt = now
		if err := e.store.UpsertSyncItem(*it); err != nil {
			return err
		}
		for _, rec := range p.conflicts {
			if _, err := e.store.AddConflict(rec); err != nil {
				return err
			}
		}
		localItemID := int64(0)
		if len(p.ids) > 0 {
			localItemID = p.ids[0]
		}
		if p.pendingProgress {
			if err := e.store.EnqueueOutbox(it.Entity, "progress", "set", p.localProgress, p.localProgressAt, localItemID); err != nil {
				return err
			}
		}
		if p.pendingRating {
			if err := e.store.EnqueueOutbox(it.Entity, "rating", "set", float64(p.localRating), p.localRatingAt, localItemID); err != nil {
				return err
			}
		}
	}

	var backfillEvents []int64
	for _, p := range plans {
		if p.baseWatched && p.it != nil && p.it.Kind == "episode" {
			backfillEvents = append(backfillEvents, p.ids...)
		}
	}
	if len(backfillEvents) > 0 {
		if err := e.handleBackfillEvents(ctx, s, backfillEvents, nil); err != nil {
			return err
		}
	}

	if err := e.store.SetSyncMeta(metaFirstSyncDone, "1"); err != nil {
		return err
	}
	return e.saveSuccess(lastActs)
}

// ResetAll clears every piece of Trakt sync state while keeping the local
// library, ratings and stored credentials. Callers use it when disconnecting.
func (e *Engine) ResetAll() error {
	return e.ResetAllContext(context.Background())
}

// ResetAllContext is ResetAll with a bounded wait for an in-flight operation.
// Disconnect cancels active operations and passes a short timeout so the
// settings page never hangs forever on a wedged sync round.
func (e *Engine) ResetAllContext(ctx context.Context) error {
	if e == nil || e.store == nil {
		return ErrEngineNotConfigured
	}
	if err := e.acquireWaitContext(ctx); err != nil {
		return err
	}
	defer e.release()
	return e.store.ResetTraktSyncState()
}

// ---- pending conflict resolution -------------------------------------------

type conflictValue struct {
	watched  bool
	progress float64
	rating   int
}

func parseConflictValue(field, raw string) (conflictValue, error) {
	var v conflictValue
	switch field {
	case "watched":
		b, err := strconv.ParseBool(raw)
		if err != nil {
			return v, fmt.Errorf("trakt sync: invalid watched conflict value %q: %w", raw, err)
		}
		v.watched = b
	case "progress":
		f, err := strconv.ParseFloat(raw, 64)
		if err != nil {
			return v, fmt.Errorf("trakt sync: invalid progress conflict value %q: %w", raw, err)
		}
		v.progress = clampPercent(f)
	case "rating":
		n, err := strconv.Atoi(raw)
		if err != nil {
			return v, fmt.Errorf("trakt sync: invalid rating conflict value %q: %w", raw, err)
		}
		v.rating = clampRating(n)
	default:
		return v, fmt.Errorf("trakt sync: unknown conflict field %q", field)
	}
	return v, nil
}

func pickConflictWinner(rec scrape.ConflictRecord, lv, rv conflictValue, mode string) (bool, error) {
	switch mode {
	case "local":
		return true, nil
	case "remote":
		return false, nil
	case "farthest", "latest":
	default:
		return false, fmt.Errorf("trakt sync: unsupported conflict choice %q", mode)
	}
	// A known local timestamp wins ties (>=); when the local time is unknown
	// (0) the conservative choice is the remote value.
	localNewer := rec.LocalAt > 0 && rec.LocalAt >= rec.RemoteAt
	switch rec.Field {
	case "watched":
		if mode == "farthest" && lv.watched != rv.watched {
			return lv.watched, nil
		}
		return localNewer, nil
	case "progress":
		if mode == "farthest" && math.Abs(lv.progress-rv.progress) > progressEpsilon {
			return lv.progress > rv.progress, nil
		}
		return localNewer, nil
	case "rating":
		if mode == "farthest" && lv.rating != rv.rating {
			return lv.rating > rv.rating, nil
		}
		return localNewer, nil
	default:
		return false, fmt.Errorf("trakt sync: unknown conflict field %q", rec.Field)
	}
}

// outboxValueForConflict interprets an outbox row as the canonical conflict
// value of its field (same semantics as Merge).
func outboxValueForConflict(ob scrape.OutboxEntry) conflictValue {
	switch ob.Field {
	case "watched":
		switch ob.Op {
		case "clear":
			return conflictValue{watched: false}
		case "set":
			return conflictValue{watched: true}
		default:
			return conflictValue{watched: ob.Value != 0}
		}
	case "progress":
		if ob.Op == "clear" {
			return conflictValue{progress: 0}
		}
		return conflictValue{progress: clampPercent(ob.Value)}
	case "rating":
		if ob.Op == "clear" {
			return conflictValue{rating: 0}
		}
		return conflictValue{rating: ratingFromFloat(ob.Value)}
	}
	return conflictValue{}
}

func conflictValuesEqual(field string, a, b conflictValue) bool {
	switch field {
	case "watched":
		return a.watched == b.watched
	case "progress":
		return math.Abs(a.progress-b.progress) <= progressEpsilon
	case "rating":
		return a.rating == b.rating
	}
	return false
}

// currentOutbox returns the pending outbox row for one entity field, if any.
func (e *Engine) currentOutbox(entity, field string) (*scrape.OutboxEntry, error) {
	list, err := e.store.Outbox()
	if err != nil {
		return nil, err
	}
	for i := range list {
		if list[i].Entity == entity && list[i].Field == field {
			return &list[i], nil
		}
	}
	return nil, nil
}

// ResolveConflict applies the user's choice to a pending conflict. Choosing
// local pushes the local value to Trakt; choosing remote applies the remote
// value locally; farthest/latest pick a side according to the field. The
// chosen value is written into the baseline/remote snapshot and the outbox row
// is cleared, so the next sync round converges without recreating the conflict.
func (e *Engine) ResolveConflict(ctx context.Context, id int64, choice string) error {
	if e == nil || e.store == nil || e.remote == nil {
		return ErrEngineNotConfigured
	}
	switch choice {
	case "local", "remote", "farthest", "latest":
	default:
		return fmt.Errorf("trakt sync: invalid conflict choice %q (expected local, remote, farthest or latest)", choice)
	}
	if !e.acquire() {
		return ErrSyncBusy
	}
	defer e.release()
	if err := e.checkAccount(ctx); err != nil {
		return err
	}

	pending, err := e.store.PendingConflicts()
	if err != nil {
		return err
	}
	var rec *scrape.ConflictRecord
	for i := range pending {
		if pending[i].ID == id {
			rec = &pending[i]
			break
		}
	}
	if rec == nil {
		existing, err := e.store.ConflictByID(id)
		if err != nil {
			return err
		}
		if existing != nil && existing.Resolution == "superseded" {
			return ErrConflictStale
		}
		return fmt.Errorf("trakt sync: conflict %d not pending or not found", id)
	}
	lv, err := parseConflictValue(rec.Field, rec.LocalValue)
	if err != nil {
		return err
	}
	rv, err := parseConflictValue(rec.Field, rec.RemoteValue)
	if err != nil {
		return err
	}
	ob, err := e.currentOutbox(rec.Entity, rec.Field)
	if err != nil {
		return err
	}
	// A pending conflict is only resolvable while the outbox still holds the
	// exact local change that produced it. A newer edit (new timestamp/value)
	// or a deleted outbox row makes this decision stale; never write remote,
	// local or baseline state for it.
	if ob == nil || ob.ChangedAt != rec.LocalAt || !conflictValuesEqual(rec.Field, outboxValueForConflict(*ob), lv) {
		return ErrConflictStale
	}
	localWins, err := pickConflictWinner(*rec, lv, rv, choice)
	if err != nil {
		return err
	}
	ids, err := e.store.LocalItemsForEntity(rec.Entity)
	if err != nil {
		return err
	}
	if len(ids) == 0 {
		// No visible local item remains (deleted, or hidden private/adult):
		// never push state for it; resolve as the remote-side no-op.
		localWins = false
	}
	winner := "remote"
	if localWins {
		winner = "local"
	}
	it, err := e.store.GetSyncItem(rec.Entity)
	if err != nil {
		return err
	}
	if it == nil {
		created, ok := newSyncItem(rec.Entity, ids)
		if !ok {
			return fmt.Errorf("trakt sync: invalid conflict entity %q", rec.Entity)
		}
		it = created
	} else if it.LocalItemID == 0 && len(ids) > 0 {
		it.LocalItemID = ids[0]
	}

	now := e.now().Unix()
	at := rec.RemoteAt
	if at <= 0 {
		at = now
	}
	var resolvedVal string

	if winner == "local" {
		switch rec.Field {
		case "watched":
			h := buildHistory([]*entityPlan{{entity: rec.Entity}})
			var pushErr error
			if lv.watched {
				pushErr = e.remote.AddHistory(ctx, h)
			} else {
				pushErr = e.remote.RemoveHistory(ctx, h)
			}
			if pushErr != nil {
				return fmt.Errorf("trakt sync: resolve watched: %w", pushErr)
			}
			wAt := now
			if lv.watched && rec.LocalAt > wAt {
				wAt = rec.LocalAt
			}
			it.BaseWatched = lv.watched
			if lv.watched {
				it.BaseWatchedAt = wAt
			} else {
				it.BaseWatchedAt = 0
			}
			it.RemoteWatched = lv.watched
			it.RemoteWatchedAt = wAt
			resolvedVal = formatBool(lv.watched)
		case "progress":
			target, clear := traktProgressTarget(lv.progress)
			if clear {
				if it.TraktID > 0 {
					if derr := e.remote.DeletePlayback(ctx, it.TraktID); derr != nil && !isNotFound(derr) {
						return fmt.Errorf("trakt sync: resolve progress clear: %w", derr)
					}
				}
				it.BaseProgress = 0
				it.RemoteProgress = 0
				it.RemoteProgressAt = now
				it.TraktID = 0
			} else {
				media, ok := mediaForEntity(rec.Entity)
				if !ok {
					return fmt.Errorf("trakt sync: invalid conflict entity %q", rec.Entity)
				}
				if serr := e.remote.Scrobble(ctx, media, "pause", target); serr != nil {
					return fmt.Errorf("trakt sync: resolve progress: %w", serr)
				}
				it.BaseProgress = target
				it.RemoteProgress = target
				it.RemoteProgressAt = now
			}
			resolvedVal = formatPercent(lv.progress)
		case "rating":
			u, ok := ratingUpdateForEntity(rec.Entity, float64(lv.rating))
			if !ok {
				return fmt.Errorf("trakt sync: invalid conflict entity %q", rec.Entity)
			}
			if lv.rating <= 0 {
				if rerr := e.remote.RemoveRatings(ctx, []trakt.RatingUpdate{u}); rerr != nil {
					return fmt.Errorf("trakt sync: resolve rating clear: %w", rerr)
				}
			} else {
				if rerr := e.remote.SetRatings(ctx, []trakt.RatingUpdate{u}); rerr != nil {
					return fmt.Errorf("trakt sync: resolve rating: %w", rerr)
				}
			}
			it.BaseRating = lv.rating
			it.RemoteRating = lv.rating
			it.RemoteRatedAt = now
			resolvedVal = formatRating(lv.rating)
		default:
			return fmt.Errorf("trakt sync: unknown conflict field %q", rec.Field)
		}
	} else {
		var apply LocalApply
		switch rec.Field {
		case "watched":
			apply.Watched = boolPtr(rv.watched)
			apply.WatchedAt = at
			it.BaseWatched = rv.watched
			if rv.watched {
				it.BaseWatchedAt = at
			} else {
				it.BaseWatchedAt = 0
			}
			it.RemoteWatched = rv.watched
			it.RemoteWatchedAt = at
			resolvedVal = formatBool(rv.watched)
		case "progress":
			pct := rv.progress
			if pct <= progressEpsilon {
				apply.ClearProgress = true
				it.BaseProgress = 0
				it.RemoteProgress = 0
				it.RemoteProgressAt = at
				it.TraktID = 0
			} else {
				apply.ProgressPercent = &pct
				apply.ProgressAt = at
				it.BaseProgress = pct
				it.RemoteProgress = pct
				it.RemoteProgressAt = at
			}
			resolvedVal = formatPercent(pct)
		case "rating":
			r := rv.rating
			apply.Rating = &r
			apply.RatingAt = at
			it.BaseRating = r
			it.RemoteRating = r
			it.RemoteRatedAt = at
			resolvedVal = formatRating(r)
		default:
			return fmt.Errorf("trakt sync: unknown conflict field %q", rec.Field)
		}
		if _, err := e.applyLocal(it, ids, apply, false); err != nil {
			return err
		}
	}
	if ob != nil {
		ok, derr := e.store.DeleteOutboxIf(rec.Entity, rec.Field, ob.Op, ob.Value, ob.ChangedAt)
		if derr != nil {
			return derr
		}
		if !ok {
			return ErrConflictStale
		}
	}
	it.BaseSyncedAt = now
	it.UpdatedAt = now
	if err := e.store.UpsertSyncItem(*it); err != nil {
		return err
	}
	return e.store.ResolveConflict(id, choice, resolvedVal, now)
}

// ---- one round -------------------------------------------------------------

type playbackSnapEntry struct {
	id       int64
	progress float64
	at       int64
}

type ratingSnapEntry struct {
	rating int
	at     int64
}

type entityPlan struct {
	entity           string
	item             *scrape.SyncItem
	original         scrape.SyncItem
	dirty            bool
	oldBase          Baseline
	dec              Decision
	localIDs         []int64
	outbox           []scrape.OutboxEntry
	pendingFields    map[string]bool
	deferredProgress bool
	pushedFields     map[string]bool
	fallbackFields   map[string]bool
}

func (p *entityPlan) pushOp(field string) (PushOp, bool) {
	for _, op := range p.dec.Push {
		if op.Field == field {
			return op, true
		}
	}
	return PushOp{}, false
}

// processed reports whether an outbox field is settled this round. A field
// with a pending conflict stays pending; a field with a push operation is
// settled only once the push succeeded (or fell back to a local-only clear).
func (p *entityPlan) processed(field string) bool {
	if p.pendingFields[field] {
		return false
	}
	if _, ok := p.pushOp(field); !ok {
		return true
	}
	return p.pushedFields[field] || p.fallbackFields[field]
}

func (e *Engine) round(ctx context.Context, s Settings, histCh, pbCh, ratCh bool) (Summary, error) {
	var sum Summary
	now := e.now().Unix()

	items, err := e.store.ListSyncItems()
	if err != nil {
		return sum, err
	}
	itemMap := make(map[string]*scrape.SyncItem, len(items))
	for i := range items {
		it := items[i]
		itemMap[it.Entity] = &it
	}
	outbox, err := e.store.Outbox()
	if err != nil {
		return sum, err
	}
	outboxEntities := make(map[string]bool)
	outboxByEntity := make(map[string][]scrape.OutboxEntry)
	hiddenLocal := map[int64]bool{}
	for _, ob := range outbox {
		// A pending row whose local item is now private/adult must never be
		// pushed (SetPrivate normally deletes it; this is the race safety net).
		if ob.LocalItemID > 0 {
			hidden, seen := hiddenLocal[ob.LocalItemID]
			if !seen {
				it, ierr := e.store.GetItem(ob.LocalItemID)
				hidden = ierr != nil || it == nil || it.Private || it.Adult
				hiddenLocal[ob.LocalItemID] = hidden
			}
			if hidden {
				continue
			}
		}
		outboxEntities[ob.Entity] = true
		outboxByEntity[ob.Entity] = append(outboxByEntity[ob.Entity], ob)
	}

	localCache := make(map[string][]int64)
	localItems := func(entity string) ([]int64, error) {
		if ids, ok := localCache[entity]; ok {
			return ids, nil
		}
		ids, err := e.store.LocalItemsForEntity(entity)
		if err != nil {
			return nil, err
		}
		localCache[entity] = ids
		return ids, nil
	}
	dirty := make(map[string]bool)

	if histCh {
		events, err := e.fetchHistory(ctx)
		if err != nil {
			return sum, fmt.Errorf("trakt sync: fetch history: %w", err)
		}
		snap, err := e.historySnapshot(events, now)
		if err != nil {
			return sum, err
		}
		pulled, skipped, err := applyHistorySnapshot(snap, itemMap, localItems, outboxEntities, dirty, now)
		if err != nil {
			return sum, err
		}
		sum.Pulled += pulled
		sum.Skipped += skipped
	}
	if pbCh {
		entries, err := e.fetchPlayback(ctx)
		if err != nil {
			return sum, fmt.Errorf("trakt sync: fetch playback: %w", err)
		}
		snap := playbackSnapshot(entries, now)
		pulled, skipped, err := applyPlaybackSnapshot(snap, itemMap, localItems, outboxEntities, dirty, now, e.ignoreRemoteProgress)
		if err != nil {
			return sum, err
		}
		sum.Pulled += pulled
		sum.Skipped += skipped
	}
	if ratCh {
		items, err := e.fetchRatings(ctx)
		if err != nil {
			return sum, fmt.Errorf("trakt sync: fetch ratings: %w", err)
		}
		snap := ratingsSnapshot(items, now)
		pulled, skipped, err := applyRatingsSnapshot(snap, itemMap, localItems, outboxEntities, dirty, now)
		if err != nil {
			return sum, err
		}
		sum.Pulled += pulled
		sum.Skipped += skipped
	}

	entitySet := make(map[string]bool, len(itemMap)+len(outboxByEntity))
	for ent := range itemMap {
		entitySet[ent] = true
	}
	for ent := range outboxByEntity {
		entitySet[ent] = true
	}
	entities := sortedKeys(entitySet)

	active := ""
	if e.activeEntity != nil {
		active = e.activeEntity()
	}

	var plans []*entityPlan
	var backfillEvents []int64
	for _, entity := range entities {
		it := itemMap[entity]
		obEntries := outboxByEntity[entity]
		ids, err := localItems(entity)
		if err != nil {
			return sum, err
		}
		if it == nil {
			if len(obEntries) == 0 {
				continue
			}
			created, ok := newSyncItem(entity, ids)
			if !ok {
				sum.Skipped++
				continue
			}
			it = created
			itemMap[entity] = it
			dirty[entity] = true
		}
		if len(ids) == 0 {
			sum.Skipped++
			continue
		}
		original := *it
		oldBase := Baseline{Watched: it.BaseWatched, WatchedAt: it.BaseWatchedAt, Progress: it.BaseProgress, Rating: it.BaseRating}
		remote := RemoteState{
			Watched: it.RemoteWatched, WatchedAt: it.RemoteWatchedAt,
			Progress: it.RemoteProgress, ProgressAt: it.RemoteProgressAt,
			Rating: it.RemoteRating, RatedAt: it.RemoteRatedAt,
		}
		dec := Merge(entity, oldBase, remote, obEntries, s)
		// Episodes marked local-only (series backfill) never existed on Trakt;
		// their absence must not clear the local watched state (design §6.3/§9.2).
		if it.LocalOnlyWatched && dec.Local.Watched != nil && !*dec.Local.Watched && !hasWatchedOutbox(obEntries) {
			dec.Local.Watched = nil
			dec.Local.WatchedAt = 0
			dec.Baseline.Watched = oldBase.Watched
			dec.Baseline.WatchedAt = oldBase.WatchedAt
		}
		p := &entityPlan{
			entity: entity, item: it, original: original, dirty: dirty[entity],
			oldBase: oldBase, dec: dec, localIDs: ids, outbox: obEntries,
			pendingFields: map[string]bool{},
			pushedFields:  map[string]bool{}, fallbackFields: map[string]bool{},
		}
		conflicts := dec.Conflicts
		if len(conflicts) == 0 && dec.Conflict != nil {
			conflicts = []Conflict{*dec.Conflict}
		}
		for i := range conflicts {
			c := conflicts[i]
			if c.Resolution == "pending" {
				p.pendingFields[c.Field] = true
			}
			if err := e.recordConflict(c, dec.Baseline, now); err != nil {
				return sum, err
			}
			sum.Conflicts++
		}
		if active != "" && active == entity && hasProgressLocal(dec.Local) && !hasPushField(dec.Push, "progress") {
			p.deferredProgress = true
		}
		if it.Kind == "episode" {
			detect := false
			if dec.Local.Watched != nil && *dec.Local.Watched {
				allWatched := true
				for _, id := range ids {
					w, werr := e.store.WatchedState(id)
					if werr != nil {
						return sum, werr
					}
					if !w {
						allWatched = false
						break
					}
				}
				detect = !allWatched
			}
			if !detect {
				for _, ob := range obEntries {
					if ob.Field == "watched" && ob.Op == "set" && ob.Value != 0 {
						detect = true
						break
					}
				}
			}
			if detect {
				backfillEvents = append(backfillEvents, ids...)
			}
		}
		applied, err := e.applyLocal(it, ids, dec.Local, p.deferredProgress)
		if err != nil {
			return sum, err
		}
		if applied {
			sum.Applied++
			p.dirty = true
		}
		if it.LocalItemID == 0 {
			it.LocalItemID = ids[0]
			p.dirty = true
		}
		plans = append(plans, p)
	}

	var pushErrs []error
	if err := e.pushHistory(ctx, plans, "set"); err != nil {
		pushErrs = append(pushErrs, fmt.Errorf("push watched add: %w", err))
	}
	if err := e.pushHistory(ctx, plans, "clear"); err != nil {
		pushErrs = append(pushErrs, fmt.Errorf("push watched remove: %w", err))
	}
	fallback, perr := e.pushProgress(ctx, plans)
	sum.Skipped += fallback
	if perr != nil {
		pushErrs = append(pushErrs, fmt.Errorf("push progress: %w", perr))
	}
	if err := e.pushRatings(ctx, plans); err != nil {
		pushErrs = append(pushErrs, fmt.Errorf("push rating: %w", err))
	}
	pushErr := errors.Join(pushErrs...)

	finalNow := e.now().Unix()
	for _, p := range plans {
		it := p.item
		settle := map[string]bool{
			"watched":  p.processed("watched"),
			"progress": !p.deferredProgress && p.processed("progress"),
			"rating":   p.processed("rating"),
		}
		// Remove only the outbox rows that still match the snapshot merged
		// this round. A row changed by a local hook during the network push
		// keeps its new value and blocks advancing that field's baseline.
		raced := map[string]bool{}
		for _, ob := range p.outbox {
			if !settle[ob.Field] {
				continue
			}
			ok, err := e.store.DeleteOutboxIf(p.entity, ob.Field, ob.Op, ob.Value, ob.ChangedAt)
			if err != nil {
				return sum, err
			}
			if !ok {
				raced[ob.Field] = true
			}
		}
		for field := range raced {
			settle[field] = false
		}

		base := p.oldBase
		settledPushed := 0
		if settle["watched"] {
			base.Watched = p.dec.Baseline.Watched
			base.WatchedAt = p.dec.Baseline.WatchedAt
			if p.pushedFields["watched"] {
				settledPushed++
				at := finalNow
				if base.Watched && base.WatchedAt > at {
					at = base.WatchedAt
				}
				if base.Watched {
					base.WatchedAt = at
					it.RemoteWatched = true
					it.RemoteWatchedAt = at
				} else {
					base.WatchedAt = 0
					it.RemoteWatched = false
					it.RemoteWatchedAt = at
				}
			}
		}
		if settle["progress"] {
			base.Progress = p.dec.Baseline.Progress
			if op, ok := p.pushOp("progress"); ok && (p.pushedFields["progress"] || p.fallbackFields["progress"]) {
				if p.pushedFields["progress"] {
					settledPushed++
				}
				if op.Op == "clear" {
					base.Progress = 0
					it.RemoteProgress = 0
					it.RemoteProgressAt = finalNow
					it.TraktID = 0
				} else {
					v := clampPercent(op.Value)
					base.Progress = v
					it.RemoteProgress = v
					it.RemoteProgressAt = finalNow
				}
			}
		}
		if settle["rating"] {
			base.Rating = p.dec.Baseline.Rating
			if op, ok := p.pushOp("rating"); ok && (p.pushedFields["rating"] || p.fallbackFields["rating"]) {
				settledPushed++
				r := 0
				if op.Op != "clear" {
					r = ratingFromFloat(op.Value)
				}
				base.Rating = r
				it.RemoteRating = r
				it.RemoteRatedAt = finalNow
			}
		}
		it.BaseWatched = base.Watched
		it.BaseWatchedAt = base.WatchedAt
		it.BaseProgress = base.Progress
		it.BaseRating = base.Rating
		if p.dirty || *it != p.original {
			it.BaseSyncedAt = finalNow
			it.UpdatedAt = finalNow
			if err := e.store.UpsertSyncItem(*it); err != nil {
				return sum, err
			}
		}
		sum.Pushed += settledPushed
	}
	if len(backfillEvents) > 0 {
		if err := e.handleBackfillEvents(ctx, s, backfillEvents, &sum); err != nil {
			if pushErr != nil {
				return sum, fmt.Errorf("trakt sync: %w", errors.Join(pushErr, err))
			}
			return sum, err
		}
	}
	if pushErr != nil {
		return sum, fmt.Errorf("trakt sync: %w", pushErr)
	}
	return sum, nil
}

func hasWatchedOutbox(entries []scrape.OutboxEntry) bool {
	for _, ob := range entries {
		if ob.Field == "watched" {
			return true
		}
	}
	return false
}

func hasProgressLocal(l LocalApply) bool {
	return l.ClearProgress || l.ProgressPercent != nil
}

func hasPushField(ops []PushOp, field string) bool {
	for _, op := range ops {
		if op.Field == field {
			return true
		}
	}
	return false
}

func (e *Engine) recordConflict(c Conflict, base Baseline, now int64) error {
	rec := scrape.ConflictRecord{
		Entity: c.Entity, Field: c.Field,
		LocalValue: c.LocalValue, RemoteValue: c.RemoteValue,
		LocalAt: c.LocalAt, RemoteAt: c.RemoteAt,
		Resolution: c.Resolution, CreatedAt: now,
	}
	if c.Resolution == "pending" {
		pending, err := e.store.PendingConflicts()
		if err != nil {
			return err
		}
		for _, p := range pending {
			if p.Entity == c.Entity && p.Field == c.Field &&
				p.LocalValue == c.LocalValue && p.RemoteValue == c.RemoteValue &&
				p.LocalAt == c.LocalAt && p.RemoteAt == c.RemoteAt {
				return nil
			}
		}
	} else {
		rec.ResolvedValue = conflictResolvedValue(c.Field, base)
		rec.ResolvedAt = now
	}
	// A newer merge decision for the same entity/field supersedes any older
	// pending conflict; the old record stays visible in history but can no
	// longer be resolved.
	if err := e.store.SupersedePendingConflicts(c.Entity, c.Field, now); err != nil {
		return err
	}
	_, err := e.store.AddConflict(rec)
	return err
}

func conflictResolvedValue(field string, base Baseline) string {
	switch field {
	case "watched":
		return formatBool(base.Watched)
	case "progress":
		return formatPercent(base.Progress)
	case "rating":
		return formatRating(base.Rating)
	}
	return ""
}

// ---- remote fetch/pull -----------------------------------------------------

// Pagination stops on a short or empty page rather than trusting
// X-Pagination-Page-Count, which Trakt (and test servers) may omit. The
// totalPages hint is intentionally ignored: even a reported last page is
// followed while it returned a full page. Reaching the page cap while the
// last page is still full is an error: a truncated snapshot must never be
// mistaken for remote deletions or advance the activity cursor.
func (e *Engine) pageLimit() int {
	if e.maxPages > 0 {
		return e.maxPages
	}
	return syncMaxPages
}

func (e *Engine) fetchHistory(ctx context.Context) ([]trakt.HistoryEvent, error) {
	maxPages := e.pageLimit()
	var out []trakt.HistoryEvent
	for page := 1; page <= maxPages; page++ {
		events, _, err := e.remote.HistorySince(ctx, page, syncPageLimit, time.Time{})
		if err != nil {
			return nil, err
		}
		out = append(out, events...)
		if len(events) < syncPageLimit {
			return out, nil
		}
	}
	return nil, fmt.Errorf("trakt sync: history pagination exceeded (%d pages)", maxPages)
}

func (e *Engine) fetchPlayback(ctx context.Context) ([]trakt.PlaybackEntry, error) {
	maxPages := e.pageLimit()
	var out []trakt.PlaybackEntry
	for page := 1; page <= maxPages; page++ {
		entries, _, err := e.remote.Playback(ctx, page, syncPageLimit)
		if err != nil {
			return nil, err
		}
		out = append(out, entries...)
		if len(entries) < syncPageLimit {
			return out, nil
		}
	}
	return nil, fmt.Errorf("trakt sync: playback pagination exceeded (%d pages)", maxPages)
}

func (e *Engine) fetchRatings(ctx context.Context) ([]trakt.RatingItem, error) {
	maxPages := e.pageLimit()
	var out []trakt.RatingItem
	for page := 1; page <= maxPages; page++ {
		items, err := e.remote.Ratings(ctx, page, syncPageLimit)
		if err != nil {
			return nil, err
		}
		out = append(out, items...)
		if len(items) < syncPageLimit {
			return out, nil
		}
	}
	return nil, fmt.Errorf("trakt sync: ratings pagination exceeded (%d pages)", maxPages)
}

func (e *Engine) historySnapshot(events []trakt.HistoryEvent, now int64) (map[string]int64, error) {
	snap := make(map[string]int64)
	for _, ev := range events {
		ts := ev.PlayedAt.Unix()
		if ev.PlayedAt.IsZero() || ts <= 0 {
			ts = now
		}
		switch {
		case ev.MovieTMDB > 0:
			ent := MovieEntity(ev.MovieTMDB)
			if ts > snap[ent] {
				snap[ent] = ts
			}
		case ev.ShowTMDB > 0 && ev.Episode > 0:
			ent := EpisodeEntity(ev.ShowTMDB, ev.Season, ev.Episode)
			if ts > snap[ent] {
				snap[ent] = ts
			}
		case ev.ShowTMDB > 0:
			eps, err := e.store.EpisodesForShowTMDB(ev.ShowTMDB)
			if err != nil {
				return nil, err
			}
			for _, ep := range eps {
				if ep.Season <= 0 || ep.Episode <= 0 {
					continue
				}
				ent := EpisodeEntity(ev.ShowTMDB, ep.Season, ep.Episode)
				if ts > snap[ent] {
					snap[ent] = ts
				}
			}
		}
	}
	return snap, nil
}

func playbackSnapshot(entries []trakt.PlaybackEntry, now int64) map[string]playbackSnapEntry {
	out := make(map[string]playbackSnapEntry)
	for _, en := range entries {
		var ent string
		switch {
		case en.MovieTMDB > 0:
			ent = MovieEntity(en.MovieTMDB)
		case en.ShowTMDB > 0 && en.Episode > 0:
			ent = EpisodeEntity(en.ShowTMDB, en.Season, en.Episode)
		default:
			continue
		}
		at := en.PausedAt.Unix()
		if en.PausedAt.IsZero() || at <= 0 {
			at = now
		}
		v := playbackSnapEntry{id: en.ID, progress: clampPercent(en.Progress), at: at}
		if prev, ok := out[ent]; ok && prev.at > v.at {
			continue
		}
		out[ent] = v
	}
	return out
}

func ratingsSnapshot(items []trakt.RatingItem, now int64) map[string]ratingSnapEntry {
	out := make(map[string]ratingSnapEntry)
	for _, it := range items {
		var ent string
		switch {
		case it.MovieTMDB > 0:
			ent = MovieEntity(it.MovieTMDB)
		case it.ShowTMDB > 0 && it.Episode > 0:
			ent = EpisodeEntity(it.ShowTMDB, it.Season, it.Episode)
		default:
			// Show-level ratings are not written to local media in v1.
			continue
		}
		r := clampRating(it.Rating)
		if r <= 0 {
			continue
		}
		at := it.RatedAt.Unix()
		if it.RatedAt.IsZero() || at <= 0 {
			at = now
		}
		if prev, ok := out[ent]; ok && prev.at > at {
			continue
		}
		out[ent] = ratingSnapEntry{rating: r, at: at}
	}
	return out
}

func applyHistorySnapshot(snap map[string]int64, itemMap map[string]*scrape.SyncItem,
	localItems func(string) ([]int64, error), outboxEntities map[string]bool, dirty map[string]bool, now int64) (pulled, skipped int, err error) {
	for _, entity := range sortedKeys(snap) {
		ts := snap[entity]
		it := itemMap[entity]
		if it == nil {
			ids, lerr := localItems(entity)
			if lerr != nil {
				return pulled, skipped, lerr
			}
			if len(ids) == 0 && !outboxEntities[entity] {
				skipped++
				continue
			}
			created, ok := newSyncItem(entity, ids)
			if !ok {
				skipped++
				continue
			}
			it = created
			itemMap[entity] = it
			dirty[entity] = true
		}
		if !it.RemoteWatched || it.RemoteWatchedAt != ts {
			it.RemoteWatched = true
			it.RemoteWatchedAt = ts
			dirty[entity] = true
			pulled++
		}
	}
	for _, entity := range sortedKeys(itemMap) {
		if _, ok := snap[entity]; ok {
			continue
		}
		it := itemMap[entity]
		if it.RemoteWatched {
			it.RemoteWatched = false
			it.RemoteWatchedAt = now
			dirty[entity] = true
			pulled++
		}
	}
	return pulled, skipped, nil
}

func applyPlaybackSnapshot(snap map[string]playbackSnapEntry, itemMap map[string]*scrape.SyncItem,
	localItems func(string) ([]int64, error), outboxEntities map[string]bool, dirty map[string]bool, now int64,
	ignore func(string) bool) (pulled, skipped int, err error) {
	for _, entity := range sortedKeys(snap) {
		v := snap[entity]
		it := itemMap[entity]
		if it == nil {
			ids, lerr := localItems(entity)
			if lerr != nil {
				return pulled, skipped, lerr
			}
			if len(ids) == 0 && !outboxEntities[entity] {
				skipped++
				continue
			}
			created, ok := newSyncItem(entity, ids)
			if !ok {
				skipped++
				continue
			}
			it = created
			itemMap[entity] = it
			dirty[entity] = true
		}
		if ignore != nil && ignore(entity) {
			// Keep the last trusted remote progress; still remember the
			// playback id so a clear/update can target the entry Trakt
			// created or updated for the active check-in.
			if v.id != 0 && it.TraktID != v.id {
				it.TraktID = v.id
				dirty[entity] = true
			}
			continue
		}
		if it.TraktID != v.id || it.RemoteProgressAt != v.at || math.Abs(it.RemoteProgress-v.progress) > progressEpsilon {
			it.TraktID = v.id
			it.RemoteProgress = v.progress
			it.RemoteProgressAt = v.at
			dirty[entity] = true
			pulled++
		}
	}
	for _, entity := range sortedKeys(itemMap) {
		if _, ok := snap[entity]; ok {
			continue
		}
		if ignore != nil && ignore(entity) {
			continue
		}
		it := itemMap[entity]
		if it.RemoteProgress > progressEpsilon || it.TraktID != 0 {
			it.RemoteProgress = 0
			it.RemoteProgressAt = now
			it.TraktID = 0
			dirty[entity] = true
			pulled++
		}
	}
	return pulled, skipped, nil
}

func applyRatingsSnapshot(snap map[string]ratingSnapEntry, itemMap map[string]*scrape.SyncItem,
	localItems func(string) ([]int64, error), outboxEntities map[string]bool, dirty map[string]bool, now int64) (pulled, skipped int, err error) {
	for _, entity := range sortedKeys(snap) {
		v := snap[entity]
		it := itemMap[entity]
		if it == nil {
			ids, lerr := localItems(entity)
			if lerr != nil {
				return pulled, skipped, lerr
			}
			if len(ids) == 0 && !outboxEntities[entity] {
				skipped++
				continue
			}
			created, ok := newSyncItem(entity, ids)
			if !ok {
				skipped++
				continue
			}
			it = created
			itemMap[entity] = it
			dirty[entity] = true
		}
		if it.RemoteRating != v.rating || it.RemoteRatedAt != v.at {
			it.RemoteRating = v.rating
			it.RemoteRatedAt = v.at
			dirty[entity] = true
			pulled++
		}
	}
	for _, entity := range sortedKeys(itemMap) {
		if _, ok := snap[entity]; ok {
			continue
		}
		it := itemMap[entity]
		if it.RemoteRating != 0 {
			it.RemoteRating = 0
			it.RemoteRatedAt = now
			dirty[entity] = true
			pulled++
		}
	}
	return pulled, skipped, nil
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func parseEntity(entity string) (kind string, tmdb int64, season, episode int, ok bool) {
	parts := strings.Split(entity, ":")
	switch {
	case len(parts) == 2 && parts[0] == "movie":
		v, err := strconv.ParseInt(parts[1], 10, 64)
		if err != nil || v <= 0 {
			return "", 0, 0, 0, false
		}
		return "movie", v, 0, 0, true
	case len(parts) == 4 && parts[0] == "episode":
		show, e1 := strconv.ParseInt(parts[1], 10, 64)
		s, e2 := strconv.Atoi(parts[2])
		ep, e3 := strconv.Atoi(parts[3])
		if e1 != nil || e2 != nil || e3 != nil || show <= 0 || s < 0 || ep < 0 {
			return "", 0, 0, 0, false
		}
		return "episode", show, s, ep, true
	}
	return "", 0, 0, 0, false
}

func newSyncItem(entity string, ids []int64) (*scrape.SyncItem, bool) {
	kind, tmdb, season, episode, ok := parseEntity(entity)
	if !ok {
		return nil, false
	}
	it := &scrape.SyncItem{Entity: entity, Kind: kind, TMDBID: tmdb, Season: season, Episode: episode}
	if len(ids) > 0 {
		it.LocalItemID = ids[0]
	}
	return it, true
}

// ---- local apply -----------------------------------------------------------

func (e *Engine) applyLocal(it *scrape.SyncItem, ids []int64, l LocalApply, deferProgress bool) (bool, error) {
	// Defence in depth: never write remote Trakt state into private or adult
	// items, even if a caller passed ids that escaped the store filters.
	safe := make([]int64, 0, len(ids))
	for _, id := range ids {
		item, err := e.store.GetItem(id)
		if err != nil || item == nil || item.Private || item.Adult {
			continue
		}
		safe = append(safe, id)
	}
	applied := false
	if l.Watched != nil && len(safe) > 0 {
		for _, id := range safe {
			if err := e.store.SetItemWatched(id, *l.Watched); err != nil {
				return applied, err
			}
		}
		applied = true
	}
	if !deferProgress {
		if l.ClearProgress && len(safe) > 0 {
			for _, id := range safe {
				if err := e.store.ClearProgress(id); err != nil {
					return applied, err
				}
			}
			applied = true
		} else if l.ProgressPercent != nil {
			pct := clampPercent(*l.ProgressPercent)
			for _, id := range safe {
				_, dur, ok := e.store.Progress(id)
				if !ok || dur <= 0 {
					if item, err := e.store.GetItem(id); err == nil && item.Runtime > 0 {
						dur = float64(item.Runtime) * 60
					}
				}
				if dur <= 0 {
					continue
				}
				if err := e.store.SetSyncedProgress(id, pct/100*dur, dur); err != nil {
					return applied, err
				}
				applied = true
			}
		}
	}
	if l.Rating != nil && len(safe) > 0 {
		for _, id := range safe {
			if err := e.store.SetUserRating(id, clampRating(*l.Rating)); err != nil {
				return applied, err
			}
		}
		applied = true
	}
	if l.LocalOnlyWatched != nil {
		it.LocalOnlyWatched = *l.LocalOnlyWatched
	}
	return applied, nil
}

// ---- push ------------------------------------------------------------------

func (e *Engine) pushHistory(ctx context.Context, plans []*entityPlan, wantOp string) error {
	var errs []error
	var batch []*entityPlan
	flush := func() {
		if len(batch) == 0 {
			return
		}
		h := buildHistory(batch)
		var err error
		if wantOp == "set" {
			err = e.remote.AddHistory(ctx, h)
		} else {
			err = e.remote.RemoveHistory(ctx, h)
		}
		if err != nil {
			errs = append(errs, err)
		} else {
			for _, p := range batch {
				p.pushedFields["watched"] = true
			}
		}
		batch = batch[:0]
	}
	for _, p := range plans {
		op, ok := p.pushOp("watched")
		if !ok || op.Op != wantOp {
			continue
		}
		batch = append(batch, p)
		if len(batch) >= historyBatchSize {
			flush()
		}
	}
	flush()
	return errors.Join(errs...)
}

// isNotFound reports whether err is a Trakt HTTP 404 API error.
func isNotFound(err error) bool {
	var apiErr *trakt.APIError
	if errors.As(err, &apiErr) && apiErr.Status == 404 {
		return true
	}
	var statuser interface{ StatusCode() int }
	return errors.As(err, &statuser) && statuser.StatusCode() == 404
}

func buildHistory(plans []*entityPlan) trakt.History {
	var h trakt.History
	for _, p := range plans {
		kind, tmdb, season, ep, ok := parseEntity(p.entity)
		if !ok {
			continue
		}
		switch kind {
		case "movie":
			h.Movies = append(h.Movies, tmdb)
		case "episode":
			si := -1
			for i := range h.Shows {
				if h.Shows[i].TMDB == tmdb {
					si = i
					break
				}
			}
			if si < 0 {
				h.Shows = append(h.Shows, trakt.Show{TMDB: tmdb})
				si = len(h.Shows) - 1
			}
			sei := -1
			for i := range h.Shows[si].Seasons {
				if h.Shows[si].Seasons[i].Number == season {
					sei = i
					break
				}
			}
			if sei < 0 {
				h.Shows[si].Seasons = append(h.Shows[si].Seasons, trakt.Season{Number: season})
				sei = len(h.Shows[si].Seasons) - 1
			}
			h.Shows[si].Seasons[sei].Episodes = append(h.Shows[si].Seasons[sei].Episodes, ep)
		}
	}
	return h
}

func (e *Engine) pushProgress(ctx context.Context, plans []*entityPlan) (fallback int, err error) {
	var errs []error
	for _, p := range plans {
		op, ok := p.pushOp("progress")
		if !ok {
			continue
		}
		if op.Op == "clear" {
			if p.item.TraktID > 0 {
				err := e.remote.DeletePlayback(ctx, p.item.TraktID)
				if err != nil && !isNotFound(err) {
					errs = append(errs, fmt.Errorf("%s: %w", p.entity, err))
					continue
				}
				// A 404 means the remote playback entry is already gone, so
				// the clear is settled locally as well.
				p.pushedFields["progress"] = true
				continue
			}
			p.fallbackFields["progress"] = true
			fallback++
			if e.log != nil {
				e.log.Warn("trakt sync: playback id missing, clearing progress locally only",
					slog.String("entity", p.entity))
			}
			continue
		}
		media, ok := mediaForEntity(p.entity)
		if !ok {
			continue
		}
		if err := e.remote.Scrobble(ctx, media, "pause", op.Value); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", p.entity, err))
			continue
		}
		p.pushedFields["progress"] = true
	}
	return fallback, errors.Join(errs...)
}

func mediaForEntity(entity string) (trakt.Media, bool) {
	kind, tmdb, season, ep, ok := parseEntity(entity)
	if !ok {
		return trakt.Media{}, false
	}
	if kind == "movie" {
		return trakt.Media{MovieTMDB: tmdb}, true
	}
	return trakt.Media{ShowTMDB: tmdb, Season: season, Episode: ep}, true
}

func (e *Engine) pushRatings(ctx context.Context, plans []*entityPlan) error {
	var errs []error
	var batch []*entityPlan
	flush := func(clear bool) {
		if len(batch) == 0 {
			return
		}
		updates := make([]trakt.RatingUpdate, 0, len(batch))
		for _, p := range batch {
			op, ok := p.pushOp("rating")
			if !ok {
				continue
			}
			u, ok := ratingUpdateForEntity(p.entity, op.Value)
			if !ok {
				continue
			}
			updates = append(updates, u)
		}
		if len(updates) > 0 {
			var err error
			if clear {
				err = e.remote.RemoveRatings(ctx, updates)
			} else {
				err = e.remote.SetRatings(ctx, updates)
			}
			if err != nil {
				errs = append(errs, err)
				batch = batch[:0]
				return
			}
		}
		for _, p := range batch {
			p.pushedFields["rating"] = true
		}
		batch = batch[:0]
	}
	isClear := func(op PushOp) bool {
		return op.Op == "clear" || ratingFromFloat(op.Value) == 0
	}
	for _, p := range plans {
		op, ok := p.pushOp("rating")
		if !ok || isClear(op) {
			continue
		}
		batch = append(batch, p)
		if len(batch) >= historyBatchSize {
			flush(false)
		}
	}
	flush(false)
	for _, p := range plans {
		op, ok := p.pushOp("rating")
		if !ok || !isClear(op) {
			continue
		}
		batch = append(batch, p)
		if len(batch) >= historyBatchSize {
			flush(true)
		}
	}
	flush(true)
	return errors.Join(errs...)
}

func ratingUpdateForEntity(entity string, value float64) (trakt.RatingUpdate, bool) {
	kind, tmdb, season, ep, ok := parseEntity(entity)
	if !ok {
		return trakt.RatingUpdate{}, false
	}
	if kind == "movie" {
		return trakt.RatingUpdate{MovieTMDB: tmdb, Rating: ratingFromFloat(value)}, true
	}
	return trakt.RatingUpdate{ShowTMDB: tmdb, Season: season, Episode: ep, Rating: ratingFromFloat(value)}, true
}
