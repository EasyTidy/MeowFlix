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
	tmdb  *TMDB
	cache *adultDetailCache
}

func newTMDBAdultScraper(opts AdultOptions) (*tmdbAdultScraper, error) {
	if strings.TrimSpace(opts.APIKey) == "" {
		return nil, fmt.Errorf("scrape: TMDB API key is empty")
	}
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = adultDefaultTimeout
	}
	hc := opts.HTTPClient
	delay := 100 * time.Millisecond
	if hc == nil {
		hc = newHTTPClient(timeout, nil)
	} else {
		// Injected clients are used by tests and embedders; avoid the polite
		// production pacing delay there.
		delay = time.Millisecond
	}
	t, err := NewTMDB(TMDBOptions{
		APIKey:    opts.APIKey,
		APIBase:   opts.APIBase,
		ImageBase: opts.ImageBase,
		Language:  opts.Language,
		Client:    hc,
		Delay:     delay,
	})
	if err != nil {
		return nil, err
	}
	return &tmdbAdultScraper{tmdb: t, cache: newAdultDetailCache()}, nil
}

func (s *tmdbAdultScraper) Name() string { return "tmdb" }

func (s *tmdbAdultScraper) Search(ctx context.Context, q AdultQuery) ([]AdultCandidate, error) {
	query := q.QueryText()
	if query == "" {
		return nil, nil
	}
	hits, err := s.tmdb.SearchMovieAdult(ctx, query, 0, true)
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
	m, err := s.tmdb.Movie(ctx, tmdbID)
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
