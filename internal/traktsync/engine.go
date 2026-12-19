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
	store        *scrape.Store
	remote       Remote
	now          func() time.Time
	log          *slog.Logger
	activeEntity func() string

	mu      sync.Mutex
	syncing bool
}

// New builds an Engine from opts. Missing Now/Log fall back to time.Now and
// slog.Default.
func New(opts Options) *Engine {
	e := &Engine{
		store:        opts.Store,
		remote:       opts.Remote,
		now:          opts.Now,
		log:          opts.Log,
		activeEntity: opts.ActiveEntity,
	}
	if e.now == nil {
		e.now = time.Now
	}
	if e.log == nil {
		e.log = slog.Default()
	}
	return e
}

// RunOnce executes one incremental sync round: pull remote changes, merge,
// apply locally, push pending local changes and update the cursor/baseline.
//
// If another RunOnce is already in flight it is skipped immediately and
// Summary{Skipped: 1} is returned with a nil error.
func (e *Engine) RunOnce(ctx context.Context, s Settings) (Summary, error) {
	if e == nil || e.store == nil || e.remote == nil {
		return Summary{}, errors.New("trakt sync: engine not configured")
	}
	e.mu.Lock()
	if e.syncing {
		e.mu.Unlock()
		return Summary{Skipped: 1}, nil
	}
	e.syncing = true
	e.mu.Unlock()
	defer func() {
		e.mu.Lock()
		e.syncing = false
		e.mu.Unlock()
	}()

	if waiting, next := e.inBackoff(); waiting {
		if e.log != nil {
			e.log.Info("trakt sync skipped: backing off", slog.Int64("next_retry_at", next))
		}
		return Summary{}, ErrBackoff
	}

	sum, err := e.run(ctx, s)
	if err != nil {
		if !errors.Is(err, ErrInitialSyncPending) {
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
		if err := e.store.SetSettings(map[string]string{settingTraktAccountID: remoteID}); err != nil {
			return err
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
	for _, ob := range outbox {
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
		pulled, skipped, err := applyPlaybackSnapshot(snap, itemMap, localItems, outboxEntities, dirty, now)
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
	if pushErr != nil {
		return sum, fmt.Errorf("trakt sync: %w", pushErr)
	}
	return sum, nil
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
// followed while it returned a full page.
func (e *Engine) fetchHistory(ctx context.Context) ([]trakt.HistoryEvent, error) {
	var out []trakt.HistoryEvent
	for page := 1; page <= syncMaxPages; page++ {
		events, _, err := e.remote.HistorySince(ctx, page, syncPageLimit, time.Time{})
		if err != nil {
			return nil, err
		}
		out = append(out, events...)
		if len(events) < syncPageLimit {
			break
		}
	}
	return out, nil
}

func (e *Engine) fetchPlayback(ctx context.Context) ([]trakt.PlaybackEntry, error) {
	var out []trakt.PlaybackEntry
	for page := 1; page <= syncMaxPages; page++ {
		entries, _, err := e.remote.Playback(ctx, page, syncPageLimit)
		if err != nil {
			return nil, err
		}
		out = append(out, entries...)
		if len(entries) < syncPageLimit {
			break
		}
	}
	return out, nil
}

func (e *Engine) fetchRatings(ctx context.Context) ([]trakt.RatingItem, error) {
	var out []trakt.RatingItem
	for page := 1; page <= syncMaxPages; page++ {
		items, err := e.remote.Ratings(ctx, page, syncPageLimit)
		if err != nil {
			return nil, err
		}
		out = append(out, items...)
		if len(items) < syncPageLimit {
			break
		}
	}
	return out, nil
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
	applied := false
	if l.Watched != nil {
		for _, id := range ids {
			if err := e.store.SetItemWatched(id, *l.Watched); err != nil {
				return applied, err
			}
		}
		applied = true
	}
	if !deferProgress {
		if l.ClearProgress {
			for _, id := range ids {
				if err := e.store.ClearProgress(id); err != nil {
					return applied, err
				}
			}
			applied = true
		} else if l.ProgressPercent != nil {
			pct := clampPercent(*l.ProgressPercent)
			for _, id := range ids {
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
	if l.Rating != nil {
		for _, id := range ids {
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
