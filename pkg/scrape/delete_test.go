package scrape

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestDeleteItemRemovesSeriesEpisodesAndHidesKeys(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	lib, err := st.AddLibrary("/media/tv", "tv")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.ReplaceItems(lib.ID, []*Item{
		{Key: "s:show", Kind: KindSeries, Title: "Show", SeriesKey: "s:show", Paths: []string{"/media/tv/show"}},
		{Key: "e:s:show:1:1", Kind: KindEpisode, Title: "E1", SeriesKey: "s:show", Season: 1, Episode: 1, Paths: []string{"/media/tv/show/e1.mkv"}},
		{Key: "e:s:show:1:2", Kind: KindEpisode, Title: "E2", SeriesKey: "s:show", Season: 1, Episode: 2, Paths: []string{"/media/tv/show/e2.mkv"}},
		{Key: "m:keep", Kind: KindMovie, Title: "Keep", Paths: []string{"/media/movies/keep.mkv"}},
	}); err != nil {
		t.Fatal(err)
	}
	series, err := st.ItemByKey(KindSeries, "s:show")
	if err != nil || series == nil {
		t.Fatalf("series = %+v err=%v", series, err)
	}
	eps, _, _ := st.ListItems(Query{Kind: KindEpisode, SeriesKey: "s:show"})
	if len(eps) != 2 {
		t.Fatalf("episodes = %d", len(eps))
	}
	if err := st.SetProgress(eps[0].ID, 30, 100); err != nil {
		t.Fatal(err)
	}

	if err := st.DeleteItem(series.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetItem(series.ID); err == nil {
		t.Fatal("series row still exists")
	}
	all, total, err := st.ListItems(Query{})
	if err != nil || total != 1 || all[0].Title != "Keep" {
		t.Fatalf("remaining items = %+v total=%d err=%v", all, total, err)
	}
	if _, _, ok := st.Progress(eps[0].ID); ok {
		t.Fatal("deleted episode kept play progress")
	}
	hidden, err := st.HiddenKeys(lib.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(hidden) != 3 {
		t.Fatalf("hidden = %v", hidden)
	}
	for _, key := range []string{"s:show", "e:s:show:1:1", "e:s:show:1:2"} {
		if _, ok := hidden[key]; !ok {
			t.Fatalf("key %q not hidden: %v", key, hidden)
		}
	}
}

func TestEngineRescanKeepsDeletedItemHidden(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "Inception (2010)", "Inception.2010.1080p.mkv")
	touch(t, file)
	st, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	engine := &Engine{Store: st}
	if _, err := engine.Run(context.Background(), RunOptions{Root: root}); err != nil {
		t.Fatal(err)
	}
	movies, _, err := st.ListItems(Query{Kind: KindMovie})
	if err != nil || len(movies) != 1 {
		t.Fatalf("movies = %+v err=%v", movies, err)
	}
	if err := st.DeleteItem(movies[0].ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(file); err != nil {
		t.Fatalf("source file was touched: %v", err)
	}

	if _, err := engine.Run(context.Background(), RunOptions{Root: root}); err != nil {
		t.Fatal(err)
	}
	after, total, err := st.ListItems(Query{})
	if err != nil || total != 0 {
		t.Fatalf("deleted item came back after rescan: %+v total=%d err=%v", after, total, err)
	}
}
