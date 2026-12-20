package scrape

import (
	"database/sql"
	"errors"
	"time"
)

// SubtitlePref remembers the subtitle choice, timing offset and style for one
// item (schema v18).
type SubtitlePref struct {
	ItemID    int64  `json:"item_id"`
	TrackKind string `json:"track_kind"` // inner | external | online | off
	TrackKey  string `json:"track_key"`
	DelayMS   int    `json:"delay_ms"`
	StyleJSON string `json:"style_json"`
	UpdatedAt int64  `json:"updated_at"`
}

// SeriesSubtitlePref carries a subtitle language preference across episodes.
type SeriesSubtitlePref struct {
	SeriesKey string `json:"series_key"`
	Language  string `json:"language"`
	PreferASS bool   `json:"prefer_ass"`
	UpdatedAt int64  `json:"updated_at"`
}

// ValidSubtitleKind reports whether kind is a supported stored track kind.
func ValidSubtitleKind(kind string) bool {
	switch kind {
	case "inner", "external", "online", "off":
		return true
	}
	return false
}

// SubtitlePref returns the saved preference, or nil when none exists.
func (s *Store) SubtitlePref(itemID int64) (*SubtitlePref, error) {
	var p SubtitlePref
	err := s.q().QueryRow(`SELECT item_id, track_kind, track_key, delay_ms, style_json, updated_at
		FROM item_subtitle_prefs WHERE item_id = ?`, itemID).
		Scan(&p.ItemID, &p.TrackKind, &p.TrackKey, &p.DelayMS, &p.StyleJSON, &p.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &p, nil
}

// SaveSubtitlePref upserts an item preference.
func (s *Store) SaveSubtitlePref(p SubtitlePref) error {
	if p.StyleJSON == "" {
		p.StyleJSON = "{}"
	}
	now := time.Now().Unix()
	if p.UpdatedAt == 0 {
		p.UpdatedAt = now
	}
	_, err := s.q().Exec(`INSERT INTO item_subtitle_prefs
		(item_id, track_kind, track_key, delay_ms, style_json, updated_at)
		VALUES (?,?,?,?,?,?)
		ON CONFLICT(item_id) DO UPDATE SET
			track_kind=excluded.track_kind, track_key=excluded.track_key,
			delay_ms=excluded.delay_ms, style_json=excluded.style_json,
			updated_at=excluded.updated_at`,
		p.ItemID, p.TrackKind, p.TrackKey, p.DelayMS, p.StyleJSON, p.UpdatedAt)
	return err
}

// DeleteSubtitlePref removes an item preference.
func (s *Store) DeleteSubtitlePref(itemID int64) error {
	_, err := s.q().Exec(`DELETE FROM item_subtitle_prefs WHERE item_id = ?`, itemID)
	return err
}

// SeriesSubtitlePref returns the saved series preference, or nil.
func (s *Store) SeriesSubtitlePref(seriesKey string) (*SeriesSubtitlePref, error) {
	var p SeriesSubtitlePref
	var prefer int
	err := s.q().QueryRow(`SELECT series_key, language, prefer_ass, updated_at
		FROM series_subtitle_prefs WHERE series_key = ?`, seriesKey).
		Scan(&p.SeriesKey, &p.Language, &prefer, &p.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	p.PreferASS = prefer != 0
	return &p, nil
}

// SaveSeriesSubtitlePref upserts a series preference.
func (s *Store) SaveSeriesSubtitlePref(p SeriesSubtitlePref) error {
	prefer := 0
	if p.PreferASS {
		prefer = 1
	}
	now := time.Now().Unix()
	if p.UpdatedAt == 0 {
		p.UpdatedAt = now
	}
	_, err := s.q().Exec(`INSERT INTO series_subtitle_prefs
		(series_key, language, prefer_ass, updated_at) VALUES (?,?,?,?)
		ON CONFLICT(series_key) DO UPDATE SET
			language=excluded.language, prefer_ass=excluded.prefer_ass,
			updated_at=excluded.updated_at`,
		p.SeriesKey, p.Language, prefer, p.UpdatedAt)
	return err
}
