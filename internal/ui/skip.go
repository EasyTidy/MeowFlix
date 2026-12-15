package ui

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
)

// SkipMarkers is the merged marker view returned to the settings page.
type SkipMarkers struct {
	IntroStart *float64          `json:"intro_start,omitempty"`
	IntroEnd   *float64          `json:"intro_end,omitempty"`
	OutroStart *float64          `json:"outro_start,omitempty"`
	OutroEnd   *float64          `json:"outro_end,omitempty"`
	Sources    map[string]string `json:"sources,omitempty"`
	Available  bool              `json:"available"`
}

// NullableFloat distinguishes an omitted JSON field (Set=false) from an
// explicit null (Set=true, Value=nil) and a concrete number.
type NullableFloat struct {
	Set   bool
	Value *float64
}

// UnmarshalJSON implements json.Unmarshaler.
func (n *NullableFloat) UnmarshalJSON(b []byte) error {
	n.Set = true
	if string(b) == "null" {
		n.Value = nil
		return nil
	}
	var f float64
	if err := json.Unmarshal(b, &f); err != nil {
		return fmt.Errorf("skip marker time: %w", err)
	}
	n.Value = &f
	return nil
}

// SkipMarkerInput is the PUT /api/skip/markers body (one field per time).
type SkipMarkerInput struct {
	IntroStart NullableFloat `json:"intro_start"`
	IntroEnd   NullableFloat `json:"intro_end"`
	OutroStart NullableFloat `json:"outro_start"`
	OutroEnd   NullableFloat `json:"outro_end"`
}

func (h *handler) skipRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/skip/markers", h.getSkipMarkers)
	mux.HandleFunc("PUT /api/skip/markers", h.putSkipMarkers)
	mux.HandleFunc("POST /api/local/skip", h.localSkip)
}

func skipQueryTarget(r *http.Request) (int64, string, error) {
	var itemID int64
	if q := strings.TrimSpace(r.URL.Query().Get("item_id")); q != "" {
		id, err := strconv.ParseInt(q, 10, 64)
		if err != nil || id <= 0 {
			return 0, "", fmt.Errorf("invalid item_id %q", q)
		}
		itemID = id
	}
	target := strings.TrimSpace(r.URL.Query().Get("target"))
	if itemID == 0 && target == "" {
		return 0, "", fmt.Errorf("item_id or target is required")
	}
	return itemID, target, nil
}

func (h *handler) getSkipMarkers(w http.ResponseWriter, r *http.Request) {
	itemID, target, err := skipQueryTarget(r)
	if err != nil {
		writeErr(w, r, http.StatusBadRequest, err)
		return
	}
	m, err := h.b.SkipMarkers(r.Context(), itemID, target)
	if err != nil {
		writeErr(w, r, http.StatusUnprocessableEntity, err)
		return
	}
	writeJSON(w, http.StatusOK, m)
}

func (h *handler) putSkipMarkers(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ItemID int64  `json:"item_id"`
		Target string `json:"target"`
		SkipMarkerInput
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, r, http.StatusBadRequest, fmt.Errorf("invalid request: %w", err))
		return
	}
	req.Target = strings.TrimSpace(req.Target)
	if req.ItemID <= 0 && req.Target == "" {
		writeErr(w, r, http.StatusBadRequest, fmt.Errorf("item_id or target is required"))
		return
	}
	if err := h.b.SaveSkipMarkers(r.Context(), req.ItemID, req.Target, req.SkipMarkerInput); err != nil {
		writeErr(w, r, http.StatusUnprocessableEntity, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (h *handler) localSkip(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Kind string `json:"kind"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, r, http.StatusBadRequest, fmt.Errorf("invalid request: %w", err))
		return
	}
	kind := strings.ToLower(strings.TrimSpace(req.Kind))
	if kind != "intro" && kind != "outro" {
		writeErr(w, r, http.StatusBadRequest, fmt.Errorf("kind must be intro or outro"))
		return
	}
	if err := h.b.LocalSkip(kind); err != nil {
		writeErr(w, r, http.StatusUnprocessableEntity, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// Keep context imported for interface signatures in server.go.
var _ = context.Background
