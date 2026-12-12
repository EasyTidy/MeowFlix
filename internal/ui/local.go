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
	"time"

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
	Counts(int64) (map[scrape.Kind]int, error)
	Genres(libraryID int64) ([]string, error)
	Collections(libraryID int64) ([]scrape.Collection, error)
	Collection(id int64) (*scrape.Collection, error)
	Continue(libraryID int64, limit int) ([]scrape.ContinueItem, error)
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
	Certifications(libraryID int64, kind scrape.Kind) ([]string, error)
	SetItemMetadata(id int64, title string, year int, overview string) error
	SetItemImages(id int64, poster, backdrop string) error
	Settings() (map[string]string, error)
	SetSettings(map[string]string) error

	// Manual collections: the box sets a user builds by hand. Their ids live
	// above scrape.CollectionManualBase so they share the TMDB id space.
	ManualCollections() ([]scrape.Collection, error)
	ManualCollection(id int64) (*scrape.Collection, error)
	ManualCollectionItems(id int64) ([]scrape.Item, error)
	CreateCollection(name string) (scrape.Collection, error)
	RenameCollection(id int64, name string) error
	DeleteCollection(id int64) error
	AddToCollection(id, itemID int64) error
	RemoveFromCollection(id, itemID int64) error
}

// localItem is the JSON shape the library page already understands, with
// ready-made image URLs so the front end does not need to know the source.
type localItem struct {
	ID           int64         `json:"id"`
	Type         string        `json:"type"` // Movie | Series | Episode
	Name         string        `json:"name"`
	Overview     string        `json:"overview,omitempty"`
	Year         int           `json:"year,omitempty"`
	YearEnd      int           `json:"year_end,omitempty"`
	Status       string        `json:"status,omitempty"`
	Rating       float64       `json:"rating,omitempty"`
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
	// Paths is only set by the detail endpoint (not list/home responses): the
	// files of a movie (best version first), an episode file, or a series dir.
	Paths []string `json:"paths,omitempty"`
	// LibraryID is not sent to the page; it scopes per-series play state.
	LibraryID int64 `json:"-"`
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
	Kind  string      `json:"kind"` // continue | genre | recent | top
	Title string      `json:"title"`
	Genre string      `json:"genre,omitempty"`
	Items []localItem `json:"items"`
}

func (h *handler) localRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/local/home", h.localHome)
	mux.HandleFunc("GET /api/local/items", h.localItems)
	mux.HandleFunc("GET /api/local/item/{id}", h.localItemByID)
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
	mux.HandleFunc("GET /api/local/image", h.localImage)
	mux.HandleFunc("GET /api/local/media/{id}", h.localMedia)
	mux.HandleFunc("POST /api/local/split", h.localSplit)
	mux.HandleFunc("POST /api/local/combine", h.localCombine)
	mux.HandleFunc("POST /api/local/play", h.localPlay)
	mux.HandleFunc("POST /api/local/playstate", h.localPlaystate)
	mux.HandleFunc("POST /api/local/stop", h.localStop)
}

var (
	errLocalDisabled = i18n.Errorf(i18n.KeyLibraryLocalDisabled)
	errInvalidID     = i18n.Errorf(i18n.KeyLibraryInvalidItemID)
)

// Release tags that leak from file names into episode titles.
var releaseSuffix = regexp.MustCompile(`(?i)\s+(?:AC3|EAC3|DTS(?:-HD)?|DDP?(?:\s*[0-9.]+)?|AAC|FLAC|TRUEHD|x264|x265|H\.?264|H\.?265|HEVC|AVC|AV1|10bit|8bit|WEB[-.]?DL|BluRay|BDRip|BRRip|HDTV|4K|UHD|2160p|1080p|720p|480p)(?:[^A-Za-z0-9].*)?$`)

// cleanDisplayName strips audio-codec / release-group suffixes from a title.
func cleanDisplayName(s string) string {
	s = releaseSuffix.ReplaceAllString(s, "")
	return strings.TrimSpace(strings.TrimRight(s, " .-_"))
}

// toLocalItem converts a stored item, adding image proxy URLs.
func (h *handler) toLocalItem(it scrape.Item) localItem {
	d := localItem{
		ID: it.ID, LibraryID: it.LibraryID, Name: cleanDisplayName(it.Title), Overview: it.Overview,
		Year: it.Year, YearEnd: it.EndYear, Status: it.Status,
		Rating: it.Rating, Season: it.Season, Episode: it.Episode,
		SeriesKey: it.SeriesKey, TMDBID: it.TMDBID, MatchState: string(it.State),
		Favorite:       it.Favorite,
		Paths:          it.Paths,
		Genres:         it.Genres,
		CollectionID:   it.CollectionID,
		CollectionName: it.CollectionName,
		RuntimeTicks:   int64(it.Runtime) * 60 * 10_000_000,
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

// featuredItems returns up to ten random movies/series with artwork and an
// overview. The draw is cached for the life of the daemon, so navigating back
// to the home keeps the same billboard; restarting picks a new set. Playback
// progress is read fresh on every call so "继续播放" reflects the latest watch.
func (h *handler) featuredItems(st LocalLibrary) []localItem {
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
	for _, it := range raw {
		d := h.toLocalItem(it)
		switch it.Kind {
		case scrape.KindMovie:
			if pos, dur, ok := st.Progress(it.ID); ok && pos > 0 && (dur <= 0 || pos < dur*0.95) {
				d.Position, d.Duration = pos, dur
			}
		case scrape.KindSeries:
			if _, pos, dur, ok, err := st.ResumeEpisode(it.LibraryID, it.Key); err == nil && ok {
				d.Position, d.Duration = pos, dur
			}
		}
		out = append(out, d)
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

	featured := h.featuredItems(st)

	var rows []localRow

	// Continue watching (local playback progress).
	if cont, err := st.Continue(0, 12); err == nil && len(cont) > 0 {
		row := localRow{Kind: "continue", Title: i18n.T(lang, i18n.KeyLibraryContinueWatching)}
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
			row.Items = append(row.Items, d)
		}
		rows = append(rows, row)
	}

	// Favorites marked from the card menu.
	var favorites []localItem
	for _, kind := range []scrape.Kind{scrape.KindMovie, scrape.KindSeries} {
		list, _, err := st.ListItems(scrape.Query{Kind: kind, Favorite: true, Sort: scrape.SortUpdated, Limit: 12})
		if err != nil {
			continue
		}
		for _, it := range list {
			favorites = append(favorites, h.toLocalItem(it))
		}
	}
	if len(favorites) > 0 {
		sortLocalItems(favorites, scrape.SortUpdated)
		rows = append(rows, localRow{
			Kind: "favorites", Title: i18n.T(lang, i18n.KeyLibraryFavorites),
			Items: favorites[:min(18, len(favorites))],
		})
	}

	// Movie collections (franchises) present in the index.
	if cols, err := st.Collections(0); err == nil && len(cols) > 0 {
		row := localRow{Kind: "collections", Title: i18n.T(lang, i18n.KeyLibraryCollections)}
		for _, c := range cols {
			row.Items = append(row.Items, h.toLocalCollection(c))
			if len(row.Items) >= 12 {
				break
			}
		}
		rows = append(rows, row)
	}

	// Optional genre shelves.
	genres, _ := st.Genres(0)
	if settings.GenreShelves {
		chosen := settings.GenreRows
		if len(chosen) == 0 {
			if len(genres) > 2 {
				chosen = genres[:2]
			} else {
				chosen = genres
			}
		}
		for _, g := range chosen {
			var items []localItem
			for _, kind := range []scrape.Kind{scrape.KindMovie, scrape.KindSeries} {
				list, _, err := st.ListItems(scrape.Query{Kind: kind, Genre: g, Sort: scrape.SortRating, Limit: 8})
				if err != nil {
					continue
				}
				for _, it := range list {
					items = append(items, h.toLocalItem(it))
				}
			}
			if len(items) > 0 {
				rows = append(rows, localRow{Kind: "genre", Title: g, Genre: g, Items: items})
			}
		}
	}

	// Recently added and top rated, movies and series mixed.
	combined := func(query scrape.Query) []localItem {
		out := make([]localItem, 0)
		for _, kind := range []scrape.Kind{scrape.KindMovie, scrape.KindSeries} {
			q := query
			q.Kind = kind
			q.Limit = 12
			list, _, err := st.ListItems(q)
			if err != nil {
				continue
			}
			for _, it := range list {
				out = append(out, h.toLocalItem(it))
			}
		}
		sortLocalItems(out, query.Sort)
		return out
	}
	if items := combined(scrape.Query{Sort: scrape.SortUpdated}); len(items) > 0 {
		rows = append(rows, localRow{Kind: "recent", Title: i18n.T(lang, i18n.KeyLibraryRecentlyAdded), Items: items[:min(18, len(items))]})
	}
	if items := combined(scrape.Query{Sort: scrape.SortRating}); len(items) > 0 {
		rows = append(rows, localRow{Kind: "top", Title: i18n.T(lang, i18n.KeyLibraryTopRated), Items: items[:min(18, len(items))]})
	}

	ambient := settings.Ambient
	if ambient == "" {
		ambient = "follow"
	}
	featured = h.decorateWatch(st, featured)
	for i := range rows {
		rows[i].Items = h.decorateWatch(st, rows[i].Items)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"featured": nonNil(featured), "genres": nonNil(genres), "rows": nonNil(rows),
		"ambient": ambient, "nav_genres": nonNil(settings.NavGenres), "top_fade": settings.TopFade,
	})
}

// sortLocalItems orders a merged movie+series list for the home rows.
func sortLocalItems(items []localItem, by scrape.Sort) {
	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i], items[j]
		switch by {
		case scrape.SortRating:
			if a.Rating != b.Rating {
				return a.Rating > b.Rating
			}
		case scrape.SortYear:
			if a.Year != b.Year {
				return a.Year > b.Year
			}
		case scrape.SortUpdated:
			if !a.added.Equal(b.added) {
				return a.added.After(b.added)
			}
		}
		return a.Name < b.Name
	})
}

// localGenres lists the distinct genres in the local index for the side-nav
// type picker.
func (h *handler) localGenres(w http.ResponseWriter, r *http.Request) {
	st := h.b.LocalLibrary()
	if st == nil {
		writeErr(w, r, http.StatusServiceUnavailable, errLocalDisabled)
		return
	}
	genres, err := st.Genres(0)
	if err != nil {
		writeErr(w, r, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"genres": nonNil(genres)})
}

// localCollections lists the movie collections present in the index.
func (h *handler) localCollections(w http.ResponseWriter, r *http.Request) {
	st := h.b.LocalLibrary()
	if st == nil {
		writeErr(w, r, http.StatusServiceUnavailable, errLocalDisabled)
		return
	}
	cols, err := st.Collections(0)
	if err != nil {
		writeErr(w, r, http.StatusInternalServerError, err)
		return
	}
	// Hand-built box sets sit in their own table but share the grid.
	manual, err := st.ManualCollections()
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
	var c *scrape.Collection
	var items []scrape.Item
	if editable {
		c, err = st.ManualCollection(id)
		if err == nil && c != nil {
			items, err = st.ManualCollectionItems(id)
		}
	} else {
		c, err = st.Collection(id)
		if err == nil && c != nil {
			items, _, err = st.ListItems(scrape.Query{
				Kind: scrape.KindMovie, CollectionID: id, Sort: scrape.SortYear, Limit: 200,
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
	out := make([]localItem, 0, len(items))
	for _, it := range items {
		out = append(out, h.toLocalItem(it))
	}
	out = h.decorateWatch(st, out)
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
	c, err := st.ManualCollection(id)
	if err != nil || c == nil {
		writeCollectionErr(w, r, orNotFound(err))
		return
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
	var req struct {
		ItemID int64 `json:"item_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.ItemID <= 0 {
		writeErr(w, r, http.StatusBadRequest, errors.New("item_id is required"))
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
	itemID, err := strconv.ParseInt(r.PathValue("item"), 10, 64)
	if err != nil || itemID <= 0 {
		writeErr(w, r, http.StatusBadRequest, i18n.Errorf(i18n.KeyLibraryInvalidItemID))
		return
	}
	if err := st.RemoveFromCollection(id, itemID); err != nil {
		writeCollectionErr(w, r, err)
		return
	}
	h.writeCollectionWithItems(w, r, st, id, http.StatusOK)
}

// writeCollectionWithItems answers with the collection and its current members,
// which is what the page renders after an edit.
func (h *handler) writeCollectionWithItems(w http.ResponseWriter, r *http.Request, st LocalLibrary, id int64, status int) {
	c, err := st.ManualCollection(id)
	if err != nil {
		writeCollectionErr(w, r, err)
		return
	}
	if c == nil {
		writeCollectionErr(w, r, scrape.ErrCollectionNotFound)
		return
	}
	items, err := st.ManualCollectionItems(id)
	if err != nil {
		writeCollectionErr(w, r, err)
		return
	}
	out := make([]localItem, 0, len(items))
	for _, it := range items {
		out = append(out, h.toLocalItem(it))
	}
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
				items[i].Position, items[i].Duration = w.Position, w.Duration
				if w.Duration > 0 {
					items[i].Progress = w.Position / w.Duration * 100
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
	if err := h.b.LocalWatched(req.ID, req.Watched); err != nil {
		writeErr(w, r, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": req.ID, "watched": req.Watched})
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
	if q.Get("kind") == "series" || q.Get("kind") == "tv" {
		kind = scrape.KindSeries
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
	return scrape.Query{
		Kind: kind, Search: strings.TrimSpace(q.Get("search")), Genre: q.Get("genre"), Sort: sortBy,
		Start: start, Limit: limit, LibraryID: libID,
		Favorite: favorite, YearFrom: yearFrom, YearTo: yearTo, RatingMin: ratingMin,
		PlayStatus: q.Get("play"), Certification: q.Get("certification"),
	}
}

func (h *handler) localItems(w http.ResponseWriter, r *http.Request) {
	st := h.b.LocalLibrary()
	if st == nil {
		writeErr(w, r, http.StatusServiceUnavailable, errLocalDisabled)
		return
	}
	items, total, err := st.ListItems(localItemQuery(r))
	if err != nil {
		writeErr(w, r, http.StatusInternalServerError, err)
		return
	}
	out := make([]localItem, 0, len(items))
	for _, it := range items {
		out = append(out, h.toLocalItem(it))
	}
	out = h.decorateWatch(st, out)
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
	// The detail hero mirrors the home billboard: a movie uses its own
	// progress, a series uses the most recently watched unfinished episode.
	d := h.toLocalItem(*it)
	d.Paths = it.Paths
	// A movie that is the only one held from its TMDB franchise is shown as a
	// plain movie: no "合集：..." link, because the collection page would hold
	// nothing but that same movie. The stored fields stay intact, so the
	// collection appears as soon as a second film is added.
	if d.CollectionID > 0 {
		if c, err := st.Collection(d.CollectionID); err != nil || c == nil {
			d.CollectionID, d.CollectionName = 0, ""
		}
	}
	switch it.Kind {
	case scrape.KindMovie, scrape.KindEpisode:
		if pos, dur, ok := st.Progress(it.ID); ok && pos > 0 {
			d.Played = dur > 0 && pos >= dur*0.95
			if !d.Played {
				d.Position, d.Duration = pos, dur
			}
		}
	case scrape.KindSeries:
		if m, err := st.SeriesPlayed(it.LibraryID, []string{it.Key}); err == nil {
			d.Played = m[it.Key]
		}
		if _, pos, dur, ok, err := st.ResumeEpisode(it.LibraryID, it.Key); err == nil && ok {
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
	doc := map[string]any{"item": d, "ambient": ambient, "top_fade": settings.TopFade}
	if it.Kind == scrape.KindSeries {
		// Episodes are read by series key across libraries: a show's seasons
		// may live in different roots and are merged into one series row.
		eps, _, err := st.ListItems(scrape.Query{Kind: scrape.KindEpisode, SeriesKey: it.SeriesKey, Sort: scrape.SortSeasonEp, Limit: 5000})
		if err != nil {
			writeErr(w, r, http.StatusInternalServerError, err)
			return
		}
		out := make([]localItem, 0, len(eps))
		for _, ep := range eps {
			e := h.toLocalItem(ep)
			if pos, dur, ok := st.Progress(ep.ID); ok && pos > 0 && (dur <= 0 || pos < dur*0.95) {
				e.Position, e.Duration = pos, dur
				if dur > 0 {
					e.Progress = pos / dur * 100
				}
			}
			out = append(out, e)
		}
		doc["episodes"] = out
	}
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
	out := make([]localItem, 0)
	for _, kind := range kinds {
		q := scrape.Query{Kind: kind, Limit: 30, Sort: scrape.SortTitle}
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
	out = h.decorateWatch(st, out)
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
	it, err := st.SplitItem(req.ID, req.Path)
	if err != nil {
		writeErr(w, r, http.StatusUnprocessableEntity, err)
		return
	}
	writeJSON(w, http.StatusOK, h.toLocalItem(*it))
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
	it, err := st.CombineItems(req.IDs)
	if err != nil {
		writeErr(w, r, http.StatusUnprocessableEntity, err)
		return
	}
	writeJSON(w, http.StatusOK, h.toLocalItem(*it))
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

// localItemMetadata saves the user-edited title, year and overview.
func (h *handler) localItemMetadata(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID       int64  `json:"id"`
		Title    string `json:"title"`
		Year     int    `json:"year"`
		Overview string `json:"overview"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.ID <= 0 {
		writeErr(w, r, http.StatusBadRequest, errInvalidID)
		return
	}
	title := strings.TrimSpace(req.Title)
	if title == "" {
		writeErr(w, r, http.StatusBadRequest, fmt.Errorf("title is required"))
		return
	}
	if req.Year < 0 || req.Year > 3000 {
		writeErr(w, r, http.StatusBadRequest, fmt.Errorf("invalid year %d", req.Year))
		return
	}
	if err := h.b.EditLocalItem(req.ID, title, req.Year, strings.TrimSpace(req.Overview)); err != nil {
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
	writeJSON(w, http.StatusOK, map[string]string{"sort": sort})
}

// localPrefsSave persists the movie/TV list sort.
func (h *handler) localPrefsSave(w http.ResponseWriter, r *http.Request) {
	st := h.b.LocalLibrary()
	if st == nil {
		writeErr(w, r, http.StatusServiceUnavailable, errLocalDisabled)
		return
	}
	var req struct {
		Sort string `json:"sort"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || !validBrowseSort(req.Sort) {
		writeErr(w, r, http.StatusBadRequest, fmt.Errorf("invalid sort %q", req.Sort))
		return
	}
	if err := st.SetSettings(map[string]string{browsePrefsKey: req.Sort}); err != nil {
		writeErr(w, r, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"sort": req.Sort})
}

// localRandom returns one item matching the current filters, for shuffle.
func (h *handler) localRandom(w http.ResponseWriter, r *http.Request) {
	st := h.b.LocalLibrary()
	if st == nil {
		writeErr(w, r, http.StatusServiceUnavailable, errLocalDisabled)
		return
	}
	it, err := st.RandomItem(localItemQuery(r))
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
	doc = h.decorateWatch(st, []localItem{doc})[0]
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
	certs, err := st.Certifications(0, kind)
	if err != nil {
		writeErr(w, r, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"certifications": nonNil(certs)})
}

func (h *handler) localPlay(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID        int64  `json:"id"`
		FromStart bool   `json:"from_start"`
		Path      string `json:"path"`
		Audio     int    `json:"audio"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.ID <= 0 {
		writeErr(w, r, http.StatusBadRequest, errInvalidID)
		return
	}
	if err := h.b.LocalPlay(req.ID, LocalPlayOptions{FromStart: req.FromStart, Path: req.Path, Audio: req.Audio}); err != nil {
		writeErr(w, r, http.StatusServiceUnavailable, err)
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
	localImageHTTP = &http.Client{Timeout: 20 * time.Second}
)

// localImage proxies a TMDB image through the configured image base (works
// with the same mirror/proxy as the scraper).
func (h *handler) localImage(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Query().Get("path")
	size := r.URL.Query().Get("size")
	if !localImagePath.MatchString(path) || strings.Contains(path, "..") || !localImageSize.MatchString(size) {
		writeErr(w, r, http.StatusBadRequest, i18n.Errorf(i18n.KeyLibraryInvalidImage))
		return
	}
	target := strings.TrimRight(h.b.LocalImageBase(), "/") + "/" + size + path
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, target, nil)
	if err != nil {
		writeErr(w, r, http.StatusInternalServerError, err)
		return
	}
	req.Header.Set("User-Agent", "MeowFlix")
	resp, err := localImageHTTP.Do(req)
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
	// Read the whole image first. Streaming straight to the response would
	// let an upstream hiccup (or the page closing) end a 200 response
	// mid-image, and browsers happily cache that truncated JPEG and paint
	// only the rows that decoded. With the body buffered we can reject a
	// short read instead of publishing a broken image.
	body, err := io.ReadAll(io.LimitReader(resp.Body, 20<<20))
	if err != nil || resp.ContentLength >= 0 && int64(len(body)) != resp.ContentLength {
		writeErr(w, r, http.StatusBadGateway, i18n.Errorf(i18n.KeyLibraryImageFailed))
		return
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	w.Header().Set("Cache-Control", "public, max-age=604800")
	_, _ = w.Write(body)
}
