package scrape

import (
	"database/sql"
	"encoding/json"
	"errors"
)

const cinemaRecentSettingKey = "cinema_recent"

// CinemaRecent returns the recently played clip ids (oldest first) from the
// settings table.
func (s *Store) CinemaRecent() ([]int64, error) {
	var raw string
	err := s.db.QueryRow(`SELECT value FROM settings WHERE key = ?`, cinemaRecentSettingKey).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return []int64{}, nil
	}
	if err != nil {
		return nil, err
	}
	var ids []int64
	if err := json.Unmarshal([]byte(raw), &ids); err != nil {
		return nil, err
	}
	if ids == nil {
		ids = []int64{}
	}
	return ids, nil
}

// SetCinemaRecent persists the recently played clip ids (oldest first).
func (s *Store) SetCinemaRecent(ids []int64) error {
	if ids == nil {
		ids = []int64{}
	}
	raw, err := json.Marshal(ids)
	if err != nil {
		return err
	}
	return s.SetSettings(map[string]string{cinemaRecentSettingKey: string(raw)})
}

// CinemaRecentIDs is an alias retained for callers using the longer name.
func (s *Store) CinemaRecentIDs() ([]int64, error) { return s.CinemaRecent() }

// SetCinemaRecentIDs is an alias retained for callers using the longer name.
func (s *Store) SetCinemaRecentIDs(ids []int64) error { return s.SetCinemaRecent(ids) }
