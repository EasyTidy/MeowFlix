package daemon

// Two-way Trakt sync hooks: settings stored in SQLite (trakt.sync.*), local
// change capture into the sync outbox, and ownership hand-off from the legacy
// real-time scrobble/direct watched push to the sync engine.

import (
	"log/slog"
	"time"

	"github.com/EasyTidy/MeowFlix/internal/i18n"
	"github.com/EasyTidy/MeowFlix/internal/traktsync"
	"github.com/EasyTidy/MeowFlix/pkg/scrape"
)

// progressSyncThrottle bounds how often progress ticks are written to the
// outbox during playback (see design §4.3).
const progressSyncThrottle = 10 * time.Second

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

// syncEnabled reports whether two-way sync owns Trakt writes.
func (d *Daemon) syncEnabled(st *scrape.Store) bool {
	return d.syncSettings(st).Enabled
}

// TraktSaveSyncSettings validates and stores the trakt.sync.* settings.
func (d *Daemon) TraktSaveSyncSettings(s traktsync.Settings) error {
	st := d.local.Load()
	if st == nil {
		return i18n.Errorf(i18n.KeyLibraryLocalDisabled)
	}
	if err := traktsync.ValidateSettings(s); err != nil {
		return err
	}
	return st.SetSettings(traktsync.FormatSettings(s))
}

// traktEntityFor maps a local item to its Trakt sync entity key. Movies use
// their TMDB id; episodes use the parent series' TMDB id plus season/episode.
func traktEntityFor(st *scrape.Store, it *scrape.Item) (string, bool) {
	if st == nil || it == nil {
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
		if err != nil || ser == nil || ser.TMDBID <= 0 {
			return "", false
		}
		return traktsync.EpisodeEntity(ser.TMDBID, it.Season, it.Episode), true
	}
	return "", false
}

// enqueueTraktChange records a local change in the sync outbox when two-way
// sync is enabled. It returns the mapped entity and whether a row was written;
// disabled sync, items without a TMDB match, and store errors return ok=false
// so callers can count skipped changes.
func (d *Daemon) enqueueTraktChange(st *scrape.Store, it *scrape.Item, field, op string, value float64, at int64) (string, bool) {
	if st == nil || it == nil || !d.syncEnabled(st) {
		return "", false
	}
	return d.enqueueTraktRow(st, it, field, op, value, at)
}

// enqueueTraktRow is enqueueTraktChange without the sync-enabled check, for
// callers that already checked once (e.g. a series expanded to its episodes).
func (d *Daemon) enqueueTraktRow(st *scrape.Store, it *scrape.Item, field, op string, value float64, at int64) (string, bool) {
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

// enqueueWatchedChange records a manual watched/unwatched change in the sync
// outbox. A series expands into one entry per locally known episode.
func (d *Daemon) enqueueWatchedChange(st *scrape.Store, it *scrape.Item, watched bool, at int64) {
	if !d.syncEnabled(st) {
		return
	}
	op, value := "clear", 0.0
	if watched {
		op, value = "set", 1
	}
	if it.Kind != scrape.KindSeries {
		d.enqueueTraktRow(st, it, "watched", op, value, at)
		return
	}
	eps, _, err := st.ListItems(scrape.Query{
		Kind: scrape.KindEpisode, LibraryID: it.LibraryID, SeriesKey: it.Key,
		Sort: scrape.SortSeasonEp, Limit: 5000,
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
		if _, ok := d.enqueueTraktRow(st, &eps[i], "watched", op, value, at); !ok {
			skipped++
		}
	}
	if skipped > 0 && d.log != nil {
		d.log.Debug("trakt sync: series episodes skipped",
			slog.String("series", it.Key), slog.Int("skipped", skipped))
	}
}

// detectBackfillOnWatched runs series-backfill detection for a locally watched
// item when two-way sync is enabled. Matched episodes are also detected by the
// sync engine when their outbox is pushed; running it here handles local events
// immediately and covers unmatched series, which never enter the outbox.
// Episodes auto-marked locally without a TMDB mapping are counted as skipped.
func (d *Daemon) detectBackfillOnWatched(st *scrape.Store, itemID int64) {
	if st == nil || !d.syncEnabled(st) {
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
	if cand != nil && cand.Skipped > 0 {
		total := d.backfillSkipped.Add(int64(cand.Skipped))
		if d.log != nil {
			d.log.Info("trakt sync: backfill skipped unmatched episodes",
				slog.Int64("item_id", itemID), slog.Int("skipped", cand.Skipped), slog.Int64("total_skipped", total))
		}
	}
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

// saveLocalProgress stores playback progress locally and, when two-way sync is
// enabled, records the resulting Trakt change in the outbox. Below the watched
// threshold it enqueues progress.set (or progress.reset_progress for the first
// save of an explicit play-from-start session); at >= 95% the local store has
// already marked the item watched, so it clears pending progress and enqueues
// watched.set. final bypasses the in-playback throttle (e.g. on stop).
// It reports whether the local save succeeded.
func (d *Daemon) saveLocalProgress(st *scrape.Store, it *scrape.Item, pos, dur float64, state *progressSyncState, final bool, now time.Time) bool {
	if st == nil || it == nil {
		return false
	}
	if err := st.SetProgress(it.ID, pos, dur); err != nil {
		return false
	}
	if !d.syncEnabled(st) {
		return true
	}
	if state == nil {
		state = &progressSyncState{}
	}
	at := now.Unix()
	if dur > 0 && pos >= dur*0.95 {
		entity, _ := d.enqueueTraktChange(st, it, "watched", "set", 1, at)
		if entity != "" {
			if err := st.DeleteOutbox(entity, "progress"); err != nil && d.log != nil {
				d.log.Warn("trakt sync: clear progress outbox failed",
					slog.String("entity", entity), slog.String("err", err.Error()))
			}
			state.resetPending = false
		}
		d.detectBackfillOnWatched(st, it.ID)
		return true
	}
	if dur <= 0 {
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
	if _, ok := d.enqueueTraktChange(st, it, "progress", op, pos/dur*100, at); ok {
		state.lastEnqueue = now
		if reset {
			state.resetSent = true
		}
	}
	return true
}
