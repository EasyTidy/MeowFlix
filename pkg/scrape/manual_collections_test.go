package scrape

import (
	"errors"
	"path/filepath"
	"testing"
)

func newStoreWithItems(t *testing.T, items ...*Item) *Store {
	t.Helper()
	st, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	lib, err := st.AddLibrary("/media/movies", "movies")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.ReplaceItems(lib.ID, items); err != nil {
		t.Fatal(err)
	}
	return st
}

func TestManualCollectionLifecycle(t *testing.T) {
	st := newStoreWithItems(t,
		&Item{Key: "m:1", Kind: KindMovie, Title: "First", Year: 2001, Poster: "p1.jpg",
			Paths: []string{"/a.mkv"}, State: MatchAuto},
		&Item{Key: "m:2", Kind: KindMovie, Title: "Second", Year: 2005, Poster: "p2.jpg",
			Paths: []string{"/b.mkv"}, State: MatchAuto},
	)

	c, err := st.CreateCollection("  我的合集  ")
	if err != nil {
		t.Fatal(err)
	}
	if !IsManualCollection(c.ID) {
		t.Fatalf("id %d is not in the manual range", c.ID)
	}
	if c.Name != "我的合集" {
		t.Fatalf("name = %q, want trimmed", c.Name)
	}

	items, _, err := st.ListItems(Query{Kind: KindMovie, Sort: SortTitle})
	if err != nil {
		t.Fatal(err)
	}
	first, second := items[0], items[1]

	if err := st.AddToCollection(c.ID, first.ID); err != nil {
		t.Fatal(err)
	}
	// Adding twice must not duplicate or fail: the UI has no way to know.
	if err := st.AddToCollection(c.ID, first.ID); err != nil {
		t.Fatal(err)
	}
	if err := st.AddToCollection(c.ID, second.ID); err != nil {
		t.Fatal(err)
	}

	got, err := st.ManualCollection(c.ID)
	if err != nil || got == nil {
		t.Fatalf("ManualCollection: %v %v", got, err)
	}
	if got.Count != 2 {
		t.Fatalf("count = %d, want 2", got.Count)
	}
	// Artwork falls back to the first item added, so an empty box does not look
	// broken in the grid.
	if got.Poster != first.Poster {
		t.Errorf("poster = %q, want %q", got.Poster, first.Poster)
	}
	if got.Year != 2001 || got.EndYear != 2005 {
		t.Errorf("span = %d-%d, want 2001-2005", got.Year, got.EndYear)
	}

	members, err := st.ManualCollectionItems(c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(members) != 2 || members[0].ID != first.ID || members[1].ID != second.ID {
		t.Fatalf("members = %v", members)
	}

	if err := st.RenameCollection(c.ID, "改名了"); err != nil {
		t.Fatal(err)
	}
	if got, _ = st.ManualCollection(c.ID); got.Name != "改名了" {
		t.Fatalf("name after rename = %q", got.Name)
	}

	if err := st.RemoveFromCollection(c.ID, first.ID); err != nil {
		t.Fatal(err)
	}
	if members, _ = st.ManualCollectionItems(c.ID); len(members) != 1 {
		t.Fatalf("after remove: %d members", len(members))
	}

	all, err := st.ManualCollections()
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 1 {
		t.Fatalf("ManualCollections = %d", len(all))
	}

	if err := st.DeleteCollection(c.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ := st.ManualCollection(c.ID); got != nil {
		t.Fatalf("collection survived delete: %+v", got)
	}
	// Deleting twice reports "not found" rather than pretending it worked.
	if err := st.DeleteCollection(c.ID); !errors.Is(err, ErrCollectionNotFound) {
		t.Fatalf("second delete = %v", err)
	}
}

func TestManualCollectionRejectsTMDBIDs(t *testing.T) {
	st := newStoreWithItems(t)
	if err := st.RenameCollection(1241, "x"); !errors.Is(err, ErrCollectionNotFound) {
		t.Fatalf("rename TMDB id = %v, want ErrCollectionNotFound", err)
	}
	if err := st.AddToCollection(1241, 1); !errors.Is(err, ErrCollectionNotFound) {
		t.Fatalf("add to TMDB id = %v, want ErrCollectionNotFound", err)
	}
	if _, err := st.CreateCollection("   "); err == nil {
		t.Fatal("blank name accepted")
	}
}

func TestManualCollectionDropsWithItsItem(t *testing.T) {
	st := newStoreWithItems(t,
		&Item{Key: "m:1", Kind: KindMovie, Title: "Only", Year: 2001,
			Paths: []string{"/a.mkv"}, State: MatchAuto},
	)
	items, _, _ := st.ListItems(Query{Kind: KindMovie})
	c, err := st.CreateCollection("Box")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.AddToCollection(c.ID, items[0].ID); err != nil {
		t.Fatal(err)
	}

	// A rescan that drops the file must not leave a dangling membership row.
	if err := st.ReplaceItems(items[0].LibraryID, nil); err != nil {
		t.Fatal(err)
	}
	got, err := st.ManualCollection(c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got == nil {
		t.Fatal("collection vanished with its item")
	}
	if got.Count != 0 {
		t.Fatalf("count = %d, want 0", got.Count)
	}
}
