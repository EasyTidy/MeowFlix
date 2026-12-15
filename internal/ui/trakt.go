package ui

// Trakt integration endpoints used by the Media Libraries settings tab.

import (
	"encoding/json"
	"fmt"
	"net/http"
)

// TraktStatus is the connection state shown in settings.
type TraktStatus struct {
	Configured      bool   `json:"configured"`
	Connected       bool   `json:"connected"`
	ClientID        string `json:"client_id,omitempty"`
	ClientSecretSet bool   `json:"client_secret_set"`
	Error           string `json:"error,omitempty"`
	// Pending device authorization. The daemon keeps polling, so the shell
	// shows the code/URL from this status (also after a page reload) instead
	// of polling the token endpoint itself.
	DeviceCode      string `json:"device_code,omitempty"`
	UserCode        string `json:"user_code,omitempty"`
	VerificationURL string `json:"verification_url,omitempty"`
}

// TraktDevice is a pending OAuth device-login challenge.
type TraktDevice struct {
	DeviceCode      string `json:"device_code"`
	UserCode        string `json:"user_code"`
	VerificationURL string `json:"verification_url"`
	ExpiresIn       int    `json:"expires_in"`
	Interval        int    `json:"interval"`
}

// TraktPoll is the answer to one poll of a device code.
type TraktPoll struct {
	Status string `json:"status"` // authorization_pending | slow_down | connected
}

func (h *handler) traktRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/trakt/status", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, h.b.TraktStatus())
	})
	mux.HandleFunc("POST /api/trakt/settings", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ClientID     string `json:"client_id"`
			ClientSecret string `json:"client_secret"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, r, http.StatusBadRequest, fmt.Errorf("invalid request: %w", err))
			return
		}
		if err := h.b.TraktSaveSettings(req.ClientID, req.ClientSecret); err != nil {
			writeErr(w, r, http.StatusUnprocessableEntity, err)
			return
		}
		writeJSON(w, http.StatusOK, h.b.TraktStatus())
	})
	mux.HandleFunc("POST /api/trakt/device", func(w http.ResponseWriter, r *http.Request) {
		dev, err := h.b.TraktStartDevice()
		if err != nil {
			writeErr(w, r, http.StatusBadGateway, err)
			return
		}
		writeJSON(w, http.StatusOK, dev)
	})
	mux.HandleFunc("POST /api/trakt/device/poll", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			DeviceCode string `json:"device_code"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.DeviceCode == "" {
			writeErr(w, r, http.StatusBadRequest, fmt.Errorf("device_code is required"))
			return
		}
		status, err := h.b.TraktPollDevice(req.DeviceCode)
		if err != nil {
			writeErr(w, r, http.StatusBadGateway, err)
			return
		}
		writeJSON(w, http.StatusOK, status)
	})
	mux.HandleFunc("POST /api/trakt/disconnect", func(w http.ResponseWriter, r *http.Request) {
		if err := h.b.TraktDisconnect(); err != nil {
			writeErr(w, r, http.StatusInternalServerError, err)
			return
		}
		writeJSON(w, http.StatusOK, h.b.TraktStatus())
	})
}
