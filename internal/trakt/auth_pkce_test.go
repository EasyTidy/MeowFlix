package trakt

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"sync"
	"testing"
	"time"
)

func TestPKCEChallengeRFCVector(t *testing.T) {
	const verifier = "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"
	if got := S256Challenge(verifier); got != "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM" {
		t.Fatalf("S256Challenge = %q", got)
	}
	charset := regexp.MustCompile(`^[A-Za-z0-9._~-]+$`)
	challengeRE := regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
	seen := map[string]bool{}
	for i := 0; i < 5; i++ {
		v, ch, err := NewPKCE()
		if err != nil {
			t.Fatal(err)
		}
		if len(v) < 43 || len(v) > 128 || !charset.MatchString(v) {
			t.Fatalf("verifier %q invalid (len %d)", v, len(v))
		}
		if ch != S256Challenge(v) || !challengeRE.MatchString(ch) {
			t.Fatalf("challenge %q does not match verifier %q", ch, v)
		}
		if seen[v] {
			t.Fatalf("NewPKCE repeated verifier %q", v)
		}
		seen[v] = true
	}
}

func TestAuthURL(t *testing.T) {
	const redirect = "https://auth.meowflix.easytidy.net/oauth/trakt/callback"
	raw := AuthorizationURL("test-client-id", redirect, "st/ate", "challenge")
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	if u.Scheme != "https" || u.Host != "auth.trakt.tv" || u.Path != "/oauth/authorize" {
		t.Fatalf("authorization URL = %s", raw)
	}
	q := u.Query()
	want := map[string]string{
		"response_type":         "code",
		"client_id":             "test-client-id",
		"redirect_uri":          redirect,
		"state":                 "st/ate",
		"code_challenge":        "challenge",
		"code_challenge_method": "S256",
	}
	for k, v := range want {
		if q.Get(k) != v {
			t.Fatalf("query %s = %q, want %q (url %s)", k, q.Get(k), v, raw)
		}
	}
}

func TestExchangeCodePKCE(t *testing.T) {
	const redirect = "https://auth.meowflix.easytidy.net/oauth/trakt/callback"
	var mu sync.Mutex
	var bodies []map[string]any
	var paths []string
	var authHeaders []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		paths = append(paths, r.URL.Path)
		bodies = append(bodies, body)
		authHeaders = append(authHeaders, r.Header.Get("trakt-api-key"))
		mu.Unlock()
		w.Write([]byte(`{"access_token":"at","refresh_token":"rt","expires_in":3600,"created_at":1700000000}`))
	}))
	defer srv.Close()

	var saved Tokens
	c := New("test-client-id", "", Tokens{}, func(t Tokens) { saved = t })
	c.SetAuthBase(srv.URL)
	if err := c.ExchangeCode(context.Background(), "the-code", "the-verifier", redirect); err != nil {
		t.Fatal(err)
	}
	if !c.Connected() || c.Tokens().AccessToken != "at" || c.Tokens().RefreshToken != "rt" || saved.AccessToken != "at" {
		t.Fatalf("tokens = %+v saved=%+v", c.Tokens(), saved)
	}

	// Legacy app secret: kept in the body only when configured.
	c2 := New("test-client-id", "legacy-secret", Tokens{}, nil)
	c2.SetAuthBase(srv.URL)
	if err := c2.ExchangeCode(context.Background(), "code2", "verifier2", redirect); err != nil {
		t.Fatal(err)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(paths) != 2 || paths[0] != "/oauth/token" || paths[1] != "/oauth/token" {
		t.Fatalf("paths = %v", paths)
	}
	b := bodies[0]
	for k, want := range map[string]string{
		"code":          "the-code",
		"code_verifier": "the-verifier",
		"redirect_uri":  redirect,
		"grant_type":    "authorization_code",
		"client_id":     "test-client-id",
	} {
		if b[k] != want {
			t.Fatalf("body[%s] = %v, want %q (body %v)", k, b[k], want, b)
		}
	}
	if _, ok := b["client_secret"]; ok {
		t.Fatalf("empty secret must be omitted: %v", b)
	}
	if authHeaders[0] != "test-client-id" {
		t.Fatalf("trakt-api-key = %q", authHeaders[0])
	}
	if bodies[1]["client_secret"] != "legacy-secret" {
		t.Fatalf("non-empty secret omitted: %v", bodies[1])
	}
}

func TestRefreshTokenUsesAuthBaseAndRedirectURI(t *testing.T) {
	var mu sync.Mutex
	var apiPaths []string
	var authPath string
	var authBody map[string]any
	apiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		apiPaths = append(apiPaths, r.URL.Path)
		mu.Unlock()
		w.Write([]byte(`[]`))
	}))
	defer apiSrv.Close()
	authSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		authPath = r.URL.Path
		authBody = body
		mu.Unlock()
		w.Write([]byte(`{"access_token":"new-at","refresh_token":"new-rt","expires_in":3600}`))
	}))
	defer authSrv.Close()

	c := New("test-client-id", "", Tokens{
		AccessToken: "old-at", RefreshToken: "old-rt", ExpiresAt: time.Now().Add(-time.Hour),
	}, nil)
	c.SetBase(apiSrv.URL)
	c.SetAuthBase(authSrv.URL)
	if _, err := c.History(context.Background(), 1, 10); err != nil {
		t.Fatal(err)
	}
	if c.Tokens().AccessToken != "new-at" || c.Tokens().RefreshToken != "new-rt" {
		t.Fatalf("tokens = %+v", c.Tokens())
	}

	mu.Lock()
	defer mu.Unlock()
	if authPath != "/oauth/token" {
		t.Fatalf("refresh path = %q, want /oauth/token", authPath)
	}
	for k, want := range map[string]string{
		"refresh_token": "old-rt",
		"grant_type":    "refresh_token",
		"client_id":     "test-client-id",
		"redirect_uri":  DefaultRedirectURI,
	} {
		if authBody[k] != want {
			t.Fatalf("refresh body[%s] = %v, want %q (body %v)", k, authBody[k], want, authBody)
		}
	}
	if _, ok := authBody["client_secret"]; ok {
		t.Fatalf("empty secret must be omitted from refresh: %v", authBody)
	}
	if len(apiPaths) == 0 || apiPaths[0] != "/sync/history" {
		t.Fatalf("API paths = %v", apiPaths)
	}
}

func TestAuthBaseSeparateFromAPIBase(t *testing.T) {
	var mu sync.Mutex
	var apiPaths, authPaths []string
	apiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		apiPaths = append(apiPaths, r.URL.Path)
		mu.Unlock()
		switch r.URL.Path {
		case "/oauth/token":
			w.Write([]byte(`{"access_token":"at","refresh_token":"rt","expires_in":3600}`))
		case "/sync/history":
			w.Write([]byte(`[]`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer apiSrv.Close()
	authSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		authPaths = append(authPaths, r.URL.Path)
		mu.Unlock()
		if r.URL.Path == "/oauth/token" {
			w.Write([]byte(`{"access_token":"at2","refresh_token":"rt2","expires_in":3600}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer authSrv.Close()
	ctx := context.Background()

	// SetBase alone points both the API and OAuth requests at the same server.
	c := New("test-client-id", "", Tokens{}, nil)
	c.SetBase(apiSrv.URL)
	if err := c.ExchangeCode(ctx, "code", "verifier", DefaultRedirectURI); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	if len(apiPaths) != 1 || apiPaths[0] != "/oauth/token" {
		mu.Unlock()
		t.Fatalf("after SetBase api paths = %v", apiPaths)
	}
	apiPaths = nil
	mu.Unlock()

	// SetAuthBase overrides only OAuth; API stays on SetBase.
	c.SetAuthBase(authSrv.URL)
	if err := c.ExchangeCode(ctx, "code2", "verifier2", DefaultRedirectURI); err != nil {
		t.Fatal(err)
	}
	if _, err := c.History(ctx, 1, 10); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(authPaths) != 1 || authPaths[0] != "/oauth/token" {
		t.Fatalf("auth paths = %v", authPaths)
	}
	if len(apiPaths) != 1 || apiPaths[0] != "/sync/history" {
		t.Fatalf("api paths = %v", apiPaths)
	}
}

func TestDeviceFlowOptionalSecret(t *testing.T) {
	var mu sync.Mutex
	var bodies []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/oauth/device/code":
			w.Write([]byte(`{"device_code":"dc","user_code":"UC123","verification_url":"https://trakt.tv/activate","expires_in":600,"interval":5}`))
		case "/oauth/device/token":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			bodies = append(bodies, body)
			mu.Unlock()
			w.Write([]byte(`{"access_token":"at","refresh_token":"rt","expires_in":3600}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	noSecret := New("test-client-id", "", Tokens{}, nil)
	noSecret.SetAuthBase(srv.URL)
	if _, err := noSecret.StartDevice(context.Background()); err != nil {
		t.Fatal(err)
	}
	if status, err := noSecret.PollDevice(context.Background(), "dc"); err != nil || status != "connected" {
		t.Fatalf("poll = %q %v", status, err)
	}

	withSecret := New("test-client-id", "shh", Tokens{}, nil)
	withSecret.SetAuthBase(srv.URL)
	if _, err := withSecret.StartDevice(context.Background()); err != nil {
		t.Fatal(err)
	}
	if status, err := withSecret.PollDevice(context.Background(), "dc"); err != nil || status != "connected" {
		t.Fatalf("poll = %q %v", status, err)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(bodies) != 2 {
		t.Fatalf("poll bodies = %v", bodies)
	}
	if _, ok := bodies[0]["client_secret"]; ok {
		t.Fatalf("empty secret must be omitted: %v", bodies[0])
	}
	if bodies[0]["client_id"] != "test-client-id" {
		t.Fatalf("client_id = %v", bodies[0]["client_id"])
	}
	if bodies[1]["client_secret"] != "shh" {
		t.Fatalf("non-empty secret missing: %v", bodies[1])
	}
}

func TestResolveClientID(t *testing.T) {
	orig := DefaultClientID
	defer func() { DefaultClientID = orig }()

	DefaultClientID = ""
	if got := ResolveClientID("custom"); got != "custom" {
		t.Fatalf("ResolveClientID(custom) = %q", got)
	}
	if got := ResolveClientID(""); got != "" {
		t.Fatalf("ResolveClientID(\"\") = %q", got)
	}
	if New("", "", Tokens{}, nil).Configured() {
		t.Fatal("empty custom and empty built-in must not be Configured")
	}
	if !New("custom", "", Tokens{}, nil).Configured() {
		t.Fatal("custom id without secret must be Configured")
	}

	DefaultClientID = "builtin-id"
	if got := ResolveClientID(""); got != "builtin-id" {
		t.Fatalf("ResolveClientID(\"\") built-in = %q", got)
	}
	if got := ResolveClientID("custom"); got != "custom" {
		t.Fatalf("custom should win: %q", got)
	}
	if !New("", "", Tokens{}, nil).Configured() {
		t.Fatal("built-in id must make Configured true")
	}
}
