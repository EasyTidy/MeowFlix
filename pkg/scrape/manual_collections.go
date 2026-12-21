package scrape

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Manual collections are the box sets a user builds by hand. They live in
// their own tables and never mix with the TMDB collections the scraper writes
// onto items: those are regenerated on every match, manual rows are not.
// Manual ids are exposed offset by CollectionManualBase so both kinds share one
// id space in the UI.

// ErrCollectionNotFound is returned when a manual collection id is unknown.
var ErrCollectionNotFound = errors.New("collection not found")

// CreateCollection inserts an empty manual collection.
func (s *Store) CreateCollection(name string) (Collection, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return Collection{}, errors.New("collection name is required")
	}
	now := time.Now()
	res, err := s.db.Exec(
		`INSERT INTO manual_collections (name, created_at, updated_at) VALUES (?, ?, ?)`,
		name, now, now,
	)
	if err != nil {
		return Collection{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Collection{}, err
	}
	return Collection{ID: id + CollectionManualBase, Name: name}, nil
}

// RenameCollection updates the title of a manual collection.
func (s *Store) RenameCollection(id int64, name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("collection name is required")
	}
	raw, err := manualID(id)
	if err != nil {
		return err
	}
	res, err := s.db.Exec(
		`UPDATE manual_collections SET name = ?, updated_at = ? WHERE id = ?`,
		name, time.Now(), raw,
	)
	if err != nil {
		return err
	}
	return expectRow(res, id)
}

// DeleteCollection drops a manual collection and its membership rows.
func (s *Store) DeleteCollection(id int64) error {
	raw, err := manualID(id)
	if err != nil {
		return err
	}
	res, err := s.db.Exec(`DELETE FROM manual_collections WHERE id = ?`, raw)
	if err != nil {
		return err
	}
	return expectRow(res, id)
}

// AddToCollection puts one item into a manual collection. Re-adding is a
// no-op so the UI can be forgiving with double clicks.
func (s *Store) AddToCollection(id, itemID int64) error {
	raw, err := manualID(id)
	if err != nil {
		return err
	}
	if _, err := s.db.Exec(
		`INSERT OR IGNORE INTO manual_collection_items (collection_id, item_id, added_at) VALUES (?, ?, ?)`,
		raw, itemID, time.Now(),
	); err != nil {
		return fmt.Errorf("add item %d to collection %d: %w", itemID, raw, err)
	}
	_, err = s.db.Exec(`UPDATE manual_collections SET updated_at = ? WHERE id = ?`, time.Now(), raw)
	return err
}

// RemoveFromCollection drops one item from a manual collection.
func (s *Store) RemoveFromCollection(id, itemID int64) error {
	raw, err := manualID(id)
	if err != nil {
		return err
	}
	if _, err := s.db.Exec(
		`DELETE FROM manual_collection_items WHERE collection_id = ? AND item_id = ?`, raw, itemID,
	); err != nil {
		return err
	}
	_, err = s.db.Exec(`UPDATE manual_collections SET updated_at = ? WHERE id = ?`, time.Now(), raw)
	return err
}

// manualItemCond is the SQL suffix that applies the visibility rules to items
// joined with the alias i.
func manualItemCond(vis []Visibility) string {
	conds := applyVisibility(nil, vis, "i.")
	if len(conds) == 0 {
		return ""
	}
	return " AND " + strings.Join(conds, " AND ")
}

const manualCollectionColumns = `
SELECT c.id, c.name,
       COALESCE((SELECT i.poster FROM manual_collection_items ci JOIN items i ON i.id = ci.item_id
                 WHERE ci.collection_id = c.id%[1]s ORDER BY ci.added_at LIMIT 1), ''),
       COALESCE((SELECT i.backdrop FROM manual_collection_items ci JOIN items i ON i.id = ci.item_id
                 WHERE ci.collection_id = c.id%[1]s ORDER BY ci.added_at LIMIT 1), ''),
       (SELECT COUNT(*) FROM manual_collection_items ci JOIN items i ON i.id = ci.item_id
        WHERE ci.collection_id = c.id%[1]s),
       COALESCE((SELECT MIN(i.year) FROM manual_collection_items ci JOIN items i ON i.id = ci.item_id
                 WHERE ci.collection_id = c.id%[1]s), 0),
       COALESCE((SELECT MAX(i.year) FROM manual_collection_items ci JOIN items i ON i.id = ci.item_id
                 WHERE ci.collection_id = c.id%[1]s), 0)
FROM manual_collections c`

// manualCollectionVisible limits a manual collection to one that has either no
// resolvable members (a new/empty box) or at least one visible member. A box
// holding only hidden items stays hidden as a whole.
var manualCollectionVisible = `(NOT EXISTS (SELECT 1 FROM manual_collection_items ci JOIN items i ON i.id = ci.item_id WHERE ci.collection_id = c.id)
 OR EXISTS (SELECT 1 FROM manual_collection_items ci JOIN items i ON i.id = ci.item_id WHERE ci.collection_id = c.id%[1]s))`

// ManualCollections lists every manual collection with its artwork taken from
// the first visible item added and its year span/count from the visible
// members. Collections whose only members are hidden by vis are omitted.
func (s *Store) ManualCollections(vis ...Visibility) ([]Collection, error) {
	cond := manualItemCond(vis)
	q := fmt.Sprintf(manualCollectionColumns, cond) +
		fmt.Sprintf("\nWHERE "+manualCollectionVisible+"\nORDER BY c.name COLLATE NOCASE", cond)
	rows, err := s.db.Query(q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Collection
	for rows.Next() {
		c, err := scanManualCollection(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// ManualCollection reads one manual collection, nil when it does not exist or
// when all of its members are hidden by vis.
func (s *Store) ManualCollection(id int64, vis ...Visibility) (*Collection, error) {
	raw, err := manualID(id)
	if err != nil {
		return nil, err
	}
	cond := manualItemCond(vis)
	q := fmt.Sprintf(manualCollectionColumns, cond) +
		fmt.Sprintf("\nWHERE c.id = ? AND "+manualCollectionVisible, cond)
	row := s.db.QueryRow(q, raw)
	c, err := scanManualCollection(row)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &c, nil
}

// ManualCollectionItems lists the members of a manual collection in the order
// they were added.
func (s *Store) ManualCollectionItems(id int64) ([]Item, error) {
	raw, err := manualID(id)
	if err != nil {
		return nil, err
	}
	// The ids come first and the rows are read one by one: joining would make
	// `collection_id` ambiguous in itemColumns, which is written for the items
	// table alone.
	rows, err := s.db.Query(
		`SELECT item_id FROM manual_collection_items WHERE collection_id = ? ORDER BY added_at, item_id`,
		raw,
	)
	if err != nil {
		return nil, err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]Item, 0, len(ids))
	for _, id := range ids {
		it, err := s.GetItem(id)
		if errors.Is(err, sql.ErrNoRows) || it == nil {
			continue // the item was rescanned away
		}
		if err != nil {
			return nil, err
		}
		out = append(out, *it)
	}
	return out, nil
}

// manualID strips the public offset and rejects TMDB ids, which are read-only.
func manualID(id int64) (int64, error) {
	if !IsManualCollection(id) {
		return 0, ErrCollectionNotFound
	}
	return id - CollectionManualBase, nil
}

func expectRow(res sql.Result, id int64) error {
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrCollectionNotFound
	}
	return nil
}

func scanManualCollection(r rowScanner) (Collection, error) {
	var c Collection
	var raw int64
	if err := r.Scan(&raw, &c.Name, &c.Poster, &c.Backdrop, &c.Count, &c.Year, &c.EndYear); err != nil {
		return c, err
	}
	c.ID = raw + CollectionManualBase
	return c, nil
}
