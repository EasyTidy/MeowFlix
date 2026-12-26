package ui

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/EasyTidy/MeowFlix/internal/i18n"
	"github.com/EasyTidy/MeowFlix/internal/trakt"
	"github.com/EasyTidy/MeowFlix/internal/traktsync"
)

func TestTraktSyncErrorInfoLocalizesAndClassifies(t *testing.T) {
	cases := []struct {
		name     string
		err      error
		status   int
		code     string
		contains string
	}{
		{"initial pending", traktsync.ErrInitialSyncPending, http.StatusConflict, "initial_sync_pending", "首次同步"},
		{"backoff", traktsync.ErrBackoff, http.StatusServiceUnavailable, "sync_backoff", "暂时不可用"},
		{"conflict stale", traktsync.ErrConflictStale, http.StatusConflict, "conflict_stale", "过期"},
		{"disabled", traktsync.ErrSyncDisabled, http.StatusBadGateway, "sync_disabled", "已关闭"},
		{"busy", traktsync.ErrSyncBusy, http.StatusBadGateway, "sync_busy", "正在进行"},
		{"engine", traktsync.ErrEngineNotConfigured, http.StatusBadGateway, "sync_unavailable", "同步引擎"},
		{"not connected", trakt.ErrNotConnected, http.StatusBadGateway, "trakt_not_connected", "未连接"},
		{"timeout", context.DeadlineExceeded, http.StatusGatewayTimeout, "trakt_timeout", "超时"},
		{"canceled", context.Canceled, http.StatusBadGateway, "trakt_cancelled", "已取消"},
		{"auth", &trakt.APIError{Status: http.StatusUnauthorized}, http.StatusBadGateway, "trakt_auth", "授权"},
		{"rate limit", &trakt.APIError{Status: http.StatusTooManyRequests}, http.StatusTooManyRequests, "trakt_rate_limited", "频繁"},
		{"http", &trakt.APIError{Status: http.StatusNotFound}, http.StatusBadGateway, "trakt_api_error", "HTTP 404"},
		{"generic", errors.New("trakt api down"), http.StatusBadGateway, "trakt_sync_failed", "同步失败"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			status, code, userErr := traktSyncErrorInfo(tc.err, http.StatusBadGateway)
			if status != tc.status || code != tc.code {
				t.Fatalf("status,code = %d,%q want %d,%q", status, code, tc.status, tc.code)
			}
			msg := i18n.ErrorIn(userErr, i18n.ZH)
			if !strings.Contains(msg, tc.contains) {
				t.Fatalf("localized message = %q, want substring %q", msg, tc.contains)
			}
			if strings.Contains(msg, "trakt sync:") || strings.Contains(msg, "trakt:") {
				t.Fatalf("localized message leaked raw error prefix: %q", msg)
			}
		})
	}
}
