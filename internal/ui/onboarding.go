package ui

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
)

func (h *handler) onboarding(w http.ResponseWriter, r *http.Request) {
	var req struct {
		State string `json:"state"`
	}
	if r.Method == http.MethodPut {
		dec := json.NewDecoder(r.Body)
		dec.DisallowUnknownFields()
		if dec.Decode(&req) != nil || dec.Decode(new(any)) != io.EOF || (req.State != "skipped" && req.State != "local" && req.State != "configured" && req.State != "verified") {
			writeErr(w, r, http.StatusBadRequest, errors.New("invalid onboarding state"))
			return
		}
	}
	state := "inactive"
	if b, ok := h.b.(interface{ Onboarding(string) (string, error) }); ok {
		var err error
		state, err = b.Onboarding(req.State)
		if err != nil {
			writeErr(w, r, http.StatusInternalServerError, errors.New("onboarding unavailable"))
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]string{"state": state})
}
