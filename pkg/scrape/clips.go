package scrape

import (
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"
)

// ErrCinemaClipNotFound is returned when a cinema clip row does not exist.
var ErrCinemaClipNotFound = errors.New("scrape: cinema clip not found")

// CinemaClip is one trailer/featurette/extra file registered for cinema mode.
// Clips live in their own table and never enter items, search or the library
// counters.
type CinemaClip struct {
	ID              int64  `json:"id"`
	ItemID          int64  `json:"item_id,omitempty"`
	SourceID        int64  `json:"source_id,omitempty"`
	Path            string `json:"path"`
	ClipKind        string `json:"clip_kind"`
	Title           string `json:"title"`
	DurationSeconds int    `json:"duration_seconds,omitempty"`
	Private         bool   `json:"private,omitempty"`
	Adult           bool   `json:"adult,omitempty"`
	CreatedAt       int64  `json:"created_at,omitempty"`

	// itemKey links a freshly scanned clip to the item key it belongs to; the
	// engine resolves it to ItemID after publishing the scan.
	itemKey string
}

func escapeLike(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return r.Replace(s)
}

func cinemaClipRootPrefix(root string) string {
	if strings.TrimSpace(root) == "" {
		return ""
	}
	clean := filepath.Clean(root)
	if clean == "." {
		return ""
	}
	if strings.HasSuffix(clean, string(filepath.Separator)) {
		return escapeLike(clean) + "%"
	}
	return escapeLike(clean+string(filepath.Separator)) + "%"
}

// SyncCinemaClips replaces the clips under root for sourceID with clips:
// rows missing from the new set are deleted, existing rows are updated in
// place (UNIQUE(source_id, path)) and new rows are inserted. Rows outside
// root or from other sources are untouched. Manual private/adult flags stay
// set once true (scan-inherited flags can only add to them).
func (s *Store) SyncCinemaClips(sourceID int64, root string, clips []CinemaClip) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if prefix := cinemaClipRootPrefix(root); prefix != "" {
		del := `DELETE FROM cinema_clips WHERE source_id = ? AND path LIKE ? ESCAPE '\'`
		args := []any{sourceID, prefix}
		if len(clips) > 0 {
			ph := make([]string, len(clips))
			for i, c := range clips {
				ph[i] = "?"
				args = append(args, c.Path)
			}
			del += ` AND path NOT IN (` + strings.Join(ph, ",") + `)`
		}
		if _, err := tx.Exec(del, args...); err != nil {
			return fmt.Errorf("scrape: sync cinema clips delete: %w", err)
		}
	}

	stmt, err := tx.Prepare(`INSERT INTO cinema_clips
		(item_id, source_id, path, clip_kind, title, duration_seconds, is_private, is_adult, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(source_id, path) DO UPDATE SET
			item_id=excluded.item_id, clip_kind=excluded.clip_kind, title=excluded.title,
			duration_seconds=excluded.duration_seconds,
			is_private=CASE WHEN cinema_clips.is_private=1 OR excluded.is_private=1 THEN 1 ELSE 0 END,
			is_adult=CASE WHEN cinema_clips.is_adult=1 OR excluded.is_adult=1 THEN 1 ELSE 0 END`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	now := time.Now().Unix()
	for _, c := range clips {
		kind := c.ClipKind
		if kind == "" {
			kind = "trailer"
		}
		created := c.CreatedAt
		if created == 0 {
			created = now
		}
		if _, err := stmt.Exec(c.ItemID, sourceID, c.Path, kind, c.Title, c.DurationSeconds,
			boolInt(c.Private), boolInt(c.Adult), created); err != nil {
			return fmt.Errorf("scrape: sync cinema clip %q: %w", c.Path, err)
		}
	}
	return tx.Commit()
}

const cinemaClipColumns = `id, item_id, source_id, path, clip_kind, title, duration_seconds,
	is_private, is_adult, created_at`

func scanCinemaClip(row rowScanner) (CinemaClip, error) {
	var c CinemaClip
	var priv, adult int
	err := row.Scan(&c.ID, &c.ItemID, &c.SourceID, &c.Path, &c.ClipKind, &c.Title,
		&c.DurationSeconds, &priv, &adult, &c.CreatedAt)
	if err != nil {
		return c, err
	}
	c.Private = priv != 0
	c.Adult = adult != 0
	return c, nil
}

// CinemaClips returns every registered clip ordered by id.
func (s *Store) CinemaClips() ([]CinemaClip, error) {
	rows, err := s.db.Query(`SELECT ` + cinemaClipColumns + ` FROM cinema_clips ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []CinemaClip{}
	for rows.Next() {
		c, err := scanCinemaClip(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// UpdateCinemaClipFlags sets the private/adult flags; nil leaves a flag as is.
func (s *Store) UpdateCinemaClipFlags(id int64, private, adult *bool) error {
	var privArg, adultArg any
	if private != nil {
		privArg = boolInt(*private)
	}
	if adult != nil {
		adultArg = boolInt(*adult)
	}
	res, err := s.db.Exec(`UPDATE cinema_clips SET
		is_private = COALESCE(?, is_private), is_adult = COALESCE(?, is_adult)
		WHERE id = ?`, privArg, adultArg, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrCinemaClipNotFound
	}
	return nil
}

// DeleteCinemaClip removes one clip row.
func (s *Store) DeleteCinemaClip(id int64) error {
	res, err := s.db.Exec(`DELETE FROM cinema_clips WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrCinemaClipNotFound
	}
	return nil
}

// CinemaClipByID loads one clip row.
func (s *Store) CinemaClipByID(id int64) (*CinemaClip, error) {
	row := s.db.QueryRow(`SELECT `+cinemaClipColumns+` FROM cinema_clips WHERE id = ?`, id)
	c, err := scanCinemaClip(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrCinemaClipNotFound
	}
	if err != nil {
		return nil, err
	}
	return &c, nil
}
