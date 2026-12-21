package ui

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/EasyTidy/MeowFlix/internal/i18n"
	"github.com/EasyTidy/MeowFlix/pkg/scrape"
)

func writePlaylistErr(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, scrape.ErrPlaylistNotFound):
		writeErr(w, r, http.StatusNotFound, i18n.Errorf(i18n.KeyLibraryPlaylistNotFound))
	case errors.Is(err, scrape.ErrPlaylistOrder):
		writeErr(w, r, http.StatusBadRequest, i18n.Errorf(i18n.KeyLibraryPlaylistInvalidOrder))
	default:
		writeErr(w, r, http.StatusUnprocessableEntity, err)
	}
}

func playlistPathID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeErr(w, r, http.StatusBadRequest, errInvalidID)
		return 0, false
	}
	return id, true
}

func (h *handler) localPlaylists(w http.ResponseWriter, r *http.Request) {
	st := h.b.LocalLibrary()
	if st == nil {
		writeErr(w, r, http.StatusServiceUnavailable, errLocalDisabled)
		return
	}
	list, err := st.Playlists()
	if err != nil {
		writeErr(w, r, http.StatusInternalServerError, err)
		return
	}
	if list == nil {
		list = []scrape.Playlist{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": list, "total": len(list)})
}

func (h *handler) localPlaylist(w http.ResponseWriter, r *http.Request) {
	st := h.b.LocalLibrary()
	if st == nil {
		writeErr(w, r, http.StatusServiceUnavailable, errLocalDisabled)
		return
	}
	id, ok := playlistPathID(w, r)
	if !ok {
		return
	}
	p, err := st.Playlist(id)
	if err != nil {
		writeErr(w, r, http.StatusInternalServerError, err)
		return
	}
	if p == nil {
		writeErr(w, r, http.StatusNotFound, i18n.Errorf(i18n.KeyLibraryPlaylistNotFound))
		return
	}
	items, err := st.PlaylistItems(id)
	if err != nil {
		writePlaylistErr(w, r, err)
		return
	}
	items = filterVisible(items, h.vis(r))
	out := make([]localItem, 0, len(items))
	for _, it := range items {
		out = append(out, h.toLocalItem(it))
	}
	out = h.decorateWatch(st, out)
	writeJSON(w, http.StatusOK, map[string]any{"playlist": p, "items": out})
}

func (h *handler) localPlaylistCreate(w http.ResponseWriter, r *http.Request) {
	st := h.b.LocalLibrary()
	if st == nil {
		writeErr(w, r, http.StatusServiceUnavailable, errLocalDisabled)
		return
	}
	var req struct {
		Name string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, r, http.StatusBadRequest, i18n.Errorf(i18n.KeyLibraryPlaylistNameRequired))
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		writeErr(w, r, http.StatusBadRequest, i18n.Errorf(i18n.KeyLibraryPlaylistNameRequired))
		return
	}
	p, err := st.CreatePlaylist(name)
	if err != nil {
		writeErr(w, r, http.StatusUnprocessableEntity, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"playlist": p})
}

func (h *handler) localPlaylistRename(w http.ResponseWriter, r *http.Request) {
	st := h.b.LocalLibrary()
	if st == nil {
		writeErr(w, r, http.StatusServiceUnavailable, errLocalDisabled)
		return
	}
	id, ok := playlistPathID(w, r)
	if !ok {
		return
	}
	var req struct {
		Name string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, r, http.StatusBadRequest, i18n.Errorf(i18n.KeyLibraryPlaylistNameRequired))
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		writeErr(w, r, http.StatusBadRequest, i18n.Errorf(i18n.KeyLibraryPlaylistNameRequired))
		return
	}
	if err := st.RenamePlaylist(id, name); err != nil {
		writePlaylistErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok"})
}

func (h *handler) localPlaylistDelete(w http.ResponseWriter, r *http.Request) {
	st := h.b.LocalLibrary()
	if st == nil {
		writeErr(w, r, http.StatusServiceUnavailable, errLocalDisabled)
		return
	}
	id, ok := playlistPathID(w, r)
	if !ok {
		return
	}
	if err := st.DeletePlaylist(id); err != nil {
		writePlaylistErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok"})
}

func (h *handler) localPlaylistAdd(w http.ResponseWriter, r *http.Request) {
	st := h.b.LocalLibrary()
	if st == nil {
		writeErr(w, r, http.StatusServiceUnavailable, errLocalDisabled)
		return
	}
	id, ok := playlistPathID(w, r)
	if !ok {
		return
	}
	var req struct {
		ItemID int64 `json:"item_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.ItemID <= 0 {
		writeErr(w, r, http.StatusBadRequest, errInvalidID)
		return
	}
	if h.localItemLocked(req.ItemID) {
		writePrivateLocked(w, r)
		return
	}
	added, err := st.AddToPlaylist(id, req.ItemID)
	if err != nil {
		writePlaylistErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "added": added})
}

func (h *handler) localPlaylistRemove(w http.ResponseWriter, r *http.Request) {
	st := h.b.LocalLibrary()
	if st == nil {
		writeErr(w, r, http.StatusServiceUnavailable, errLocalDisabled)
		return
	}
	id, ok := playlistPathID(w, r)
	if !ok {
		return
	}
	itemID, err := strconv.ParseInt(r.PathValue("item"), 10, 64)
	if err != nil || itemID <= 0 {
		writeErr(w, r, http.StatusBadRequest, errInvalidID)
		return
	}
	if h.localItemLocked(itemID) {
		writePrivateLocked(w, r)
		return
	}
	if err := st.RemoveFromPlaylist(id, itemID); err != nil {
		writePlaylistErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok"})
}

func (h *handler) localPlaylistReorder(w http.ResponseWriter, r *http.Request) {
	st := h.b.LocalLibrary()
	if st == nil {
		writeErr(w, r, http.StatusServiceUnavailable, errLocalDisabled)
		return
	}
	id, ok := playlistPathID(w, r)
	if !ok {
		return
	}
	var req struct {
		ItemIDs []int64 `json:"item_ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.ItemIDs == nil {
		writeErr(w, r, http.StatusBadRequest, i18n.Errorf(i18n.KeyLibraryPlaylistInvalidOrder))
		return
	}
	for _, itemID := range req.ItemIDs {
		if h.localItemLocked(itemID) {
			writePrivateLocked(w, r)
			return
		}
	}
	if err := st.ReorderPlaylist(id, req.ItemIDs); err != nil {
		writePlaylistErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok"})
}
