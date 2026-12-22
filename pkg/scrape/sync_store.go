package scrape

import (
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// SyncItem is the stored sync baseline and remote snapshot of one Trakt entity
// (a movie or a single episode). Entity is the primary key.
type SyncItem struct {
	Entity string
	// LocalItemID is only a display reference; local copies are resolved
	// dynamically by TMDB via LocalItemsForEntity.
	LocalItemID int64
	Kind        string
	TMDBID      int64
	Season      int
	Episode     int
	// TraktID caches the latest remote playback ID (used by DeletePlayback
	// when clearing progress); 0 when there is no remote playback entry.
	TraktID          int64
	BaseWatched      bool
	BaseWatchedAt    int64
	BaseProgress     float64
	BaseRating       int
	BaseSyncedAt     int64
	RemoteWatched    bool
	RemoteWatchedAt  int64
	RemoteProgress   float64
	RemoteProgressAt int64
	RemoteRating     int
	RemoteRatedAt    int64
	LocalOnlyWatched bool
	UpdatedAt        int64
}

// OutboxEntry is one pending local change waiting to be pushed to Trakt.
// There is at most one row per (entity, field).
type OutboxEntry struct {
	ID          int64
	Entity      string
	Field       string
	Op          string
	Value       float64
	ChangedAt   int64
	LocalItemID int64
}

// ConflictRecord logs an automatic conflict resolution or a pending question
// for the user ("ask" policy).
type ConflictRecord struct {
	ID            int64
	Entity        string
	Field         string
	LocalValue    string
	RemoteValue   string
	LocalAt       int64
	RemoteAt      int64
	Resolution    string
	ResolvedValue string
	CreatedAt     int64
	ResolvedAt    int64
}

// BackfillRecord tracks a series whose earlier episodes are missing as watched.
type BackfillRecord struct {
	LibraryID        int64
	SeriesKey        string
	SeriesTMDB       int64
	WatermarkSeason  int
	WatermarkEpisode int
	State            string
	UpdatedAt        int64
}

// ---- user ratings -------------------------------------------------------------

// UserRating returns the user's personal rating (1..10) for an item, or 0 when
// the item has not been rated.
func (s *Store) UserRating(itemID int64) (int, error) {
	var rating int
	err := s.db.QueryRow(`SELECT rating FROM item_user_ratings WHERE item_id = ?`, itemID).Scan(&rating)
	if err == sql.ErrNoRows {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return rating, nil
}

// SetUserRating stores a personal rating (1..10); 0 clears it. Any other value
// is rejected.
func (s *Store) SetUserRating(itemID int64, rating int) error {
	if rating < 0 || rating > 10 {
		return fmt.Errorf("scrape: user rating %d out of range (0..10)", rating)
	}
	if rating == 0 {
		_, err := s.db.Exec(`DELETE FROM item_user_ratings WHERE item_id = ?`, itemID)
		return err
	}
	_, err := s.db.Exec(`INSERT INTO item_user_ratings (item_id, rating, updated_at) VALUES (?, ?, ?)
		ON CONFLICT(item_id) DO UPDATE SET rating = excluded.rating, updated_at = excluded.updated_at`,
		itemID, rating, time.Now().Unix())
	return err
}

// UserRatingUpdatedAt returns the item_user_ratings.updated_at timestamp and
// whether the item has a saved rating row.
func (s *Store) UserRatingUpdatedAt(itemID int64) (int64, bool, error) {
	var at int64
	err := s.db.QueryRow(`SELECT updated_at FROM item_user_ratings WHERE item_id = ?`, itemID).Scan(&at)
	if err == sql.ErrNoRows {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	return at, true, nil
}

// UserRatings returns the personal ratings of the given items; unrated items
// are absent from the map.
func (s *Store) UserRatings(itemIDs []int64) (map[int64]int, error) {
	out := map[int64]int{}
	if len(itemIDs) == 0 {
		return out, nil
	}
	q := `SELECT item_id, rating FROM item_user_ratings WHERE item_id IN (` +
		strings.Repeat("?,", len(itemIDs)-1) + `?)`
	args := make([]any, len(itemIDs))
	for i, id := range itemIDs {
		args[i] = id
	}
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var rating int
		if err := rows.Scan(&id, &rating); err != nil {
			return nil, err
		}
		out[id] = rating
	}
	return out, rows.Err()
}

// ProgressUpdatedAt returns the play_history.updated_at timestamp and whether
// the item has a play_history row.
func (s *Store) ProgressUpdatedAt(itemID int64) (int64, bool, error) {
	var at int64
	err := s.db.QueryRow(`SELECT updated_at FROM play_history WHERE item_id = ?`, itemID).Scan(&at)
	if err == sql.ErrNoRows {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	return at, true, nil
}

// ---- sync metadata ------------------------------------------------------------

// SyncMeta returns a sync metadata value, or "" when the key is not set.
func (s *Store) SyncMeta(key string) (string, error) {
	var v string
	err := s.db.QueryRow(`SELECT value FROM trakt_sync_meta WHERE key = ?`, key).Scan(&v)
	if err == sql.ErrNoRows {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return v, nil
}

// SetSyncMeta upserts a sync metadata value.
func (s *Store) SetSyncMeta(key, value string) error {
	_, err := s.db.Exec(`INSERT INTO trakt_sync_meta (key, value) VALUES (?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, value)
	return err
}

// DeleteSyncMeta removes a sync metadata key.
func (s *Store) DeleteSyncMeta(key string) error {
	_, err := s.db.Exec(`DELETE FROM trakt_sync_meta WHERE key = ?`, key)
	return err
}

// ---- sync items ---------------------------------------------------------------

const syncItemColumns = `SELECT entity, local_item_id, kind, tmdb_id, season, episode, trakt_id,
	base_watched, base_watched_at, base_progress, base_rating, base_synced_at,
	remote_watched, remote_watched_at, remote_progress, remote_progress_at,
	remote_rating, remote_rated_at, local_only_watched, updated_at FROM trakt_sync_items`

func scanSyncItem(r rowScanner) (SyncItem, error) {
	var it SyncItem
	var baseWatched, remoteWatched, localOnly int
	err := r.Scan(&it.Entity, &it.LocalItemID, &it.Kind, &it.TMDBID, &it.Season, &it.Episode, &it.TraktID,
		&baseWatched, &it.BaseWatchedAt, &it.BaseProgress, &it.BaseRating, &it.BaseSyncedAt,
		&remoteWatched, &it.RemoteWatchedAt, &it.RemoteProgress, &it.RemoteProgressAt,
		&it.RemoteRating, &it.RemoteRatedAt, &localOnly, &it.UpdatedAt)
	if err != nil {
		return it, err
	}
	it.BaseWatched = baseWatched != 0
	it.RemoteWatched = remoteWatched != 0
	it.LocalOnlyWatched = localOnly != 0
	return it, nil
}

// GetSyncItem loads one sync item by entity; nil when missing.
func (s *Store) GetSyncItem(entity string) (*SyncItem, error) {
	it, err := scanSyncItem(s.q().QueryRow(syncItemColumns+` WHERE entity = ?`, entity))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &it, nil
}

// UpsertSyncItem inserts or replaces the sync item for its entity.
func (s *Store) UpsertSyncItem(it SyncItem) error {
	_, err := s.q().Exec(`INSERT INTO trakt_sync_items
		(entity, local_item_id, kind, tmdb_id, season, episode, trakt_id,
		 base_watched, base_watched_at, base_progress, base_rating, base_synced_at,
		 remote_watched, remote_watched_at, remote_progress, remote_progress_at,
		 remote_rating, remote_rated_at, local_only_watched, updated_at)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(entity) DO UPDATE SET
			local_item_id = excluded.local_item_id, kind = excluded.kind, tmdb_id = excluded.tmdb_id,
			season = excluded.season, episode = excluded.episode, trakt_id = excluded.trakt_id,
			base_watched = excluded.base_watched, base_watched_at = excluded.base_watched_at,
			base_progress = excluded.base_progress,
			base_rating = excluded.base_rating, base_synced_at = excluded.base_synced_at,
			remote_watched = excluded.remote_watched, remote_watched_at = excluded.remote_watched_at,
			remote_progress = excluded.remote_progress, remote_progress_at = excluded.remote_progress_at,
			remote_rating = excluded.remote_rating, remote_rated_at = excluded.remote_rated_at,
			local_only_watched = excluded.local_only_watched, updated_at = excluded.updated_at`,
		it.Entity, it.LocalItemID, it.Kind, it.TMDBID, it.Season, it.Episode, it.TraktID,
		boolInt(it.BaseWatched), it.BaseWatchedAt, it.BaseProgress, it.BaseRating, it.BaseSyncedAt,
		boolInt(it.RemoteWatched), it.RemoteWatchedAt, it.RemoteProgress, it.RemoteProgressAt,
		it.RemoteRating, it.RemoteRatedAt, boolInt(it.LocalOnlyWatched), it.UpdatedAt)
	return err
}

// DeleteSyncItem removes one sync item.
func (s *Store) DeleteSyncItem(entity string) error {
	_, err := s.db.Exec(`DELETE FROM trakt_sync_items WHERE entity = ?`, entity)
	return err
}

// ListSyncItems returns every sync item ordered by entity.
func (s *Store) ListSyncItems() ([]SyncItem, error) {
	rows, err := s.db.Query(syncItemColumns + ` ORDER BY entity`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SyncItem
	for rows.Next() {
		it, err := scanSyncItem(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// ---- outbox -------------------------------------------------------------------

// Outbox lists the pending local changes in insertion order.
func (s *Store) Outbox() ([]OutboxEntry, error) {
	rows, err := s.db.Query(`SELECT id, entity, field, op, value, changed_at, local_item_id
		FROM trakt_outbox ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []OutboxEntry
	for rows.Next() {
		var e OutboxEntry
		if err := rows.Scan(&e.ID, &e.Entity, &e.Field, &e.Op, &e.Value, &e.ChangedAt, &e.LocalItemID); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// EnqueueOutbox records a local change for one entity field. A newer change for
// the same (entity, field) replaces the pending row.
func (s *Store) EnqueueOutbox(entity, field, op string, value float64, at int64, localItemID int64) error {
	_, err := s.q().Exec(`INSERT INTO trakt_outbox (entity, field, op, value, changed_at, local_item_id)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(entity, field) DO UPDATE SET
			op = excluded.op, value = excluded.value,
			changed_at = excluded.changed_at, local_item_id = excluded.local_item_id`,
		entity, field, op, value, at, localItemID)
	return err
}

// DeleteOutbox removes one pending change. It uses the active queryer so it
// also works inside WithinTx.
func (s *Store) DeleteOutbox(entity, field string) error {
	_, err := s.q().Exec(`DELETE FROM trakt_outbox WHERE entity = ? AND field = ?`, entity, field)
	return err
}

// DeleteOutboxIf removes one pending change only when it still matches the
// snapshot the engine merged (same op, value and changed_at). It reports
// whether a row was deleted; false means a newer local edit landed in the
// meantime and must be kept.
func (s *Store) DeleteOutboxIf(entity, field, op string, value float64, changedAt int64) (bool, error) {
	res, err := s.db.Exec(`DELETE FROM trakt_outbox
		WHERE entity = ? AND field = ? AND op = ? AND value = ? AND changed_at = ?`,
		entity, field, op, value, changedAt)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

// ClearOutbox removes every pending change.
func (s *Store) ClearOutbox() error {
	_, err := s.db.Exec(`DELETE FROM trakt_outbox`)
	return err
}

// ---- conflicts ----------------------------------------------------------------

// AddConflict records a conflict and returns its id. An empty Resolution
// defaults to "pending"; a zero CreatedAt is filled with the current time.
func (s *Store) AddConflict(c ConflictRecord) (int64, error) {
	resolution := c.Resolution
	if resolution == "" {
		resolution = "pending"
	}
	createdAt := c.CreatedAt
	if createdAt == 0 {
		createdAt = time.Now().Unix()
	}
	res, err := s.db.Exec(`INSERT INTO trakt_conflicts
		(entity, field, local_value, remote_value, local_at, remote_at,
		 resolution, resolved_value, created_at, resolved_at)
		VALUES (?,?,?,?,?,?,?,?,?,?)`,
		c.Entity, c.Field, c.LocalValue, c.RemoteValue, c.LocalAt, c.RemoteAt,
		resolution, c.ResolvedValue, createdAt, c.ResolvedAt)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

const conflictColumns = `SELECT id, entity, field, local_value, remote_value, local_at, remote_at,
	resolution, resolved_value, created_at, resolved_at FROM trakt_conflicts`

func scanConflict(r rowScanner) (ConflictRecord, error) {
	var c ConflictRecord
	err := r.Scan(&c.ID, &c.Entity, &c.Field, &c.LocalValue, &c.RemoteValue, &c.LocalAt, &c.RemoteAt,
		&c.Resolution, &c.ResolvedValue, &c.CreatedAt, &c.ResolvedAt)
	return c, err
}

// PendingConflicts lists conflicts still waiting for the user, oldest first.
func (s *Store) PendingConflicts() ([]ConflictRecord, error) {
	rows, err := s.db.Query(conflictColumns + ` WHERE resolution = 'pending' ORDER BY created_at, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ConflictRecord
	for rows.Next() {
		c, err := scanConflict(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// ConflictByID returns one conflict record, or nil when it does not exist.
func (s *Store) ConflictByID(id int64) (*ConflictRecord, error) {
	row := s.db.QueryRow(conflictColumns+` WHERE id = ?`, id)
	c, err := scanConflict(row)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &c, nil
}

// SupersedePendingConflicts marks any pending conflict for (entity, field) as
// superseded so a newer merge decision replaces it. Superseded records stay in
// the history (ListConflicts) but are no longer pending and cannot be resolved.
func (s *Store) SupersedePendingConflicts(entity, field string, at int64) error {
	_, err := s.q().Exec(`UPDATE trakt_conflicts SET resolution = 'superseded', resolved_at = ?
		WHERE entity = ? AND field = ? AND resolution = 'pending'`, at, entity, field)
	return err
}

// ResolveConflict marks a conflict resolved with the chosen value.
func (s *Store) ResolveConflict(id int64, resolution, resolvedValue string, at int64) error {
	res, err := s.db.Exec(`UPDATE trakt_conflicts SET resolution = ?, resolved_value = ?, resolved_at = ? WHERE id = ?`,
		resolution, resolvedValue, at, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("scrape: conflict %d not found", id)
	}
	return nil
}

// ListConflicts returns up to limit conflict records, newest first.
func (s *Store) ListConflicts(limit int) ([]ConflictRecord, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := s.db.Query(conflictColumns+` ORDER BY created_at DESC, id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ConflictRecord
	for rows.Next() {
		c, err := scanConflict(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// ---- local entity mapping -----------------------------------------------------

func (s *Store) itemIDs(q string, args ...any) ([]int64, error) {
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// LocalItemsForEntity maps a sync entity ("movie:<tmdb>" or
// "episode:<show_tmdb>:<season>:<episode>") to every matching local item,
// across all libraries and copies, in ascending id order. Private and adult
// items are never mapped: they are not read from or written to Trakt.
func (s *Store) LocalItemsForEntity(entity string) ([]int64, error) {
	parts := strings.Split(entity, ":")
	switch {
	case len(parts) == 2 && parts[0] == "movie":
		tmdb, err := strconv.ParseInt(parts[1], 10, 64)
		if err != nil || tmdb <= 0 {
			return nil, nil
		}
		return s.itemIDs(`SELECT id FROM items WHERE kind = 'movie' AND tmdb_id = ?
			AND is_private = 0 AND is_adult = 0 ORDER BY id`, tmdb)
	case len(parts) == 4 && parts[0] == "episode":
		show, errShow := strconv.ParseInt(parts[1], 10, 64)
		season, errSeason := strconv.Atoi(parts[2])
		episode, errEpisode := strconv.Atoi(parts[3])
		if errShow != nil || errSeason != nil || errEpisode != nil || show <= 0 || season < 0 || episode < 0 {
			return nil, nil
		}
		return s.itemIDs(`SELECT e.id FROM items e
			WHERE e.kind = 'episode' AND e.season = ? AND e.episode = ?
			AND e.is_private = 0 AND e.is_adult = 0
			AND EXISTS (SELECT 1 FROM items s
				WHERE s.kind = 'series' AND s.key = e.series_key AND s.tmdb_id = ?
				AND s.is_private = 0 AND s.is_adult = 0)
			ORDER BY e.id`, season, episode, show)
	default:
		return nil, nil
	}
}

// EpisodesForShowTMDB returns every locally known regular, visible episode of
// the series with the given TMDB id, ordered by season and episode. Season 0
// specials are excluded. It expands show-level Trakt history events; private
// and adult episodes (or episodes of a hidden series) are never returned.
func (s *Store) EpisodesForShowTMDB(tmdb int64) ([]Item, error) {
	if tmdb <= 0 {
		return nil, nil
	}
	rows, err := s.db.Query(itemColumns+` e WHERE e.kind = 'episode' AND e.season > 0 AND e.episode > 0
		AND e.is_private = 0 AND e.is_adult = 0
		AND EXISTS (SELECT 1 FROM items s
			WHERE s.kind = 'series' AND s.key = e.series_key AND s.tmdb_id = ?
			AND s.is_private = 0 AND s.is_adult = 0)
		ORDER BY e.season, e.episode, e.id`, tmdb)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Item
	for rows.Next() {
		it, err := scanItem(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// SeriesEpisodesByKey returns the regular episodes of a series within one
// library ordered by season and episode. Season 0 specials and episodes with
// an invalid episode number are excluded.
func (s *Store) SeriesEpisodesByKey(libraryID int64, seriesKey string) ([]Item, error) {
	if seriesKey == "" {
		return nil, nil
	}
	rows, err := s.db.Query(itemColumns+` e WHERE e.kind = 'episode' AND e.library_id = ? AND e.series_key = ?
		AND e.season > 0 AND e.episode > 0
		ORDER BY e.season, e.episode, e.id`, libraryID, seriesKey)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Item
	for rows.Next() {
		it, err := scanItem(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// WatchedState reports whether an item is marked watched in play_history.
func (s *Store) WatchedState(itemID int64) (bool, error) {
	var watched int
	err := s.q().QueryRow(`SELECT watched FROM play_history WHERE item_id = ?`, itemID).Scan(&watched)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return watched != 0, nil
}

// SeriesInLibrary finds the series row for seriesKey in one library.
func (s *Store) SeriesInLibrary(libraryID int64, seriesKey string) (*Item, error) {
	if seriesKey == "" {
		return nil, nil
	}
	row := s.q().QueryRow(itemColumns+` WHERE kind = 'series' AND library_id = ? AND key = ? LIMIT 1`,
		libraryID, seriesKey)
	it, err := scanItem(row)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &it, nil
}

// seriesTMDBForKey resolves the TMDB id of a series key, preferring the copy
// in libraryID.
func (s *Store) seriesTMDBForKey(libraryID int64, seriesKey string) (int64, error) {
	if seriesKey == "" {
		return 0, nil
	}
	var tmdb int64
	err := s.q().QueryRow(`SELECT tmdb_id FROM items WHERE kind = 'series' AND key = ? AND tmdb_id > 0
		ORDER BY (library_id = ?) DESC, id LIMIT 1`, seriesKey, libraryID).Scan(&tmdb)
	if err == sql.ErrNoRows {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return tmdb, nil
}

// clearLocalOnlyWatched removes the local_only_watched marker from the sync
// item of a locally unwatched episode (design §6.3 / §9.2). A missing item or
// unmapped series is a no-op.
func (s *Store) clearLocalOnlyWatched(itemID int64) error {
	it, err := s.GetItem(itemID)
	if err != nil {
		if errors.Is(err, ErrItemNotFound) {
			return nil
		}
		return err
	}
	if it == nil || it.Kind != KindEpisode || it.SeriesKey == "" || it.Season < 0 || it.Episode <= 0 {
		return nil
	}
	tmdb, err := s.seriesTMDBForKey(it.LibraryID, it.SeriesKey)
	if err != nil || tmdb <= 0 {
		return err
	}
	entity := "episode:" + strconv.FormatInt(tmdb, 10) + ":" + strconv.Itoa(it.Season) + ":" + strconv.Itoa(it.Episode)
	_, err = s.q().Exec(`UPDATE trakt_sync_items SET local_only_watched = 0, updated_at = ?
		WHERE entity = ? AND local_only_watched != 0`, time.Now().Unix(), entity)
	return err
}

// clearSeriesLocalOnly clears local_only_watched markers for every episode of
// a series within one library.
func (s *Store) clearSeriesLocalOnly(libraryID int64, seriesKey string) error {
	ids, err := s.itemIDs(`SELECT id FROM items WHERE kind = 'episode' AND library_id = ? AND series_key = ?`,
		libraryID, seriesKey)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := s.clearLocalOnlyWatched(id); err != nil {
			return err
		}
	}
	return nil
}

// ---- series backfill ----------------------------------------------------------

// GetBackfill loads the backfill record for (libraryID, seriesKey); nil when
// no record exists.
func (s *Store) GetBackfill(libraryID int64, seriesKey string) (*BackfillRecord, error) {
	var b BackfillRecord
	err := s.q().QueryRow(`SELECT library_id, series_key, series_tmdb, watermark_season, watermark_episode,
		state, updated_at FROM trakt_series_backfill WHERE library_id = ? AND series_key = ?`,
		libraryID, seriesKey).Scan(&b.LibraryID, &b.SeriesKey, &b.SeriesTMDB, &b.WatermarkSeason, &b.WatermarkEpisode,
		&b.State, &b.UpdatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &b, nil
}

// UpsertBackfill records or updates a series backfill candidate keyed by
// (library_id, series_key). An empty State defaults to "pending".
func (s *Store) UpsertBackfill(b BackfillRecord) error {
	state := b.State
	if state == "" {
		state = "pending"
	}
	_, err := s.q().Exec(`INSERT INTO trakt_series_backfill
		(library_id, series_key, series_tmdb, watermark_season, watermark_episode, state, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(library_id, series_key) DO UPDATE SET
			series_tmdb = excluded.series_tmdb,
			watermark_season = excluded.watermark_season,
			watermark_episode = excluded.watermark_episode,
			state = excluded.state, updated_at = excluded.updated_at`,
		b.LibraryID, b.SeriesKey, b.SeriesTMDB, b.WatermarkSeason, b.WatermarkEpisode, state, b.UpdatedAt)
	return err
}

// ListBackfill returns every backfill record ordered by library and series.
func (s *Store) ListBackfill() ([]BackfillRecord, error) {
	rows, err := s.db.Query(`SELECT library_id, series_key, series_tmdb, watermark_season, watermark_episode,
		state, updated_at FROM trakt_series_backfill ORDER BY library_id, series_key`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []BackfillRecord
	for rows.Next() {
		var b BackfillRecord
		if err := rows.Scan(&b.LibraryID, &b.SeriesKey, &b.SeriesTMDB, &b.WatermarkSeason, &b.WatermarkEpisode,
			&b.State, &b.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// ResetTraktSyncState clears all Trakt sync metadata (meta, sync items, outbox,
// conflicts and series backfill) atomically. Local media state, user ratings
// and SQLite settings (including Trakt credentials and account id) are kept.
func (s *Store) ResetTraktSyncState() error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for _, stmt := range []string{
		`DELETE FROM trakt_sync_meta`,
		`DELETE FROM trakt_sync_items`,
		`DELETE FROM trakt_outbox`,
		`DELETE FROM trakt_conflicts`,
		`DELETE FROM trakt_series_backfill`,
	} {
		if _, err := tx.Exec(stmt); err != nil {
			return err
		}
	}
	return tx.Commit()
}
