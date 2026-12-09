package scrape

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func touch(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestScanGroupsMoviesSeriesEpisodes(t *testing.T) {
	root := t.TempDir()
	touch(t, filepath.Join(root, "Movies", "Inception (2010)", "Inception.2010.1080p.mkv"))
	touch(t, filepath.Join(root, "Movies", "Inception (2010)", "Inception.2010.2160p.mkv"))
	touch(t, filepath.Join(root, "TV", "九门", "Season 1", "九门.S01E01.mkv"))
	touch(t, filepath.Join(root, "TV", "九门", "Season 1", "九门.S01E02.mkv"))
	touch(t, filepath.Join(root, "TV", "遮天", "第2季", "第01集.mkv"))
	touch(t, filepath.Join(root, "TV", "sample.mkv")) // junk: ignored
	touch(t, filepath.Join(root, "@eaDir", "thumb.mkv"))

	res, err := Scan(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Movies) != 1 {
		t.Fatalf("movies = %d, want 1 (%+v)", len(res.Movies), res.Movies)
	}
	m := res.Movies[0]
	if m.Title != "Inception" || m.Year != 2010 || len(m.Paths) != 2 {
		t.Fatalf("movie = %+v", m)
	}
	if filepath.Base(m.Paths[0]) != "Inception.2010.2160p.mkv" {
		t.Fatalf("main version should be 2160p, got %s", m.Paths[0])
	}
	if len(res.Series) != 2 {
		t.Fatalf("series = %d, want 2 (%+v)", len(res.Series), res.Series)
	}
	if len(res.Episodes) != 3 {
		t.Fatalf("episodes = %d, want 3 (%+v)", len(res.Episodes), res.Episodes)
	}
	seasons := map[string]int{}
	for _, ep := range res.Episodes {
		seasons[ep.Title] = ep.Season
	}
	for _, ep := range res.Episodes {
		if ep.SeriesKey == "" || ep.Episode == 0 {
			t.Fatalf("bad episode %+v", ep)
		}
		if ep.Season == 1 && filepath.Base(ep.Paths[0]) == "第01集.mkv" {
			t.Fatalf("遮天 episode should be season 2, got %+v", ep)
		}
	}
}

func TestScanExcludesDirectoriesWithoutVideo(t *testing.T) {
	root := t.TempDir()
	touch(t, filepath.Join(root, "Movies", "Inception (2010)", "Inception.2010.1080p.mkv"))
	// Trees with no video anywhere must not contribute items, and their
	// directories are reported as excluded.
	touch(t, filepath.Join(root, "Photos", "2024", "IMG_0001.jpg"))
	touch(t, filepath.Join(root, "Music", "Album", "track.flac"))
	if err := os.MkdirAll(filepath.Join(root, "Backup", "empty"), 0o755); err != nil {
		t.Fatal(err)
	}

	var lastScan int
	res, err := ScanWithProgress(context.Background(), root, func(dirs int) { lastScan = dirs })
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Movies) != 1 || len(res.Series) != 0 || len(res.Episodes) != 0 {
		t.Fatalf("unexpected items: movies=%d series=%d episodes=%d", len(res.Movies), len(res.Series), len(res.Episodes))
	}
	// root, Movies, Movies/Inception (2010), Photos, Photos/2024, Music,
	// Music/Album, Backup, Backup/empty.
	if res.Dirs != 9 {
		t.Fatalf("dirs = %d, want 9", res.Dirs)
	}
	if res.EmptyDirs != 6 {
		t.Fatalf("empty dirs = %d, want 6", res.EmptyDirs)
	}
	if lastScan != res.Dirs {
		t.Fatalf("final progress = %d, want %d", lastScan, res.Dirs)
	}
}

func TestScanGroupsDiscStreams(t *testing.T) {
	root := t.TempDir()
	// Blu-ray: streams under BD_VIDEO/BDMV/STREAM belong to one movie.
	touch(t, filepath.Join(root, "Demon Slayer the Movie", "BD_VIDEO", "BDMV", "STREAM", "00001.m2ts"))
	touch(t, filepath.Join(root, "Demon Slayer the Movie", "BD_VIDEO", "BDMV", "STREAM", "00002.m2ts"))
	// DVD: VOBs under VIDEO_TS likewise.
	touch(t, filepath.Join(root, "DVD Movie", "VIDEO_TS", "VTS_01_1.VOB"))
	touch(t, filepath.Join(root, "DVD Movie", "VIDEO_TS", "VTS_01_2.VOB"))

	res, err := Scan(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Movies) != 2 {
		t.Fatalf("movies = %d, want 2 (%+v)", len(res.Movies), res.Movies)
	}
	byTitle := map[string]*Item{}
	for _, it := range res.Movies {
		byTitle[it.Title] = it
	}
	for _, want := range []string{"Demon Slayer the Movie", "DVD Movie"} {
		it := byTitle[want]
		if it == nil || len(it.Paths) != 2 {
			t.Fatalf("disc movie %q = %+v", want, it)
		}
	}
	for _, bad := range []string{"00001", "00002", "BDMV", "STREAM"} {
		if byTitle[bad] != nil {
			t.Fatalf("disc stream indexed as %q", bad)
		}
	}
}

// TestScanScatteredEpisodes: two shows dropped into one downloads folder stay
// separate, while episode titles inside a real show folder do not split it.
func TestScanScatteredEpisodes(t *testing.T) {
	root := t.TempDir()
	touch(t, filepath.Join(root, "Downloads", "Show.A.S01E01.mkv"))
	touch(t, filepath.Join(root, "Downloads", "Show.B.S01E01.mkv"))
	touch(t, filepath.Join(root, "TV", "Slow Horses", "Slow.Horses.S01E01.Strange.Games.mkv"))

	res, err := Scan(root)
	if err != nil {
		t.Fatal(err)
	}
	titles := map[string]bool{}
	for _, s := range res.Series {
		titles[s.Title] = true
	}
	for _, want := range []string{"Show A", "Show B", "Slow Horses"} {
		if !titles[want] {
			t.Errorf("series titles %v missing %q", titles, want)
		}
	}
	if len(res.Series) != 3 || len(res.Episodes) != 3 {
		t.Errorf("series=%d episodes=%d (%+v)", len(res.Series), len(res.Episodes), titles)
	}
}

// TestScanSingularSpecialFolder: "Special" (not "Specials") is a season-0
// folder of the show above it, not a show named "Special".
func TestScanSingularSpecialFolder(t *testing.T) {
	root := t.TempDir()
	touch(t, filepath.Join(root, "灵笼 (2019)", "Special", "灵笼.INCARNATION.2025.前瞻PV.S00E01.WEB-DL.H265.AAC.mp4"))
	touch(t, filepath.Join(root, "医者 (2017) {tmdb-71712}", "Season 5 - 2160p", "医者.S05E01.2160p.mkv"))

	res, err := Scan(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Series) != 2 {
		t.Fatalf("series = %d (%+v)", len(res.Series), res.Series)
	}
	byTitle := map[string]*Item{}
	for _, s := range res.Series {
		byTitle[s.Title] = s
	}
	if byTitle["Special"] != nil || byTitle["灵笼"] == nil {
		t.Errorf("Special folder became a series: %v", byTitle)
	}
	if s := byTitle["灵笼"]; s != nil {
		for _, ep := range res.Episodes {
			if ep.SeriesKey == s.Key && (ep.Season != 0 || ep.Episode != 1) {
				t.Errorf("special episode = %+v", ep)
			}
		}
	}
	if s := byTitle["医者"]; s == nil || s.TMDBHint != 71712 {
		t.Errorf("tmdb hint series = %+v (series %v)", s, byTitle)
	}
	if byTitle["Season 5 - 2160p"] != nil {
		t.Errorf("season folder became a series: %v", byTitle)
	}
}

func TestScanEpisodeFoldersAndBareNumbers(t *testing.T) {
	root := t.TempDir()
	touch(t, filepath.Join(root, "The.Planets.2019", "[行星.第一季.01].The.Planets.S1E01.mkv"))
	touch(t, filepath.Join(root, "Friends", "Friends.S09E23E24.mkv"))
	touch(t, filepath.Join(root, "全職高手", "S01", "E05.mkv"))

	res, err := Scan(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Movies) != 0 {
		t.Fatalf("episodes were classified as movies: %+v", res.Movies)
	}
	if len(res.Series) != 3 || len(res.Episodes) != 3 {
		t.Fatalf("series=%d episodes=%d (%+v)", len(res.Series), len(res.Episodes), res.Series)
	}
	titles := map[string]bool{}
	for _, s := range res.Series {
		titles[s.Title] = true
	}
	for _, want := range []string{"The Planets", "Friends", "全職高手"} {
		if !titles[want] {
			t.Errorf("series titles %v missing %q", titles, want)
		}
	}
	for _, ep := range res.Episodes {
		switch filepath.Base(ep.Paths[0]) {
		case "[行星.第一季.01].The.Planets.S1E01.mkv":
			if ep.Season != 1 || ep.Episode != 1 {
				t.Errorf("planets episode = %+v", ep)
			}
		case "Friends.S09E23E24.mkv":
			if ep.Season != 9 || ep.Episode != 23 {
				t.Errorf("friends episode = %+v", ep)
			}
		case "E05.mkv":
			if ep.Season != 1 || ep.Episode != 5 {
				t.Errorf("bare-number episode = %+v", ep)
			}
		}
	}
}
