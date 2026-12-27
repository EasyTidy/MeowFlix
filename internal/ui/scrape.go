package ui

// Scraping management API used by the settings page: status, start/cancel a
// scan, list unmatched items, search TMDB and apply a manual match.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/EasyTidy/MeowFlix/internal/i18n"
	"github.com/EasyTidy/MeowFlix/pkg/scrape"
)

// ErrAdultScraperDisabled is returned when adult scraping is off
// (scrape.adult.enabled=false or no provider). The local UI maps it to the
// adult_scraper_disabled error code.
var ErrAdultScraperDisabled = errors.New("adult scraping is not enabled")

// ScrapeStatus is the scraper state shown on the settings page.
type ScrapeStatus struct {
	Roots   []string       `json:"roots"`
	Counts  map[string]int `json:"counts"`
	Running bool           `json:"running"`
	Phase   string         `json:"phase,omitempty"`
	Total   int            `json:"total"`
	Done    int            `json:"done"`
	Matched int            `json:"matched"`
	Failed  int            `json:"failed"`
	Current string         `json:"current,omitempty"`
	Error   string         `json:"error,omitempty"`
	TMDB    bool           `json:"tmdb"`
	DB      string         `json:"db,omitempty"`
	// AdultUnscraped is how many adult movies/series still lack scraped
	// metadata; the settings page shows it as a reminder.
	AdultUnscraped int `json:"adult_unscraped"`
	// Dirs / EmptyDirs come from the scan phase: directories read, and
	// directories with no video files below them (excluded from the index).
	Dirs      int `json:"dirs,omitempty"`
	EmptyDirs int `json:"empty_dirs,omitempty"`

	// Background identification (manual match / refresh). It runs in the
	// daemon so closing the settings window does not stop it; the page shows
	// it in the same bottom-right bubble as a scan.
	IdentifyRunning  bool   `json:"identify_running"`
	IdentifyCurrent  string `json:"identify_current,omitempty"`
	IdentifyDone     int    `json:"identify_done"`
	IdentifyTotal    int    `json:"identify_total"`
	IdentifyError    string `json:"identify_error,omitempty"`
	IdentifyFinished int    `json:"identify_finished"`

	// Background "repair missing metadata" pass.
	RepairRunning  bool          `json:"repair_running"`
	RepairCurrent  string        `json:"repair_current,omitempty"`
	RepairDone     int           `json:"repair_done"`
	RepairTotal    int           `json:"repair_total"`
	RepairFixed    int           `json:"repair_fixed"`
	RepairError    string        `json:"repair_error,omitempty"`
	RepairFinished int           `json:"repair_finished"`
	Artwork        ArtworkStatus `json:"artwork"`
}

// ArtworkStatus is independent of the library scan and metadata repair.
type ArtworkStatus struct {
	scrape.ArtworkProgress
	Running  bool   `json:"running"`
	Error    string `json:"error,omitempty"`
	Finished int    `json:"finished"`
}

// ScrapeSettings are the library/scraper settings stored in SQLite.
type ScrapeSettings struct {
	TMDBKey        string `json:"tmdb_key,omitempty"` // only sent when replacing
	KeySet         bool   `json:"key_set"`
	BuiltinProxy   bool   `json:"builtin_proxy,omitempty"`
	TMDBAPI        string `json:"tmdb_api"`
	TMDBImage      string `json:"tmdb_image"`
	TMDBLanguage   string `json:"tmdb_language"`
	WriteNFO       bool   `json:"write_nfo"`
	DownloadImages bool   `json:"download_images"`
	ProxyMode      string `json:"proxy_mode"`
	ProxyURL       string `json:"proxy_url"`
	ReuseNFO       bool   `json:"reuse_nfo"`
	WatchEnabled   bool   `json:"watch_enabled"`
}

// DirEntry is one folder in the library folder picker.
type DirEntry struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

// ScrapeHit is one TMDB search result for manual matching.
type ScrapeHit struct {
	ID       int64  `json:"id"`
	Title    string `json:"title"`
	Year     int    `json:"year,omitempty"`
	Overview string `json:"overview,omitempty"`
	Poster   string `json:"poster,omitempty"` // image proxy URL
}

func (h *handler) scrapeRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/scrape/status", h.scrapeStatus)
	mux.HandleFunc("GET /api/libraries", h.listLibraries)
	mux.HandleFunc("POST /api/libraries", h.createLibrary)
	mux.HandleFunc("PUT /api/libraries/{id}", h.updateLibrary)
	mux.HandleFunc("DELETE /api/libraries/{id}", h.deleteLibrary)
	mux.HandleFunc("GET /api/library/settings", h.getScrapeSettings)
	mux.HandleFunc("PUT /api/library/settings", h.putScrapeSettings)
	mux.HandleFunc("GET /api/fs/dirs", h.browseDirs)
	mux.HandleFunc("POST /api/scrape/scan", h.scrapeScan)
	mux.HandleFunc("POST /api/scrape/cancel", h.scrapeCancel)
	mux.HandleFunc("POST /api/scrape/repair", h.scrapeRepair)
	mux.HandleFunc("POST /api/scrape/artwork", h.scrapeArtwork)
	mux.HandleFunc("GET /api/scrape/items", h.scrapeItems)
	mux.HandleFunc("GET /api/scrape/search", h.scrapeSearch)
	mux.HandleFunc("POST /api/scrape/match", h.scrapeMatch)
	mux.HandleFunc("POST /api/scrape/refresh", h.scrapeRefresh)
}

func (h *handler) scrapeArtwork(w http.ResponseWriter, r *http.Request) {
	if err := h.b.ScrapeArtwork(); err != nil {
		writeErr(w, r, http.StatusUnprocessableEntity, err)
		return
	}
	writeJSON(w, http.StatusAccepted, h.b.ScrapeStatus())
}

func (h *handler) scrapeStatus(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, h.b.ScrapeStatus())
}

func (h *handler) scrapeScan(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Root      string `json:"root"`
		LibraryID int64  `json:"library_id"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	root := strings.TrimSpace(req.Root)
	if req.LibraryID > 0 {
		libs, err := h.b.Libraries()
		if err != nil {
			writeErr(w, r, http.StatusServiceUnavailable, err)
			return
		}
		root = ""
		for _, l := range libs {
			if l.ID == req.LibraryID {
				root = l.Root
				break
			}
		}
		if root == "" {
			writeErr(w, r, http.StatusNotFound, i18n.Errorf(i18n.KeyLibraryNotFound))
			return
		}
	}
	if err := h.b.ScrapeStart(root); err != nil {
		writeErr(w, r, http.StatusUnprocessableEntity, err)
		return
	}
	writeJSON(w, http.StatusOK, h.b.ScrapeStatus())
}

func (h *handler) scrapeRepair(w http.ResponseWriter, r *http.Request) {
	if err := h.b.ScrapeRepair(); err != nil {
		writeErr(w, r, http.StatusUnprocessableEntity, err)
		return
	}
	writeJSON(w, http.StatusOK, h.b.ScrapeStatus())
}

func (h *handler) scrapeCancel(w http.ResponseWriter, r *http.Request) {
	h.b.ScrapeCancel()
	writeJSON(w, http.StatusOK, h.b.ScrapeStatus())
}

// scrapeItems lists movies/series filtered by match state.
func (h *handler) scrapeItems(w http.ResponseWriter, r *http.Request) {
	st := h.b.LocalLibrary()
	if st == nil {
		writeErr(w, r, http.StatusServiceUnavailable, errLocalDisabled)
		return
	}
	q := r.URL.Query()
	state := scrape.MatchState(q.Get("state"))
	limit, _ := strconv.Atoi(q.Get("limit"))
	if limit <= 0 || limit > 200 {
		limit = 80
	}
	out := make([]localItem, 0)
	for _, kind := range []scrape.Kind{scrape.KindMovie, scrape.KindSeries} {
		items, _, err := st.ListItems(scrape.Query{Kind: kind, State: state, Limit: limit, Sort: scrape.SortTitle, Visibility: h.vis(r)})
		if err != nil {
			writeErr(w, r, http.StatusInternalServerError, err)
			return
		}
		for _, it := range items {
			out = append(out, h.toLocalItem(it))
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out, "total": len(out)})
}

func (h *handler) scrapeSearch(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" {
		writeJSON(w, http.StatusOK, map[string]any{"items": []ScrapeHit{}})
		return
	}
	hits, err := h.b.ScrapeSearch(r.Context(), q, r.URL.Query().Get("kind"))
	if err != nil {
		writeErr(w, r, http.StatusBadGateway, err)
		return
	}
	for i := range hits {
		hits[i].Poster = h.localImageURL(hits[i].Poster, "w92")
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": nonNil(hits)})
}

// scrapeRefresh re-fetches metadata for an already matched item, keeping its
// automatic/manual state.
func (h *handler) scrapeRefresh(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID int64 `json:"id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.ID <= 0 {
		writeErr(w, r, http.StatusBadRequest, i18n.Errorf(i18n.KeyLibraryInvalidItemID))
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if err := h.b.ScrapeRefresh(ctx, req.ID); err != nil {
		writeErr(w, r, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (h *handler) scrapeMatch(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID     int64 `json:"id"`
		TMDBID int64 `json:"tmdb_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.ID <= 0 || req.TMDBID <= 0 {
		writeErr(w, r, http.StatusBadRequest, i18n.Errorf(i18n.KeyLibraryInvalidItemID))
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if err := h.b.ScrapeMatch(ctx, req.ID, req.TMDBID); err != nil {
		writeErr(w, r, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// localAdultScrape is the loopback-only manual trigger for adult scraping.
// It is registered on the local routes only, so the LAN listener answers 404.
func (h *handler) localAdultScrape(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ItemIDs []int64 `json:"item_ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
		writeErr(w, r, http.StatusBadRequest, fmt.Errorf("invalid request: %w", err))
		return
	}
	processed, failed, err := h.b.ManualAdultScrape(r.Context(), req.ItemIDs)
	if err != nil {
		if errors.Is(err, ErrAdultScraperDisabled) {
			writeErrCode(w, r, http.StatusForbidden, "adult_scraper_disabled", err)
			return
		}
		writeErr(w, r, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"processed": processed, "failed": failed})
}

// localItemFlags marks local items private and/or adult in bulk.
func (h *handler) localItemFlags(w http.ResponseWriter, r *http.Request) {
	var req struct {
		IDs     []int64 `json:"ids"`
		Private *bool   `json:"private"`
		Adult   *bool   `json:"adult"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.IDs) == 0 {
		writeErr(w, r, http.StatusBadRequest, i18n.Errorf(i18n.KeyLibraryInvalidItemID))
		return
	}
	for _, id := range req.IDs {
		if id <= 0 {
			writeErr(w, r, http.StatusBadRequest, i18n.Errorf(i18n.KeyLibraryInvalidItemID))
			return
		}
		if h.localItemLocked(id) {
			writePrivateLocked(w, r)
			return
		}
	}
	if req.Private == nil && req.Adult == nil {
		writeErr(w, r, http.StatusBadRequest, errors.New("private or adult flag is required"))
		return
	}
	if err := h.b.SetLocalItemFlags(req.IDs, req.Private, req.Adult); err != nil {
		writeErr(w, r, http.StatusUnprocessableEntity, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "ids": req.IDs})
}

func (h *handler) listLibraries(w http.ResponseWriter, r *http.Request) {
	libs, err := h.b.Libraries()
	if err != nil {
		writeErr(w, r, http.StatusServiceUnavailable, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": nonNil(libs)})
}

func (h *handler) createLibrary(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name     string `json:"name"`
		Path     string `json:"path"`
		Kind     string `json:"kind"`
		SourceID int64  `json:"source_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, r, http.StatusBadRequest, i18n.Errorf(i18n.KeyLibraryFolderRequired))
		return
	}
	if req.SourceID > 0 && strings.TrimSpace(req.Path) == "" {
		req.Path = "/"
	}
	if strings.TrimSpace(req.Path) == "" {
		writeErr(w, r, http.StatusBadRequest, i18n.Errorf(i18n.KeyLibraryFolderRequired))
		return
	}
	var lib *scrape.Library
	var err error
	if req.SourceID > 0 {
		lib, err = h.b.AddLibraryWithSource(req.Name, req.Path, req.Kind, req.SourceID)
	} else {
		lib, err = h.b.AddLibrary(req.Name, req.Path, req.Kind)
	}
	if err != nil {
		writeErr(w, r, http.StatusUnprocessableEntity, err)
		return
	}
	writeJSON(w, http.StatusOK, lib)
}

func (h *handler) updateLibrary(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeErr(w, r, http.StatusBadRequest, i18n.Errorf(i18n.KeyLibraryInvalidItemID))
		return
	}
	var req struct {
		Name    string `json:"name"`
		Path    string `json:"path"`
		Kind    string `json:"kind"`
		Enabled bool   `json:"enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Path) == "" {
		writeErr(w, r, http.StatusBadRequest, i18n.Errorf(i18n.KeyLibraryFolderRequired))
		return
	}
	if err := h.b.UpdateLibrary(id, req.Name, req.Path, req.Kind, req.Enabled); err != nil {
		writeErr(w, r, http.StatusUnprocessableEntity, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (h *handler) deleteLibrary(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeErr(w, r, http.StatusBadRequest, i18n.Errorf(i18n.KeyLibraryInvalidItemID))
		return
	}
	if err := h.b.DeleteLibrary(id); err != nil {
		writeErr(w, r, http.StatusUnprocessableEntity, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (h *handler) getScrapeSettings(w http.ResponseWriter, _ *http.Request) {
	s := h.b.ScrapeSettings()
	// KeySet lets the page show "configured" without exposing the secret.
	s.KeySet = h.b.ScrapeSettingsKeySet()
	writeJSON(w, http.StatusOK, s)
}

func (h *handler) putScrapeSettings(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		writeErr(w, r, http.StatusBadRequest, fmt.Errorf("invalid request: %w", err))
		return
	}
	var s ScrapeSettings
	if err := json.Unmarshal(body, &s); err != nil {
		writeErr(w, r, http.StatusBadRequest, fmt.Errorf("invalid request: %w", err))
		return
	}
	// Older clients (e.g. the Flutter settings page) do not send the newer
	// proxy / NFO-reuse fields; keep the stored values instead of resetting.
	var present map[string]json.RawMessage
	_ = json.Unmarshal(body, &present)
	cur := h.b.ScrapeSettings()
	if _, ok := present["proxy_mode"]; !ok {
		s.ProxyMode = cur.ProxyMode
	}
	if _, ok := present["proxy_url"]; !ok {
		s.ProxyURL = cur.ProxyURL
	}
	if _, ok := present["reuse_nfo"]; !ok {
		s.ReuseNFO = cur.ReuseNFO
	}
	if _, ok := present["watch_enabled"]; !ok {
		s.WatchEnabled = cur.WatchEnabled
	}
	if err := h.b.SaveScrapeSettings(s); err != nil {
		writeErr(w, r, http.StatusUnprocessableEntity, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (h *handler) browseDirs(w http.ResponseWriter, r *http.Request) {
	dirs, err := h.b.BrowseDirs(r.URL.Query().Get("path"))
	if err != nil {
		writeErr(w, r, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": nonNil(dirs)})
}
