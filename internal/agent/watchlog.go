package agent

import (
	"fmt"
	"strings"
	"time"
)

// WatchlogInput is the create payload for an external watch record.
type WatchlogInput struct {
	Title     string  `json:"title"`
	Year      int     `json:"year,omitempty"`
	Kind      string  `json:"kind,omitempty"`
	TMDBID    int64   `json:"tmdb_id,omitempty"`
	WatchedAt string  `json:"watched_at,omitempty"`
	Venue     string  `json:"venue,omitempty"`
	VenueKind string  `json:"venue_kind,omitempty"`
	Rating    float64 `json:"rating,omitempty"`
	Favorite  bool    `json:"favorite,omitempty"`
	Note      string  `json:"note,omitempty"`
	IsAdult   bool    `json:"is_adult,omitempty"`
	Force     bool    `json:"force,omitempty"`
}

// WatchlogPatch updates supplied fields; nil means unchanged.
type WatchlogPatch struct {
	Title        *string  `json:"title,omitempty"`
	Year         *int     `json:"year,omitempty"`
	Kind         *string  `json:"kind,omitempty"`
	TMDBID       *int64   `json:"tmdb_id,omitempty"`
	WatchedAt    *string  `json:"watched_at,omitempty"`
	Venue        *string  `json:"venue,omitempty"`
	VenueKind    *string  `json:"venue_kind,omitempty"`
	Rating       *float64 `json:"rating,omitempty"`
	Favorite     *bool    `json:"favorite,omitempty"`
	Note         *string  `json:"note,omitempty"`
	PosterPath   *string  `json:"poster_path,omitempty"`
	BackdropPath *string  `json:"backdrop_path,omitempty"`
	Overview     *string  `json:"overview,omitempty"`
	IsAdult      *bool    `json:"is_adult,omitempty"`
	MatchState   *string  `json:"match_state,omitempty"`
}

// WatchlogFilter selects watch records. IncludeAdult is set by the caller
// from agent.include_adult (never from a client query parameter).
type WatchlogFilter struct {
	Query        string `json:"query,omitempty"`
	Year         int    `json:"year,omitempty"`
	VenueKind    string `json:"venue_kind,omitempty"`
	Favorite     *bool  `json:"favorite,omitempty"`
	From         string `json:"from,omitempty"`
	To           string `json:"to,omitempty"`
	Sort         string `json:"sort,omitempty"`
	Limit        int    `json:"limit,omitempty"`
	Offset       int    `json:"offset,omitempty"`
	IncludeAdult bool   `json:"-"`
}

// WatchlogRecord is the API shape of an external watch record. Duplicate is
// only set on the create response when an existing record was returned.
type WatchlogRecord struct {
	ID           int64   `json:"id"`
	Title        string  `json:"title"`
	Year         int     `json:"year,omitempty"`
	Kind         string  `json:"kind"`
	TMDBID       int64   `json:"tmdb_id,omitempty"`
	WatchedAt    string  `json:"watched_at,omitempty"`
	Venue        string  `json:"venue,omitempty"`
	VenueKind    string  `json:"venue_kind,omitempty"`
	Rating       float64 `json:"rating,omitempty"`
	Favorite     bool    `json:"favorite,omitempty"`
	Note         string  `json:"note,omitempty"`
	PosterPath   string  `json:"poster_path,omitempty"`
	BackdropPath string  `json:"backdrop_path,omitempty"`
	Overview     string  `json:"overview,omitempty"`
	IsAdult      bool    `json:"is_adult,omitempty"`
	MatchState   string  `json:"match_state"`
	CreatedAt    int64   `json:"created_at,omitempty"`
	UpdatedAt    int64   `json:"updated_at,omitempty"`
	Duplicate    bool    `json:"duplicate,omitempty"`
	// LocalMatches lists local item ids matching the record by TMDB id or
	// title+year, for the
	// "already in library" badge. It is computed by the list handler.
	LocalMatches []int64 `json:"local_matches,omitempty"`
}

var (
	validWatchKinds      = map[string]bool{"movie": true, "series": true, "unknown": true}
	validWatchVenueKinds = map[string]bool{"": true, "cinema": true, "streaming": true, "tv": true, "other": true}
	validWatchStates     = map[string]bool{"matched": true, "unmatched": true, "manual": true}
)

func normalizeWatchKind(kind string) string {
	k := strings.ToLower(strings.TrimSpace(kind))
	if k == "" {
		return "movie"
	}
	return k
}

func normalizeVenueKind(kind string) string {
	return strings.ToLower(strings.TrimSpace(kind))
}

func validateWatchedAt(s string) error {
	if s == "" {
		return nil
	}
	if _, err := time.Parse("2006-01-02", s); err != nil {
		return fmt.Errorf("watched_at must be YYYY-MM-DD")
	}
	return nil
}

// ParseWatchlogInput trims and validates an input payload. The returned error
// message is stable English and suitable for a 400 response.
func ParseWatchlogInput(in WatchlogInput) (WatchlogInput, error) {
	in.Title = strings.TrimSpace(in.Title)
	if in.Title == "" {
		return in, fmt.Errorf("title is required")
	}
	in.Kind = normalizeWatchKind(in.Kind)
	if !validWatchKinds[in.Kind] {
		return in, fmt.Errorf("kind must be one of movie, series, unknown")
	}
	if in.Year < 0 {
		return in, fmt.Errorf("year must be >= 0")
	}
	if in.TMDBID < 0 {
		return in, fmt.Errorf("tmdb_id must be >= 0")
	}
	if in.Rating < 0 || in.Rating > 10 {
		return in, fmt.Errorf("rating must be between 0 and 10")
	}
	in.VenueKind = normalizeVenueKind(in.VenueKind)
	if !validWatchVenueKinds[in.VenueKind] {
		return in, fmt.Errorf("venue_kind must be one of cinema, streaming, tv, other")
	}
	if err := validateWatchedAt(in.WatchedAt); err != nil {
		return in, err
	}
	return in, nil
}

// ParseWatchlogPatch validates the fields present in a patch.
func ParseWatchlogPatch(in WatchlogPatch) (WatchlogPatch, error) {
	if in.Title != nil {
		v := strings.TrimSpace(*in.Title)
		if v == "" {
			return in, fmt.Errorf("title is required")
		}
		in.Title = &v
	}
	if in.Kind != nil {
		v := normalizeWatchKind(*in.Kind)
		if !validWatchKinds[v] {
			return in, fmt.Errorf("kind must be one of movie, series, unknown")
		}
		in.Kind = &v
	}
	if in.Year != nil && *in.Year < 0 {
		return in, fmt.Errorf("year must be >= 0")
	}
	if in.TMDBID != nil && *in.TMDBID < 0 {
		return in, fmt.Errorf("tmdb_id must be >= 0")
	}
	if in.Rating != nil && (*in.Rating < 0 || *in.Rating > 10) {
		return in, fmt.Errorf("rating must be between 0 and 10")
	}
	if in.VenueKind != nil {
		v := normalizeVenueKind(*in.VenueKind)
		if !validWatchVenueKinds[v] {
			return in, fmt.Errorf("venue_kind must be one of cinema, streaming, tv, other")
		}
		in.VenueKind = &v
	}
	if in.WatchedAt != nil {
		if err := validateWatchedAt(*in.WatchedAt); err != nil {
			return in, err
		}
	}
	if in.MatchState != nil && !validWatchStates[*in.MatchState] {
		return in, fmt.Errorf("match_state must be one of matched, unmatched, manual")
	}
	return in, nil
}
