package traktsync

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/EasyTidy/MeowFlix/pkg/scrape"
)

// BackfillCandidate describes a series whose earlier episodes are missing as
// watched (design §9). Earlier holds the local item ids of the unwatched
// episodes before the watermark, ordered by season and episode.
type BackfillCandidate struct {
	LibraryID        int64   `json:"library_id"`
	SeriesKey        string  `json:"series_key"`
	SeriesTMDB       int64   `json:"series_tmdb"`
	WatermarkSeason  int     `json:"watermark_season"`
	WatermarkEpisode int     `json:"watermark_episode"`
	Earlier          []int64 `json:"earlier"`
	// Skipped counts earlier episodes that were marked watched locally by an
	// automatic local/sync backfill but have no TMDB mapping and therefore
	// cannot be pushed to Trakt.
	Skipped int `json:"skipped"`
}

func normalizeBackfillPolicy(s Settings) BackfillPolicy {
	if validBackfillPolicy(s.SeriesBackfill) {
		return s.SeriesBackfill
	}
	return BackfillAsk
}

// compareWatermark compares two (season, episode) watermarks.
func compareWatermark(s1, e1, s2, e2 int) int {
	switch {
	case s1 < s2:
		return -1
	case s1 > s2:
		return 1
	case e1 < e2:
		return -1
	case e1 > e2:
		return 1
	}
	return 0
}

// seriesTMDBForLibraryKey resolves the TMDB id of a series key, preferring the
// copy in libraryID and falling back to another library's matched copy. exists
// reports whether any series row with that key was found.
func seriesTMDBForLibraryKey(st *scrape.Store, libraryID int64, seriesKey string) (tmdb int64, exists bool, err error) {
	if seriesKey == "" {
		return 0, false, nil
	}
	ser, err := st.SeriesInLibrary(libraryID, seriesKey)
	if err != nil {
		return 0, false, err
	}
	if ser != nil && (ser.Private || ser.Adult) {
		return 0, false, nil
	}
	if ser != nil {
		exists = true
		tmdb = ser.TMDBID
	}
	if tmdb > 0 {
		return tmdb, exists, nil
	}
	any, err := st.ItemByKey(scrape.KindSeries, seriesKey)
	if err != nil {
		return 0, exists, err
	}
	if any != nil && (any.Private || any.Adult) {
		return 0, false, nil
	}
	if any != nil {
		exists = true
		if tmdb <= 0 {
			tmdb = any.TMDBID
		}
	}
	return tmdb, exists, nil
}

func localOnlyEntities(st *scrape.Store) (map[string]bool, error) {
	items, err := st.ListSyncItems()
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, it := range items {
		if it.LocalOnlyWatched {
			out[it.Entity] = true
		}
	}
	return out, nil
}

// earlierUnwatched returns the local item ids of regular episodes before the
// watermark that are neither watched nor marked local-only. Season 0 specials
// are excluded by SeriesEpisodesByKey.
func earlierUnwatched(st *scrape.Store, libraryID int64, seriesKey string, tmdb int64, wmSeason, wmEpisode int, localOnly map[string]bool) ([]int64, error) {
	eps, err := st.SeriesEpisodesByKey(libraryID, seriesKey)
	if err != nil {
		return nil, err
	}
	if len(eps) == 0 {
		return nil, nil
	}
	ids := make([]int64, len(eps))
	for i := range eps {
		ids[i] = eps[i].ID
	}
	info, err := st.ProgressBatch(ids)
	if err != nil {
		return nil, err
	}
	var out []int64
	for i := range eps {
		ep := &eps[i]
		// Private and adult episodes are never candidates for Trakt backfill.
		if ep.Private || ep.Adult {
			continue
		}
		if compareWatermark(ep.Season, ep.Episode, wmSeason, wmEpisode) >= 0 {
			continue
		}
		if info[ep.ID].Watched {
			continue
		}
		if tmdb > 0 && localOnly[EpisodeEntity(tmdb, ep.Season, ep.Episode)] {
			continue
		}
		out = append(out, ep.ID)
	}
	return out, nil
}

// detectBackfillCandidate computes the raw candidate for a watched episode
// without consulting the stored backfill state or policy.
func detectBackfillCandidate(st *scrape.Store, itemID int64) (*BackfillCandidate, error) {
	it, err := st.GetItem(itemID)
	if err != nil {
		if errors.Is(err, scrape.ErrItemNotFound) {
			return nil, nil
		}
		return nil, err
	}
	if it == nil {
		return nil, nil
	}
	if it.Private || it.Adult {
		return nil, nil
	}
	if it.Kind != scrape.KindEpisode || it.SeriesKey == "" || it.Season <= 0 || it.Episode <= 0 {
		return nil, nil
	}
	tmdb, exists, err := seriesTMDBForLibraryKey(st, it.LibraryID, it.SeriesKey)
	if err != nil {
		return nil, err
	}
	if !exists {
		return nil, nil
	}
	localOnly, err := localOnlyEntities(st)
	if err != nil {
		return nil, err
	}
	earlier, err := earlierUnwatched(st, it.LibraryID, it.SeriesKey, tmdb, it.Season, it.Episode, localOnly)
	if err != nil {
		return nil, err
	}
	if len(earlier) == 0 {
		return nil, nil
	}
	return &BackfillCandidate{
		LibraryID:        it.LibraryID,
		SeriesKey:        it.SeriesKey,
		SeriesTMDB:       tmdb,
		WatermarkSeason:  it.Season,
		WatermarkEpisode: it.Episode,
		Earlier:          earlier,
	}, nil
}

// candidateForRecord rebuilds the candidate of a stored backfill record from
// the current local library state.
func candidateForRecord(st *scrape.Store, rec scrape.BackfillRecord) (*BackfillCandidate, error) {
	tmdb, exists, err := seriesTMDBForLibraryKey(st, rec.LibraryID, rec.SeriesKey)
	if err != nil {
		return nil, err
	}
	if !exists {
		return nil, nil
	}
	if rec.SeriesTMDB > 0 {
		tmdb = rec.SeriesTMDB
	}
	localOnly, err := localOnlyEntities(st)
	if err != nil {
		return nil, err
	}
	earlier, err := earlierUnwatched(st, rec.LibraryID, rec.SeriesKey, tmdb, rec.WatermarkSeason, rec.WatermarkEpisode, localOnly)
	if err != nil {
		return nil, err
	}
	return &BackfillCandidate{
		LibraryID:        rec.LibraryID,
		SeriesKey:        rec.SeriesKey,
		SeriesTMDB:       tmdb,
		WatermarkSeason:  rec.WatermarkSeason,
		WatermarkEpisode: rec.WatermarkEpisode,
		Earlier:          earlier,
	}, nil
}

// DetectBackfill is called on a watched-episode event. It detects earlier
// unwatched episodes of the same series and applies the configured policy:
// "off" does nothing; "ask" records a pending candidate; "local" and "sync"
// apply the backfill immediately (local-only marking vs. enqueueing
// watched.set). Suppressed watermarks (dismissed or already handled at the
// same or a higher watermark) return nil without writing anything.
func DetectBackfill(st *scrape.Store, itemID int64, s Settings) (*BackfillCandidate, error) {
	if st == nil {
		return nil, errors.New("trakt sync: store not configured")
	}
	policy := normalizeBackfillPolicy(s)
	if policy == BackfillOff {
		return nil, nil
	}
	cand, err := detectBackfillCandidate(st, itemID)
	if err != nil || cand == nil {
		return nil, err
	}
	rec, err := st.GetBackfill(cand.LibraryID, cand.SeriesKey)
	if err != nil {
		return nil, err
	}
	if rec != nil && compareWatermark(cand.WatermarkSeason, cand.WatermarkEpisode, rec.WatermarkSeason, rec.WatermarkEpisode) <= 0 {
		switch rec.State {
		case "dismissed", "pending", "done_local", "done_sync":
			return nil, nil
		}
	}
	now := time.Now().Unix()
	switch policy {
	case BackfillAsk:
		if err := st.UpsertBackfill(scrape.BackfillRecord{
			LibraryID:        cand.LibraryID,
			SeriesKey:        cand.SeriesKey,
			SeriesTMDB:       cand.SeriesTMDB,
			WatermarkSeason:  cand.WatermarkSeason,
			WatermarkEpisode: cand.WatermarkEpisode,
			State:            "pending",
			UpdatedAt:        now,
		}); err != nil {
			return nil, err
		}
		return cand, nil
	case BackfillLocal, BackfillSync:
		skipped, err := applyBackfillStore(st, *cand, string(policy), now)
		if err != nil {
			return nil, err
		}
		cand.Skipped = skipped
		return cand, nil
	}
	return nil, nil
}

// applyBackfillStore performs the local/outbox writes and records the new
// state for a backfill choice atomically inside one SQLite transaction. It
// returns the number of earlier episodes that were marked locally but could
// not be mapped to Trakt (and therefore were not pushed/enqueued).
func applyBackfillStore(st *scrape.Store, candidate BackfillCandidate, choice string, now int64) (int, error) {
	switch choice {
	case "local", "sync", "dismiss":
	default:
		return 0, fmt.Errorf("trakt sync: invalid backfill choice %q (expected local, sync or dismiss)", choice)
	}
	skipped := 0
	err := st.WithinTx(func(tx *scrape.Store) error {
		if choice == "dismiss" {
			return tx.UpsertBackfill(scrape.BackfillRecord{
				LibraryID:        candidate.LibraryID,
				SeriesKey:        candidate.SeriesKey,
				SeriesTMDB:       candidate.SeriesTMDB,
				WatermarkSeason:  candidate.WatermarkSeason,
				WatermarkEpisode: candidate.WatermarkEpisode,
				State:            "dismissed",
				UpdatedAt:        now,
			})
		}
		localOnly := choice == "local"
		for _, id := range candidate.Earlier {
			ep, err := tx.GetItem(id)
			if err != nil {
				if errors.Is(err, scrape.ErrItemNotFound) {
					continue
				}
				return err
			}
			if ep == nil || ep.Kind != scrape.KindEpisode || ep.Season <= 0 || ep.Episode <= 0 {
				continue
			}
			// Never mark or enqueue a private/adult episode through backfill.
			if ep.Private || ep.Adult {
				continue
			}
			watched, err := tx.WatchedState(id)
			if err != nil {
				return err
			}
			if watched {
				continue
			}
			if err := tx.SetItemWatched(id, true); err != nil {
				return err
			}
			tmdb := candidate.SeriesTMDB
			if tmdb <= 0 {
				resolved, exists, err := seriesTMDBForLibraryKey(tx, ep.LibraryID, ep.SeriesKey)
				if err != nil {
					return err
				}
				if exists {
					tmdb = resolved
				}
			}
			if tmdb <= 0 {
				// Unmatched series: local marking only; nothing can be pushed.
				skipped++
				continue
			}
			entity := EpisodeEntity(tmdb, ep.Season, ep.Episode)
			// Backfilled episodes are marked watched; drop any pending rewatch
			// progress for that entity so it is not pushed after the backfill.
			if err := tx.DeleteOutbox(entity, "progress"); err != nil {
				return err
			}
			it, err := tx.GetSyncItem(entity)
			if err != nil {
				return err
			}
			if it == nil {
				created, ok := newSyncItem(entity, []int64{id})
				if !ok {
					continue
				}
				it = created
			}
			it.LocalOnlyWatched = localOnly
			if localOnly {
				it.BaseWatched = true
				if it.BaseWatchedAt == 0 {
					it.BaseWatchedAt = now
				}
			}
			it.UpdatedAt = now
			if err := tx.UpsertSyncItem(*it); err != nil {
				return err
			}
			if choice == "sync" {
				if err := tx.EnqueueOutbox(entity, "watched", "set", 1, now, id); err != nil {
					return err
				}
			}
		}
		state := "done_local"
		if choice == "sync" {
			state = "done_sync"
		}
		return tx.UpsertBackfill(scrape.BackfillRecord{
			LibraryID:        candidate.LibraryID,
			SeriesKey:        candidate.SeriesKey,
			SeriesTMDB:       candidate.SeriesTMDB,
			WatermarkSeason:  candidate.WatermarkSeason,
			WatermarkEpisode: candidate.WatermarkEpisode,
			State:            state,
			UpdatedAt:        now,
		})
	})
	if err != nil {
		return 0, err
	}
	return skipped, nil
}

// ApplyBackfill executes the user's choice ("local", "sync" or "dismiss") for
// one candidate.
func ApplyBackfill(ctx context.Context, e *Engine, candidate BackfillCandidate, choice string) error {
	_ = ctx
	if e == nil || e.store == nil {
		return errors.New("trakt sync: engine not configured")
	}
	switch choice {
	case "local", "sync", "dismiss":
	default:
		return fmt.Errorf("trakt sync: invalid backfill choice %q (expected local, sync or dismiss)", choice)
	}
	_, err := applyBackfillStore(e.store, candidate, choice, e.now().Unix())
	return err
}

// BackfillCandidates returns the pending backfill candidates with their
// currently unwatched earlier episodes. Records whose earlier episodes are all
// watched now are omitted.
func (e *Engine) BackfillCandidates() ([]BackfillCandidate, error) {
	if e == nil || e.store == nil {
		return nil, errors.New("trakt sync: engine not configured")
	}
	recs, err := e.store.ListBackfill()
	if err != nil {
		return nil, err
	}
	var out []BackfillCandidate
	for _, rec := range recs {
		if rec.State != "pending" {
			continue
		}
		cand, err := candidateForRecord(e.store, rec)
		if err != nil {
			return nil, err
		}
		if cand == nil || len(cand.Earlier) == 0 {
			continue
		}
		out = append(out, *cand)
	}
	return out, nil
}

// ResolveBackfill applies "local", "sync" or "dismiss" to the pending record of
// (libraryID, seriesKey).
func (e *Engine) ResolveBackfill(ctx context.Context, libraryID int64, seriesKey, choice string) error {
	if e == nil || e.store == nil {
		return errors.New("trakt sync: engine not configured")
	}
	switch choice {
	case "local", "sync", "dismiss":
	default:
		return fmt.Errorf("trakt sync: invalid backfill choice %q (expected local, sync or dismiss)", choice)
	}
	rec, err := e.store.GetBackfill(libraryID, seriesKey)
	if err != nil {
		return err
	}
	if rec == nil {
		return fmt.Errorf("trakt sync: backfill candidate for library %d series %q not found", libraryID, seriesKey)
	}
	if rec.State != "pending" {
		return fmt.Errorf("trakt sync: backfill candidate for library %d series %q is %s, not pending", libraryID, seriesKey, rec.State)
	}
	cand, err := candidateForRecord(e.store, *rec)
	if err != nil {
		return err
	}
	if cand == nil {
		return fmt.Errorf("trakt sync: series %q not found in library %d", seriesKey, libraryID)
	}
	if !e.acquire() {
		return errors.New("trakt sync: sync already in progress")
	}
	defer e.release()
	return ApplyBackfill(ctx, e, *cand, choice)
}

// handleBackfillEvents runs backfill detection for watched-episode events
// produced by an engine round. Unmatched earlier episodes of auto-applied
// policies are counted as skipped because they cannot be pushed to Trakt.
func (e *Engine) handleBackfillEvents(ctx context.Context, s Settings, itemIDs []int64, sum *Summary) error {
	_ = ctx
	if e == nil || e.store == nil {
		return errors.New("trakt sync: engine not configured")
	}
	policy := normalizeBackfillPolicy(s)
	if policy == BackfillOff {
		return nil
	}
	s.SeriesBackfill = policy
	seen := map[int64]bool{}
	for _, id := range itemIDs {
		if id <= 0 || seen[id] {
			continue
		}
		seen[id] = true
		cand, err := DetectBackfill(e.store, id, s)
		if err != nil {
			return err
		}
		if cand == nil {
			continue
		}
		if (policy == BackfillLocal || policy == BackfillSync) && sum != nil {
			sum.Skipped += cand.Skipped
		}
	}
	return nil
}

// previewBackfill counts the series (and episodes) that have earlier unwatched
// local episodes relative to the watched state expected after the first-sync
// merge. Remote history entities (hist) are combined with local watched state.
// Dismissed records at the same or a higher watermark are excluded.
func (e *Engine) previewBackfill(hist map[string]int64) (series, episodes int, err error) {
	libs, err := e.store.Libraries()
	if err != nil {
		return 0, 0, err
	}
	localOnly, err := localOnlyEntities(e.store)
	if err != nil {
		return 0, 0, err
	}
	recs, err := e.store.ListBackfill()
	if err != nil {
		return 0, 0, err
	}
	type recKey struct {
		lib int64
		key string
	}
	recMap := make(map[recKey]scrape.BackfillRecord, len(recs))
	for _, r := range recs {
		recMap[recKey{r.LibraryID, r.SeriesKey}] = r
	}
	for _, lib := range libs {
		items, err := e.store.ItemsByLibrary(lib.ID)
		if err != nil {
			return 0, 0, err
		}
		seriesTMDB := map[string]int64{}
		seriesKeys := map[string]bool{}
		var allEpisodeIDs []int64
		for _, it := range items {
			if it == nil || it.Private || it.Adult {
				continue
			}
			switch it.Kind {
			case scrape.KindSeries:
				if it.TMDBID > 0 {
					seriesTMDB[it.Key] = it.TMDBID
				} else if _, ok := seriesTMDB[it.Key]; !ok {
					seriesTMDB[it.Key] = 0
				}
			case scrape.KindEpisode:
				if it.Season > 0 && it.Episode > 0 && it.SeriesKey != "" {
					seriesKeys[it.SeriesKey] = true
					allEpisodeIDs = append(allEpisodeIDs, it.ID)
				}
			}
		}
		watchInfo, err := e.store.ProgressBatch(allEpisodeIDs)
		if err != nil {
			return 0, 0, err
		}
		for key := range seriesKeys {
			tmdb := seriesTMDB[key]
			if tmdb <= 0 {
				ser, err := e.store.ItemByKey(scrape.KindSeries, key)
				if err != nil {
					return 0, 0, err
				}
				if ser != nil && !ser.Private && !ser.Adult && ser.TMDBID > 0 {
					tmdb = ser.TMDBID
				}
			}
			eps, err := e.store.SeriesEpisodesByKey(lib.ID, key)
			if err != nil {
				return 0, 0, err
			}
			maxS, maxE := 0, 0
			watched := make(map[int64]bool, len(eps))
			for i := range eps {
				ep := &eps[i]
				if ep.Private || ep.Adult {
					continue
				}
				w := watchInfo[ep.ID].Watched
				if tmdb > 0 {
					ent := EpisodeEntity(tmdb, ep.Season, ep.Episode)
					if _, ok := hist[ent]; ok {
						w = true
					}
					if localOnly[ent] {
						w = true
					}
				}
				watched[ep.ID] = w
				if w && compareWatermark(ep.Season, ep.Episode, maxS, maxE) > 0 {
					maxS, maxE = ep.Season, ep.Episode
				}
			}
			if maxS <= 0 {
				continue
			}
			if rec, ok := recMap[recKey{lib.ID, key}]; ok && rec.State == "dismissed" &&
				compareWatermark(maxS, maxE, rec.WatermarkSeason, rec.WatermarkEpisode) <= 0 {
				continue
			}
			count := 0
			for i := range eps {
				ep := &eps[i]
				if ep.Private || ep.Adult {
					continue
				}
				if compareWatermark(ep.Season, ep.Episode, maxS, maxE) >= 0 {
					continue
				}
				if watched[ep.ID] {
					continue
				}
				count++
			}
			if count > 0 {
				series++
				episodes += count
			}
		}
	}
	return series, episodes, nil
}
