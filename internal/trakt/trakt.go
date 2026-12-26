// Package trakt is a small Trakt.tv API client: OAuth device login, token
// refresh, playback scrobbling and watch-history updates.
//
// It only talks to the public API; the caller owns token persistence.
package trakt

import (
	"bytes"
	"context"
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

// DefaultBase is the public Trakt API.
const DefaultBase = "https://api.trakt.tv"

// ErrNotConnected means no access token is stored yet.
var ErrNotConnected = errors.New("trakt: not connected")

// Tokens are the OAuth credentials returned by Trakt.
type Tokens struct {
	AccessToken  string
	RefreshToken string
	ExpiresAt    time.Time
}

// DeviceCode is the device-login challenge shown to the user.
type DeviceCode struct {
	DeviceCode      string `json:"device_code"`
	UserCode        string `json:"user_code"`
	VerificationURL string `json:"verification_url"`
	ExpiresIn       int    `json:"expires_in"`
	Interval        int    `json:"interval"`
}

// Media identifies one movie or episode for scrobbling.
type Media struct {
	MovieTMDB int64
	ShowTMDB  int64
	Season    int
	Episode   int
}

// History holds items to add to or remove from the watch history. A Show with
// no Seasons marks the whole show; with Seasons only those episodes.
type History struct {
	Movies []int64
	Shows  []Show
}

// Show is one show in a history request.
type Show struct {
	TMDB    int64
	Seasons []Season
}

// Season selects specific episodes of a show.
type Season struct {
	Number   int
	Episodes []int
}

// Client is a Trakt API client. It is safe for concurrent use.
type Client struct {
	id, secret, base, authBase string
	hc                         *http.Client
	save                       func(Tokens)

	mu     sync.Mutex
	tokens Tokens
	now    func() time.Time
}

// New builds a client. save may be nil; it is called after a token refresh or
// device login so the caller can persist the new credentials.
func New(clientID, clientSecret string, tokens Tokens, save func(Tokens)) *Client {
	return &Client{
		id: strings.TrimSpace(clientID), secret: strings.TrimSpace(clientSecret),
		base: DefaultBase, authBase: AuthBase, hc: &http.Client{Timeout: 20 * time.Second},
		tokens: tokens, save: save, now: time.Now,
	}
}

// clientID is the Client ID actually sent to Trakt: the custom one when
// configured, otherwise the built-in DefaultClientID.
func (c *Client) clientID() string { return ResolveClientID(c.id) }

// ClientID reports the selected Client ID (custom or built-in).
func (c *Client) ClientID() string { return c.clientID() }

// Configured reports whether a Client ID (custom or built-in) is present.
// PKCE applications need no Client Secret.
func (c *Client) Configured() bool { return c.clientID() != "" }

// Connected reports whether an access token is stored.
func (c *Client) Connected() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.tokens.AccessToken != ""
}

// Tokens returns a copy of the stored tokens.
func (c *Client) Tokens() Tokens {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.tokens
}

// SetBase overrides the API base (tests). It also points the OAuth base at the
// same server; use SetAuthBase afterwards to keep them separate.
func (c *Client) SetBase(base string) {
	c.base = strings.TrimRight(base, "/")
	c.authBase = c.base
}

// SetAuthBase overrides the OAuth base (authorize/token/device) without
// changing the API base.
func (c *Client) SetAuthBase(base string) { c.authBase = strings.TrimRight(base, "/") }

// SetProxy routes API and OAuth requests through proxy. A nil proxy restores
// Go's environment-based default transport. Trakt requests otherwise ignore
// the OS system proxy (Windows WinINET), unlike the scraper client.
func (c *Client) SetProxy(proxy func(*http.Request) (*url.URL, error)) {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.Proxy = proxy
	c.hc = &http.Client{Timeout: 20 * time.Second, Transport: tr}
}

func (c *Client) setTokens(t Tokens) {
	c.mu.Lock()
	c.tokens = t
	c.mu.Unlock()
	if c.save != nil {
		c.save(t)
	}
}

// StartDevice begins the OAuth device flow.
func (c *Client) StartDevice(ctx context.Context) (*DeviceCode, error) {
	if !c.Configured() {
		return nil, errors.New("trakt: client id not configured")
	}
	status, data, err := c.sendAuth(ctx, http.MethodPost, "/oauth/device/code", map[string]any{"client_id": c.clientID()})
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, apiError(status, data)
	}
	var d DeviceCode
	if err := json.Unmarshal(data, &d); err != nil {
		return nil, fmt.Errorf("trakt: decode device code: %w", err)
	}
	if d.Interval <= 0 {
		d.Interval = 5
	}
	return &d, nil
}

// PollDevice checks a device code. The returned status is "connected" once the
// user approved, or "authorization_pending"/"slow_down" while waiting.
func (c *Client) PollDevice(ctx context.Context, deviceCode string) (string, error) {
	status, data, err := c.sendAuth(ctx, http.MethodPost, "/oauth/device/token", c.oauthBody(map[string]any{
		"code": deviceCode,
	}))
	if err != nil {
		return "", err
	}
	if status == http.StatusOK {
		c.setTokens(parseTokens(data))
		return "connected", nil
	}
	var e struct {
		Error string `json:"error"`
		Desc  string `json:"error_description"`
	}
	_ = json.Unmarshal(data, &e)
	switch e.Error {
	case "authorization_pending", "slow_down":
		return e.Error, nil
	case "expired_token":
		return "", errors.New("trakt: the device code expired; start again")
	case "access_denied":
		return "", errors.New("trakt: authorization was denied")
	}
	return "", apiError(status, data)
}

// Scrobble reports a playback event ("start", "pause" or "stop") for media.
// progress is a percentage (0-100); stop at >=80 marks the item watched.
// Trakt rejects positive progress below 1% on pause with HTTP 422
// progress_too_low, so a smaller value is clamped to 1%.
func (c *Client) Scrobble(ctx context.Context, media Media, action string, progress float64) error {
	if progress < 1 {
		progress = 1
	}
	if progress > 100 {
		progress = 100
	}
	body := media.body()
	body["progress"] = progress
	status, data, header, err := c.sendFull(ctx, http.MethodPost, "/scrobble/"+action, body, true)
	if err != nil {
		return err
	}
	if status < 200 || status >= 300 {
		return apiErrorH(status, data, header)
	}
	return nil
}

// ErrCheckinConflict means Trakt already has an active check-in (another
// device or a manual check-in); the caller must not replace or cancel it.
var ErrCheckinConflict = errors.New("trakt: checkin already in progress")

// Checkin reports that the user is watching media via Trakt's check-in
// endpoint. It carries no progress value and writes no playback position; it
// only sets the ephemeral watching-now status. Trakt returns 409 when another
// check-in is already active, mapped to ErrCheckinConflict.
func (c *Client) Checkin(ctx context.Context, media Media) error {
	status, data, header, err := c.sendFull(ctx, http.MethodPost, "/checkin", media.body(), true)
	if err != nil {
		return err
	}
	if status == http.StatusConflict {
		return ErrCheckinConflict
	}
	if status < 200 || status >= 300 {
		return apiErrorH(status, data, header)
	}
	return nil
}

// DeleteCheckin cancels the active check-in, if any. A missing check-in (404)
// is treated as already cleared.
func (c *Client) DeleteCheckin(ctx context.Context) error {
	status, data, header, err := c.sendFull(ctx, http.MethodDelete, "/checkin", nil, true)
	if err != nil {
		return err
	}
	if status == http.StatusNotFound {
		return nil
	}
	if status < 200 || status >= 300 {
		return apiErrorH(status, data, header)
	}
	return nil
}

// AddHistory adds items to the watched history.
func (c *Client) AddHistory(ctx context.Context, h History) error {
	return c.history(ctx, "/sync/history", h)
}

// RemoveHistory removes items from the watched history.
func (c *Client) RemoveHistory(ctx context.Context, h History) error {
	return c.history(ctx, "/sync/history/remove", h)
}

func (c *Client) history(ctx context.Context, path string, h History) error {
	body := h.body()
	if len(body) == 0 {
		return nil
	}
	status, data, header, err := c.sendFull(ctx, http.MethodPost, path, body, true)
	if err != nil {
		return err
	}
	if status < 200 || status >= 300 {
		return apiErrorH(status, data, header)
	}
	return nil
}

// body renders the media object used by every scrobble action.
func (m Media) body() map[string]any {
	if m.MovieTMDB > 0 {
		return map[string]any{"movie": map[string]any{"ids": map[string]any{"tmdb": m.MovieTMDB}}}
	}
	return map[string]any{
		"show":    map[string]any{"ids": map[string]any{"tmdb": m.ShowTMDB}},
		"episode": map[string]any{"season": m.Season, "number": m.Episode},
	}
}

func (h History) body() map[string]any {
	out := map[string]any{}
	if len(h.Movies) > 0 {
		movies := make([]any, 0, len(h.Movies))
		for _, id := range h.Movies {
			movies = append(movies, map[string]any{"ids": map[string]any{"tmdb": id}})
		}
		out["movies"] = movies
	}
	if len(h.Shows) > 0 {
		shows := make([]any, 0, len(h.Shows))
		for _, s := range h.Shows {
			obj := map[string]any{"ids": map[string]any{"tmdb": s.TMDB}}
			if len(s.Seasons) > 0 {
				seasons := make([]any, 0, len(s.Seasons))
				for _, season := range s.Seasons {
					eps := make([]any, 0, len(season.Episodes))
					for _, n := range season.Episodes {
						eps = append(eps, map[string]any{"number": n})
					}
					seasons = append(seasons, map[string]any{"number": season.Number, "episodes": eps})
				}
				obj["seasons"] = seasons
			}
			shows = append(shows, obj)
		}
		out["shows"] = shows
	}
	return out
}

// send performs one API request against base. When auth is true it attaches
// the access token, refreshing it first when it is about to expire and
// retrying once on 401. Status and body are returned for callers that
// interpret API errors themselves (the device poll).
func (c *Client) send(ctx context.Context, method, path string, body any, auth bool) (int, []byte, error) {
	status, data, _, err := c.sendFull(ctx, method, path, body, auth)
	return status, data, err
}

// sendFull is send plus the response headers, for paged endpoints that read
// X-Pagination-Page-Count.
func (c *Client) sendFull(ctx context.Context, method, path string, body any, auth bool) (int, []byte, http.Header, error) {
	if auth {
		if err := c.ensureToken(ctx); err != nil {
			return 0, nil, nil, err
		}
	}
	status, data, header, err := c.roundTrip(ctx, c.base, method, path, body, auth)
	if err != nil {
		return 0, nil, nil, err
	}
	if auth && status == http.StatusUnauthorized {
		if rerr := c.refresh(ctx); rerr == nil {
			return c.roundTrip(ctx, c.base, method, path, body, auth)
		}
	}
	return status, data, header, nil
}

// sendAuth performs one OAuth request against authBase (no bearer token).
func (c *Client) sendAuth(ctx context.Context, method, path string, body any) (int, []byte, error) {
	status, data, _, err := c.roundTrip(ctx, c.authBase, method, path, body, false)
	return status, data, err
}

func (c *Client) roundTrip(ctx context.Context, base, method, path string, body any, auth bool) (int, []byte, http.Header, error) {
	var rdr io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return 0, nil, nil, fmt.Errorf("trakt: encode request: %w", err)
		}
		rdr = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, base+path, rdr)
	if err != nil {
		return 0, nil, nil, fmt.Errorf("trakt: request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "MeowFlix")
	req.Header.Set("trakt-api-version", "2")
	req.Header.Set("trakt-api-key", c.clientID())
	if auth {
		c.mu.Lock()
		token := c.tokens.AccessToken
		c.mu.Unlock()
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		return 0, nil, nil, fmt.Errorf("trakt: %s %s: %w", method, path, err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	return resp.StatusCode, data, resp.Header, nil
}

// ensureToken refreshes the access token when it is missing or about to
// expire.
func (c *Client) ensureToken(ctx context.Context) error {
	c.mu.Lock()
	t := c.tokens
	now := c.now()
	c.mu.Unlock()
	if t.AccessToken == "" {
		return ErrNotConnected
	}
	if now.Before(t.ExpiresAt.Add(-time.Minute)) {
		return nil
	}
	return c.refresh(ctx)
}

func (c *Client) refresh(ctx context.Context) error {
	c.mu.Lock()
	t := c.tokens
	c.mu.Unlock()
	if t.RefreshToken == "" {
		return errors.New("trakt: no refresh token; reconnect the account")
	}
	status, data, err := c.sendAuth(ctx, http.MethodPost, "/oauth/token", c.oauthBody(map[string]any{
		"refresh_token": t.RefreshToken,
		"redirect_uri":  DefaultRedirectURI,
		"grant_type":    "refresh_token",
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

func parseTokens(data []byte) Tokens {
	var tr struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		ExpiresIn    int64  `json:"expires_in"`
		CreatedAt    int64  `json:"created_at"`
	}
	_ = json.Unmarshal(data, &tr)
	expires := time.Now().Add(time.Duration(tr.ExpiresIn) * time.Second)
	if tr.CreatedAt > 0 && tr.ExpiresIn > 0 {
		expires = time.Unix(tr.CreatedAt+tr.ExpiresIn, 0)
	}
	return Tokens{AccessToken: tr.AccessToken, RefreshToken: tr.RefreshToken, ExpiresAt: expires}
}

// APIError is a non-2xx Trakt API response. Callers can inspect Status (or
// StatusCode) to distinguish e.g. 404 from transient failures, and RetryAfter
// to honor the Retry-After header on 429 responses.
type APIError struct {
	Status int
	Body   string
	retry  time.Duration
}

// Error implements error with the historical "trakt: HTTP <status>: <body>"
// format.
func (e *APIError) Error() string {
	msg := e.Body
	if msg == "" {
		msg = "HTTP " + strconv.Itoa(e.Status)
	}
	return "trakt: HTTP " + strconv.Itoa(e.Status) + ": " + msg
}

// StatusCode reports the HTTP status code.
func (e *APIError) StatusCode() int { return e.Status }

// RetryAfter reports the delay requested by a Retry-After response header, or
// 0 when the response carried none.
func (e *APIError) RetryAfter() time.Duration { return e.retry }

func newAPIError(status int, data []byte, retryAfter time.Duration) error {
	msg := strings.TrimSpace(string(data))
	if len(msg) > 300 {
		msg = msg[:300]
	}
	return &APIError{Status: status, Body: msg, retry: retryAfter}
}

func apiError(status int, data []byte) error {
	return newAPIError(status, data, 0)
}

// apiErrorH builds an APIError that also captures a Retry-After header.
func apiErrorH(status int, data []byte, header http.Header) error {
	return newAPIError(status, data, parseRetryAfter(header))
}

func parseRetryAfter(header http.Header) time.Duration {
	if header == nil {
		return 0
	}
	v := strings.TrimSpace(header.Get("Retry-After"))
	if v == "" {
		return 0
	}
	if secs, err := strconv.Atoi(v); err == nil {
		if secs > 0 {
			return time.Duration(secs) * time.Second
		}
		return 0
	}
	if t, err := http.ParseTime(v); err == nil {
		if d := time.Until(t); d > 0 {
			return d
		}
	}
	return 0
}

// HistoryItem is one watched entry from /sync/history.
type HistoryItem struct {
	WatchedAt time.Time
	Type      string // movie | episode | show
	Title     string
	Year      int
	MovieTMDB int64
	ShowTMDB  int64
	Season    int
	Episode   int
}

// RatingItem is one personal rating from /sync/ratings.
type RatingItem struct {
	RatedAt   time.Time
	Rating    int // 1-10
	Type      string
	Title     string
	Year      int
	MovieTMDB int64
	ShowTMDB  int64
	Season    int
	Episode   int
}

// syncPage builds a paged /sync path. Trakt caps limit at 100.
func syncPage(path string, page, limit int) string {
	if page < 1 {
		page = 1
	}
	if limit <= 0 || limit > 100 {
		limit = 100
	}
	q := url.Values{"page": {strconv.Itoa(page)}, "limit": {strconv.Itoa(limit)}}
	return path + "?" + q.Encode()
}

type syncIDs struct {
	TMDB int64 `json:"tmdb"`
}

type syncMedia struct {
	Title string  `json:"title"`
	Year  int     `json:"year"`
	IDs   syncIDs `json:"ids"`
}

type syncEpisode struct {
	Season int `json:"season"`
	Number int `json:"number"`
}

// History returns one page of the user's watched history, newest first.
func (c *Client) History(ctx context.Context, page, limit int) ([]HistoryItem, error) {
	status, data, err := c.send(ctx, http.MethodGet, syncPage("/sync/history", page, limit), nil, true)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, apiError(status, data)
	}
	var raw []struct {
		WatchedAt time.Time    `json:"watched_at"`
		Type      string       `json:"type"`
		Movie     *syncMedia   `json:"movie"`
		Show      *syncMedia   `json:"show"`
		Episode   *syncEpisode `json:"episode"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("trakt: decode history: %w", err)
	}
	out := make([]HistoryItem, 0, len(raw))
	for _, e := range raw {
		it := HistoryItem{WatchedAt: e.WatchedAt, Type: e.Type}
		switch {
		case e.Movie != nil:
			it.Title, it.Year, it.MovieTMDB = e.Movie.Title, e.Movie.Year, e.Movie.IDs.TMDB
		case e.Show != nil:
			it.Title, it.Year, it.ShowTMDB = e.Show.Title, e.Show.Year, e.Show.IDs.TMDB
		}
		if e.Episode != nil {
			it.Season, it.Episode = e.Episode.Season, e.Episode.Number
		}
		out = append(out, it)
	}
	return out, nil
}

// Ratings returns one page of the user's own ratings (1-10), newest first.
func (c *Client) Ratings(ctx context.Context, page, limit int) ([]RatingItem, error) {
	status, data, header, err := c.sendFull(ctx, http.MethodGet, syncPage("/sync/ratings", page, limit), nil, true)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, apiErrorH(status, data, header)
	}
	var raw []struct {
		RatedAt time.Time    `json:"rated_at"`
		Rating  int          `json:"rating"`
		Type    string       `json:"type"`
		Movie   *syncMedia   `json:"movie"`
		Show    *syncMedia   `json:"show"`
		Episode *syncEpisode `json:"episode"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("trakt: decode ratings: %w", err)
	}
	out := make([]RatingItem, 0, len(raw))
	for _, e := range raw {
		it := RatingItem{RatedAt: e.RatedAt, Rating: e.Rating, Type: e.Type}
		switch {
		case e.Movie != nil:
			it.Title, it.Year, it.MovieTMDB = e.Movie.Title, e.Movie.Year, e.Movie.IDs.TMDB
		case e.Show != nil:
			it.Title, it.Year, it.ShowTMDB = e.Show.Title, e.Show.Year, e.Show.IDs.TMDB
		}
		if e.Episode != nil {
			it.Season, it.Episode = e.Episode.Season, e.Episode.Number
		}
		out = append(out, it)
	}
	return out, nil
}
