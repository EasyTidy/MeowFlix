package scrape

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

type countingMatcher struct {
	fakeMatcher
	searchCalls int
	movieErr    error
	tvErr       error
	onSearch    func()
}

func (c *countingMatcher) SearchMovie(ctx context.Context, q string, year int) ([]SearchResult, error) {
	c.searchCalls++
	if c.onSearch != nil {
		c.onSearch()
	}
	if c.movieErr != nil {
		return nil, c.movieErr
	}
	return c.fakeMatcher.SearchMovie(ctx, q, year)
}

func (c *countingMatcher) SearchTV(ctx context.Context, q string, year int) ([]SearchResult, error) {
	c.searchCalls++
	if c.onSearch != nil {
		c.onSearch()
	}
	if c.tvErr != nil {
		return nil, c.tvErr
	}
	return c.fakeMatcher.SearchTV(ctx, q, year)
}

func writeNFO(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

const movieNFOXML = `<?xml version="1.0" encoding="UTF-8"?>
<movie>
  <title>盗梦空间</title>
  <year>2010</year>
  <plot>梦境窃贼的故事</plot>
  <rating>8.8</rating>
  <runtime>148</runtime>
  <genre>科幻</genre>
  <genre>动作</genre>
  <uniqueid type="tmdb" default="true">27205</uniqueid>
</movie>`

func TestEngineReusesLocalNFOByDefault(t *testing.T) {
	root := t.TempDir()
	movie := filepath.Join(root, "Movies", "Inception (2010)", "Inception.2010.mkv")
	touch(t, movie)
	writeNFO(t, filepath.Join(root, "Movies", "Inception (2010)", "Inception.2010.nfo"), movieNFOXML)

	touch(t, filepath.Join(root, "TV", "九门", "Season 1", "九门.S01E01.mkv"))
	writeNFO(t, filepath.Join(root, "TV", "九门", "tvshow.nfo"),
		`<tvshow><title>九门</title><year>2026</year><plot>九门故事</plot><genre>剧情</genre></tvshow>`)

	st, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	m := &countingMatcher{
		fakeMatcher: fakeMatcher{
			movieHits: []SearchResult{{ID: 27205, Title: "Inception", ReleaseDate: "2010-07-15"}},
			tvHits:    []SearchResult{{ID: 999, Name: "九门", FirstAirDate: "2026-07-29"}},
		},
	}
	res, err := (&Engine{Store: st}).Run(context.Background(), RunOptions{Root: root, Matcher: m})
	if err != nil {
		t.Fatal(err)
	}
	if m.searchCalls != 0 {
		t.Fatalf("TMDB search called %d times, want 0 when NFO is reused", m.searchCalls)
	}
	if res.Run.Matched != 3 || res.Run.Total != 3 {
		t.Fatalf("run = %+v", res.Run)
	}
	movies, _, _ := st.ListItems(Query{Kind: KindMovie})
	if len(movies) != 1 || movies[0].State != MatchNFO || movies[0].Title != "盗梦空间" ||
		movies[0].Overview != "梦境窃贼的故事" || movies[0].TMDBID != 27205 || movies[0].Runtime != 148 {
		t.Fatalf("movie = %+v", movies)
	}
	if len(movies[0].Genres) != 2 {
		t.Fatalf("movie genres = %v", movies[0].Genres)
	}
	series, _, _ := st.ListItems(Query{Kind: KindSeries})
	if len(series) != 1 || series[0].State != MatchNFO || series[0].Year != 2026 {
		t.Fatalf("series = %+v", series)
	}
	eps, _, _ := st.ListItems(Query{Kind: KindEpisode})
	if len(eps) != 1 || eps[0].State != MatchNFO {
		t.Fatalf("episode should inherit nfo state: %+v", eps)
	}
}

func TestEngineNFOReuseCanBeDisabled(t *testing.T) {
	root := t.TempDir()
	movie := filepath.Join(root, "Inception (2010)", "Inception.2010.mkv")
	touch(t, movie)
	writeNFO(t, filepath.Join(root, "Inception (2010)", "Inception.2010.nfo"), movieNFOXML)

	st, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	m := &countingMatcher{fakeMatcher: fakeMatcher{
		movieHits: []SearchResult{{ID: 27205, Title: "Inception", ReleaseDate: "2010-07-15"}},
	}}
	if _, err := (&Engine{Store: st}).Run(context.Background(), RunOptions{Root: root, Matcher: m, NoNFOReuse: true}); err != nil {
		t.Fatal(err)
	}
	if m.searchCalls == 0 {
		t.Fatal("expected TMDB lookup when NFO reuse is disabled")
	}
	movies, _, _ := st.ListItems(Query{Kind: KindMovie})
	if len(movies) != 1 || movies[0].State != MatchAuto {
		t.Fatalf("movie = %+v", movies)
	}
}

func TestEngineIndexesLocallyBeforeMatching(t *testing.T) {
	root := t.TempDir()
	touch(t, filepath.Join(root, "Inception (2010)", "Inception.2010.mkv"))
	st, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	var phases []string
	sawLocalDuringMatch := false
	m := &countingMatcher{
		fakeMatcher: fakeMatcher{movieHits: []SearchResult{{ID: 27205, Title: "Inception", ReleaseDate: "2010-07-15"}}},
		onSearch: func() {
			items, _, _ := st.ListItems(Query{Kind: KindMovie})
			if len(items) == 1 && items[0].Title == "Inception" && items[0].State == MatchUnmatched {
				sawLocalDuringMatch = true
			}
		},
	}
	_, err = (&Engine{Store: st}).Run(context.Background(), RunOptions{
		Root: root, Matcher: m,
		Progress: func(p Progress) {
			if len(phases) == 0 || phases[len(phases)-1] != p.Phase {
				phases = append(phases, p.Phase)
			}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !sawLocalDuringMatch {
		t.Fatal("local item was not stored before TMDB matching started")
	}
	wantOrder := []string{"scan", "index", "match"}
	if len(phases) < len(wantOrder) {
		t.Fatalf("phases = %v", phases)
	}
	for i, w := range wantOrder {
		if phases[i] != w {
			t.Fatalf("phases = %v, want order %v", phases, wantOrder)
		}
	}
}

func TestEngineStopsMatchingAfterConsecutiveNetworkErrors(t *testing.T) {
	root := t.TempDir()
	touch(t, filepath.Join(root, "A (2001)", "A.2001.mkv"))
	touch(t, filepath.Join(root, "B (2002)", "B.2002.mkv"))
	touch(t, filepath.Join(root, "C (2003)", "C.2003.mkv"))
	st, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	m := &countingMatcher{movieErr: errors.New("dial tcp: i/o timeout")}
	res, err := (&Engine{Store: st}).Run(context.Background(), RunOptions{Root: root, Matcher: m})
	if err != nil {
		t.Fatal(err)
	}
	if m.searchCalls != 2 {
		t.Fatalf("search calls = %d, want 2 (abort after two consecutive failures)", m.searchCalls)
	}
	if res.Warning == "" || res.Run.Status != "done" {
		t.Fatalf("run = %+v warning = %q", res.Run, res.Warning)
	}
	movies, _, _ := st.ListItems(Query{Kind: KindMovie})
	if len(movies) != 3 {
		t.Fatalf("local index should keep all 3 movies, got %d", len(movies))
	}
}

func TestReadNFOUTF16(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "movie.nfo")
	// UTF-16 LE with BOM: "<movie><title>测试</title></movie>"
	text := "<movie><title>测试</title><year>2020</year></movie>"
	var raw []byte
	raw = append(raw, 0xFF, 0xFE)
	for _, r := range text {
		raw = append(raw, byte(r), byte(r>>8))
	}
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	info, ok := ReadNFO(path)
	if !ok || info.Title != "测试" || info.Year != 2020 {
		t.Fatalf("info = %+v ok=%v", info, ok)
	}
}
