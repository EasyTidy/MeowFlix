package scrape

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
)

type nfoTestMatcher struct {
	fakeMatcher
	searchCalls atomic.Int32
	movieErr    error
	tvErr       error
	onSearch    func()
}

func (c *nfoTestMatcher) SearchMovie(ctx context.Context, q string, year int) ([]SearchResult, error) {
	c.searchCalls.Add(1)
	if c.onSearch != nil {
		c.onSearch()
	}
	if c.movieErr != nil {
		return nil, c.movieErr
	}
	return c.fakeMatcher.SearchMovie(ctx, q, year)
}

func (c *nfoTestMatcher) SearchTV(ctx context.Context, q string, year int) ([]SearchResult, error) {
	c.searchCalls.Add(1)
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
	m := &nfoTestMatcher{
		fakeMatcher: fakeMatcher{
			movieHits: []SearchResult{{ID: 27205, Title: "Inception", ReleaseDate: "2010-07-15"}},
			tvHits:    []SearchResult{{ID: 999, Name: "九门", FirstAirDate: "2026-07-29"}},
		},
	}
	res, err := (&Engine{Store: st}).Run(context.Background(), RunOptions{Root: root, Matcher: m})
	if err != nil {
		t.Fatal(err)
	}
	if got := m.searchCalls.Load(); got != 0 {
		t.Fatalf("TMDB search called %d times, want 0 when NFO is reused", got)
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
	m := &nfoTestMatcher{fakeMatcher: fakeMatcher{
		movieHits: []SearchResult{{ID: 27205, Title: "Inception", ReleaseDate: "2010-07-15"}},
	}}
	if _, err := (&Engine{Store: st}).Run(context.Background(), RunOptions{Root: root, Matcher: m, NoNFOReuse: true}); err != nil {
		t.Fatal(err)
	}
	if m.searchCalls.Load() == 0 {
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
	var mu sync.Mutex
	sawLocalDuringMatch := false
	m := &nfoTestMatcher{
		fakeMatcher: fakeMatcher{movieHits: []SearchResult{{ID: 27205, Title: "Inception", ReleaseDate: "2010-07-15"}}},
		onSearch: func() {
			items, _, _ := st.ListItems(Query{Kind: KindMovie})
			if len(items) == 1 && items[0].Title == "Inception" && items[0].State == MatchUnmatched {
				mu.Lock()
				sawLocalDuringMatch = true
				mu.Unlock()
			}
		},
	}
	_, err = (&Engine{Store: st}).Run(context.Background(), RunOptions{
		Root: root, Matcher: m,
		Progress: func(p Progress) {
			mu.Lock()
			defer mu.Unlock()
			if len(phases) == 0 || phases[len(phases)-1] != p.Phase {
				phases = append(phases, p.Phase)
			}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	saw := sawLocalDuringMatch
	mu.Unlock()
	if !saw {
		t.Fatal("local item was not stored before TMDB matching started")
	}
	wantOrder := []string{"scan", "nfo", "match"}
	if len(phases) < len(wantOrder) {
		t.Fatalf("phases = %v", phases)
	}
	for i, w := range wantOrder {
		if phases[i] != w {
			t.Fatalf("phases = %v, want order %v", phases, wantOrder)
		}
	}
}

func TestEngineReportsNFOProgress(t *testing.T) {
	root := t.TempDir()
	names := []string{"Alpha", "Beta", "Gamma"}
	for _, name := range names {
		movie := filepath.Join(root, name+" (2010)", name+".2010.mkv")
		touch(t, movie)
		writeNFO(t, filepath.Join(root, name+" (2010)", name+".2010.nfo"),
			`<movie><title>`+name+`</title><year>2010</year></movie>`)
	}
	st, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	var mu sync.Mutex
	nfoTotal := 0
	var nfoDone []int
	sawMatch := false
	_, err = (&Engine{Store: st}).Run(context.Background(), RunOptions{
		Root:    root,
		Matcher: &nfoTestMatcher{},
		Progress: func(p Progress) {
			mu.Lock()
			defer mu.Unlock()
			switch p.Phase {
			case "nfo":
				nfoTotal = p.Total
				nfoDone = append(nfoDone, p.Done)
			case "match":
				sawMatch = true
			}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if nfoTotal != len(names) {
		t.Fatalf("nfo total = %d, want %d", nfoTotal, len(names))
	}
	if len(nfoDone) != len(names) {
		t.Fatalf("nfo progress calls = %v, want %d calls", nfoDone, len(names))
	}
	for i, done := range nfoDone {
		if done != i+1 {
			t.Fatalf("nfo progress = %v, want 1..%d", nfoDone, len(names))
		}
	}
	if !sawMatch {
		t.Fatal("match phase did not start after NFO reuse")
	}
}

func TestEngineStopsMatchingAfterConsecutiveNetworkErrors(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"A (2001)", "B (2002)", "C (2003)", "D (2004)", "E (2005)", "F (2006)", "G (2007)", "H (2008)"} {
		touch(t, filepath.Join(root, name, name+".mkv"))
	}
	st, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	m := &nfoTestMatcher{movieErr: errors.New("dial tcp: i/o timeout")}
	res, err := (&Engine{Store: st}).Run(context.Background(), RunOptions{Root: root, Matcher: m})
	if err != nil {
		t.Fatal(err)
	}
	calls := int(m.searchCalls.Load())
	// After the first error a worker may take one more item before the second
	// consecutive failure flips the abort flag; that single hand-off is fine.
	if calls == 0 || calls > matchWorkers+1 {
		t.Fatalf("search calls = %d, want at most %d (abort after consecutive failures)", calls, matchWorkers+1)
	}
	if res.Warning == "" || res.Run.Status != "done" {
		t.Fatalf("run = %+v warning = %q", res.Run, res.Warning)
	}
	movies, _, _ := st.ListItems(Query{Kind: KindMovie})
	if len(movies) != 8 {
		t.Fatalf("local index should keep all 8 movies, got %d", len(movies))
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

func TestApplyNFOPrefersCleanSidecarOverRawMovieNFO(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "寻秦记[60帧率版本][杜比视界版本][高码版][国粤多音轨+中文字幕].2025.2160p.HQ.WEB-DL.H265.DV.60fps.DTS5.1")
	video := filepath.Join(dir, "Back.to.the.Past.2025.2160p.HQ.WEB-DL.H265.DV.60fps.DTS5.1.2Audio-DreamHD.mkv")
	touch(t, video)
	writeNFO(t, filepath.Join(dir, "movie.nfo"),
		`<movie><title>寻秦记[60帧率版本][杜比视界版本][高码版][国粤多音轨+中文字幕].2025.2160p.HQ.WEB-DL.H265.DV.60fps.DTS5.1</title><year>2025</year><plot>wrong plot</plot></movie>`)
	writeNFO(t, filepath.Join(dir, "Back.to.the.Past.2025.2160p.HQ.WEB-DL.H265.DV.60fps.DTS5.1.2Audio-DreamHD.nfo"),
		`<movie><title>寻秦记</title><year>2025</year><plot>项少龙穿越</plot><uniqueid type="tmdb">78875</uniqueid></movie>`)

	st, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if _, err := (&Engine{Store: st}).Run(context.Background(), RunOptions{Root: root, Kind: "movies"}); err != nil {
		t.Fatal(err)
	}
	movies, _, err := st.ListItems(Query{Kind: KindMovie})
	if err != nil || len(movies) != 1 {
		t.Fatalf("movies = %d, err = %v", len(movies), err)
	}
	m := movies[0]
	if m.Title != "寻秦记" || m.Overview != "项少龙穿越" || m.TMDBID != 78875 || m.State != MatchNFO {
		t.Fatalf("movie = %+v", m)
	}
}

func TestApplyNFOStillPrefersCleanMovieNFO(t *testing.T) {
	dir := t.TempDir()
	video := filepath.Join(dir, "Film.mkv")
	touch(t, video)
	writeNFO(t, filepath.Join(dir, "movie.nfo"), `<movie><title>主 NFO</title><year>2016</year></movie>`)
	writeNFO(t, filepath.Join(dir, "Film.nfo"), `<movie><title>副 NFO</title><year>2016</year></movie>`)
	it := &Item{Kind: KindMovie, Paths: []string{video}}
	if !applyNFO(it) {
		t.Fatal("applyNFO returned false")
	}
	if it.Title != "主 NFO" {
		t.Fatalf("title = %q, want 主 NFO (movie.nfo keeps priority when clean)", it.Title)
	}
}
