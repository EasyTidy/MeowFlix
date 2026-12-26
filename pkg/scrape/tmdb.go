package scrape

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/EasyTidy/MeowFlix/pkg/tmdbproxy"
)

// DefaultTMDBBase is the public TMDB API; APIBase can point at a mirror.
const DefaultTMDBBase = "https://api.themoviedb.org/3"

// DefaultTMDBImages is the public image host; ImageBase can point at a mirror.
const DefaultTMDBImages = "https://image.tmdb.org/t/p"

// TMDBOptions configures a TMDB client.
type TMDBOptions struct {
	APIKey    string // v3 key, or a v4 token starting with "eyJ"
	APIBase   string // empty = DefaultTMDBBase (mirrors welcome)
	ImageBase string // empty = DefaultTMDBImages
	Language  string // e.g. zh-CN; empty = en-US
	Client    *http.Client
	// Delay between requests; empty/zero = 100ms (about 10 req/s). TMDB allows
	// far more, but scans stay polite; 429/5xx are retried with backoff.
	Delay time.Duration
	// Proxy selects the outbound proxy; zero value follows the system proxy.
	Proxy ProxyConfig
	// UseProxy authenticates against the built-in TMDB proxy with a
	// short-lived token instead of sending a user API key.
	UseProxy bool
}

// TMDB is a small TMDB v3 client (search, details, seasons, images).
type TMDB struct {
	key, base, images, language string
	hc                          *http.Client
	delay                       time.Duration
	mu                          sync.Mutex
	last                        time.Time
	proxy                       *tmdbproxy.Auth
}

// NewTMDB builds a client; it returns an error when the key is missing.
func NewTMDB(o TMDBOptions) (*TMDB, error) {
	key := strings.TrimSpace(o.APIKey)
	if !o.UseProxy && key == "" {
		return nil, fmt.Errorf("scrape: TMDB API key is empty")
	}
	base := strings.TrimRight(strings.TrimSpace(o.APIBase), "/")
	if o.UseProxy && base == "" {
		base = strings.TrimRight(strings.TrimSpace(tmdbproxy.DefaultURL), "/")
	}
	if o.UseProxy && base == "" {
		return nil, fmt.Errorf("scrape: built-in TMDB proxy is not configured")
	}
	hc := o.Client
	if hc == nil {
		pf, err := NewProxyFunc(o.Proxy)
		if err != nil {
			return nil, err
		}
		hc = newHTTPClient(12*time.Second, pf)
	}
	t := &TMDB{
		key:      key,
		base:     orDefault(base, DefaultTMDBBase),
		images:   strings.TrimRight(orDefault(o.ImageBase, DefaultTMDBImages), "/"),
		language: orDefault(o.Language, "en-US"),
		hc:       hc,
		delay:    o.Delay,
	}
	if o.UseProxy {
		auth, err := tmdbproxy.NewAuth(t.base, hc)
		if err != nil {
			return nil, err
		}
		t.proxy = auth
	}
	if t.delay <= 0 {
		t.delay = 100 * time.Millisecond
	}
	return t, nil
}

// ImageURL builds a full image URL from a TMDB path and a size ("w342").
func (t *TMDB) ImageURL(path, size string) string {
	if path == "" {
		return ""
	}
	if size == "" {
		size = "original"
	}
	return t.images + "/" + size + path
}

// SearchResult is one TMDB search hit.
type SearchResult struct {
	ID            int64   `json:"id"`
	Title         string  `json:"title"` // movies
	Name          string  `json:"name"`  // tv
	OriginalTitle string  `json:"original_title"`
	OriginalName  string  `json:"original_name"`
	ReleaseDate   string  `json:"release_date"`
	FirstAirDate  string  `json:"first_air_date"`
	Overview      string  `json:"overview"`
	PosterPath    string  `json:"poster_path"`
	BackdropPath  string  `json:"backdrop_path"`
	VoteAverage   float64 `json:"vote_average"`
	VoteCount     int     `json:"vote_count"`
	Popularity    float64 `json:"popularity"`
}

// displayTitle returns the movie or TV name of a hit.
func (r SearchResult) displayTitle() string {
	if r.Title != "" {
		return r.Title
	}
	return r.Name
}

// DisplayTitle is the movie or TV title of a hit (exported for hosts).
func (r SearchResult) DisplayTitle() string { return r.displayTitle() }

// Year is the release / first-air year of a hit.
func (r SearchResult) Year() int { return r.year() }

func (r SearchResult) year() int {
	d := orDefault(r.ReleaseDate, r.FirstAirDate)
	if len(d) >= 4 {
		if y, err := strconv.Atoi(d[:4]); err == nil {
			return y
		}
	}
	return 0
}

// Genre is one TMDB genre.
type Genre struct {
	Name string `json:"name"`
}

// Image is one TMDB image entry (logos and similar).
type Image struct {
	FilePath    string  `json:"file_path"`
	ISO6391     string  `json:"iso_639_1"`
	VoteAverage float64 `json:"vote_average"`
	VoteCount   int     `json:"vote_count"`
	Width       int     `json:"width"`
	Height      int     `json:"height"`
}

// CreditPerson is one cast or crew member in a credits response.
type CreditPerson struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Character   string `json:"character"`
	Job         string `json:"job"`
	ProfilePath string `json:"profile_path"`
	Order       int    `json:"order"`
}

// Credits is the appended credits block of a detail response.
type Credits struct {
	Cast []CreditPerson `json:"cast"`
	Crew []CreditPerson `json:"crew"`
}

// Images is the appended images block of a detail response.
type Images struct {
	Logos     []Image `json:"logos"`
	Posters   []Image `json:"posters"`
	Backdrops []Image `json:"backdrops"`
}

// ReleaseDates is the appended release_dates block (movie certifications).
type ReleaseDates struct {
	Results []struct {
		ISO   string `json:"iso_3166_1"`
		Dates []struct {
			Certification string `json:"certification"`
		} `json:"release_dates"`
	} `json:"results"`
}

// ContentRatings is the appended content_ratings block (TV certifications).
type ContentRatings struct {
	Results []struct {
		ISO    string `json:"iso_3166_1"`
		Rating string `json:"rating"`
	} `json:"results"`
}

// MovieDetail is the subset of /movie/{id} we store.
type MovieDetail struct {
	ID            int64   `json:"id"`
	Title         string  `json:"title"`
	OriginalTitle string  `json:"original_title"`
	Overview      string  `json:"overview"`
	PosterPath    string  `json:"poster_path"`
	Backdrop      string  `json:"backdrop_path"`
	Logo          string  `json:"-"`
	Runtime       int     `json:"runtime"`
	Rating        float64 `json:"vote_average"`
	Release       string  `json:"release_date"`
	Genres        []Genre `json:"genres"`
	Images        Images  `json:"images"`
	Credits       Credits `json:"credits"`
	// ReleaseDates carries the regional certifications; Certification is the
	// picked US value.
	ReleaseDates  ReleaseDates `json:"release_dates"`
	Certification string       `json:"-"`
	// Collection is the franchise the movie belongs to (nil for stand-alone
	// films). TMDB always includes it in movie details.
	Collection *CollectionRef `json:"belongs_to_collection"`
}

// CollectionRef is the subset of TMDB's belongs_to_collection we keep.
type CollectionRef struct {
	ID           int64  `json:"id"`
	Name         string `json:"name"`
	PosterPath   string `json:"poster_path"`
	BackdropPath string `json:"backdrop_path"`
}

// TVDetail is the subset of /tv/{id} we store.
type TVDetail struct {
	ID         int64   `json:"id"`
	Name       string  `json:"name"`
	Overview   string  `json:"overview"`
	PosterPath string  `json:"poster_path"`
	Backdrop   string  `json:"backdrop_path"`
	Logo       string  `json:"-"`
	Rating     float64 `json:"vote_average"`
	FirstAir   string  `json:"first_air_date"`
	LastAir    string  `json:"last_air_date"`
	Status     string  `json:"status"`
	Genres     []Genre `json:"genres"`
	Images     Images  `json:"images"`
	Credits    Credits `json:"credits"`
	// ContentRatings carries the regional TV ratings; Certification is the
	// picked US value.
	ContentRatings ContentRatings `json:"content_ratings"`
	Certification  string         `json:"-"`
}

// EpisodeInfo is one episode of a season.
type EpisodeInfo struct {
	Number   int     `json:"episode_number"`
	Name     string  `json:"name"`
	Overview string  `json:"overview"`
	Still    string  `json:"still_path"`
	AirDate  string  `json:"air_date"`
	Runtime  int     `json:"runtime"`
	Rating   float64 `json:"vote_average"`
}

// SearchMovie queries movies by title and optional year.
func (t *TMDB) SearchMovie(ctx context.Context, query string, year int) ([]SearchResult, error) {
	return t.searchMovie(ctx, query, year, t.language, false)
}

// SearchMovieEnglish is SearchMovie with en-US titles, used as a fallback for
// release names that only carry the English title.
func (t *TMDB) SearchMovieEnglish(ctx context.Context, query string, year int) ([]SearchResult, error) {
	return t.searchMovie(ctx, query, year, "en-US", false)
}

// SearchMovieAdult searches movies with an explicit include_adult flag. It is
// used by the adult scraper (includeAdult=true); ordinary matching keeps using
// SearchMovie, which always excludes adult titles.
func (t *TMDB) SearchMovieAdult(ctx context.Context, query string, year int, includeAdult bool) ([]SearchResult, error) {
	return t.searchMovie(ctx, query, year, t.language, includeAdult)
}

func (t *TMDB) searchMovie(ctx context.Context, query string, year int, lang string, includeAdult bool) ([]SearchResult, error) {
	q := url.Values{
		"query":         {query},
		"include_adult": {strconv.FormatBool(includeAdult)},
		"language":      {lang},
	}
	if year > 0 {
		// primary_release_year is what TMDB actually filters on; the older
		// "year" parameter was ignored by the mirror this project uses, so
		// wrong-year titles flooded the results.
		q.Set("primary_release_year", strconv.Itoa(year))
	}
	hits, err := t.search(ctx, "/search/movie", q)
	if err == nil && len(hits) == 0 && year > 0 {
		// A wrong year (e.g. a season-pack folder year) filters out the
		// right title; retry without it and let the scorer weigh the year.
		q.Del("primary_release_year")
		return t.search(ctx, "/search/movie", q)
	}
	return hits, err
}

// SearchTV queries series by name and optional first-air year.
func (t *TMDB) SearchTV(ctx context.Context, query string, year int) ([]SearchResult, error) {
	return t.searchTV(ctx, query, year, t.language)
}

// SearchTVEnglish is SearchTV with en-US names.
func (t *TMDB) SearchTVEnglish(ctx context.Context, query string, year int) ([]SearchResult, error) {
	return t.searchTV(ctx, query, year, "en-US")
}

func (t *TMDB) searchTV(ctx context.Context, query string, year int, lang string) ([]SearchResult, error) {
	q := url.Values{"query": {query}, "include_adult": {"false"}, "language": {lang}}
	if year > 0 {
		q.Set("first_air_date_year", strconv.Itoa(year))
	}
	hits, err := t.search(ctx, "/search/tv", q)
	if err == nil && len(hits) == 0 && year > 0 {
		q.Del("first_air_date_year")
		return t.search(ctx, "/search/tv", q)
	}
	return hits, err
}

func (t *TMDB) search(ctx context.Context, path string, q url.Values) ([]SearchResult, error) {
	var out struct {
		Results []SearchResult `json:"results"`
	}
	if err := t.get(ctx, path, q, &out); err != nil {
		return nil, err
	}
	return out.Results, nil
}

// Movie loads movie details.
func (t *TMDB) Movie(ctx context.Context, id int64) (*MovieDetail, error) {
	var out MovieDetail
	if err := t.get(ctx, fmt.Sprintf("/movie/%d", id), t.detailQuery("release_dates"), &out); err != nil {
		return nil, err
	}
	out.Logo = pickLogo(out.Images.Logos, t.language)
	out.Certification = pickMovieCertification(out.ReleaseDates)
	return &out, nil
}

// TV loads series details.
func (t *TMDB) TV(ctx context.Context, id int64) (*TVDetail, error) {
	var out TVDetail
	if err := t.get(ctx, fmt.Sprintf("/tv/%d", id), t.detailQuery("content_ratings"), &out); err != nil {
		return nil, err
	}
	out.Logo = pickLogo(out.Images.Logos, t.language)
	out.Certification = pickTVCertification(out.ContentRatings)
	return &out, nil
}

// Season loads one season's episodes.
func (t *TMDB) Season(ctx context.Context, tvID int64, season int) ([]EpisodeInfo, error) {
	var out struct {
		Episodes []EpisodeInfo `json:"episodes"`
	}
	if err := t.get(ctx, fmt.Sprintf("/tv/%d/season/%d", tvID, season), t.langOnly(), &out); err != nil {
		return nil, err
	}
	return out.Episodes, nil
}

// EpisodeImages loads the still images TMDB offers for one episode.
func (t *TMDB) EpisodeImages(ctx context.Context, tvID int64, season, episode int) ([]Image, error) {
	var out struct {
		Stills []Image `json:"stills"`
	}
	path := fmt.Sprintf("/tv/%d/season/%d/episode/%d/images", tvID, season, episode)
	if err := t.get(ctx, path, nil, &out); err != nil {
		return nil, err
	}
	return out.Stills, nil
}

func (t *TMDB) langOnly() url.Values { return url.Values{"language": {t.language}} }

// detailQuery asks for the title logos plus one extra block (release_dates
// for movies, content_ratings for TV).
func (t *TMDB) detailQuery(extra string) url.Values {
	q := t.langOnly()
	q.Set("append_to_response", "images,credits,"+extra)
	lang := strings.ToLower(t.language)
	if i := strings.IndexAny(lang, "-_"); i > 0 {
		lang = lang[:i]
	}
	inc := lang
	if lang != "en" {
		inc += ",en"
	}
	inc += ",null"
	q.Set("include_image_language", inc)
	return q
}

// pickMovieCertification returns the first non-empty US certification.
func pickMovieCertification(rd ReleaseDates) string {
	for _, region := range rd.Results {
		if region.ISO != "US" {
			continue
		}
		for _, d := range region.Dates {
			if d.Certification != "" {
				return d.Certification
			}
		}
	}
	return ""
}

// pickTVCertification returns the US TV rating.
func pickTVCertification(cr ContentRatings) string {
	for _, region := range cr.Results {
		if region.ISO == "US" && region.Rating != "" {
			return region.Rating
		}
	}
	return ""
}

// pickLogo chooses a title logo, preferring the configured language, then
// English, then textless artwork, and transparent PNGs over JPGs.
func pickLogo(logos []Image, language string) string {
	lang := strings.ToLower(language)
	if i := strings.IndexAny(lang, "-_"); i > 0 {
		lang = lang[:i]
	}
	best, bestScore := "", -1.0
	for _, l := range logos {
		if l.FilePath == "" {
			continue
		}
		score := l.VoteAverage*10 + float64(l.VoteCount)/100
		switch strings.ToLower(l.ISO6391) {
		case lang:
			score += 1000
		case "en":
			score += 500
		case "":
			score += 200
		}
		if strings.HasSuffix(strings.ToLower(l.FilePath), ".png") {
			score += 50
		}
		if score > bestScore {
			best, bestScore = l.FilePath, score
		}
	}
	return best
}

// get performs a rate-limited GET with retries for 429 and 5xx.
func (t *TMDB) get(ctx context.Context, path string, q url.Values, out any) error {
	if q == nil {
		q = url.Values{}
	}
	v4 := strings.HasPrefix(t.key, "eyJ")
	if !v4 && t.proxy == nil {
		q.Set("api_key", t.key)
	}
	endpoint := t.base + path
	if enc := q.Encode(); enc != "" {
		endpoint += "?" + enc
	}

	var lastErr error
	netFails := 0
	for attempt := 1; attempt <= 4; attempt++ {
		if err := t.wait(ctx); err != nil {
			return err
		}
		var proxyToken string
		if t.proxy != nil {
			tok, err := t.proxy.Token(ctx)
			if err != nil {
				return t.safeErr(err, path)
			}
			proxyToken = tok
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		if err != nil {
			return t.safeErr(err, path)
		}
		req.Header.Set("Accept", "application/json")
		req.Header.Set("User-Agent", "MeowFlix-scraper")
		if t.proxy != nil {
			req.Header.Set("Authorization", "Bearer "+proxyToken)
			req.Header.Set("X-MeowFlix-Client", "1")
		} else if v4 {
			req.Header.Set("Authorization", "Bearer "+t.key)
		}
		resp, err := t.hc.Do(req)
		if err != nil {
			lastErr = t.safeErr(err, path)
			if ctx.Err() != nil {
				return ctx.Err()
			}
			// Network failures (unreachable TMDB, bad proxy) repeat for every
			// request; try once more then surface the error quickly.
			netFails++
			if netFails >= 2 {
				break
			}
			continue
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		resp.Body.Close()
		switch {
		case resp.StatusCode == http.StatusOK:
			if err := json.Unmarshal(body, out); err != nil {
				return fmt.Errorf("scrape: decode %s: %w", path, err)
			}
			return nil
		case resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500:
			lastErr = &tmdbStatusError{code: resp.StatusCode, msg: fmt.Sprintf("scrape: TMDB %s: %s", path, resp.Status)}
			if attempt == 3 {
				break // no point sleeping after the last try
			}
			wait := time.Duration(attempt) * time.Second
			if ra := resp.Header.Get("Retry-After"); ra != "" {
				if secs, err := strconv.Atoi(ra); err == nil {
					wait = time.Duration(secs) * time.Second
				}
			}
			// A malicious or misconfigured server must not stall a scan for
			// hours through Retry-After.
			if wait > time.Minute {
				wait = time.Minute
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(wait):
			}
		default:
			if t.proxy != nil && resp.StatusCode == http.StatusUnauthorized && attempt < 4 {
				t.proxy.Invalidate(proxyToken)
				lastErr = &tmdbStatusError{code: resp.StatusCode, msg: fmt.Sprintf("scrape: TMDB proxy auth %s: %s", path, resp.Status)}
				continue
			}
			snippet := strings.TrimSpace(string(body))
			if len(snippet) > 200 {
				snippet = snippet[:200]
			}
			return &tmdbStatusError{code: resp.StatusCode, msg: fmt.Sprintf("scrape: TMDB %s: %s: %s", path, resp.Status, snippet)}
		}
	}
	return lastErr
}

// tmdbStatusError is a non-200 TMDB response. Its Error text matches the
// previous plain error formatting.
type tmdbStatusError struct {
	code int
	msg  string
}

func (e *tmdbStatusError) Error() string { return e.msg }

// tmdbTransportError is a TMDB transport/timeout failure. It keeps the
// underlying error available for errors.Is/As while the message stays scrubbed.
type tmdbTransportError struct {
	err error
	msg string
}

func (e *tmdbTransportError) Error() string { return e.msg }
func (e *tmdbTransportError) Unwrap() error { return e.err }

// safeErr strips the request URL (which carries api_key) from transport
// errors; those strings are shown in the identify dialog and stored in run
// records.
func (t *TMDB) safeErr(err error, path string) error {
	if ue, ok := err.(*url.Error); ok {
		err = ue.Err
	}
	msg := err.Error()
	if t.key != "" {
		msg = strings.ReplaceAll(msg, t.key, "***")
	}
	return &tmdbTransportError{err: err, msg: fmt.Sprintf("scrape: TMDB %s: %s", path, msg)}
}

// wait paces requests. The lock is held across the sleep so concurrent
// workers queue up instead of all observing the same "next" deadline and
// firing together.
func (t *TMDB) wait(ctx context.Context) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if d := time.Until(t.last.Add(t.delay)); d > 0 {
		timer := time.NewTimer(d)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-timer.C:
		}
	}
	t.last = time.Now()
	return nil
}

// genreNames flattens TMDB genre objects.
// GenreNames flattens TMDB genre objects (exported for hosts).
func GenreNames(genres []Genre) []string { return genreNames(genres) }

func genreNames(genres []Genre) []string {
	out := make([]string, 0, len(genres))
	for _, g := range genres {
		if g.Name != "" {
			out = append(out, g.Name)
		}
	}
	return out
}

func orDefault(s, def string) string {
	if strings.TrimSpace(s) == "" {
		return def
	}
	return s
}

// ExternalIMDB resolves the IMDb id of a TMDB movie or series through
// /external_ids. mediaType is "movie" or "tv"; an empty result means TMDB has
// no IMDb id for the item.
func (t *TMDB) ExternalIMDB(ctx context.Context, mediaType string, tmdbID int64) (string, error) {
	if tmdbID <= 0 {
		return "", nil
	}
	if mediaType != "movie" {
		mediaType = "tv"
	}
	var doc struct {
		ImdbID string `json:"imdb_id"`
	}
	if err := t.get(ctx, fmt.Sprintf("/%s/%d/external_ids", mediaType, tmdbID), nil, &doc); err != nil {
		return "", err
	}
	return strings.TrimSpace(doc.ImdbID), nil
}
