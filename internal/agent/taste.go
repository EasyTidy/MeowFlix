package agent

import (
	"math"
	"sort"
	"time"

	"github.com/EasyTidy/MeowFlix/internal/trakt"
)

// TraktEntry is one show or movie in the user's history after collapsing
// individual episodes into their series.
type TraktEntry struct {
	TMDBID    int64
	Kind      string // movie | series | unknown
	Title     string
	Year      int
	Count     int
	WatchedAt time.Time
	Season    int
	Episode   int
}

// AggregateTraktHistory collapses episodes of the same show into one entry.
// Entries without a TMDB id stay separate: there is no safe key to merge them.
func AggregateTraktHistory(in []trakt.HistoryItem) []TraktEntry {
	type key struct {
		kind  string
		tmdb  int64
		index int
	}
	counts := make(map[key]int, len(in))
	latest := make(map[key]TraktEntry, len(in))
	order := make([]key, 0, len(in))
	for i, h := range in {
		kind := "unknown"
		tmdb := h.MovieTMDB
		if h.Type == "episode" || h.Type == "show" {
			kind, tmdb = "series", h.ShowTMDB
		} else if h.Type == "movie" {
			kind = "movie"
		}
		k := key{kind: kind, tmdb: tmdb, index: i}
		if tmdb != 0 {
			k.index = 0
		}
		if _, seen := counts[k]; !seen {
			order = append(order, k)
		}
		counts[k]++
		entry := TraktEntry{
			TMDBID: tmdb, Kind: kind, Title: h.Title, Year: h.Year,
			WatchedAt: h.WatchedAt, Season: h.Season, Episode: h.Episode,
		}
		if old, ok := latest[k]; !ok || entry.WatchedAt.After(old.WatchedAt) {
			latest[k] = entry
		}
	}
	out := make([]TraktEntry, 0, len(order))
	for _, k := range order {
		e := latest[k]
		e.Count = counts[k]
		out = append(out, e)
	}
	return out
}

const (
	MinWatchedForProfile = 5
	ProfileTopN          = 10
	GemRatingMin         = 8.0
	MaxGems              = 20
)

// Watched is one entry of the watched or favourite set.
type Watched struct {
	Genres  []string
	Year    int
	Runtime int
	Rating  float64
	People  []Person
}

type Bucket struct {
	Name  string  `json:"name"`
	Count int     `json:"count"`
	Share float64 `json:"share"`
}

type DecadeBucket struct {
	Decade int     `json:"decade"`
	Count  int     `json:"count"`
	Share  float64 `json:"share"`
}

type PersonBucket struct {
	Name  string `json:"name"`
	Role  string `json:"role,omitempty"`
	Count int    `json:"count"`
}

type RatingStat struct {
	Avg        float64 `json:"avg"`
	TraktAvg   float64 `json:"trakt_avg,omitempty"`
	RatedCount int     `json:"rated_count"`
}

type RuntimeStat struct {
	AvgMinutes int `json:"avg_minutes"`
}

type Gem struct {
	Source string  `json:"source"`
	ID     string  `json:"id"`
	Title  string  `json:"title"`
	Rating float64 `json:"rating"`
}

// Profile is the taste summary. It is statistics, not a recommendation.
type Profile struct {
	WatchedCount     int            `json:"watched_count"`
	FavoriteCount    int            `json:"favorite_count"`
	InsufficientData bool           `json:"insufficient_data,omitempty"`
	Sampled          bool           `json:"sampled,omitempty"`
	SampleLimit      int            `json:"sample_limit,omitempty"`
	Genres           []Bucket       `json:"genres"`
	Decades          []DecadeBucket `json:"decades"`
	People           []PersonBucket `json:"people"`
	Rating           RatingStat     `json:"rating"`
	Runtime          RuntimeStat    `json:"runtime"`
	GemsUnwatched    []Gem          `json:"gems_unwatched"`
}

// BuildProfile summarises the watched set. traktRatings are the user's own
// 1-10 ratings; gems are unwatched library items, filtered and capped here.
func BuildProfile(watched, favorites []Watched, traktRatings []int, gems []Gem, sampled bool, sampleLimit int) Profile {
	p := Profile{
		WatchedCount:  len(watched),
		FavoriteCount: len(favorites),
		Sampled:       sampled,
		SampleLimit:   sampleLimit,
		Genres:        []Bucket{},
		Decades:       []DecadeBucket{},
		People:        []PersonBucket{},
		GemsUnwatched: []Gem{},
	}
	if len(watched) < MinWatchedForProfile {
		p.InsufficientData = true
	}
	p.Genres = topBuckets(countGenres(watched), len(watched), ProfileTopN)
	p.Decades = decadeBuckets(countDecades(watched), len(watched))
	p.People = topPeople(watched, ProfileTopN)
	p.Rating = ratingStat(watched, traktRatings)
	p.Runtime = runtimeStat(watched)
	p.GemsUnwatched = pickGems(gems)
	return p
}

func share(n, total int) float64 {
	if total == 0 {
		return 0
	}
	return float64(n) / float64(total)
}

func round1(f float64) float64 { return math.Round(f*10) / 10 }

func countGenres(watched []Watched) map[string]int {
	out := map[string]int{}
	for _, w := range watched {
		seen := map[string]bool{}
		for _, g := range w.Genres {
			if g == "" || seen[g] {
				continue
			}
			seen[g] = true
			out[g]++
		}
	}
	return out
}

func countDecades(watched []Watched) map[int]int {
	out := map[int]int{}
	for _, w := range watched {
		if w.Year > 0 {
			out[w.Year/10*10]++
		}
	}
	return out
}

func topBuckets(counts map[string]int, total, top int) []Bucket {
	out := make([]Bucket, 0, len(counts))
	for name, n := range counts {
		out = append(out, Bucket{Name: name, Count: n, Share: share(n, total)})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Name < out[j].Name
	})
	if top > 0 && len(out) > top {
		out = out[:top]
	}
	return out
}

func decadeBuckets(counts map[int]int, total int) []DecadeBucket {
	out := make([]DecadeBucket, 0, len(counts))
	for d, n := range counts {
		out = append(out, DecadeBucket{Decade: d, Count: n, Share: share(n, total)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Decade < out[j].Decade })
	return out
}

func topPeople(watched []Watched, top int) []PersonBucket {
	type key struct{ name, role string }
	counts := map[key]int{}
	for _, w := range watched {
		seen := map[key]bool{}
		for _, p := range w.People {
			k := key{p.Name, p.Role}
			if p.Name == "" || seen[k] {
				continue
			}
			seen[k] = true
			counts[k]++
		}
	}
	out := make([]PersonBucket, 0, len(counts))
	for k, n := range counts {
		out = append(out, PersonBucket{Name: k.name, Role: k.role, Count: n})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Name < out[j].Name
	})
	if top > 0 && len(out) > top {
		out = out[:top]
	}
	return out
}

func ratingStat(watched []Watched, traktRatings []int) RatingStat {
	st := RatingStat{RatedCount: len(traktRatings)}
	var sum float64
	var n int
	for _, w := range watched {
		if w.Rating > 0 {
			sum += w.Rating
			n++
		}
	}
	if n > 0 {
		st.Avg = round1(sum / float64(n))
	}
	if len(traktRatings) > 0 {
		total := 0
		for _, r := range traktRatings {
			total += r
		}
		st.TraktAvg = round1(float64(total) / float64(len(traktRatings)))
	}
	return st
}

func runtimeStat(watched []Watched) RuntimeStat {
	var sum, n int
	for _, w := range watched {
		if w.Runtime > 0 {
			sum += w.Runtime
			n++
		}
	}
	if n == 0 {
		return RuntimeStat{}
	}
	return RuntimeStat{AvgMinutes: sum / n}
}

func pickGems(gems []Gem) []Gem {
	out := make([]Gem, 0, len(gems))
	for _, g := range gems {
		if g.Rating >= GemRatingMin {
			out = append(out, g)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Rating != out[j].Rating {
			return out[i].Rating > out[j].Rating
		}
		return out[i].Title < out[j].Title
	})
	if len(out) > MaxGems {
		out = out[:MaxGems]
	}
	return out
}
