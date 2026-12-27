package scrape

import (
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

// ErrExternalWatchNotFound is returned when an external watch record does not exist.
var ErrExternalWatchNotFound = errors.New("scrape: external watch not found")

// ExternalWatch is one "watched outside the library" record. It lives in its
// own table and is deliberately isolated from items, play history, Trakt and
// the taste profile.
type ExternalWatch struct {
	ID           int64   `json:"id"`
	Title        string  `json:"title"`
	Year         int     `json:"year,omitempty"`
	Kind         string  `json:"kind"`
	TMDBID       int64   `json:"tmdb_id,omitempty"`
	WatchedAt    string  `json:"watched_at,omitempty"`
	Venue        string  `json:"venue,omitempty"`
	VenueKind    string  `json:"venue_kind,omitempty"`
	Rating       float64 `json:"rating,omitempty"`
	Favorite     bool    `json:"favorite,omitempty"`
	Note         string  `json:"note,omitempty"`
	PosterPath   string  `json:"poster_path,omitempty"`
	BackdropPath string  `json:"backdrop_path,omitempty"`
	Overview     string  `json:"overview,omitempty"`
	IsAdult      bool    `json:"is_adult,omitempty"`
	MatchState   string  `json:"match_state"`
	CreatedAt    int64   `json:"created_at,omitempty"`
	UpdatedAt    int64   `json:"updated_at,omitempty"`
}

// WatchlogPatch carries pointer fields so an update can change only the
// fields the caller supplied.
type WatchlogPatch struct {
	Title        *string
	Year         *int
	Kind         *string
	TMDBID       *int64
	WatchedAt    *string
	Venue        *string
	VenueKind    *string
	Rating       *float64
	Favorite     *bool
	Note         *string
	PosterPath   *string
	BackdropPath *string
	Overview     *string
	IsAdult      *bool
	MatchState   *string
}

// WatchlogFilter selects and orders external watch records.
type WatchlogFilter struct {
	Query        string
	Year         int
	VenueKind    string
	Favorite     *bool
	From         string
	To           string
	Sort         string // watched_at (default) | rating | added
	Limit        int
	Offset       int
	IncludeAdult bool
}

var watchlogVenueKinds = map[string]bool{"": true, "cinema": true, "streaming": true, "tv": true, "other": true}
var watchlogKinds = map[string]bool{"movie": true, "series": true, "unknown": true}
var watchlogMatchStates = map[string]bool{"matched": true, "unmatched": true, "manual": true}

func validateExternalWatch(w *ExternalWatch) error {
	w.Title = strings.TrimSpace(w.Title)
	if w.Title == "" {
		return fmt.Errorf("watchlog: title is required")
	}
	if w.Kind == "" {
		w.Kind = "movie"
	}
	if !watchlogKinds[w.Kind] {
		return fmt.Errorf("watchlog: kind must be movie, series or unknown")
	}
	if w.Year < 0 {
		return fmt.Errorf("watchlog: year must be >= 0")
	}
	if w.TMDBID < 0 {
		return fmt.Errorf("watchlog: tmdb_id must be >= 0")
	}
	if w.Rating < 0 || w.Rating > 10 {
		return fmt.Errorf("watchlog: rating must be between 0 and 10")
	}
	if !watchlogVenueKinds[w.VenueKind] {
		return fmt.Errorf("watchlog: venue_kind must be cinema, streaming, tv, other or empty")
	}
	if w.WatchedAt != "" {
		if _, err := time.Parse("2006-01-02", w.WatchedAt); err != nil {
			return fmt.Errorf("watchlog: watched_at must be YYYY-MM-DD")
		}
	}
	if w.MatchState == "" {
		w.MatchState = "unmatched"
	}
	if !watchlogMatchStates[w.MatchState] {
		return fmt.Errorf("watchlog: match_state must be matched, unmatched or manual")
	}
	return nil
}

// CreateExternalWatch validates and inserts a record. Unless force is true,
// an existing record with the same tmdb_id (non-zero) or the same title+year
// (year 0 compares title only) and the same watched_at is returned with
// duplicate=true instead of inserting a new row.
func (s *Store) CreateExternalWatch(w ExternalWatch, force bool) (*ExternalWatch, bool, error) {
	if err := validateExternalWatch(&w); err != nil {
		return nil, false, err
	}
	if !force {
		existing, err := s.findDuplicateExternalWatch(w)
		if err != nil {
			return nil, false, err
		}
		if existing != nil {
			return existing, true, nil
		}
	}
	now := time.Now().Unix()
	w.CreatedAt, w.UpdatedAt = now, now
	res, err := s.db.Exec(`INSERT INTO external_watches
		(title, year, kind, tmdb_id, watched_at, venue, venue_kind, rating, favorite, note,
		 poster_path, backdrop_path, overview, is_adult, match_state, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		w.Title, w.Year, w.Kind, w.TMDBID, w.WatchedAt, w.Venue, w.VenueKind, w.Rating,
		boolInt(w.Favorite), w.Note, w.PosterPath, w.BackdropPath, w.Overview,
		boolInt(w.IsAdult), w.MatchState, now, now)
	if err != nil {
		return nil, false, fmt.Errorf("scrape: create external watch: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return nil, false, err
	}
	out, err := s.GetExternalWatch(id)
	if err != nil {
		return nil, false, err
	}
	return out, false, nil
}

func (s *Store) findDuplicateExternalWatch(w ExternalWatch) (*ExternalWatch, error) {
	title := strings.ToLower(w.Title)
	var cond string
	var args []any
	switch {
	case w.TMDBID != 0 && w.Year != 0:
		cond = "((tmdb_id <> 0 AND tmdb_id = ?) OR (lower(title) = ? AND (year = ? OR year = 0))) AND watched_at = ?"
		args = []any{w.TMDBID, title, w.Year, w.WatchedAt}
	case w.TMDBID != 0:
		cond = "((tmdb_id <> 0 AND tmdb_id = ?) OR (lower(title) = ?)) AND watched_at = ?"
		args = []any{w.TMDBID, title, w.WatchedAt}
	case w.Year != 0:
		cond = "((lower(title) = ? AND (year = ? OR year = 0))) AND watched_at = ?"
		args = []any{title, w.Year, w.WatchedAt}
	default:
		cond = "((lower(title) = ?)) AND watched_at = ?"
		args = []any{title, w.WatchedAt}
	}
	row := s.db.QueryRow(`SELECT `+externalWatchColumns+` FROM external_watches WHERE `+cond+` ORDER BY id LIMIT 1`, args...)
	w2, err := scanExternalWatch(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &w2, nil
}

const externalWatchColumns = `id, title, year, kind, tmdb_id, watched_at, venue, venue_kind,
	rating, favorite, note, poster_path, backdrop_path, overview, is_adult, match_state,
	created_at, updated_at`

func scanExternalWatch(row rowScanner) (ExternalWatch, error) {
	var w ExternalWatch
	var fav, adult int
	err := row.Scan(&w.ID, &w.Title, &w.Year, &w.Kind, &w.TMDBID, &w.WatchedAt,
		&w.Venue, &w.VenueKind, &w.Rating, &fav, &w.Note, &w.PosterPath,
		&w.BackdropPath, &w.Overview, &adult, &w.MatchState, &w.CreatedAt, &w.UpdatedAt)
	if err != nil {
		return w, err
	}
	w.Favorite = fav != 0
	w.IsAdult = adult != 0
	return w, nil
}

// GetExternalWatch loads one record by id.
func (s *Store) GetExternalWatch(id int64) (*ExternalWatch, error) {
	row := s.db.QueryRow(`SELECT `+externalWatchColumns+` FROM external_watches WHERE id = ?`, id)
	w, err := scanExternalWatch(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrExternalWatchNotFound
	}
	if err != nil {
		return nil, err
	}
	return &w, nil
}

// UpdateExternalWatch applies the supplied fields, validates the result and
// returns the updated record.
func (s *Store) UpdateExternalWatch(id int64, patch WatchlogPatch) (*ExternalWatch, error) {
	cur, err := s.GetExternalWatch(id)
	if err != nil {
		return nil, err
	}
	if patch.Title != nil {
		cur.Title = *patch.Title
	}
	if patch.Year != nil {
		cur.Year = *patch.Year
	}
	if patch.Kind != nil {
		cur.Kind = *patch.Kind
	}
	if patch.TMDBID != nil {
		cur.TMDBID = *patch.TMDBID
	}
	if patch.WatchedAt != nil {
		cur.WatchedAt = *patch.WatchedAt
	}
	if patch.Venue != nil {
		cur.Venue = *patch.Venue
	}
	if patch.VenueKind != nil {
		cur.VenueKind = *patch.VenueKind
	}
	if patch.Rating != nil {
		cur.Rating = *patch.Rating
	}
	if patch.Favorite != nil {
		cur.Favorite = *patch.Favorite
	}
	if patch.Note != nil {
		cur.Note = *patch.Note
	}
	if patch.PosterPath != nil {
		cur.PosterPath = *patch.PosterPath
	}
	if patch.BackdropPath != nil {
		cur.BackdropPath = *patch.BackdropPath
	}
	if patch.Overview != nil {
		cur.Overview = *patch.Overview
	}
	if patch.IsAdult != nil {
		cur.IsAdult = *patch.IsAdult
	}
	if patch.MatchState != nil {
		cur.MatchState = *patch.MatchState
	}
	if err := validateExternalWatch(cur); err != nil {
		return nil, err
	}
	now := time.Now().Unix()
	cur.UpdatedAt = now
	_, err = s.db.Exec(`UPDATE external_watches SET
		title=?, year=?, kind=?, tmdb_id=?, watched_at=?, venue=?, venue_kind=?,
		rating=?, favorite=?, note=?, poster_path=?, backdrop_path=?, overview=?,
		is_adult=?, match_state=?, updated_at=? WHERE id=?`,
		cur.Title, cur.Year, cur.Kind, cur.TMDBID, cur.WatchedAt, cur.Venue, cur.VenueKind,
		cur.Rating, boolInt(cur.Favorite), cur.Note, cur.PosterPath, cur.BackdropPath,
		cur.Overview, boolInt(cur.IsAdult), cur.MatchState, now, id)
	if err != nil {
		return nil, err
	}
	return cur, nil
}

// DeleteExternalWatch removes a record.
func (s *Store) DeleteExternalWatch(id int64) error {
	res, err := s.db.Exec(`DELETE FROM external_watches WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrExternalWatchNotFound
	}
	return nil
}

// ListExternalWatches returns the matching records plus the unpaginated total.
func (s *Store) ListExternalWatches(f WatchlogFilter) ([]ExternalWatch, int, error) {
	where := []string{"1=1"}
	var args []any
	if !f.IncludeAdult {
		where = append(where, "is_adult = 0")
	}
	if f.Query != "" {
		needle := "%" + strings.ToLower(strings.TrimSpace(f.Query)) + "%"
		where = append(where, "(lower(title) LIKE ? OR lower(note) LIKE ?)")
		args = append(args, needle, needle)
	}
	if f.Year > 0 {
		where = append(where, "year = ?")
		args = append(args, f.Year)
	}
	if f.VenueKind != "" {
		where = append(where, "venue_kind = ?")
		args = append(args, f.VenueKind)
	}
	if f.Favorite != nil {
		where = append(where, "favorite = ?")
		args = append(args, boolInt(*f.Favorite))
	}
	if f.From != "" {
		where = append(where, "watched_at <> '' AND watched_at >= ?")
		args = append(args, f.From)
	}
	if f.To != "" {
		where = append(where, "watched_at <> '' AND watched_at <= ?")
		args = append(args, f.To)
	}
	cond := strings.Join(where, " AND ")
	var total int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM external_watches WHERE `+cond, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	order := "watched_at DESC, id DESC"
	switch f.Sort {
	case "rating":
		order = "rating DESC, id DESC"
	case "added":
		order = "created_at DESC, id DESC"
	}
	limit := f.Limit
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	offset := f.Offset
	if offset < 0 {
		offset = 0
	}
	args = append(args, limit, offset)
	rows, err := s.db.Query(`SELECT `+externalWatchColumns+` FROM external_watches WHERE `+cond+
		` ORDER BY `+order+` LIMIT ? OFFSET ?`, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []ExternalWatch{}
	for rows.Next() {
		w, err := scanExternalWatch(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, w)
	}
	return out, total, rows.Err()
}

// LocalItemsForExternalWatch returns the non-private local movie/series ids
// matching an external watch record: first by TMDB id (kind aware), then by
// title + year when either side has no TMDB id. Used for the watchlog page's
// "already in library" badge and to decide whether a record needs a virtual
// entry in the movie/series grids.
func (s *Store) LocalItemsForExternalWatch(tmdbID int64, title string, year int, kind string) ([]int64, error) {
	seen := map[int64]bool{}
	var out []int64
	kindClause := "kind IN ('movie','series')"
	switch kind {
	case "movie":
		kindClause = "kind = 'movie'"
	case "series":
		kindClause = "kind = 'series'"
	}
	if tmdbID > 0 {
		rows, err := s.db.Query(`SELECT id FROM items WHERE `+kindClause+` AND tmdb_id = ? AND is_private = 0 ORDER BY id`, tmdbID)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return nil, err
			}
			if !seen[id] {
				seen[id] = true
				out = append(out, id)
			}
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return nil, err
		}
		rows.Close()
	}
	title = strings.TrimSpace(title)
	if title != "" {
		rows, err := s.db.Query(`SELECT id, title, year, tmdb_id FROM items WHERE ` + kindClause + ` AND is_private = 0`)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id, itemTMDB int64
			var itemTitle string
			var itemYear int
			if err := rows.Scan(&id, &itemTitle, &itemYear, &itemTMDB); err != nil {
				rows.Close()
				return nil, err
			}
			if seen[id] {
				continue
			}
			if tmdbID > 0 && itemTMDB > 0 && itemTMDB != tmdbID {
				continue
			}
			if !strings.EqualFold(strings.TrimSpace(itemTitle), title) {
				continue
			}
			if year > 0 && itemYear > 0 && year != itemYear {
				continue
			}
			seen[id] = true
			out = append(out, id)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return nil, err
		}
		rows.Close()
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	if out == nil {
		out = []int64{}
	}
	return out, nil
}

// LocalItemsByTMDB returns the non-private local item ids carrying tmdbID,
// used by the UI to badge a watch record as "already in library".
func (s *Store) LocalItemsByTMDB(tmdbID int64) ([]int64, error) {
	out := []int64{}
	if tmdbID == 0 {
		return out, nil
	}
	rows, err := s.db.Query(`SELECT id FROM items WHERE tmdb_id = ? AND is_private = 0 ORDER BY id`, tmdbID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}
