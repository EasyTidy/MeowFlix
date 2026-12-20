package ui

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"

	"github.com/EasyTidy/MeowFlix/pkg/scrape"
)

func (h *handler) sourceRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/local/sources", h.sourceList)
	mux.HandleFunc("POST /api/local/sources", h.sourceSave)
	mux.HandleFunc("PUT /api/local/sources/{id}", h.sourceSave)
	mux.HandleFunc("DELETE /api/local/sources/{id}", h.sourceDelete)
	mux.HandleFunc("POST /api/local/sources/test", h.sourceTest)
	mux.HandleFunc("GET /api/stream/{token}", h.sourceStream)
}

func maskSources(rows []scrape.MediaSourceRow) []scrape.MediaSourceRow {
	out := make([]scrape.MediaSourceRow, len(rows))
	for i, r := range rows {
		r.SecretJSON = ""
		out[i] = r
	}
	return out
}

func (h *handler) sourceList(w http.ResponseWriter, r *http.Request) {
	rows, err := h.b.MediaSources()
	if err != nil {
		writeErr(w, r, http.StatusServiceUnavailable, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"sources": maskSources(rows)})
}

func (h *handler) sourceSave(w http.ResponseWriter, r *http.Request) {
	var row scrape.MediaSourceRow
	if err := json.NewDecoder(r.Body).Decode(&row); err != nil {
		writeErr(w, r, http.StatusBadRequest, fmt.Errorf("invalid request: %w", err))
		return
	}
	if r.PathValue("id") != "" {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil || id <= 0 {
			writeErr(w, r, http.StatusBadRequest, errInvalidID)
			return
		}
		row.ID = id
	}
	if row.Kind == "" || row.Name == "" {
		writeErr(w, r, http.StatusBadRequest, fmt.Errorf("kind and name are required"))
		return
	}
	id, err := h.b.SaveMediaSource(row)
	if err != nil {
		writeErr(w, r, http.StatusServiceUnavailable, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int64{"id": id})
}

func (h *handler) sourceDelete(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeErr(w, r, http.StatusBadRequest, errInvalidID)
		return
	}
	if err := h.b.DeleteMediaSource(id); err != nil {
		writeErr(w, r, http.StatusServiceUnavailable, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (h *handler) sourceTest(w http.ResponseWriter, r *http.Request) {
	var row scrape.MediaSourceRow
	if err := json.NewDecoder(r.Body).Decode(&row); err != nil {
		writeErr(w, r, http.StatusBadRequest, fmt.Errorf("invalid request: %w", err))
		return
	}
	if err := h.b.TestMediaSource(r.Context(), row); err != nil {
		writeErr(w, r, http.StatusUnprocessableEntity, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (h *handler) sourceStream(w http.ResponseWriter, r *http.Request) {
	h.b.ServeSourceStream(w, r, r.PathValue("token"))
}
