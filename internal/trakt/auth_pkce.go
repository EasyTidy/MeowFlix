package trakt

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// DefaultRedirectURI is the fixed OAuth callback handled by the Cloudflare
// Worker (see deploy/cloudflare/trakt-oauth-worker.js). Both the bundled and
// custom Trakt applications must register this exact Redirect URI.
const DefaultRedirectURI = "https://auth.meowflix.easytidy.net/oauth/trakt/callback"

// AuthBase is the Trakt OAuth endpoint base (authorize, token, device).
// The REST API stays on DefaultBase; see SetAuthBase.
const AuthBase = "https://auth.trakt.tv"

// DefaultClientID is the public Client ID of the bundled MeowFlix Trakt
// Production application, injected at build time with
// -X github.com/EasyTidy/MeowFlix/internal/trakt.DefaultClientID=<id>.
// It is public information (never a secret) and empty when not injected;
// users can still enter a custom Client ID in settings.
var DefaultClientID = ""

// ResolveClientID returns custom when it is non-empty, otherwise the built-in
// DefaultClientID (which may itself be empty).
func ResolveClientID(custom string) string {
	if v := strings.TrimSpace(custom); v != "" {
		return v
	}
	return strings.TrimSpace(DefaultClientID)
}

// NewPKCE generates a RFC 7636 code verifier (43 characters, URL-safe) and
// its S256 code challenge.
func NewPKCE() (verifier, challenge string, err error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", "", fmt.Errorf("trakt: generate PKCE verifier: %w", err)
	}
	verifier = base64.RawURLEncoding.EncodeToString(buf)
	return verifier, S256Challenge(verifier), nil
}

// S256Challenge returns BASE64URL(SHA256(verifier)) without padding.
func S256Challenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// AuthorizationURL builds the Trakt authorization URL for the PKCE flow.
func AuthorizationURL(clientID, redirectURI, state, challenge string) string {
	q := url.Values{
		"response_type":         {"code"},
		"client_id":             {clientID},
		"redirect_uri":          {redirectURI},
		"state":                 {state},
		"code_challenge":        {challenge},
		"code_challenge_method": {"S256"},
	}
	return AuthBase + "/oauth/authorize?" + q.Encode()
}

// oauthBody adds the selected client id and, only when configured, the legacy
// client secret. PKCE applications have no secret and must not send the key.
func (c *Client) oauthBody(extra map[string]any) map[string]any {
	extra["client_id"] = c.clientID()
	if c.secret != "" {
		extra["client_secret"] = c.secret
	}
	return extra
}

// ExchangeCode exchanges an authorization code and PKCE verifier for tokens
// at the OAuth endpoint (authBase). The new tokens are stored on the client
// and handed to the save callback.
func (c *Client) ExchangeCode(ctx context.Context, code, verifier, redirectURI string) error {
	if redirectURI == "" {
		redirectURI = DefaultRedirectURI
	}
	status, data, err := c.sendAuth(ctx, http.MethodPost, "/oauth/token", c.oauthBody(map[string]any{
		"code":          code,
		"code_verifier": verifier,
		"redirect_uri":  redirectURI,
		"grant_type":    "authorization_code",
	}))
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return apiError(status, data)
	}
	c.setTokens(parseTokens(data))
	return nil
}

// AccountID returns a stable Trakt account identifier from /users/settings
// (API base). It prefers the account UUID and falls back to username/slug.
func (c *Client) AccountID(ctx context.Context) (string, error) {
	status, data, header, err := c.sendFull(ctx, http.MethodGet, "/users/settings", nil, true)
	if err != nil {
		return "", err
	}
	if status < 200 || status >= 300 {
		return "", apiErrorH(status, data, header)
	}
	var raw struct {
		User struct {
			Username string `json:"username"`
			IDs      struct {
				UUID string `json:"uuid"`
				Slug string `json:"slug"`
			} `json:"ids"`
		} `json:"user"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return "", fmt.Errorf("trakt: decode user settings: %w", err)
	}
	switch {
	case raw.User.IDs.UUID != "":
		return raw.User.IDs.UUID, nil
	case raw.User.Username != "":
		return raw.User.Username, nil
	case raw.User.IDs.Slug != "":
		return raw.User.IDs.Slug, nil
	}
	return "", errors.New("trakt: account id missing in /users/settings response")
}
