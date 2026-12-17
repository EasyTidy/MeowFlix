package ui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/EasyTidy/MeowFlix/internal/i18n"
	"github.com/EasyTidy/MeowFlix/internal/install"
	"github.com/EasyTidy/MeowFlix/pkg/mediaserver"
	"github.com/EasyTidy/MeowFlix/pkg/playback"
	"github.com/EasyTidy/MeowFlix/pkg/remote"
)

// Player is the local playback the library page drives.
type Player interface {
	Play(itemIDs []string, startIndex int, startTicks int64) error
	Playstate(cmd remote.PlaystateCommand) error
	// PlaystateAt applies a transport command with an explicit seek position
	// in 100ns ticks (used by the agent control endpoint).
	PlaystateAt(cmd remote.PlaystateCommand, seekTicks int64) error
	NowPlaying() *playback.NowPlaying
}

// errNotConnected is shown while the cast session is not authenticated.
var errNotConnected = i18n.Errorf(i18n.KeyLibraryNotConnected)

func (h *handler) library() (mediaserver.Browser, error) {
	if b := h.b.Library(); b != nil {
		return b, nil
	}
	return nil, errNotConnected
}

func (h *handler) libraryRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/library/home", h.libHome)
	mux.HandleFunc("GET /api/library/genres", h.libGenres)
	mux.HandleFunc("GET /api/library/continue", h.libContinue)
	mux.HandleFunc("GET /api/library/items", h.libItems)
	mux.HandleFunc("GET /api/library/item/{id}", h.libItem)
	mux.HandleFunc("GET /api/library/episodes/{series}", h.libEpisodes)
	mux.HandleFunc("GET /api/library/persons", h.libPersons)
	mux.HandleFunc("GET /api/library/image/{item}/{kind}", h.libImage)
	mux.HandleFunc("POST /api/library/favorite", h.libFavorite)
	mux.HandleFunc("POST /api/library/watched", h.libWatched)
	mux.HandleFunc("POST /api/play", h.play)
	mux.HandleFunc("POST /api/playstate", h.playstate)
	mux.HandleFunc("GET /api/install", h.installStatus)
	mux.HandleFunc("POST /api/install", h.installAction)
}

type homeRow struct {
	ID    string                    `json:"id"`
	Title string                    `json:"title"`
	Kind  string                    `json:"kind"` // continue | nextup | recent | favorites | collections | genre | top | latest
	View  *mediaserver.LibraryView  `json:"view,omitempty"`
	Genre string                    `json:"genre,omitempty"`
	Rule  string                    `json:"rule,omitempty"`
	Total int                       `json:"total,omitempty"`
	Items []mediaserver.LibraryItem `json:"items"`
}

type homeDoc struct {
	Views     []mediaserver.LibraryView `json:"views"`
	Featured  []mediaserver.LibraryItem `json:"featured"`
	Genres    []string                  `json:"genres"`
	NavGenres []string                  `json:"nav_genres"`
	Ambient   string                    `json:"ambient"`
	TopFade   bool                      `json:"top_fade"`
	Rows      []homeRow                 `json:"rows"`
}

func boolPtr(v bool) *bool { return &v }

func limitOrDefault(v, def int) int {
	if v > 0 {
		return v
	}
	return def
}

// libHome assembles the Emby/Jellyfin home page with the same feed shape as
// the local library: a billboard, configurable shelves, genres and the
// Emby-specific "next up" row.
func (h *handler) libHome(w http.ResponseWriter, r *http.Request) {
	lib, err := h.library()
	if err != nil {
		writeErr(w, r, http.StatusServiceUnavailable, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	views, err := lib.Views(ctx)
	if err != nil {
		writeErr(w, r, http.StatusBadGateway, err)
		return
	}
	lang := reqLang(r)
	settings := h.b.LocalSettings()
	navGenres := h.b.NavSettings().Genres

	var featured []mediaserver.LibraryItem
	var genreList []string
	var genreErr, featuredErr error
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		genreList, genreErr = lib.Genres(ctx)
	}()
	go func() {
		defer wg.Done()
		featured, featuredErr = h.libFeatured(ctx, lib)
	}()
	wg.Wait()
	if genreErr != nil {
		h.log.Warn("library genres failed", "err", genreErr.Error())
	}
	if featuredErr != nil {
		h.log.Warn("library featured failed", "err", featuredErr.Error())
	}
	if genreErr != nil {
		genreList = nil
	}
	genreList = nonNil(genreList)

	type shelfTask struct {
		kind, id, title, rule, genre string
		limit                        int
	}
	tasks := []shelfTask{}
	for _, s := range homeShelves(settings, genreList) {
		if !s.enabled {
			continue
		}
		t := shelfTask{kind: s.kind, genre: s.genre, limit: limitOrDefault(s.limit, 12)}
		switch s.kind {
		case "continue":
			t.id, t.title, t.limit = "continue", i18n.T(lang, i18n.KeyLibraryContinueWatching), limitOrDefault(s.limit, 12)
		case "recent":
			t.id, t.title, t.rule = "recent", i18n.T(lang, i18n.KeyLibraryRecentlyAdded), i18n.T(lang, i18n.KeyLibraryRuleByAdded)
		case "favorites":
			t.id, t.title = "favorites", i18n.T(lang, i18n.KeyLibraryFavorites)
		case "collections":
			t.id, t.title = "collections", i18n.T(lang, i18n.KeyLibraryCollections)
		case "genre":
			if s.genre == "" {
				continue
			}
			t.id, t.title, t.genre, t.rule = "genre:"+s.genre, s.genre, s.genre, i18n.T(lang, i18n.KeyLibraryRuleGenreNewest)
		case "top":
			t.id, t.title = "top", i18n.T(lang, i18n.KeyLibraryTopRated)
		default:
			continue
		}
		tasks = append(tasks, t)
	}

	type shelfResult struct {
		row homeRow
		err error
	}
	results := make([]shelfResult, len(tasks))
	var nextup []mediaserver.LibraryItem
	var nextupErr error
	var wg2 sync.WaitGroup
	for i := range tasks {
		wg2.Add(1)
		go func(i int) {
			defer wg2.Done()
			t := tasks[i]
			row := homeRow{ID: t.id, Title: t.title, Kind: t.kind, Genre: t.genre, Rule: t.rule}
			types := []string{"Movie", "Series"}
			switch t.kind {
			case "continue":
				page, err := lib.ResumePage(ctx, 0, t.limit)
				if err != nil {
					results[i].err = err
					return
				}
				row.Items, row.Total = page.Items, page.Total
			case "recent":
				page, err := lib.Items(ctx, mediaserver.ItemQuery{Types: types, SortBy: "DateCreated", SortOrder: "Descending", Limit: t.limit})
				if err != nil {
					results[i].err = err
					return
				}
				row.Items, row.Total = page.Items, page.Total
			case "favorites":
				page, err := lib.Items(ctx, mediaserver.ItemQuery{Types: types, Favorite: boolPtr(true), SortBy: "DateCreated", SortOrder: "Descending", Limit: t.limit})
				if err != nil {
					results[i].err = err
					return
				}
				row.Items, row.Total = page.Items, page.Total
			case "collections":
				page, err := lib.Items(ctx, mediaserver.ItemQuery{Types: []string{"BoxSet"}, SortBy: "SortName", SortOrder: "Ascending", Limit: t.limit})
				if err != nil {
					results[i].err = err
					return
				}
				row.Items, row.Total = page.Items, page.Total
			case "genre":
				page, err := lib.Items(ctx, mediaserver.ItemQuery{Types: types, Genre: t.genre, SortBy: "DateCreated", SortOrder: "Descending", Limit: t.limit})
				if err != nil {
					results[i].err = err
					return
				}
				row.Items, row.Total = page.Items, page.Total
			case "top":
				page, err := lib.Items(ctx, mediaserver.ItemQuery{Types: types, SortBy: "CommunityRating", SortOrder: "Descending", Limit: t.limit})
				if err != nil {
					results[i].err = err
					return
				}
				row.Items, row.Total = page.Items, page.Total
			}
			results[i].row = row
		}(i)
	}
	wg2.Add(1)
	go func() {
		defer wg2.Done()
		nextup, nextupErr = lib.NextUp(ctx, 16)
	}()
	wg2.Wait()

	seen := map[string]bool{}
	claim := func(items []mediaserver.LibraryItem) []mediaserver.LibraryItem {
		out := make([]mediaserver.LibraryItem, 0, len(items))
		for _, it := range items {
			if it.ID != "" && seen[it.ID] {
				continue
			}
			if it.SeriesID != "" && seen[it.SeriesID] {
				continue
			}
			out = append(out, it)
		}
		for _, it := range out {
			if it.ID != "" {
				seen[it.ID] = true
			}
			if it.SeriesID != "" {
				seen[it.SeriesID] = true
			}
		}
		return out
	}

	nextupRow := homeRow{ID: "nextup", Title: i18n.T(lang, i18n.KeyLibraryNextUp), Kind: "nextup", Items: nonNil(nextup)}
	if nextupErr != nil {
		h.log.Warn("home row failed", "row", "nextup", "err", nextupErr.Error())
		nextupRow.Items = []mediaserver.LibraryItem{}
	}
	rows := make([]homeRow, 0, len(results)+1)
	insertedNextup := false
	for i := range results {
		if results[i].err != nil {
			h.log.Warn("home row failed", "row", tasks[i].kind, "err", results[i].err.Error())
			continue
		}
		row := results[i].row
		row.Items = claim(row.Items)
		if len(row.Items) == 0 {
			continue
		}
		if row.Total < len(row.Items) {
			row.Total = len(row.Items)
		}
		rows = append(rows, row)
		if row.Kind == "continue" && len(nextupRow.Items) > 0 {
			rows = append(rows, nextupRow)
			insertedNextup = true
		}
	}
	if !insertedNextup && len(nextupRow.Items) > 0 {
		rows = append([]homeRow{nextupRow}, rows...)
	}

	ambient := settings.Ambient
	if ambient == "" {
		ambient = "follow"
	}
	out := homeDoc{
		Views:     nonNil(views),
		Featured:  nonNil(featured),
		Genres:    genreList,
		NavGenres: nonNil(navGenres),
		Ambient:   ambient,
		TopFade:   settings.TopFade,
		Rows:      nonNil(rows),
	}
	writeJSON(w, http.StatusOK, out)
}

// libFeatured picks high-rated movies/series that have both a backdrop and an
// overview for the billboard.
func (h *handler) libFeatured(ctx context.Context, lib mediaserver.Browser) ([]mediaserver.LibraryItem, error) {
	page, err := lib.Items(ctx, mediaserver.ItemQuery{
		Types: []string{"Movie", "Series"}, SortBy: "CommunityRating", SortOrder: "Descending", Limit: 24,
	})
	if err != nil {
		return nil, err
	}
	out := make([]mediaserver.LibraryItem, 0, 10)
	for _, it := range page.Items {
		if it.Backdrop == nil || strings.TrimSpace(it.Overview) == "" {
			continue
		}
		out = append(out, it)
		if len(out) >= 10 {
			break
		}
	}
	return out, nil
}

// libGenres lists the movie/series genres on the server.
func (h *handler) libGenres(w http.ResponseWriter, r *http.Request) {
	lib, err := h.library()
	if err != nil {
		writeErr(w, r, http.StatusServiceUnavailable, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	genres, err := lib.Genres(ctx)
	if err != nil {
		writeErr(w, r, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"genres": nonNil(genres)})
}

// libContinue lists one page of the media server's continue-watching items.
func (h *handler) libContinue(w http.ResponseWriter, r *http.Request) {
	lib, err := h.library()
	if err != nil {
		writeErr(w, r, http.StatusServiceUnavailable, err)
		return
	}
	start, _ := strconv.Atoi(r.URL.Query().Get("start"))
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 {
		limit = 60
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	page, err := lib.ResumePage(ctx, start, limit)
	if err != nil {
		writeErr(w, r, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": nonNil(page.Items), "total": page.Total})
}

var allowedTypes = map[string]bool{"Movie": true, "Series": true, "BoxSet": true, "Episode": true, "Video": true}
var allowedSort = map[string]bool{"SortName": true, "DateCreated": true, "ProductionYear": true, "CommunityRating": true, "PremiereDate": true, "Random": true}

func (h *handler) libItems(w http.ResponseWriter, r *http.Request) {
	lib, err := h.library()
	if err != nil {
		writeErr(w, r, http.StatusServiceUnavailable, err)
		return
	}
	q := r.URL.Query()
	iq := mediaserver.ItemQuery{
		ParentID:  q.Get("parent"),
		Search:    strings.TrimSpace(q.Get("search")),
		Genre:     q.Get("genre"),
		PersonID:  q.Get("person"),
		SortBy:    q.Get("sort"),
		SortOrder: q.Get("order"),
	}
	iq.Start, _ = strconv.Atoi(q.Get("start"))
	iq.Limit, _ = strconv.Atoi(q.Get("limit"))
	iq.YearFrom, _ = strconv.Atoi(q.Get("year_from"))
	iq.YearTo, _ = strconv.Atoi(q.Get("year_to"))
	iq.RatingMin, _ = strconv.ParseFloat(q.Get("rating_min"), 64)
	if q.Get("favorite") == "1" || q.Get("favorite") == "true" {
		iq.Favorite = boolPtr(true)
	}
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
	switch play {
	case "unplayed":
		iq.Played = boolPtr(false)
	case "played":
		iq.Played = boolPtr(true)
	case "progress":
		iq.Resumable = boolPtr(true)
	}
	for _, t := range strings.Split(q.Get("type"), ",") {
		if allowedTypes[t] {
			iq.Types = append(iq.Types, t)
		}
	}
	if iq.SortBy != "" && !allowedSort[iq.SortBy] {
		writeErr(w, r, http.StatusBadRequest, fmt.Errorf("unsupported sort %q", iq.SortBy))
		return
	}
	if iq.SortOrder != "" && iq.SortOrder != "Ascending" && iq.SortOrder != "Descending" {
		writeErr(w, r, http.StatusBadRequest, fmt.Errorf("unsupported order %q", iq.SortOrder))
		return
	}
	page, err := lib.Items(r.Context(), iq)
	if err != nil {
		writeErr(w, r, http.StatusBadGateway, err)
		return
	}
	page.Items = nonNil(page.Items)
	writeJSON(w, http.StatusOK, page)
}

type itemDoc struct {
	Item    *mediaserver.LibraryItem  `json:"item"`
	Seasons []mediaserver.LibraryItem `json:"seasons,omitempty"`
	// TopFade mirrors library.top_fade so the Emby detail page's header
	// follows the same setting as the local home.
	TopFade bool `json:"top_fade"`
	// Episodes of the season to show first (series: the one in progress).
	Episodes []mediaserver.LibraryItem `json:"episodes,omitempty"`
	SeasonID string                    `json:"season_id,omitempty"`
}

func (h *handler) libItem(w http.ResponseWriter, r *http.Request) {
	lib, err := h.library()
	if err != nil {
		writeErr(w, r, http.StatusServiceUnavailable, err)
		return
	}
	item, err := lib.Item(r.Context(), r.PathValue("id"))
	if err != nil {
		writeErr(w, r, http.StatusBadGateway, err)
		return
	}
	doc := itemDoc{Item: item, TopFade: h.b.LocalSettings().TopFade}
	switch item.Type {
	case "Series":
		if doc.Seasons, err = lib.Seasons(r.Context(), item.ID); err == nil && len(doc.Seasons) > 0 {
			doc.SeasonID = pickSeason(doc.Seasons)
			doc.Episodes, err = lib.Episodes(r.Context(), item.ID, doc.SeasonID)
		}
	case "Season":
		doc.SeasonID = item.ID
		doc.Episodes, err = lib.Episodes(r.Context(), item.SeriesID, item.ID)
	}
	if err != nil {
		writeErr(w, r, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, http.StatusOK, doc)
}

// pickSeason returns the first season with unwatched episodes, else the first.
func pickSeason(seasons []mediaserver.LibraryItem) string {
	for _, s := range seasons {
		if s.UnplayedCount > 0 && s.SeasonNumber > 0 {
			return s.ID
		}
	}
	return seasons[0].ID
}

func (h *handler) libEpisodes(w http.ResponseWriter, r *http.Request) {
	lib, err := h.library()
	if err != nil {
		writeErr(w, r, http.StatusServiceUnavailable, err)
		return
	}
	eps, err := lib.Episodes(r.Context(), r.PathValue("series"), r.URL.Query().Get("season"))
	if err != nil {
		writeErr(w, r, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"episodes": nonNil(eps)})
}

// libPersons resolves a cast/crew name to the server's people, so the page can
// turn "Tom Hanks" into the id Items needs.
func (h *handler) libPersons(w http.ResponseWriter, r *http.Request) {
	lib, err := h.library()
	if err != nil {
		writeErr(w, r, http.StatusServiceUnavailable, err)
		return
	}
	search := strings.TrimSpace(r.URL.Query().Get("search"))
	if search == "" {
		writeJSON(w, http.StatusOK, map[string]any{"people": []mediaserver.Person{}})
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 || limit > 50 {
		limit = 10
	}
	people, err := lib.Persons(r.Context(), search, limit)
	if err != nil {
		writeErr(w, r, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"people": nonNil(people)})
}

// libImage proxies an image from the media server so the page never needs
// the server address or token (and CSP can stay 'self').
func (h *handler) libImage(w http.ResponseWriter, r *http.Request) {
	lib, err := h.library()
	if err != nil {
		http.Error(w, err.Error(), http.StatusServiceUnavailable)
		return
	}
	q := r.URL.Query()
	idx, _ := strconv.Atoi(q.Get("i"))
	mw, _ := strconv.Atoi(q.Get("w"))
	mh, _ := strconv.Atoi(q.Get("h"))
	img, err := lib.Image(r.Context(), mediaserver.ImageRef{ItemID: r.PathValue("item"), Kind: r.PathValue("kind"), Tag: q.Get("tag")},
		idx, min(mw, 3840), min(mh, 2160))
	if err != nil {
		http.Error(w, "image unavailable", http.StatusNotFound)
		return
	}
	defer img.Body.Close()
	// Buffer the image before responding. Streaming straight through lets an
	// upstream disconnect end a 200 response mid-image, and the browser caches
	// the truncated JPEG for a week.
	body, err := io.ReadAll(io.LimitReader(img.Body, 32<<20))
	if err != nil || (img.Length > 0 && int64(len(body)) != img.Length) {
		http.Error(w, "image unavailable", http.StatusBadGateway)
		return
	}
	w.Header().Set("Content-Type", img.ContentType)
	w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	if q.Get("tag") != "" {
		// The tag changes whenever the image does.
		w.Header().Set("Cache-Control", "private, max-age=604800, immutable")
	} else {
		w.Header().Set("Cache-Control", "private, max-age=3600")
	}
	_, _ = w.Write(body)
}

// userState reaches the media-server writer; nil while the cast session is
// unauthenticated, which is exactly when the buttons must not lie.
func (h *handler) userState() (mediaserver.UserState, error) {
	if s := h.b.UserState(); s != nil {
		return s, nil
	}
	return nil, errNotConnected
}

// libFavorite toggles the favorite flag of a media-server item.
func (h *handler) libFavorite(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ItemID   string `json:"item_id"`
		Favorite bool   `json:"favorite"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.ItemID == "" {
		writeErr(w, r, http.StatusBadRequest, errors.New("item_id is required"))
		return
	}
	st, err := h.userState()
	if err != nil {
		writeErr(w, r, http.StatusServiceUnavailable, err)
		return
	}
	if err := st.SetFavorite(r.Context(), req.ItemID, req.Favorite); err != nil {
		writeErr(w, r, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"item_id": req.ItemID, "favorite": req.Favorite})
}

// libWatched marks a media-server item played or unplayed. On a series the
// server applies it to every episode.
func (h *handler) libWatched(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ItemID  string `json:"item_id"`
		Watched bool   `json:"watched"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.ItemID == "" {
		writeErr(w, r, http.StatusBadRequest, errors.New("item_id is required"))
		return
	}
	st, err := h.userState()
	if err != nil {
		writeErr(w, r, http.StatusServiceUnavailable, err)
		return
	}
	if err := st.SetPlayed(r.Context(), req.ItemID, req.Watched); err != nil {
		writeErr(w, r, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"item_id": req.ItemID, "watched": req.Watched})
}

type playReq struct {
	ItemID    string `json:"item_id"`
	FromStart bool   `json:"from_start"`
}

// play builds the queue for an item and plays it locally: an episode plays
// with the rest of its season queued (so next/previous and auto-next work);
// a series or season starts at the first unwatched episode.
func (h *handler) play(w http.ResponseWriter, r *http.Request) {
	var req playReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.ItemID == "" {
		writeErr(w, r, http.StatusBadRequest, errors.New("item_id is required"))
		return
	}
	lib, err := h.library()
	if err != nil {
		writeErr(w, r, http.StatusServiceUnavailable, err)
		return
	}
	ctx := r.Context()
	item, err := lib.Item(ctx, req.ItemID)
	if err != nil {
		writeErr(w, r, http.StatusBadGateway, err)
		return
	}
	ids, start, ticks, err := buildPlayQueue(ctx, lib, *item)
	if errors.Is(err, errNoEpisodes) {
		writeErr(w, r, http.StatusNotFound, errors.New(i18n.T(reqLang(r), i18n.KeyLibraryNoEpisodes)))
		return
	}
	if err != nil {
		writeErr(w, r, http.StatusBadGateway, err)
		return
	}
	if req.FromStart {
		ticks = 0
	}
	if err := h.b.Player().Play(ids, start, ticks); err != nil {
		writeErr(w, r, http.StatusServiceUnavailable, err)
		return
	}
	h.log.Info("local play from library", "item", item.ID, "queue", len(ids), "start", start)
	writeJSON(w, http.StatusOK, h.b.Status(reqLang(r)))
}

// errNoEpisodes signals a Series/Season item with no episodes; callers map it
// to a localized 404 (or 400 not_playable on the agent endpoint).
var errNoEpisodes = errors.New("no episodes")

// buildPlayQueue turns a library item into a play queue shared by the local
// /api/play handler and the agent play endpoint. An episode queues its season
// and starts at itself; a series/season starts at the first unwatched episode;
// other types play alone. Returns (ids, start index, resume ticks, error).
func buildPlayQueue(ctx context.Context, lib mediaserver.Browser, item mediaserver.LibraryItem) ([]string, int, int64, error) {
	ids, start, ticks := []string{item.ID}, 0, item.PositionTicks
	var eps []mediaserver.LibraryItem
	var err error
	switch item.Type {
	case "Episode":
		eps, err = lib.Episodes(ctx, item.SeriesID, item.SeasonID)
	case "Season":
		eps, err = lib.Episodes(ctx, item.SeriesID, item.ID)
	case "Series":
		eps, err = lib.Episodes(ctx, item.ID, "")
	}
	if err != nil {
		return nil, 0, 0, err
	}
	if len(eps) > 0 {
		ids = ids[:0]
		start = -1
		for i, e := range eps {
			ids = append(ids, e.ID)
			if item.Type == "Episode" && e.ID == item.ID {
				start = i
			}
		}
		if start < 0 { // series / season: resume or first unwatched
			start = firstUnwatched(eps)
			ticks = eps[start].PositionTicks
		}
	} else if item.Type == "Series" || item.Type == "Season" {
		return nil, 0, 0, errNoEpisodes
	}
	return ids, start, ticks, nil
}

func firstUnwatched(eps []mediaserver.LibraryItem) int {
	for i, e := range eps {
		if e.PositionTicks > 0 && !e.Played {
			return i
		}
	}
	for i, e := range eps {
		if !e.Played {
			return i
		}
	}
	return 0
}

var allowedPlaystate = map[string]remote.PlaystateCommand{
	"PlayPause":     remote.StatePlayPause,
	"Stop":          remote.StateStop,
	"NextTrack":     remote.StateNextTrack,
	"PreviousTrack": remote.StatePreviousTrack,
}

func (h *handler) playstate(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Command string `json:"command"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	cmd, ok := allowedPlaystate[req.Command]
	if !ok {
		writeErr(w, r, http.StatusBadRequest, fmt.Errorf("unsupported command %q", req.Command))
		return
	}
	if err := h.b.Player().Playstate(cmd); err != nil {
		writeErr(w, r, http.StatusServiceUnavailable, err)
		return
	}
	writeJSON(w, http.StatusOK, h.b.Status(reqLang(r)))
}

type installDoc struct {
	install.Status
	Service bool `json:"running_as_service"`
}

func (h *handler) installStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, installDoc{Status: h.b.InstallStatus(), Service: h.b.IsService()})
}

var allowedInstall = map[string]bool{
	"autostart-install": true, "autostart-uninstall": true,
	"service-install": true, "service-uninstall": true, "service-start": true, "service-stop": true,
	"shortcut-create": true, "shortcut-remove": true,
}

func (h *handler) installAction(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Action string `json:"action"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	if !allowedInstall[req.Action] {
		writeErr(w, r, http.StatusBadRequest, fmt.Errorf("unsupported action %q", req.Action))
		return
	}
	// A UAC prompt can wait on the user; don't tie it to the request.
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	msg, err := h.b.InstallAction(ctx, req.Action, reqLang(r))
	if err != nil {
		writeErr(w, r, http.StatusUnprocessableEntity, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"message": msg, "status": installDoc{Status: h.b.InstallStatus(), Service: h.b.IsService()}})
}
