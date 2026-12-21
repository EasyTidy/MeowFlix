package scrape

import "time"

// MediaSourceRow is a configured media source (schema v19). Secrets are kept
// separately in SecretJSON/masked by callers.
type MediaSourceRow struct {
	ID         int64  `json:"id"`
	Kind       string `json:"kind"` // local | webdav | smb | openlist | rclone
	Name       string `json:"name"`
	ConfigJSON string `json:"config_json"`
	SecretJSON string `json:"secret_json,omitempty"`
	Enabled    bool   `json:"enabled"`
	Adult      bool   `json:"adult,omitempty"`
	CreatedAt  int64  `json:"created_at"`
	UpdatedAt  int64  `json:"updated_at"`
}

func (s *Store) MediaSources() ([]MediaSourceRow, error) {
	rows, err := s.q().Query(`SELECT id, kind, name, config_json, secret_json, enabled, adult, created_at, updated_at FROM media_sources ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []MediaSourceRow
	for rows.Next() {
		var r MediaSourceRow
		var en, adult int
		if err := rows.Scan(&r.ID, &r.Kind, &r.Name, &r.ConfigJSON, &r.SecretJSON, &en, &adult, &r.CreatedAt, &r.UpdatedAt); err != nil {
			return nil, err
		}
		r.Enabled = en != 0
		r.Adult = adult != 0
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) MediaSource(id int64) (*MediaSourceRow, error) {
	var r MediaSourceRow
	var en, adult int
	err := s.q().QueryRow(`SELECT id, kind, name, config_json, secret_json, enabled, adult, created_at, updated_at FROM media_sources WHERE id=?`, id).
		Scan(&r.ID, &r.Kind, &r.Name, &r.ConfigJSON, &r.SecretJSON, &en, &adult, &r.CreatedAt, &r.UpdatedAt)
	if err != nil {
		return nil, nil
	}
	r.Enabled = en != 0
	r.Adult = adult != 0
	return &r, nil
}

func (s *Store) SaveMediaSource(r MediaSourceRow) (int64, error) {
	if r.ConfigJSON == "" {
		r.ConfigJSON = "{}"
	}
	if r.SecretJSON == "" {
		r.SecretJSON = "{}"
	}
	now := time.Now().Unix()
	en := 0
	if r.Enabled {
		en = 1
	}
	if r.ID > 0 {
		// Empty secrets on update keep the stored ones: the API masks secrets,
		// so the edit form sends them back blank unless the user re-enters them.
		if r.SecretJSON == "" || r.SecretJSON == "{}" {
			var existing string
			if err := s.q().QueryRow(`SELECT secret_json FROM media_sources WHERE id=?`, r.ID).Scan(&existing); err == nil && existing != "" {
				r.SecretJSON = existing
			}
		}
		_, err := s.q().Exec(`UPDATE media_sources SET kind=?, name=?, config_json=?, secret_json=?, enabled=?, adult=?, updated_at=? WHERE id=?`,
			r.Kind, r.Name, r.ConfigJSON, r.SecretJSON, en, boolInt(r.Adult), now, r.ID)
		return r.ID, err
	}
	res, err := s.q().Exec(`INSERT INTO media_sources (kind, name, config_json, secret_json, enabled, adult, created_at, updated_at) VALUES (?,?,?,?,?,?,?,?)`,
		r.Kind, r.Name, r.ConfigJSON, r.SecretJSON, en, boolInt(r.Adult), now, now)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (s *Store) DeleteMediaSource(id int64) error {
	_, err := s.q().Exec(`DELETE FROM media_sources WHERE id=?`, id)
	return err
}
