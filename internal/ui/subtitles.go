package ui

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"

	"github.com/EasyTidy/MeowFlix/pkg/scrape"
)

func (h *handler) subtitleRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/local/item/{id}/subtitle-pref", h.subtitlePrefGet)
	mux.HandleFunc("PUT /api/local/item/{id}/subtitle-pref", h.subtitlePrefSave)
	mux.HandleFunc("GET /api/local/series/subtitle-pref", h.seriesSubtitlePrefGet)
	mux.HandleFunc("PUT /api/local/series/subtitle-pref", h.seriesSubtitlePrefSave)
	mux.HandleFunc("POST /api/local/subtitles/mount", h.subtitleMount)
}

func (h *handler) subtitlePrefGet(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeErr(w, r, http.StatusBadRequest, errInvalidID)
		return
	}
	pref, err := h.b.LocalSubtitlePref(id)
	if err != nil {
		writeErr(w, r, http.StatusServiceUnavailable, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"pref": pref})
}

func (h *handler) subtitlePrefSave(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeErr(w, r, http.StatusBadRequest, errInvalidID)
		return
	}
	var pref scrape.SubtitlePref
	if err := json.NewDecoder(r.Body).Decode(&pref); err != nil {
		writeErr(w, r, http.StatusBadRequest, fmt.Errorf("invalid request: %w", err))
		return
	}
	pref.ItemID = id
	if !scrape.ValidSubtitleKind(pref.TrackKind) {
		writeErr(w, r, http.StatusBadRequest, fmt.Errorf("unsupported track_kind %q", pref.TrackKind))
		return
	}
	if err := h.b.SaveLocalSubtitlePref(pref); err != nil {
		writeErr(w, r, http.StatusServiceUnavailable, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"pref": pref})
}

func (h *handler) seriesSubtitlePrefGet(w http.ResponseWriter, r *http.Request) {
	key := r.URL.Query().Get("key")
	if key == "" {
		writeErr(w, r, http.StatusBadRequest, fmt.Errorf("missing key"))
		return
	}
	pref, err := h.b.LocalSeriesSubtitlePref(key)
	if err != nil {
		writeErr(w, r, http.StatusServiceUnavailable, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"pref": pref})
}

func (h *handler) seriesSubtitlePrefSave(w http.ResponseWriter, r *http.Request) {
	var pref scrape.SeriesSubtitlePref
	if err := json.NewDecoder(r.Body).Decode(&pref); err != nil {
		writeErr(w, r, http.StatusBadRequest, fmt.Errorf("invalid request: %w", err))
		return
	}
	if pref.SeriesKey == "" {
		writeErr(w, r, http.StatusBadRequest, fmt.Errorf("missing series_key"))
		return
	}
	if err := h.b.SaveLocalSeriesSubtitlePref(pref); err != nil {
		writeErr(w, r, http.StatusServiceUnavailable, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"pref": pref})
}

func (h *handler) subtitleMount(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Path string `json:"path"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Path == "" {
		writeErr(w, r, http.StatusBadRequest, fmt.Errorf("path is required"))
		return
	}
	sub, err := h.b.MountSubtitle(r.Context(), req.Path)
	if err != nil {
		writeErr(w, r, http.StatusUnprocessableEntity, err)
		return
	}
	writeJSON(w, http.StatusOK, sub)
}
