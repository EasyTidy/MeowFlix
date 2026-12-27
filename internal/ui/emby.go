package ui

// Saved Emby/Jellyfin servers: list, add, edit, delete and choose the active
// one. The YAML `server` section stays the default (active id 0).

import (
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/EasyTidy/MeowFlix/internal/i18n"
	"github.com/EasyTidy/MeowFlix/pkg/mediaserver/emby"
)

func decodeBody(r *http.Request, out any) error {
	return json.NewDecoder(r.Body).Decode(out)
}

func (h *handler) embyRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/emby/servers", h.listEmbyServers)
	mux.HandleFunc("POST /api/emby/servers", h.addEmbyServer)
	mux.HandleFunc("PUT /api/emby/servers/{id}", h.updateEmbyServer)
	mux.HandleFunc("DELETE /api/emby/servers/{id}", h.deleteEmbyServer)
	mux.HandleFunc("POST /api/emby/servers/activate", h.activateEmbyServer)
	mux.HandleFunc("POST /api/emby/servers/current", h.currentEmbyServer)
	mux.HandleFunc("GET /api/emby/servers/discover", h.discoverEmbyServers)
	mux.HandleFunc("POST /api/emby/servers/test", h.testEmbyServer)
	mux.HandleFunc("GET /api/emby/server/{id}/image", h.embyServerImage)
}

func (h *handler) listEmbyServers(w http.ResponseWriter, r *http.Request) {
	st, err := h.b.EmbyServers()
	if err != nil {
		writeErr(w, r, http.StatusInternalServerError, err)
		return
	}
	st.Servers = nonNil(st.Servers)
	writeJSON(w, http.StatusOK, st)
}

func (h *handler) addEmbyServer(w http.ResponseWriter, r *http.Request) {
	var in EmbyServerInput
	if err := decodeBody(r, &in); err != nil {
		writeErr(w, r, http.StatusBadRequest, err)
		return
	}
	id, err := h.b.SaveEmbyServer(0, in)
	if err != nil {
		writeErr(w, r, http.StatusUnprocessableEntity, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": id})
}

func (h *handler) updateEmbyServer(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeErr(w, r, http.StatusBadRequest, i18n.Errorf(i18n.KeyLibraryInvalidServerID))
		return
	}
	var in EmbyServerInput
	if err := decodeBody(r, &in); err != nil {
		writeErr(w, r, http.StatusBadRequest, err)
		return
	}
	if _, err := h.b.SaveEmbyServer(id, in); err != nil {
		writeErr(w, r, http.StatusUnprocessableEntity, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": id})
}

func (h *handler) deleteEmbyServer(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 0 {
		writeErr(w, r, http.StatusBadRequest, i18n.Errorf(i18n.KeyLibraryInvalidServerID))
		return
	}
	// id 0 addresses the config-file server, which is not in the saved table.
	if id == 0 {
		if err := h.b.ClearConfigEmbyServer(); err != nil {
			writeErr(w, r, http.StatusInternalServerError, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
		return
	}
	if err := h.b.DeleteEmbyServer(id); err != nil {
		writeErr(w, r, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

// discoverEmbyServers lists Emby/Jellyfin servers found on the local network.
func (h *handler) discoverEmbyServers(w http.ResponseWriter, r *http.Request) {
	items, err := h.b.DiscoverEmbyServers(r.Context())
	if err != nil {
		writeErr(w, r, http.StatusBadGateway, err)
		return
	}
	if items == nil {
		items = []emby.DiscoveredServer{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"servers": items})
}

// testEmbyServer checks reachability and sign-in without saving the server.
func (h *handler) testEmbyServer(w http.ResponseWriter, r *http.Request) {
	var req struct {
		EmbyServerInput
		ID int64 `json:"id"`
	}
	if err := decodeBody(r, &req); err != nil {
		writeErr(w, r, http.StatusBadRequest, err)
		return
	}
	res, err := h.b.TestEmbyServer(r.Context(), req.ID, req.EmbyServerInput)
	if err != nil {
		writeErr(w, r, http.StatusUnprocessableEntity, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// currentEmbyServer switches the runtime server without touching the config.
func (h *handler) currentEmbyServer(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID int64 `json:"id"`
	}
	if err := decodeBody(r, &req); err != nil {
		writeErr(w, r, http.StatusBadRequest, err)
		return
	}
	if err := h.b.SetCurrentEmbyServer(req.ID); err != nil {
		writeErr(w, r, http.StatusUnprocessableEntity, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"current_id": req.ID})
}

// embyServerImage proxies the server's branding splashscreen or the user's
// avatar; the page falls back to an initial when nothing is available.
func (h *handler) embyServerImage(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 0 {
		writeErr(w, r, http.StatusBadRequest, i18n.Errorf(i18n.KeyLibraryInvalidServerID))
		return
	}
	data, ctype, err := h.b.EmbyServerImage(id)
	if err != nil {
		writeErr(w, r, http.StatusNotFound, err)
		return
	}
	w.Header().Set("Content-Type", ctype)
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.Header().Set("Cache-Control", "public, max-age=3600")
	_, _ = w.Write(data)
}

func (h *handler) activateEmbyServer(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID int64 `json:"id"`
	}
	if err := decodeBody(r, &req); err != nil {
		writeErr(w, r, http.StatusBadRequest, err)
		return
	}
	if err := h.b.ActivateEmbyServer(req.ID); err != nil {
		writeErr(w, r, http.StatusUnprocessableEntity, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"active_id": req.ID})
}
