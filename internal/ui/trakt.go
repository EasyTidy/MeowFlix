package ui

// Trakt integration endpoints used by the Media Libraries settings tab.

import (
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"strconv"

	"github.com/EasyTidy/MeowFlix/internal/traktsync"
)

// TraktStatus is the connection state shown in settings.
type TraktStatus struct {
	Configured       bool   `json:"configured"`
	Connected        bool   `json:"connected"`
	ClientID         string `json:"client_id,omitempty"`
	ClientSecretSet  bool   `json:"client_secret_set"`
	BuiltinAvailable bool   `json:"builtin_available"`
	UsingBuiltin     bool   `json:"using_builtin"`
	RedirectURI      string `json:"redirect_uri"`
	Error            string `json:"error,omitempty"`
	// Pending device authorization. The daemon keeps polling, so the shell
	// shows the code/URL from this status (also after a page reload) instead
	// of polling the token endpoint itself.
	DeviceCode      string `json:"device_code,omitempty"`
	UserCode        string `json:"user_code,omitempty"`
	VerificationURL string `json:"verification_url,omitempty"`
	// Two-way sync summary (nil when no local library is open).
	Sync *SyncSummary `json:"sync,omitempty"`
}

// SyncSummary is the two-way sync state shown in settings (design §8.3).
type SyncSummary struct {
	Enabled            bool   `json:"enabled"`
	Syncing            bool   `json:"syncing"`
	LastSyncAt         int64  `json:"last_sync_at"`
	LastError          string `json:"last_error"`
	Pending            int    `json:"pending"`
	PendingConflicts   int    `json:"pending_conflicts"`
	BackfillCandidates int    `json:"backfill_candidates"`
	NeedsInitialSync   bool   `json:"needs_initial_sync"`
	FirstSyncDone      bool   `json:"first_sync_done,omitempty"`
	NextRetryAt        int64  `json:"next_retry_at,omitempty"`
	// BackfillSkipped counts automatically backfilled episodes that could not
	// be mapped to Trakt (local-only) since the daemon started.
	BackfillSkipped int64 `json:"backfill_skipped,omitempty"`
}

// TraktAuthStart is the browser authorization URL for the PKCE flow.
type TraktAuthStart struct {
	URL         string `json:"url"`
	RedirectURI string `json:"redirect_uri"`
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
	mux.HandleFunc("POST /api/trakt/auth/start", func(w http.ResponseWriter, r *http.Request) {
		start, err := h.b.TraktStartAuth()
		if err != nil {
			writeErr(w, r, http.StatusBadGateway, err)
			return
		}
		writeJSON(w, http.StatusOK, start)
	})
	mux.HandleFunc("GET /oauth/trakt/callback", h.traktOAuthCallback)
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
	h.traktSyncRoutes(mux)
}

// traktSyncRoutes registers the two-way sync settings, action and conflict
// endpoints (design §8.3).
func (h *handler) traktSyncRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/trakt/sync", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, h.b.TraktSyncSettings())
	})
	mux.HandleFunc("PUT /api/trakt/sync", func(w http.ResponseWriter, r *http.Request) {
		var s traktsync.Settings
		if err := json.NewDecoder(r.Body).Decode(&s); err != nil {
			writeErr(w, r, http.StatusBadRequest, fmt.Errorf("invalid request: %w", err))
			return
		}
		if err := traktsync.ValidateSettings(s); err != nil {
			writeErr(w, r, http.StatusBadRequest, err)
			return
		}
		if err := h.b.SaveTraktSyncSettings(s); err != nil {
			writeErr(w, r, http.StatusUnprocessableEntity, err)
			return
		}
		writeJSON(w, http.StatusOK, h.b.TraktSyncSettings())
	})
	mux.HandleFunc("POST /api/trakt/sync/run", func(w http.ResponseWriter, r *http.Request) {
		if err := h.b.TraktSyncRun(); err != nil {
			writeTraktSyncErr(w, r, err, http.StatusBadGateway)
			return
		}
		writeJSON(w, http.StatusOK, h.b.TraktStatus())
	})
	mux.HandleFunc("GET /api/trakt/sync/preview", func(w http.ResponseWriter, r *http.Request) {
		pv, err := h.b.TraktSyncPreview(r.Context())
		if err != nil {
			writeTraktSyncErr(w, r, err, http.StatusBadGateway)
			return
		}
		if pv == nil {
			writeErr(w, r, http.StatusBadGateway, errors.New("trakt sync: preview unavailable"))
			return
		}
		writeJSON(w, http.StatusOK, pv)
	})
	mux.HandleFunc("POST /api/trakt/sync/confirm", func(w http.ResponseWriter, r *http.Request) {
		if err := h.b.TraktConfirmInitialSync(r.Context()); err != nil {
			writeTraktSyncErr(w, r, err, http.StatusBadGateway)
			return
		}
		writeJSON(w, http.StatusOK, h.b.TraktStatus())
	})
	mux.HandleFunc("GET /api/trakt/sync/conflicts", func(w http.ResponseWriter, r *http.Request) {
		list, err := h.b.TraktSyncConflicts()
		if err != nil {
			writeTraktSyncErr(w, r, err, http.StatusServiceUnavailable)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"conflicts": nonNil(list)})
	})
	mux.HandleFunc("POST /api/trakt/sync/conflicts/{id}/resolve", func(w http.ResponseWriter, r *http.Request) {
		rawID := r.PathValue("id")
		id, err := strconv.ParseInt(rawID, 10, 64)
		if err != nil || id <= 0 {
			writeErr(w, r, http.StatusBadRequest, fmt.Errorf("invalid conflict id %q", rawID))
			return
		}
		var req struct {
			Choice string `json:"choice"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, r, http.StatusBadRequest, fmt.Errorf("invalid request: %w", err))
			return
		}
		switch req.Choice {
		case "local", "remote", "farthest", "latest":
		default:
			writeErr(w, r, http.StatusBadRequest, fmt.Errorf("invalid conflict choice %q (expected local, remote, farthest or latest)", req.Choice))
			return
		}
		if err := h.b.ResolveTraktSyncConflict(id, req.Choice); err != nil {
			writeTraktSyncErr(w, r, err, http.StatusServiceUnavailable)
			return
		}
		list, err := h.b.TraktSyncConflicts()
		if err != nil {
			writeTraktSyncErr(w, r, err, http.StatusServiceUnavailable)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"conflicts": nonNil(list)})
	})
	mux.HandleFunc("GET /api/trakt/sync/backfill", func(w http.ResponseWriter, r *http.Request) {
		list, err := h.b.TraktBackfillCandidates()
		if err != nil {
			writeTraktSyncErr(w, r, err, http.StatusServiceUnavailable)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"candidates": nonNil(list)})
	})
	mux.HandleFunc("POST /api/trakt/sync/backfill/{library}/{series}/resolve", func(w http.ResponseWriter, r *http.Request) {
		rawLib := r.PathValue("library")
		libraryID, err := strconv.ParseInt(rawLib, 10, 64)
		if err != nil || libraryID < 0 {
			writeErr(w, r, http.StatusBadRequest, fmt.Errorf("invalid library id %q", rawLib))
			return
		}
		// ServeMux already percent-decodes the single path segment.
		seriesKey := r.PathValue("series")
		if seriesKey == "" {
			writeErr(w, r, http.StatusBadRequest, errors.New("series key is required"))
			return
		}
		var req struct {
			Choice string `json:"choice"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, r, http.StatusBadRequest, fmt.Errorf("invalid request: %w", err))
			return
		}
		switch req.Choice {
		case "local", "sync", "dismiss":
		default:
			writeErr(w, r, http.StatusBadRequest, fmt.Errorf("invalid backfill choice %q (expected local, sync or dismiss)", req.Choice))
			return
		}
		if err := h.b.ResolveTraktBackfill(libraryID, seriesKey, req.Choice); err != nil {
			writeTraktSyncErr(w, r, err, http.StatusServiceUnavailable)
			return
		}
		list, err := h.b.TraktBackfillCandidates()
		if err != nil {
			writeTraktSyncErr(w, r, err, http.StatusServiceUnavailable)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"candidates": nonNil(list)})
	})
}

// writeTraktSyncErr maps the sync engine's sentinel errors to stable HTTP
// statuses and machine-readable codes; other errors use fallback.
func writeTraktSyncErr(w http.ResponseWriter, r *http.Request, err error, fallback int) {
	switch {
	case errors.Is(err, traktsync.ErrInitialSyncPending):
		writeErrCode(w, r, http.StatusConflict, "initial_sync_pending", err)
	case errors.Is(err, traktsync.ErrBackoff):
		writeErrCode(w, r, http.StatusServiceUnavailable, "sync_backoff", err)
	case errors.Is(err, traktsync.ErrConflictStale):
		writeErrCode(w, r, http.StatusConflict, "conflict_stale", err)
	default:
		writeErr(w, r, fallback, err)
	}
}

// traktOAuthCallback receives the browser redirect from the Cloudflare Worker
// (GET /oauth/trakt/callback). It is public (no session) and validates the
// single-use state in the backend.
func (h *handler) traktOAuthCallback(w http.ResponseWriter, r *http.Request) {
	code := r.URL.Query().Get("code")
	state := r.URL.Query().Get("state")
	var err error
	if code == "" || state == "" {
		err = fmt.Errorf("missing authorization code or state")
	} else {
		err = h.b.TraktCompleteAuth(r.Context(), code, state)
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, traktAuthResultPage(false, err.Error()))
		return
	}
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, traktAuthResultPage(true, ""))
}

func traktAuthResultPage(ok bool, detail string) string {
	if ok {
		return `<!doctype html>
<html lang="zh-CN"><head><meta charset="utf-8"><title>MeowFlix · Trakt</title></head>
<body><main>
<h2>Trakt 授权成功</h2>
<p>Trakt authorized. 可以关闭此页面并返回 MeowFlix。</p>
</main></body></html>`
	}
	return `<!doctype html>
<html lang="zh-CN"><head><meta charset="utf-8"><title>MeowFlix · Trakt</title></head>
<body><main>
<h2>Trakt 授权失败 / Trakt authorization failed</h2>
<p>` + html.EscapeString(detail) + `</p>
<p>请返回 MeowFlix 设置页重新连接 Trakt。 / Return to MeowFlix settings and connect Trakt again.</p>
</main></body></html>`
}
