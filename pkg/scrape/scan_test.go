package scrape

import (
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
