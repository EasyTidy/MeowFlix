package scrape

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

// Adult metadata scraping.
//
// Items marked is_adult=1 are matched against one of three providers:
//   - metatube: a self-hosted Metatube-compatible metadata service
//   - tmdb: TMDB with include_adult=true (basic title/overview/image fields)
//   - custom: a user supplied JSON mapping template for another metadata API
//
// Providers return the normalised AdultDetail below; writing the adult_meta
// payload back to the index is the engine's job.

const (
	adultDefaultTimeout   = 15 * time.Second
	adultMaxResponseBytes = 4 << 20
	adultDetailCacheTTL   = 5 * time.Minute
	adultDetailCacheMax   = 256
)

// ErrAdultNoCandidates reports a successful search with no hits. It is not a
// service failure, so the engine's consecutive-error circuit breaker ignores
// it.
var ErrAdultNoCandidates = errors.New("scrape: adult match: no candidates")

// AdultScraper searches and fetches adult metadata from one provider.
type AdultScraper interface {
	Name() string
	Search(ctx context.Context, q AdultQuery) ([]AdultCandidate, error)
	Detail(ctx context.Context, id string) (AdultDetail, error)
}

// AdultQuery is the search input for an adult item. Number is the release
// number parsed from the file/folder name; Title is the fallback search text.
type AdultQuery struct {
	Number string `json:"number,omitempty"`
	Title  string `json:"title,omitempty"`
}

// QueryText returns the search text: the release number when known, otherwise
// the title.
func (q AdultQuery) QueryText() string {
	if n := strings.TrimSpace(q.Number); n != "" {
		return n
	}
	return strings.TrimSpace(q.Title)
}

// AdultCandidate is one search hit. ID is opaque to callers and is passed back
// to Detail; Metatube candidate IDs are "PROVIDER#ID".
type AdultCandidate struct {
	Provider string `json:"provider,omitempty"`
	ID       string `json:"id,omitempty"`
	Title    string `json:"title,omitempty"`
	Number   string `json:"number,omitempty"`
}

// AdultDetail is the normalised metadata for one adult release. The JSON tags
// match the adult_meta payload consumed by the Kodi NFO writer.
type AdultDetail struct {
	Num           string            `json:"num,omitempty"`
	Title         string            `json:"title,omitempty"`
	OriginalTitle string            `json:"original_title,omitempty"`
	Outline       string            `json:"outline,omitempty"`
	Actors        []string          `json:"actors,omitempty"`
	Tags          []string          `json:"tags,omitempty"`
	Director      string            `json:"director,omitempty"`
	Studio        string            `json:"studio,omitempty"`
	Label         string            `json:"label,omitempty"`
	Publisher     string            `json:"publisher,omitempty"`
	Series        string            `json:"series,omitempty"`
	ReleaseDate   string            `json:"release_date,omitempty"`
	Runtime       float64           `json:"runtime,omitempty"`
	Rating        float64           `json:"rating,omitempty"`
	Cover         string            `json:"cover,omitempty"`
	Fanart        string            `json:"fanart,omitempty"`
	Trailer       string            `json:"trailer,omitempty"`
	Provider      string            `json:"provider,omitempty"`
	SourceURL     string            `json:"source_url,omitempty"`
	UniqueIDs     map[string]string `json:"uniqueids,omitempty"`
}

// AdultOptions configures an adult scraper. The daemon converts
// config.ScrapeAdultConfig into this struct so pkg/scrape stays free of
// internal imports.
type AdultOptions struct {
	// Enabled gates adult scraping during an Engine scan: false (the zero
	// value) means adult items are only indexed and never sent to a scraper.
	// NewAdultScraper ignores it.
	Enabled   bool
	Provider  string            // "metatube" | "tmdb" | "custom"
	APIBase   string            // service base URL; optional for tmdb
	APIKey    string            // Bearer token (metatube/custom) or TMDB key
	Providers []string          // metatube provider allow-list; empty = all
	Language  string            // e.g. zh-CN
	Sites     map[string]string // reserved per-site overrides
	Timeout   time.Duration     // per-request timeout; zero = 15s
	// Concurrency caps parallel adult requests during a scan; zero = 1.
	Concurrency int
	HTTPClient  *http.Client // optional; when nil a client with Timeout is built
	// Template is the custom provider's JSON mapping template: either inline
	// JSON or a path to a JSON file (see CustomConfig). Required when Provider
	// is "custom"; a Sites["template"] entry is accepted as a fallback.
	Template string
	// ImageBase overrides the TMDB image host for provider "tmdb"; empty uses
	// DefaultTMDBImages.
	ImageBase string
	// UseProxy uses the built-in authenticated TMDB proxy for provider "tmdb".
	UseProxy bool
	// Proxy selects the outbound proxy for adult provider requests. It mirrors
	// scrape.ProxyConfig: zero value follows the system proxy; Mode "none"
	// connects directly and ignores environment proxies. Ignored when
	// HTTPClient is set by the caller.
	Proxy ProxyConfig
}

// NewAdultScraper builds the scraper selected by opts.Provider.
func NewAdultScraper(opts AdultOptions) (AdultScraper, error) {
	switch strings.ToLower(strings.TrimSpace(opts.Provider)) {
	case "metatube":
		return newMetatubeScraper(opts)
	case "tmdb":
		return newTMDBAdultScraper(opts)
	case "custom":
		return newCustomScraper(opts)
	case "":
		return nil, fmt.Errorf("scrape: adult provider is empty")
	default:
		return nil, fmt.Errorf("scrape: unsupported adult provider %q", opts.Provider)
	}
}

// MatchAdultItem searches for it and loads the best candidate's details. The
// release number parsed from the item's paths/title is the primary hint; a
// candidate whose number matches it exactly wins, otherwise the first
// candidate is used. The returned detail is normalised: Num falls back to the
// matched number, Provider to the candidate/scraper name and UniqueIDs["num"]
// to Num.
func MatchAdultItem(ctx context.Context, scraper AdultScraper, it *Item) (*AdultDetail, error) {
	if scraper == nil {
		return nil, fmt.Errorf("scrape: adult match: nil scraper")
	}
	if it == nil {
		return nil, fmt.Errorf("scrape: adult match: nil item")
	}
	hint := strings.TrimSpace(adultSearchHint(it))
	if hint == "" {
		return nil, fmt.Errorf("scrape: adult match: no search hint")
	}
	q := AdultQuery{}
	if n := ParseAdultNumber(hint); n != "" {
		q.Number = n
		if title := strings.TrimSpace(it.Title); title != "" && !adultNumberEqual(title, n) {
			q.Title = title
		}
	} else {
		q.Title = hint
	}

	cands, err := scraper.Search(ctx, q)
	if err != nil {
		return nil, err
	}
	if len(cands) == 0 {
		label := hint
		if it.Private {
			label = it.DisplayTitle()
		}
		return nil, fmt.Errorf("%w for %q", ErrAdultNoCandidates, label)
	}
	chosen := cands[0]
	if q.Number != "" {
		for _, c := range cands {
			if adultNumberEqual(c.Number, q.Number) || adultNumberEqual(ParseAdultNumber(c.Title), q.Number) {
				chosen = c
				break
			}
		}
	}

	detail, err := scraper.Detail(ctx, chosen.ID)
	if err != nil {
		return nil, err
	}
	if detail.Num == "" && q.Number != "" {
		detail.Num = q.Number
	}
	if detail.Provider == "" {
		if chosen.Provider != "" {
			detail.Provider = chosen.Provider
		} else {
			detail.Provider = scraper.Name()
		}
	}
	if detail.Num != "" {
		if detail.UniqueIDs == nil {
			detail.UniqueIDs = map[string]string{}
		}
		if _, ok := detail.UniqueIDs["num"]; !ok {
			detail.UniqueIDs["num"] = detail.Num
		}
	}
	return &detail, nil
}

// adultNumberEqual compares release numbers ignoring case and separators, so
// "ABC-123", "abc123" and "ABC_123" are the same number.
func adultNumberEqual(a, b string) bool {
	norm := func(s string) string {
		var out strings.Builder
		for _, r := range strings.ToUpper(strings.TrimSpace(s)) {
			if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
				out.WriteRune(r)
			}
		}
		return out.String()
	}
	na, nb := norm(a), norm(b)
	return na != "" && na == nb
}

// adultClientAndTimeout returns the HTTP client to use and the effective
// per-request timeout. Without an injected client the configured proxy is
// applied, including Mode "none" which ignores environment proxies.
func adultClientAndTimeout(o AdultOptions) (*http.Client, time.Duration, error) {
	timeout := o.Timeout
	if timeout <= 0 {
		timeout = adultDefaultTimeout
	}
	if o.HTTPClient != nil {
		return o.HTTPClient, timeout, nil
	}
	proxyFn, err := NewProxyFunc(o.Proxy)
	if err != nil {
		return nil, timeout, err
	}
	return newHTTPClient(timeout, proxyFn), timeout, nil
}

// adultHTTPRequest describes one GET/POST request against a metadata service.
type adultHTTPRequest struct {
	Method  string
	URL     string
	Headers map[string]string
	Body    []byte
}

// adultDoJSON performs the request with a per-request timeout, enforces a
// response size limit, requires HTTP 200 and returns the raw body. Errors are
// scrubbed of secret (the API key may only ever appear in headers, but a
// misbehaving server could echo it in a status body or transport error).
func adultDoJSON(ctx context.Context, hc *http.Client, timeout time.Duration, req adultHTTPRequest, secret string) ([]byte, error) {
	if timeout <= 0 {
		timeout = adultDefaultTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	method := req.Method
	if method == "" {
		method = http.MethodGet
	}
	var body io.Reader
	if len(req.Body) > 0 {
		body = bytes.NewReader(req.Body)
	}
	hreq, err := http.NewRequestWithContext(ctx, method, req.URL, body)
	if err != nil {
		return nil, adultSanitizeErr(err, secret)
	}
	hreq.Header.Set("Accept", "application/json")
	hreq.Header.Set("User-Agent", "MeowFlix-scraper")
	for k, v := range req.Headers {
		if v != "" {
			hreq.Header.Set(k, v)
		}
	}
	resp, err := hc.Do(hreq)
	if err != nil {
		if ctx.Err() != nil && errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return nil, &adultTransportError{err: adultSanitizeErr(context.DeadlineExceeded, secret)}
		}
		return nil, &adultTransportError{err: adultSanitizeErr(err, secret)}
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(io.LimitReader(resp.Body, adultMaxResponseBytes+1))
	if err != nil {
		return nil, &adultTransportError{err: adultSanitizeErr(err, secret)}
	}
	if len(data) > adultMaxResponseBytes {
		return nil, &adultTransportError{err: fmt.Errorf("response body exceeds %d bytes", adultMaxResponseBytes)}
	}
	if resp.StatusCode != http.StatusOK {
		snippet := strings.TrimSpace(string(data))
		if len(snippet) > 200 {
			snippet = snippet[:200]
		}
		snippet = adultSanitizeText(snippet, secret)
		msg := resp.Status
		if snippet != "" {
			msg += ": " + snippet
		}
		return nil, &adultStatusError{code: resp.StatusCode, msg: msg}
	}
	return data, nil
}

// adultStatusError is a non-200 response from an adult metadata service.
type adultStatusError struct {
	code int
	msg  string
}

func (e *adultStatusError) Error() string { return e.msg }

// adultTransportError marks a transport, timeout, body-read or response-size
// failure, as opposed to a protocol/schema error.
type adultTransportError struct {
	err error
}

func (e *adultTransportError) Error() string { return e.err.Error() }
func (e *adultTransportError) Unwrap() error { return e.err }

// isAdultServiceFailure reports whether err is a transport/timeout/5xx failure
// that should count toward the engine's consecutive-error breaker. Empty
// search results, local schema mistakes and 4xx responses fail fast and do not
// count.
func isAdultServiceFailure(err error) bool {
	if err == nil || errors.Is(err, ErrAdultNoCandidates) {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var te *adultTransportError
	if errors.As(err, &te) {
		return true
	}
	var se *adultStatusError
	if errors.As(err, &se) {
		return se.code >= 500 || se.code == http.StatusTooManyRequests
	}
	var tse *tmdbStatusError
	if errors.As(err, &tse) {
		return tse.code >= 500 || tse.code == http.StatusTooManyRequests
	}
	var tte *tmdbTransportError
	if errors.As(err, &tte) {
		return true
	}
	return false
}

// adultSanitizeText replaces the secret with "***".
func adultSanitizeText(s, secret string) string {
	if secret == "" {
		return s
	}
	return strings.ReplaceAll(s, secret, "***")
}

// adultSanitizedErr keeps the sanitised message while still unwrapping the
// underlying error so errors.Is(err, context.DeadlineExceeded) works.
type adultSanitizedErr struct {
	msg string
	err error
}

func (e *adultSanitizedErr) Error() string { return e.msg }
func (e *adultSanitizedErr) Unwrap() error { return e.err }

// adultSanitizeErr strips the request URL (transport *url.Error) and any
// occurrence of secret from the error text.
func adultSanitizeErr(err error, secret string) error {
	if err == nil {
		return nil
	}
	var ue *url.Error
	if errors.As(err, &ue) && ue.Err != nil {
		err = ue.Err
	}
	msg := adultSanitizeText(err.Error(), secret)
	if msg == err.Error() {
		return err
	}
	return &adultSanitizedErr{msg: msg, err: err}
}

// decodeAdultJSON decodes JSON keeping numbers as json.Number so identifiers
// and runtime/rating values round-trip without float formatting noise.
func decodeAdultJSON(body []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	return v, nil
}

// adultValueString renders a decoded JSON scalar as a trimmed string.
func adultValueString(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return strings.TrimSpace(x)
	case json.Number:
		return strings.TrimSpace(x.String())
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(x)
	default:
		return ""
	}
}

// adultValueStrings renders a decoded JSON value as a list of names. Plain
// strings and objects with a name/title field are accepted, both as a list and
// as a single value.
func adultValueStrings(v any) []string {
	add := func(out []string, item any) []string {
		switch x := item.(type) {
		case string:
			if s := strings.TrimSpace(x); s != "" {
				return append(out, s)
			}
		case map[string]any:
			if s := firstNonEmptyString(x["name"], x["title"]); s != "" {
				return append(out, s)
			}
		case json.Number:
			if s := adultValueString(x); s != "" {
				return append(out, s)
			}
		}
		return out
	}
	switch x := v.(type) {
	case nil:
		return nil
	case []any:
		out := make([]string, 0, len(x))
		for _, item := range x {
			out = add(out, item)
		}
		if len(out) == 0 {
			return nil
		}
		return out
	case string, map[string]any, json.Number:
		out := add(nil, x)
		if len(out) == 0 {
			return nil
		}
		return out
	default:
		return nil
	}
}

// adultValueFloat parses a JSON number or numeric string ("120", "120 min",
// "8.5"). A leading number is enough so labels such as "120 min" work.
func adultValueFloat(v any) float64 {
	switch x := v.(type) {
	case nil:
		return 0
	case json.Number:
		f, err := x.Float64()
		if err != nil {
			return parseLeadingFloat(x.String())
		}
		return f
	case float64:
		return x
	case int:
		return float64(x)
	case string:
		return parseLeadingFloat(x)
	default:
		return 0
	}
}

func parseLeadingFloat(s string) float64 {
	s = strings.TrimSpace(s)
	i := 0
	seenDot := false
	for i < len(s) {
		c := s[i]
		if c >= '0' && c <= '9' {
			i++
			continue
		}
		if c == '.' && !seenDot {
			seenDot = true
			i++
			continue
		}
		if c == '-' && i == 0 {
			i++
			continue
		}
		break
	}
	if i == 0 {
		return 0
	}
	f, err := strconv.ParseFloat(strings.TrimSuffix(s[:i], "."), 64)
	if err != nil {
		return 0
	}
	return f
}

// adultValueStringMap converts a decoded JSON object into string values.
func adultValueStringMap(v any) map[string]string {
	m, ok := v.(map[string]any)
	if !ok || len(m) == 0 {
		return nil
	}
	out := make(map[string]string, len(m))
	for k, item := range m {
		if s := adultValueString(item); s != "" {
			out[k] = s
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func firstNonEmptyString(vals ...any) string {
	for _, v := range vals {
		if s := adultValueString(v); s != "" {
			return s
		}
	}
	return ""
}

// adultDetailCache is a small in-memory TTL cache for Detail results.
type adultDetailCache struct {
	mu      sync.Mutex
	entries map[string]adultCacheEntry
	now     func() time.Time
}

type adultCacheEntry struct {
	detail  AdultDetail
	expires time.Time
}

func newAdultDetailCache() *adultDetailCache {
	return &adultDetailCache{entries: map[string]adultCacheEntry{}, now: time.Now}
}

func (c *adultDetailCache) get(key string) (AdultDetail, bool) {
	if c == nil || key == "" {
		return AdultDetail{}, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.entries[key]
	if !ok {
		return AdultDetail{}, false
	}
	if c.now().After(e.expires) {
		delete(c.entries, key)
		return AdultDetail{}, false
	}
	return cloneAdultDetail(e.detail), true
}

func (c *adultDetailCache) set(key string, d AdultDetail) {
	if c == nil || key == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	if len(c.entries) >= adultDetailCacheMax {
		for k, e := range c.entries {
			if now.After(e.expires) {
				delete(c.entries, k)
			}
		}
		if len(c.entries) >= adultDetailCacheMax {
			c.entries = map[string]adultCacheEntry{}
		}
	}
	c.entries[key] = adultCacheEntry{detail: cloneAdultDetail(d), expires: now.Add(adultDetailCacheTTL)}
}

func cloneAdultDetail(d AdultDetail) AdultDetail {
	out := d
	if d.Actors != nil {
		out.Actors = append([]string(nil), d.Actors...)
	}
	if d.Tags != nil {
		out.Tags = append([]string(nil), d.Tags...)
	}
	if d.UniqueIDs != nil {
		out.UniqueIDs = make(map[string]string, len(d.UniqueIDs))
		for k, v := range d.UniqueIDs {
			out.UniqueIDs[k] = v
		}
	}
	return out
}
