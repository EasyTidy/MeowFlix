package scrape

import (
	"context"
	"path/filepath"
	"testing"
)

type fakeMatcher struct {
	movieHits []SearchResult
	tvHits    []SearchResult
	episodes  map[int][]EpisodeInfo
}

func (f *fakeMatcher) SearchMovie(context.Context, string, int) ([]SearchResult, error) {
	return f.movieHits, nil
}
func (f *fakeMatcher) SearchTV(context.Context, string, int) ([]SearchResult, error) {
	return f.tvHits, nil
}
func (f *fakeMatcher) Movie(_ context.Context, id int64) (*MovieDetail, error) {
	return &MovieDetail{ID: id, Title: "Inception", Overview: "A dream heist.", PosterPath: "/inc.jpg", Backdrop: "/inc-b.jpg", Runtime: 148, Rating: 8.4, Genres: []Genre{{Name: "科幻"}, {Name: "动作"}}}, nil
}
func (f *fakeMatcher) TV(_ context.Context, id int64) (*TVDetail, error) {
	return &TVDetail{ID: id, Name: "九门", Overview: "九门故事", PosterPath: "/jm.jpg", Backdrop: "/jm-b.jpg", Rating: 9, Genres: []Genre{{Name: "剧情"}}}, nil
}
func (f *fakeMatcher) Season(_ context.Context, _ int64, season int) ([]EpisodeInfo, error) {
	return f.episodes[season], nil
}

func TestEngineScanMatchStore(t *testing.T) {
	root := t.TempDir()
	touch(t, filepath.Join(root, "Movies", "Inception (2010)", "Inception.2010.1080p.mkv"))
	touch(t, filepath.Join(root, "TV", "九门", "Season 1", "九门.S01E01.mkv"))
	touch(t, filepath.Join(root, "TV", "九门", "Season 1", "九门.S01E02.mkv"))

	st, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	m := &fakeMatcher{
		movieHits: []SearchResult{{ID: 27205, Title: "Inception", ReleaseDate: "2010-07-15", VoteAverage: 8.4}},
		tvHits:    []SearchResult{{ID: 999, Name: "九门", FirstAirDate: "2026-07-29"}},
		episodes: map[int][]EpisodeInfo{1: {
			{Number: 1, Name: "第一集", Overview: "第一集简介", Still: "/e1.jpg"},
			{Number: 2, Name: "第二集", Overview: "第二集简介", Still: "/e2.jpg"},
		}},
	}
	e := &Engine{Store: st}
	res, err := e.Run(context.Background(), RunOptions{Root: root, Matcher: m})
	if err != nil {
		t.Fatal(err)
	}
	if res.Run.Status != "done" || res.Run.Total != 4 || res.Run.Matched != 4 {
		t.Fatalf("run = %+v", res.Run)
	}

	movies, _, _ := st.ListItems(Query{Kind: KindMovie})
	if len(movies) != 1 || movies[0].TMDBID != 27205 || movies[0].State != MatchAuto || movies[0].Runtime != 148 {
		t.Fatalf("movie = %+v", movies)
	}
	episodes, _, _ := st.ListItems(Query{Kind: KindEpisode, Sort: SortSeasonEp})
	if len(episodes) != 2 {
		t.Fatalf("episodes = %+v", episodes)
	}
	if len(movies[0].Genres) != 2 || episodes[0].Title != "第一集" || episodes[0].Poster != "/e1.jpg" || episodes[0].State != MatchAuto {
		t.Fatalf("episode 1 = %+v (movie genres %v)", episodes[0], movies[0].Genres)
	}
}

func TestEngineWithoutMatcherStillIndexes(t *testing.T) {
	root := t.TempDir()
	touch(t, filepath.Join(root, "Inception.2010.1080p.mkv"))
	st, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	res, err := (&Engine{Store: st}).Run(context.Background(), RunOptions{Root: root})
	if err != nil {
		t.Fatal(err)
	}
	if res.Run.Total != 1 || res.Run.Matched != 0 {
		t.Fatalf("run = %+v", res.Run)
	}
	movies, _, _ := st.ListItems(Query{Kind: KindMovie})
	if len(movies) != 1 || movies[0].State != MatchUnmatched {
		t.Fatalf("movies = %+v", movies)
	}
}

func TestScoreMatch(t *testing.T) {
	exact := SearchResult{Title: "Inception", ReleaseDate: "2010-07-15"}
	if s := scoreMatch("Inception", 2010, exact, false); s < 0.99 {
		t.Fatalf("exact match score = %v", s)
	}
	remake := SearchResult{Title: "Inception", ReleaseDate: "2020-01-01"}
	if s := scoreMatch("Inception", 2010, remake, false); s >= MatchThreshold {
		t.Fatalf("wrong year should not match: %v", s)
	}
	other := SearchResult{Title: "Tenet", ReleaseDate: "2010-01-01"}
	if s := scoreMatch("Inception", 2010, other, false); s >= MatchThreshold {
		t.Fatalf("different title should not match: %v", s)
	}
	// Series: a season-pack year must not veto an exact title.
	series := SearchResult{Name: "The Rings of Power", FirstAirDate: "2022-09-01"}
	if s := scoreMatch("The Rings of Power", 2024, series, true); s < MatchThreshold {
		t.Fatalf("lenient year should keep exact title: %v", s)
	}
}

func TestTitleVariants(t *testing.T) {
	vs := TitleVariants("知否知否应是绿肥红瘦 The Story of Ming Lan V2 SUBBED")
	has := func(want string) bool {
		for _, v := range vs {
			if v == want {
				return true
			}
		}
		return false
	}
	if !has("知否知否应是绿肥红瘦") || !has("The Story of Ming Lan") {
		t.Fatalf("variants = %q", vs)
	}
}
