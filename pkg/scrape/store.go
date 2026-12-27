package scrape

import (
	"crypto/sha1"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	_ "modernc.org/sqlite" // pure-Go SQLite driver (no CGO)
)

// schemaVersion is bumped when the schema changes; Open migrates forward.
const schemaVersion = 22

const schema = `
CREATE TABLE IF NOT EXISTS libraries (
	id         INTEGER PRIMARY KEY AUTOINCREMENT,
	root       TEXT NOT NULL UNIQUE,
	kind       TEXT NOT NULL DEFAULT 'auto',
	name       TEXT NOT NULL DEFAULT '',
	enabled    INTEGER NOT NULL DEFAULT 1,
	created_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS settings (
	key   TEXT PRIMARY KEY,
	value TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS items (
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
	UNIQUE (library_id, key)
);
CREATE INDEX IF NOT EXISTS idx_items_kind   ON items (kind);
CREATE INDEX IF NOT EXISTS idx_items_series ON items (series_key);
CREATE TABLE IF NOT EXISTS play_history (
	item_id    INTEGER PRIMARY KEY REFERENCES items(id) ON DELETE CASCADE,
	position   REAL NOT NULL DEFAULT 0,
	duration   REAL NOT NULL DEFAULT 0,
	watched    INTEGER NOT NULL DEFAULT 0,
	watched_at INTEGER NOT NULL DEFAULT 0,
	updated_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS emby_servers (
	id              INTEGER PRIMARY KEY AUTOINCREMENT,
	name            TEXT NOT NULL DEFAULT '',
	name_auto       INTEGER NOT NULL DEFAULT 0,
	type            TEXT NOT NULL DEFAULT 'emby',
	address         TEXT NOT NULL DEFAULT '',
	username        TEXT NOT NULL DEFAULT '',
	password        TEXT NOT NULL DEFAULT '',
	api_key         TEXT NOT NULL DEFAULT '',
	device_name     TEXT NOT NULL DEFAULT '',
	skip_tls_verify INTEGER NOT NULL DEFAULT 0,
	created_at      INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS manual_collections (
	id         INTEGER PRIMARY KEY AUTOINCREMENT,
	name       TEXT NOT NULL,
	created_at INTEGER NOT NULL,
	updated_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS manual_collection_items (
	collection_id INTEGER NOT NULL REFERENCES manual_collections(id) ON DELETE CASCADE,
	item_id       INTEGER NOT NULL REFERENCES items(id) ON DELETE CASCADE,
	added_at      INTEGER NOT NULL,
	PRIMARY KEY (collection_id, item_id)
);
CREATE TABLE IF NOT EXISTS path_overrides (
	path       TEXT PRIMARY KEY,
	item_id    INTEGER NOT NULL REFERENCES items(id) ON DELETE CASCADE,
	library_id INTEGER NOT NULL REFERENCES libraries(id) ON DELETE CASCADE
);
CREATE TABLE IF NOT EXISTS hidden_items (
	library_id INTEGER NOT NULL REFERENCES libraries(id) ON DELETE CASCADE,
	key        TEXT NOT NULL,
	hidden_at  INTEGER NOT NULL,
	PRIMARY KEY (library_id, key)
);
CREATE TABLE IF NOT EXISTS playlists (
	id         INTEGER PRIMARY KEY AUTOINCREMENT,
	name       TEXT NOT NULL,
	created_at INTEGER NOT NULL,
	updated_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS playlist_items (
	playlist_id INTEGER NOT NULL REFERENCES playlists(id) ON DELETE CASCADE,
	item_id     INTEGER NOT NULL REFERENCES items(id) ON DELETE CASCADE,
	position    INTEGER NOT NULL,
	added_at    INTEGER NOT NULL,
	PRIMARY KEY (playlist_id, item_id)
);
CREATE INDEX IF NOT EXISTS idx_playlist_items_item ON playlist_items (item_id);
CREATE TABLE IF NOT EXISTS scrape_runs (
	id          INTEGER PRIMARY KEY AUTOINCREMENT,
	library_id  INTEGER NOT NULL REFERENCES libraries(id) ON DELETE CASCADE,
	started_at  INTEGER NOT NULL,
	finished_at INTEGER NOT NULL DEFAULT 0,
	status      TEXT NOT NULL,
	total       INTEGER NOT NULL DEFAULT 0,
	matched     INTEGER NOT NULL DEFAULT 0,
	failed      INTEGER NOT NULL DEFAULT 0,
	message     TEXT NOT NULL DEFAULT ''
);
CREATE TABLE IF NOT EXISTS skip_markers (
	id          INTEGER PRIMARY KEY AUTOINCREMENT,
	target_key  TEXT NOT NULL,
	source      TEXT NOT NULL,
	intro_start REAL,
	intro_end   REAL,
	outro_start REAL,
	outro_end   REAL,
	confidence  REAL NOT NULL DEFAULT 0,
	fetched_at  INTEGER NOT NULL,
	UNIQUE (target_key, source)
);
CREATE TABLE IF NOT EXISTS item_user_ratings (
	item_id    INTEGER PRIMARY KEY,
	rating     INTEGER NOT NULL,
	updated_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS media_sources (
	id          INTEGER PRIMARY KEY AUTOINCREMENT,
	kind        TEXT NOT NULL,
	name        TEXT NOT NULL,
	config_json TEXT NOT NULL DEFAULT '{}',
	secret_json TEXT NOT NULL DEFAULT '{}',
	enabled     INTEGER NOT NULL DEFAULT 1,
	created_at  INTEGER NOT NULL,
	updated_at  INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS item_subtitle_prefs (
	item_id    INTEGER PRIMARY KEY,
	track_kind TEXT NOT NULL,
	track_key  TEXT NOT NULL,
	delay_ms   INTEGER NOT NULL DEFAULT 0,
	style_json TEXT NOT NULL DEFAULT '{}',
	updated_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS series_subtitle_prefs (
	series_key TEXT PRIMARY KEY,
	language   TEXT NOT NULL DEFAULT '',
	prefer_ass INTEGER NOT NULL DEFAULT 0,
	updated_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS trakt_sync_meta (
	key   TEXT PRIMARY KEY,
	value TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS trakt_sync_items (
	entity             TEXT PRIMARY KEY,
	local_item_id      INTEGER NOT NULL DEFAULT 0,
	kind               TEXT NOT NULL,
	tmdb_id            INTEGER NOT NULL DEFAULT 0,
	season             INTEGER NOT NULL DEFAULT 0,
	episode            INTEGER NOT NULL DEFAULT 0,
	trakt_id           INTEGER NOT NULL DEFAULT 0,
	base_watched       INTEGER NOT NULL DEFAULT 0,
	base_watched_at    INTEGER NOT NULL DEFAULT 0,
	base_progress      REAL NOT NULL DEFAULT 0,
	base_rating        INTEGER NOT NULL DEFAULT 0,
	base_synced_at     INTEGER NOT NULL DEFAULT 0,
	remote_watched     INTEGER NOT NULL DEFAULT 0,
	remote_watched_at  INTEGER NOT NULL DEFAULT 0,
	remote_progress    REAL NOT NULL DEFAULT 0,
	remote_progress_at INTEGER NOT NULL DEFAULT 0,
	remote_rating      INTEGER NOT NULL DEFAULT 0,
	remote_rated_at    INTEGER NOT NULL DEFAULT 0,
	local_only_watched INTEGER NOT NULL DEFAULT 0,
	updated_at         INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS trakt_outbox (
	id            INTEGER PRIMARY KEY AUTOINCREMENT,
	entity        TEXT NOT NULL,
	field         TEXT NOT NULL,
	op            TEXT NOT NULL,
	value         REAL NOT NULL DEFAULT 0,
	changed_at    INTEGER NOT NULL,
	local_item_id INTEGER NOT NULL DEFAULT 0,
	UNIQUE (entity, field)
);
CREATE TABLE IF NOT EXISTS trakt_conflicts (
	id             INTEGER PRIMARY KEY AUTOINCREMENT,
	entity         TEXT NOT NULL,
	field          TEXT NOT NULL,
	local_value    TEXT NOT NULL DEFAULT '',
	remote_value   TEXT NOT NULL DEFAULT '',
	local_at       INTEGER NOT NULL DEFAULT 0,
	remote_at      INTEGER NOT NULL DEFAULT 0,
	resolution     TEXT NOT NULL DEFAULT 'pending',
	resolved_value TEXT NOT NULL DEFAULT '',
	created_at     INTEGER NOT NULL,
	resolved_at    INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS trakt_series_backfill (
	library_id        INTEGER NOT NULL,
	series_key        TEXT NOT NULL,
	series_tmdb       INTEGER NOT NULL DEFAULT 0,
	watermark_season  INTEGER NOT NULL DEFAULT 0,
	watermark_episode INTEGER NOT NULL DEFAULT 0,
	state             TEXT NOT NULL DEFAULT 'pending',
	updated_at        INTEGER NOT NULL,
	PRIMARY KEY (library_id, series_key)
);
CREATE TABLE IF NOT EXISTS emby_watch_history (
	server_key   TEXT NOT NULL,
	item_id      TEXT NOT NULL,
	item_type    TEXT NOT NULL,
	title        TEXT NOT NULL DEFAULT '',
	series_title TEXT NOT NULL DEFAULT '',
	season       INTEGER NOT NULL DEFAULT 0,
	episode      INTEGER NOT NULL DEFAULT 0,
	tmdb_id      INTEGER NOT NULL DEFAULT 0,
	imdb_id      TEXT NOT NULL DEFAULT '',
	position     REAL NOT NULL DEFAULT 0,
	duration     REAL NOT NULL DEFAULT 0,
	watched      INTEGER NOT NULL DEFAULT 0,
	watched_at   INTEGER NOT NULL DEFAULT 0,
	updated_at   INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY (server_key, item_id)
);
CREATE TABLE IF NOT EXISTS emby_watch_push (
	id            INTEGER PRIMARY KEY AUTOINCREMENT,
	server_key    TEXT NOT NULL,
	item_id       TEXT NOT NULL,
	entity_key    TEXT NOT NULL,
	item_type     TEXT NOT NULL,
	tmdb_id       INTEGER NOT NULL DEFAULT 0,
	season        INTEGER NOT NULL DEFAULT 0,
	episode       INTEGER NOT NULL DEFAULT 0,
	field         TEXT NOT NULL,
	value         REAL NOT NULL DEFAULT 0,
	changed_at    INTEGER NOT NULL DEFAULT 0,
	attempts      INTEGER NOT NULL DEFAULT 0,
	next_retry_at INTEGER NOT NULL DEFAULT 0,
	UNIQUE (entity_key, field)
);
`

// EmbyServer is one saved media-server connection.
type EmbyServer struct {
	ID   int64
	Name string
	// NameAuto marks a name that was not typed by the user (empty input fell
	// back to the address). A fetched server name may replace it.
	NameAuto      bool
	Type          string
	Address       string
	Username      string
	Password      string
	APIKey        string
	DeviceName    string
	SkipTLSVerify bool
	CreatedAt     time.Time
}

// EmbyServers lists saved servers in creation order.
func (s *Store) EmbyServers() ([]EmbyServer, error) {
	rows, err := s.db.Query(`SELECT id, name, name_auto, type, address, username, password, api_key, device_name, skip_tls_verify, created_at
		FROM emby_servers ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []EmbyServer
	for rows.Next() {
		var e EmbyServer
		var auto, skip int
		var created int64
		if err := rows.Scan(&e.ID, &e.Name, &auto, &e.Type, &e.Address, &e.Username, &e.Password, &e.APIKey,
			&e.DeviceName, &skip, &created); err != nil {
			return nil, err
		}
		e.NameAuto = auto != 0
		e.SkipTLSVerify = skip != 0
		e.CreatedAt = time.Unix(created, 0)
		out = append(out, e)
	}
	return out, rows.Err()
}

// EmbyServerByID returns one saved server, or nil when it does not exist.
func (s *Store) EmbyServerByID(id int64) (*EmbyServer, error) {
	var e EmbyServer
	var auto, skip int
	var created int64
	err := s.db.QueryRow(`SELECT id, name, name_auto, type, address, username, password, api_key, device_name, skip_tls_verify, created_at
		FROM emby_servers WHERE id = ?`, id).Scan(&e.ID, &e.Name, &auto, &e.Type, &e.Address, &e.Username,
		&e.Password, &e.APIKey, &e.DeviceName, &skip, &created)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	e.NameAuto = auto != 0
	e.SkipTLSVerify = skip != 0
	e.CreatedAt = time.Unix(created, 0)
	return &e, nil
}

// AddEmbyServer inserts a server and returns its id.
func (s *Store) AddEmbyServer(e EmbyServer) (int64, error) {
	res, err := s.db.Exec(`INSERT INTO emby_servers
		(name, name_auto, type, address, username, password, api_key, device_name, skip_tls_verify, created_at)
		VALUES (?,?,?,?,?,?,?,?,?,?)`,
		e.Name, boolInt(e.NameAuto), e.Type, e.Address, e.Username, e.Password, e.APIKey, e.DeviceName, boolInt(e.SkipTLSVerify), time.Now().Unix())
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// UpdateEmbyServer replaces a saved server's fields.
func (s *Store) UpdateEmbyServer(e EmbyServer) error {
	_, err := s.db.Exec(`UPDATE emby_servers SET name=?, name_auto=?, type=?, address=?, username=?, password=?, api_key=?,
		device_name=?, skip_tls_verify=? WHERE id=?`,
		e.Name, boolInt(e.NameAuto), e.Type, e.Address, e.Username, e.Password, e.APIKey, e.DeviceName, boolInt(e.SkipTLSVerify), e.ID)
	return err
}

// UpdateEmbyServerAutoName replaces the stored name only when it is still an
// automatic one; a name the user typed is never overwritten.
func (s *Store) UpdateEmbyServerAutoName(id int64, name string) error {
	_, err := s.db.Exec(`UPDATE emby_servers SET name=? WHERE id=? AND name_auto=1`, name, id)
	return err
}

// DeleteEmbyServer removes a saved server.
func (s *Store) DeleteEmbyServer(id int64) error {
	_, err := s.db.Exec(`DELETE FROM emby_servers WHERE id = ?`, id)
	return err
}

// ActiveEmbyServerID is the selected saved server; 0 means the config default.
func (s *Store) ActiveEmbyServerID() (int64, error) {
	var v string
	err := s.db.QueryRow(`SELECT value FROM settings WHERE key = 'emby_active_server'`).Scan(&v)
	if err == sql.ErrNoRows {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	id, _ := strconv.ParseInt(v, 10, 64)
	return id, nil
}

// SetActiveEmbyServerID selects the active saved server (0 = config default).
func (s *Store) SetActiveEmbyServerID(id int64) error {
	_, err := s.db.Exec(`INSERT INTO settings(key, value) VALUES('emby_active_server', ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, strconv.FormatInt(id, 10))
	return err
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// ErrItemNotFound is returned by GetItem when the item does not exist.
var ErrItemNotFound = errors.New("scrape: item not found")

// Store is the SQLite-backed media index.
type Store struct {
	db *sql.DB
	tx *sql.Tx // non-nil only for a transaction-scoped Store from WithinTx
}

// queryer is the subset of *sql.DB and *sql.Tx used by Store methods that can
// run inside a transaction.
type queryer interface {
	Exec(query string, args ...any) (sql.Result, error)
	Query(query string, args ...any) (*sql.Rows, error)
	QueryRow(query string, args ...any) *sql.Row
}

func (s *Store) q() queryer {
	if s.tx != nil {
		return s.tx
	}
	return s.db
}

// WithinTx runs fn with a Store bound to one SQLite transaction. A non-nil
// error from fn rolls back every write made through the transaction Store.
func (s *Store) WithinTx(fn func(tx *Store) error) error {
	if s.tx != nil {
		return errors.New("scrape: nested transaction not supported")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	ts := &Store{db: s.db, tx: tx}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()
	if err := fn(ts); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	committed = true
	return nil
}

// Open opens (creating if needed) the index at path and migrates it.
func Open(path string) (*Store, error) {
	if path == "" {
		return nil, fmt.Errorf("scrape: empty database path")
	}
	if dir := filepath.Dir(path); dir != "." && dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, fmt.Errorf("scrape: create database dir: %w", err)
		}
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("scrape: open database: %w", err)
	}
	// The file stores media-server passwords and TMDB keys. On POSIX systems
	// make it owner-only (Windows relies on directory ACLs).
	if runtime.GOOS != "windows" {
		_ = os.Chmod(path, 0o600)
	}
	// One writer keeps SQLite happy; WAL lets the library UI read while a
	// scan writes.
	db.SetMaxOpenConns(1)
	for _, pragma := range []string{"PRAGMA journal_mode=WAL", "PRAGMA busy_timeout=5000", "PRAGMA foreign_keys=ON"} {
		if _, err := db.Exec(pragma); err != nil {
			db.Close()
			return nil, fmt.Errorf("scrape: %s: %w", pragma, err)
		}
	}
	var oldVersion int
	if err := db.QueryRow("PRAGMA user_version").Scan(&oldVersion); err != nil {
		db.Close()
		return nil, fmt.Errorf("scrape: read schema version: %w", err)
	}
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("scrape: create schema: %w", err)
	}
	// v2: genres on items; v3: library name/enabled and the settings table.
	for _, stmt := range []string{
		`ALTER TABLE libraries ADD COLUMN name TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE libraries ADD COLUMN enabled INTEGER NOT NULL DEFAULT 1`,
	} {
		if _, err := db.Exec(stmt); err != nil && !strings.Contains(err.Error(), "duplicate column") {
			db.Close()
			return nil, fmt.Errorf("scrape: migrate libraries: %w", err)
		}
	}
	if _, err := db.Exec(`ALTER TABLE items ADD COLUMN genres TEXT NOT NULL DEFAULT '[]'`); err != nil &&
		!strings.Contains(err.Error(), "duplicate column") {
		db.Close()
		return nil, fmt.Errorf("scrape: migrate genres: %w", err)
	}
	if _, err := db.Exec(`ALTER TABLE items ADD COLUMN logo TEXT NOT NULL DEFAULT ''`); err != nil &&
		!strings.Contains(err.Error(), "duplicate column") {
		db.Close()
		return nil, fmt.Errorf("scrape: migrate logo: %w", err)
	}
	if _, err := db.Exec(`ALTER TABLE items ADD COLUMN end_year INTEGER NOT NULL DEFAULT 0`); err != nil &&
		!strings.Contains(err.Error(), "duplicate column") {
		db.Close()
		return nil, fmt.Errorf("scrape: migrate end_year: %w", err)
	}
	if _, err := db.Exec(`ALTER TABLE items ADD COLUMN status TEXT NOT NULL DEFAULT ''`); err != nil &&
		!strings.Contains(err.Error(), "duplicate column") {
		db.Close()
		return nil, fmt.Errorf("scrape: migrate status: %w", err)
	}
	if _, err := db.Exec(`ALTER TABLE items ADD COLUMN certification TEXT NOT NULL DEFAULT ''`); err != nil &&
		!strings.Contains(err.Error(), "duplicate column") {
		db.Close()
		return nil, fmt.Errorf("scrape: migrate certification: %w", err)
	}
	if _, err := db.Exec(`ALTER TABLE items ADD COLUMN people TEXT NOT NULL DEFAULT '[]'`); err != nil &&
		!strings.Contains(err.Error(), "duplicate column") {
		db.Close()
		return nil, fmt.Errorf("scrape: migrate people: %w", err)
	}
	if _, err := db.Exec(`ALTER TABLE items ADD COLUMN created_at INTEGER NOT NULL DEFAULT 0`); err != nil &&
		!strings.Contains(err.Error(), "duplicate column") {
		db.Close()
		return nil, fmt.Errorf("scrape: migrate created_at: %w", err)
	}
	for _, stmt := range []string{
		`ALTER TABLE items ADD COLUMN collection_id INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE items ADD COLUMN collection_name TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE items ADD COLUMN collection_poster TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE items ADD COLUMN collection_backdrop TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE items ADD COLUMN collection_checked INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE items ADD COLUMN favorite INTEGER NOT NULL DEFAULT 0`,
	} {
		if _, err := db.Exec(stmt); err != nil && !strings.Contains(err.Error(), "duplicate column") {
			db.Close()
			return nil, fmt.Errorf("scrape: migrate collections: %w", err)
		}
	}
	if _, err := db.Exec(`CREATE INDEX IF NOT EXISTS idx_items_collection ON items (collection_id)`); err != nil {
		db.Close()
		return nil, fmt.Errorf("scrape: migrate collection index: %w", err)
	}
	if _, err := db.Exec(`ALTER TABLE emby_servers ADD COLUMN name_auto INTEGER NOT NULL DEFAULT 0`); err != nil {
		if !strings.Contains(err.Error(), "duplicate column") {
			db.Close()
			return nil, fmt.Errorf("scrape: migrate emby server name_auto: %w", err)
		}
	} else if _, err := db.Exec(`UPDATE emby_servers SET name_auto=1 WHERE name='' OR name=address`); err != nil {
		db.Close()
		return nil, fmt.Errorf("scrape: migrate emby server auto names: %w", err)
	}
	// v17: watched state is stored separately from playback progress so a
	// rewatch can keep watched=1 while carrying progress again. The legacy
	// 95%-is-watched rewrite runs only when upgrading an older schema (or when
	// the columns are actually added); re-running it on every Open would
	// clobber synced remote progress (watched=0, position>=95%).
	addedV17Columns := false
	for _, stmt := range []string{
		`ALTER TABLE play_history ADD COLUMN watched INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE play_history ADD COLUMN watched_at INTEGER NOT NULL DEFAULT 0`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			if !strings.Contains(err.Error(), "duplicate column") {
				db.Close()
				return nil, fmt.Errorf("scrape: migrate play_history: %w", err)
			}
		} else {
			addedV17Columns = true
		}
	}
	if oldVersion < 17 || addedV17Columns {
		if _, err := db.Exec(`UPDATE play_history SET watched=1, watched_at=updated_at, position=0
			WHERE duration > 0 AND position >= duration * 0.95`); err != nil {
			db.Close()
			return nil, fmt.Errorf("scrape: migrate watched state: %w", err)
		}
	}
	if _, err := db.Exec(`ALTER TABLE trakt_sync_items ADD COLUMN base_watched_at INTEGER NOT NULL DEFAULT 0`); err != nil &&
		!strings.Contains(err.Error(), "duplicate column") {
		db.Close()
		return nil, fmt.Errorf("scrape: migrate trakt sync items: %w", err)
	}
	for _, stmt := range []string{
		`ALTER TABLE libraries ADD COLUMN source_id INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE items ADD COLUMN source_id INTEGER NOT NULL DEFAULT 0`,
	} {
		if _, err := db.Exec(stmt); err != nil && !strings.Contains(err.Error(), "duplicate column") {
			db.Close()
			return nil, fmt.Errorf("scrape: migrate source_id: %w", err)
		}
	}
	// v20: private/adult item flags, adult source/library markers, and the
	// adult metadata, external watch log and cinema clip tables.
	for _, stmt := range []string{
		`ALTER TABLE items ADD COLUMN is_private INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE items ADD COLUMN is_adult INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE libraries ADD COLUMN adult INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE media_sources ADD COLUMN adult INTEGER NOT NULL DEFAULT 0`,
		`CREATE INDEX IF NOT EXISTS idx_items_flags ON items(is_private, is_adult)`,
		`CREATE TABLE IF NOT EXISTS adult_meta (
			item_id    INTEGER PRIMARY KEY,
			provider   TEXT NOT NULL DEFAULT '',
			payload    TEXT NOT NULL DEFAULT '{}',
			updated_at INTEGER NOT NULL DEFAULT 0
		)`,
		`CREATE TABLE IF NOT EXISTS external_watches (
			id            INTEGER PRIMARY KEY AUTOINCREMENT,
			title         TEXT NOT NULL,
			year          INTEGER NOT NULL DEFAULT 0,
			kind          TEXT NOT NULL DEFAULT 'movie',
			tmdb_id       INTEGER NOT NULL DEFAULT 0,
			watched_at    TEXT NOT NULL DEFAULT '',
			venue         TEXT NOT NULL DEFAULT '',
			venue_kind    TEXT NOT NULL DEFAULT '',
			rating        REAL NOT NULL DEFAULT 0,
			favorite      INTEGER NOT NULL DEFAULT 0,
			note          TEXT NOT NULL DEFAULT '',
			poster_path   TEXT NOT NULL DEFAULT '',
			backdrop_path TEXT NOT NULL DEFAULT '',
			overview      TEXT NOT NULL DEFAULT '',
			is_adult      INTEGER NOT NULL DEFAULT 0,
			match_state   TEXT NOT NULL DEFAULT 'unmatched',
			created_at    INTEGER NOT NULL DEFAULT 0,
			updated_at    INTEGER NOT NULL DEFAULT 0
		)`,
		`CREATE INDEX IF NOT EXISTS idx_external_watches_tmdb ON external_watches(tmdb_id)`,
		`CREATE INDEX IF NOT EXISTS idx_external_watches_watched_at ON external_watches(watched_at)`,
		`CREATE TABLE IF NOT EXISTS cinema_clips (
			id               INTEGER PRIMARY KEY AUTOINCREMENT,
			item_id          INTEGER NOT NULL DEFAULT 0,
			source_id        INTEGER NOT NULL DEFAULT 0,
			path             TEXT NOT NULL DEFAULT '',
			clip_kind        TEXT NOT NULL DEFAULT 'trailer',
			title            TEXT NOT NULL DEFAULT '',
			duration_seconds INTEGER NOT NULL DEFAULT 0,
			is_private       INTEGER NOT NULL DEFAULT 0,
			is_adult         INTEGER NOT NULL DEFAULT 0,
			created_at       INTEGER NOT NULL DEFAULT 0,
			UNIQUE(source_id, path)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_cinema_clips_kind ON cinema_clips(clip_kind, item_id)`,
	} {
		if _, err := db.Exec(stmt); err != nil && !strings.Contains(err.Error(), "duplicate column") {
			db.Close()
			return nil, fmt.Errorf("scrape: migrate v20: %w", err)
		}
	}
	// v21: Emby library local watch history and one-way Trakt push queue.
	for _, stmt := range []string{
		`CREATE TABLE IF NOT EXISTS emby_watch_history (
			server_key   TEXT NOT NULL,
			item_id      TEXT NOT NULL,
			item_type    TEXT NOT NULL,
			title        TEXT NOT NULL DEFAULT '',
			series_title TEXT NOT NULL DEFAULT '',
			season       INTEGER NOT NULL DEFAULT 0,
			episode      INTEGER NOT NULL DEFAULT 0,
			tmdb_id      INTEGER NOT NULL DEFAULT 0,
			imdb_id      TEXT NOT NULL DEFAULT '',
			position     REAL NOT NULL DEFAULT 0,
			duration     REAL NOT NULL DEFAULT 0,
			watched      INTEGER NOT NULL DEFAULT 0,
			watched_at   INTEGER NOT NULL DEFAULT 0,
			updated_at   INTEGER NOT NULL DEFAULT 0,
			PRIMARY KEY (server_key, item_id)
		)`,
		`CREATE TABLE IF NOT EXISTS emby_watch_push (
			id            INTEGER PRIMARY KEY AUTOINCREMENT,
			server_key    TEXT NOT NULL,
			item_id       TEXT NOT NULL,
			entity_key    TEXT NOT NULL,
			item_type     TEXT NOT NULL,
			tmdb_id       INTEGER NOT NULL DEFAULT 0,
			season        INTEGER NOT NULL DEFAULT 0,
			episode       INTEGER NOT NULL DEFAULT 0,
			field         TEXT NOT NULL,
			value         REAL NOT NULL DEFAULT 0,
			changed_at    INTEGER NOT NULL DEFAULT 0,
			attempts      INTEGER NOT NULL DEFAULT 0,
			next_retry_at INTEGER NOT NULL DEFAULT 0,
			UNIQUE (entity_key, field)
		)`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			db.Close()
			return nil, fmt.Errorf("scrape: migrate v21: %w", err)
		}
	}
	for _, stmt := range []string{
		`ALTER TABLE items ADD COLUMN local_poster TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE items ADD COLUMN local_backdrop TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE items ADD COLUMN local_logo TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE items ADD COLUMN manual_images INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE items ADD COLUMN series_tmdb_id INTEGER NOT NULL DEFAULT 0`,
	} {
		if _, err := db.Exec(stmt); err != nil && !strings.Contains(err.Error(), "duplicate column") {
			db.Close()
			return nil, fmt.Errorf("scrape: migrate artwork: %w", err)
		}
	}
	if oldVersion < 22 {
		// Existing stills belong to the then-current parent, so the first
		// scan after upgrading can distinguish a refresh from a rebind.
		if _, err := db.Exec(`UPDATE items SET series_tmdb_id=COALESCE((
			SELECT p.tmdb_id FROM items p WHERE p.kind='series' AND p.key=items.series_key
			AND p.library_id=items.library_id LIMIT 1), 0) WHERE kind='episode'`); err != nil {
			db.Close()
			return nil, fmt.Errorf("scrape: migrate episode artwork identity: %w", err)
		}
	}
	if _, err := db.Exec(fmt.Sprintf("PRAGMA user_version=%d", schemaVersion)); err != nil {
		db.Close()
		return nil, fmt.Errorf("scrape: set schema version: %w", err)
	}
	return &Store{db: db}, nil
}

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }

// DB exposes the underlying handle for hosts that need their own queries.
func (s *Store) DB() *sql.DB { return s.db }

// ---- libraries ----------------------------------------------------------------

// AddLibrary registers a scan root (idempotent) and returns it.
func (s *Store) AddLibrary(root, kind string) (*Library, error) {
	root = filepath.Clean(root)
	if kind == "" {
		kind = "auto"
	}
	name := filepath.Base(root)
	_, err := s.db.Exec(`INSERT INTO libraries (root, kind, name, enabled, created_at) VALUES (?, ?, ?, 1, ?)
		ON CONFLICT(root) DO UPDATE SET kind = excluded.kind`,
		root, kind, name, time.Now().Unix())
	if err != nil {
		return nil, fmt.Errorf("scrape: add library: %w", err)
	}
	return s.LibraryByRoot(root)
}

// AddLibraryFull registers a library with an explicit name.
func (s *Store) AddLibraryFull(name, root, kind string) (*Library, error) {
	return s.AddLibraryFullSource(name, root, kind, 0)
}

// AddLibraryFullSource registers a library attached to a media source
// (sourceID 0 means an ordinary local folder).
func (s *Store) AddLibraryFullSource(name, root, kind string, sourceID int64) (*Library, error) {
	if sourceID == 0 {
		root = filepath.Clean(root)
	} else if !strings.HasPrefix(root, "/") {
		root = "/" + root
	}
	if kind == "" {
		kind = "auto"
	}
	if name == "" {
		name = filepath.Base(filepath.Clean(root))
	}
	_, err := s.db.Exec(`INSERT INTO libraries (root, kind, name, source_id, enabled, created_at) VALUES (?, ?, ?, ?, 1, ?)
		ON CONFLICT(root) DO UPDATE SET kind = excluded.kind, source_id = excluded.source_id`,
		root, kind, name, sourceID, time.Now().Unix())
	if err != nil {
		return nil, fmt.Errorf("scrape: add library: %w", err)
	}
	return s.LibraryByRoot(root)
}

// UpdateLibrary changes a library's name, path, kind or enabled state.
func (s *Store) UpdateLibrary(id int64, name, root, kind string, enabled bool) error {
	root = filepath.Clean(root)
	if kind == "" {
		kind = "auto"
	}
	if name == "" {
		name = filepath.Base(root)
	}
	en := 0
	if enabled {
		en = 1
	}
	res, err := s.db.Exec(`UPDATE libraries SET name=?, root=?, kind=?, enabled=? WHERE id=?`,
		name, root, kind, en, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("scrape: library %d not found", id)
	}
	return nil
}

// SetLibraryAdult marks the library (root or media source) as adult, so newly
// discovered items inherit is_adult=1 on the next scan. Existing items keep
// their own flags and are never changed here.
func (s *Store) SetLibraryAdult(id int64, adult bool) error {
	res, err := s.db.Exec(`UPDATE libraries SET adult=? WHERE id=?`, boolInt(adult), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("scrape: library %d not found", id)
	}
	return nil
}

// LibraryByRoot loads one library by its root path.
func (s *Store) LibraryByRoot(root string) (*Library, error) {
	var l Library
	var created int64
	var en, adult int
	if err := s.db.QueryRow(`SELECT id, name, root, kind, source_id, adult, enabled, created_at FROM libraries WHERE root = ?`,
		root).Scan(&l.ID, &l.Name, &l.Root, &l.Kind, &l.SourceID, &adult, &en, &created); err != nil {
		// Local roots are still cleaned for callers that pass a raw path.
		if lerr := s.db.QueryRow(`SELECT id, name, root, kind, source_id, adult, enabled, created_at FROM libraries WHERE root = ?`,
			filepath.Clean(root)).Scan(&l.ID, &l.Name, &l.Root, &l.Kind, &l.SourceID, &adult, &en, &created); lerr != nil {
			return nil, fmt.Errorf("scrape: read library: %w", err)
		}
	}
	l.Enabled = en != 0
	l.Adult = adult != 0
	l.CreatedAt = time.Unix(created, 0)
	return &l, nil
}

// LibraryByID loads one library by id.
func (s *Store) LibraryByID(id int64) (*Library, error) {
	var l Library
	var created int64
	var en, adult int
	err := s.db.QueryRow(`SELECT id, name, root, kind, source_id, adult, enabled, created_at FROM libraries WHERE id = ?`, id).
		Scan(&l.ID, &l.Name, &l.Root, &l.Kind, &l.SourceID, &adult, &en, &created)
	if err != nil {
		return nil, fmt.Errorf("scrape: read library: %w", err)
	}
	l.Enabled = en != 0
	l.Adult = adult != 0
	l.CreatedAt = time.Unix(created, 0)
	return &l, nil
}

// Libraries lists configured roots.
func (s *Store) Libraries() ([]Library, error) {
	rows, err := s.db.Query(`SELECT id, name, root, kind, source_id, adult, enabled, created_at FROM libraries ORDER BY name, root`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Library
	for rows.Next() {
		var l Library
		var created int64
		var en, adult int
		if err := rows.Scan(&l.ID, &l.Name, &l.Root, &l.Kind, &l.SourceID, &adult, &en, &created); err != nil {
			return nil, err
		}
		l.Enabled = en != 0
		l.Adult = adult != 0
		l.CreatedAt = time.Unix(created, 0)
		out = append(out, l)
	}
	return out, rows.Err()
}

// ---- settings -----------------------------------------------------------------

// Settings returns all key/value settings.
func (s *Store) Settings() (map[string]string, error) {
	rows, err := s.db.Query(`SELECT key, value FROM settings`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return nil, err
		}
		out[k] = v
	}
	return out, rows.Err()
}

// SetSettings upserts key/value pairs atomically.
func (s *Store) SetSettings(kv map[string]string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for k, v := range kv {
		if _, err := tx.Exec(`INSERT INTO settings (key, value) VALUES (?, ?)
			ON CONFLICT(key) DO UPDATE SET value = excluded.value`, k, v); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// DeleteLibrary removes a root and its items.
func (s *Store) DeleteLibrary(id int64) error {
	_, err := s.db.Exec(`DELETE FROM libraries WHERE id = ?`, id)
	return err
}

// ---- items --------------------------------------------------------------------

// itemInsertSQL upserts by (library_id, key). Updating in place keeps the row
// id stable, so local playback history and open detail pages survive rescans.
// Only carry artwork forward when the row still represents the same work.
const sameArtworkIdentity = `items.kind=excluded.kind AND items.tmdb_id=excluded.tmdb_id
	AND (items.kind<>'episode' OR (items.season=excluded.season AND items.episode=excluded.episode
	AND items.series_tmdb_id=excluded.series_tmdb_id AND
	(items.series_tmdb_id>0 OR items.series_key=excluded.series_key)))`

var itemInsertSQL = `INSERT INTO items
	(library_id, key, kind, title, year, end_year, status, season, episode, series_key, paths,
	 tmdb_id, overview, poster, backdrop, logo, certification, collection_id, collection_name, collection_poster, collection_backdrop,
	 collection_checked, rating, runtime, genres, people, match_state, match_score, updated_at, created_at, is_private, is_adult,
	 local_poster, local_backdrop, local_logo, manual_images, series_tmdb_id)
	VALUES (` + strings.Repeat("?,", 36) + `?)
	ON CONFLICT(library_id, key) DO UPDATE SET
		title=excluded.title, year=excluded.year, end_year=excluded.end_year, status=excluded.status,
		season=excluded.season, episode=excluded.episode, series_key=excluded.series_key, paths=excluded.paths,
		tmdb_id=excluded.tmdb_id, overview=excluded.overview,
		poster=CASE WHEN (` + sameArtworkIdentity + `) AND (items.manual_images & 1 <> 0 OR excluded.poster='') THEN items.poster ELSE excluded.poster END,
		backdrop=CASE WHEN (` + sameArtworkIdentity + `) AND (items.manual_images & 2 <> 0 OR excluded.backdrop='') THEN items.backdrop ELSE excluded.backdrop END,
		logo=CASE WHEN (` + sameArtworkIdentity + `) AND excluded.logo='' THEN items.logo ELSE excluded.logo END,
		manual_images=CASE WHEN (` + sameArtworkIdentity + `) THEN items.manual_images | excluded.manual_images ELSE excluded.manual_images END,
		local_poster=excluded.local_poster, local_backdrop=excluded.local_backdrop, local_logo=excluded.local_logo,
		series_tmdb_id=excluded.series_tmdb_id, certification=excluded.certification, collection_id=excluded.collection_id, collection_name=excluded.collection_name,
		collection_poster=excluded.collection_poster, collection_backdrop=excluded.collection_backdrop,
		collection_checked=excluded.collection_checked, rating=excluded.rating, runtime=excluded.runtime,
		genres=excluded.genres, people=excluded.people, match_state=excluded.match_state,
		match_score=excluded.match_score, updated_at=excluded.updated_at`

// jsonString encodes v without HTML escaping. The default encoder turns "&"
// into "&"; genre filters then could not match names like
// "Sci-Fi & Fantasy" stored in the row.
func jsonString(v any) string {
	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return "[]"
	}
	return strings.TrimSuffix(b.String(), "\n")
}

func sliceOrEmpty[T any](v []T) []T {
	if v == nil {
		return []T{}
	}
	return v
}

func execItem(stmt *sql.Stmt, libraryID int64, it *Item, now int64) error {
	it.LibraryID = libraryID
	created := now
	if !it.CreatedAt.IsZero() {
		created = it.CreatedAt.Unix()
	}
	it.UpdatedAt = time.Unix(now, 0)
	paths := jsonString(sliceOrEmpty(it.Paths))
	genres := jsonString(sliceOrEmpty(it.Genres))
	people := jsonString(sliceOrEmpty(it.People))
	if _, err := stmt.Exec(libraryID, it.Key, string(it.Kind), it.Title, it.Year, it.EndYear, it.Status, it.Season, it.Episode,
		it.SeriesKey, paths, it.TMDBID, it.Overview, it.Poster, it.Backdrop, it.Logo, it.Certification,
		it.CollectionID, it.CollectionName, it.CollectionPoster, it.CollectionBackdrop, boolInt(it.CollectionChecked),
		it.Rating, it.Runtime, genres, people, string(it.State), it.Score, now, created,
		boolInt(it.Private), boolInt(it.Adult), it.LocalPoster, it.LocalBackdrop, it.LocalLogo, it.ManualImages, it.SeriesTMDBID); err != nil {
		return fmt.Errorf("scrape: upsert item %q: %w", it.Key, err)
	}
	return nil
}

// ReplaceItems swaps in a fresh scan result for one library in a single
// transaction, so readers never see a half-written library. Rows whose key is
// still present are updated in place; only vanished files are deleted.
func (s *Store) ReplaceItems(libraryID int64, items []*Item) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	stmt, err := tx.Prepare(itemInsertSQL)
	if err != nil {
		return err
	}
	defer stmt.Close()
	now := time.Now().Unix()
	keep := make(map[string]struct{}, len(items))
	for _, it := range items {
		keep[it.Key] = struct{}{}
		if err := execItem(stmt, libraryID, it, now); err != nil {
			return err
		}
	}
	// Split rows are not part of the scan; keep them so a manual split
	// survives the next complete rescan.
	rows, err := tx.Query(`SELECT key FROM items WHERE library_id = ? AND id NOT IN
		(SELECT item_id FROM path_overrides WHERE library_id = ?)`, libraryID, libraryID)
	if err != nil {
		return err
	}
	var stale []string
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			rows.Close()
			return err
		}
		if _, ok := keep[key]; !ok {
			stale = append(stale, key)
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	if len(stale) > 0 {
		del, err := tx.Prepare(`DELETE FROM items WHERE library_id = ? AND key = ?`)
		if err != nil {
			return err
		}
		for _, key := range stale {
			if _, err := del.Exec(libraryID, key); err != nil {
				del.Close()
				return err
			}
		}
		if err := del.Close(); err != nil {
			return err
		}
		// adult_meta has no ON DELETE CASCADE; drop rows whose item is gone.
		if _, err := tx.Exec(`DELETE FROM adult_meta WHERE item_id NOT IN (SELECT id FROM items)`); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ItemsByLibrary loads every row of one library keyed by item key. The engine
// uses it before a rescan to carry match state and metadata over to the fresh
// scan, so a manual match is not wiped and a failed TMDB lookup keeps the data
// it already had.
func (s *Store) ItemsByLibrary(libraryID int64) (map[string]*Item, error) {
	rows, err := s.db.Query(itemColumns+` WHERE library_id = ?`, libraryID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]*Item{}
	for rows.Next() {
		it, err := scanItem(rows)
		if err != nil {
			return nil, err
		}
		item := it
		out[item.Key] = &item
	}
	return out, rows.Err()
}

// MigrateRenamedItems moves user data (play history, the favorite flag and the
// private/adult marks) from rows whose key changed to their new rows. A parse
// fix, a rename or the TMDB dedupe all change keys; without this, the next
// publish deleted the old row and the cascade wiped the viewing progress.
func (s *Store) MigrateRenamedItems(libraryID int64, renames map[string]string) error {
	if len(renames) == 0 {
		return nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	idOf := func(key string) (int64, error) {
		var id int64
		err := tx.QueryRow(`SELECT id FROM items WHERE library_id = ? AND key = ?`, libraryID, key).Scan(&id)
		if err == sql.ErrNoRows {
			return 0, nil
		}
		return id, err
	}
	for oldKey, newKey := range renames {
		if oldKey == newKey {
			continue
		}
		oldID, err := idOf(oldKey)
		if err != nil {
			return err
		}
		newID, err := idOf(newKey)
		if err != nil {
			return err
		}
		if oldID == 0 || newID == 0 {
			continue
		}
		if _, err := tx.Exec(`INSERT INTO play_history (item_id, position, duration, watched, watched_at, updated_at)
			SELECT ?, position, duration, watched, watched_at, updated_at FROM play_history WHERE item_id = ?
			ON CONFLICT(item_id) DO UPDATE SET position = excluded.position,
				duration = excluded.duration, watched = excluded.watched,
				watched_at = excluded.watched_at, updated_at = excluded.updated_at`, newID, oldID); err != nil {
			return err
		}
		if _, err := tx.Exec(`DELETE FROM play_history WHERE item_id = ?`, oldID); err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE items SET favorite = COALESCE((SELECT favorite FROM items WHERE id = ?), 0)
			WHERE id = ? AND favorite = 0`, oldID, newID); err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE items SET is_private = 1 WHERE id = ? AND is_private = 0
			AND COALESCE((SELECT is_private FROM items WHERE id = ?), 0) != 0`, newID, oldID); err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE items SET is_adult = 1 WHERE id = ? AND is_adult = 0
			AND COALESCE((SELECT is_adult FROM items WHERE id = ?), 0) != 0`, newID, oldID); err != nil {
			return err
		}
		// The adult metadata follows the row across a key rename; the old row
		// is deleted by the publish step, which would otherwise drop the
		// adult_meta row (the table has no ON DELETE CASCADE).
		if _, err := tx.Exec(`INSERT OR IGNORE INTO adult_meta (item_id, provider, payload, updated_at)
			SELECT ?, provider, payload, updated_at FROM adult_meta WHERE item_id = ?`, newID, oldID); err != nil {
			return err
		}
		if _, err := tx.Exec(`DELETE FROM adult_meta WHERE item_id = ?`, oldID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// UpsertItems publishes a batch of scanned items without removing rows outside
// the batch. The engine uses it to make matches visible while a scan runs.
func (s *Store) UpsertItems(libraryID int64, items []*Item) error {
	if len(items) == 0 {
		return nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	stmt, err := tx.Prepare(itemInsertSQL)
	if err != nil {
		return err
	}
	defer stmt.Close()
	now := time.Now().Unix()
	for _, it := range items {
		if err := execItem(stmt, libraryID, it, now); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ListItems returns a page of items and the total count matching q.
// personNeedle renders the JSON fragment a stored cast entry carries, so the
// LIKE matches the whole name field (quotes and escapes included) and "Tom"
// does not also hit "Tommy".
func personNeedle(name string) string {
	b, err := json.Marshal(map[string]string{"name": name})
	if err != nil || len(b) < 2 {
		return `"name":` + name
	}
	return string(b[1 : len(b)-1]) // `"name":"Tom Hanks"`
}

// applyVisibility appends the private/adult visibility conditions to where.
// The zero Visibility hides both flags. prefix is the SQL column qualifier
// ("items." for unaliased items queries, "e." for aliased ones, "" otherwise).
func applyVisibility(where []string, vis []Visibility, prefix string) []string {
	var v Visibility
	if len(vis) > 0 {
		v = vis[0]
	}
	if !v.IncludePrivate {
		where = append(where, prefix+"is_private = 0")
	}
	if !v.IncludeAdult {
		where = append(where, prefix+"is_adult = 0")
	}
	return where
}

// queryWhere builds the WHERE clause shared by listings, counts and the
// random picker.
func queryWhere(q Query) (string, []any) {
	where := []string{"1=1"}
	args := []any{}
	where = applyVisibility(where, []Visibility{q.Visibility}, "items.")
	if q.LibraryID > 0 {
		where = append(where, "library_id = ?")
		args = append(args, q.LibraryID)
	}
	if q.LibraryIDs != nil {
		if len(q.LibraryIDs) == 0 {
			where = append(where, "1=0")
		} else {
			marks := strings.TrimSuffix(strings.Repeat("?,", len(q.LibraryIDs)), ",")
			where = append(where, "library_id IN ("+marks+")")
			for _, id := range q.LibraryIDs {
				args = append(args, id)
			}
		}
	}
	if q.Kind == KindAny {
		where = append(where, "kind IN ('movie','series')")
	} else if q.Kind != "" {
		where = append(where, "kind = ?")
		args = append(args, string(q.Kind))
	}
	if q.SeriesKey != "" {
		where = append(where, "series_key = ?")
		args = append(args, q.SeriesKey)
	}
	if q.CollectionID > 0 {
		where = append(where, "collection_id = ?")
		args = append(args, q.CollectionID)
	}
	if q.Search != "" {
		where = append(where, "(title LIKE ? OR overview LIKE ?)")
		like := "%" + q.Search + "%"
		args = append(args, like, like)
	}
	if q.Person != "" {
		where = append(where, "people LIKE ?")
		args = append(args, "%"+personNeedle(q.Person)+"%")
	}
	if q.Genre != "" {
		where = append(where, "genres LIKE ?")
		args = append(args, "%"+`"`+q.Genre+`"`+"%")
	}
	if q.State != "" {
		where = append(where, "match_state = ?")
		args = append(args, string(q.State))
	}
	if q.Favorite {
		where = append(where, "favorite = 1")
	}
	if q.YearFrom > 0 {
		where = append(where, "year >= ?")
		args = append(args, q.YearFrom)
	}
	if q.YearTo > 0 {
		where = append(where, "year <= ?")
		args = append(args, q.YearTo)
	}
	if q.RatingMin > 0 {
		where = append(where, "rating >= ?")
		args = append(args, q.RatingMin)
	}
	if q.RuntimeMax > 0 {
		where = append(where, "runtime <= ?")
		args = append(args, q.RuntimeMax)
	}
	if q.Certification != "" {
		where = append(where, "certification = ?")
		args = append(args, q.Certification)
	}
	// Series have no progress row of their own: their state is derived from
	// the episodes that share the series key.
	const (
		ownStarted = `EXISTS (SELECT 1 FROM play_history ph
			WHERE ph.item_id = items.id AND (ph.watched = 1 OR ph.position > 0))`
		ownProgress = `EXISTS (SELECT 1 FROM play_history ph
			WHERE ph.item_id = items.id AND ph.position > 0
			AND (ph.duration <= 0 OR ph.position < ph.duration * 0.95))`
		ownPlayed = `EXISTS (SELECT 1 FROM play_history ph
			WHERE ph.item_id = items.id AND ph.watched = 1)`
		epStarted = `EXISTS (SELECT 1 FROM items e
			JOIN play_history ph ON ph.item_id = e.id
			WHERE e.kind = 'episode' AND e.series_key = items.series_key
			AND (ph.watched = 1 OR ph.position > 0))`
		epUnfinished = `EXISTS (SELECT 1 FROM items e
			LEFT JOIN play_history ph ON ph.item_id = e.id
			WHERE e.kind = 'episode' AND e.series_key = items.series_key
			AND (ph.item_id IS NULL OR ph.watched = 0))`
		// epPartial finds an episode with unfinished progress (including rewatch
		// progress on a watched episode), independent of epUnfinished.
		epPartial = `EXISTS (SELECT 1 FROM items e
			JOIN play_history ph ON ph.item_id = e.id
			WHERE e.kind = 'episode' AND e.series_key = items.series_key
			AND ph.position > 0
			AND (ph.duration <= 0 OR ph.position < ph.duration * 0.95))`
		epExists = `EXISTS (SELECT 1 FROM items e
			WHERE e.kind = 'episode' AND e.series_key = items.series_key)`
	)
	switch q.PlayStatus {
	case "unplayed":
		where = append(where, `((items.kind <> 'series' AND NOT `+ownStarted+`)
			OR (items.kind = 'series' AND NOT `+epStarted+`))`)
	case "progress":
		where = append(where, `((items.kind <> 'series' AND `+ownProgress+`)
			OR (items.kind = 'series' AND (`+epPartial+` OR (`+epStarted+` AND `+epUnfinished+`))))`)
	case "played":
		where = append(where, `((items.kind <> 'series' AND `+ownPlayed+`)
			OR (items.kind = 'series' AND `+epExists+` AND NOT `+epUnfinished+`))`)
	}
	if len(q.Exclude) > 0 {
		placeholders := make([]string, len(q.Exclude))
		for i, id := range q.Exclude {
			placeholders[i] = "?"
			args = append(args, id)
		}
		where = append(where, "id NOT IN ("+strings.Join(placeholders, ",")+")")
	}
	return strings.Join(where, " AND "), args
}

func (s *Store) ListItems(q Query) ([]Item, int, error) {
	cond, args := queryWhere(q)
	var total int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM items WHERE `+cond, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	dir := func(def string) string {
		switch q.Dir {
		case "asc":
			return "ASC"
		case "desc":
			return "DESC"
		}
		return def
	}
	order := "title COLLATE NOCASE " + dir("ASC")
	switch q.Sort {
	case SortYear:
		order = "year " + dir("DESC") + ", title COLLATE NOCASE"
	case SortRating:
		order = "rating " + dir("DESC") + ", title COLLATE NOCASE"
	case SortUpdated:
		// created_at keeps "recently added" meaningful across rescans (an
		// upsert refreshes updated_at for every row at once).
		order = "CASE WHEN created_at > 0 THEN created_at ELSE items.updated_at END " + dir("DESC")
	case SortSeasonEp:
		order = "season " + dir("ASC") + ", episode " + dir("ASC")
	case SortRuntime:
		order = "runtime " + dir("DESC") + ", title COLLATE NOCASE"
	case SortLastPlayed:
		order = "ph.updated_at IS NULL, ph.updated_at " + dir("DESC") + ", title COLLATE NOCASE"
	}
	from := "items"
	if q.Sort == SortLastPlayed {
		from = "items LEFT JOIN play_history ph ON ph.item_id = items.id"
	}
	limit := q.Limit
	if limit <= 0 {
		limit = 60
	}
	if limit > 5000 {
		limit = 500
	}
	args = append(args, limit, max(q.Start, 0))
	rows, err := s.db.Query(`SELECT id, library_id, key, kind, title, year, end_year, status, season, episode, series_key,
		paths, tmdb_id, overview, poster, backdrop, logo, certification, collection_id, collection_name, collection_poster, collection_backdrop,
		collection_checked, rating, runtime, genres, people, match_state, match_score, items.updated_at, favorite, created_at,
		items.is_private, items.is_adult, local_poster, local_backdrop, local_logo, manual_images, series_tmdb_id
		FROM `+from+` WHERE `+cond+` ORDER BY `+order+` LIMIT ? OFFSET ?`, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []Item
	for rows.Next() {
		it, err := scanItem(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, it)
	}
	return out, total, rows.Err()
}

// RandomItem picks one item matching q at random; nil when nothing matches.
func (s *Store) RandomItem(q Query) (*Item, error) {
	cond, args := queryWhere(q)
	var id int64
	err := s.db.QueryRow(`SELECT id FROM items WHERE `+cond+` ORDER BY RANDOM() LIMIT 1`, args...).Scan(&id)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return s.GetItem(id)
}

// Certifications lists the distinct non-empty certifications in the index,
// sorted for the filter dropdown. Private and adult items are hidden unless
// vis opts them in.
func (s *Store) Certifications(libraryID int64, kind Kind, vis ...Visibility) ([]string, error) {
	where := applyVisibility([]string{"certification != ''"}, vis, "")
	q := `SELECT DISTINCT certification FROM items WHERE ` + strings.Join(where, " AND ")
	args := []any{}
	if libraryID > 0 {
		q += ` AND library_id = ?`
		args = append(args, libraryID)
	}
	if kind != "" {
		q += ` AND kind = ?`
		args = append(args, string(kind))
	}
	q += ` ORDER BY certification COLLATE NOCASE`
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]string, 0)
	for rows.Next() {
		var cert string
		if err := rows.Scan(&cert); err != nil {
			return nil, err
		}
		out = append(out, cert)
	}
	return out, rows.Err()
}

// GetItem loads one item by id.
func (s *Store) GetItem(id int64) (*Item, error) {
	row := s.q().QueryRow(itemColumns+` WHERE id = ?`, id)
	it, err := scanItem(row)
	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("%w: %d", ErrItemNotFound, id)
	}
	if err != nil {
		return nil, err
	}
	return &it, nil
}

// ItemIDByLibraryKey resolves the row id of one item by its library and key.
// Fresh scan results have Item.ID == 0 until the next reload, so callers that
// must write side tables (adult_meta) look the id up here after publishing.
func (s *Store) ItemIDByLibraryKey(libraryID int64, key string) (int64, error) {
	var id int64
	err := s.q().QueryRow(`SELECT id FROM items WHERE library_id = ? AND key = ?`, libraryID, key).Scan(&id)
	if err == sql.ErrNoRows {
		return 0, fmt.Errorf("%w: %s", ErrItemNotFound, key)
	}
	if err != nil {
		return 0, err
	}
	return id, nil
}

// SplitItem detaches one file from a multi-version movie or episode and stores
// it as its own unmatched item. The path override keeps the scanner from
// merging it back on the next scan, so the user can identify it separately in
// the scrape page.
func (s *Store) SplitItem(itemID int64, path string) (*Item, error) {
	it, err := s.GetItem(itemID)
	if err != nil {
		return nil, err
	}
	if it.Kind != KindMovie && it.Kind != KindEpisode {
		return nil, fmt.Errorf("scrape: only movie or episode versions can be split")
	}
	index := -1
	for i, p := range it.Paths {
		if p == path {
			index = i
			break
		}
	}
	if index < 0 {
		return nil, fmt.Errorf("scrape: file is not a version of item %d", itemID)
	}
	if len(it.Paths) < 2 {
		return nil, fmt.Errorf("scrape: cannot split the only file of an item")
	}
	remaining := append([]string(nil), it.Paths[:index]...)
	remaining = append(remaining, it.Paths[index+1:]...)

	sum := sha1.Sum([]byte(path))
	key := "split:" + hex.EncodeToString(sum[:8])
	title, year := it.Title, it.Year
	if p := ParseName(filepath.Base(path)); p.Title != "" && !meaninglessTitle(p.Title) {
		title, year = p.Title, p.Year
	}
	now := time.Now().Unix()

	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.Exec(
		`UPDATE items SET paths = ?, updated_at = ? WHERE id = ?`,
		jsonString(remaining), now, itemID,
	); err != nil {
		return nil, err
	}
	res, err := tx.Exec(`INSERT INTO items
		(library_id, key, kind, title, year, season, episode, series_key, paths, match_state, updated_at, created_at, is_private, is_adult)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		it.LibraryID, key, it.Kind, title, year, it.Season, it.Episode, it.SeriesKey,
		jsonString([]string{path}), MatchUnmatched, now, now,
		boolInt(it.Private), boolInt(it.Adult),
	)
	if err != nil {
		return nil, err
	}
	newID, err := res.LastInsertId()
	if err != nil {
		return nil, err
	}
	if _, err := tx.Exec(
		`INSERT OR REPLACE INTO path_overrides (path, item_id, library_id) VALUES (?, ?, ?)`,
		path, newID, it.LibraryID,
	); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return &Item{
		ID:        newID,
		LibraryID: it.LibraryID,
		Key:       key,
		Kind:      it.Kind,
		Title:     title,
		Year:      year,
		Season:    it.Season,
		Episode:   it.Episode,
		SeriesKey: it.SeriesKey,
		Paths:     []string{path},
		State:     MatchUnmatched,
		Private:   it.Private,
		Adult:     it.Adult,
	}, nil
}

// CombineItems merges several movie or episode rows into one multi-version
// item. Every path gets a path override so a later rescan keeps the combined
// versions together instead of recreating the separate rows.
func (s *Store) CombineItems(ids []int64) (*Item, error) {
	if len(ids) < 2 {
		return nil, fmt.Errorf("scrape: pick at least two items to combine")
	}
	items := make([]*Item, 0, len(ids))
	for _, id := range ids {
		it, err := s.GetItem(id)
		if err != nil {
			return nil, err
		}
		items = append(items, it)
	}
	kind := items[0].Kind
	if kind != KindMovie && kind != KindEpisode && kind != KindSeries {
		return nil, fmt.Errorf("scrape: only movie, series or episode versions can be combined")
	}
	for _, it := range items {
		if it.Kind != kind {
			return nil, fmt.Errorf("scrape: items must share one kind")
		}
		if kind == KindEpisode &&
			(it.SeriesKey != items[0].SeriesKey || it.Season != items[0].Season || it.Episode != items[0].Episode) {
			return nil, fmt.Errorf("scrape: episodes do not describe the same episode")
		}
	}
	// Prefer a row that already carries matched metadata so combining an
	// unmatched duplicate keeps the artwork.
	target := items[0]
	for _, it := range items[1:] {
		if target.TMDBID == 0 && it.TMDBID != 0 {
			target = it
		}
	}
	paths := make([]string, 0, 4)
	seen := map[string]struct{}{}
	// Any member marked private/adult keeps the merged row marked, so the
	// combined paths cannot leak back into public listings.
	private, adult := false, false
	for _, it := range items {
		private = private || it.Private
		adult = adult || it.Adult
	}
	// A merged file may come from a different library root (the same movie
	// scanned twice). Its override must live under the library that owns the
	// path so that library's scan sees it and does not recreate the row.
	pathLibrary := map[string]int64{}
	for _, it := range items {
		for _, p := range it.Paths {
			if p == "" {
				continue
			}
			pathLibrary[p] = it.LibraryID
			if _, ok := seen[p]; ok {
				continue
			}
			seen[p] = struct{}{}
			paths = append(paths, p)
		}
	}
	now := time.Now().Unix()
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.Exec(
		`UPDATE items SET paths = ?, updated_at = ?, is_private = ?, is_adult = ? WHERE id = ?`,
		jsonString(paths), now, boolInt(target.Private || private), boolInt(target.Adult || adult), target.ID,
	); err != nil {
		return nil, err
	}
	for _, it := range items {
		if it.ID == target.ID {
			continue
		}
		if _, err := tx.Exec(`INSERT OR IGNORE INTO adult_meta (item_id, provider, payload, updated_at)
			SELECT ?, provider, payload, updated_at FROM adult_meta WHERE item_id = ?`, target.ID, it.ID); err != nil {
			return nil, err
		}
		if _, err := tx.Exec(`DELETE FROM items WHERE id = ?`, it.ID); err != nil {
			return nil, err
		}
	}
	for _, p := range paths {
		owner := pathLibrary[p]
		if owner == 0 {
			owner = target.LibraryID
		}
		if _, err := tx.Exec(
			`INSERT OR REPLACE INTO path_overrides (path, item_id, library_id) VALUES (?, ?, ?)`,
			p, target.ID, owner,
		); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	target.Paths = paths
	target.Private = target.Private || private
	target.Adult = target.Adult || adult
	return target, nil
}

type duplicateRow struct {
	id        int64
	library   int64
	key       string
	kind      Kind
	tmdb      int64
	seriesKey string
	paths     []string
	private   bool
	adult     bool
}

type duplicateEpisode struct {
	id        int64
	library   int64
	key       string
	seriesKey string
	season    int64
	episode   int64
	paths     []string
	private   bool
	adult     bool
}

// canonicalSeriesKey is the key a series row and its episodes should share:
// the canonical "s:..." series_key when present, otherwise the row key.
func canonicalSeriesKey(r duplicateRow) string {
	if strings.HasPrefix(r.seriesKey, "s:") {
		return r.seriesKey
	}
	if r.key != "" {
		return r.key
	}
	return r.seriesKey
}

// MergeDuplicates joins rows the per-root scanner split across libraries: the
// same film under differently parsed keys (shared TMDB id), the same movie or
// episode on two disks (shared key), and a show whose seasons live in two
// roots. Series copies keep their episode rows; those are re-keyed onto the
// surviving series so the detail page lists every season, and path overrides
// keep later rescans from recreating the copies. It returns how many groups
// were merged.
func (s *Store) MergeDuplicates() (int, error) {
	repaired, err := s.repairMergedSeries()
	if err != nil {
		return repaired, err
	}
	merged := repaired
	rows, err := s.loadDuplicateRows()
	if err != nil {
		return merged, err
	}
	// 1. Same TMDB entry: keys differ when one root's folder parses a Chinese
	// title and the other an English one.
	for _, group := range groupsByTMDB(rows) {
		if len(group) < 2 {
			continue
		}
		if err := s.mergeDuplicateGroup(group); err != nil {
			return merged, err
		}
		merged++
	}
	// 2. Reload (the series pass rewrote keys) and join remaining identical
	// keys: episodes and unmatched copies.
	rows, err = s.loadDuplicateRows()
	if err != nil {
		return merged, err
	}
	for _, group := range groupsByKey(rows) {
		if len(group) < 2 {
			continue
		}
		if err := s.mergeDuplicateGroup(group); err != nil {
			return merged, err
		}
		merged++
	}
	return merged, nil
}

func (s *Store) loadDuplicateRows() ([]duplicateRow, error) {
	rows, err := s.db.Query(`SELECT id, library_id, key, kind, tmdb_id, paths, is_private, is_adult, series_key FROM items ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]duplicateRow, 0)
	for rows.Next() {
		var r duplicateRow
		var kind, paths string
		var priv, adult int
		if err := rows.Scan(&r.id, &r.library, &r.key, &kind, &r.tmdb, &paths, &priv, &adult, &r.seriesKey); err != nil {
			return nil, err
		}
		r.kind = Kind(kind)
		r.private = priv != 0
		r.adult = adult != 0
		_ = json.Unmarshal([]byte(paths), &r.paths)
		out = append(out, r)
	}
	return out, rows.Err()
}

func groupsByTMDB(rows []duplicateRow) [][]duplicateRow {
	groups := map[string][]duplicateRow{}
	order := make([]string, 0)
	for _, r := range rows {
		if r.tmdb <= 0 {
			continue
		}
		key := string(r.kind) + ":" + strconv.FormatInt(r.tmdb, 10)
		if _, ok := groups[key]; !ok {
			order = append(order, key)
		}
		groups[key] = append(groups[key], r)
	}
	out := make([][]duplicateRow, 0, len(order))
	for _, key := range order {
		out = append(out, groups[key])
	}
	return out
}

func groupsByKey(rows []duplicateRow) [][]duplicateRow {
	groups := map[string][]duplicateRow{}
	order := make([]string, 0)
	for _, r := range rows {
		if _, ok := groups[r.key]; !ok {
			order = append(order, r.key)
		}
		groups[r.key] = append(groups[r.key], r)
	}
	out := make([][]duplicateRow, 0, len(order))
	for _, key := range order {
		out = append(out, groups[key])
	}
	return out
}

func (s *Store) mergeDuplicateGroup(group []duplicateRow) error {
	if group[0].kind == KindSeries {
		return s.mergeSeriesGroup(group)
	}
	ids := make([]int64, 0, len(group))
	for _, r := range group {
		ids = append(ids, r.id)
	}
	_, err := s.CombineItems(ids)
	return err
}

// mergeSeriesGroup folds duplicate series rows into one. Episodes of the
// dropped copies are re-keyed onto the surviving series (with per-library
// path overrides) so the detail page shows every season and a rescan does not
// recreate the copies.
func (s *Store) mergeSeriesGroup(group []duplicateRow) error {
	// Pick the surviving row: prefer one with TMDB metadata and a canonical
	// key (key == series_key), so its own episodes keep attaching to it.
	score := func(r duplicateRow) int {
		n := 0
		if r.tmdb != 0 {
			n += 2
		}
		if r.seriesKey != "" && r.key == r.seriesKey {
			n += 2
		}
		if strings.HasPrefix(r.seriesKey, "s:") {
			n++
		}
		return n
	}
	target := group[0]
	for _, r := range group[1:] {
		if score(r) > score(target) {
			target = r
		}
	}
	canonical := canonicalSeriesKey(target)
	target.key = canonical
	target.seriesKey = canonical
	paths := make([]string, 0)
	seen := map[string]struct{}{}
	// Marks on any folded copy stay on the surviving series.
	private, adult := false, false
	for _, r := range group {
		private = private || r.private
		adult = adult || r.adult
		for _, p := range r.paths {
			if p == "" {
				continue
			}
			if _, ok := seen[p]; ok {
				continue
			}
			seen[p] = struct{}{}
			paths = append(paths, p)
		}
	}
	target.private = target.private || private
	target.adult = target.adult || adult
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	now := time.Now().Unix()
	// If the target's library already has a row at the canonical key (for
	// example legacydata whose key drifted from series_key), fold into that row.
	var conflictID int64
	switch err := tx.QueryRow(
		`SELECT id FROM items WHERE library_id=? AND key=? AND kind='series' AND id<>?`,
		target.library, canonical, target.id,
	).Scan(&conflictID); err {
	case nil:
		var cpaths string
		var cp, ca int
		if qerr := tx.QueryRow(`SELECT paths, is_private, is_adult FROM items WHERE id=?`, conflictID).Scan(&cpaths, &cp, &ca); qerr != nil {
			return qerr
		}
		var existing []string
		_ = json.Unmarshal([]byte(cpaths), &existing)
		for _, p := range existing {
			if p == "" {
				continue
			}
			if _, ok := seen[p]; ok {
				continue
			}
			seen[p] = struct{}{}
			paths = append(paths, p)
		}
		target.id = conflictID
		target.private = target.private || cp != 0
		target.adult = target.adult || ca != 0
	case sql.ErrNoRows:
	default:
		return err
	}
	if _, err := tx.Exec(
		`UPDATE items SET key=?, series_key=?, paths=?, updated_at=?, is_private=?, is_adult=? WHERE id=?`,
		canonical, canonical, jsonString(paths), now, boolInt(target.private), boolInt(target.adult), target.id,
	); err != nil {
		return err
	}
	for _, dup := range group {
		if dup.id == target.id {
			continue
		}
		episodes, err := s.episodesBySeries(tx, dup.library, dup.key, dup.seriesKey)
		if err != nil {
			return err
		}
		for _, ep := range episodes {
			if err := s.rekeyEpisode(tx, ep, target); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(`INSERT OR IGNORE INTO adult_meta (item_id, provider, payload, updated_at)
			SELECT ?, provider, payload, updated_at FROM adult_meta WHERE item_id = ?`, target.id, dup.id); err != nil {
			return err
		}
		if _, err := tx.Exec(`DELETE FROM items WHERE id=?`, dup.id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// episodesBySeries lists episode rows whose series_key is one of keys. A
// libraryID of 0 searches every library. Series rows and episodes from other
// libraries sharing the same series_key are never returned: an older version
// did not filter them, which renamed the surviving series row itself to an
// episode-like key during a merge.
func (s *Store) episodesBySeries(tx *sql.Tx, libraryID int64, keys ...string) ([]duplicateEpisode, error) {
	uniq := make([]string, 0, len(keys))
	seen := map[string]bool{}
	for _, k := range keys {
		if k == "" || seen[k] {
			continue
		}
		seen[k] = true
		uniq = append(uniq, k)
	}
	if len(uniq) == 0 {
		return nil, nil
	}
	args := make([]any, 0, len(uniq)+1)
	placeholders := make([]string, len(uniq))
	for i, k := range uniq {
		placeholders[i] = "?"
		args = append(args, k)
	}
	q := `SELECT id, library_id, key, series_key, season, episode, paths, is_private, is_adult
		FROM items WHERE kind='episode' AND series_key IN (` + strings.Join(placeholders, ",") + `)`
	if libraryID > 0 {
		q += ` AND library_id=?`
		args = append(args, libraryID)
	}
	rows, err := tx.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []duplicateEpisode
	for rows.Next() {
		var ep duplicateEpisode
		var paths string
		var priv, adult int
		if err := rows.Scan(&ep.id, &ep.library, &ep.key, &ep.seriesKey, &ep.season, &ep.episode, &paths, &priv, &adult); err != nil {
			return nil, err
		}
		ep.private = priv != 0
		ep.adult = adult != 0
		_ = json.Unmarshal([]byte(paths), &ep.paths)
		out = append(out, ep)
	}
	return out, rows.Err()
}

func (s *Store) rekeyEpisode(tx *sql.Tx, ep duplicateEpisode, target duplicateRow) error {
	newKey := "e:" + target.key + ":" + strconv.FormatInt(ep.season, 10) + ":" +
		strconv.FormatInt(ep.episode, 10)
	itemID := ep.id
	var existingID int64
	var existingPaths string
	err := tx.QueryRow(
		`SELECT id, paths FROM items WHERE library_id=? AND key=? AND id<>?`,
		ep.library, newKey, ep.id,
	).Scan(&existingID, &existingPaths)
	switch {
	case err == sql.ErrNoRows:
		if _, err := tx.Exec(
			`UPDATE items SET key=?, series_key=?, is_private=MAX(is_private, ?), is_adult=MAX(is_adult, ?) WHERE id=?`,
			newKey, target.key, boolInt(target.private), boolInt(target.adult), ep.id,
		); err != nil {
			return err
		}
	case err != nil:
		return err
	default:
		// The surviving series already has this episode in the same library;
		// fold the copy's files and marks in and drop the extra row.
		var paths []string
		_ = json.Unmarshal([]byte(existingPaths), &paths)
		seen := map[string]struct{}{}
		for _, p := range paths {
			seen[p] = struct{}{}
		}
		for _, p := range ep.paths {
			if _, ok := seen[p]; !ok {
				paths = append(paths, p)
			}
		}
		if _, err := tx.Exec(
			`UPDATE items SET paths=?, updated_at=?, is_private=MAX(is_private, ?), is_adult=MAX(is_adult, ?) WHERE id=?`,
			jsonString(paths), time.Now().Unix(),
			boolInt(ep.private || target.private), boolInt(ep.adult || target.adult), existingID,
		); err != nil {
			return err
		}
		if _, err := tx.Exec(`DELETE FROM items WHERE id=?`, ep.id); err != nil {
			return err
		}
		itemID = existingID
	}
	for _, p := range ep.paths {
		if err := addPathOverride(tx, p, itemID, ep.library); err != nil {
			return err
		}
	}
	return nil
}

// repairMergedSeries repairs rows produced by the old mergeSeriesGroup bug:
// the duplicate query also matched the series row itself, so surviving series
// rows got keys like "e:s:show:0:0" and their episodes were re-keyed onto that
// corrupt key (or onto another library's copies). It restores the canonical
// key and re-attaches every episode to it, then drops folder overrides that
// pinned series rows.
func (s *Store) repairMergedSeries() (int, error) {
	rows, err := s.loadDuplicateRows()
	if err != nil {
		return 0, err
	}
	fixed := 0
	for _, r := range rows {
		if r.kind != KindSeries || r.seriesKey == "" || r.key == r.seriesKey {
			continue
		}
		canonical := canonicalSeriesKey(r)
		if canonical == "" || canonical == r.key {
			continue
		}
		tx, err := s.db.Begin()
		if err != nil {
			return fixed, err
		}
		var existingID int64
		conflict := false
		switch err := tx.QueryRow(
			`SELECT id FROM items WHERE library_id=? AND key=? AND kind='series' AND id<>?`,
			r.library, canonical, r.id,
		).Scan(&existingID); err {
		case nil:
			conflict = true
		case sql.ErrNoRows:
		default:
			_ = tx.Rollback()
			return fixed, err
		}
		target := duplicateRow{id: r.id, library: r.library, key: canonical, seriesKey: canonical,
			private: r.private, adult: r.adult}
		if conflict {
			var cpaths string
			var cp, ca int
			if err := tx.QueryRow(`SELECT paths, is_private, is_adult FROM items WHERE id=?`, existingID).Scan(&cpaths, &cp, &ca); err != nil {
				_ = tx.Rollback()
				return fixed, err
			}
			var existing []string
			_ = json.Unmarshal([]byte(cpaths), &existing)
			seen := map[string]struct{}{}
			paths := make([]string, 0, len(existing)+len(r.paths))
			for _, p := range append(existing, r.paths...) {
				if p == "" {
					continue
				}
				if _, ok := seen[p]; ok {
					continue
				}
				seen[p] = struct{}{}
				paths = append(paths, p)
			}
			if _, err := tx.Exec(
				`UPDATE items SET paths=?, updated_at=?, is_private=MAX(is_private, ?), is_adult=MAX(is_adult, ?) WHERE id=?`,
				jsonString(paths), time.Now().Unix(), boolInt(r.private), boolInt(r.adult), existingID,
			); err != nil {
				_ = tx.Rollback()
				return fixed, err
			}
			if _, err := tx.Exec(`DELETE FROM items WHERE id=?`, r.id); err != nil {
				_ = tx.Rollback()
				return fixed, err
			}
			target.id = existingID
			target.private = target.private || cp != 0
			target.adult = target.adult || ca != 0
		} else {
			if _, err := tx.Exec(`UPDATE items SET key=?, series_key=? WHERE id=?`, canonical, canonical, r.id); err != nil {
				_ = tx.Rollback()
				return fixed, err
			}
		}
		eps, err := s.episodesBySeries(tx, 0, r.key, canonical)
		if err != nil {
			_ = tx.Rollback()
			return fixed, err
		}
		for _, ep := range eps {
			want := "e:" + canonical + ":" + strconv.FormatInt(ep.season, 10) + ":" + strconv.FormatInt(ep.episode, 10)
			if ep.key == want && ep.seriesKey == canonical {
				continue
			}
			if err := s.rekeyEpisode(tx, ep, target); err != nil {
				_ = tx.Rollback()
				return fixed, err
			}
		}
		if err := tx.Commit(); err != nil {
			return fixed, err
		}
		fixed++
	}
	// Path overrides are for files (multi-version/split); a series folder
	// override came from the old bug that re-keyed the series row itself.
	if _, err := s.db.Exec(`DELETE FROM path_overrides WHERE item_id IN (SELECT id FROM items WHERE kind='series') OR item_id NOT IN (SELECT id FROM items)`); err != nil {
		return fixed, err
	}
	return fixed, nil
}

func addPathOverride(tx *sql.Tx, path string, itemID, libraryID int64) error {
	_, err := tx.Exec(
		`INSERT OR REPLACE INTO path_overrides (path, item_id, library_id) VALUES (?, ?, ?)`,
		path, itemID, libraryID,
	)
	return err
}

// OverriddenPaths returns the files that were manually split into their own
// items. A scan removes them from its result so the versions are not merged
// back; the split rows are kept by ReplaceItems.
func (s *Store) OverriddenPaths(libraryID int64) (map[string]struct{}, error) {
	rows, err := s.db.Query(`SELECT path FROM path_overrides WHERE library_id = ?`, libraryID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]struct{}{}
	for rows.Next() {
		var path string
		if err := rows.Scan(&path); err != nil {
			return nil, err
		}
		out[path] = struct{}{}
	}
	return out, rows.Err()
}

const itemColumns = `SELECT id, library_id, key, kind, title, year, end_year, status, season, episode, series_key,
	paths, tmdb_id, overview, poster, backdrop, logo, certification, collection_id, collection_name, collection_poster, collection_backdrop,
	collection_checked, rating, runtime, genres, people, match_state, match_score, updated_at, favorite, created_at,
	is_private, is_adult, local_poster, local_backdrop, local_logo, manual_images, series_tmdb_id FROM items`

type rowScanner interface{ Scan(...any) error }

func scanItem(r rowScanner, extra ...any) (Item, error) {
	var it Item
	var kind, state, paths, genres, people string
	var updated, created int64
	var collectionChecked, favorite, private, adult int
	err := r.Scan(append([]any{&it.ID, &it.LibraryID, &it.Key, &kind, &it.Title, &it.Year, &it.EndYear, &it.Status, &it.Season, &it.Episode,
		&it.SeriesKey, &paths, &it.TMDBID, &it.Overview, &it.Poster, &it.Backdrop, &it.Logo, &it.Certification,
		&it.CollectionID, &it.CollectionName, &it.CollectionPoster, &it.CollectionBackdrop, &collectionChecked,
		&it.Rating, &it.Runtime, &genres, &people, &state, &it.Score, &updated, &favorite, &created,
		&private, &adult, &it.LocalPoster, &it.LocalBackdrop, &it.LocalLogo, &it.ManualImages, &it.SeriesTMDBID}, extra...)...)
	if err != nil {
		return it, err
	}
	it.Kind = Kind(kind)
	it.State = MatchState(state)
	it.CollectionChecked = collectionChecked != 0
	it.Favorite = favorite != 0
	it.Private = private != 0
	it.Adult = adult != 0
	_ = json.Unmarshal([]byte(paths), &it.Paths)
	_ = json.Unmarshal([]byte(genres), &it.Genres)
	_ = json.Unmarshal([]byte(people), &it.People)
	it.UpdatedAt = time.Unix(updated, 0)
	if created > 0 {
		it.CreatedAt = time.Unix(created, 0)
	}
	return it, nil
}

// ItemByKey returns one item by its kind and library key (used to resolve an
// episode's parent series for the detail page).
func (s *Store) ItemByKey(kind Kind, key string) (*Item, error) {
	row := s.q().QueryRow(itemColumns+` WHERE kind = ? AND key = ? LIMIT 1`, string(kind), key)
	it, err := scanItem(row)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &it, nil
}

// Counts returns item counts by kind for a library (0 = all libraries).
// Private and adult items are hidden unless vis opts them in.
func (s *Store) Counts(libraryID int64, vis ...Visibility) (map[Kind]int, error) {
	where := applyVisibility([]string{"1=1"}, vis, "")
	args := []any{}
	if libraryID > 0 {
		where = append(where, "library_id = ?")
		args = append(args, libraryID)
	}
	q := `SELECT kind, COUNT(*) FROM items WHERE ` + strings.Join(where, " AND ") + ` GROUP BY kind`
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[Kind]int{}
	for rows.Next() {
		var k string
		var n int
		if err := rows.Scan(&k, &n); err != nil {
			return nil, err
		}
		out[Kind(k)] = n
	}
	return out, rows.Err()
}

// ---- runs ---------------------------------------------------------------------

// StartRun records the beginning of a scan/match pass.
func (s *Store) StartRun(libraryID int64) (*Run, error) {
	now := time.Now()
	res, err := s.db.Exec(`INSERT INTO scrape_runs (library_id, started_at, status) VALUES (?, ?, 'running')`, libraryID, now.Unix())
	if err != nil {
		return nil, err
	}
	id, _ := res.LastInsertId()
	return &Run{ID: id, LibraryID: libraryID, StartedAt: now, Status: "running"}, nil
}

// FinishRun closes a run with its outcome.
func (s *Store) FinishRun(r *Run) error {
	now := time.Now()
	_, err := s.db.Exec(`UPDATE scrape_runs SET finished_at = ?, status = ?, total = ?, matched = ?, failed = ?, message = ? WHERE id = ?`,
		now.Unix(), r.Status, r.Total, r.Matched, r.Failed, r.Message, r.ID)
	r.FinishedAt = now
	return err
}

// NormalizeGenres canonicalizes stored genre names in place (e.g. converting
// English NFO genres to the configured metadata language and merging "Action"
// with "动作"). It does not touch updated_at, so recently-added ordering is
// preserved. It returns the number of rows changed.
func (s *Store) NormalizeGenres(lang string) (int, error) {
	rows, err := s.db.Query(`SELECT id, genres FROM items WHERE genres NOT IN ('[]', '', 'null')`)
	if err != nil {
		return 0, err
	}
	type change struct {
		id  int64
		raw string
	}
	var changes []change
	for rows.Next() {
		var id int64
		var raw string
		if err := rows.Scan(&id, &raw); err != nil {
			rows.Close()
			return 0, err
		}
		var genres []string
		if err := json.Unmarshal([]byte(raw), &genres); err != nil {
			continue
		}
		norm := NormalizeGenreNames(genres, lang)
		if len(norm) == 0 {
			continue
		}
		next := jsonString(norm)
		if next != raw {
			changes = append(changes, change{id: id, raw: next})
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return 0, err
	}
	rows.Close()
	if len(changes) == 0 {
		return 0, nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	for _, c := range changes {
		if _, err := tx.Exec(`UPDATE items SET genres=? WHERE id=?`, c.raw, c.id); err != nil {
			_ = tx.Rollback()
			return 0, err
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return len(changes), nil
}

// ---- genres & playback progress ------------------------------------------------

// Genres lists genres present in the library, most common first.
// GenreCount is one genre and how many titles carry it. The count is the same
// total the home shelves report, so the settings page and the home page never
// disagree about a genre.
type GenreCount struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// GenreCounts lists the genres with their title counts, most common first.
// Private and adult items are hidden unless vis opts them in.
func (s *Store) GenreCounts(libraryID int64, vis ...Visibility) ([]GenreCount, error) {
	where := applyVisibility([]string{"kind IN ('movie','series')", "genres != '[]'"}, vis, "")
	q := `SELECT genres FROM items WHERE ` + strings.Join(where, " AND ")
	args := []any{}
	if libraryID > 0 {
		q += ` AND library_id = ?`
		args = append(args, libraryID)
	}
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	counts := map[string]int{}
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		var list []string
		if json.Unmarshal([]byte(raw), &list) != nil {
			continue
		}
		for _, g := range list {
			if g != "" {
				counts[g]++
			}
		}
	}
	out := make([]GenreCount, 0, len(counts))
	for g, n := range counts {
		out = append(out, GenreCount{Name: g, Count: n})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Name < out[j].Name
	})
	return out, rows.Err()
}

// Genres lists just the genre names, most common first. Private and adult
// items are hidden unless vis opts them in.
func (s *Store) Genres(libraryID int64, vis ...Visibility) ([]string, error) {
	counts, err := s.GenreCounts(libraryID, vis...)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(counts))
	for _, c := range counts {
		out = append(out, c.Name)
	}
	return out, nil
}

// IndexSignature returns a cheap change marker for the whole index: the row
// count and the newest update time. The UI uses it to refresh cached homepage
// data when a scan or a manual match changed the library.
func (s *Store) IndexSignature() (count int, updated int64, err error) {
	err = s.db.QueryRow(`SELECT COUNT(*), COALESCE(MAX(updated_at), 0) FROM items`).Scan(&count, &updated)
	return count, updated, err
}

// RandomFeatured returns up to limit random movies and series that have both
// a backdrop and an overview, so the home billboard can change between runs
// instead of always showing the same highest-rated titles. Private and adult
// items are never featured.
func (s *Store) RandomFeatured(limit int) ([]Item, error) {
	if limit <= 0 {
		limit = 10
	}
	rows, err := s.db.Query(itemColumns+` WHERE kind IN ('movie','series')
		AND backdrop != '' AND overview != ''
		AND is_private = 0 AND is_adult = 0
		ORDER BY RANDOM() LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Item
	for rows.Next() {
		it, err := scanItem(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// SetProgress records local playback progress for an episode or movie. Reaching
// 95% marks the item watched and clears the in-progress position while keeping
// its duration; progress below that leaves the watched flag untouched so a
// rewatch of an already watched item still reports progress. Once a row is
// already watched, repeated >=95% saves leave watched_at/updated_at untouched
// so polling ticks stay idempotent.
func (s *Store) SetProgress(itemID int64, position, duration float64) error {
	now := time.Now().Unix()
	if duration > 0 && position >= duration*0.95 {
		_, err := s.db.Exec(`INSERT INTO play_history (item_id, position, duration, watched, watched_at, updated_at)
			VALUES (?, 0, ?, 1, ?, ?)
			ON CONFLICT(item_id) DO UPDATE SET position = 0,
				duration = excluded.duration, watched = 1,
				watched_at = CASE WHEN play_history.watched = 1 AND play_history.watched_at > 0
					THEN play_history.watched_at ELSE excluded.watched_at END,
				updated_at = CASE WHEN play_history.watched = 1 AND play_history.watched_at > 0
					THEN play_history.updated_at ELSE excluded.updated_at END`,
			itemID, duration, now, now)
		return err
	}
	_, err := s.db.Exec(`INSERT INTO play_history (item_id, position, duration, updated_at)
		VALUES (?, ?, ?, ?)
		ON CONFLICT(item_id) DO UPDATE SET position = excluded.position,
			duration = excluded.duration, updated_at = excluded.updated_at`,
		itemID, position, duration, now)
	return err
}

// SetSyncedProgress writes playback progress received from Trakt without
// changing the watched flag or applying the local 95% auto-watched rule. A
// missing row is inserted as unwatched.
func (s *Store) SetSyncedProgress(itemID int64, position, duration float64) error {
	now := time.Now().Unix()
	_, err := s.db.Exec(`INSERT INTO play_history (item_id, position, duration, watched, watched_at, updated_at)
		VALUES (?, ?, ?, 0, 0, ?)
		ON CONFLICT(item_id) DO UPDATE SET position = excluded.position,
			duration = excluded.duration, updated_at = excluded.updated_at`,
		itemID, position, duration, now)
	return err
}

// Continue lists episodes with unfinished local playback, newest first.
// Private and adult items are hidden unless vis opts them in.
func (s *Store) Continue(libraryID int64, limit int, vis ...Visibility) ([]ContinueItem, error) {
	items, _, err := s.ContinuePage(libraryID, 0, limit, vis...)
	return items, err
}

// ContinuePage is Continue with paging: it returns one page plus the total
// number of unfinished episodes so the "继续观看 · 全部" page can paginate.
func (s *Store) ContinuePage(libraryID int64, start, limit int, vis ...Visibility) ([]ContinueItem, int, error) {
	if limit <= 0 {
		limit = 12
	}
	where := `WHERE h.position > 0 AND (h.duration <= 0 OR h.position < h.duration * 0.95)`
	for _, cond := range applyVisibility(nil, vis, "e.") {
		where += ` AND ` + cond
	}
	args := []any{}
	if libraryID > 0 {
		where += ` AND e.library_id = ?`
		args = append(args, libraryID)
	}

	var total int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM play_history h JOIN items e ON e.id = h.item_id `+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	parentVisibility := ""
	for _, cond := range applyVisibility(nil, vis, "s.") {
		parentVisibility += " AND " + cond
	}
	q := `SELECT e.id, e.library_id, e.key, e.kind, e.title, e.year, e.end_year, e.status, e.season, e.episode, e.series_key,
		e.paths, e.tmdb_id, e.overview, e.poster, e.backdrop, e.logo, e.collection_id, e.collection_name,
		e.collection_poster, e.collection_backdrop, e.collection_checked, e.rating, e.runtime, e.genres,
		e.match_state, e.match_score, e.updated_at, e.favorite,
		h.position, h.duration,
		COALESCE(s.id, 0), COALESCE(s.title, ''), COALESCE(s.poster, ''), COALESCE(s.backdrop, ''),
		e.local_poster, e.local_backdrop, e.local_logo, e.manual_images,
		COALESCE(s.local_poster, ''), COALESCE(s.local_backdrop, ''), COALESCE(s.manual_images, 0), COALESCE(s.updated_at, 0)
		FROM play_history h
		JOIN items e ON e.id = h.item_id
		LEFT JOIN items s ON s.kind = 'series' AND s.key = e.series_key AND s.library_id = e.library_id` +
		parentVisibility + ` ` + where + ` ORDER BY h.updated_at DESC LIMIT ? OFFSET ?`
	args = append(args, limit, max(start, 0))

	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []ContinueItem
	for rows.Next() {
		var c ContinueItem
		var kind, state, paths, genres string
		var updated, seriesUpdated int64
		var collectionChecked, favorite int
		err := rows.Scan(&c.ID, &c.LibraryID, &c.Key, &kind, &c.Title, &c.Year, &c.EndYear, &c.Status, &c.Season, &c.Episode,
			&c.SeriesKey, &paths, &c.TMDBID, &c.Overview, &c.Poster, &c.Backdrop, &c.Logo,
			&c.CollectionID, &c.CollectionName, &c.CollectionPoster, &c.CollectionBackdrop, &collectionChecked,
			&c.Rating, &c.Runtime, &genres, &state, &c.Score, &updated, &favorite,
			&c.Position, &c.Duration,
			&c.SeriesID, &c.SeriesTitle, &c.SeriesPoster, &c.SeriesBackdrop,
			&c.LocalPoster, &c.LocalBackdrop, &c.LocalLogo, &c.ManualImages,
			&c.SeriesLocalPoster, &c.SeriesLocalBackdrop, &c.SeriesManualImages, &seriesUpdated)
		if err != nil {
			return nil, 0, err
		}
		c.Kind = Kind(kind)
		c.State = MatchState(state)
		c.CollectionChecked = collectionChecked != 0
		c.Favorite = favorite != 0
		_ = json.Unmarshal([]byte(paths), &c.Paths)
		_ = json.Unmarshal([]byte(genres), &c.Genres)
		c.UpdatedAt = time.Unix(updated, 0)
		c.SeriesUpdatedAt = time.Unix(seriesUpdated, 0)
		out = append(out, c)
	}
	return out, total, rows.Err()
}

// ResumeEpisode returns the most recently watched unfinished episode of a
// series together with its saved position, so "continue" on a series lands on
// the episode the viewer actually stopped in.
func (s *Store) ResumeEpisode(libraryID int64, seriesKey string) (Item, float64, float64, bool, error) {
	if seriesKey == "" {
		return Item{}, 0, 0, false, nil
	}
	// Prefer an episode in the same library, but do not require it: a series
	// re-added under a new library id (or imported from another root) still
	// needs to resume on the episode the viewer actually stopped in.
	row := s.db.QueryRow(itemColumns+` WHERE kind = 'episode' AND series_key = ?
		AND id IN (SELECT item_id FROM play_history
			WHERE position > 0 AND (duration <= 0 OR position < duration * 0.95))
		ORDER BY (library_id = ?) DESC,
			(SELECT updated_at FROM play_history WHERE item_id = items.id) DESC
		LIMIT 1`, seriesKey, libraryID)
	it, err := scanItem(row)
	if err == sql.ErrNoRows {
		return Item{}, 0, 0, false, nil
	}
	if err != nil {
		return Item{}, 0, 0, false, err
	}
	pos, dur, ok := s.Progress(it.ID)
	if !ok {
		return Item{}, 0, 0, false, nil
	}
	return it, pos, dur, true, nil
}

// Progress returns the saved local playback position for an item.
func (s *Store) Progress(itemID int64) (position, duration float64, ok bool) {
	err := s.q().QueryRow(`SELECT position, duration FROM play_history WHERE item_id = ?`, itemID).
		Scan(&position, &duration)
	return position, duration, err == nil
}

// ProgressBatch returns the saved progress of several items in one query, for
// list pages that need to draw play state on every card.
func (s *Store) ProgressBatch(itemIDs []int64) (map[int64]WatchInfo, error) {
	out := map[int64]WatchInfo{}
	if len(itemIDs) == 0 {
		return out, nil
	}
	q := `SELECT item_id, position, duration, watched, watched_at FROM play_history WHERE item_id IN (` +
		strings.Repeat("?,", len(itemIDs)-1) + `?)`
	args := make([]any, len(itemIDs))
	for i, id := range itemIDs {
		args[i] = id
	}
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var watched int
		var w WatchInfo
		if err := rows.Scan(&id, &w.Position, &w.Duration, &watched, &w.WatchedAt); err != nil {
			return nil, err
		}
		w.Watched = watched != 0
		out[id] = w
	}
	return out, rows.Err()
}

// SeriesPlayed reports which series have at least one episode and every
// episode finished.
func (s *Store) SeriesPlayed(libraryID int64, seriesKeys []string) (map[string]bool, error) {
	out := map[string]bool{}
	if len(seriesKeys) == 0 {
		return out, nil
	}
	q := `SELECT e.series_key, COUNT(*),
		SUM(CASE WHEN h.watched = 1 THEN 1 ELSE 0 END)
		FROM items e LEFT JOIN play_history h ON h.item_id = e.id
		WHERE e.kind = 'episode' AND e.library_id = ? AND e.series_key IN (` +
		strings.Repeat("?,", len(seriesKeys)-1) + `?)
		GROUP BY e.series_key`
	args := make([]any, 0, len(seriesKeys)+1)
	args = append(args, libraryID)
	for _, k := range seriesKeys {
		args = append(args, k)
	}
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var key string
		var total, done int
		if err := rows.Scan(&key, &total, &done); err != nil {
			return nil, err
		}
		out[key] = total > 0 && done == total
	}
	return out, rows.Err()
}

// SetItemWatched marks a movie or episode as watched (clearing any in-progress
// position) or clears both its watched flag and its progress.
func (s *Store) SetItemWatched(itemID int64, watched bool) error {
	if !watched {
		if _, err := s.q().Exec(`DELETE FROM play_history WHERE item_id = ?`, itemID); err != nil {
			return err
		}
		return s.clearLocalOnlyWatched(itemID)
	}
	now := time.Now().Unix()
	dur := 0.0
	if _, d, ok := s.Progress(itemID); ok && d > 0 {
		dur = d
	}
	if dur <= 0 {
		var runtime int
		_ = s.q().QueryRow(`SELECT runtime FROM items WHERE id = ?`, itemID).Scan(&runtime)
		dur = float64(runtime) * 60
	}
	if dur <= 0 {
		dur = 1
	}
	_, err := s.q().Exec(`INSERT INTO play_history (item_id, position, duration, watched, watched_at, updated_at)
		VALUES (?, 0, ?, 1, ?, ?)
		ON CONFLICT(item_id) DO UPDATE SET position = 0,
			duration = excluded.duration, watched = 1,
			watched_at = excluded.watched_at, updated_at = excluded.updated_at`,
		itemID, dur, now, now)
	return err
}

// SetSeriesWatched marks every episode of a series watched (clearing any
// in-progress position) or clears both watched and progress on every episode.
func (s *Store) SetSeriesWatched(libraryID int64, seriesKey string, watched bool) error {
	if !watched {
		if _, err := s.db.Exec(`DELETE FROM play_history WHERE item_id IN
			(SELECT id FROM items WHERE kind = 'episode' AND library_id = ? AND series_key = ?)`,
			libraryID, seriesKey); err != nil {
			return err
		}
		return s.clearSeriesLocalOnly(libraryID, seriesKey)
	}
	now := time.Now().Unix()
	_, err := s.db.Exec(`INSERT INTO play_history (item_id, position, duration, watched, watched_at, updated_at)
		SELECT id, 0,
			CASE WHEN runtime > 0 THEN runtime * 60.0 ELSE 1 END, 1, ?, ?
		FROM items WHERE kind = 'episode' AND library_id = ? AND series_key = ?
		ON CONFLICT(item_id) DO UPDATE SET position = 0,
			duration = CASE WHEN duration > 0 THEN duration ELSE excluded.duration END,
			watched = 1, watched_at = excluded.watched_at, updated_at = excluded.updated_at`,
		now, now, libraryID, seriesKey)
	return err
}

// ItemsMissingLogo lists matched movies/series that still need a title logo.
func (s *Store) ItemsMissingLogo(limit int) ([]Item, error) {
	if limit <= 0 {
		limit = 200
	}
	rows, err := s.db.Query(itemColumns+` WHERE logo = '' AND tmdb_id > 0
		AND kind IN ('movie','series') ORDER BY updated_at DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Item
	for rows.Next() {
		it, err := scanItem(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// ItemsMissingArtwork lists matched movies/series whose poster, backdrop or
// logo has not been stored yet (for example NFO-reused items, whose scan skips
// the TMDB detail request).
func (s *Store) ItemsMissingArtwork(limit int) ([]Item, error) {
	if limit <= 0 {
		limit = 200
	}
	rows, err := s.db.Query(itemColumns+` WHERE tmdb_id > 0
		AND kind IN ('movie','series')
		AND (poster = '' OR backdrop = '' OR logo = '')
		ORDER BY updated_at DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Item
	for rows.Next() {
		it, err := scanItem(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// SetItemArtwork fills only the empty artwork paths of one item, preserving
// any existing (possibly user-chosen) poster/backdrop/logo.
func (s *Store) SetItemArtwork(id int64, poster, backdrop, logo string) error {
	_, err := s.db.Exec(`UPDATE items SET
		poster = CASE WHEN poster = '' THEN ? ELSE poster END,
		backdrop = CASE WHEN backdrop = '' THEN ? ELSE backdrop END,
		logo = CASE WHEN logo = '' THEN ? ELSE logo END,
		updated_at = ? WHERE id = ?`,
		poster, backdrop, logo, time.Now().Unix(), id)
	return err
}

// SetItemLogo updates only the title logo path of one item.
func (s *Store) SetItemLogo(id int64, logo string) error {
	_, err := s.db.Exec(`UPDATE items SET logo=?, updated_at=? WHERE id=?`, logo, time.Now().Unix(), id)
	return err
}

// ItemsMissingYears lists matched movies/series whose year range is incomplete.
func (s *Store) ItemsMissingYears(limit int) ([]Item, error) {
	if limit <= 0 {
		limit = 200
	}
	rows, err := s.db.Query(itemColumns+` WHERE tmdb_id > 0
		AND kind IN ('movie','series')
		AND (year = 0 OR (kind = 'series' AND (end_year = 0 OR status = '')))
		ORDER BY updated_at DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Item
	for rows.Next() {
		it, err := scanItem(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// SetItemYears updates the first/end years and TV status of one item.
func (s *Store) SetItemYears(id int64, year, endYear int, status string) error {
	_, err := s.db.Exec(`UPDATE items SET year=?, end_year=?, status=?, updated_at=? WHERE id=?`,
		year, endYear, status, time.Now().Unix(), id)
	return err
}

// ItemsMissingPeople lists matched movies/series that have no cast yet.
func (s *Store) ItemsMissingPeople(limit int) ([]Item, error) {
	if limit <= 0 {
		limit = 200
	}
	rows, err := s.db.Query(itemColumns+` WHERE tmdb_id > 0 AND (people = '[]' OR people = 'null' OR people = '')
		AND kind IN ('movie','series') ORDER BY updated_at DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Item
	for rows.Next() {
		it, err := scanItem(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// SetItemPeople stores the cast/crew list of one item.
func (s *Store) SetItemPeople(id int64, people []Person) error {
	raw := jsonString(sliceOrEmpty(people))
	_, err := s.db.Exec(`UPDATE items SET people=?, updated_at=? WHERE id=?`, raw, time.Now().Unix(), id)
	return err
}

// SetItemFavorite marks or unmarks one item as a favorite. Rescans keep the
// flag because upserts do not touch this column.
func (s *Store) SetItemFavorite(id int64, favorite bool) error {
	_, err := s.db.Exec(`UPDATE items SET favorite=? WHERE id=?`, boolInt(favorite), id)
	return err
}

// SetItemMetadata replaces the user-editable metadata of one item. The match
// state is left alone: an edited title is a user preference, and the next
// manual refresh can still overwrite it from TMDB. Existing people keep their
// profile image path when the editor sends only name/role.
func (s *Store) SetItemMetadata(id int64, meta ItemMetadata) error {
	existing, err := s.GetItem(id)
	if err != nil {
		return err
	}
	profiles := map[string]string{}
	for _, p := range existing.People {
		if p.Name != "" && p.Profile != "" {
			profiles[p.Name] = p.Profile
		}
	}
	people := make([]Person, 0, len(meta.People))
	for _, p := range meta.People {
		p.Name = strings.TrimSpace(p.Name)
		p.Role = strings.TrimSpace(p.Role)
		if p.Name == "" {
			continue
		}
		if p.Profile == "" {
			p.Profile = profiles[p.Name]
		}
		people = append(people, p)
	}
	genres := make([]string, 0, len(meta.Genres))
	seen := map[string]bool{}
	for _, g := range meta.Genres {
		g = strings.TrimSpace(g)
		if g == "" || seen[g] {
			continue
		}
		seen[g] = true
		genres = append(genres, g)
	}
	_, err = s.db.Exec(
		`UPDATE items SET title=?, year=?, end_year=?, status=?, overview=?, rating=?, runtime=?,
			certification=?, tmdb_id=?, genres=?, people=?, updated_at=? WHERE id=?`,
		meta.Title, meta.Year, meta.EndYear, meta.Status, meta.Overview, meta.Rating, meta.Runtime,
		meta.Certification, meta.TMDBID, jsonString(genres), jsonString(people), time.Now().Unix(), id,
	)
	return err
}

// SetItemCertification writes the US film/TV certification of one item.
func (s *Store) SetItemCertification(id int64, certification string) error {
	_, err := s.db.Exec(
		`UPDATE items SET certification=?, updated_at=? WHERE id=?`,
		certification, time.Now().Unix(), id,
	)
	return err
}

// ItemsMissingCertifications lists matched movies/series whose certification
// has not been fetched yet, so the backfill can fill older indexes.
func (s *Store) ItemsMissingCertifications(limit int) ([]Item, error) {
	if limit <= 0 {
		limit = 200
	}
	rows, err := s.db.Query(itemColumns+` WHERE tmdb_id > 0 AND certification = ''
		AND kind IN ('movie','series') ORDER BY updated_at DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Item
	for rows.Next() {
		it, err := scanItem(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// SetItemImages replaces the poster/backdrop TMDB paths of one item.
func (s *Store) SetItemImages(id int64, poster, backdrop string) error {
	_, err := s.db.Exec(
		`UPDATE items SET
			manual_images = (CASE WHEN ? = '' THEN 0 WHEN ? <> poster THEN 1 ELSE manual_images & 1 END)
			              | (CASE WHEN ? = '' THEN 0 WHEN ? <> backdrop THEN 2 ELSE manual_images & 2 END),
			poster=?, backdrop=?, updated_at=? WHERE id=?`,
		poster, poster, backdrop, backdrop, poster, backdrop, time.Now().Unix(), id,
	)
	return err
}

const collectionAggregate = `SELECT collection_id, MAX(collection_name), MAX(collection_poster),
	MAX(collection_backdrop), COUNT(*), COALESCE(MIN(NULLIF(year, 0)), 0), COALESCE(MAX(year), 0)
	FROM items WHERE kind = 'movie' AND collection_id > 0`

// Collections lists the TMDB movie collections present in the index, newest
// first. Artwork and name come from the movies' stored collection data.
// Private and adult movies are hidden unless vis opts them in; the member
// count only includes the visible movies.
// A franchise the library holds only one movie of is not a collection: it is
// simply that movie, so it is left out (HAVING COUNT(*) > 1).
func (s *Store) Collections(libraryID int64, vis ...Visibility) ([]Collection, error) {
	q := collectionAggregate
	for _, cond := range applyVisibility(nil, vis, "") {
		q += ` AND ` + cond
	}
	args := []any{}
	if libraryID > 0 {
		q += ` AND library_id = ?`
		args = append(args, libraryID)
	}
	q += ` GROUP BY collection_id HAVING COUNT(*) > 1 ORDER BY MAX(updated_at) DESC, MAX(collection_name) COLLATE NOCASE`
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Collection
	for rows.Next() {
		c, err := scanCollection(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// Collection loads one collection aggregate row; nil when no indexed movie
// belongs to it or when only one movie is present (a lone movie is not shown
// as a collection). Private and adult movies are hidden unless vis opts them in.
func (s *Store) Collection(id int64, vis ...Visibility) (*Collection, error) {
	q := collectionAggregate
	for _, cond := range applyVisibility(nil, vis, "") {
		q += ` AND ` + cond
	}
	q += ` AND collection_id = ? GROUP BY collection_id HAVING COUNT(*) > 1`
	row := s.db.QueryRow(q, id)
	c, err := scanCollection(row)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &c, nil
}

func scanCollection(r rowScanner) (Collection, error) {
	var c Collection
	err := r.Scan(&c.ID, &c.Name, &c.Poster, &c.Backdrop, &c.Count, &c.Year, &c.EndYear)
	return c, err
}

// ItemsMissingMetadata lists matched movies/series that lack one of the core
// metadata fields. A held library repair pass re-fetches their detail.
func (s *Store) ItemsMissingMetadata(limit int) ([]Item, error) {
	if limit <= 0 {
		limit = 500
	}
	// runtime only applies to movies: TV rows keep it at 0 by design (runtime
	// is per episode), so checking it would list every series forever.
	rows, err := s.db.Query(itemColumns+` WHERE kind IN ('movie','series') AND tmdb_id > 0 AND (
		poster = '' OR backdrop = '' OR overview = '' OR year = 0
		OR genres IN ('[]','null','') OR people IN ('[]','null','')
		OR (kind = 'movie' AND (runtime = 0 OR collection_checked = 0)))
		ORDER BY updated_at DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Item
	for rows.Next() {
		it, err := scanItem(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// ItemsFailed lists matched-name items whose TMDB search failed, so a repair
// pass can retry them with the current matching rules.
func (s *Store) ItemsFailed(limit int) ([]Item, error) {
	if limit <= 0 {
		limit = 500
	}
	rows, err := s.db.Query(itemColumns+` WHERE kind IN ('movie','series') AND match_state = 'failed'
		AND paths != '[]' ORDER BY updated_at DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Item
	for rows.Next() {
		it, err := scanItem(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// ItemsMissingCollection lists matched movies whose collection lookup has not
// run yet (indexes created before collections were stored).
func (s *Store) ItemsMissingCollection(limit int) ([]Item, error) {
	if limit <= 0 {
		limit = 200
	}
	rows, err := s.db.Query(itemColumns+` WHERE kind = 'movie' AND tmdb_id > 0 AND collection_checked = 0
		ORDER BY updated_at DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Item
	for rows.Next() {
		it, err := scanItem(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// SetItemCollection stores a movie's collection data and marks the lookup as
// done. It deliberately leaves updated_at alone so a background backfill does
// not reshuffle the "recently added" rows.
func (s *Store) SetItemCollection(id, collectionID int64, name, poster, backdrop string) error {
	_, err := s.db.Exec(`UPDATE items SET collection_id=?, collection_name=?, collection_poster=?,
		collection_backdrop=?, collection_checked=1 WHERE id=?`,
		collectionID, name, poster, backdrop, id)
	return err
}

// ClearProgress forgets local playback progress for an item without clearing a
// watched mark; rows that are neither watched nor in progress are dropped.
func (s *Store) ClearProgress(itemID int64) error {
	if _, err := s.db.Exec(`DELETE FROM play_history WHERE item_id = ? AND watched = 0`, itemID); err != nil {
		return err
	}
	_, err := s.db.Exec(`UPDATE play_history SET position = 0, duration = 0 WHERE item_id = ?`, itemID)
	return err
}

// DeleteItem removes one item from the local index (a series also removes all
// of its episodes). Files on disk are never touched. The deleted keys are
// remembered in hidden_items so a later scan does not add the same files back.
func (s *Store) DeleteItem(id int64) error {
	it, err := s.GetItem(id)
	if err != nil {
		return err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	type rowRef struct {
		id        int64
		libraryID int64
		key       string
	}
	refs := []rowRef{{it.ID, it.LibraryID, it.Key}}
	if it.Kind == KindSeries && it.SeriesKey != "" {
		rows, err := tx.Query(`SELECT id, library_id, key FROM items WHERE kind = 'episode' AND series_key = ?`, it.SeriesKey)
		if err != nil {
			return err
		}
		for rows.Next() {
			var r rowRef
			if err := rows.Scan(&r.id, &r.libraryID, &r.key); err != nil {
				rows.Close()
				return err
			}
			refs = append(refs, r)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		if err := rows.Close(); err != nil {
			return err
		}
	}
	now := time.Now().Unix()
	for _, r := range refs {
		if _, err := tx.Exec(`INSERT INTO hidden_items (library_id, key, hidden_at) VALUES (?, ?, ?)
			ON CONFLICT(library_id, key) DO UPDATE SET hidden_at = excluded.hidden_at`,
			r.libraryID, r.key, now); err != nil {
			return err
		}
		if _, err := tx.Exec(`DELETE FROM items WHERE id = ?`, r.id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// HiddenKeys lists the item keys removed from a library by DeleteItem. The
// scanner skips them so deleted entries stay out of the library until the
// library itself is removed.
func (s *Store) HiddenKeys(libraryID int64) (map[string]struct{}, error) {
	rows, err := s.db.Query(`SELECT key FROM hidden_items WHERE library_id = ?`, libraryID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]struct{}{}
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			return nil, err
		}
		out[key] = struct{}{}
	}
	return out, rows.Err()
}

// MatchUpdate writes the metadata of a manual/automatic match.
type MatchUpdate struct {
	Title              string
	Year               int
	EndYear            int
	Status             string
	Overview           string
	Poster             string
	Backdrop           string
	Logo               string
	Certification      string
	CollectionID       int64
	CollectionName     string
	CollectionPoster   string
	CollectionBackdrop string
	Rating             float64
	Runtime            int
	Genres             []string
	People             []Person
	TMDBID             int64
	State              MatchState
	Score              float64
}

// UpdateMatch replaces an item's metadata after a match.
func (s *Store) UpdateMatch(id int64, u MatchUpdate) error {
	genres := jsonString(sliceOrEmpty(u.Genres))
	people := jsonString(sliceOrEmpty(u.People))
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := time.Now().Unix()
	// Clear old provider stills atomically with a series rebind, leaving local
	// episode artwork intact. Episodes in another library may share a series
	// after a merge, but a same-library parent always takes precedence.
	if _, err := tx.Exec(`UPDATE items AS e SET poster='', backdrop='', logo='', manual_images=0,
		series_tmdb_id=?, updated_at=? WHERE e.kind='episode' AND e.series_key=(SELECT key FROM items WHERE id=?)
		AND EXISTS (SELECT 1 FROM items p WHERE p.id=? AND p.kind='series' AND p.tmdb_id<>?
		AND (e.library_id=p.library_id OR (p.tmdb_id>0 AND e.series_tmdb_id=p.tmdb_id
		AND NOT EXISTS (SELECT 1 FROM items own WHERE own.kind='series' AND own.key=e.series_key AND own.library_id=e.library_id))))`,
		u.TMDBID, now, id, id, u.TMDBID); err != nil {
		return err
	}
	_, err = tx.Exec(`UPDATE items SET title=?, year=?, end_year=?, status=?, overview=?,
		poster=CASE WHEN tmdb_id=? AND (manual_images & 1 <> 0 OR ?='') THEN poster ELSE ? END,
		backdrop=CASE WHEN tmdb_id=? AND (manual_images & 2 <> 0 OR ?='') THEN backdrop ELSE ? END,
		logo=CASE WHEN tmdb_id=? AND ?='' THEN logo ELSE ? END,
		manual_images=CASE WHEN tmdb_id=? THEN manual_images ELSE 0 END, certification=?,
		collection_id=?, collection_name=?, collection_poster=?, collection_backdrop=?, collection_checked=1,
		rating=?, runtime=?, genres=?, people=?, tmdb_id=?, match_state=?, match_score=?, updated_at=? WHERE id=?`,
		u.Title, u.Year, u.EndYear, u.Status, u.Overview,
		u.TMDBID, u.Poster, u.Poster, u.TMDBID, u.Backdrop, u.Backdrop, u.TMDBID, u.Logo, u.Logo,
		u.TMDBID, u.Certification,
		u.CollectionID, u.CollectionName, u.CollectionPoster, u.CollectionBackdrop,
		u.Rating, u.Runtime, genres, people,
		u.TMDBID, string(u.State), u.Score, now, id)
	if err != nil {
		return err
	}
	return tx.Commit()
}

// UpdateSeriesEpisodes updates every episode of a series (genres and state).
func (s *Store) UpdateSeriesEpisodes(seriesKey string, genres []string, state MatchState, score float64) error {
	g := jsonString(sliceOrEmpty(genres))
	_, err := s.db.Exec(`UPDATE items SET genres=?, match_state=?, match_score=?, updated_at=?
		WHERE kind='episode' AND series_key=?`, g, string(state), score, time.Now().Unix(), seriesKey)
	return err
}

// ---- adult metadata -----------------------------------------------------------

// SaveAdultMeta stores the adult metadata payload for one item (insert or
// replace). provider identifies the metadata source; payload is the normalised
// adult detail JSON written by the adult scraper.
func (s *Store) SaveAdultMeta(itemID int64, provider, payload string) error {
	if payload == "" {
		payload = "{}"
	}
	_, err := s.db.Exec(`INSERT INTO adult_meta (item_id, provider, payload, updated_at)
		VALUES (?, ?, ?, ?)
		ON CONFLICT(item_id) DO UPDATE SET provider=excluded.provider,
			payload=excluded.payload, updated_at=excluded.updated_at`,
		itemID, provider, payload, time.Now().Unix())
	return err
}

// AdultMeta returns the stored adult metadata for an item. A missing row is
// not an error: provider and payload are empty.
func (s *Store) AdultMeta(itemID int64) (provider, payload string, err error) {
	err = s.q().QueryRow(`SELECT provider, payload FROM adult_meta WHERE item_id = ?`, itemID).Scan(&provider, &payload)
	if err == sql.ErrNoRows {
		return "", "", nil
	}
	if err != nil {
		return "", "", err
	}
	return provider, payload, nil
}

// AdultMetaPayloads returns the stored adult_meta payload of every adult item
// in a library keyed by item key. Scan results carry their key (and their row
// id only after a reload), so this is how the engine attaches stored adult
// metadata to fresh scan results before writing NFO files.
func (s *Store) AdultMetaPayloads(libraryID int64) (map[string]string, error) {
	rows, err := s.db.Query(`SELECT i.key, m.payload FROM items i
		JOIN adult_meta m ON m.item_id = i.id
		WHERE i.library_id = ? AND i.is_adult = 1`, libraryID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var key, payload string
		if err := rows.Scan(&key, &payload); err != nil {
			return nil, err
		}
		if payload != "" {
			out[key] = payload
		}
	}
	return out, rows.Err()
}
