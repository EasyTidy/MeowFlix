// Package tmdbproxy implements the built-in, authenticated TMDB API proxy
// client used when MeowFlix is built with a proxy URL. The proxy URL is public
// by design; access requires a short-lived server-issued token, obtained by
// solving the Worker's proof-of-work challenge. No long-lived secret is
// embedded in the client.
package tmdbproxy

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// DefaultURL is injected at build time via -ldflags:
//
//	-X github.com/EasyTidy/MeowFlix/pkg/tmdbproxy.DefaultURL=https://tmdb.example/3
var DefaultURL = ""

const publicTMDBBase = "https://api.themoviedb.org/3"

func cleanBase(s string) string {
	return strings.TrimRight(strings.TrimSpace(s), "/")
}

// Enabled reports whether this build embeds a built-in proxy URL.
func Enabled() bool { return cleanBase(DefaultURL) != "" }

// Resolve decides whether a TMDB configuration uses the built-in proxy. A
// user-supplied API key always wins (direct TMDB or a user mirror); with no
// key, an empty/legacy public API base falls back to the built-in proxy when
// the build provides one. An explicit custom mirror address is left alone.
func Resolve(apiKey, apiBase string) (base string, useProxy bool) {
	base = cleanBase(apiBase)
	if strings.TrimSpace(apiKey) != "" {
		return base, false
	}
	builtin := cleanBase(DefaultURL)
	if builtin == "" {
		return base, false
	}
	if base == "" || strings.EqualFold(base, publicTMDBBase) || strings.EqualFold(base, builtin) {
		return builtin, true
	}
	return base, false
}

// Available reports whether TMDB scraping can be configured with these values.
func Available(apiKey, apiBase string) bool {
	if strings.TrimSpace(apiKey) != "" {
		return true
	}
	_, useProxy := Resolve(apiKey, apiBase)
	return useProxy
}

// Auth finds and caches short-lived proxy tokens.
type Auth struct {
	base, origin string
	hc           *http.Client
	now          func() time.Time

	mu    sync.Mutex
	token string
	exp   time.Time
}

// NewAuth builds a token manager for a proxy API base such as
// https://proxy.example/3.
func NewAuth(proxyBase string, hc *http.Client) (*Auth, error) {
	base := cleanBase(proxyBase)
	u, err := url.Parse(base)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return nil, fmt.Errorf("tmdbproxy: invalid proxy URL %q", proxyBase)
	}
	if hc == nil {
		hc = &http.Client{Timeout: 15 * time.Second}
	}
	return &Auth{base: base, origin: u.Scheme + "://" + u.Host, hc: hc, now: time.Now}, nil
}

// Token returns a valid bearer token, solving the proof-of-work challenge
// when there is no cached token or it is close to expiring.
func (a *Auth) Token(ctx context.Context) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := a.now()
	if a.token != "" && now.Before(a.exp.Add(-30*time.Second)) {
		return a.token, nil
	}
	token, exp, err := a.fetchToken(ctx)
	if err != nil {
		return "", err
	}
	a.token, a.exp = token, exp
	return token, nil
}

// Invalidate drops a cached token after an upstream 401 so the next call
// obtains a fresh one.
func (a *Auth) Invalidate(token string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.token == token {
		a.token, a.exp = "", time.Time{}
	}
}

func (a *Auth) fetchToken(ctx context.Context) (string, time.Time, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.origin+"/v1/challenge", nil)
	if err != nil {
		return "", time.Time{}, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "MeowFlix-scraper")
	resp, err := a.hc.Do(req)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("tmdbproxy: challenge: %w", err)
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", time.Time{}, fmt.Errorf("tmdbproxy: challenge: %s", resp.Status)
	}
	var ch struct {
		Challenge  string `json:"challenge"`
		Difficulty int    `json:"difficulty"`
	}
	if err := json.Unmarshal(body, &ch); err != nil || ch.Challenge == "" {
		return "", time.Time{}, errors.New("tmdbproxy: invalid challenge response")
	}
	if ch.Difficulty < 0 || ch.Difficulty > 30 {
		return "", time.Time{}, fmt.Errorf("tmdbproxy: unsupported difficulty %d", ch.Difficulty)
	}
	nonce, err := solveChallenge(ctx, ch.Challenge, ch.Difficulty)
	if err != nil {
		return "", time.Time{}, err
	}
	payload, _ := json.Marshal(map[string]string{"challenge": ch.Challenge, "nonce": nonce})
	req, err = http.NewRequestWithContext(ctx, http.MethodPost, a.origin+"/v1/token", bytes.NewReader(payload))
	if err != nil {
		return "", time.Time{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "MeowFlix-scraper")
	resp, err = a.hc.Do(req)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("tmdbproxy: token: %w", err)
	}
	body, _ = io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", time.Time{}, fmt.Errorf("tmdbproxy: token: %s", resp.Status)
	}
	var tok struct {
		Token     string `json:"token"`
		ExpiresAt int64  `json:"expires_at"`
		ExpiresIn int64  `json:"expires_in"`
	}
	if err := json.Unmarshal(body, &tok); err != nil || tok.Token == "" {
		return "", time.Time{}, errors.New("tmdbproxy: invalid token response")
	}
	exp := time.Unix(tok.ExpiresAt, 0)
	if tok.ExpiresAt <= 0 && tok.ExpiresIn > 0 {
		exp = a.now().Add(time.Duration(tok.ExpiresIn) * time.Second)
	}
	if exp.Before(a.now()) {
		return "", time.Time{}, errors.New("tmdbproxy: token already expired")
	}
	return tok.Token, exp, nil
}

func solveChallenge(ctx context.Context, challenge string, bits int) (string, error) {
	if bits == 0 {
		return "0", nil
	}
	for i := uint64(0); ; i++ {
		if i&0x3ff == 0 && ctx.Err() != nil {
			return "", ctx.Err()
		}
		nonce := strconv.FormatUint(i, 10)
		sum := sha256.Sum256([]byte(challenge + ":" + nonce))
		if leadingZeroBits(sum[:]) >= bits {
			return nonce, nil
		}
	}
}

func leadingZeroBits(b []byte) int {
	n := 0
	for _, x := range b {
		if x == 0 {
			n += 8
			continue
		}
		for mask := byte(0x80); mask != 0 && x&mask == 0; mask >>= 1 {
			n++
		}
		break
	}
	return n
}
