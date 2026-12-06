package ui

// Scraping management API used by the settings page: status, start/cancel a
// scan, list unmatched items, search TMDB and apply a manual match.

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/EasyTidy/MeowFlix/internal/i18n"
	"github.com/EasyTidy/MeowFlix/pkg/scrape"
)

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
	mux.HandleFunc("POST /api/scrape/scan", h.scrapeScan)
	mux.HandleFunc("POST /api/scrape/cancel", h.scrapeCancel)
	mux.HandleFunc("GET /api/scrape/items", h.scrapeItems)
	mux.HandleFunc("GET /api/scrape/search", h.scrapeSearch)
	mux.HandleFunc("POST /api/scrape/match", h.scrapeMatch)
}

func (h *handler) scrapeStatus(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, h.b.ScrapeStatus())
}

func (h *handler) scrapeScan(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Root string `json:"root"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	if err := h.b.ScrapeStart(strings.TrimSpace(req.Root)); err != nil {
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
	var out []localItem
	for _, kind := range []scrape.Kind{scrape.KindMovie, scrape.KindSeries} {
		items, _, err := st.ListItems(scrape.Query{Kind: kind, State: state, Limit: limit, Sort: scrape.SortTitle})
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
	writeJSON(w, http.StatusOK, map[string]any{"items": hits})
}

func (h *handler) scrapeMatch(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID     int64 `json:"id"`
		TMDBID int64 `json:"tmdb_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.ID <= 0 || req.TMDBID <= 0 {
		writeErr(w, r, http.StatusBadRequest, i18n.Errorf("无效的条目 ID"))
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
