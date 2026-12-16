package daemon

import (
	"path/filepath"
	"testing"

	"github.com/EasyTidy/MeowFlix/internal/ui"
	"github.com/EasyTidy/MeowFlix/pkg/scrape"
)

func queueTestStore(t *testing.T) (*scrape.Store, map[string]int64) {
	t.Helper()
	st, err := scrape.Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	lib, _ := st.AddLibrary("/media", "auto")
	if err := st.ReplaceItems(lib.ID, []*scrape.Item{
		{Key: "m:1", Kind: scrape.KindMovie, Title: "Movie 1", Paths: []string{"/m1.mkv"}},
		{Key: "m:2", Kind: scrape.KindMovie, Title: "Movie 2", Paths: []string{"/m2.mkv"}},
		{Key: "s:show", Kind: scrape.KindSeries, Title: "Show", SeriesKey: "s:show", Paths: []string{"/show"}},
		{Key: "e1", Kind: scrape.KindEpisode, Title: "S1E1", SeriesKey: "s:show", Season: 1, Episode: 1, Paths: []string{"/show/e1.mkv"}},
		{Key: "e2", Kind: scrape.KindEpisode, Title: "S1E2", SeriesKey: "s:show", Season: 1, Episode: 2, Paths: []string{"/show/e2.mkv"}},
		{Key: "e3", Kind: scrape.KindEpisode, Title: "S2E1", SeriesKey: "s:show", Season: 2, Episode: 1, Paths: []string{"/show/e3.mkv"}},
	}); err != nil {
		t.Fatal(err)
	}
	ids := map[string]int64{}
	all, _, _ := st.ListItems(scrape.Query{Limit: 100})
	for _, it := range all {
		ids[it.Key] = it.ID
	}
	return st, ids
}

func TestLocalPlayQueuePlaylist(t *testing.T) {
	st, ids := queueTestStore(t)
	p, err := st.CreatePlaylist("List")
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"m:1", "m:2", "e1"} {
		if _, err := st.AddToPlaylist(p.ID, ids[key]); err != nil {
			t.Fatal(err)
		}
	}
	d := &Daemon{}
	// Explicit playlist context starts at the selected item.
	got, start, err := d.localPlayQueue(st, ids["m:2"], ui.LocalPlayOptions{PlaylistID: p.ID})
	if err != nil || start != 1 || len(got) != 3 || got[0] != ids["m:1"] || got[1] != ids["m:2"] || got[2] != ids["e1"] {
		t.Fatalf("explicit playlist queue = %v start=%d err=%v", got, start, err)
	}
	// A normal play of an item in a playlist follows that playlist from it.
	got, start, err = d.localPlayQueue(st, ids["m:2"], ui.LocalPlayOptions{})
	if err != nil || start != 1 || len(got) != 3 || got[1] != ids["m:2"] || got[2] != ids["e1"] {
		t.Fatalf("auto playlist queue = %v start=%d err=%v", got, start, err)
	}
	// An item outside every playlist plays alone.
	got, start, err = d.localPlayQueue(st, ids["e2"], ui.LocalPlayOptions{})
	if err != nil || start != 0 || len(got) != 1 || got[0] != ids["e2"] {
		t.Fatalf("single queue = %v start=%d err=%v", got, start, err)
	}
}

func TestLocalPlayQueueFromHereSeries(t *testing.T) {
	st, ids := queueTestStore(t)
	d := &Daemon{}
	got, start, err := d.localPlayQueue(st, ids["e2"], ui.LocalPlayOptions{FromHere: true})
	if err != nil || start != 0 || len(got) != 2 || got[0] != ids["e2"] || got[1] != ids["e3"] {
		t.Fatalf("episode from-here = %v start=%d err=%v", got, start, err)
	}
	got, start, err = d.localPlayQueue(st, ids["s:show"], ui.LocalPlayOptions{FromHere: true})
	if err != nil || start != 0 || len(got) != 3 || got[0] != ids["e1"] || got[2] != ids["e3"] {
		t.Fatalf("series from-here = %v start=%d err=%v", got, start, err)
	}
	// A movie has no following items; from-here is just the movie itself.
	got, start, err = d.localPlayQueue(st, ids["m:1"], ui.LocalPlayOptions{FromHere: true})
	if err != nil || start != 0 || len(got) != 1 || got[0] != ids["m:1"] {
		t.Fatalf("movie from-here = %v start=%d err=%v", got, start, err)
	}
}

func TestLocalPlayQueueEmptyPlaylist(t *testing.T) {
	st, _ := queueTestStore(t)
	p, _ := st.CreatePlaylist("Empty")
	d := &Daemon{}
	if _, _, err := d.localPlayQueue(st, 1, ui.LocalPlayOptions{PlaylistID: p.ID}); err == nil {
		t.Fatal("empty playlist must not start playback")
	}
}
