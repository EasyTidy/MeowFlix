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
		if _, err := tx.Exec(`UPDATE items SET `+column+` = ? WHERE id = ?`, boolInt(value), id); err != nil {
			return err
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
