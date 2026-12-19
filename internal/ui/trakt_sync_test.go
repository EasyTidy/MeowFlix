package ui

import (
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"testing"

	"github.com/EasyTidy/MeowFlix/internal/traktsync"
)

func decodeJSONBody[T any](t *testing.T, body string) T {
	t.Helper()
	var v T
	if err := json.Unmarshal([]byte(body), &v); err != nil {
		t.Fatalf("decode JSON %q: %v", body, err)
	}
	return v
}

func mustSettingsJSON(t *testing.T, s traktsync.Settings) string {
	t.Helper()
	raw, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestTraktSyncSettingsAPI(t *testing.T) {
	s, b := startTest(t)
	hdr := map[string]string{"Content-Type": "application/json"}

	// GET returns the default settings with the agreed JSON keys.
	code, body := do(t, "GET", s.URL()+"api/trakt/sync", "", nil)
	if code != 200 {
		t.Fatalf("GET sync settings = %d %s", code, body)
	}
	for _, key := range []string{
		`"enabled":true`, `"interval_minutes":15`, `"progress_policy":"farthest"`,
		`"watched_policy":"watched_wins"`, `"rating_policy":"latest"`,
		`"allow_reset":true`, `"series_backfill":"ask"`, `"realtime_status":true`,
	} {
		if !strings.Contains(body, key) {
			t.Fatalf("default settings JSON missing %s: %s", key, body)
		}
	}
	got := decodeJSONBody[traktsync.Settings](t, body)
	if got != traktsync.DefaultSettings() {
		t.Fatalf("default settings = %+v, want %+v", got, traktsync.DefaultSettings())
	}

	// PUT saves and returns the updated settings.
	custom := traktsync.Settings{
		Enabled:         false,
		IntervalMinutes: 30,
		Progress:        traktsync.ProgressLocal,
		Watched:         traktsync.WatchedAsk,
		Rating:          traktsync.RatingRemote,
		AllowReset:      false,
		SeriesBackfill:  traktsync.BackfillOff,
	}
	code, body = do(t, "PUT", s.URL()+"api/trakt/sync", mustSettingsJSON(t, custom), hdr)
	if code != 200 {
		t.Fatalf("PUT sync settings = %d %s", code, body)
	}
	if got := decodeJSONBody[traktsync.Settings](t, body); got != custom {
		t.Fatalf("PUT response = %+v, want %+v", got, custom)
	}
	if b.syncSaveCalls != 1 || b.syncSettings != custom {
		t.Fatalf("backend saved = %+v (calls %d), want %+v", b.syncSettings, b.syncSaveCalls, custom)
	}

	// Invalid JSON, policy or interval is rejected with 400 before the backend.
	invalid := []struct {
		name string
		body string
	}{
		{"malformed JSON", `{"enabled":`},
		{"progress policy", strings.Replace(mustSettingsJSON(t, custom), `"progress_policy":"local"`, `"progress_policy":"bogus"`, 1)},
		{"watched policy", strings.Replace(mustSettingsJSON(t, custom), `"watched_policy":"ask"`, `"watched_policy":"bogus"`, 1)},
		{"rating policy", strings.Replace(mustSettingsJSON(t, custom), `"rating_policy":"remote"`, `"rating_policy":"bogus"`, 1)},
		{"backfill policy", strings.Replace(mustSettingsJSON(t, custom), `"series_backfill":"off"`, `"series_backfill":"bogus"`, 1)},
		{"interval", strings.Replace(mustSettingsJSON(t, custom), `"interval_minutes":30`, `"interval_minutes":7`, 1)},
	}
	for _, tc := range invalid {
		code, body := do(t, "PUT", s.URL()+"api/trakt/sync", tc.body, hdr)
		if code != 400 {
			t.Fatalf("%s: PUT = %d %s, want 400", tc.name, code, body)
		}
	}
	if b.syncSaveCalls != 1 {
		t.Fatalf("invalid puts reached backend: calls = %d", b.syncSaveCalls)
	}

	// A backend save failure (e.g. no local library) is reported as 422.
	b.syncSaveErr = errors.New("local library disabled")
	code, body = do(t, "PUT", s.URL()+"api/trakt/sync", mustSettingsJSON(t, custom), hdr)
	if code != 422 {
		t.Fatalf("save failure = %d %s, want 422", code, body)
	}
}

func TestTraktSyncRunEndpoint(t *testing.T) {
	s, b := startTest(t)
	hdr := map[string]string{"Content-Type": "application/json"}

	b.traktStatus = TraktStatus{
		Connected: true,
		Sync: &SyncSummary{
			Enabled: true, Syncing: false, LastSyncAt: 1700, Pending: 2,
			PendingConflicts: 1, BackfillCandidates: 3, NeedsInitialSync: false,
		},
	}
	code, body := do(t, "POST", s.URL()+"api/trakt/sync/run", "{}", hdr)
	if code != 200 {
		t.Fatalf("sync run = %d %s", code, body)
	}
	if b.syncRunCalls != 1 {
		t.Fatalf("sync run calls = %d, want 1", b.syncRunCalls)
	}
	status := decodeJSONBody[TraktStatus](t, body)
	if status.Sync == nil || status.Sync.LastSyncAt != 1700 || status.Sync.Pending != 2 ||
		status.Sync.PendingConflicts != 1 || status.Sync.BackfillCandidates != 3 {
		t.Fatalf("run response status = %+v (sync %+v)", status, status.Sync)
	}

	// Error mapping: initial confirmation, backoff, stale conflict and generic.
	errorCases := []struct {
		name   string
		err    error
		status int
		code   string
	}{
		{"initial sync pending", traktsync.ErrInitialSyncPending, 409, "initial_sync_pending"},
		{"backoff", traktsync.ErrBackoff, 503, "sync_backoff"},
		{"conflict stale", traktsync.ErrConflictStale, 409, "conflict_stale"},
		{"upstream failure", errors.New("trakt api down"), 502, ""},
	}
	for _, tc := range errorCases {
		b.syncRunErr = tc.err
		code, body := do(t, "POST", s.URL()+"api/trakt/sync/run", "{}", hdr)
		if code != tc.status {
			t.Fatalf("%s: status = %d %s, want %d", tc.name, code, body, tc.status)
		}
		errBody := decodeJSONBody[errorBody](t, body)
		if tc.code != "" && errBody.Code != tc.code {
			t.Fatalf("%s: code = %q, want %q (%s)", tc.name, errBody.Code, tc.code, body)
		}
	}
	b.syncRunErr = nil

	// Preview returns the preview JSON and maps errors the same way.
	b.syncPreview = &traktsync.Preview{
		WatchedRemote: 4, WatchedLocal: 2, ProgressConflicts: 1, RatingConflicts: 1,
		Unmatched: 1, BackfillSeries: 1, BackfillEpisodes: 3,
		Examples: []string{"movie:1 progress: local 5 vs trakt 10"},
	}
	code, body = do(t, "GET", s.URL()+"api/trakt/sync/preview", "", nil)
	if code != 200 {
		t.Fatalf("preview = %d %s", code, body)
	}
	for _, key := range []string{
		`"watched_remote":4`, `"watched_local":2`, `"progress_conflicts":1`,
		`"rating_conflicts":1`, `"unmatched":1`, `"backfill_series":1`,
		`"backfill_episodes":3`, `"examples":["movie:1 progress: local 5 vs trakt 10"]`,
	} {
		if !strings.Contains(body, key) {
			t.Fatalf("preview JSON missing %s: %s", key, body)
		}
	}
	b.syncPreviewErr = traktsync.ErrInitialSyncPending
	code, body = do(t, "GET", s.URL()+"api/trakt/sync/preview", "", nil)
	if code != 409 || decodeJSONBody[errorBody](t, body).Code != "initial_sync_pending" {
		t.Fatalf("preview initial pending = %d %s", code, body)
	}
	b.syncPreviewErr = nil

	// Confirm returns the fresh status and maps errors.
	code, body = do(t, "POST", s.URL()+"api/trakt/sync/confirm", "{}", hdr)
	if code != 200 || b.syncConfirmCalls != 1 {
		t.Fatalf("confirm = %d %s (calls %d)", code, body, b.syncConfirmCalls)
	}
	status = decodeJSONBody[TraktStatus](t, body)
	if status.Sync == nil {
		t.Fatalf("confirm response missing sync: %s", body)
	}
	b.syncConfirmErr = errors.New("invalid authorization state")
	code, body = do(t, "POST", s.URL()+"api/trakt/sync/confirm", "{}", hdr)
	if code != 502 {
		t.Fatalf("confirm failure = %d %s, want 502", code, body)
	}
}

func TestTraktSyncConflictsAPI(t *testing.T) {
	s, b := startTest(t)
	hdr := map[string]string{"Content-Type": "application/json"}

	b.syncConflicts = []traktsync.Conflict{
		{
			ID: 7, Entity: "movie:101", Field: "progress",
			LocalValue: "5", RemoteValue: "10", LocalAt: 100, RemoteAt: 200,
			Resolution: "pending", CreatedAt: 300,
		},
		{
			ID: 3, Entity: "episode:202:1:2", Field: "rating",
			LocalValue: "8", RemoteValue: "6", LocalAt: 50, RemoteAt: 60,
			Resolution: "auto:latest", ResolvedValue: "8", CreatedAt: 70, ResolvedAt: 70,
		},
	}
	code, body := do(t, "GET", s.URL()+"api/trakt/sync/conflicts", "", nil)
	if code != 200 {
		t.Fatalf("conflicts = %d %s", code, body)
	}
	for _, key := range []string{`"conflicts"`, `"local_value":"5"`, `"remote_value":"10"`, `"resolution":"pending"`, `"resolved_value":"8"`, `"created_at":300`, `"resolved_at":70`} {
		if !strings.Contains(body, key) {
			t.Fatalf("conflicts JSON missing %s: %s", key, body)
		}
	}
	list := decodeJSONBody[struct {
		Conflicts []traktsync.Conflict `json:"conflicts"`
	}](t, body)
	if len(list.Conflicts) != 2 || list.Conflicts[0].ID != 7 || list.Conflicts[1].ResolvedValue != "8" {
		t.Fatalf("conflicts = %+v", list.Conflicts)
	}

	// Resolve records the id and choice and returns the refreshed list.
	code, body = do(t, "POST", s.URL()+"api/trakt/sync/conflicts/7/resolve", `{"choice":"remote"}`, hdr)
	if code != 200 {
		t.Fatalf("resolve = %d %s", code, body)
	}
	if b.resolveConflictID != 7 || b.resolveConflict != "remote" {
		t.Fatalf("backend resolve = id %d choice %q", b.resolveConflictID, b.resolveConflict)
	}
	if !strings.Contains(body, `"conflicts"`) {
		t.Fatalf("resolve response missing conflicts: %s", body)
	}

	// Choice and id validation happens before the backend.
	for _, tc := range []struct {
		name string
		path string
		body string
	}{
		{"invalid id", "api/trakt/sync/conflicts/abc/resolve", `{"choice":"local"}`},
		{"zero id", "api/trakt/sync/conflicts/0/resolve", `{"choice":"local"}`},
		{"negative id", "api/trakt/sync/conflicts/-3/resolve", `{"choice":"local"}`},
		{"invalid choice", "api/trakt/sync/conflicts/7/resolve", `{"choice":"bogus"}`},
		{"missing choice", "api/trakt/sync/conflicts/7/resolve", `{}`},
		{"malformed body", "api/trakt/sync/conflicts/7/resolve", `{`},
	} {
		code, body := do(t, "POST", s.URL()+tc.path, tc.body, hdr)
		if code != 400 {
			t.Fatalf("%s: status = %d %s, want 400", tc.name, code, body)
		}
	}
	if b.resolveConflict != "remote" {
		t.Fatalf("invalid request reached backend: choice = %q", b.resolveConflict)
	}

	// A stale conflict is reported with its machine-readable code.
	b.resolveConflictErr = traktsync.ErrConflictStale
	code, body = do(t, "POST", s.URL()+"api/trakt/sync/conflicts/7/resolve", `{"choice":"local"}`, hdr)
	if code != 409 || decodeJSONBody[errorBody](t, body).Code != "conflict_stale" {
		t.Fatalf("stale conflict = %d %s", code, body)
	}
	// Other backend failures (e.g. local library disabled) are 503.
	b.resolveConflictErr = errors.New("local library disabled")
	code, body = do(t, "POST", s.URL()+"api/trakt/sync/conflicts/7/resolve", `{"choice":"local"}`, hdr)
	if code != 503 {
		t.Fatalf("resolve failure = %d %s, want 503", code, body)
	}
	b.resolveConflictErr = nil

	// List errors (e.g. local library disabled) are 503.
	b.syncConflictsErr = errors.New("local library disabled")
	code, body = do(t, "GET", s.URL()+"api/trakt/sync/conflicts", "", nil)
	if code != 503 {
		t.Fatalf("conflicts error = %d %s, want 503", code, body)
	}
}

func TestTraktSyncBackfillAPI(t *testing.T) {
	s, b := startTest(t)
	hdr := map[string]string{"Content-Type": "application/json"}

	b.backfillCandidates = []traktsync.BackfillCandidate{{
		LibraryID: 3, SeriesKey: "s:show", SeriesTMDB: 202,
		WatermarkSeason: 1, WatermarkEpisode: 5, Earlier: []int64{11, 12, 13}, Skipped: 1,
	}}
	code, body := do(t, "GET", s.URL()+"api/trakt/sync/backfill", "", nil)
	if code != 200 {
		t.Fatalf("backfill = %d %s", code, body)
	}
	for _, key := range []string{
		`"candidates"`, `"library_id":3`, `"series_key":"s:show"`, `"series_tmdb":202`,
		`"watermark_season":1`, `"watermark_episode":5`, `"earlier":[11,12,13]`, `"skipped":1`,
	} {
		if !strings.Contains(body, key) {
			t.Fatalf("backfill JSON missing %s: %s", key, body)
		}
	}
	list := decodeJSONBody[struct {
		Candidates []traktsync.BackfillCandidate `json:"candidates"`
	}](t, body)
	if len(list.Candidates) != 1 || list.Candidates[0].LibraryID != 3 || len(list.Candidates[0].Earlier) != 3 {
		t.Fatalf("backfill candidates = %+v", list.Candidates)
	}

	// Resolve decodes the escaped series key and records all parameters.
	code, body = do(t, "POST", s.URL()+"api/trakt/sync/backfill/3/"+url.PathEscape("s:show")+"/resolve", `{"choice":"sync"}`, hdr)
	if code != 200 {
		t.Fatalf("resolve backfill = %d %s", code, body)
	}
	if b.resolveBackfillLib != 3 || b.resolveBackfillKey != "s:show" || b.resolveBackfill != "sync" {
		t.Fatalf("backend backfill = lib %d key %q choice %q", b.resolveBackfillLib, b.resolveBackfillKey, b.resolveBackfill)
	}
	if !strings.Contains(body, `"candidates"`) {
		t.Fatalf("resolve backfill response = %s", body)
	}

	// Series keys with spaces survive path escaping.
	code, body = do(t, "POST", s.URL()+"api/trakt/sync/backfill/4/"+url.PathEscape("s:show 1")+"/resolve", `{"choice":"dismiss"}`, hdr)
	if code != 200 {
		t.Fatalf("escaped series = %d %s", code, body)
	}
	if b.resolveBackfillLib != 4 || b.resolveBackfillKey != "s:show 1" || b.resolveBackfill != "dismiss" {
		t.Fatalf("escaped backend backfill = lib %d key %q choice %q", b.resolveBackfillLib, b.resolveBackfillKey, b.resolveBackfill)
	}

	// Invalid library / choice / body is rejected with 400.
	for _, tc := range []struct {
		name string
		path string
		body string
	}{
		{"non-numeric library", "api/trakt/sync/backfill/x/s:show/resolve", `{"choice":"local"}`},
		{"negative library", "api/trakt/sync/backfill/-1/s:show/resolve", `{"choice":"local"}`},
		{"invalid choice", "api/trakt/sync/backfill/3/s:show/resolve", `{"choice":"bogus"}`},
		{"missing choice", "api/trakt/sync/backfill/3/s:show/resolve", `{}`},
		{"malformed body", "api/trakt/sync/backfill/3/s:show/resolve", `{`},
	} {
		code, body := do(t, "POST", s.URL()+tc.path, tc.body, hdr)
		if code != 400 {
			t.Fatalf("%s: status = %d %s, want 400", tc.name, code, body)
		}
	}
	if b.resolveBackfillKey != "s:show 1" {
		t.Fatalf("invalid request reached backend: key = %q", b.resolveBackfillKey)
	}

	b.resolveBackfillErr = traktsync.ErrConflictStale
	code, body = do(t, "POST", s.URL()+"api/trakt/sync/backfill/3/s:show/resolve", `{"choice":"local"}`, hdr)
	if code != 409 || decodeJSONBody[errorBody](t, body).Code != "conflict_stale" {
		t.Fatalf("stale backfill = %d %s", code, body)
	}
	// Other backend failures (e.g. local library disabled) are 503.
	b.resolveBackfillErr = errors.New("local library disabled")
	code, body = do(t, "POST", s.URL()+"api/trakt/sync/backfill/3/s:show/resolve", `{"choice":"local"}`, hdr)
	if code != 503 {
		t.Fatalf("resolve backfill failure = %d %s, want 503", code, body)
	}
	b.resolveBackfillErr = nil

	b.backfillErr = errors.New("local library disabled")
	code, body = do(t, "GET", s.URL()+"api/trakt/sync/backfill", "", nil)
	if code != 503 {
		t.Fatalf("backfill list error = %d %s, want 503", code, body)
	}
}

func TestTraktStatusIncludesSync(t *testing.T) {
	s, b := startTest(t)

	// No local library: the sync summary is omitted.
	code, body := do(t, "GET", s.URL()+"api/trakt/status", "", nil)
	if code != 200 {
		t.Fatalf("status = %d %s", code, body)
	}
	if strings.Contains(body, `"sync"`) {
		t.Fatalf("empty status must omit sync: %s", body)
	}

	b.traktStatus = TraktStatus{
		Configured: true, Connected: true,
		Sync: &SyncSummary{
			Enabled: true, Syncing: true, LastSyncAt: 1700000000, LastError: "boom",
			Pending: 4, PendingConflicts: 2, BackfillCandidates: 1,
			NeedsInitialSync: true, FirstSyncDone: false, NextRetryAt: 1700000600, BackfillSkipped: 5,
		},
	}
	code, body = do(t, "GET", s.URL()+"api/trakt/status", "", nil)
	if code != 200 {
		t.Fatalf("status = %d %s", code, body)
	}
	for _, key := range []string{
		`"sync"`, `"enabled":true`, `"syncing":true`, `"last_sync_at":1700000000`,
		`"last_error":"boom"`, `"pending":4`, `"pending_conflicts":2`,
		`"backfill_candidates":1`, `"needs_initial_sync":true`,
		`"next_retry_at":1700000600`, `"backfill_skipped":5`,
	} {
		if !strings.Contains(body, key) {
			t.Fatalf("status JSON missing %s: %s", key, body)
		}
	}
	status := decodeJSONBody[TraktStatus](t, body)
	if status.Sync == nil || status.Sync.PendingConflicts != 2 || status.Sync.LastError != "boom" {
		t.Fatalf("status sync = %+v", status.Sync)
	}
}

func TestTraktDisconnectResetsSync(t *testing.T) {
	s, b := startTest(t)
	hdr := map[string]string{"Content-Type": "application/json"}
	code, body := do(t, "POST", s.URL()+"api/trakt/disconnect", "{}", hdr)
	if code != 200 {
		t.Fatalf("disconnect = %d %s", code, body)
	}
	if b.traktDisconnects != 1 || b.traktSyncReset != 1 {
		t.Fatalf("disconnect calls = %d, sync reset calls = %d", b.traktDisconnects, b.traktSyncReset)
	}
}
