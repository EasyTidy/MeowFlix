// Package skip holds the pure skip-intro/outro logic: marker merging,
// validation, target keys, chapter matching, the IntroDB client and the
// per-playback Tracker. It has no dependency on internal/ so it stays easy to
// test and reuse.
package skip

import (
	"context"
	"fmt"
)

// Field identifies one of the four skip marker timestamps (seconds).
type Field int

const (
	FieldIntroStart Field = iota
	FieldIntroEnd
	FieldOutroStart
	FieldOutroEnd
)

// Kind is the skippable segment at the current playback position.
type Kind string

const (
	KindIntro Kind = "intro"
	KindOutro Kind = "outro"
)

// Markers are the merged or per-source skip timestamps. Any field may be nil
// when its source did not identify it.
type Markers struct {
	IntroStart *float64 `json:"intro_start,omitempty"`
	IntroEnd   *float64 `json:"intro_end,omitempty"`
	OutroStart *float64 `json:"outro_start,omitempty"`
	OutroEnd   *float64 `json:"outro_end,omitempty"`
	// Sources records which provider supplied each non-nil field.
	Sources map[Field]string `json:"-"`
	// Confidence is the source's confidence (0..1), stored with the row.
	Confidence float64 `json:"-"`
}

// Target describes the media item whose markers are looked up.
type Target struct {
	Key             string
	TMDBID          int64
	ImdbID          string
	Season, Episode int
	LocalPaths      []string // best path first; only local items provide these
	Runtime         float64  // seconds; 0 = unknown
}

// IsEpisode reports whether the target addresses a TV episode (season and
// episode numbers present) rather than a movie.
func (t Target) IsEpisode() bool { return t.Season > 0 || t.Episode > 0 }

// Ptr returns a pointer to v (test/helper convenience).
func Ptr(v float64) *float64 { return &v }

// Provider supplies markers from one source.
type Provider interface {
	Name() string
	Lookup(ctx context.Context, t Target) (Markers, error)
}

// ProviderResult pairs a provider name with its markers for merging.
type ProviderResult struct {
	Name    string
	Markers Markers
}

// TargetKey returns the canonical storage key for t, or "" when no stable ID
// is available.
func TargetKey(t Target) string {
	if t.Key != "" {
		return t.Key
	}
	if t.TMDBID > 0 {
		if t.IsEpisode() {
			return TMDBEpisodeKey(t.TMDBID, t.Season, t.Episode)
		}
		return TMDBMovieKey(t.TMDBID)
	}
	if t.ImdbID != "" {
		if t.IsEpisode() {
			return IMDBEpisodeKey(t.ImdbID, t.Season, t.Episode)
		}
		return IMDBMovieKey(t.ImdbID)
	}
	return ""
}

// TMDBMovieKey is the key of a TMDB movie.
func TMDBMovieKey(tmdbID int64) string { return fmt.Sprintf("tmdb:%d", tmdbID) }

// TMDBEpisodeKey is the key of a TMDB episode.
func TMDBEpisodeKey(tmdbID int64, season, episode int) string {
	return fmt.Sprintf("tmdb:%d:s%de%d", tmdbID, season, episode)
}

// IMDBMovieKey is the key of an IMDb movie.
func IMDBMovieKey(imdbID string) string { return "imdb:" + imdbID }

// IMDBEpisodeKey is the key of an IMDb episode.
func IMDBEpisodeKey(imdbID string, season, episode int) string {
	return fmt.Sprintf("imdb:%s:s%de%d", imdbID, season, episode)
}

// ItemKey is the fallback key of a local item without any external id.
func ItemKey(libraryID int64, itemKey string) string {
	return fmt.Sprintf("item:%d:%s", libraryID, itemKey)
}

// MergeProviderResults combines provider results ordered from highest to
// lowest priority, taking each field from the first result that has it, then
// validates the result against runtime.
func MergeProviderResults(results []ProviderResult, runtime float64) Markers {
	out := Markers{Sources: map[Field]string{}}
	for _, r := range results {
		take := func(field Field, dst **float64, src *float64) {
			if *dst != nil || src == nil {
				return
			}
			v := *src
			*dst = &v
			out.Sources[field] = r.Name
		}
		take(FieldIntroStart, &out.IntroStart, r.Markers.IntroStart)
		take(FieldIntroEnd, &out.IntroEnd, r.Markers.IntroEnd)
		take(FieldOutroStart, &out.OutroStart, r.Markers.OutroStart)
		take(FieldOutroEnd, &out.OutroEnd, r.Markers.OutroEnd)
	}
	return Validate(out, runtime)
}

// Merge is the variadic form of MergeProviderResults.
func Merge(results ...ProviderResult) Markers {
	return MergeProviderResults(results, 0)
}

// Validate drops impossible fields: negative times, an interval whose end is
// not after its start, or an end past the known runtime. Fields without a
// runtime bound are kept as-is; runtime 0 means unknown.
func Validate(m Markers, runtime float64) Markers {
	out := Markers{Sources: map[Field]string{}}
	carry := func(field Field, dst **float64, src *float64) {
		if src == nil {
			return
		}
		v := *src
		*dst = &v
		if s, ok := m.Sources[field]; ok {
			out.Sources[field] = s
		}
	}
	drop := func(field Field, dst **float64) {
		*dst = nil
		delete(out.Sources, field)
	}
	carry(FieldIntroStart, &out.IntroStart, m.IntroStart)
	carry(FieldIntroEnd, &out.IntroEnd, m.IntroEnd)
	carry(FieldOutroStart, &out.OutroStart, m.OutroStart)
	carry(FieldOutroEnd, &out.OutroEnd, m.OutroEnd)

	validatePair := func(sf, ef Field, start, end **float64) {
		invalid := (*start != nil && **start < 0) || (*end != nil && **end <= 0) ||
			(*start != nil && *end != nil && **start >= **end)
		if invalid {
			drop(sf, start)
			drop(ef, end)
			return
		}
		if runtime > 0 {
			if *end != nil && **end > runtime {
				drop(ef, end)
			}
			if *start != nil && **start > runtime {
				drop(sf, start)
				drop(ef, end)
				return
			}
			if *start != nil && *end != nil && **start >= **end {
				drop(sf, start)
				drop(ef, end)
			}
		}
	}
	validatePair(FieldIntroStart, FieldIntroEnd, &out.IntroStart, &out.IntroEnd)
	validatePair(FieldOutroStart, FieldOutroEnd, &out.OutroStart, &out.OutroEnd)
	return out
}

// HasAny reports whether at least one timestamp is set.
func (m Markers) HasAny() bool {
	return m.IntroStart != nil || m.IntroEnd != nil || m.OutroStart != nil || m.OutroEnd != nil
}

// SourceName returns the provider name for a field, or "".
func (m Markers) SourceName(f Field) string {
	if m.Sources == nil {
		return ""
	}
	return m.Sources[f]
}

// Status is the JSON shape sent in now_playing events.
type Status struct {
	IntroStart *float64 `json:"intro_start,omitempty"`
	IntroEnd   *float64 `json:"intro_end,omitempty"`
	OutroStart *float64 `json:"outro_start,omitempty"`
	OutroEnd   *float64 `json:"outro_end,omitempty"`
	Active     Kind     `json:"active,omitempty"`
}

// Status builds the now_playing skip status with the given active interval.
func (m Markers) Status(active Kind) Status {
	return Status{
		IntroStart: m.IntroStart, IntroEnd: m.IntroEnd,
		OutroStart: m.OutroStart, OutroEnd: m.OutroEnd,
		Active: active,
	}
}
