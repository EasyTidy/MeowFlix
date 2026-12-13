package agent

import (
	"math"
	"testing"

	"github.com/EasyTidy/MeowFlix/internal/trakt"
)

func watchedSet() []Watched {
	return []Watched{
		{Genres: []string{"科幻", "冒险"}, Year: 2010, Runtime: 148, Rating: 8.4, People: []Person{{Name: "诺兰", Role: "Director"}}},
		{Genres: []string{"科幻"}, Year: 2014, Runtime: 169, Rating: 8.0, People: []Person{{Name: "诺兰", Role: "Director"}}},
		{Genres: []string{"剧情"}, Year: 1994, Runtime: 142, Rating: 9.3, People: []Person{{Name: "其他", Role: "Actor"}}},
		{Genres: []string{"科幻"}, Year: 2017, Runtime: 120, Rating: 7.0},
		{Genres: []string{"喜剧"}, Year: 2008, Runtime: 100, Rating: 6.5},
	}
}

func TestBuildProfileInsufficient(t *testing.T) {
	p := BuildProfile([]Watched{{Genres: []string{"科幻"}}}, nil, nil, nil, false, 0)
	if !p.InsufficientData || p.WatchedCount != 1 {
		t.Fatalf("profile = %+v", p)
	}
	if p.Genres == nil || p.Decades == nil || p.People == nil || p.GemsUnwatched == nil {
		t.Fatal("slices must be empty arrays, not nil")
	}
}

func TestBuildProfileCounts(t *testing.T) {
	p := BuildProfile(watchedSet(), []Watched{{}}, []int{9, 8}, nil, false, 0)
	if p.InsufficientData || p.WatchedCount != 5 || p.FavoriteCount != 1 {
		t.Fatalf("counts = %+v", p)
	}
	if len(p.Genres) == 0 || p.Genres[0].Name != "科幻" || p.Genres[0].Count != 3 {
		t.Fatalf("genres = %+v", p.Genres)
	}
	if math.Abs(p.Genres[0].Share-0.6) > 1e-9 {
		t.Fatalf("share = %v", p.Genres[0].Share)
	}
	if len(p.Decades) != 3 || p.Decades[0].Decade != 1990 {
		t.Fatalf("decades = %+v", p.Decades)
	}
	if len(p.People) == 0 || p.People[0].Name != "诺兰" || p.People[0].Count != 2 {
		t.Fatalf("people = %+v", p.People)
	}
	if p.Rating.TraktAvg != 8.5 || p.Rating.RatedCount != 2 {
		t.Fatalf("rating = %+v", p.Rating)
	}
	if p.Runtime.AvgMinutes != (148+169+142+120+100)/5 {
		t.Fatalf("runtime = %+v", p.Runtime)
	}
}

func TestBuildProfileGems(t *testing.T) {
	gems := []Gem{
		{Source: "local", ID: "1", Title: "A", Rating: 8.7},
		{Source: "local", ID: "2", Title: "B", Rating: 7.9},
		{Source: "emby", ID: "3", Title: "C", Rating: 9.1},
	}
	p := BuildProfile(watchedSet(), nil, nil, gems, true, 2000)
	if len(p.GemsUnwatched) != 2 || p.GemsUnwatched[0].Title != "C" {
		t.Fatalf("gems = %+v", p.GemsUnwatched)
	}
	if !p.Sampled || p.SampleLimit != 2000 {
		t.Fatalf("sampled = %v/%d", p.Sampled, p.SampleLimit)
	}
}

func TestAggregateTraktEpisodes(t *testing.T) {
	in := []trakt.HistoryItem{
		{Type: "episode", ShowTMDB: 95396, Title: "Severance", Season: 1, Episode: 1},
		{Type: "episode", ShowTMDB: 95396, Title: "Severance", Season: 1, Episode: 2},
		{Type: "movie", MovieTMDB: 27205, Title: "Inception"},
	}
	out := AggregateTraktHistory(in)
	if len(out) != 2 || out[0].TMDBID != 95396 || out[0].Kind != "series" {
		t.Fatalf("aggregated = %+v", out)
	}
}
