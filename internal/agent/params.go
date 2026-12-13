// Package agent holds the pure logic of the AI agent API: query parsing,
// response shapes and the taste profile. It imports no daemon or HTTP handler
// type, so every rule here is unit-testable on its own.
package agent

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

const (
	DefaultLimit     = 20
	MaxLimit         = 50
	MaxOverviewRunes = 1000
	MaxResponseBytes = 1 << 20
)

var (
	allowedSources = []string{"local", "emby", "all"}
	allowedKinds   = []string{"movie", "series", "any"}
	allowedWatched = []string{"unwatched", "watched", "all"}
	allowedSorts   = []string{"title", "year", "rating", "added", "runtime"}
	allowedDirs    = []string{"asc", "desc"}
	allowedFields  = []string{"basic", "full"}
)

// Params is one validated read query.
type Params struct {
	Source     string
	Kind       string
	Genre      string
	Person     string
	Search     string
	YearFrom   int
	YearTo     int
	RatingMin  float64
	RuntimeMax int
	Watched    string
	Sort       string
	Dir        string
	Limit      int
	Offset     int
	Fields     string
	Fresh      bool
	Page       int
}

// ParamError names the offending query parameter.
type ParamError struct {
	Param  string
	Value  string
	Reason string
}

func (e *ParamError) Error() string {
	return fmt.Sprintf("invalid %s %q: %s", e.Param, e.Value, e.Reason)
}

func oneOf(name, value string, allowed []string) error {
	for _, a := range allowed {
		if value == a {
			return nil
		}
	}
	return &ParamError{Param: name, Value: value, Reason: "must be one of " + strings.Join(allowed, "|")}
}

// ParseParams validates a query. defaultWatched is used when "watched" is
// absent: "unwatched" for candidates, "all" everywhere else.
func ParseParams(q url.Values, defaultWatched string) (Params, error) {
	p := Params{
		Source: "all", Kind: "any", Watched: defaultWatched,
		Sort: "rating", Dir: "desc", Limit: DefaultLimit, Fields: "basic", Page: 1,
	}
	if v := q.Get("source"); v != "" {
		p.Source = v
	}
	if err := oneOf("source", p.Source, allowedSources); err != nil {
		return Params{}, err
	}
	if v := q.Get("kind"); v != "" {
		p.Kind = v
	}
	if err := oneOf("kind", p.Kind, allowedKinds); err != nil {
		return Params{}, err
	}
	p.Genre = strings.TrimSpace(q.Get("genre"))
	p.Person = strings.TrimSpace(q.Get("person"))
	p.Search = strings.TrimSpace(q.Get("search"))
	if v := q.Get("watched"); v != "" {
		p.Watched = v
	}
	if err := oneOf("watched", p.Watched, allowedWatched); err != nil {
		return Params{}, err
	}
	if v := q.Get("sort"); v != "" {
		p.Sort = v
	}
	if err := oneOf("sort", p.Sort, allowedSorts); err != nil {
		return Params{}, err
	}
	if v := q.Get("dir"); v != "" {
		p.Dir = v
	}
	if err := oneOf("dir", p.Dir, allowedDirs); err != nil {
		return Params{}, err
	}
	if v := q.Get("fields"); v != "" {
		p.Fields = v
	}
	if err := oneOf("fields", p.Fields, allowedFields); err != nil {
		return Params{}, err
	}
	if v := q.Get("year_from"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			return Params{}, &ParamError{Param: "year_from", Value: v, Reason: "must be a year"}
		}
		p.YearFrom = n
	}
	if v := q.Get("year_to"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			return Params{}, &ParamError{Param: "year_to", Value: v, Reason: "must be a year"}
		}
		p.YearTo = n
	}
	if p.YearFrom > 0 && p.YearTo > 0 && p.YearFrom > p.YearTo {
		return Params{}, &ParamError{Param: "year_from", Value: q.Get("year_from"), Reason: "must not be after year_to"}
	}
	if v := q.Get("rating_min"); v != "" {
		f, err := strconv.ParseFloat(v, 64)
		if err != nil || f < 0 || f > 10 {
			return Params{}, &ParamError{Param: "rating_min", Value: v, Reason: "must be between 0 and 10"}
		}
		p.RatingMin = f
	}
	if v := q.Get("runtime_max"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n <= 0 {
			return Params{}, &ParamError{Param: "runtime_max", Value: v, Reason: "must be minutes > 0"}
		}
		p.RuntimeMax = n
	}
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > MaxLimit {
			return Params{}, &ParamError{Param: "limit", Value: v, Reason: fmt.Sprintf("must be between 1 and %d", MaxLimit)}
		}
		p.Limit = n
	}
	if v := q.Get("offset"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			return Params{}, &ParamError{Param: "offset", Value: v, Reason: "must be >= 0"}
		}
		p.Offset = n
	}
	if v := q.Get("page"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			return Params{}, &ParamError{Param: "page", Value: v, Reason: "must be >= 1"}
		}
		p.Page = n
	}
	if v := q.Get("fresh"); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			return Params{}, &ParamError{Param: "fresh", Value: v, Reason: "must be true or false"}
		}
		p.Fresh = b
	}
	return p, nil
}
