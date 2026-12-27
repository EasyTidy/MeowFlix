package scrape

import (
	"context"
	"errors"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func writeArtworkPNG(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	encErr := png.Encode(f, image.NewRGBA(image.Rect(0, 0, 2, 2)))
	if err := errors.Join(encErr, f.Close()); err != nil {
		t.Fatal(err)
	}
}

func TestFirstScanDiscoversSidecarsAndRescanKeepsSelectedArtwork(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "Example (2020)")
	touch(t, filepath.Join(dir, "Example.mkv"))
	poster := filepath.Join(dir, "art", "Cover.PNG")
	backdrop := filepath.Join(dir, "art", "Background.png")
	writeArtworkPNG(t, poster)
	writeArtworkPNG(t, backdrop)
	writeArtworkPNG(t, filepath.Join(dir, "Example-poster.png"))
	nfo := filepath.Join(dir, "movie.nfo")
	writeNFO(t, nfo, `<movie><title>Example</title><tmdbid>42</tmdbid><thumb aspect="poster">art/Cover.PNG</thumb><fanart><thumb>art/Background.png</thumb></fanart></movie>`)
	st := newTestStore(t)
	engine := &Engine{Store: st}
	scan := func() Item {
		t.Helper()
		res, err := engine.Run(context.Background(), RunOptions{Root: root, Kind: "movies"})
		if err != nil {
			t.Fatal(err)
		}
		items, _, err := st.ListItems(Query{LibraryID: res.Library.ID})
		if err != nil || len(items) != 1 {
			t.Fatalf("items = %+v, %v", items, err)
		}
		return items[0]
	}
	first := scan()
	if first.State != MatchNFO || first.Poster != "" || first.LocalPoster != poster || first.LocalBackdrop != backdrop {
		t.Fatalf("first scan = %+v", first)
	}
	if err := st.SetItemImages(first.ID, "/chosen.jpg", ""); err != nil {
		t.Fatal(err)
	}
	writeNFO(t, nfo, `<movie><title>Example Updated</title><tmdbid>42</tmdbid></movie>`)
	second := scan()
	if second.ID != first.ID || second.Title != "Example Updated" || second.Poster != "/chosen.jpg" || second.ManualImages&1 == 0 || second.LocalPoster != filepath.Join(dir, "Example-poster.png") {
		t.Fatalf("rescan = %+v", second)
	}
	if err := st.UpdateMatch(first.ID, MatchUpdate{Title: "Refreshed", TMDBID: 42, Poster: "/default.jpg"}); err != nil {
		t.Fatal(err)
	}
	refreshed, err := st.GetItem(first.ID)
	if err != nil || refreshed.Title != "Refreshed" || refreshed.Poster != "/chosen.jpg" {
		t.Fatalf("metadata refresh = %+v, %v", refreshed, err)
	}
	writeNFO(t, nfo, `<movie><title>Example Rebound</title><tmdbid>43</tmdbid></movie>`)
	if got := scan(); got.ID != first.ID || got.TMDBID != 43 || got.Poster != "" || got.ManualImages != 0 {
		t.Fatalf("rebind kept old provider artwork: %+v", got)
	}
}

func TestArtworkDoesNotReadOutsideMediaDirectory(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "Movie")
	outside := filepath.Join(base, "outside.png")
	writeArtworkPNG(t, outside)
	touch(t, filepath.Join(dir, "Example.mkv"))
	root, err := os.OpenRoot(base)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	it := Item{Kind: KindMovie, Paths: []string{filepath.Join(dir, "Example.mkv")}}
	if f, _, _, err := OpenLocalArtwork(root, &it, outside); err == nil {
		f.Close()
		t.Fatal("opened artwork outside the media directory")
	}
	nfoPath := filepath.Join(dir, "movie.nfo")
	writeNFO(t, nfoPath, `<movie><title>Example</title><thumb>../outside.png</thumb></movie>`)
	if err := os.WriteFile(filepath.Join(dir, "poster.png"), []byte("not PNG"), 0o644); err != nil {
		t.Fatal(err)
	}
	info, _ := ReadNFO(nfoPath)
	discoverLocalArtwork(root, &it, info, newArtworkDirCache())
	if it.LocalPoster != "" {
		t.Fatalf("invalid artwork indexed: %q", it.LocalPoster)
	}
	link := filepath.Join(dir, "link.png")
	if err := os.Symlink(outside, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if f, _, _, err := OpenLocalArtwork(root, &it, link); err == nil {
		f.Close()
		t.Fatal("opened artwork through a symlink outside the media directory")
	}
}

type artworkMatcher struct {
	fakeMatcher
	seasons []int64
	movies  []int64
}

func (m *artworkMatcher) Movie(ctx context.Context, id int64) (*MovieDetail, error) {
	m.movies = append(m.movies, id)
	return m.fakeMatcher.Movie(ctx, id)
}

func (m *artworkMatcher) Season(_ context.Context, id int64, season int) ([]EpisodeInfo, error) {
	m.seasons = append(m.seasons, id)
	return m.episodes[season], nil
}

func TestArtworkOnlyFillsMissingNFOImagesWithoutChangingMetadata(t *testing.T) {
	dir := t.TempDir()
	st := newTestStore(t)
	lib, err := st.AddLibrary(dir, "auto")
	if err != nil {
		t.Fatal(err)
	}
	show := filepath.Join(dir, "Show")
	still := filepath.Join(show, "Show.S01E03-thumb.png")
	writeArtworkPNG(t, still)
	movieDir := filepath.Join(dir, "Movie")
	cover := filepath.Join(movieDir, "poster.png")
	writeArtworkPNG(t, cover)
	items := []*Item{
		{Key: "s:show", Kind: KindSeries, Title: "Local show", TMDBID: 123, State: MatchNFO, Poster: "/kept.jpg", Backdrop: "/kept-back.jpg", Logo: "/kept-logo.png", Paths: []string{show}},
		{Key: "e:1", Kind: KindEpisode, Title: "Local episode 1", Overview: "Local plot", State: MatchNFO, SeriesKey: "s:show", Season: 1, Episode: 1, Paths: []string{filepath.Join(show, "Show.S01E01.mkv")}},
		{Key: "e:2", Kind: KindEpisode, Title: "Local episode 2", State: MatchNFO, SeriesKey: "s:show", Season: 1, Episode: 2, Paths: []string{filepath.Join(show, "Show.S01E02.mkv")}},
		{Key: "e:3", Kind: KindEpisode, Title: "Local episode 3", State: MatchNFO, SeriesKey: "s:show", Season: 1, Episode: 3, Paths: []string{filepath.Join(show, "Show.S01E03.mkv")}},
		{Key: "m:movie", Kind: KindMovie, Title: "Local movie", State: MatchNFO, TMDBID: 42, Paths: []string{filepath.Join(movieDir, "Movie.mkv")}},
		{Key: "m:adult", Kind: KindMovie, Title: "Adult", Adult: true, TMDBID: 99},
	}
	if err := st.UpsertItems(lib.ID, items); err != nil {
		t.Fatal(err)
	}
	m := &artworkMatcher{fakeMatcher: fakeMatcher{episodes: map[int][]EpisodeInfo{1: {
		{Number: 1, Name: "Ignore me", Still: "/e1.jpg"}, {Number: 2, Still: "/e2.jpg"}, {Number: 3, Still: "/e3.jpg"},
	}}}}
	p, err := FillMissingArtwork(context.Background(), st, m, true, true, nil)
	if err != nil || p.Total != 5 || p.Done != 5 || p.Updated != 4 || p.Unavailable != 1 || p.Failed != 0 {
		t.Fatalf("progress = %+v, %v", p, err)
	}
	if len(m.movies) != 1 || m.movies[0] != 42 || len(m.seasons) != 1 || m.seasons[0] != 123 {
		t.Fatalf("movie calls = %v, season calls = %v", m.movies, m.seasons)
	}
	indexed, err := st.ItemsByLibrary(lib.ID)
	if err != nil {
		t.Fatal(err)
	}
	if e := indexed["e:1"]; e.Poster != "/e1.jpg" || e.SeriesTMDBID != 123 || e.Title != "Local episode 1" || e.Overview != "Local plot" || e.State != MatchNFO {
		t.Fatalf("episode = %+v", e)
	}
	if indexed["e:2"].Poster != "/e2.jpg" || indexed["e:3"].LocalPoster != still || indexed["e:3"].Poster != "" {
		t.Fatalf("episodes = %+v, %+v", indexed["e:2"], indexed["e:3"])
	}
	if it := indexed["m:movie"]; it.LocalPoster != cover || it.Poster != "" || it.Backdrop != "/inc-b.jpg" || it.Title != "Local movie" {
		t.Fatalf("movie = %+v", it)
	}
}

func TestArtworkWriteRejectsStaleParentMatch(t *testing.T) {
	st := newTestStore(t)
	id := mustInsert(t, st, Item{Key: "s:show", Kind: KindSeries, TMDBID: 123, Poster: "/show.jpg"})
	mustInsert(t, st, Item{Key: "e:1", Kind: KindEpisode, SeriesKey: "s:show", Season: 1, Episode: 1})
	candidates, err := st.artworkCandidates(0, false)
	if err != nil || len(candidates) != 2 || candidates[0].Kind != KindEpisode {
		t.Fatalf("candidates = %+v, %v", candidates, err)
	}
	if err := st.UpdateMatch(id, MatchUpdate{TMDBID: 456}); err != nil {
		t.Fatal(err)
	}
	if changed, err := st.fillProviderArtwork(candidates[0], "/stale.jpg", "", ""); err != nil || changed {
		t.Fatalf("stale write = %v, %v", changed, err)
	}
}

func TestSeriesRebindClearsOnlyProviderEpisodeArtwork(t *testing.T) {
	st := newTestStore(t)
	id := mustInsert(t, st, Item{Key: "s:show", Kind: KindSeries, TMDBID: 123})
	epID := mustInsert(t, st, Item{Key: "e:1", Kind: KindEpisode, SeriesKey: "s:show", SeriesTMDBID: 123,
		Season: 1, Episode: 1, Poster: "/old.jpg", LocalPoster: "episode-thumb.png"})
	check := func(parent int64, poster string) {
		t.Helper()
		ep, err := st.GetItem(epID)
		if err != nil || ep.SeriesTMDBID != parent || ep.Poster != poster || ep.LocalPoster != "episode-thumb.png" {
			t.Fatalf("episode = %+v, %v", ep, err)
		}
	}
	if err := st.UpdateMatch(id, MatchUpdate{TMDBID: 123}); err != nil {
		t.Fatal(err)
	}
	check(123, "/old.jpg")
	if err := st.UpdateMatch(id, MatchUpdate{TMDBID: 456}); err != nil {
		t.Fatal(err)
	}
	check(456, "")
}
