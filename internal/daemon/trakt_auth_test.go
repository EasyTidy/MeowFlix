package daemon

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/EasyTidy/MeowFlix/internal/config"
	"github.com/EasyTidy/MeowFlix/internal/trakt"
	"github.com/EasyTidy/MeowFlix/internal/ui"
	"github.com/EasyTidy/MeowFlix/pkg/scrape"
)

func newAuthTestDaemon(t *testing.T) (*Daemon, *scrape.Store) {
	t.Helper()
	st, err := scrape.Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	d := &Daemon{log: slog.New(slog.NewTextHandler(io.Discard, nil)), events: ui.NewEventHub()}
	d.local.Store(st)
	return d, st
}

func decodeTraktState(t *testing.T, raw string) (n, h string, p int) {
	t.Helper()
	decoded, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		t.Fatalf("decode state %q: %v", raw, err)
	}
	var state struct {
		N string `json:"n"`
		H string `json:"h"`
		P int    `json:"p"`
	}
	if err := json.Unmarshal(decoded, &state); err != nil {
		t.Fatalf("parse state %q (%s): %v", raw, decoded, err)
	}
	return state.N, state.H, state.P
}

func TestStartAuthUsesPendingState(t *testing.T) {
	d, _ := newAuthTestDaemon(t)

	var tokenCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tokenCalls.Add(1)
		http.Error(w, "unexpected", http.StatusInternalServerError)
	}))
	defer srv.Close()
	d.traktAPIBase = srv.URL
	d.traktAuthBase = srv.URL

	if err := d.TraktSaveSettings("test-client-id", ""); err != nil {
		t.Fatal(err)
	}
	before := time.Now()
	start, err := d.TraktStartAuth()
	if err != nil {
		t.Fatal(err)
	}
	if start.RedirectURI != trakt.DefaultRedirectURI {
		t.Fatalf("redirect_uri = %q", start.RedirectURI)
	}
	u, err := url.Parse(start.URL)
	if err != nil {
		t.Fatal(err)
	}
	if u.Scheme != "https" || u.Host != "auth.trakt.tv" || u.Path != "/oauth/authorize" {
		t.Fatalf("auth URL = %s", start.URL)
	}
	q := u.Query()
	for k, want := range map[string]string{
		"response_type":         "code",
		"client_id":             "test-client-id",
		"redirect_uri":          trakt.DefaultRedirectURI,
		"code_challenge_method": "S256",
	} {
		if q.Get(k) != want {
			t.Fatalf("query %s = %q, want %q", k, q.Get(k), want)
		}
	}
	if q.Get("state") == "" || q.Get("code_challenge") == "" {
		t.Fatalf("missing state/challenge: %s", start.URL)
	}
	n, h, p := decodeTraktState(t, q.Get("state"))
	if n == "" || h != "127.0.0.1" || p != 18096 {
		t.Fatalf("state = {%q %q %d}", n, h, p)
	}

	d.traktMu.Lock()
	pending := d.traktPending
	d.traktMu.Unlock()
	if pending == nil {
		t.Fatal("pending auth not stored")
	}
	if pending.state != q.Get("state") || pending.clientID != "test-client-id" || pending.verifier == "" {
		t.Fatalf("pending = %+v", pending)
	}
	if pending.expires.Before(before.Add(10*time.Minute-time.Second)) || pending.expires.After(time.Now().Add(10*time.Minute+time.Second)) {
		t.Fatalf("pending expiry = %v, want ~10 minutes", pending.expires.Sub(before))
	}

	// A second start replaces the old pending authorization.
	start2, err := d.TraktStartAuth()
	if err != nil {
		t.Fatal(err)
	}
	u2, _ := url.Parse(start2.URL)
	state2 := u2.Query().Get("state")
	d.traktMu.Lock()
	pending2 := d.traktPending
	d.traktMu.Unlock()
	if pending2 == nil || pending2.state != state2 || state2 == pending.state || pending2.verifier == pending.verifier {
		t.Fatalf("second start did not replace pending: %+v", pending2)
	}
	if err := d.TraktAuthCallback(context.Background(), "code", pending.state); err == nil {
		t.Fatal("old state must be rejected after a new start")
	}
	if tokenCalls.Load() != 0 {
		t.Fatalf("token endpoint called for stale state: %d", tokenCalls.Load())
	}

	// After 10 minutes the pending authorization is expired.
	d.traktMu.Lock()
	d.traktPending.expires = time.Now().Add(-time.Second)
	d.traktMu.Unlock()
	if err := d.TraktAuthCallback(context.Background(), "code", state2); err == nil {
		t.Fatal("expired state must be rejected")
	}
	if tokenCalls.Load() != 0 {
		t.Fatalf("token endpoint called for expired state: %d", tokenCalls.Load())
	}
	d.traktMu.Lock()
	left := d.traktPending
	d.traktMu.Unlock()
	if left != nil {
		t.Fatalf("expired pending not cleared: %+v", left)
	}

	// A non-loopback ui.listen cannot build a loopback state.
	cfg := config.Default()
	cfg.UI.Listen = "192.168.1.5:18096"
	d.cfgAtomic.Store(cfg)
	if _, err := d.TraktStartAuth(); err == nil {
		t.Fatal("non-loopback ui.listen must be rejected")
	}
}

func TestAuthCallbackExchangesCode(t *testing.T) {
	d, st := newAuthTestDaemon(t)

	var mu sync.Mutex
	var tokenBody map[string]any
	var tokenCalls, settingsCalls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/oauth/token":
			mu.Lock()
			tokenCalls++
			_ = json.NewDecoder(r.Body).Decode(&tokenBody)
			mu.Unlock()
			w.Write([]byte(`{"access_token":"at","refresh_token":"rt","expires_in":3600}`))
		case r.Method == http.MethodGet && r.URL.Path == "/users/settings":
			mu.Lock()
			settingsCalls++
			mu.Unlock()
			if r.Header.Get("Authorization") != "Bearer at" {
				http.Error(w, "missing token", http.StatusUnauthorized)
				return
			}
			w.Write([]byte(`{"user":{"username":"tester","ids":{"uuid":"acct-123","slug":"tester"}}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	d.traktAPIBase = srv.URL
	d.traktAuthBase = srv.URL

	if err := d.TraktSaveSettings("test-client-id", ""); err != nil {
		t.Fatal(err)
	}

	// The first start is used for invalid/expired state checks.
	start, err := d.TraktStartAuth()
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(start.URL)
	state := u.Query().Get("state")
	if err := d.TraktAuthCallback(context.Background(), "the-code", "wrong-state"); err == nil {
		t.Fatal("mismatched state must be rejected")
	}
	mu.Lock()
	if tokenCalls != 0 {
		t.Fatalf("token endpoint called for bad state: %d", tokenCalls)
	}
	mu.Unlock()
	d.traktMu.Lock()
	d.traktPending.expires = time.Now().Add(-time.Second)
	d.traktMu.Unlock()
	if err := d.TraktAuthCallback(context.Background(), "the-code", state); err == nil {
		t.Fatal("expired state must be rejected")
	}
	mu.Lock()
	if tokenCalls != 0 {
		t.Fatalf("token endpoint called for expired state: %d", tokenCalls)
	}
	mu.Unlock()

	// Fresh pending authorization for the successful exchange.
	events, _, cancel := d.events.Subscribe()
	defer cancel()
	start, err = d.TraktStartAuth()
	if err != nil {
		t.Fatal(err)
	}
	u, _ = url.Parse(start.URL)
	state = u.Query().Get("state")
	d.traktMu.Lock()
	verifier := d.traktPending.verifier
	d.traktMu.Unlock()

	// Drop the trakt event published by StartAuth; wait for the callback's.
	drainEvents(events)

	if err := d.TraktAuthCallback(context.Background(), "the-code", state); err != nil {
		t.Fatal(err)
	}

	mu.Lock()
	gotTokenCalls, gotSettingsCalls, body := tokenCalls, settingsCalls, tokenBody
	mu.Unlock()
	if gotTokenCalls != 1 {
		t.Fatalf("token calls = %d, want 1", gotTokenCalls)
	}
	if gotSettingsCalls != 1 {
		t.Fatalf("settings calls = %d, want 1", gotSettingsCalls)
	}
	for k, want := range map[string]string{
		"code":          "the-code",
		"code_verifier": verifier,
		"redirect_uri":  trakt.DefaultRedirectURI,
		"grant_type":    "authorization_code",
		"client_id":     "test-client-id",
	} {
		if body[k] != want {
			t.Fatalf("token body[%s] = %v, want %q (body %v)", k, body[k], want, body)
		}
	}
	if _, ok := body["client_secret"]; ok {
		t.Fatalf("empty secret must be omitted: %v", body)
	}

	kv, err := st.Settings()
	if err != nil {
		t.Fatal(err)
	}
	if kv[keyTraktAccess] != "at" || kv[keyTraktRefresh] != "rt" || kv[keyTraktExpires] == "" {
		t.Fatalf("tokens not persisted: %v", kv)
	}
	if kv[keyTraktAccountID] != "acct-123" {
		t.Fatalf("account id not saved: %q", kv[keyTraktAccountID])
	}
	d.traktMu.Lock()
	pending := d.traktPending
	d.traktMu.Unlock()
	if pending != nil {
		t.Fatalf("pending not cleared: %+v", pending)
	}

	found := false
	deadline := time.After(time.Second)
	for !found {
		select {
		case ev := <-events:
			if ev.Name == ui.EventTrakt {
				found = true
				status, ok := ev.Data.(ui.TraktStatus)
				if !ok || !status.Connected {
					t.Fatalf("trakt event data = %#v", ev.Data)
				}
			}
		case <-deadline:
			t.Fatal("no trakt event published after authorization")
		}
	}

	// Replaying the same state must fail without touching the token endpoint.
	if err := d.TraktAuthCallback(context.Background(), "the-code", state); err == nil {
		t.Fatal("replayed state must be rejected")
	}
	mu.Lock()
	if tokenCalls != 1 {
		t.Fatalf("token endpoint called on replay: %d", tokenCalls)
	}
	mu.Unlock()
}

func drainEvents(ch <-chan ui.Event) {
	for {
		select {
		case <-ch:
		default:
			return
		}
	}
}

func TestAuthCallbackAccountSwitchResetsSyncState(t *testing.T) {
	d, st := newAuthTestDaemon(t)

	var accountID atomic.Value
	accountID.Store("acct-B")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/oauth/token":
			w.Write([]byte(`{"access_token":"at2","refresh_token":"rt2","expires_in":3600}`))
		case r.Method == http.MethodGet && r.URL.Path == "/users/settings":
			id, _ := accountID.Load().(string)
			w.Write([]byte(`{"user":{"username":"tester","ids":{"uuid":"` + id + `"}}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	d.traktAPIBase = srv.URL
	d.traktAuthBase = srv.URL
	if err := d.TraktSaveSettings("test-client-id", ""); err != nil {
		t.Fatal(err)
	}

	seedSync := func(account string) {
		t.Helper()
		if err := st.SetSettings(map[string]string{
			keyTraktAccess: "old-at", keyTraktRefresh: "old-rt",
			keyTraktExpires:   strconv.FormatInt(time.Now().Add(time.Hour).Unix(), 10),
			keyTraktAccountID: account,
		}); err != nil {
			t.Fatal(err)
		}
		if err := st.SetSyncMeta("first_sync_done", "1"); err != nil {
			t.Fatal(err)
		}
		if err := st.SetSyncMeta("last_activities", `{"all":"2026-12-19T00:00:00Z"}`); err != nil {
			t.Fatal(err)
		}
		if err := st.EnqueueOutbox("movie:101", "watched", "set", 1, 100, 1); err != nil {
			t.Fatal(err)
		}
		if _, err := st.AddConflict(scrape.ConflictRecord{
			Entity: "movie:101", Field: "progress", LocalValue: "5", RemoteValue: "10",
			LocalAt: 100, RemoteAt: 200, Resolution: "pending", CreatedAt: 100,
		}); err != nil {
			t.Fatal(err)
		}
		if err := st.UpsertSyncItem(scrape.SyncItem{Entity: "movie:101", Kind: "movie", TMDBID: 101, BaseWatched: true}); err != nil {
			t.Fatal(err)
		}
		if err := st.UpsertBackfill(scrape.BackfillRecord{
			LibraryID: 1, SeriesKey: "s:show", SeriesTMDB: 202,
			WatermarkSeason: 1, WatermarkEpisode: 2, State: "pending", UpdatedAt: 100,
		}); err != nil {
			t.Fatal(err)
		}
	}
	authorize := func() {
		t.Helper()
		start, err := d.TraktStartAuth()
		if err != nil {
			t.Fatal(err)
		}
		u, _ := url.Parse(start.URL)
		if err := d.TraktAuthCallback(context.Background(), "code", u.Query().Get("state")); err != nil {
			t.Fatalf("TraktAuthCallback: %v", err)
		}
	}

	// Connected to account A with existing sync state; reauthorizing as B
	// must drop A's baseline/outbox/conflicts/backfill and require first sync.
	seedSync("acct-A")
	accountID.Store("acct-B")
	authorize()
	kv, err := st.Settings()
	if err != nil {
		t.Fatal(err)
	}
	if kv[keyTraktAccountID] != "acct-B" {
		t.Fatalf("account id after switch = %q, want acct-B", kv[keyTraktAccountID])
	}
	if v, _ := st.SyncMeta("first_sync_done"); v != "0" {
		t.Fatalf("first_sync_done after account switch = %q, want 0", v)
	}
	if v, _ := st.SyncMeta("last_activities"); v != "" {
		t.Fatalf("last_activities after account switch = %q, want cleared", v)
	}
	if out, err := st.Outbox(); err != nil || len(out) != 0 {
		t.Fatalf("outbox after account switch = %+v, %v; want empty", out, err)
	}
	if conflicts, err := st.ListConflicts(10); err != nil || len(conflicts) != 0 {
		t.Fatalf("conflicts after account switch = %+v, %v; want empty", conflicts, err)
	}
	if items, err := st.ListSyncItems(); err != nil || len(items) != 0 {
		t.Fatalf("sync items after account switch = %+v, %v; want empty", items, err)
	}
	if recs, err := st.ListBackfill(); err != nil || len(recs) != 0 {
		t.Fatalf("backfill after account switch = %+v, %v; want empty", recs, err)
	}

	// Same-account reauthorization keeps existing sync state.
	seedSync("acct-B")
	accountID.Store("acct-B")
	authorize()
	kv, _ = st.Settings()
	if kv[keyTraktAccountID] != "acct-B" {
		t.Fatalf("account id after reconnect = %q, want acct-B", kv[keyTraktAccountID])
	}
	if v, _ := st.SyncMeta("first_sync_done"); v != "1" {
		t.Fatalf("first_sync_done after same-account reconnect = %q, want 1", v)
	}
	if v, _ := st.SyncMeta("last_activities"); v == "" {
		t.Fatal("last_activities cleared by same-account reconnect")
	}
	if out, err := st.Outbox(); err != nil || len(out) != 1 {
		t.Fatalf("outbox after same-account reconnect = %+v, %v; want preserved", out, err)
	}
	if conflicts, err := st.ListConflicts(10); err != nil || len(conflicts) != 1 {
		t.Fatalf("conflicts after same-account reconnect = %+v, %v; want preserved", conflicts, err)
	}
	if items, err := st.ListSyncItems(); err != nil || len(items) != 1 {
		t.Fatalf("sync items after same-account reconnect = %+v, %v; want preserved", items, err)
	}
}

func TestTraktSaveSettingsAllowsBuiltinAndNoSecret(t *testing.T) {
	orig := trakt.DefaultClientID
	defer func() { trakt.DefaultClientID = orig }()
	trakt.DefaultClientID = "builtin-id"

	d, st := newAuthTestDaemon(t)
	if err := d.TraktSaveSettings("", ""); err != nil {
		t.Fatalf("built-in save: %v", err)
	}
	s := d.TraktStatus()
	if !s.Configured || !s.BuiltinAvailable || !s.UsingBuiltin || s.ClientSecretSet {
		t.Fatalf("built-in status = %+v", s)
	}
	if s.RedirectURI != trakt.DefaultRedirectURI {
		t.Fatalf("redirect_uri = %q", s.RedirectURI)
	}
	if s.ClientID != "" {
		t.Fatalf("built-in client_id should stay empty: %q", s.ClientID)
	}
	c := d.traktClient(st)
	if c == nil || !c.Configured() || c.ClientID() != "builtin-id" {
		t.Fatalf("built-in client not configured: %+v", c)
	}

	if err := d.TraktSaveSettings("custom-id", ""); err != nil {
		t.Fatalf("custom save without secret: %v", err)
	}
	s = d.TraktStatus()
	if !s.Configured || s.UsingBuiltin || !s.BuiltinAvailable || s.ClientSecretSet || s.ClientID != "custom-id" {
		t.Fatalf("custom status = %+v", s)
	}
	c = d.traktClient(st)
	if c == nil || !c.Configured() || c.ClientID() != "custom-id" {
		t.Fatalf("custom client not configured: %+v", c)
	}

	// Changing the Client ID (custom -> built-in) drops existing tokens.
	if err := st.SetSettings(map[string]string{keyTraktAccess: "at", keyTraktRefresh: "rt"}); err != nil {
		t.Fatal(err)
	}
	if s := d.TraktStatus(); !s.Connected {
		t.Fatalf("tokens should be connected before switch: %+v", s)
	}
	if err := d.TraktSaveSettings("", ""); err != nil {
		t.Fatalf("switch back to built-in: %v", err)
	}
	s = d.TraktStatus()
	if s.Connected || !s.UsingBuiltin || !s.Configured {
		t.Fatalf("status after switching to built-in = %+v", s)
	}

	// Without a built-in ID, leaving both fields empty is an error.
	trakt.DefaultClientID = ""
	if err := d.TraktSaveSettings("", ""); err == nil {
		t.Fatal("empty custom and empty built-in must be rejected")
	}
}

func TestTraktStatusAuthFields(t *testing.T) {
	orig := trakt.DefaultClientID
	defer func() { trakt.DefaultClientID = orig }()
	trakt.DefaultClientID = "builtin-id"

	d, _ := newAuthTestDaemon(t)
	if err := d.TraktSaveSettings("", ""); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(d.TraktStatus())
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if got["builtin_available"] != true {
		t.Fatalf("builtin_available = %#v (%s)", got["builtin_available"], raw)
	}
	if got["using_builtin"] != true {
		t.Fatalf("using_builtin = %#v (%s)", got["using_builtin"], raw)
	}
	if got["redirect_uri"] != trakt.DefaultRedirectURI {
		t.Fatalf("redirect_uri = %#v (%s)", got["redirect_uri"], raw)
	}
}
