package scrape

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// tmdbAdultScraper adapts the regular TMDB client to the AdultScraper
// interface. Searches pass include_adult=true; detail mapping only covers the
// basic fields TMDB provides (title, original title, overview, images, cast,
// genres, runtime, rating).
type tmdbAdultScraper struct {
	tmdb    *TMDB
	cache   *adultDetailCache
	timeout time.Duration
}

func newTMDBAdultScraper(opts AdultOptions) (*tmdbAdultScraper, error) {
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = adultDefaultTimeout
	}
	hc := opts.HTTPClient
	if hc == nil {
		proxyFn, err := NewProxyFunc(opts.Proxy)
		if err != nil {
			return nil, err
		}
		hc = newHTTPClient(timeout, proxyFn)
	}
	t, err := NewTMDB(TMDBOptions{
		APIKey:    opts.APIKey,
		APIBase:   opts.APIBase,
		ImageBase: opts.ImageBase,
		Language:  opts.Language,
		UseProxy:  opts.UseProxy,
		Client:    hc,
		// Always keep the TMDB client's polite pacing (about 10 req/s),
		// regardless of whether the caller injected an HTTPClient.
		Delay: 100 * time.Millisecond,
	})
	if err != nil {
		return nil, err
	}
	return &tmdbAdultScraper{tmdb: t, cache: newAdultDetailCache(), timeout: timeout}, nil
}

func (s *tmdbAdultScraper) Name() string { return "tmdb" }

// requestContext applies the configured per-request timeout even when the
// caller injected an HTTPClient without a Timeout of its own.
func (s *tmdbAdultScraper) requestContext(ctx context.Context) (context.Context, context.CancelFunc) {
	if s.timeout <= 0 {
		return ctx, func() {}
	}
	return context.WithTimeout(ctx, s.timeout)
}

func (s *tmdbAdultScraper) Search(ctx context.Context, q AdultQuery) ([]AdultCandidate, error) {
	query := q.QueryText()
	if query == "" {
		return nil, nil
	}
	rctx, cancel := s.requestContext(ctx)
	defer cancel()
	hits, err := s.tmdb.SearchMovieAdult(rctx, query, 0, true)
	if err != nil {
		return nil, fmt.Errorf("scrape: tmdb adult search: %w", err)
	}
	cands := make([]AdultCandidate, 0, len(hits))
	for _, h := range hits {
		if h.ID <= 0 {
			continue
		}
		cands = append(cands, AdultCandidate{
			Provider: "tmdb",
			ID:       strconv.FormatInt(h.ID, 10),
			Title:    h.displayTitle(),
		})
	}
	return cands, nil
}

func (s *tmdbAdultScraper) Detail(ctx context.Context, id string) (AdultDetail, error) {
	raw := strings.TrimSpace(id)
	if len(raw) > 5 && strings.EqualFold(raw[:5], "tmdb#") {
		raw = raw[5:]
	}
	tmdbID, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || tmdbID <= 0 {
		return AdultDetail{}, fmt.Errorf("scrape: tmdb adult detail: invalid id %q", id)
	}
	cacheKey := "tmdb#" + raw
	if d, ok := s.cache.get(cacheKey); ok {
		return d, nil
	}
	rctx, cancel := s.requestContext(ctx)
	defer cancel()
	m, err := s.tmdb.Movie(rctx, tmdbID)
	if err != nil {
		return AdultDetail{}, fmt.Errorf("scrape: tmdb adult detail: %w", err)
	}
	d := AdultDetail{
		Title:         m.Title,
		OriginalTitle: m.OriginalTitle,
		Outline:       m.Overview,
		ReleaseDate:   m.Release,
		Runtime:       float64(m.Runtime),
		Rating:        m.Rating,
		Cover:         s.tmdb.ImageURL(m.PosterPath, "original"),
		Fanart:        s.tmdb.ImageURL(m.Backdrop, "original"),
		Provider:      "tmdb",
		Tags:          genreNames(m.Genres),
	}
	for _, c := range m.Credits.Cast {
		if name := strings.TrimSpace(c.Name); name != "" {
			d.Actors = append(d.Actors, name)
		}
	}
	var directors []string
	for _, c := range m.Credits.Crew {
		if strings.EqualFold(strings.TrimSpace(c.Job), "Director") {
			if name := strings.TrimSpace(c.Name); name != "" {
				directors = append(directors, name)
			}
		}
	}
	if len(directors) > 0 {
		d.Director = strings.Join(directors, ", ")
	}
	uid := m.ID
	if uid <= 0 {
		uid = tmdbID
	}
	d.UniqueIDs = map[string]string{
		fmt.Sprintf("tmdb#%d", uid): strconv.FormatInt(uid, 10),
	}
	s.cache.set(cacheKey, d)
	return d, nil
}
