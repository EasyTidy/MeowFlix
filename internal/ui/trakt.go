package ui

// Trakt integration endpoints used by the Media Libraries settings tab.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"

	"github.com/EasyTidy/MeowFlix/internal/i18n"
	"github.com/EasyTidy/MeowFlix/internal/trakt"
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
	status, code, userErr := traktSyncErrorInfo(err, fallback)
	writeErrCode(w, r, status, code, userErr)
}

// traktSyncErrorInfo maps sync failures to stable codes and localized
// messages, so the shell never has to show raw "trakt sync: ..." text.
func traktSyncErrorInfo(err error, fallback int) (int, string, error) {
	switch {
	case errors.Is(err, traktsync.ErrInitialSyncPending):
		return http.StatusConflict, "initial_sync_pending", i18n.Errorf(i18n.KeyTraktSyncInitialPending)
	case errors.Is(err, traktsync.ErrBackoff):
		return http.StatusServiceUnavailable, "sync_backoff", i18n.Errorf(i18n.KeyTraktSyncBackoff)
	case errors.Is(err, traktsync.ErrConflictStale):
		return http.StatusConflict, "conflict_stale", i18n.Errorf(i18n.KeyTraktSyncConflictStale)
	case errors.Is(err, traktsync.ErrSyncDisabled):
		return fallback, "sync_disabled", i18n.Errorf(i18n.KeyTraktSyncDisabled)
	case errors.Is(err, traktsync.ErrSyncBusy):
		return fallback, "sync_busy", i18n.Errorf(i18n.KeyTraktSyncBusy)
	case errors.Is(err, traktsync.ErrEngineNotConfigured):
		return fallback, "sync_unavailable", i18n.Errorf(i18n.KeyTraktSyncEngineUnavailable)
	case errors.Is(err, trakt.ErrNotConnected):
		return fallback, "trakt_not_connected", i18n.Errorf(i18n.KeyTraktSyncNotConnected)
	case errors.Is(err, context.DeadlineExceeded):
		return http.StatusGatewayTimeout, "trakt_timeout", i18n.Errorf(i18n.KeyTraktSyncTimeout)
	case errors.Is(err, context.Canceled):
		return fallback, "trakt_cancelled", i18n.Errorf(i18n.KeyTraktSyncCanceled)
	}
	var apiErr *trakt.APIError
	if errors.As(err, &apiErr) {
		switch {
		case apiErr.Status == http.StatusUnauthorized, apiErr.Status == http.StatusForbidden:
			return fallback, "trakt_auth", i18n.Errorf(i18n.KeyTraktSyncAuth)
		case apiErr.Status == http.StatusTooManyRequests:
			return http.StatusTooManyRequests, "trakt_rate_limited", i18n.Errorf(i18n.KeyTraktSyncRateLimited)
		case apiErr.Status >= 500:
			return fallback, "trakt_server_error", i18n.Errorf(i18n.KeyTraktSyncHTTPStatus, apiErr.Status)
		default:
			return fallback, "trakt_api_error", i18n.Errorf(i18n.KeyTraktSyncHTTPStatus, apiErr.Status)
		}
	}
	var netErr net.Error
	if errors.As(err, &netErr) || errors.Is(err, io.EOF) {
		return fallback, "trakt_network", i18n.Errorf(i18n.KeyTraktSyncNetwork)
	}
	return fallback, "trakt_sync_failed", i18n.Errorf(i18n.KeyTraktSyncFailed)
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
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Security-Policy",
		"default-src 'none'; style-src 'unsafe-inline'; img-src data:; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, traktAuthResultPage(false, err.Error()))
		return
	}
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, traktAuthResultPage(true, ""))
}

func traktAuthErrorHint(detail string) string {
	lower := strings.ToLower(detail)
	switch {
	case strings.Contains(lower, "not allowed to sign in to this client"):
		return "当前授权的 Trakt 账号不在该应用的允许名单中。请使用应用所有者账号，或先把该账号加入 Trakt 应用的开发用户列表后重试。"
	case strings.Contains(lower, "invalid_grant"):
		return "Trakt 授权已失效或授权码已被使用，请返回 MeowFlix 重新发起连接。"
	case strings.Contains(lower, "state"):
		return "授权请求已过期或状态校验失败，请返回 MeowFlix 重新点击「连接 Trakt」。"
	case strings.Contains(lower, "missing authorization"):
		return "授权回调缺少必要参数，请返回 MeowFlix 重新发起连接。"
	default:
		return "授权回调校验失败，请返回 MeowFlix 设置页重新连接 Trakt。"
	}
}

func traktAuthResultPage(ok bool, detail string) string {
	title, subtitle, lead := "Trakt 授权失败", "Trakt authorization failed", traktAuthErrorHint(detail)
	hintZh := "请返回 MeowFlix 设置页重新连接 Trakt。"
	hintEn := "Return to MeowFlix settings and connect Trakt again."
	details := ""
	bodyClass := "fail"
	badge := `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M12 3 3.5 18h17L12 3Z"/><path d="M12 9v4"/><circle cx="12" cy="15.6" r=".8" fill="currentColor" stroke="none"/></svg>`
	if ok {
		title, subtitle = "Trakt 授权成功", "Trakt connected"
		lead = "已成功连接 Trakt 账号，可以关闭此页面并返回 MeowFlix。"
		hintZh = "回到 MeowFlix 设置页后，可继续开启双向同步并预览首次同步。"
		hintEn = "You can safely close this tab and return to MeowFlix."
		details = `<div class="done"><span class="dot"></span>授权已完成 · Authorization complete</div>`
		bodyClass = "ok"
		badge = `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="m5 12.5 4.2 4.2L19 7"/></svg>`
	} else {
		details = `<details><summary>技术详情</summary><div class="rows"><div class="row"><span class="key">detail</span><code>` + html.EscapeString(detail) + `</code></div></div></details>`
	}
	return `<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="robots" content="noindex">
<title>MeowFlix · ` + title + `</title>
<style>
  :root {
    color-scheme: light dark;
    --bg: #f4efe7;
    --bg-glow: rgba(214, 138, 74, 0.16);
    --card: rgba(255, 255, 255, 0.9);
    --border: rgba(60, 42, 24, 0.1);
    --text: #2b2118;
    --muted: #74665a;
    --faint: #9a8c7e;
    --accent: #c2652a;
    --soft: #fbf3e8;
    --code-bg: rgba(60, 42, 24, 0.06);
    --shadow: 0 24px 70px rgba(75, 48, 22, 0.14);
  }
  @media (prefers-color-scheme: dark) {
    :root {
      --bg: #171310;
      --bg-glow: rgba(214, 138, 74, 0.12);
      --card: rgba(35, 29, 24, 0.92);
      --border: rgba(255, 232, 205, 0.1);
      --text: #f3e9dd;
      --muted: #b8a898;
      --faint: #8f8173;
      --accent: #e39a5c;
      --soft: rgba(227, 154, 92, 0.12);
      --code-bg: rgba(255, 232, 205, 0.07);
      --shadow: 0 24px 70px rgba(0, 0, 0, 0.45);
    }
  }
  body.ok {
    --accent: #3f8f5f;
    --soft: #eaf5ee;
  }
  @media (prefers-color-scheme: dark) {
    body.ok {
      --accent: #7fd4a1;
      --soft: rgba(127, 212, 161, 0.12);
    }
  }
  * { box-sizing: border-box; }
  html, body { min-height: 100%; }
  body {
    margin: 0;
    min-height: 100vh;
    display: grid;
    place-items: center;
    padding: 28px;
    font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", "PingFang SC",
      "Hiragino Sans GB", "Microsoft YaHei", sans-serif;
    color: var(--text);
    background:
      radial-gradient(720px 420px at 50% 0%, var(--bg-glow), transparent 70%),
      var(--bg);
    -webkit-font-smoothing: antialiased;
  }
  .card {
    width: min(520px, 100%);
    padding: 34px 34px 28px;
    border-radius: 24px;
    border: 1px solid var(--border);
    background: var(--card);
    box-shadow: var(--shadow);
    backdrop-filter: blur(16px);
    text-align: center;
  }
  .brand {
    display: inline-flex;
    align-items: center;
    gap: 8px;
    font-size: 13px;
    font-weight: 600;
    letter-spacing: 0.08em;
    color: var(--muted);
    text-transform: uppercase;
  }
  .brand svg { width: 20px; height: 20px; color: var(--accent); }
  .badge {
    width: 62px;
    height: 62px;
    margin: 26px auto 18px;
    display: grid;
    place-items: center;
    border-radius: 20px;
    background: var(--soft);
    color: var(--accent);
  }
  .badge svg { width: 30px; height: 30px; }
  h1 {
    margin: 0;
    font-size: 23px;
    line-height: 1.35;
    letter-spacing: -0.01em;
  }
  .sub {
    margin: 7px 0 0;
    font-size: 12px;
    color: var(--faint);
    letter-spacing: 0.04em;
  }
  .lead {
    margin: 18px auto 0;
    max-width: 390px;
    font-size: 15px;
    line-height: 1.7;
    color: var(--muted);
  }
  .hint {
    margin: 22px 0 0;
    padding: 12px 16px;
    border-radius: 13px;
    background: var(--soft);
    font-size: 13px;
    line-height: 1.65;
    color: var(--muted);
  }
  .hint span {
    display: inline-block;
    margin-top: 2px;
    font-size: 12px;
    color: var(--faint);
  }
  .done {
    margin-top: 22px;
    display: inline-flex;
    align-items: center;
    gap: 8px;
    padding: 8px 14px;
    border-radius: 999px;
    background: var(--soft);
    color: var(--accent);
    font-size: 12px;
    font-weight: 600;
  }
  .dot {
    width: 7px;
    height: 7px;
    border-radius: 50%;
    background: currentColor;
  }
  details {
    margin-top: 20px;
    text-align: left;
    border-top: 1px solid var(--border);
    padding-top: 14px;
    font-size: 12px;
    color: var(--faint);
  }
  summary {
    cursor: pointer;
    user-select: none;
    list-style: none;
    text-align: center;
    outline: none;
  }
  summary::-webkit-details-marker { display: none; }
  summary::before { content: "▸ "; }
  details[open] summary::before { content: "▾ "; }
  .rows {
    margin-top: 12px;
    padding: 10px 12px;
    border-radius: 11px;
    background: var(--code-bg);
    display: grid;
    gap: 7px;
  }
  .row {
    display: grid;
    grid-template-columns: 54px 1fr;
    gap: 8px;
    align-items: start;
  }
  .key, code {
    font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
  }
  .key { color: var(--faint); }
  code {
    color: var(--muted);
    word-break: break-all;
  }
  @media (max-width: 480px) {
    body { padding: 16px; }
    .card { padding: 28px 20px 22px; border-radius: 20px; }
  }
</style>
</head>
<body class="` + bodyClass + `">
<main class="card">
  <div class="brand">
    <svg viewBox="0 0 24 24" fill="none" aria-hidden="true"><path d="M5 8.5c1.1 0 2 .9 2 2s-.9 2-2 2-2-.9-2-2 .9-2 2-2Zm14 0c1.1 0 2 .9 2 2s-.9 2-2 2-2-.9-2-2 .9-2 2-2ZM9 5.5c1.1 0 2 .9 2 2s-.9 2-2 2-2-.9-2-2 .9-2 2-2Zm6 0c1.1 0 2 .9 2 2s-.9 2-2 2-2-.9-2-2 .9-2 2-2Zm-3 6.5c2.6 0 5 1.7 5 3.8 0 1.6-1.3 2.7-3 2.7-.8 0-1.5-.3-2-.7-.5.4-1.2.7-2 .7-1.7 0-3-1.1-3-2.7 0-2.1 2.4-3.8 5-3.8Z" fill="currentColor"/></svg>
    <span>MeowFlix</span>
  </div>
  <div class="badge" aria-hidden="true">` + badge + `</div>
  <h1>` + html.EscapeString(title) + `</h1>
  <p class="sub">` + subtitle + `</p>
  <p class="lead">` + html.EscapeString(lead) + `</p>
  <p class="hint">` + hintZh + `<br><span>` + hintEn + `</span></p>
  ` + details + `
</main>
</body>
</html>`
}
