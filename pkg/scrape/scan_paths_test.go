package scrape

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func touchWatchFile(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestScanPathsGroupsNewFiles(t *testing.T) {
	root := t.TempDir()
	movie := filepath.Join(root, "Inception.2010.mkv")
	ep := filepath.Join(root, "Show", "Season 1", "Show.S01E02.mkv")
	extras := filepath.Join(root, "Show", "Extras", "clip.mkv")
	for _, p := range []string{movie, ep, extras} {
		touchWatchFile(t, p)
	}
	res, err := ScanPaths(root, "auto", []string{movie, ep, extras, filepath.Join(root, "note.txt")})
	if err != nil {
		t.Fatal(err)
	}
	// Extras directory and non-video files are ignored.
	if len(res.Movies) != 1 || res.Movies[0].Title != "Inception" || len(res.Movies[0].Paths) != 1 {
		t.Fatalf("movies = %+v", res.Movies)
	}
	if len(res.Series) != 1 || res.Series[0].Title != "Show" {
		t.Fatalf("series = %+v", res.Series)
	}
	if len(res.Episodes) != 1 || res.Episodes[0].Episode != 2 || res.Episodes[0].SeriesKey != "s:show" {
		t.Fatalf("episodes = %+v", res.Episodes)
	}
}

func TestEngineIncrementalPreservesExistingAndMergesVersions(t *testing.T) {
	root := t.TempDir()
	oldMovie := filepath.Join(root, "Old.Movie.2001.mkv")
	newMovie := filepath.Join(root, "New.Movie.2020.mkv")
	touchWatchFile(t, oldMovie)
	st, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	eng := &Engine{Store: st}
	if _, err := eng.Run(context.Background(), RunOptions{Root: root, Kind: "auto"}); err != nil {
		t.Fatal(err)
	}
	// Adding a new file must upsert it without deleting existing rows.
	touchWatchFile(t, newMovie)
	if _, err := eng.Run(context.Background(), RunOptions{Root: root, Kind: "auto", Incremental: true, Paths: []string{newMovie}}); err != nil {
		t.Fatal(err)
	}
	lib, err := st.LibraryByRoot(root)
	if err != nil || lib == nil {
		t.Fatalf("library = %+v err=%v", lib, err)
	}
	items, _, err := st.ListItems(Query{Kind: KindMovie, LibraryID: lib.ID, Limit: 100})
	if err != nil || len(items) != 2 {
		t.Fatalf("movies after incremental = %+v err=%v", items, err)
	}
	// A second version of an existing movie merges paths rather than replacing them.
	alt := filepath.Join(root, "Old.Movie.2001.1080p.mkv")
	touchWatchFile(t, alt)
	if _, err := eng.Run(context.Background(), RunOptions{Root: root, Kind: "auto", Incremental: true, Paths: []string{alt}}); err != nil {
		t.Fatal(err)
	}
	items, _, _ = st.ListItems(Query{Kind: KindMovie, LibraryID: lib.ID, Limit: 100})
	for _, it := range items {
		if it.Title == "Old Movie" {
			if len(it.Paths) != 2 {
				t.Fatalf("old movie paths = %v, want 2 versions", it.Paths)
			}
			return
		}
	}
	t.Fatalf("old movie missing after incremental version add: %+v", items)
}
