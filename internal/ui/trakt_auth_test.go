package ui

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/EasyTidy/MeowFlix/internal/trakt"
)

func readBody(t *testing.T, resp *http.Response) string {
	t.Helper()
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestOAuthCallbackRouteIsPublicAndValidatesState(t *testing.T) {
	s, b := startTest(t)
	hdr := map[string]string{"Content-Type": "application/json"}
	noSession := &http.Client{Timeout: 5 * time.Second}

	// Unknown/expired state: no session cookie needed to reach the handler,
	// which answers with an HTML error page and 400.
	b.traktCallbackErr = errors.New("invalid authorization state")
	resp, err := noSession.Get(s.URL() + "oauth/trakt/callback?code=CODE&state=bad")
	if err != nil {
		t.Fatal(err)
	}
	body := readBody(t, resp)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("bad callback status = %d, body %s", resp.StatusCode, body)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
		t.Fatalf("callback content-type = %q", ct)
	}
	if !strings.Contains(body, "invalid authorization state") {
		t.Fatalf("callback error page = %s", body)
	}
	if b.traktCallbackCode != "CODE" || b.traktCallbackState != "bad" {
		t.Fatalf("backend saw code=%q state=%q", b.traktCallbackCode, b.traktCallbackState)
	}

	// Error text must be HTML-escaped.
	b.traktCallbackErr = errors.New(`boom <script>alert(1)</script>`)
	resp, err = noSession.Get(s.URL() + "oauth/trakt/callback?code=CODE&state=STATE")
	if err != nil {
		t.Fatal(err)
	}
	html := readBody(t, resp)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("escaped error status = %d", resp.StatusCode)
	}
	if strings.Contains(html, "<script>") || !strings.Contains(html, "&lt;script&gt;") {
		t.Fatalf("error page not escaped: %s", html)
	}

	// Missing code/state never reaches the backend.
	b.traktCallbackErr = nil
	b.traktCallbackCode, b.traktCallbackState = "", ""
	resp, err = noSession.Get(s.URL() + "oauth/trakt/callback?state=only")
	if err != nil {
		t.Fatal(err)
	}
	_ = readBody(t, resp)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("missing code status = %d", resp.StatusCode)
	}
	if b.traktCallbackCode != "" {
		t.Fatalf("backend called without code: %q", b.traktCallbackCode)
	}

	// The API route still requires a session.
	req, _ := http.NewRequest(http.MethodPost, s.URL()+"api/trakt/auth/start", strings.NewReader("{}"))
	req.Header.Set("Content-Type", "application/json")
	resp, err = noSession.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = readBody(t, resp)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("auth start without session = %d, want 401", resp.StatusCode)
	}

	// With a session, POST /api/trakt/auth/start returns the authorization URL.
	b.traktStart = &TraktAuthStart{
		URL:         "https://auth.trakt.tv/oauth/authorize?response_type=code&client_id=test-client-id",
		RedirectURI: trakt.DefaultRedirectURI,
	}
	code, respBody := do(t, "POST", s.URL()+"api/trakt/auth/start", "{}", hdr)
	if code != http.StatusOK {
		t.Fatalf("auth start = %d %s", code, respBody)
	}
	var start TraktAuthStart
	if err := json.Unmarshal([]byte(respBody), &start); err != nil {
		t.Fatalf("auth start JSON: %v (%s)", err, respBody)
	}
	if start.URL != b.traktStart.URL || start.RedirectURI != trakt.DefaultRedirectURI {
		t.Fatalf("auth start = %+v", start)
	}

	// A valid state (backend accepts it) answers 200 with the success page.
	b.traktCallbackErr = nil
	resp, err = noSession.Get(s.URL() + "oauth/trakt/callback?code=CODE&state=good")
	if err != nil {
		t.Fatal(err)
	}
	body = readBody(t, resp)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("valid callback status = %d, body %s", resp.StatusCode, body)
	}
	if !strings.Contains(strings.ToLower(body), "trakt") || !strings.Contains(body, "成功") {
		t.Fatalf("success page = %s", body)
	}
	for _, want := range []string{"Trakt 授权成功", "Trakt connected", "可以关闭此页面", "授权已完成"} {
		if !strings.Contains(body, want) {
			t.Fatalf("success page missing %q: %s", want, body)
		}
	}
	if csp := resp.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'none'") {
		t.Fatalf("success page CSP = %q", csp)
	}
	if b.traktCallbackCode != "CODE" || b.traktCallbackState != "good" {
		t.Fatalf("backend saw code=%q state=%q", b.traktCallbackCode, b.traktCallbackState)
	}
}

func TestTraktSaveSettingsValidationReturns422(t *testing.T) {
	s, b := startTest(t)
	b.traktSaveErr = errors.New("fill in the Trakt Client ID")
	hdr := map[string]string{"Content-Type": "application/json"}
	code, body := do(t, "POST", s.URL()+"api/trakt/settings", `{"client_id":"","client_secret":""}`, hdr)
	if code != http.StatusUnprocessableEntity {
		t.Fatalf("empty settings = %d %s, want 422", code, body)
	}
}
