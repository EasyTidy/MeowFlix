package ui

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"github.com/EasyTidy/MeowFlix/pkg/scrape"
)

// Cinema-mode clip management endpoints. They edit this machine's clip index
// and the extra clips folder, so they are registered on the loopback settings
// router only (never in agentRoutes, so the LAN listener answers 404).
func (h *handler) cinemaRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/cinema/clips", h.cinemaClipsList)
	mux.HandleFunc("PATCH /api/cinema/clips/{id}", h.cinemaClipUpdate)
	mux.HandleFunc("DELETE /api/cinema/clips/{id}", h.cinemaClipDelete)
	mux.HandleFunc("POST /api/cinema/clips/rescan", h.cinemaClipsRescan)
}

func cinemaClipID(r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	return id, err == nil && id > 0
}

func writeCinemaErr(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, scrape.ErrCinemaClipNotFound) {
		writeErrCode(w, r, http.StatusNotFound, "not_found", errors.New("cinema clip not found"))
		return
	}
	writeErr(w, r, http.StatusUnprocessableEntity, err)
}

func (h *handler) cinemaClipsList(w http.ResponseWriter, r *http.Request) {
	clips, err := h.b.CinemaClips()
	if err != nil {
		writeErr(w, r, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": nonNil(clips), "total": len(clips)})
}

func (h *handler) cinemaClipUpdate(w http.ResponseWriter, r *http.Request) {
	id, ok := cinemaClipID(r)
	if !ok {
		writeErr(w, r, http.StatusBadRequest, fmt.Errorf("invalid clip id"))
		return
	}
	var req struct {
		Private *bool `json:"private"`
		Adult   *bool `json:"adult"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, r, http.StatusBadRequest, fmt.Errorf("invalid JSON body"))
		return
	}
	if err := h.b.UpdateCinemaClipFlags(id, req.Private, req.Adult); err != nil {
		writeCinemaErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (h *handler) cinemaClipDelete(w http.ResponseWriter, r *http.Request) {
	id, ok := cinemaClipID(r)
	if !ok {
		writeErr(w, r, http.StatusBadRequest, fmt.Errorf("invalid clip id"))
		return
	}
	if err := h.b.DeleteCinemaClip(id); err != nil {
		writeCinemaErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}

func (h *handler) cinemaClipsRescan(w http.ResponseWriter, r *http.Request) {
	if err := h.b.RescanCinemaClips(); err != nil {
		writeErr(w, r, http.StatusUnprocessableEntity, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}
