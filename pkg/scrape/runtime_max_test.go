package scrape

import (
	"path/filepath"
	"testing"
)

func TestListItemsRuntimeMax(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "idx.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	lib, err := st.AddLibraryFull("l", t.TempDir(), "movies")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertItems(lib.ID, []*Item{
		{Key: "a", Kind: KindMovie, Title: "short", Runtime: 90, State: MatchAuto},
		{Key: "b", Kind: KindMovie, Title: "long", Runtime: 200, State: MatchAuto},
	}); err != nil {
		t.Fatal(err)
	}
	items, total, err := st.ListItems(Query{Kind: KindMovie, RuntimeMax: 120})
	if err != nil {
		t.Fatal(err)
	}
	if total != 1 || len(items) != 1 || items[0].Title != "short" {
		t.Fatalf("runtime_max: total=%d items=%+v", total, items)
	}
}
