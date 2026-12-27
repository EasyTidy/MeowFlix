package ui

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/EasyTidy/MeowFlix/internal/agent"
	"github.com/EasyTidy/MeowFlix/pkg/scrape"
)

// Local settings-shell watchlog endpoints. They are registered in routes()
// only (never in agentRoutes), so the LAN listener answers 404, and they are
// not gated by agent.watchlog.enabled: the switch only constrains AI/MCP.
func (h *handler) externalWatchRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/external-watches", h.localWatchlogList)
	mux.HandleFunc("POST /api/external-watches", h.localWatchlogCreate)
	mux.HandleFunc("PATCH /api/external-watches/{id}", h.localWatchlogUpdate)
	mux.HandleFunc("DELETE /api/external-watches/{id}", h.localWatchlogDelete)
}

type watchlogListResponse struct {
	Items  []agent.WatchlogRecord `json:"items"`
	Total  int                    `json:"total"`
	Limit  int                    `json:"limit"`
	Offset int                    `json:"offset"`
}

func parseWatchlogQuery(q url.Values) (agent.WatchlogFilter, error) {
	f := agent.WatchlogFilter{
		Query:     q.Get("query"),
		VenueKind: q.Get("venue_kind"),
		From:      q.Get("from"),
		To:        q.Get("to"),
		Sort:      q.Get("sort"),
	}
	if v := q.Get("year"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			return f, fmt.Errorf("year must be a non-negative integer")
		}
		f.Year = n
	}
	if v := q.Get("favorite"); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			return f, fmt.Errorf("favorite must be true or false")
		}
		f.Favorite = &b
	}
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			return f, fmt.Errorf("limit must be a non-negative integer")
		}
		f.Limit = n
	}
	if v := q.Get("offset"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			return f, fmt.Errorf("offset must be a non-negative integer")
		}
		f.Offset = n
	}
	const dateLayout = "2006-01-02"
	for name, val := range map[string]string{"from": f.From, "to": f.To} {
		if val == "" {
			continue
		}
		if _, err := time.Parse(dateLayout, val); err != nil {
			return f, fmt.Errorf("%s must be YYYY-MM-DD", name)
		}
	}
	switch f.Sort {
	case "", "watched_at", "rating", "added":
	default:
		return f, fmt.Errorf("sort must be watched_at, rating or added")
	}
	return f, nil
}

func writeWatchlogErr(w http.ResponseWriter, status int, code string, err error) {
	writeJSON(w, status, errorBody{Error: err.Error(), Code: code})
}

func writeWatchlogBackendErr(w http.ResponseWriter, err error) {
	if errors.Is(err, scrape.ErrExternalWatchNotFound) {
		writeWatchlogErr(w, http.StatusNotFound, "not_found", errors.New("watchlog record not found"))
		return
	}
	writeWatchlogErr(w, http.StatusBadRequest, "bad_request", err)
}

func parseWatchlogID(r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	return id, err == nil && id > 0
}

func watchlogList(h *handler, w http.ResponseWriter, r *http.Request, includeAdult bool) {
	f, err := parseWatchlogQuery(r.URL.Query())
	if err != nil {
		writeWatchlogErr(w, http.StatusBadRequest, "bad_request", err)
		return
	}
	f.IncludeAdult = includeAdult
	items, total, err := h.b.ExternalWatchList(f)
	if err != nil {
		writeWatchlogBackendErr(w, err)
		return
	}
	for i := range items {
		// Match by TMDB id when available, falling back to title + year.
		if matches, merr := h.b.ExternalWatchLocalMatches(items[i].TMDBID, items[i].Title, items[i].Year, items[i].Kind); merr == nil && len(matches) > 0 {
			items[i].LocalMatches = matches
		}
	}
	limit, offset := f.Limit, f.Offset
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	writeJSON(w, http.StatusOK, watchlogListResponse{
		Items: nonNil(items), Total: total, Limit: limit, Offset: offset,
	})
}

func watchlogCreate(h *handler, w http.ResponseWriter, r *http.Request) {
	var in agent.WatchlogInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeWatchlogErr(w, http.StatusBadRequest, "bad_request", fmt.Errorf("invalid JSON body"))
		return
	}
	in, err := agent.ParseWatchlogInput(in)
	if err != nil {
		writeWatchlogErr(w, http.StatusBadRequest, "bad_request", err)
		return
	}
	rec, dup, err := h.b.ExternalWatchCreate(in)
	if err != nil {
		writeWatchlogBackendErr(w, err)
		return
	}
	if rec != nil {
		rec.Duplicate = dup
	}
	writeJSON(w, http.StatusOK, rec)
}

func watchlogUpdate(h *handler, w http.ResponseWriter, r *http.Request, includeAdult bool) {
	id, ok := parseWatchlogID(r)
	if !ok {
		writeWatchlogErr(w, http.StatusBadRequest, "bad_request", fmt.Errorf("id must be a positive integer"))
		return
	}
	var patch agent.WatchlogPatch
	if err := json.NewDecoder(r.Body).Decode(&patch); err != nil {
		writeWatchlogErr(w, http.StatusBadRequest, "bad_request", fmt.Errorf("invalid JSON body"))
		return
	}
	patch, err := agent.ParseWatchlogPatch(patch)
	if err != nil {
		writeWatchlogErr(w, http.StatusBadRequest, "bad_request", err)
		return
	}
	rec, err := h.b.ExternalWatchUpdate(id, patch, includeAdult)
	if err != nil {
		writeWatchlogBackendErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rec)
}

func watchlogDelete(h *handler, w http.ResponseWriter, r *http.Request) {
	id, ok := parseWatchlogID(r)
	if !ok {
		writeWatchlogErr(w, http.StatusBadRequest, "bad_request", fmt.Errorf("id must be a positive integer"))
		return
	}
	if err := h.b.ExternalWatchDelete(id); err != nil {
		writeWatchlogBackendErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}

func (h *handler) localWatchlogList(w http.ResponseWriter, r *http.Request) {
	// The local UI always shows adult watchlog records (marked as adult);
	// agent.include_adult only constrains the AI surfaces.
	watchlogList(h, w, r, true)
}

func (h *handler) localWatchlogCreate(w http.ResponseWriter, r *http.Request) {
	watchlogCreate(h, w, r)
}

func (h *handler) localWatchlogUpdate(w http.ResponseWriter, r *http.Request) {
	watchlogUpdate(h, w, r, true)
}

func (h *handler) localWatchlogDelete(w http.ResponseWriter, r *http.Request) {
	watchlogDelete(h, w, r)
}
