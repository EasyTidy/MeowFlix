package scrape

import (
	"database/sql"
	"time"
)

// SkipMarkerRow is one stored skip-marker source for a playback target. Any
// of the four time fields may be nil when the source did not identify it.
type SkipMarkerRow struct {
	TargetKey  string
	Source     string // manual | chapters | external
	IntroStart *float64
	IntroEnd   *float64
	OutroStart *float64
	OutroEnd   *float64
	Confidence float64
	FetchedAt  time.Time
}

// SkipMarkers returns every stored source row for targetKey, ordered by id.
func (s *Store) SkipMarkers(targetKey string) ([]SkipMarkerRow, error) {
	rows, err := s.db.Query(`SELECT target_key, source, intro_start, intro_end, outro_start, outro_end, confidence, fetched_at
		FROM skip_markers WHERE target_key = ? ORDER BY id`, targetKey)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SkipMarkerRow
	for rows.Next() {
		var r SkipMarkerRow
		var introStart, introEnd, outroStart, outroEnd sql.NullFloat64
		var fetched int64
		if err := rows.Scan(&r.TargetKey, &r.Source, &introStart, &introEnd, &outroStart, &outroEnd, &r.Confidence, &fetched); err != nil {
			return nil, err
		}
		r.IntroStart = nullFloatPtr(introStart)
		r.IntroEnd = nullFloatPtr(introEnd)
		r.OutroStart = nullFloatPtr(outroStart)
		r.OutroEnd = nullFloatPtr(outroEnd)
		r.FetchedAt = time.Unix(fetched, 0)
		out = append(out, r)
	}
	return out, rows.Err()
}

// SaveSkipMarker inserts or replaces the row for (target_key, source).
func (s *Store) SaveSkipMarker(r SkipMarkerRow) error {
	fetched := r.FetchedAt
	if fetched.IsZero() {
		fetched = time.Now()
	}
	_, err := s.db.Exec(`INSERT INTO skip_markers
		(target_key, source, intro_start, intro_end, outro_start, outro_end, confidence, fetched_at)
		VALUES (?,?,?,?,?,?,?,?)
		ON CONFLICT(target_key, source) DO UPDATE SET
			intro_start=excluded.intro_start, intro_end=excluded.intro_end,
			outro_start=excluded.outro_start, outro_end=excluded.outro_end,
			confidence=excluded.confidence, fetched_at=excluded.fetched_at`,
		r.TargetKey, r.Source, floatPtrOrNull(r.IntroStart), floatPtrOrNull(r.IntroEnd),
		floatPtrOrNull(r.OutroStart), floatPtrOrNull(r.OutroEnd), r.Confidence, fetched.Unix())
	return err
}

// DeleteSkipMarker removes one source row for a target.
func (s *Store) DeleteSkipMarker(targetKey, source string) error {
	_, err := s.db.Exec(`DELETE FROM skip_markers WHERE target_key = ? AND source = ?`, targetKey, source)
	return err
}

func nullFloatPtr(v sql.NullFloat64) *float64 {
	if !v.Valid {
		return nil
	}
	f := v.Float64
	return &f
}

func floatPtrOrNull(p *float64) any {
	if p == nil {
		return nil
	}
	return *p
}
