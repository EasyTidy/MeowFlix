package scrape

import (
	"database/sql"
	"fmt"
)

// SetPrivate marks or unmarks the given items as private in one transaction.
func (s *Store) SetPrivate(ids []int64, private bool) error {
	return s.setItemFlag(ids, "is_private", private)
}

// SetAdult marks or unmarks the given items as adult in one transaction.
func (s *Store) SetAdult(ids []int64, adult bool) error {
	return s.setItemFlag(ids, "is_adult", adult)
}

func (s *Store) setItemFlag(ids []int64, column string, value bool) error {
	if len(ids) == 0 {
		return nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for _, id := range ids {
		var kind, key string
		err := tx.QueryRow(`SELECT kind, key FROM items WHERE id = ?`, id).Scan(&kind, &key)
		if err == sql.ErrNoRows {
			continue
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE items SET `+column+` = ? WHERE id = ?`, boolInt(value), id); err != nil {
			return err
		}
		// Flagging a series flags all of its episodes too, so a private or
		// adult show cannot leak through episode listings, search, playback
		// queues or the agent. Clearing the flag clears the episodes too.
		if kind == string(KindSeries) {
			if _, err := tx.Exec(`UPDATE items SET `+column+` = ? WHERE kind = 'episode' AND series_key = ?`,
				boolInt(value), key); err != nil {
				return err
			}
		}
		// Hiding an item drops its pending Trakt outbox rows: changes made
		// before it became private/adult must not be pushed later.
		if value {
			if _, err := tx.Exec(`DELETE FROM trakt_outbox WHERE local_item_id = ?`, id); err != nil {
				return err
			}
			if kind == string(KindSeries) {
				if _, err := tx.Exec(`DELETE FROM trakt_outbox WHERE local_item_id IN
					(SELECT id FROM items WHERE kind = 'episode' AND series_key = ?)`, key); err != nil {
					return err
				}
			}
		}
	}
	return tx.Commit()
}

// ItemFlags returns the private and adult flags of one item.
func (s *Store) ItemFlags(id int64) (private, adult bool, err error) {
	var p, a int
	err = s.q().QueryRow(`SELECT is_private, is_adult FROM items WHERE id = ?`, id).Scan(&p, &a)
	if err == sql.ErrNoRows {
		return false, false, fmt.Errorf("%w: %d", ErrItemNotFound, id)
	}
	if err != nil {
		return false, false, err
	}
	return p != 0, a != 0, nil
}

// UnscrapedAdultCount returns how many adult movies/series do not have match
// metadata yet (unmatched or failed), e.g. because adult scraping is off.
// Items matched automatically, manually or from a local NFO are not counted.
func (s *Store) UnscrapedAdultCount() (int, error) {
	var n int
	err := s.q().QueryRow(`SELECT COUNT(*) FROM items
		WHERE is_adult = 1 AND kind IN ('movie','series')
		AND match_state NOT IN ('auto','manual','nfo')`).Scan(&n)
	return n, err
}
