package ui

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/EasyTidy/MeowFlix/internal/mcp"
)

func lanTestServer(t *testing.T, cfg LANOptions) *httptest.Server {
	t.Helper()
	b := &fakeBackend{path: t.TempDir() + "/meowflix.yaml", playbackOn: true}
	agentFixture(b)
	h := &handler{b: b, log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	mux := h.LANHandler(cfg, mcp.HTTPHandler(mcp.NewCore(nil)))
	return httptest.NewServer(mux)
}

func lanDo(t *testing.T, url, method, token, origin string, hdr map[string]string) (int, string, http.Header) {
	t.Helper()
	req, _ := http.NewRequest(method, url, strings.NewReader(`{}`))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(body), resp.Header
}

func TestLANMiddleware(t *testing.T) {
	cfg := LANOptions{Token: "secret", AllowedOrigins: []string{"http://trusted.example"}, AllowPlayback: true}
	s := lanTestServer(t, cfg)
	defer s.Close()

	// Missing / wrong token -> 401.
	code, _, _ := lanDo(t, s.URL+"/api/agent/overview", "GET", "", "", nil)
	if code != 401 {
		t.Fatalf("no token: %d", code)
	}
	code, _, _ = lanDo(t, s.URL+"/api/agent/overview", "GET", "wrong", "", nil)
	if code != 401 {
		t.Fatalf("bad token: %d", code)
	}

	// Good token, no Origin -> 200.
	code, _, _ = lanDo(t, s.URL+"/api/agent/overview", "GET", "secret", "", nil)
	if code != 200 {
		t.Fatalf("good token: %d", code)
	}

	// Untrusted Origin -> 403 forbidden_origin, no CORS headers.
	code, body, hdr := lanDo(t, s.URL+"/api/agent/overview", "GET", "secret", "http://attacker.example", nil)
	if code != 403 || !strings.Contains(body, `"code":"forbidden_origin"`) {
		t.Fatalf("bad origin: %d %s", code, body)
	}
	if hdr.Get("Access-Control-Allow-Origin") != "" {
		t.Fatal("LAN must not set CORS headers")
	}

	// Trusted Origin -> 200.
	code, _, _ = lanDo(t, s.URL+"/api/agent/overview", "GET", "secret", "http://trusted.example", nil)
	if code != 200 {
		t.Fatalf("trusted origin: %d", code)
	}

	// OPTIONS preflight -> 403.
	code, _, _ = lanDo(t, s.URL+"/api/agent/overview", "OPTIONS", "secret", "", nil)
	if code != 403 {
		t.Fatalf("OPTIONS: %d", code)
	}
}

func TestLANRateLimit(t *testing.T) {
	cfg := LANOptions{Token: "secret"}
	s := lanTestServer(t, cfg)
	defer s.Close()
	// Five bad tokens from the same IP, then even a good token is 429.
	for i := 0; i < 5; i++ {
		code, _, _ := lanDo(t, s.URL+"/api/agent/overview", "GET", "wrong", "", nil)
		if code != 401 {
			t.Fatalf("failure %d: %d", i, code)
		}
	}
	code, body, _ := lanDo(t, s.URL+"/api/agent/overview", "GET", "secret", "", nil)
	if code != 429 || !strings.Contains(body, `"code":"rate_limited"`) {
		t.Fatalf("rate limited: %d %s", code, body)
	}
}

func TestLANRoutes(t *testing.T) {
	cfg := LANOptions{Token: "secret"}
	s := lanTestServer(t, cfg)
	defer s.Close()
	// Only /api/agent/* and /mcp exist; shell/config paths are 404. The
	// agent-skills installer writes into this machine's home directories, so
	// it stays on the loopback settings page.
	for _, p := range []string{"/api/status", "/api/config", "/api/log", "/", "/api/agent/skills"} {
		code, _, _ := lanDo(t, s.URL+p, "GET", "secret", "", nil)
		if code != 404 {
			t.Fatalf("%s: %d, want 404", p, code)
		}
	}
	code, _, _ := lanDo(t, s.URL+"/mcp", "GET", "secret", "", nil)
	if code != 405 {
		t.Fatalf("/mcp GET: %d, want 405", code)
	}
	code, _, _ = lanDo(t, s.URL+"/api/agent/overview", "GET", "secret", "", nil)
	if code != 200 {
		t.Fatalf("/api/agent/overview: %d", code)
	}
}
