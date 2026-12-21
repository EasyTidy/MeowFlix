package scrape

import (
	"errors"
	"path/filepath"
	"testing"
)

// newTestStore opens a fresh index with one library for visibility tests.
func newTestStore(t *testing.T) *Store {
	t.Helper()
	st, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if _, err := st.AddLibrary("/media/test", "movies"); err != nil {
		t.Fatal(err)
	}
	return st
}

// mustInsert upserts one item into the first library and returns its row id.
func mustInsert(t *testing.T, st *Store, it Item) int64 {
	t.Helper()
	libs, err := st.Libraries()
	if err != nil || len(libs) == 0 {
		t.Fatalf("no library configured: %v", err)
	}
	insert := it
	if insert.Paths == nil {
		insert.Paths = []string{"/media/test/" + insert.Key + ".mkv"}
	}
	if insert.State == "" {
		insert.State = MatchAuto
	}
	if err := st.UpsertItems(libs[0].ID, []*Item{&insert}); err != nil {
		t.Fatal(err)
	}
	var id int64
	if err := st.DB().QueryRow(`SELECT id FROM items WHERE library_id = ? AND key = ?`, libs[0].ID, it.Key).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestVisibilityFilters(t *testing.T) {
	st := newTestStore(t)
	libs, err := st.Libraries()
	if err != nil || len(libs) == 0 {
		t.Fatalf("libraries: %+v %v", libs, err)
	}
	libID := libs[0].ID
	idA := mustInsert(t, st, Item{Key: "a", Kind: KindMovie, Title: "Normal", Genres: []string{"Drama"}})
	idB := mustInsert(t, st, Item{Key: "b", Kind: KindMovie, Title: "Secret", Private: true, Genres: []string{"Drama"}})
	idC := mustInsert(t, st, Item{Key: "c", Kind: KindMovie, Title: "Adult", Adult: true, Genres: []string{"Drama"}})
	for _, id := range []int64{idA, idB, idC} {
		if err := st.SetProgress(id, 10, 100); err != nil {
			t.Fatal(err)
		}
	}

	both := Visibility{IncludePrivate: true, IncludeAdult: true}
	priv := Visibility{IncludePrivate: true}

	items, total, err := st.ListItems(Query{})
	if err != nil || total != 1 || len(items) != 1 || items[0].Title != "Normal" {
		t.Fatalf("default ListItems = %+v total=%d err=%v, want only Normal", items, total, err)
	}
	items, total, err = st.ListItems(Query{Visibility: both})
	if err != nil || total != 3 || len(items) != 3 {
		t.Fatalf("both ListItems = %+v total=%d err=%v, want 3", items, total, err)
	}
	items, total, err = st.ListItems(Query{Visibility: priv})
	if err != nil || total != 2 || len(items) != 2 {
		t.Fatalf("private ListItems = %+v total=%d err=%v, want 2", items, total, err)
	}

	// Flags round-trip through itemColumns/scanItem.
	got, err := st.GetItem(idB)
	if err != nil || !got.Private || got.Adult {
		t.Fatalf("GetItem(secret) = %+v %v, want private only", got, err)
	}
	got, err = st.GetItem(idC)
	if err != nil || got.Private || !got.Adult {
		t.Fatalf("GetItem(adult) = %+v %v, want adult only", got, err)
	}

	// RandomItem honours the same visibility filter.
	for i := 0; i < 20; i++ {
		it, err := st.RandomItem(Query{})
		if err != nil || it == nil || it.Key != "a" {
			t.Fatalf("default RandomItem = %+v %v, want a", it, err)
		}
	}
	for i := 0; i < 20; i++ {
		it, err := st.RandomItem(Query{Visibility: priv})
		if err != nil || it == nil || (it.Key != "a" && it.Key != "b") {
			t.Fatalf("private RandomItem = %+v %v, want a or b", it, err)
		}
	}

	// Counts default hides both, variadic visibility opts in.
	counts, err := st.Counts(libID)
	if err != nil || counts[KindMovie] != 1 {
		t.Fatalf("default Counts = %v %v, want 1 movie", counts, err)
	}
	counts, err = st.Counts(libID, priv)
	if err != nil || counts[KindMovie] != 2 {
		t.Fatalf("private Counts = %v %v, want 2 movies", counts, err)
	}
	counts, err = st.Counts(libID, both)
	if err != nil || counts[KindMovie] != 3 {
		t.Fatalf("both Counts = %v %v, want 3 movies", counts, err)
	}
	counts, err = st.Counts(0)
	if err != nil || counts[KindMovie] != 1 {
		t.Fatalf("default all-libraries Counts = %v %v, want 1 movie", counts, err)
	}

	// GenreCounts follows the same rules.
	gc, err := st.GenreCounts(libID)
	if err != nil || len(gc) != 1 || gc[0].Name != "Drama" || gc[0].Count != 1 {
		t.Fatalf("default GenreCounts = %+v %v, want Drama=1", gc, err)
	}
	gc, err = st.GenreCounts(libID, priv)
	if err != nil || len(gc) != 1 || gc[0].Count != 2 {
		t.Fatalf("private GenreCounts = %+v %v, want Drama=2", gc, err)
	}
	gc, err = st.GenreCounts(libID, both)
	if err != nil || len(gc) != 1 || gc[0].Count != 3 {
		t.Fatalf("both GenreCounts = %+v %v, want Drama=3", gc, err)
	}

	// Continue / ContinuePage filter hidden items out of both list and total.
	cont, total, err := st.ContinuePage(libID, 0, 10)
	if err != nil || total != 1 || len(cont) != 1 || cont[0].Title != "Normal" {
		t.Fatalf("default ContinuePage = %+v total=%d err=%v, want only Normal", cont, total, err)
	}
	cont, total, err = st.ContinuePage(libID, 0, 10, priv)
	if err != nil || total != 2 || len(cont) != 2 {
		t.Fatalf("private ContinuePage = %+v total=%d err=%v, want 2", cont, total, err)
	}
	cont, total, err = st.ContinuePage(libID, 0, 10, both)
	if err != nil || total != 3 || len(cont) != 3 {
		t.Fatalf("both ContinuePage = %+v total=%d err=%v, want 3", cont, total, err)
	}
	cont, err = st.Continue(libID, 10)
	if err != nil || len(cont) != 1 || cont[0].Title != "Normal" {
		t.Fatalf("default Continue = %+v %v, want only Normal", cont, err)
	}
	cont, err = st.Continue(libID, 10, both)
	if err != nil || len(cont) != 3 {
		t.Fatalf("both Continue = %+v %v, want 3", cont, err)
	}
}

func TestItemFlagsAndSetters(t *testing.T) {
	st := newTestStore(t)
	idA := mustInsert(t, st, Item{Key: "a", Kind: KindMovie, Title: "A"})
	idB := mustInsert(t, st, Item{Key: "b", Kind: KindMovie, Title: "B"})

	private, adult, err := st.ItemFlags(idA)
	if err != nil || private || adult {
		t.Fatalf("initial flags = %v/%v %v, want false/false", private, adult, err)
	}

	if err := st.SetPrivate([]int64{idA, idB}, true); err != nil {
		t.Fatal(err)
	}
	for _, id := range []int64{idA, idB} {
		private, adult, err = st.ItemFlags(id)
		if err != nil || !private || adult {
			t.Fatalf("flags after SetPrivate = %v/%v %v, want true/false", private, adult, err)
		}
	}
	if err := st.SetPrivate([]int64{idB}, false); err != nil {
		t.Fatal(err)
	}
	if private, _, _ = st.ItemFlags(idA); !private {
		t.Fatal("SetPrivate on idB cleared idA")
	}
	if private, _, _ = st.ItemFlags(idB); private {
		t.Fatal("SetPrivate(false) did not clear idB")
	}

	if err := st.SetAdult([]int64{idA, idB}, true); err != nil {
		t.Fatal(err)
	}
	private, adult, err = st.ItemFlags(idA)
	if err != nil || !private || !adult {
		t.Fatalf("flags after SetAdult = %v/%v %v, want true/true", private, adult, err)
	}
	if err := st.SetAdult([]int64{idB}, false); err != nil {
		t.Fatal(err)
	}
	if _, adult, _ = st.ItemFlags(idB); adult {
		t.Fatal("SetAdult(false) did not clear idB")
	}

	if _, _, err := st.ItemFlags(999999); !errors.Is(err, ErrItemNotFound) {
		t.Fatalf("ItemFlags(missing) err = %v, want ErrItemNotFound", err)
	}
}

func TestUpsertPreservesFlags(t *testing.T) {
	st := newTestStore(t)
	id := mustInsert(t, st, Item{Key: "a", Kind: KindMovie, Title: "A"})
	if err := st.SetPrivate([]int64{id}, true); err != nil {
		t.Fatal(err)
	}
	if err := st.SetAdult([]int64{id}, true); err != nil {
		t.Fatal(err)
	}

	// A rescan upserts without the flags; existing flags must survive.
	mustInsert(t, st, Item{Key: "a", Kind: KindMovie, Title: "A renamed"})

	private, adult, err := st.ItemFlags(id)
	if err != nil || !private || !adult {
		t.Fatalf("flags after upsert = %v/%v %v, want true/true", private, adult, err)
	}
	got, err := st.GetItem(id)
	if err != nil || got.Title != "A renamed" {
		t.Fatalf("title after upsert = %+v %v, want renamed", got, err)
	}
}
