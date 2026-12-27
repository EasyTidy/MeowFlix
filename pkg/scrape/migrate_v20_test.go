package scrape

import (
	"database/sql"
	"path/filepath"
	"testing"
)

// schemaV19 is the schema of PR #48 (schema version 19), before the private
// library / adult metadata / external watch log / cinema clips additions.
const schemaV19 = `
CREATE TABLE libraries (
	id         INTEGER PRIMARY KEY AUTOINCREMENT,
	root       TEXT NOT NULL UNIQUE,
	kind       TEXT NOT NULL DEFAULT 'auto',
	name       TEXT NOT NULL DEFAULT '',
	enabled    INTEGER NOT NULL DEFAULT 1,
	created_at INTEGER NOT NULL,
	source_id  INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE items (
	id          INTEGER PRIMARY KEY AUTOINCREMENT,
	library_id  INTEGER NOT NULL REFERENCES libraries(id) ON DELETE CASCADE,
	key         TEXT NOT NULL,
	kind        TEXT NOT NULL,
	title       TEXT NOT NULL,
	year        INTEGER NOT NULL DEFAULT 0,
	end_year    INTEGER NOT NULL DEFAULT 0,
	status      TEXT NOT NULL DEFAULT '',
	season      INTEGER NOT NULL DEFAULT 0,
	episode     INTEGER NOT NULL DEFAULT 0,
	series_key  TEXT NOT NULL DEFAULT '',
	paths       TEXT NOT NULL DEFAULT '[]',
	tmdb_id     INTEGER NOT NULL DEFAULT 0,
	overview    TEXT NOT NULL DEFAULT '',
	poster      TEXT NOT NULL DEFAULT '',
	backdrop    TEXT NOT NULL DEFAULT '',
	logo        TEXT NOT NULL DEFAULT '',
	certification TEXT NOT NULL DEFAULT '',
	rating      REAL NOT NULL DEFAULT 0,
	runtime     INTEGER NOT NULL DEFAULT 0,
	genres      TEXT NOT NULL DEFAULT '[]',
	people      TEXT NOT NULL DEFAULT '[]',
	match_state TEXT NOT NULL DEFAULT 'unmatched',
	match_score REAL NOT NULL DEFAULT 0,
	updated_at  INTEGER NOT NULL,
	created_at  INTEGER NOT NULL DEFAULT 0,
	collection_id       INTEGER NOT NULL DEFAULT 0,
	collection_name     TEXT NOT NULL DEFAULT '',
	collection_poster   TEXT NOT NULL DEFAULT '',
	collection_backdrop TEXT NOT NULL DEFAULT '',
	collection_checked  INTEGER NOT NULL DEFAULT 0,
	favorite            INTEGER NOT NULL DEFAULT 0,
	source_id           INTEGER NOT NULL DEFAULT 0,
	UNIQUE (library_id, key)
);
CREATE TABLE media_sources (
	id          INTEGER PRIMARY KEY AUTOINCREMENT,
	kind        TEXT NOT NULL,
	name        TEXT NOT NULL,
	config_json TEXT NOT NULL DEFAULT '{}',
	secret_json TEXT NOT NULL DEFAULT '{}',
	enabled     INTEGER NOT NULL DEFAULT 1,
	created_at  INTEGER NOT NULL,
	updated_at  INTEGER NOT NULL
);
INSERT INTO libraries (id, root, kind, name, enabled, created_at) VALUES (1, '/media/movies', 'movies', 'movies', 1, 1700000000);
INSERT INTO items (id, library_id, key, kind, title, updated_at) VALUES (1, 1, 'm:old', 'movie', 'Old Movie', 1700000000);
INSERT INTO media_sources (id, kind, name, config_json, secret_json, enabled, created_at, updated_at)
	VALUES (1, 'webdav', 'NAS', '{}', '{}', 1, 1700000000, 1700000000);
PRAGMA user_version=19;
`

func TestMigrateV19ToV20(t *testing.T) {
	path := filepath.Join(t.TempDir(), "index.db")
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(schemaV19); err != nil {
		_ = raw.Close()
		t.Fatalf("build v19 index: %v", err)
	}
	if err := raw.Close(); err != nil {
		t.Fatal(err)
	}

	st, err := Open(path)
	if err != nil {
		t.Fatalf("open v19 index: %v", err)
	}

	var version int
	if err := st.DB().QueryRow(`PRAGMA user_version`).Scan(&version); err != nil {
		t.Fatal(err)
	}
	if version != schemaVersion {
		t.Fatalf("user_version = %d, schemaVersion = %d, want current schema", version, schemaVersion)
	}

	// Old rows keep both flags at 0.
	var private, adult int
	if err := st.DB().QueryRow(`SELECT is_private, is_adult FROM items WHERE id = 1`).Scan(&private, &adult); err != nil {
		t.Fatalf("items flags columns missing: %v", err)
	}
	if private != 0 || adult != 0 {
		t.Fatalf("legacy item flags = %d/%d, want 0/0", private, adult)
	}
	it, err := st.GetItem(1)
	if err != nil || it.Private || it.Adult {
		t.Fatalf("legacy item = %+v %v, want non-private non-adult", it, err)
	}

	var libAdult, srcAdult int
	if err := st.DB().QueryRow(`SELECT adult FROM libraries WHERE id = 1`).Scan(&libAdult); err != nil {
		t.Fatalf("libraries.adult missing: %v", err)
	}
	if libAdult != 0 {
		t.Fatalf("libraries.adult = %d, want 0", libAdult)
	}
	if err := st.DB().QueryRow(`SELECT adult FROM media_sources WHERE id = 1`).Scan(&srcAdult); err != nil {
		t.Fatalf("media_sources.adult missing: %v", err)
	}
	if srcAdult != 0 {
		t.Fatalf("media_sources.adult = %d, want 0", srcAdult)
	}

	for _, table := range []string{"adult_meta", "external_watches", "cinema_clips"} {
		var name string
		if err := st.DB().QueryRow(`SELECT name FROM sqlite_master WHERE type = 'table' AND name = ?`, table).Scan(&name); err != nil {
			t.Fatalf("table %s missing: %v", table, err)
		}
	}
	for _, index := range []string{"idx_items_flags", "idx_cinema_clips_kind", "idx_external_watches_tmdb", "idx_external_watches_watched_at"} {
		var name string
		if err := st.DB().QueryRow(`SELECT name FROM sqlite_master WHERE type = 'index' AND name = ?`, index).Scan(&name); err != nil {
			t.Fatalf("index %s missing: %v", index, err)
		}
	}

	items, total, err := st.ListItems(Query{})
	if err != nil || total != 1 || len(items) != 1 || items[0].Title != "Old Movie" {
		t.Fatalf("legacy item listing = %+v total=%d err=%v", items, total, err)
	}

	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	st, err = Open(path)
	if err != nil {
		t.Fatalf("reopen v20 index: %v", err)
	}
	defer st.Close()
	if err := st.DB().QueryRow(`PRAGMA user_version`).Scan(&version); err != nil {
		t.Fatal(err)
	}
	if version != schemaVersion {
		t.Fatalf("user_version after reopen = %d, want %d", version, schemaVersion)
	}
}
