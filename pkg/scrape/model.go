// Package scrape builds a local media index: it walks media folders, parses
// movie/series names, matches them against TMDB and stores the result in
// SQLite so the library UI (and, later, a shared DLL) can read it.
//
// The package is deliberately self-contained (no internal/ imports) so it can
// be compiled into the C-shared API and embedded in other hosts.
package scrape

import "time"

// Kind is what an item is.
type Kind string

const (
	KindMovie   Kind = "movie"
	KindSeries  Kind = "series"
	KindEpisode Kind = "episode"

	// KindAny matches movies and series together. It is not a stored value; the
	// query layer expands it to `kind IN ('movie','series')` so the merged
	// "全部影片" browse page gets a correct total and pagination from one query.
	KindAny Kind = "any"
)

// MatchState records how an item was matched against TMDB.
type MatchState string

const (
	MatchUnmatched MatchState = "unmatched" // never tried
	MatchAuto      MatchState = "auto"      // matched automatically
	MatchManual    MatchState = "manual"    // matched by hand
	MatchNFO       MatchState = "nfo"       // reused metadata from a local .nfo file
	MatchFailed    MatchState = "failed"    // no confident match
)

// Library is one configured scan root.
type Library struct {
	ID        int64     `json:"id"`
	Name      string    `json:"name"`
	Root      string    `json:"root"`
	Kind      string    `json:"kind"` // auto | movies | tv
	SourceID  int64     `json:"source_id,omitempty"`
	Enabled   bool      `json:"enabled"`
	Adult     bool      `json:"adult,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

// Item is one movie, series or episode in the index. Paths holds every file
// of that item (multi-version), best quality first.
type Item struct {
	ID        int64    `json:"id"`
	LibraryID int64    `json:"library_id"`
	Key       string   `json:"key"`
	Kind      Kind     `json:"kind"`
	Title     string   `json:"title"`
	Year      int      `json:"year,omitempty"`
	EndYear   int      `json:"end_year,omitempty"`
	Status    string   `json:"status,omitempty"` // TMDB tv status: Returning Series / Ended / ...
	Season    int      `json:"season,omitempty"`
	Episode   int      `json:"episode,omitempty"`
	SeriesKey string   `json:"series_key,omitempty"`
	Paths     []string `json:"paths"`
	TMDBID    int64    `json:"tmdb_id,omitempty"`
	Overview  string   `json:"overview,omitempty"`
	Poster    string   `json:"poster,omitempty"`   // TMDB path, e.g. /abc.jpg
	Backdrop  string   `json:"backdrop,omitempty"` // TMDB path
	Logo      string   `json:"logo,omitempty"`     // TMDB title logo path (transparent PNG)
	// Sidecars are stored separately from provider paths and are never serialized.
	LocalPoster   string `json:"-"`
	LocalBackdrop string `json:"-"`
	LocalLogo     string `json:"-"`
	ManualImages  int    `json:"-"` // bit 1: poster, bit 2: backdrop
	SeriesTMDBID  int64  `json:"-"` // parent identity for an episode still
	// Certification is the US film rating (PG-13, R, ...) or TV rating (TV-14).
	Certification string     `json:"certification,omitempty"`
	Rating        float64    `json:"rating,omitempty"`
	Runtime       int        `json:"runtime,omitempty"` // minutes
	Genres        []string   `json:"genres,omitempty"`
	People        []Person   `json:"people,omitempty"`
	State         MatchState `json:"match_state"`
	Score         float64    `json:"match_score,omitempty"`
	UpdatedAt     time.Time  `json:"updated_at,omitempty"`
	// CreatedAt is when the row was first inserted; rescans keep it so
	// "recently added" does not reshuffle on every scan.
	CreatedAt time.Time `json:"created_at,omitempty"`
	Favorite  bool      `json:"favorite,omitempty"`
	Private   bool      `json:"private,omitempty"`
	Adult     bool      `json:"adult,omitempty"`
	// AdultMeta is the adult_meta JSON payload used to write Kodi NFO fields
	// (num, maker, label, publisher, set, premiered, trailer, ...). It is not
	// persisted on the items row; only Adult, non-private items write it, and
	// internal fields (source_url, provider ids) are never emitted.
	AdultMeta string `json:"-"`
	// TMDB movie collection (franchise) this movie belongs to.
	CollectionID       int64  `json:"collection_id,omitempty"`
	CollectionName     string `json:"collection_name,omitempty"`
	CollectionPoster   string `json:"collection_poster,omitempty"`
	CollectionBackdrop string `json:"collection_backdrop,omitempty"`
	// CollectionChecked records that the collection lookup ran (even when the
	// movie has no collection), so backfills do not retry forever.
	CollectionChecked bool `json:"-"`
	// TMDBHint is an explicit id parsed from a folder annotation such as
	// "{tmdb-12345}"; it skips the title search entirely.
	TMDBHint int64 `json:"-"`

	// searchTitle/searchYear keep the freshly parsed name and year for this
	// pass. Title/Year may already hold the previous match's metadata (kept
	// for display while matching); searching with those would re-search a
	// wrong match's title and could never correct it.
	searchTitle string
	searchYear  int
	searchSet   bool
}

// DisplayTitle returns a title safe for logs, progress events and scrape
// messages: a private item's real title is replaced by a placeholder.
func (it *Item) DisplayTitle() string {
	if it == nil {
		return ""
	}
	if it.Private {
		return "[私密]"
	}
	return it.Title
}

// searchName is the title to query TMDB with (the parsed name, not the
// previous match's title).
func (it *Item) searchName() string {
	if it.searchSet {
		return it.searchTitle
	}
	return it.Title
}

func (it *Item) searchYearOr() int {
	if it.searchSet {
		return it.searchYear
	}
	return it.Year
}

// Collection is a TMDB movie collection as present in the local index: the
// movies of one franchise, with artwork taken from the movies' TMDB data.
type Collection struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Poster   string `json:"poster,omitempty"`
	Backdrop string `json:"backdrop,omitempty"`
	Count    int    `json:"count"`
	Year     int    `json:"year,omitempty"`
	EndYear  int    `json:"year_end,omitempty"`
}

// CollectionManualBase offsets the ids of user-made collections so they never
// collide with the TMDB ids the scraper writes on items. TMDB ids are in the
// thousands; anything at or above this base is a manual row.
const CollectionManualBase int64 = 1 << 40

// IsManualCollection reports whether id refers to a user-made collection.
func IsManualCollection(id int64) bool { return id >= CollectionManualBase }

// WatchInfo is the saved local watch state and playback progress of an item.
// Watched and progress are independent: a watched item can carry rewatch
// progress (0 < Position < 95% of Duration).
type WatchInfo struct {
	Position  float64 `json:"position"`
	Duration  float64 `json:"duration"`
	Watched   bool    `json:"watched,omitempty"`
	WatchedAt int64   `json:"watched_at,omitempty"`
}

// Played reports whether the item is marked watched, regardless of any
// rewatch progress.
func (w WatchInfo) Played() bool {
	return w.Watched
}

// Person is one cast or key crew member stored with an item.
type Person struct {
	Name    string `json:"name"`
	Role    string `json:"role,omitempty"`    // cast character or crew job
	Profile string `json:"profile,omitempty"` // TMDB profile path
}

// ItemMetadata is the editable metadata saved from the metadata editor.
// Rating is the TMDB rating; UserRating is the separate personal rating
// (nil = leave unchanged, 0 = clear, 1..10 = set).
type ItemMetadata struct {
	Title         string
	Year          int
	EndYear       int
	Status        string
	Overview      string
	Rating        float64
	Runtime       int
	Certification string
	TMDBID        int64
	Genres        []string
	People        []Person
	UserRating    *int
}

// Visibility controls whether private and/or adult items are included in
// queries. The zero value hides both, so locked/untrusted callers never see
// them by default.
type Visibility struct {
	IncludePrivate bool
	IncludeAdult   bool
}

// Query filters ListItems.
type Query struct {
	LibraryID int64
	// Visibility opts hidden items into listings; zero hides private and adult.
	Visibility Visibility
	// LibraryIDs restricts results to these libraries (used by source filters).
	// A nil slice means no restriction; an empty non-nil slice matches nothing.
	LibraryIDs   []int64
	Kind         Kind
	SeriesKey    string
	CollectionID int64
	Search       string
	// Person matches cast/crew names instead of titles.
	Person   string
	Genre    string
	State    MatchState
	Favorite bool
	// YearFrom / YearTo bound the release year (0 = no bound).
	YearFrom int
	YearTo   int
	// RatingMin keeps items rated at least this high (0 = no bound).
	RatingMin float64
	// RuntimeMax keeps items no longer than this many minutes (0 = no bound).
	RuntimeMax int
	// PlayStatus filters by local watch state: unplayed | progress | played.
	PlayStatus string
	// Certification matches the US film/TV rating exactly (PG-13, TV-14...).
	Certification string
	Sort          Sort
	// Dir flips the sort direction: "asc" or "desc" (empty keeps the default).
	Dir string
	// Exclude drops these item ids from the result (home cross-shelf dedupe).
	Exclude []int64
	Start   int
	Limit   int
}

// Sort orders a listing.
type Sort string

const (
	SortTitle      Sort = "title"
	SortYear       Sort = "year"
	SortRating     Sort = "rating"
	SortUpdated    Sort = "updated"
	SortSeasonEp   Sort = "episode"
	SortRuntime    Sort = "runtime"
	SortLastPlayed Sort = "lastplayed"
)

// Run is one scan/match pass.
// ContinueItem is an episode with saved playback progress, plus its series.
type ContinueItem struct {
	Item
	SeriesID            int64     `json:"series_id"`
	SeriesTitle         string    `json:"series_title"`
	SeriesPoster        string    `json:"series_poster"`
	SeriesBackdrop      string    `json:"series_backdrop"`
	Position            float64   `json:"position"` // seconds
	Duration            float64   `json:"duration"` // seconds
	SeriesLocalPoster   string    `json:"-"`
	SeriesLocalBackdrop string    `json:"-"`
	SeriesManualImages  int       `json:"-"`
	SeriesUpdatedAt     time.Time `json:"-"`
}

type Run struct {
	ID         int64     `json:"id"`
	LibraryID  int64     `json:"library_id"`
	StartedAt  time.Time `json:"started_at"`
	FinishedAt time.Time `json:"finished_at,omitempty"`
	Status     string    `json:"status"` // running | done | failed | cancelled
	Total      int       `json:"total"`
	Matched    int       `json:"matched"`
	Failed     int       `json:"failed"`
	Message    string    `json:"message,omitempty"`
}

// Progress is reported while scanning, matching and writing metadata.
type Progress struct {
	LibraryID int64  `json:"library_id"`
	Phase     string `json:"phase"` // scan | nfo | index | match | write
	Total     int    `json:"total"`
	Done      int    `json:"done"`
	Matched   int    `json:"matched"`
	Failed    int    `json:"failed"`
	Current   string `json:"current,omitempty"`
	// Dirs/EmptyDirs are set during the scan phase: directories read and
	// directories with no video files below them.
	Dirs      int `json:"dirs,omitempty"`
	EmptyDirs int `json:"empty_dirs,omitempty"`
}
