package ui

import "net/http"

// playersDetect returns the player executables found on this machine for the
// settings page auto-detect action.
func (h *handler) playersDetect(w http.ResponseWriter, r *http.Request) {
	paths := map[string]string{}
	if d, ok := h.b.(interface{ DetectPlayers() map[string]string }); ok {
		if got := d.DetectPlayers(); got != nil {
			paths = got
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"paths": paths})
}
