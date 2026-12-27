package ui

// The local scraped library (SQLite) as seen by the settings page. The page
// has a source switch: "资源库" reads these endpoints, "Emby" reads the media
// server. Images are proxied through the configured TMDB image base.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/EasyTidy/MeowFlix/internal/config"
	"github.com/EasyTidy/MeowFlix/internal/i18n"
	"github.com/EasyTidy/MeowFlix/pkg/scrape"
)

// LocalLibrary is the read side of the scraped library; *scrape.Store
// implements it.
type LocalLibrary interface {
	ListItems(scrape.Query) ([]scrape.Item, int, error)
	GetItem(int64) (*scrape.Item, error)
	SplitItem(id int64, path string) (*scrape.Item, error)
	CombineItems(ids []int64) (*scrape.Item, error)
	Counts(libraryID int64, vis ...scrape.Visibility) (map[scrape.Kind]int, error)
	Genres(libraryID int64, vis ...scrape.Visibility) ([]string, error)
	GenreCounts(libraryID int64, vis ...scrape.Visibility) ([]scrape.GenreCount, error)
	Collections(libraryID int64, vis ...scrape.Visibility) ([]scrape.Collection, error)
	Collection(id int64, vis ...scrape.Visibility) (*scrape.Collection, error)
	Continue(libraryID int64, limit int, vis ...scrape.Visibility) ([]scrape.ContinueItem, error)
	ContinuePage(libraryID int64, start, limit int, vis ...scrape.Visibility) ([]scrape.ContinueItem, int, error)
	RandomFeatured(limit int) ([]scrape.Item, error)
	IndexSignature() (count int, updated int64, err error)
	Progress(itemID int64) (position, duration float64, ok bool)
	ProgressBatch(itemIDs []int64) (map[int64]scrape.WatchInfo, error)
	SeriesPlayed(libraryID int64, seriesKeys []string) (map[string]bool, error)
	ResumeEpisode(libraryID int64, seriesKey string) (scrape.Item, float64, float64, bool, error)
	ItemByKey(kind scrape.Kind, key string) (*scrape.Item, error)
	SetItemFavorite(id int64, favorite bool) error
	SetItemWatched(id int64, watched bool) error
	SetSeriesWatched(libraryID int64, seriesKey string, watched bool) error
	RandomItem(scrape.Query) (*scrape.Item, error)
	Certifications(libraryID int64, kind scrape.Kind, vis ...scrape.Visibility) ([]string, error)
	SetItemMetadata(id int64, meta scrape.ItemMetadata) error
	SetItemImages(id int64, poster, backdrop string) error
	// UserRating returns the personal rating (1..10) of an item, 0 when unrated.
	UserRating(itemID int64) (int, error)
	Settings() (map[string]string, error)
	SetSettings(map[string]string) error

	// Manual collections: the box sets a user builds by hand. Their ids live
	// above scrape.CollectionManualBase so they share the TMDB id space.
	ManualCollections(vis ...scrape.Visibility) ([]scrape.Collection, error)
	ManualCollection(id int64, vis ...scrape.Visibility) (*scrape.Collection, error)
	ManualCollectionItems(id int64) ([]scrape.Item, error)
	CreateCollection(name string) (scrape.Collection, error)
	RenameCollection(id int64, name string) error
	DeleteCollection(id int64) error
	AddToCollection(id, itemID int64) error
	RemoveFromCollection(id, itemID int64) error

	// Playlists: named, ordered lists of library items.
	Playlists() ([]scrape.Playlist, error)
	Playlist(id int64) (*scrape.Playlist, error)
	PlaylistItems(id int64) ([]scrape.Item, error)
	CreatePlaylist(name string) (scrape.Playlist, error)
	RenamePlaylist(id int64, name string) error
	DeletePlaylist(id int64) error
	AddToPlaylist(id, itemID int64) (bool, error)
	RemoveFromPlaylist(id, itemID int64) error
	ReorderPlaylist(id int64, itemIDs []int64) error
	LatestPlaylistContaining(itemID int64) (int64, error)
}

// localItem is the JSON shape the library page already understands, with
// ready-made image URLs so the front end does not need to know the source.
type localItem struct {
	ID            int64   `json:"id"`
	Type          string  `json:"type"` // Movie | Series | Episode
	Name          string  `json:"name"`
	Overview      string  `json:"overview,omitempty"`
	Year          int     `json:"year,omitempty"`
	YearEnd       int     `json:"year_end,omitempty"`
	Status        string  `json:"status,omitempty"`
	Certification string  `json:"certification,omitempty"`
	Rating        float64 `json:"rating,omitempty"`
	// UserRating is the user's personal rating (1..10), 0 when unrated. It is
	// separate from Rating (TMDB score) and drives Trakt rating sync.
	UserRating   int           `json:"user_rating"`
	Season       int           `json:"season,omitempty"`
	Episode      int           `json:"episode,omitempty"`
	SeriesKey    string        `json:"series_key,omitempty"`
	TMDBID       int64         `json:"tmdb_id,omitempty"`
	RuntimeTicks int64         `json:"runtime_ticks,omitempty"`
	MatchState   string        `json:"match_state,omitempty"`
	Genres       []string      `json:"genres,omitempty"`
	SeriesID     int64         `json:"series_id,omitempty"`
	SeriesName   string        `json:"series_name,omitempty"`
	Position     float64       `json:"position,omitempty"`
	Duration     float64       `json:"duration,omitempty"`
	Progress     float64       `json:"played_percentage,omitempty"`
	Played       bool          `json:"played,omitempty"`
	PrimaryURL   string        `json:"primary_url,omitempty"`
	BackdropURL  string        `json:"backdrop_url,omitempty"`
	ThumbURL     string        `json:"thumb_url,omitempty"`
	LogoURL      string        `json:"logo_url,omitempty"`
	People       []localPerson `json:"people,omitempty"`
	// Movie collections. Type "Collection" items are pseudo entries for the
	// home shelf and the collection grid; ItemCount is then set.
	CollectionID   int64  `json:"collection_id,omitempty"`
	CollectionName string `json:"collection_name,omitempty"`
	ItemCount      int    `json:"item_count,omitempty"`
	Favorite       bool   `json:"favorite,omitempty"`
	// Private marks a private-library item in unlocked local-UI responses so
	// the shell can leave its detail page when the library locks.
	Private bool `json:"private,omitempty"`
	// Adult marks an adult item so the detail page can offer "mark adult /
	// clear adult" in the right state.
	Adult bool `json:"adult,omitempty"`
	// Paths is only set by the detail endpoint (not list/home responses): the
	// files of a movie (best version first), an episode file, or a series dir.
	Paths []string `json:"paths,omitempty"`
	// LibraryID is not sent to the page; it scopes per-series play state.
	LibraryID int64 `json:"-"`
	// Kind / rawTitle are the original stored values used for matching a
	// local item against the external watch log; never serialized.
	Kind     scrape.Kind `json:"-"`
	rawTitle string      `json:"-"`
	// External watch log integration. WatchlogOnly marks a virtual card that
	// exists only in the watch log (no local file); WatchedExternally marks a
	// local item that also has a matching watch log record.
	WatchlogOnly      bool   `json:"watchlog_only,omitempty"`
	WatchedExternally bool   `json:"watched_externally,omitempty"`
	ExternalWatchID   int64  `json:"external_watch_id,omitempty"`
	ExternalWatchedAt string `json:"external_watched_at,omitempty"`
	ExternalVenue     string `json:"external_venue,omitempty"`
	// SourceID / SourceName identify the configured media source (0 = local).
	SourceID   int64  `json:"source_id,omitempty"`
	SourceName string `json:"source_name,omitempty"`
	// added orders merged movie+series lists; not sent to the page.
	added time.Time `json:"-"`
}

// localPerson is one cast/crew member shown on the detail page only.
type localPerson struct {
	Name       string `json:"name"`
	Role       string `json:"role,omitempty"`
	ProfileURL string `json:"profile_url,omitempty"`
}

type localRow struct {
	Kind  string `json:"kind"` // continue | favorites | collections | genre | recent | top
	Title string `json:"title"`
	Genre string `json:"genre,omitempty"`
	// Rule is the one-line explanation shown next to the title ("按加入时间倒序").
	Rule string `json:"rule,omitempty"`
	// Total is the de-duplicated count under this shelf's rule, which can be
	// larger than len(Items): the row shows the first N, "全部" opens the rest.
	Total int         `json:"total"`
	Items []localItem `json:"items"`
}

func (h *handler) localRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/local/home", h.localHome)
	mux.HandleFunc("GET /api/local/shelves", h.localShelves)
	mux.HandleFunc("GET /api/local/continue", h.localContinue)
	mux.HandleFunc("GET /api/local/items", h.localItems)
	mux.HandleFunc("GET /api/local/item/{id}", h.localItemByID)
	mux.HandleFunc("DELETE /api/local/item/{id}", h.localItemDelete)
	mux.HandleFunc("POST /api/local/item/metadata", h.localItemMetadata)
	mux.HandleFunc("GET /api/local/item/{id}/images", h.localItemImages)
	mux.HandleFunc("POST /api/local/item/images", h.localItemImagesSave)
	mux.HandleFunc("GET /api/local/prefs", h.localPrefs)
	mux.HandleFunc("PUT /api/local/prefs", h.localPrefsSave)
	mux.HandleFunc("GET /api/local/certifications", h.localCertifications)
	mux.HandleFunc("GET /api/local/random", h.localRandom)
	mux.HandleFunc("GET /api/local/search", h.localSearch)
	mux.HandleFunc("GET /api/local/genres", h.localGenres)
	mux.HandleFunc("GET /api/local/collections", h.localCollections)
	mux.HandleFunc("GET /api/local/collection/{id}", h.localCollection)
	mux.HandleFunc("POST /api/local/collections", h.localCollectionCreate)
	mux.HandleFunc("PUT /api/local/collections/{id}", h.localCollectionRename)
	mux.HandleFunc("DELETE /api/local/collections/{id}", h.localCollectionDelete)
	mux.HandleFunc("POST /api/local/collection/{id}/items", h.localCollectionAdd)
	mux.HandleFunc("DELETE /api/local/collection/{id}/items/{item}", h.localCollectionRemove)
	mux.HandleFunc("POST /api/local/favorite", h.localFavorite)
	mux.HandleFunc("POST /api/local/watched", h.localWatched)
	mux.HandleFunc("POST /api/local/clear-progress", h.localClearProgress)
	mux.HandleFunc("GET /api/local/image", h.localImage)
	mux.HandleFunc("GET /api/local/media/{id}", h.localMedia)
	mux.HandleFunc("POST /api/local/split", h.localSplit)
	mux.HandleFunc("POST /api/local/combine", h.localCombine)
	mux.HandleFunc("POST /api/local/adult-scrape", h.localAdultScrape)
	mux.HandleFunc("POST /api/local/item/flags", h.localItemFlags)
	mux.HandleFunc("GET /api/local/playlists", h.localPlaylists)
	mux.HandleFunc("POST /api/local/playlists", h.localPlaylistCreate)
	mux.HandleFunc("GET /api/local/playlists/{id}", h.localPlaylist)
	mux.HandleFunc("PUT /api/local/playlists/{id}", h.localPlaylistRename)
	mux.HandleFunc("DELETE /api/local/playlists/{id}", h.localPlaylistDelete)
	mux.HandleFunc("POST /api/local/playlists/{id}/items", h.localPlaylistAdd)
	mux.HandleFunc("DELETE /api/local/playlists/{id}/items/{item}", h.localPlaylistRemove)
	mux.HandleFunc("PUT /api/local/playlists/{id}/order", h.localPlaylistReorder)
	mux.HandleFunc("POST /api/local/play", h.localPlay)
	mux.HandleFunc("POST /api/local/playstate", h.localPlaystate)
	mux.HandleFunc("POST /api/local/stop", h.localStop)
}

var (
	errLocalDisabled = i18n.Errorf(i18n.KeyLibraryLocalDisabled)
	errInvalidID     = i18n.Errorf(i18n.KeyLibraryInvalidItemID)
	errPrivateLocked = errors.New("private library is locked")
)

// vis is the visibility of local-library queries made by the local UI. Private
// items are visible only while the private library is unlocked; adult items
// belong to the local library UI and are always visible there.
func (h *handler) vis(*http.Request) scrape.Visibility {
	return scrape.Visibility{IncludePrivate: h.b.PrivateUnlocked(), IncludeAdult: true}
}

// privateLocked reports whether it must be hidden from the local UI because
// the private library is locked.
func (h *handler) privateLocked(it *scrape.Item) bool {
	return it != nil && it.Private && !h.b.PrivateUnlocked()
}

// localItemLocked reports whether id names a private item while locked.
func (h *handler) localItemLocked(id int64) bool {
	if h.b.PrivateUnlocked() {
		return false
	}
	st := h.b.LocalLibrary()
	if st == nil {
		return false
	}
	it, err := st.GetItem(id)
	return err == nil && it != nil && it.Private
}

// writePrivateLocked answers a write operation on a locked private item.
func writePrivateLocked(w http.ResponseWriter, r *http.Request) {
	writeErrCode(w, r, http.StatusForbidden, "private_locked", errPrivateLocked)
}

// filterVisible drops items hidden by vis. It backs the store methods that do
// not take a Visibility option (playlists, manual collections).
func filterVisible(items []scrape.Item, vis scrape.Visibility) []scrape.Item {
	out := make([]scrape.Item, 0, len(items))
	for _, it := range items {
		if !vis.IncludePrivate && it.Private {
			continue
		}
		if !vis.IncludeAdult && it.Adult {
			continue
		}
		out = append(out, it)
	}
	return out
}

// displayTitle is the log/notification-safe title of a local item: private
// items never write their real title to logs.
func displayTitle(it scrape.Item) string {
	if it.Private {
		return "[私密]"
	}
	return it.Title
}

// Release tags that leak from file names into episode titles.
var releaseSuffix = regexp.MustCompile(`(?i)\s+(?:AC3|EAC3|DTS(?:-HD)?|DDP?(?:\s*[0-9.]+)?|AAC|FLAC|TRUEHD|x264|x265|H\.?264|H\.?265|HEVC|AVC|AV1|10bit|8bit|WEB[-.]?DL|BluRay|BDRip|BRRip|HDTV|4K|UHD|2160p|1080p|720p|480p)(?:[^A-Za-z0-9].*)?$`)

// cleanDisplayName strips audio-codec / release-group suffixes from a title.
func cleanDisplayName(s string) string {
	s = scrape.CleanTitleForDisplay(s)
	s = releaseSuffix.ReplaceAllString(s, "")
	return strings.TrimSpace(strings.TrimRight(s, " .-_"))
}

// toLocalItem converts a stored item, adding image proxy URLs.
func (h *handler) toLocalItem(it scrape.Item) localItem {
	d := localItem{
		ID: it.ID, LibraryID: it.LibraryID, Kind: it.Kind, rawTitle: it.Title,
		Name: cleanDisplayName(it.Title), Overview: it.Overview,
		Year: it.Year, YearEnd: it.EndYear, Status: it.Status,
		Rating: it.Rating, Certification: it.Certification,
		Season: it.Season, Episode: it.Episode,
		SeriesKey: it.SeriesKey, TMDBID: it.TMDBID, MatchState: string(it.State),
		Favorite:       it.Favorite,
		Private:        it.Private,
		Adult:          it.Adult,
		Paths:          it.Paths,
		Genres:         it.Genres,
		CollectionID:   it.CollectionID,
		CollectionName: it.CollectionName,
		RuntimeTicks:   int64(it.Runtime) * 60 * 10_000_000,
	}
	if (it.Kind == scrape.KindMovie || it.Kind == scrape.KindSeries) && len(it.People) > 0 {
		d.People = make([]localPerson, 0, len(it.People))
		for _, p := range it.People {
			d.People = append(d.People, localPerson{
				Name: p.Name, Role: p.Role, ProfileURL: h.localImageURL(p.Profile, "w185"),
			})
		}
	}
	d.added = it.CreatedAt
	if d.added.IsZero() {
		d.added = it.UpdatedAt
	}
	switch it.Kind {
	case scrape.KindMovie:
		d.Type = "Movie"
		d.PrimaryURL = h.localImageURL(it.Poster, "w342")
		d.BackdropURL = h.localImageURL(it.Backdrop, "w1280")
		d.ThumbURL = h.localImageURL(it.Backdrop, "w780")
		d.LogoURL = h.localImageURL(it.Logo, "w500")
	case scrape.KindSeries:
		d.Type = "Series"
		d.PrimaryURL = h.localImageURL(it.Poster, "w342")
		d.BackdropURL = h.localImageURL(it.Backdrop, "w1280")
		d.ThumbURL = h.localImageURL(it.Backdrop, "w780")
		d.LogoURL = h.localImageURL(it.Logo, "w500")
	case scrape.KindEpisode:
		d.Type = "Episode"
		d.PrimaryURL = h.localImageURL(it.Poster, "w300")
		// Episodes store their TMDB still in Poster; expose it as thumb_url so
		// the detail page's 16:9 episode tiles show the episode's own still.
		d.ThumbURL = h.localImageURL(it.Poster, "w300")
	}
	return d
}

// toLocalCollection shapes a collection as a card item. Type "Collection"
// tells the page to link to the collection instead of an item detail page.
func (h *handler) toLocalCollection(c scrape.Collection) localItem {
	return localItem{
		ID: c.ID, Type: "Collection", Name: c.Name,
		Year: c.Year, YearEnd: c.EndYear, ItemCount: c.Count,
		PrimaryURL:  h.localImageURL(c.Poster, "w342"),
		BackdropURL: h.localImageURL(c.Backdrop, "w1280"),
		ThumbURL:    h.localImageURL(c.Backdrop, "w780"),
	}
}

// localImageCacheVersion is part of every image URL. Bump it when the proxy
// changes so clients do not keep serving an image cached under the old rules
// (a truncated JPEG cached for a week showed up as a half-painted backdrop).
const localImageCacheVersion = "2"

func (h *handler) localImageURL(path, size string) string {
	if path == "" {
		return ""
	}
	return "/api/local/image?size=" + url.QueryEscape(size) + "&path=" + url.QueryEscape(path) +
		"&v=" + localImageCacheVersion
}

// visibleGenreNames lists the genres of items visible under vis, most common
// first. It backs the home page and the shelf resolver so a private-only genre
// never leaks while the private library is locked (adult genres stay visible
// to the local UI, matching h.vis).
func visibleGenreNames(st LocalLibrary, vis scrape.Visibility) []string {
	counts, err := st.GenreCounts(0, vis)
	if err != nil {
		return nil
	}
	names := make([]string, 0, len(counts))
	for _, c := range counts {
		if c.Name != "" {
			names = append(names, c.Name)
		}
	}
	return names
}

// featuredItems returns up to ten random movies/series with artwork and an
// overview. The draw is cached for the life of the daemon, so navigating back
// to the home keeps the same billboard; restarting picks a new set. Playback
// progress is read fresh on every call so "继续播放" reflects the latest watch.
func (h *handler) featuredItems(st LocalLibrary, vis scrape.Visibility) []localItem {
	// Re-draw when the index changed (scan finished, item matched, library
	// deleted, favorite toggled) and never cache an empty result: a fresh
	// install used to show no billboard until the daemon restarted.
	count, updated, _ := st.IndexSignature()
	h.featuredMu.Lock()
	if !h.featuredDone || h.featuredCount != count || h.featuredUpdated != updated {
		if items, err := st.RandomFeatured(10); err == nil {
			h.featuredRaw = items
			h.featuredDone = len(items) > 0
			h.featuredCount, h.featuredUpdated = count, updated
		}
	}
	raw := h.featuredRaw
	h.featuredMu.Unlock()

	out := make([]localItem, 0, len(raw))
	for _, cached := range raw {
		// Re-read the row so flags toggled after the billboard was cached take
		// effect immediately: private and adult items never enter the home
		// billboard, even when the private library is unlocked or the local UI
		// shows adult items.
		it, err := st.GetItem(cached.ID)
		if err != nil || it == nil {
			continue
		}
		if it.Private || it.Adult {
			continue
		}
		d := h.toLocalItem(*it)
		switch it.Kind {
		case scrape.KindMovie:
			if pos, dur, ok := st.Progress(it.ID); ok && pos > 0 && (dur <= 0 || pos < dur*0.95) {
				d.Position, d.Duration = pos, dur
			}
		case scrape.KindSeries:
			if ep, pos, dur, ok, err := st.ResumeEpisode(it.LibraryID, it.Key); err == nil && ok && (!ep.Private || vis.IncludePrivate) {
				d.Position, d.Duration = pos, dur
			}
		}
		out = append(out, d)
	}
	return out
}

// continueItems shapes the continue-watching shelf (episode stills, progress,
// series fallback art) and returns the page plus the total unfinished count.
func (h *handler) continueItems(st LocalLibrary, start, limit int, vis scrape.Visibility) ([]localItem, int) {
	cont, total, err := st.ContinuePage(0, start, limit, vis)
	if err != nil {
		return nil, 0
	}
	out := make([]localItem, 0, len(cont))
	for _, c := range cont {
		d := h.toLocalItem(c.Item)
		d.SeriesID = c.SeriesID
		d.SeriesName = cleanDisplayName(c.SeriesTitle)
		// Episodes often have no still of their own; use the series art so
		// the continue/recent cards never fall back to a blank text card.
		if d.PrimaryURL == "" {
			d.PrimaryURL = h.localImageURL(c.SeriesPoster, "w342")
		}
		if d.BackdropURL == "" {
			d.BackdropURL = h.localImageURL(c.SeriesBackdrop, "w1280")
		}
		if d.ThumbURL == "" {
			d.ThumbURL = h.localImageURL(c.SeriesBackdrop, "w780")
		}
		d.Position, d.Duration = c.Position, c.Duration
		if c.Duration > 0 {
			d.Progress = c.Position / c.Duration * 100
		}
		out = append(out, d)
	}
	return out, total
}

// shelfSpec is one resolved home shelf: the configured kind and genre, the
// per-row limit (0 = the 12 default) and whether it should be rendered.
type shelfSpec struct {
	kind, genre string
	limit       int
	enabled     bool
}

// homeShelves resolves library.shelves into build order. An empty list falls
// back to the intent order and maps the old genre_shelves / genre_rows keys;
// a shelf with enabled: false keeps its place in the list (so the settings
// page can show it) but is skipped on the home page.
func homeShelves(settings config.LibraryConfig, genres []string) []shelfSpec {
	resolved := settings.ResolvedShelves(genres)
	out := make([]shelfSpec, 0, len(resolved))
	for _, s := range resolved {
		out = append(out, shelfSpec{kind: s.Kind, genre: s.Genre, limit: s.Limit, enabled: s.IsEnabled()})
	}
	return out
}

// builtShelf is one resolved home shelf with its rendered row (nil when the
// shelf is disabled or dropped for having too few titles) and its count.
type builtShelf struct {
	spec  shelfSpec
	row   *localRow
	total int
}

// buildLocalShelves constructs the home shelves once for both the home page
// and the settings shelf list, so the configured order, auto-picked genre
// rows, de-duplication and counts stay identical between the two.
func (h *handler) buildLocalShelves(st LocalLibrary, settings config.LibraryConfig, lang string, vis scrape.Visibility) []builtShelf {
	genres := visibleGenreNames(st, vis)
	specs := homeShelves(settings, genres)

	// Cross-shelf dedupe: a poster shows only in the first shelf that claims
	// it. Sorted into shelves in intent order (continue → recent → favorites →
	// collections → genre → top) so the most relevant shelf wins a title.
	seen := map[int64]bool{}
	excluded := []int64{}
	claim := func(items []localItem) {
		for _, it := range items {
			for _, id := range []int64{it.ID, it.SeriesID} {
				if id == 0 || seen[id] {
					continue
				}
				seen[id] = true
				excluded = append(excluded, id)
			}
		}
	}
	limitOr := func(v, def int) int {
		if v > 0 {
			return v
		}
		return def
	}
	countItems := func(q scrape.Query) int {
		q.Kind = scrape.KindAny
		q.Limit = 1
		q.Visibility = vis
		_, total, err := st.ListItems(q)
		if err != nil {
			return 0
		}
		return total
	}
	rawTotal := func(s shelfSpec) int {
		switch s.kind {
		case "continue":
			_, total := h.continueItems(st, 0, 1, vis)
			return total
		case "recent":
			return countItems(scrape.Query{Sort: scrape.SortUpdated})
		case "favorites":
			return countItems(scrape.Query{Favorite: true})
		case "collections":
			if cols, err := st.Collections(0, vis); err == nil {
				return len(cols)
			}
		case "genre":
			if s.genre == "" {
				return 0
			}
			return countItems(scrape.Query{Genre: s.genre, Sort: scrape.SortUpdated})
		case "top":
			return countItems(scrape.Query{Sort: scrape.SortRating})
		}
		return 0
	}

	// itemShelf builds one de-duplicated, counted shelf of movies+series. A
	// row that de-duplication leaves with fewer than six titles is dropped so
	// the page does not end in a string of near-empty rows.
	itemShelf := func(s shelfSpec, kind, title, rule, genre string, q scrape.Query) *localRow {
		q.Kind = scrape.KindAny
		q.Exclude = excluded
		q.Limit = limitOr(s.limit, 12)
		q.Visibility = vis
		list, total, err := st.ListItems(q)
		if err != nil || len(list) < 6 {
			return nil
		}
		items := make([]localItem, 0, len(list))
		for _, it := range list {
			items = append(items, h.toLocalItem(it))
		}
		claim(items)
		return &localRow{Kind: kind, Title: title, Genre: genre, Rule: rule, Total: total, Items: items}
	}

	out := make([]builtShelf, 0, len(specs))
	for _, s := range specs {
		if !s.enabled {
			out = append(out, builtShelf{spec: s, total: rawTotal(s)})
			continue
		}
		var row *localRow
		switch s.kind {
		case "continue":
			if cont, total := h.continueItems(st, 0, limitOr(s.limit, 12), vis); len(cont) > 0 {
				row = &localRow{Kind: "continue", Title: i18n.T(lang, i18n.KeyLibraryContinueWatching), Total: total, Items: cont}
				claim(cont)
			}
		case "recent":
			row = itemShelf(s, "recent", i18n.T(lang, i18n.KeyLibraryRecentlyAdded), i18n.T(lang, i18n.KeyLibraryRuleByAdded), "", scrape.Query{Sort: scrape.SortUpdated})
		case "favorites":
			row = itemShelf(s, "favorites", i18n.T(lang, i18n.KeyLibraryFavorites), "", "", scrape.Query{Sort: scrape.SortUpdated, Favorite: true})
		case "collections":
			if cols, err := st.Collections(0, vis); err == nil && len(cols) > 0 {
				row = &localRow{Kind: "collections", Title: i18n.T(lang, i18n.KeyLibraryCollections), Total: len(cols)}
				for _, c := range cols {
					row.Items = append(row.Items, h.toLocalCollection(c))
					if len(row.Items) >= limitOr(s.limit, 12) {
						break
					}
				}
			}
		case "genre":
			if s.genre != "" {
				row = itemShelf(s, "genre", s.genre, i18n.T(lang, i18n.KeyLibraryRuleGenreNewest), s.genre, scrape.Query{Genre: s.genre, Sort: scrape.SortUpdated})
			}
		case "top":
			row = itemShelf(s, "top", i18n.T(lang, i18n.KeyLibraryTopRated), "", "", scrape.Query{Sort: scrape.SortRating})
		}
		if row != nil {
			out = append(out, builtShelf{spec: s, row: row, total: row.Total})
		} else {
			out = append(out, builtShelf{spec: s, total: rawTotal(s)})
		}
	}
	return out
}

func (h *handler) localHome(w http.ResponseWriter, r *http.Request) {
	st := h.b.LocalLibrary()
	if st == nil {
		writeErr(w, r, http.StatusServiceUnavailable, errLocalDisabled)
		return
	}
	lang := reqLang(r)
	settings := h.b.LocalSettings()
	vis := h.vis(r)

	featured := h.featuredItems(st, vis)
	genres := visibleGenreNames(st, vis)

	rows := make([]localRow, 0)
	for _, built := range h.buildLocalShelves(st, settings, lang, vis) {
		if built.spec.enabled && built.row != nil {
			rows = append(rows, *built.row)
		}
	}

	ambient := settings.Ambient
	if ambient == "" {
		ambient = "follow"
	}
	featured = h.decorateUserRatings(st, h.decorateWatch(st, featured))
	for i := range rows {
		rows[i].Items = h.decorateUserRatings(st, h.decorateWatch(st, rows[i].Items))
	}
	// nav_genres feeds the embedded web rail's type group. It comes from the
	// nav section now; library.nav_genres is only the pre-nav-section fallback.
	writeJSON(w, http.StatusOK, map[string]any{
		"featured": nonNil(featured), "genres": nonNil(genres), "rows": nonNil(rows),
		"ambient": ambient, "nav_genres": nonNil(h.b.NavSettings().Genres), "top_fade": settings.TopFade,
	})
}

// localContinue serves the paginated "继续观看 · 全部" list. Continue watching
// is a play_history datasource, so it cannot be expressed as an items filter.
func (h *handler) localContinue(w http.ResponseWriter, r *http.Request) {
	st := h.b.LocalLibrary()
	if st == nil {
		writeErr(w, r, http.StatusServiceUnavailable, errLocalDisabled)
		return
	}
	start, _ := strconv.Atoi(r.URL.Query().Get("start"))
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 {
		limit = 60
	}
	items, total := h.continueItems(st, start, limit, h.vis(r))
	items = h.decorateUserRatings(st, h.decorateWatch(st, items))
	writeJSON(w, http.StatusOK, map[string]any{"items": nonNil(items), "total": total})
}

// localShelves returns the configured home shelves with the same counts the
// home page displays (including auto-picked legacy genre rows and cross-shelf
// de-duplication). Disabled shelves are counted too, so toggling one on is not
// a surprise.
func (h *handler) localShelves(w http.ResponseWriter, r *http.Request) {
	st := h.b.LocalLibrary()
	if st == nil {
		writeErr(w, r, http.StatusServiceUnavailable, errLocalDisabled)
		return
	}
	settings := h.b.LocalSettings()
	type shelfCount struct {
		Kind    string `json:"kind"`
		Genre   string `json:"genre,omitempty"`
		Enabled bool   `json:"enabled"`
		Total   int    `json:"total"`
	}
	out := []shelfCount{}
	for _, built := range h.buildLocalShelves(st, settings, "zh", h.vis(r)) {
		if built.spec.kind == "genre" && built.spec.genre == "" {
			continue
		}
		out = append(out, shelfCount{
			Kind: built.spec.kind, Genre: built.spec.genre,
			Enabled: built.spec.enabled, Total: built.total,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"shelves": out})
}

// localGenres lists the distinct genres in the local index for the side-nav
// type picker. `genres` keeps the plain names for older clients; `counts`
// carries the same title totals the home shelves report.
func (h *handler) localGenres(w http.ResponseWriter, r *http.Request) {
	st := h.b.LocalLibrary()
	if st == nil {
		writeErr(w, r, http.StatusServiceUnavailable, errLocalDisabled)
		return
	}
	counts, err := st.GenreCounts(0, h.vis(r))
	if err != nil {
		writeErr(w, r, http.StatusInternalServerError, err)
		return
	}
	names := make([]string, 0, len(counts))
	for _, c := range counts {
		names = append(names, c.Name)
	}
	writeJSON(w, http.StatusOK, map[string]any{"genres": nonNil(names), "counts": nonNil(counts)})
}

// localCollections lists the movie collections present in the index.
func (h *handler) localCollections(w http.ResponseWriter, r *http.Request) {
	st := h.b.LocalLibrary()
	if st == nil {
		writeErr(w, r, http.StatusServiceUnavailable, errLocalDisabled)
		return
	}
	vis := h.vis(r)
	cols, err := st.Collections(0, vis)
	if err != nil {
		writeErr(w, r, http.StatusInternalServerError, err)
		return
	}
	// Hand-built box sets sit in their own table but share the grid.
	manual, err := st.ManualCollections(vis)
	if err != nil {
		writeErr(w, r, http.StatusInternalServerError, err)
		return
	}
	cols = append(cols, manual...)
	out := make([]localItem, 0, len(cols))
	for _, c := range cols {
		out = append(out, h.toLocalCollection(c))
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out, "total": len(out)})
}

// localCollection returns one collection and its indexed movies in release
// order (year, then title).
func (h *handler) localCollection(w http.ResponseWriter, r *http.Request) {
	st := h.b.LocalLibrary()
	if st == nil {
		writeErr(w, r, http.StatusServiceUnavailable, errLocalDisabled)
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeErr(w, r, http.StatusBadRequest, i18n.Errorf(i18n.KeyLibraryInvalidItemID))
		return
	}
	// Manual collections keep the order the user added things in; TMDB ones are
	// a franchise, so they read in release order.
	editable := scrape.IsManualCollection(id)
	vis := h.vis(r)
	var c *scrape.Collection
	var items []scrape.Item
	if editable {
		c, err = st.ManualCollection(id, vis)
		if err == nil && c != nil {
			items, err = st.ManualCollectionItems(id)
		}
	} else {
		c, err = st.Collection(id, vis)
		if err == nil && c != nil {
			items, _, err = st.ListItems(scrape.Query{
				Kind: scrape.KindMovie, CollectionID: id, Sort: scrape.SortYear, Limit: 200,
				Visibility: vis,
			})
		}
	}
	if err != nil {
		writeErr(w, r, http.StatusInternalServerError, err)
		return
	}
	if c == nil {
		writeErr(w, r, http.StatusNotFound, i18n.Errorf(i18n.KeyLibraryCollectionNotFound))
		return
	}
	if !editable {
		sort.SliceStable(items, func(i, j int) bool {
			if items[i].Year != items[j].Year {
				return items[i].Year < items[j].Year
			}
			return items[i].Title < items[j].Title
		})
	}
	items = filterVisible(items, vis)
	out := make([]localItem, 0, len(items))
	for _, it := range items {
		out = append(out, h.toLocalItem(it))
	}
	out = h.decorateUserRatings(st, h.decorateWatch(st, out))
	writeJSON(w, http.StatusOK, map[string]any{
		"collection": h.toLocalCollection(*c),
		"items":      out,
		"editable":   editable,
	})
}

// errReadOnlyCollection guards the TMDB collections: they are rewritten on
// every match, so editing them would silently disappear.
var errReadOnlyCollection = errors.New("only manual collections can be edited")

// manualCollectionID parses the path id and rejects the read-only TMDB ones.
func manualCollectionID(w http.ResponseWriter, r *http.Request, name string) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue(name), 10, 64)
	if err == nil && scrape.IsManualCollection(id) {
		return id, true
	}
	if err == nil && id > 0 {
		writeErr(w, r, http.StatusConflict, errReadOnlyCollection)
		return 0, false
	}
	writeErr(w, r, http.StatusBadRequest, i18n.Errorf(i18n.KeyLibraryInvalidItemID))
	return 0, false
}

func writeCollectionErr(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, scrape.ErrCollectionNotFound) {
		writeErr(w, r, http.StatusNotFound, i18n.Errorf(i18n.KeyLibraryCollectionNotFound))
		return
	}
	writeErr(w, r, http.StatusInternalServerError, err)
}

// localCollectionCreate makes an empty manual collection.
func (h *handler) localCollectionCreate(w http.ResponseWriter, r *http.Request) {
	st := h.b.LocalLibrary()
	if st == nil {
		writeErr(w, r, http.StatusServiceUnavailable, errLocalDisabled)
		return
	}
	var req struct {
		Name string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Name) == "" {
		writeErr(w, r, http.StatusBadRequest, errors.New("collection name is required"))
		return
	}
	c, err := st.CreateCollection(req.Name)
	if err != nil {
		writeCollectionErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"collection": h.toLocalCollection(c)})
}

// visibleManualCollection loads a manual collection that is visible under the
// request's visibility (unlocked private / adult). Hidden collections answer
// 404 so their name, artwork and counts never leak.
func (h *handler) visibleManualCollection(w http.ResponseWriter, r *http.Request, st LocalLibrary, id int64) (*scrape.Collection, bool) {
	c, err := st.ManualCollection(id, h.vis(r))
	if err != nil {
		writeCollectionErr(w, r, err)
		return nil, false
	}
	if c == nil {
		writeErr(w, r, http.StatusNotFound, i18n.Errorf(i18n.KeyLibraryCollectionNotFound))
		return nil, false
	}
	return c, true
}

// localCollectionRename retitles a manual collection.
func (h *handler) localCollectionRename(w http.ResponseWriter, r *http.Request) {
	st := h.b.LocalLibrary()
	if st == nil {
		writeErr(w, r, http.StatusServiceUnavailable, errLocalDisabled)
		return
	}
	id, ok := manualCollectionID(w, r, "id")
	if !ok {
		return
	}
	if _, ok := h.visibleManualCollection(w, r, st, id); !ok {
		return
	}
	var req struct {
		Name string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Name) == "" {
		writeErr(w, r, http.StatusBadRequest, errors.New("collection name is required"))
		return
	}
	if err := st.RenameCollection(id, req.Name); err != nil {
		writeCollectionErr(w, r, err)
		return
	}
	vis := h.vis(r)
	c, err := st.ManualCollection(id, vis)
	if err != nil || c == nil {
		// The collection was visible a moment ago; fall back to an unfiltered
		// existence lookup if the visibility changed concurrently.
		if unfiltered, uerr := st.ManualCollection(id, scrape.Visibility{IncludePrivate: true, IncludeAdult: true}); uerr == nil && unfiltered != nil {
			unfiltered.Count = 0
			unfiltered.Poster, unfiltered.Backdrop = "", ""
			unfiltered.Year, unfiltered.EndYear = 0, 0
			c = unfiltered
		} else {
			writeCollectionErr(w, r, orNotFound(err))
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"collection": h.toLocalCollection(*c)})
}

// localCollectionDelete removes a manual collection, leaving its movies alone.
func (h *handler) localCollectionDelete(w http.ResponseWriter, r *http.Request) {
	st := h.b.LocalLibrary()
	if st == nil {
		writeErr(w, r, http.StatusServiceUnavailable, errLocalDisabled)
		return
	}
	id, ok := manualCollectionID(w, r, "id")
	if !ok {
		return
	}
	if _, ok := h.visibleManualCollection(w, r, st, id); !ok {
		return
	}
	if err := st.DeleteCollection(id); err != nil {
		writeCollectionErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": id})
}

// localCollectionAdd puts one indexed item into a manual collection.
func (h *handler) localCollectionAdd(w http.ResponseWriter, r *http.Request) {
	st := h.b.LocalLibrary()
	if st == nil {
		writeErr(w, r, http.StatusServiceUnavailable, errLocalDisabled)
		return
	}
	id, ok := manualCollectionID(w, r, "id")
	if !ok {
		return
	}
	if _, ok := h.visibleManualCollection(w, r, st, id); !ok {
		return
	}
	var req struct {
		ItemID int64 `json:"item_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.ItemID <= 0 {
		writeErr(w, r, http.StatusBadRequest, errors.New("item_id is required"))
		return
	}
	if h.localItemLocked(req.ItemID) {
		writePrivateLocked(w, r)
		return
	}
	if err := st.AddToCollection(id, req.ItemID); err != nil {
		writeCollectionErr(w, r, err)
		return
	}
	h.writeCollectionWithItems(w, r, st, id, http.StatusOK)
}

// localCollectionRemove takes one item out of a manual collection.
func (h *handler) localCollectionRemove(w http.ResponseWriter, r *http.Request) {
	st := h.b.LocalLibrary()
	if st == nil {
		writeErr(w, r, http.StatusServiceUnavailable, errLocalDisabled)
		return
	}
	id, ok := manualCollectionID(w, r, "id")
	if !ok {
		return
	}
	if _, ok := h.visibleManualCollection(w, r, st, id); !ok {
		return
	}
	itemID, err := strconv.ParseInt(r.PathValue("item"), 10, 64)
	if err != nil || itemID <= 0 {
		writeErr(w, r, http.StatusBadRequest, i18n.Errorf(i18n.KeyLibraryInvalidItemID))
		return
	}
	if h.localItemLocked(itemID) {
		writePrivateLocked(w, r)
		return
	}
	if err := st.RemoveFromCollection(id, itemID); err != nil {
		writeCollectionErr(w, r, err)
		return
	}
	h.writeCollectionWithItems(w, r, st, id, http.StatusOK)
}

// writeCollectionWithItems answers with the collection and its current members,
// which is what the page renders after an edit. Existence is checked without
// visibility (the edit already succeeded), while the returned metadata, count
// and items only describe members visible under the request's visibility.
func (h *handler) writeCollectionWithItems(w http.ResponseWriter, r *http.Request, st LocalLibrary, id int64, status int) {
	vis := h.vis(r)
	exists, err := st.ManualCollection(id, scrape.Visibility{IncludePrivate: true, IncludeAdult: true})
	if err != nil {
		writeCollectionErr(w, r, err)
		return
	}
	if exists == nil {
		writeCollectionErr(w, r, scrape.ErrCollectionNotFound)
		return
	}
	c, err := st.ManualCollection(id, vis)
	if err != nil {
		writeCollectionErr(w, r, err)
		return
	}
	if c == nil {
		// Removing the last visible member from a mixed collection leaves a
		// collection that is hidden but still exists: report the edit success
		// with an empty visible summary instead of a misleading 404.
		c = &scrape.Collection{ID: exists.ID, Name: exists.Name}
	}
	items, err := st.ManualCollectionItems(id)
	if err != nil {
		writeCollectionErr(w, r, err)
		return
	}
	items = filterVisible(items, vis)
	out := make([]localItem, 0, len(items))
	for _, it := range items {
		out = append(out, h.toLocalItem(it))
	}
	c.Count = len(items)
	out = h.decorateUserRatings(st, out)
	writeJSON(w, status, map[string]any{
		"collection": h.toLocalCollection(*c),
		"items":      nonNil(out),
		"editable":   true,
	})
}

func orNotFound(err error) error {
	if err == nil {
		return scrape.ErrCollectionNotFound
	}
	return err
}

// decorateWatch fills play state on list items: movies/episodes from their
// saved progress, series from "all episodes finished". Without it the hover
// buttons could not tell watched items from unwatched ones.
func (h *handler) decorateWatch(st LocalLibrary, items []localItem) []localItem {
	var ids []int64
	keysByLib := map[int64][]string{}
	for i := range items {
		if items[i].WatchlogOnly {
			continue
		}
		switch items[i].Type {
		case "Movie", "Episode":
			ids = append(ids, items[i].ID)
		case "Series":
			if items[i].SeriesKey != "" {
				keysByLib[items[i].LibraryID] = append(keysByLib[items[i].LibraryID], items[i].SeriesKey)
			}
		}
	}
	if len(ids) > 0 {
		if m, err := st.ProgressBatch(ids); err == nil {
			for i := range items {
				w, ok := m[items[i].ID]
				if !ok {
					continue
				}
				// Watched items with no rewatch progress (position 0) have no
				// progress bar; rewatch progress is shown alongside the mark.
				if w.Position > 0 && (w.Duration <= 0 || w.Position < w.Duration*0.95) {
					items[i].Position, items[i].Duration = w.Position, w.Duration
					if w.Duration > 0 {
						items[i].Progress = w.Position / w.Duration * 100
					}
				}
				items[i].Played = w.Played()
			}
		}
	}
	for lib, keys := range keysByLib {
		m, err := st.SeriesPlayed(lib, keys)
		if err != nil {
			continue
		}
		for i := range items {
			if items[i].Type != "Series" {
				continue
			}
			if played, ok := m[items[i].SeriesKey]; ok {
				items[i].Played = played
			}
		}
	}
	return items
}

// decorateUserRatings fills the user's personal rating on local items. It is
// kept apart from the TMDB Rating so cards and the detail page can show both.
// Collection pseudo items are skipped: their ids live in a separate space.
func (h *handler) decorateUserRatings(st LocalLibrary, items []localItem) []localItem {
	if batch, ok := st.(interface {
		UserRatings([]int64) (map[int64]int, error)
	}); ok {
		ids := make([]int64, 0, len(items))
		for i := range items {
			if items[i].ID > 0 && items[i].Type != "Collection" {
				ids = append(ids, items[i].ID)
			}
		}
		if len(ids) > 0 {
			if m, err := batch.UserRatings(ids); err == nil {
				for i := range items {
					if items[i].Type == "Collection" {
						continue
					}
					if r := m[items[i].ID]; r > 0 {
						items[i].UserRating = r
					}
				}
			}
		}
		return items
	}
	for i := range items {
		if items[i].ID <= 0 || items[i].Type == "Collection" {
			continue
		}
		if r, err := st.UserRating(items[i].ID); err == nil && r > 0 {
			items[i].UserRating = r
		}
	}
	return items
}

// localWatched marks a movie/episode/series watched or clears its progress.
func (h *handler) localWatched(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID      int64 `json:"id"`
		Watched bool  `json:"watched"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.ID <= 0 {
		writeErr(w, r, http.StatusBadRequest, i18n.Errorf(i18n.KeyLibraryInvalidItemID))
		return
	}
	if h.localItemLocked(req.ID) {
		writePrivateLocked(w, r)
		return
	}
	if err := h.b.LocalWatched(req.ID, req.Watched); err != nil {
		writeErr(w, r, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": req.ID, "watched": req.Watched})
}

// localClearProgress forgets playback progress for one item without changing
// its watched flag, so "remove from continue watching" keeps watched history.
func (h *handler) localClearProgress(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID int64 `json:"id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.ID <= 0 {
		writeErr(w, r, http.StatusBadRequest, i18n.Errorf(i18n.KeyLibraryInvalidItemID))
		return
	}
	if h.localItemLocked(req.ID) {
		writePrivateLocked(w, r)
		return
	}
	if err := h.b.LocalClearProgress(req.ID); err != nil {
		writeErr(w, r, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": req.ID})
}

// localFavorite toggles the favorite flag of one item. It goes through the
// backend (not the store directly) so the daemon can publish a library event
// and every connected shell refreshes the card/detail state.
func (h *handler) localFavorite(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID       int64 `json:"id"`
		Favorite bool  `json:"favorite"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.ID <= 0 {
		writeErr(w, r, http.StatusBadRequest, i18n.Errorf(i18n.KeyLibraryInvalidItemID))
		return
	}
	if h.localItemLocked(req.ID) {
		writePrivateLocked(w, r)
		return
	}
	if err := h.b.LocalFavorite(req.ID, req.Favorite); err != nil {
		writeErr(w, r, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": req.ID, "favorite": req.Favorite})
}

// localItemQuery parses the listing parameters shared by the grid and the
// random picker.
func localItemQuery(r *http.Request) scrape.Query {
	q := r.URL.Query()
	kind := scrape.KindMovie
	switch q.Get("kind") {
	case "series", "tv":
		kind = scrape.KindSeries
	case "all":
		kind = scrape.KindAny
	}
	sortBy := scrape.SortTitle
	switch q.Get("sort") {
	case "updated":
		sortBy = scrape.SortUpdated
	case "year":
		sortBy = scrape.SortYear
	case "rating":
		sortBy = scrape.SortRating
	case "runtime":
		sortBy = scrape.SortRuntime
	case "lastplayed":
		sortBy = scrape.SortLastPlayed
	}
	start, _ := strconv.Atoi(q.Get("start"))
	limit, _ := strconv.Atoi(q.Get("limit"))
	libID, _ := strconv.ParseInt(q.Get("library"), 10, 64)
	yearFrom, _ := strconv.Atoi(q.Get("year_from"))
	yearTo, _ := strconv.Atoi(q.Get("year_to"))
	ratingMin, _ := strconv.ParseFloat(q.Get("rating_min"), 64)
	favorite := q.Get("favorite") == "1" || q.Get("favorite") == "true"
	// watch is the browse-page spelling of the play filter; play is the older
	// key. Both accept unplayed|progress|played.
	play := q.Get("play")
	if play == "" {
		switch q.Get("watch") {
		case "unwatched":
			play = "unplayed"
		case "inprogress":
			play = "progress"
		case "watched":
			play = "played"
		}
	}
	return scrape.Query{
		Kind: kind, Search: strings.TrimSpace(q.Get("search")), Genre: q.Get("genre"), Sort: sortBy,
		Dir:   q.Get("dir"),
		Start: start, Limit: limit, LibraryID: libID,
		Favorite: favorite, YearFrom: yearFrom, YearTo: yearTo, RatingMin: ratingMin,
		PlayStatus: play, Certification: q.Get("certification"),
	}
}

// sourceFilter resolves a ?source_id= parameter to the libraries that belong
// to that source. ok is false when the request has no source filter.
func (h *handler) sourceFilter(r *http.Request) (libs []int64, ok bool) {
	raw := strings.TrimSpace(r.URL.Query().Get("source_id"))
	if raw == "" {
		return nil, false
	}
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return []int64{}, true
	}
	all, err := h.b.Libraries()
	if err != nil {
		return []int64{}, true
	}
	for _, lib := range all {
		if lib.SourceID == id {
			libs = append(libs, lib.ID)
		}
	}
	if libs == nil {
		libs = []int64{}
	}
	return libs, true
}

// decorateSource fills source_id/source_name on listed items from their
// library's configured media source.
func (h *handler) decorateSource(items []localItem) {
	libs, err := h.b.Libraries()
	if err != nil {
		return
	}
	srcs, err := h.b.MediaSources()
	if err != nil {
		return
	}
	names := map[int64]string{}
	for _, s := range srcs {
		names[s.ID] = s.Name
	}
	libSource := map[int64]int64{}
	for _, l := range libs {
		libSource[l.ID] = l.SourceID
	}
	for i := range items {
		sid := libSource[items[i].LibraryID]
		items[i].SourceID = sid
		items[i].SourceName = names[sid]
	}
}

func (h *handler) localItems(w http.ResponseWriter, r *http.Request) {
	st := h.b.LocalLibrary()
	if st == nil {
		writeErr(w, r, http.StatusServiceUnavailable, errLocalDisabled)
		return
	}
	q := localItemQuery(r)
	q.Visibility = h.vis(r)
	sourceFiltered := false
	if libs, ok := h.sourceFilter(r); ok {
		q.LibraryIDs = libs
		sourceFiltered = true
	}
	items, total, err := st.ListItems(q)
	if err != nil {
		writeErr(w, r, http.StatusInternalServerError, err)
		return
	}
	out := make([]localItem, 0, len(items))
	for _, it := range items {
		out = append(out, h.toLocalItem(it))
	}
	h.decorateSource(out)
	out = h.decorateUserRatings(st, h.decorateWatch(st, out))
	out = h.decorateExternalWatch(out)
	if !sourceFiltered && virtualWatchlogEligible(q) {
		virtual := h.watchlogVirtualItems(q)
		if len(virtual) > 0 {
			start := q.Start
			if start < 0 {
				start = 0
			}
			limit := q.Limit
			if limit <= 0 {
				limit = 60
			}
			if limit > 500 {
				limit = 500
			}
			// Virtual watch-log cards are appended after all local matches.
			// Compute where this page starts inside the virtual tail; local
			// items were already returned for [start, start+len(out)).
			virtualStart := start + len(out) - total
			if virtualStart < 0 {
				virtualStart = 0
			}
			if remaining := limit - len(out); remaining > 0 && virtualStart < len(virtual) {
				end := virtualStart + remaining
				if end > len(virtual) {
					end = len(virtual)
				}
				out = append(out, virtual[virtualStart:end]...)
			}
			total += len(virtual)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out, "total": total})
}

func (h *handler) localItemByID(w http.ResponseWriter, r *http.Request) {
	st := h.b.LocalLibrary()
	if st == nil {
		writeErr(w, r, http.StatusServiceUnavailable, errLocalDisabled)
		return
	}
	// First use of the detail page's track selector: fetch the pinned ffprobe
	// in the background when it is not installed yet.
	go EnsureFFprobe(h.log)
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeErr(w, r, http.StatusBadRequest, i18n.Errorf(i18n.KeyLibraryInvalidItemID))
		return
	}
	it, err := st.GetItem(id)
	if err != nil {
		writeErr(w, r, http.StatusNotFound, err)
		return
	}
	if h.privateLocked(it) {
		writeErr(w, r, http.StatusNotFound, i18n.Errorf(i18n.KeyLibraryNotFound))
		return
	}
	// The detail hero mirrors the home billboard: a movie uses its own
	// progress, a series uses the most recently watched unfinished episode.
	d := h.toLocalItem(*it)
	d.Paths = it.Paths
	h.decorateSource([]localItem{d})
	// decorateSource works on a slice copy; fill the source fields directly.
	if libs, lerr := h.b.Libraries(); lerr == nil {
		for _, l := range libs {
			if l.ID == it.LibraryID {
				d.SourceID = l.SourceID
				if l.SourceID > 0 {
					if srcs, serr := h.b.MediaSources(); serr == nil {
						for _, s := range srcs {
							if s.ID == l.SourceID {
								d.SourceName = s.Name
							}
						}
					}
				}
			}
		}
	}
	// A movie that is the only one held from its TMDB franchise is shown as a
	// plain movie: no "合集：..." link, because the collection page would hold
	// nothing but that same movie. The stored fields stay intact, so the
	// collection appears as soon as a second film is added.
	if d.CollectionID > 0 {
		if c, err := st.Collection(d.CollectionID, h.vis(r)); err != nil || c == nil {
			d.CollectionID, d.CollectionName = 0, ""
		}
	}
	switch it.Kind {
	case scrape.KindMovie, scrape.KindEpisode:
		if m, err := st.ProgressBatch([]int64{it.ID}); err == nil {
			if w, ok := m[it.ID]; ok {
				d.Played = w.Played()
				if w.Position > 0 && (w.Duration <= 0 || w.Position < w.Duration*0.95) {
					d.Position, d.Duration = w.Position, w.Duration
				}
			}
		}
	case scrape.KindSeries:
		if m, err := st.SeriesPlayed(it.LibraryID, []string{it.Key}); err == nil {
			d.Played = m[it.Key]
		}
		if ep, pos, dur, ok, err := st.ResumeEpisode(it.LibraryID, it.Key); err == nil && ok && (!ep.Private || h.vis(r).IncludePrivate) {
			d.Position, d.Duration = pos, dur
		}
	}
	if it.Kind == scrape.KindEpisode {
		// The episode detail page borrows the parent series' art and name.
		if it.SeriesKey != "" {
			if ser, err := st.ItemByKey(scrape.KindSeries, it.SeriesKey); err == nil && ser != nil {
				d.SeriesID = ser.ID
				d.SeriesName = cleanDisplayName(ser.Title)
				if d.BackdropURL == "" {
					d.BackdropURL = h.localImageURL(ser.Backdrop, "w1280")
				}
				if d.LogoURL == "" {
					d.LogoURL = h.localImageURL(ser.Logo, "w500")
				}
			}
		}
	}
	// The detail hero and page background are full-bleed; the card sizes used
	// for lists look soft there (Emby serves these at the requested size).
	switch it.Kind {
	case scrape.KindMovie, scrape.KindSeries:
		if it.Poster != "" {
			d.PrimaryURL = h.localImageURL(it.Poster, "w500")
		}
		if it.Backdrop != "" {
			d.BackdropURL = h.localImageURL(it.Backdrop, "w1280")
		}
		if it.Logo != "" {
			d.LogoURL = h.localImageURL(it.Logo, "w500")
		}
	case scrape.KindEpisode:
		if it.Poster != "" {
			d.PrimaryURL = h.localImageURL(it.Poster, "w300")
		}
		if it.Backdrop != "" {
			d.BackdropURL = h.localImageURL(it.Backdrop, "w1280")
		}
		if it.Logo != "" {
			d.LogoURL = h.localImageURL(it.Logo, "w500")
		}
	}
	settings := h.b.LocalSettings()
	ambient := settings.Ambient
	if ambient == "" {
		ambient = "follow"
	}
	if (it.Kind == scrape.KindMovie || it.Kind == scrape.KindSeries) && len(it.People) > 0 {
		d.People = make([]localPerson, 0, len(it.People))
		for _, p := range it.People {
			d.People = append(d.People, localPerson{Name: p.Name, Role: p.Role, ProfileURL: h.localImageURL(p.Profile, "w185")})
		}
	}
	switch it.Kind {
	case scrape.KindMovie, scrape.KindSeries:
		d = h.decorateExternalWatch([]localItem{d})[0]
	case scrape.KindEpisode:
		// An episode inherits the watch-log badge from its series.
		if it.SeriesKey != "" {
			if ser, serr := st.ItemByKey(scrape.KindSeries, it.SeriesKey); serr == nil && ser != nil {
				tmp := h.decorateExternalWatch([]localItem{{
					Type: "Series", TMDBID: ser.TMDBID, rawTitle: ser.Title, Year: ser.Year,
				}})[0]
				if tmp.WatchedExternally {
					d.WatchedExternally = true
					d.ExternalWatchID = tmp.ExternalWatchID
					d.ExternalWatchedAt = tmp.ExternalWatchedAt
					d.ExternalVenue = tmp.ExternalVenue
				}
			}
		}
	}
	doc := map[string]any{"item": d, "ambient": ambient, "top_fade": settings.TopFade}
	if it.Kind == scrape.KindSeries {
		// Episodes are read by series key across libraries: a show's seasons
		// may live in different roots and are merged into one series row.
		eps, _, err := st.ListItems(scrape.Query{Kind: scrape.KindEpisode, SeriesKey: it.SeriesKey, Sort: scrape.SortSeasonEp, Limit: 5000, Visibility: h.vis(r)})
		if err != nil {
			writeErr(w, r, http.StatusInternalServerError, err)
			return
		}
		out := make([]localItem, 0, len(eps))
		epIDs := make([]int64, 0, len(eps))
		for _, ep := range eps {
			out = append(out, h.toLocalItem(ep))
			epIDs = append(epIDs, ep.ID)
		}
		if progress, perr := st.ProgressBatch(epIDs); perr == nil {
			for i := range out {
				w, ok := progress[out[i].ID]
				if !ok {
					continue
				}
				if w.Position > 0 && (w.Duration <= 0 || w.Position < w.Duration*0.95) {
					out[i].Position, out[i].Duration = w.Position, w.Duration
					if w.Duration > 0 {
						out[i].Progress = w.Position / w.Duration * 100
					}
				}
				out[i].Played = w.Played()
			}
		}
		doc["episodes"] = h.decorateUserRatings(st, out)
	}
	d = h.decorateUserRatings(st, []localItem{d})[0]
	doc["item"] = d
	writeJSON(w, http.StatusOK, doc)
}

// parseSearchKinds turns the search bar's `kind=movie,series` into store kinds.
// Unknown values are dropped; an empty result means "no filter".
func parseSearchKinds(raw string) []scrape.Kind {
	var out []scrape.Kind
	for _, part := range strings.Split(raw, ",") {
		switch kind := scrape.Kind(strings.TrimSpace(part)); kind {
		case scrape.KindMovie, scrape.KindSeries, scrape.KindEpisode:
			out = append(out, kind)
		}
	}
	return out
}

func (h *handler) localSearch(w http.ResponseWriter, r *http.Request) {
	st := h.b.LocalLibrary()
	if st == nil {
		writeErr(w, r, http.StatusServiceUnavailable, errLocalDisabled)
		return
	}
	term := strings.TrimSpace(r.URL.Query().Get("q"))
	if term == "" {
		writeJSON(w, http.StatusOK, map[string]any{"items": []localItem{}, "total": 0})
		return
	}
	// `by=person` searches cast and crew instead of titles.
	byPerson := r.URL.Query().Get("by") == "person"
	// `kind` is the type filter from the search bar (comma separated). Without
	// it the call keeps its old behaviour: everything for a title search, and
	// only movies/series for a person, because listing every episode a person
	// appeared in buries the titles they are known for.
	kinds := parseSearchKinds(r.URL.Query().Get("kind"))
	if len(kinds) == 0 {
		kinds = []scrape.Kind{scrape.KindMovie, scrape.KindSeries, scrape.KindEpisode}
		if byPerson {
			kinds = []scrape.Kind{scrape.KindMovie, scrape.KindSeries}
		}
	}
	filterLibs, hasFilter := h.sourceFilter(r)
	out := make([]localItem, 0)
	vis := h.vis(r)
	for _, kind := range kinds {
		q := scrape.Query{Kind: kind, Limit: 30, Sort: scrape.SortTitle, Visibility: vis}
		if hasFilter {
			q.LibraryIDs = filterLibs
		}
		if byPerson {
			q.Person = term
			q.Limit = 60
		} else {
			q.Search = term
		}
		items, _, err := st.ListItems(q)
		if err != nil {
			writeErr(w, r, http.StatusInternalServerError, err)
			return
		}
		for _, it := range items {
			out = append(out, h.toLocalItem(it))
		}
	}
	h.decorateSource(out)
	out = h.decorateUserRatings(st, h.decorateWatch(st, out))
	writeJSON(w, http.StatusOK, map[string]any{"items": out, "total": len(out)})
}

// localSplit detaches one file from a multi-version movie so a wrong merge can
// be corrected and the file identified separately.
func (h *handler) localSplit(w http.ResponseWriter, r *http.Request) {
	st := h.b.LocalLibrary()
	if st == nil {
		writeErr(w, r, http.StatusServiceUnavailable, errLocalDisabled)
		return
	}
	var req struct {
		ID   int64  `json:"id"`
		Path string `json:"path"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.ID == 0 || req.Path == "" {
		writeErr(w, r, http.StatusBadRequest, fmt.Errorf("split needs id and path"))
		return
	}
	if h.localItemLocked(req.ID) {
		writePrivateLocked(w, r)
		return
	}
	it, err := st.SplitItem(req.ID, req.Path)
	if err != nil {
		writeErr(w, r, http.StatusUnprocessableEntity, err)
		return
	}
	writeJSON(w, http.StatusOK, h.decorateUserRatings(st, []localItem{h.toLocalItem(*it)})[0])
}

// localCombine merges several local movie or episode rows into one
// multi-version item.
func (h *handler) localCombine(w http.ResponseWriter, r *http.Request) {
	st := h.b.LocalLibrary()
	if st == nil {
		writeErr(w, r, http.StatusServiceUnavailable, errLocalDisabled)
		return
	}
	var req struct {
		IDs []int64 `json:"ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.IDs) < 2 {
		writeErr(w, r, http.StatusBadRequest, fmt.Errorf("combine needs at least two ids"))
		return
	}
	for _, id := range req.IDs {
		if h.localItemLocked(id) {
			writePrivateLocked(w, r)
			return
		}
	}
	it, err := st.CombineItems(req.IDs)
	if err != nil {
		writeErr(w, r, http.StatusUnprocessableEntity, err)
		return
	}
	writeJSON(w, http.StatusOK, h.decorateUserRatings(st, []localItem{h.toLocalItem(*it)})[0])
}

// localItemChoice is one TMDB image the user can pick, already proxied.
type localItemChoice struct {
	Path string `json:"path"`
	URL  string `json:"url"`
}

// localItemChoices is the edit-images dialog payload.
type localItemChoices struct {
	Posters   []localItemChoice `json:"posters"`
	Backdrops []localItemChoice `json:"backdrops"`
	Poster    string            `json:"poster,omitempty"`   // current TMDB path
	Backdrop  string            `json:"backdrop,omitempty"` // current TMDB path
}

// localItemImages lists the poster/backdrop candidates of a matched item.
func (h *handler) localItemImages(w http.ResponseWriter, r *http.Request) {
	st := h.b.LocalLibrary()
	if st == nil {
		writeErr(w, r, http.StatusServiceUnavailable, errLocalDisabled)
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeErr(w, r, http.StatusBadRequest, errInvalidID)
		return
	}
	it, err := st.GetItem(id)
	if err != nil {
		writeErr(w, r, http.StatusNotFound, err)
		return
	}
	if h.privateLocked(it) {
		writeErr(w, r, http.StatusNotFound, i18n.Errorf(i18n.KeyLibraryNotFound))
		return
	}
	if it.Kind == scrape.KindEpisode {
		var series *scrape.Item
		if it.SeriesKey != "" {
			series, err = st.ItemByKey(scrape.KindSeries, it.SeriesKey)
			if err != nil {
				writeErr(w, r, http.StatusInternalServerError, err)
				return
			}
		}
		if series == nil || series.TMDBID <= 0 {
			writeErrCode(w, r, http.StatusUnprocessableEntity, "not_matched", i18n.Errorf(i18n.KeyLibraryImagesNotMatched))
			return
		}
	} else if it.TMDBID <= 0 {
		writeErrCode(w, r, http.StatusUnprocessableEntity, "not_matched", i18n.Errorf(i18n.KeyLibraryImagesNotMatched))
		return
	}
	posters, backdrops, err := h.b.LocalItemImages(r.Context(), id)
	if err != nil {
		writeErr(w, r, http.StatusUnprocessableEntity, err)
		return
	}
	choices := localItemChoices{Poster: it.Poster, Backdrop: it.Backdrop}
	for _, path := range posters {
		choices.Posters = append(choices.Posters, localItemChoice{
			Path: path,
			URL:  h.localImageURL(path, "w342"),
		})
	}
	for _, path := range backdrops {
		choices.Backdrops = append(choices.Backdrops, localItemChoice{
			Path: path,
			URL:  h.localImageURL(path, "w780"),
		})
	}
	writeJSON(w, http.StatusOK, choices)
}

// localItemDelete removes a local item from the library index (a series also
// removes its episodes). The media files themselves are left untouched.
func (h *handler) localItemDelete(w http.ResponseWriter, r *http.Request) {
	st := h.b.LocalLibrary()
	if st == nil {
		writeErr(w, r, http.StatusServiceUnavailable, errLocalDisabled)
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeErr(w, r, http.StatusBadRequest, errInvalidID)
		return
	}
	if h.localItemLocked(id) {
		writePrivateLocked(w, r)
		return
	}
	if err := h.b.DeleteLocalItem(id); err != nil {
		writeErr(w, r, http.StatusUnprocessableEntity, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "deleted", "id": id})
}

// localItemMetadata saves all user-editable metadata fields of a local item.
func (h *handler) localItemMetadata(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID      int64   `json:"id"`
		Title   string  `json:"title"`
		Year    int     `json:"year"`
		EndYear int     `json:"end_year"`
		Status  string  `json:"status"`
		Rating  float64 `json:"rating"`
		// UserRating: omitted/null leaves the personal rating untouched, 0
		// clears it and 1..10 sets it. Range checks live in the backend.
		UserRating    *int            `json:"user_rating"`
		Runtime       int             `json:"runtime"`
		Certification string          `json:"certification"`
		Overview      string          `json:"overview"`
		TMDBID        int64           `json:"tmdb_id"`
		Genres        []string        `json:"genres"`
		People        []scrape.Person `json:"people"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.ID <= 0 {
		writeErr(w, r, http.StatusBadRequest, errInvalidID)
		return
	}
	if h.localItemLocked(req.ID) {
		writePrivateLocked(w, r)
		return
	}
	title := strings.TrimSpace(req.Title)
	if title == "" {
		writeErr(w, r, http.StatusBadRequest, fmt.Errorf("title is required"))
		return
	}
	if req.Year < 0 || req.Year > 3000 || req.EndYear < 0 || req.EndYear > 3000 {
		writeErr(w, r, http.StatusBadRequest, fmt.Errorf("invalid year"))
		return
	}
	if req.Rating < 0 || req.Rating > 10 {
		writeErr(w, r, http.StatusBadRequest, fmt.Errorf("rating must be between 0 and 10"))
		return
	}
	if req.Runtime < 0 || req.Runtime > 100000 {
		writeErr(w, r, http.StatusBadRequest, fmt.Errorf("invalid runtime"))
		return
	}
	if req.TMDBID < 0 {
		writeErr(w, r, http.StatusBadRequest, fmt.Errorf("invalid TMDB id"))
		return
	}
	genres := make([]string, 0, len(req.Genres))
	seen := map[string]bool{}
	for _, g := range req.Genres {
		g = strings.TrimSpace(g)
		if g == "" || seen[g] {
			continue
		}
		seen[g] = true
		genres = append(genres, g)
	}
	people := make([]scrape.Person, 0, len(req.People))
	for _, p := range req.People {
		p.Name = strings.TrimSpace(p.Name)
		p.Role = strings.TrimSpace(p.Role)
		if p.Name == "" {
			continue
		}
		people = append(people, scrape.Person{Name: p.Name, Role: p.Role})
	}
	meta := scrape.ItemMetadata{
		Title: title, Year: req.Year, EndYear: req.EndYear,
		Status: strings.TrimSpace(req.Status), Overview: strings.TrimSpace(req.Overview),
		Rating: req.Rating, UserRating: req.UserRating, Runtime: req.Runtime,
		Certification: strings.TrimSpace(req.Certification), TMDBID: req.TMDBID,
		Genres: genres, People: people,
	}
	if err := h.b.EditLocalItem(req.ID, meta); err != nil {
		writeErr(w, r, http.StatusUnprocessableEntity, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// localItemImagesSave writes the chosen poster/backdrop TMDB paths.
func (h *handler) localItemImagesSave(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID       int64  `json:"id"`
		Poster   string `json:"poster"`
		Backdrop string `json:"backdrop"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.ID <= 0 {
		writeErr(w, r, http.StatusBadRequest, errInvalidID)
		return
	}
	if h.localItemLocked(req.ID) {
		writePrivateLocked(w, r)
		return
	}
	for _, path := range []string{req.Poster, req.Backdrop} {
		if path == "" {
			continue
		}
		if !localImagePath.MatchString(path) || strings.Contains(path, "..") {
			writeErr(w, r, http.StatusBadRequest, i18n.Errorf(i18n.KeyLibraryInvalidImage))
			return
		}
	}
	if err := h.b.SetLocalItemImages(req.ID, req.Poster, req.Backdrop); err != nil {
		writeErr(w, r, http.StatusUnprocessableEntity, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// browsePrefsKey stores the listing sort in the SQLite settings table so it
// survives daemon and UI restarts.
const browsePrefsKey = "browse.sort"
const hdrPassthroughPrefKey = "playback.hdr_passthrough"

func validBrowseSort(sort string) bool {
	switch sort {
	case "title", "updated", "year", "rating", "runtime", "lastplayed":
		return true
	}
	return false
}

// localPrefs returns the persisted movie/TV list preferences.
func (h *handler) localPrefs(w http.ResponseWriter, r *http.Request) {
	st := h.b.LocalLibrary()
	if st == nil {
		writeErr(w, r, http.StatusServiceUnavailable, errLocalDisabled)
		return
	}
	settings, err := st.Settings()
	if err != nil {
		writeErr(w, r, http.StatusInternalServerError, err)
		return
	}
	sort := settings[browsePrefsKey]
	if !validBrowseSort(sort) {
		sort = "title"
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"sort":            sort,
		"hdr_passthrough": settings[hdrPassthroughPrefKey] == "true",
	})
}

// localPrefsSave persists the movie/TV list sort.
func (h *handler) localPrefsSave(w http.ResponseWriter, r *http.Request) {
	st := h.b.LocalLibrary()
	if st == nil {
		writeErr(w, r, http.StatusServiceUnavailable, errLocalDisabled)
		return
	}
	var req struct {
		Sort           string `json:"sort"`
		HdrPassthrough *bool  `json:"hdr_passthrough"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, r, http.StatusBadRequest, fmt.Errorf("invalid request: %w", err))
		return
	}
	updates := map[string]string{}
	if req.Sort != "" {
		if !validBrowseSort(req.Sort) {
			writeErr(w, r, http.StatusBadRequest, fmt.Errorf("invalid sort %q", req.Sort))
			return
		}
		updates[browsePrefsKey] = req.Sort
	}
	if req.HdrPassthrough != nil {
		updates[hdrPassthroughPrefKey] = strconv.FormatBool(*req.HdrPassthrough)
	}
	if len(updates) == 0 {
		writeErr(w, r, http.StatusBadRequest, fmt.Errorf("no preference supplied"))
		return
	}
	if err := st.SetSettings(updates); err != nil {
		writeErr(w, r, http.StatusInternalServerError, err)
		return
	}
	settings, _ := st.Settings()
	sort := settings[browsePrefsKey]
	if !validBrowseSort(sort) {
		sort = "title"
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"sort":            sort,
		"hdr_passthrough": settings[hdrPassthroughPrefKey] == "true",
	})
}

// localRandom returns one item matching the current filters, for shuffle.
func (h *handler) localRandom(w http.ResponseWriter, r *http.Request) {
	st := h.b.LocalLibrary()
	if st == nil {
		writeErr(w, r, http.StatusServiceUnavailable, errLocalDisabled)
		return
	}
	q := localItemQuery(r)
	q.Visibility = h.vis(r)
	it, err := st.RandomItem(q)
	if err != nil {
		writeErr(w, r, http.StatusInternalServerError, err)
		return
	}
	if it == nil {
		writeErr(w, r, http.StatusNotFound, i18n.Errorf(i18n.KeyLibraryNotFound))
		return
	}
	// Decorate the pick with its saved progress so shuffle resumes playback.
	doc := h.toLocalItem(*it)
	doc = h.decorateUserRatings(st, h.decorateWatch(st, []localItem{doc}))[0]
	writeJSON(w, http.StatusOK, doc)
}

// localCertifications lists the distinct certifications for the filter menu.
func (h *handler) localCertifications(w http.ResponseWriter, r *http.Request) {
	st := h.b.LocalLibrary()
	if st == nil {
		writeErr(w, r, http.StatusServiceUnavailable, errLocalDisabled)
		return
	}
	kind := scrape.KindMovie
	if q := r.URL.Query().Get("kind"); q == "series" || q == "tv" {
		kind = scrape.KindSeries
	}
	certs, err := st.Certifications(0, kind, h.vis(r))
	if err != nil {
		writeErr(w, r, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"certifications": nonNil(certs)})
}

func (h *handler) localPlay(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID         int64  `json:"id"`
		FromStart  bool   `json:"from_start"`
		FromHere   bool   `json:"from_here"`
		PlaylistID int64  `json:"playlist_id"`
		Path       string `json:"path"`
		Audio      int    `json:"audio"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.ID <= 0 {
		writeErr(w, r, http.StatusBadRequest, errInvalidID)
		return
	}
	if h.localItemLocked(req.ID) {
		writePrivateLocked(w, r)
		return
	}
	if err := h.b.LocalPlay(req.ID, LocalPlayOptions{
		FromStart: req.FromStart, FromHere: req.FromHere, PlaylistID: req.PlaylistID,
		Path: req.Path, Audio: req.Audio,
	}); err != nil {
		// Playback failures are actionable (player not configured, no file,
		// ...), not server errors; answer 422 so the shell shows the message.
		writeErr(w, r, http.StatusUnprocessableEntity, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "playing"})
}

// localPlaystate drives local-library playback: pause/resume, stop and seek.
// The shell receives the new state through the now_playing event.
func (h *handler) localPlaystate(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Command  string  `json:"command"`
		Position float64 `json:"position"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, r, http.StatusBadRequest, fmt.Errorf("invalid request: %w", err))
		return
	}
	switch req.Command {
	case "PlayPause", "Pause", "Resume", "Stop", "Seek":
	default:
		writeErr(w, r, http.StatusBadRequest, fmt.Errorf("unsupported command %q", req.Command))
		return
	}
	if err := h.b.LocalPlaystate(req.Command, req.Position); err != nil {
		if errors.Is(err, ErrBuiltinControlled) {
			writePlaybackErr(w, r, err)
			return
		}
		writeErr(w, r, http.StatusServiceUnavailable, err)
		return
	}
	writeJSON(w, http.StatusOK, h.b.Status(reqLang(r)))
}

func (h *handler) localStop(w http.ResponseWriter, r *http.Request) {
	_ = h.b.LocalStop()
	writeJSON(w, http.StatusOK, map[string]string{"status": "stopped"})
}

var (
	localImageSize = regexp.MustCompile(`^(original|w[0-9]{2,4}|h[0-9]{2,4})$`)
	localImagePath = regexp.MustCompile(`^/[A-Za-z0-9._/-]+\.(jpg|jpeg|png|webp)$`)

	localImageMu      sync.Mutex
	localImageClients = map[string]*http.Client{}
)

// maxLocalImageBytes caps one proxied image body.
const maxLocalImageBytes = 20 << 20

// isHTTPImageURL reports whether raw is an absolute http(s) URL safe to proxy
// directly. Adult metadata providers return absolute cover/fanart URLs, while
// TMDB paths stay relative and are resolved against LocalImageBase.
func isHTTPImageURL(raw string) bool {
	if raw == "" || len(raw) > 4096 {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil {
		return false
	}
	scheme := strings.ToLower(u.Scheme)
	return scheme == "http" || scheme == "https"
}

// localImageClient returns an HTTP client following the scraper proxy
// settings, cached per mode/address so image thumbnails work without direct
// access to TMDB's image host.
func (h *handler) localImageClient() *http.Client {
	s := h.b.ScrapeSettings()
	key := s.ProxyMode + "|" + s.ProxyURL
	localImageMu.Lock()
	defer localImageMu.Unlock()
	if c, ok := localImageClients[key]; ok {
		return c
	}
	fn, err := scrape.NewProxyFunc(scrape.ProxyConfig{Mode: s.ProxyMode, URL: s.ProxyURL})
	if err != nil {
		fn = http.ProxyFromEnvironment
	}
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.Proxy = fn
	c := &http.Client{
		Timeout:   20 * time.Second,
		Transport: tr,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("too many redirects")
			}
			if scheme := strings.ToLower(req.URL.Scheme); scheme != "http" && scheme != "https" {
				return errors.New("unsupported redirect scheme")
			}
			return nil
		},
	}
	localImageClients[key] = c
	return c
}

// localImage proxies a TMDB image through the configured image base (works
// with the same mirror/proxy as the scraper). An absolute http(s) URL (adult
// provider artwork) is proxied as-is; any other scheme is rejected and no
// local file path is ever read.
func (h *handler) localImage(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Query().Get("path")
	size := r.URL.Query().Get("size")
	if !localImageSize.MatchString(size) {
		writeErr(w, r, http.StatusBadRequest, i18n.Errorf(i18n.KeyLibraryInvalidImage))
		return
	}
	var target string
	if isHTTPImageURL(path) {
		target = path
	} else {
		if !localImagePath.MatchString(path) || strings.Contains(path, "..") ||
			strings.HasPrefix(path, "//") || strings.Contains(path, "://") {
			writeErr(w, r, http.StatusBadRequest, i18n.Errorf(i18n.KeyLibraryInvalidImage))
			return
		}
		target = strings.TrimRight(h.b.LocalImageBase(), "/") + "/" + size + path
	}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, target, nil)
	if err != nil {
		writeErr(w, r, http.StatusInternalServerError, err)
		return
	}
	req.Header.Set("User-Agent", "MeowFlix")
	resp, err := h.localImageClient().Do(req)
	if err != nil {
		writeErr(w, r, http.StatusBadGateway, err)
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		writeErr(w, r, http.StatusNotFound, i18n.Errorf(i18n.KeyLibraryImageFailed))
		return
	}
	ct := resp.Header.Get("Content-Type")
	if !strings.HasPrefix(ct, "image/") {
		writeErr(w, r, http.StatusBadGateway, i18n.Errorf(i18n.KeyLibraryImageFailed))
		return
	}
	if resp.ContentLength > maxLocalImageBytes {
		writeErr(w, r, http.StatusBadGateway, i18n.Errorf(i18n.KeyLibraryImageFailed))
		return
	}
	// Read the whole image first. Streaming straight to the response would
	// let an upstream hiccup (or the page closing) end a 200 response
	// mid-image, and browsers happily cache that truncated JPEG and paint
	// only the rows that decoded. With the body buffered we can reject a
	// short read instead of publishing a broken image.
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxLocalImageBytes+1))
	if err != nil || int64(len(body)) > maxLocalImageBytes ||
		resp.ContentLength >= 0 && int64(len(body)) != resp.ContentLength {
		writeErr(w, r, http.StatusBadGateway, i18n.Errorf(i18n.KeyLibraryImageFailed))
		return
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	w.Header().Set("Cache-Control", "public, max-age=604800")
	_, _ = w.Write(body)
}
