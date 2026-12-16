package scrape

import (
	"database/sql"
	"errors"
	"strings"
	"time"
)

// ErrPlaylistNotFound is returned when a playlist id is unknown.
var ErrPlaylistNotFound = errors.New("playlist not found")

// ErrPlaylistOrder is returned when a reorder request does not contain exactly
// the playlist's current items.
var ErrPlaylistOrder = errors.New("playlist order does not match its items")

// Playlist is one user-built, ordered list of library items.
type Playlist struct {
	ID        int64     `json:"id"`
	Name      string    `json:"name"`
	Count     int       `json:"count"`
	CreatedAt time.Time `json:"created_at,omitempty"`
	UpdatedAt time.Time `json:"updated_at,omitempty"`
}

// Playlists lists every playlist, most recently updated first.
func (s *Store) Playlists() ([]Playlist, error) {
	rows, err := s.db.Query(`
SELECT p.id, p.name, p.created_at, p.updated_at,
       (SELECT COUNT(*) FROM playlist_items pi WHERE pi.playlist_id = p.id)
FROM playlists p
ORDER BY p.updated_at DESC, p.id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Playlist
	for rows.Next() {
		var p Playlist
		var created, updated int64
		if err := rows.Scan(&p.ID, &p.Name, &created, &updated, &p.Count); err != nil {
			return nil, err
		}
		p.CreatedAt, p.UpdatedAt = time.Unix(created, 0), time.Unix(updated, 0)
		out = append(out, p)
	}
	return out, rows.Err()
}

// Playlist reads one playlist summary, nil when it does not exist.
func (s *Store) Playlist(id int64) (*Playlist, error) {
	var p Playlist
	var created, updated int64
	err := s.db.QueryRow(`
SELECT p.id, p.name, p.created_at, p.updated_at,
       (SELECT COUNT(*) FROM playlist_items pi WHERE pi.playlist_id = p.id)
FROM playlists p WHERE p.id = ?`, id).Scan(&p.ID, &p.Name, &created, &updated, &p.Count)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	p.CreatedAt, p.UpdatedAt = time.Unix(created, 0), time.Unix(updated, 0)
	return &p, nil
}

// CreatePlaylist inserts an empty named playlist.
func (s *Store) CreatePlaylist(name string) (Playlist, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return Playlist{}, errors.New("playlist name is required")
	}
	now := time.Now()
	res, err := s.db.Exec(
		`INSERT INTO playlists (name, created_at, updated_at) VALUES (?, ?, ?)`,
		name, now.Unix(), now.Unix(),
	)
	if err != nil {
		return Playlist{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Playlist{}, err
	}
	return Playlist{ID: id, Name: name, CreatedAt: now, UpdatedAt: now}, nil
}

// RenamePlaylist updates a playlist's name.
func (s *Store) RenamePlaylist(id int64, name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("playlist name is required")
	}
	res, err := s.db.Exec(`UPDATE playlists SET name = ?, updated_at = ? WHERE id = ?`, name, time.Now().Unix(), id)
	if err != nil {
		return err
	}
	return expectPlaylistRow(res)
}

// DeletePlaylist removes a playlist and its membership rows; library items and
// source files stay untouched.
func (s *Store) DeletePlaylist(id int64) error {
	res, err := s.db.Exec(`DELETE FROM playlists WHERE id = ?`, id)
	if err != nil {
		return err
	}
	return expectPlaylistRow(res)
}

// AddToPlaylist appends an item to a playlist. Re-adding an existing item is a
// no-op and reports added=false.
func (s *Store) AddToPlaylist(playlistID, itemID int64) (bool, error) {
	p, err := s.Playlist(playlistID)
	if err != nil {
		return false, err
	}
	if p == nil {
		return false, ErrPlaylistNotFound
	}
	if _, err := s.GetItem(itemID); err != nil {
		return false, err
	}
	var exists int
	err = s.db.QueryRow(
		`SELECT 1 FROM playlist_items WHERE playlist_id = ? AND item_id = ?`, playlistID, itemID,
	).Scan(&exists)
	if err == nil {
		return false, nil
	}
	if err != sql.ErrNoRows {
		return false, err
	}
	now := time.Now().Unix()
	tx, err := s.db.Begin()
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()
	var next int
	if err := tx.QueryRow(
		`SELECT COALESCE(MAX(position), -1) + 1 FROM playlist_items WHERE playlist_id = ?`, playlistID,
	).Scan(&next); err != nil {
		return false, err
	}
	if _, err := tx.Exec(
		`INSERT INTO playlist_items (playlist_id, item_id, position, added_at) VALUES (?, ?, ?, ?)`,
		playlistID, itemID, next, now,
	); err != nil {
		return false, err
	}
	if _, err := tx.Exec(`UPDATE playlists SET updated_at = ? WHERE id = ?`, now, playlistID); err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}

// RemoveFromPlaylist drops one item from a playlist.
func (s *Store) RemoveFromPlaylist(playlistID, itemID int64) error {
	p, err := s.Playlist(playlistID)
	if err != nil {
		return err
	}
	if p == nil {
		return ErrPlaylistNotFound
	}
	now := time.Now().Unix()
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.Exec(
		`DELETE FROM playlist_items WHERE playlist_id = ? AND item_id = ?`, playlistID, itemID,
	); err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE playlists SET updated_at = ? WHERE id = ?`, now, playlistID); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	return nil
}

// ReorderPlaylist replaces the item order with itemIDs, which must contain
// exactly the playlist's current items.
func (s *Store) ReorderPlaylist(playlistID int64, itemIDs []int64) error {
	p, err := s.Playlist(playlistID)
	if err != nil {
		return err
	}
	if p == nil {
		return ErrPlaylistNotFound
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	rows, err := tx.Query(`SELECT item_id FROM playlist_items WHERE playlist_id = ?`, playlistID)
	if err != nil {
		return err
	}
	current := map[int64]bool{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		current[id] = true
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	if len(itemIDs) != len(current) {
		return ErrPlaylistOrder
	}
	seen := map[int64]bool{}
	for _, id := range itemIDs {
		if !current[id] || seen[id] {
			return ErrPlaylistOrder
		}
		seen[id] = true
	}
	for pos, id := range itemIDs {
		if _, err := tx.Exec(
			`UPDATE playlist_items SET position = ? WHERE playlist_id = ? AND item_id = ?`,
			pos, playlistID, id,
		); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(`UPDATE playlists SET updated_at = ? WHERE id = ?`, time.Now().Unix(), playlistID); err != nil {
		return err
	}
	return tx.Commit()
}

// PlaylistItems returns the ordered items of a playlist. Missing item rows
// (deleted from the library) are skipped.
func (s *Store) PlaylistItems(id int64) ([]Item, error) {
	p, err := s.Playlist(id)
	if err != nil {
		return nil, err
	}
	if p == nil {
		return nil, ErrPlaylistNotFound
	}
	rows, err := s.db.Query(
		`SELECT item_id FROM playlist_items WHERE playlist_id = ? ORDER BY position, item_id`, id,
	)
	if err != nil {
		return nil, err
	}
	var ids []int64
	for rows.Next() {
		var itemID int64
		if err := rows.Scan(&itemID); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, itemID)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	out := make([]Item, 0, len(ids))
	for _, itemID := range ids {
		it, err := s.GetItem(itemID)
		if err != nil {
			if strings.Contains(err.Error(), "not found") {
				continue
			}
			return nil, err
		}
		out = append(out, *it)
	}
	return out, nil
}

// LatestPlaylistContaining returns the most recently updated playlist that
// contains itemID, or 0 when the item is in no playlist.
func (s *Store) LatestPlaylistContaining(itemID int64) (int64, error) {
	var id int64
	err := s.db.QueryRow(`
SELECT p.id FROM playlists p
JOIN playlist_items pi ON pi.playlist_id = p.id
WHERE pi.item_id = ?
ORDER BY p.updated_at DESC, p.id DESC LIMIT 1`, itemID).Scan(&id)
	if err == sql.ErrNoRows {
		return 0, nil
	}
	return id, err
}

func expectPlaylistRow(res sql.Result) error {
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrPlaylistNotFound
	}
	return nil
}
