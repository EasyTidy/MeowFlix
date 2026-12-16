package scrape

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestPlaylistLifecycle(t *testing.T) {
	st := newStoreWithItems(t,
		&Item{Key: "m:1", Kind: KindMovie, Title: "First", Paths: []string{"/a.mkv"}},
		&Item{Key: "m:2", Kind: KindMovie, Title: "Second", Paths: []string{"/b.mkv"}},
		&Item{Key: "m:3", Kind: KindMovie, Title: "Third", Paths: []string{"/c.mkv"}},
	)
	items, _, err := st.ListItems(Query{Kind: KindMovie, Sort: SortTitle})
	if err != nil || len(items) != 3 {
		t.Fatalf("items = %+v err=%v", items, err)
	}
	first, second, third := items[0], items[1], items[2]

	p, err := st.CreatePlaylist("  我的列表  ")
	if err != nil || p.Name != "我的列表" {
		t.Fatalf("create = %+v err=%v", p, err)
	}
	if _, err := st.CreatePlaylist("   "); err == nil {
		t.Fatal("blank playlist name accepted")
	}
	if added, err := st.AddToPlaylist(p.ID, first.ID); err != nil || !added {
		t.Fatalf("add first = %v err=%v", added, err)
	}
	if added, err := st.AddToPlaylist(p.ID, first.ID); err != nil || added {
		t.Fatalf("duplicate add = %v err=%v", added, err)
	}
	if _, err := st.AddToPlaylist(p.ID, second.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.AddToPlaylist(p.ID, third.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.AddToPlaylist(p.ID, 99999); err == nil {
		t.Fatal("adding a missing item must fail")
	}

	got, err := st.Playlist(p.ID)
	if err != nil || got == nil || got.Count != 3 || got.Name != "我的列表" {
		t.Fatalf("playlist = %+v err=%v", got, err)
	}
	ordered, err := st.PlaylistItems(p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(ordered) != 3 || ordered[0].ID != first.ID || ordered[1].ID != second.ID || ordered[2].ID != third.ID {
		t.Fatalf("ordered = %+v", ordered)
	}

	// Reorder to third, first, second.
	if err := st.ReorderPlaylist(p.ID, []int64{third.ID, first.ID, second.ID}); err != nil {
		t.Fatal(err)
	}
	ordered, _ = st.PlaylistItems(p.ID)
	if ordered[0].ID != third.ID || ordered[1].ID != first.ID || ordered[2].ID != second.ID {
		t.Fatalf("after reorder = %+v", ordered)
	}
	if err := st.ReorderPlaylist(p.ID, []int64{third.ID, first.ID}); !errors.Is(err, ErrPlaylistOrder) {
		t.Fatalf("short order = %v, want ErrPlaylistOrder", err)
	}
	if err := st.ReorderPlaylist(p.ID, []int64{third.ID, first.ID, 99999}); !errors.Is(err, ErrPlaylistOrder) {
		t.Fatalf("foreign order = %v, want ErrPlaylistOrder", err)
	}

	pid, err := st.LatestPlaylistContaining(second.ID)
	if err != nil || pid != p.ID {
		t.Fatalf("LatestPlaylistContaining = %d err=%v", pid, err)
	}
	if pid, _ := st.LatestPlaylistContaining(99999); pid != 0 {
		t.Fatalf("missing item playlist = %d", pid)
	}

	if err := st.RemoveFromPlaylist(p.ID, first.ID); err != nil {
		t.Fatal(err)
	}
	ordered, _ = st.PlaylistItems(p.ID)
	if len(ordered) != 2 || ordered[0].ID != third.ID || ordered[1].ID != second.ID {
		t.Fatalf("after remove = %+v", ordered)
	}
	if err := st.RenamePlaylist(p.ID, "新名字"); err != nil {
		t.Fatal(err)
	}
	if got, _ = st.Playlist(p.ID); got.Name != "新名字" {
		t.Fatalf("name = %q", got.Name)
	}
	list, err := st.Playlists()
	if err != nil || len(list) != 1 || list[0].Count != 2 {
		t.Fatalf("Playlists = %+v err=%v", list, err)
	}

	if err := st.DeletePlaylist(p.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ := st.Playlist(p.ID); got != nil {
		t.Fatalf("playlist survived delete: %+v", got)
	}
	if err := st.DeletePlaylist(p.ID); !errors.Is(err, ErrPlaylistNotFound) {
		t.Fatalf("second delete = %v", err)
	}
}

func TestPlaylistItemCascadesOnDelete(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	lib, _ := st.AddLibrary("/media/movies", "movies")
	if err := st.ReplaceItems(lib.ID, []*Item{
		{Key: "m:1", Kind: KindMovie, Title: "Only", Paths: []string{"/a.mkv"}},
	}); err != nil {
		t.Fatal(err)
	}
	items, _, _ := st.ListItems(Query{Kind: KindMovie})
	p, err := st.CreatePlaylist("List")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.AddToPlaylist(p.ID, items[0].ID); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteItem(items[0].ID); err != nil {
		t.Fatal(err)
	}
	got, err := st.Playlist(p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got == nil || got.Count != 0 {
		t.Fatalf("playlist after item delete = %+v", got)
	}
}
