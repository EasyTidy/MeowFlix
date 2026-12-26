package scrape

import (
	"database/sql"
	"time"
)

// EmbyWatchRecord is the latest local watch state of one Emby/Jellyfin library
// item played through MeowFlix's playback controller.
type EmbyWatchRecord struct {
	ServerKey   string
	ItemID      string
	ItemType    string // Movie | Episode
	Title       string
	SeriesTitle string
	Season      int
	Episode     int
	TMDBID      int64
	IMDbID      string
	Position    float64
	Duration    float64
	Watched     bool
	WatchedAt   int64
	UpdatedAt   int64
}

// EmbyWatchPush is one queued one-way Trakt operation for an Emby play.
type EmbyWatchPush struct {
	ID          int64
	ServerKey   string
	ItemID      string
	EntityKey   string
	ItemType    string
	TMDBID      int64
	Season      int
	Episode     int
	Field       string // progress | watched
	Value       float64
	ChangedAt   int64
	Attempts    int
	NextRetryAt int64
}

func embyWatchNow(v int64) int64 {
	if v > 0 {
		return v
	}
	return time.Now().Unix()
}

// SaveEmbyWatchProgress upserts position/duration and metadata without
// changing the existing watched/watched_at state.
func (s *Store) SaveEmbyWatchProgress(rec EmbyWatchRecord) error {
	now := embyWatchNow(rec.UpdatedAt)
	_, err := s.db.Exec(`INSERT INTO emby_watch_history
		(server_key, item_id, item_type, title, series_title, season, episode, tmdb_id, imdb_id,
		 position, duration, watched, watched_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0, 0, ?)
		ON CONFLICT(server_key, item_id) DO UPDATE SET
			item_type=excluded.item_type, title=excluded.title, series_title=excluded.series_title,
			season=excluded.season, episode=excluded.episode, tmdb_id=excluded.tmdb_id,
			imdb_id=excluded.imdb_id, position=excluded.position, duration=excluded.duration,
			updated_at=excluded.updated_at`,
		rec.ServerKey, rec.ItemID, rec.ItemType, rec.Title, rec.SeriesTitle, rec.Season, rec.Episode,
		rec.TMDBID, rec.IMDbID, rec.Position, rec.Duration, now)
	return err
}

// MarkEmbyWatchWatched marks a record watched and clears its resume position.
func (s *Store) MarkEmbyWatchWatched(rec EmbyWatchRecord, watchedAt int64) error {
	watchedAt = embyWatchNow(watchedAt)
	_, err := s.db.Exec(`INSERT INTO emby_watch_history
		(server_key, item_id, item_type, title, series_title, season, episode, tmdb_id, imdb_id,
		 position, duration, watched, watched_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 0, ?, 1, ?, ?)
		ON CONFLICT(server_key, item_id) DO UPDATE SET
			item_type=excluded.item_type, title=excluded.title, series_title=excluded.series_title,
			season=excluded.season, episode=excluded.episode, tmdb_id=excluded.tmdb_id,
			imdb_id=excluded.imdb_id, position=0, duration=excluded.duration,
			watched=1, watched_at=excluded.watched_at, updated_at=excluded.updated_at`,
		rec.ServerKey, rec.ItemID, rec.ItemType, rec.Title, rec.SeriesTitle, rec.Season, rec.Episode,
		rec.TMDBID, rec.IMDbID, rec.Duration, watchedAt, watchedAt)
	return err
}

// GetEmbyWatch returns one stored record, or nil when it does not exist.
func (s *Store) GetEmbyWatch(serverKey, itemID string) (*EmbyWatchRecord, error) {
	var rec EmbyWatchRecord
	var watched int
	err := s.db.QueryRow(`SELECT server_key, item_id, item_type, title, series_title, season, episode,
		tmdb_id, imdb_id, position, duration, watched, watched_at, updated_at
		FROM emby_watch_history WHERE server_key = ? AND item_id = ?`, serverKey, itemID).Scan(
		&rec.ServerKey, &rec.ItemID, &rec.ItemType, &rec.Title, &rec.SeriesTitle, &rec.Season,
		&rec.Episode, &rec.TMDBID, &rec.IMDbID, &rec.Position, &rec.Duration, &watched,
		&rec.WatchedAt, &rec.UpdatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	rec.Watched = watched != 0
	return &rec, nil
}

// EnqueueEmbyWatchProgress merges a progress push. A new row is throttled by
// 30 seconds unless immediate. While retrying after a failure the existing
// next_retry_at is preserved; an immediate stop can move an unsent throttle
// earlier but never overrides a failure backoff.
func (s *Store) EnqueueEmbyWatchProgress(p EmbyWatchPush, immediate bool) error {
	now := embyWatchNow(p.ChangedAt)
	p.Field = "progress"
	next := now + 30
	if immediate {
		next = now
	}
	_, err := s.db.Exec(`INSERT INTO emby_watch_push
		(server_key, item_id, entity_key, item_type, tmdb_id, season, episode, field, value,
		 changed_at, attempts, next_retry_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, 'progress', ?, ?, 0, ?)
		ON CONFLICT(entity_key, field) DO UPDATE SET
			server_key=excluded.server_key, item_id=excluded.item_id, item_type=excluded.item_type,
			tmdb_id=excluded.tmdb_id, season=excluded.season, episode=excluded.episode,
			value=excluded.value, changed_at=excluded.changed_at,
			next_retry_at=CASE
				WHEN emby_watch_push.attempts > 0 THEN emby_watch_push.next_retry_at
				WHEN excluded.next_retry_at < emby_watch_push.next_retry_at THEN excluded.next_retry_at
				ELSE emby_watch_push.next_retry_at END`,
		p.ServerKey, p.ItemID, p.EntityKey, p.ItemType, p.TMDBID, p.Season, p.Episode, p.Value, now, next)
	return err
}

// EnqueueEmbyWatchWatched drops any unsent progress for the entity and stores
// an immediate watched push.
func (s *Store) EnqueueEmbyWatchWatched(p EmbyWatchPush) error {
	now := embyWatchNow(p.ChangedAt)
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.Exec(`DELETE FROM emby_watch_push WHERE entity_key = ? AND field = 'progress'`, p.EntityKey); err != nil {
		return err
	}
	if _, err := tx.Exec(`INSERT INTO emby_watch_push
		(server_key, item_id, entity_key, item_type, tmdb_id, season, episode, field, value,
		 changed_at, attempts, next_retry_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, 'watched', 1, ?, 0, ?)
		ON CONFLICT(entity_key, field) DO UPDATE SET
			server_key=excluded.server_key, item_id=excluded.item_id, item_type=excluded.item_type,
			tmdb_id=excluded.tmdb_id, season=excluded.season, episode=excluded.episode,
			value=1, changed_at=excluded.changed_at, attempts=0, next_retry_at=excluded.next_retry_at`,
		p.ServerKey, p.ItemID, p.EntityKey, p.ItemType, p.TMDBID, p.Season, p.Episode, now, now); err != nil {
		return err
	}
	return tx.Commit()
}

// DeleteEmbyWatchProgress removes a pending progress push for one entity.
func (s *Store) DeleteEmbyWatchProgress(entityKey string) error {
	_, err := s.db.Exec(`DELETE FROM emby_watch_push WHERE entity_key = ? AND field = 'progress'`, entityKey)
	return err
}

// DueEmbyWatchPushes lists queued pushes ready at now, oldest row first.
func (s *Store) DueEmbyWatchPushes(now int64, limit int) ([]EmbyWatchPush, error) {
	if limit <= 0 {
		limit = 10
	}
	rows, err := s.db.Query(`SELECT id, server_key, item_id, entity_key, item_type, tmdb_id, season,
		episode, field, value, changed_at, attempts, next_retry_at
		FROM emby_watch_push WHERE next_retry_at <= ? ORDER BY id LIMIT ?`, now, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []EmbyWatchPush
	for rows.Next() {
		var p EmbyWatchPush
		if err := rows.Scan(&p.ID, &p.ServerKey, &p.ItemID, &p.EntityKey, &p.ItemType, &p.TMDBID,
			&p.Season, &p.Episode, &p.Field, &p.Value, &p.ChangedAt, &p.Attempts, &p.NextRetryAt); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// DeleteEmbyWatchPush removes a delivered push.
func (s *Store) DeleteEmbyWatchPush(id int64) error {
	_, err := s.db.Exec(`DELETE FROM emby_watch_push WHERE id = ?`, id)
	return err
}

// RetryEmbyWatchPush records a failed attempt and its next retry time.
func (s *Store) RetryEmbyWatchPush(id int64, attempts int, nextRetryAt int64) error {
	_, err := s.db.Exec(`UPDATE emby_watch_push SET attempts = ?, next_retry_at = ? WHERE id = ?`,
		attempts, nextRetryAt, id)
	return err
}

// ClearEmbyWatchPushes discards every pending Emby watch push.
func (s *Store) ClearEmbyWatchPushes() error {
	_, err := s.db.Exec(`DELETE FROM emby_watch_push`)
	return err
}

// NextEmbyWatchPushAt returns the earliest scheduled push time, if any.
func (s *Store) NextEmbyWatchPushAt() (int64, bool, error) {
	var next sql.NullInt64
	if err := s.db.QueryRow(`SELECT MIN(next_retry_at) FROM emby_watch_push`).Scan(&next); err != nil {
		return 0, false, err
	}
	if !next.Valid {
		return 0, false, nil
	}
	return next.Int64, true, nil
}
