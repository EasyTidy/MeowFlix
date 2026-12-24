package scrape

import (
	"path/filepath"
	"testing"
)

func TestRandomFeaturedExcludesPrivateAndAdult(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	lib, err := st.AddLibrary("/media/movies", "movies")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.ReplaceItems(lib.ID, []*Item{
		{Key: "m:pub", Kind: KindMovie, Title: "Public Movie", Paths: []string{"/pub.mkv"}, Backdrop: "/b.jpg", Overview: "public"},
		{Key: "m:priv", Kind: KindMovie, Title: "Private Movie", Paths: []string{"/priv.mkv"}, Backdrop: "/b.jpg", Overview: "private"},
		{Key: "m:adult", Kind: KindMovie, Title: "Adult Movie", Paths: []string{"/adult.mkv"}, Backdrop: "/b.jpg", Overview: "adult"},
		{Key: "s:pub", Kind: KindSeries, Title: "Public Show", SeriesKey: "s:pub", Paths: []string{"/tv"}, Backdrop: "/b.jpg", Overview: "show"},
		{Key: "m:noart", Kind: KindMovie, Title: "No Art", Paths: []string{"/noart.mkv"}},
	}); err != nil {
		t.Fatal(err)
	}
	ids := map[string]int64{}
	for _, key := range []string{"m:pub", "m:priv", "m:adult", "s:pub", "m:noart"} {
		it, err := st.ItemByKey(KindMovie, key)
		if err != nil || it == nil {
			// Series use their own kind.
			it, err = st.ItemByKey(KindSeries, key)
		}
		if err != nil || it == nil {
			t.Fatalf("item %s: %v %v", key, it, err)
		}
		ids[key] = it.ID
	}
	if err := st.SetPrivate([]int64{ids["m:priv"]}, true); err != nil {
		t.Fatal(err)
	}
	if err := st.SetAdult([]int64{ids["m:adult"]}, true); err != nil {
		t.Fatal(err)
	}

	got, err := st.RandomFeatured(10)
	if err != nil {
		t.Fatal(err)
	}
	titles := map[string]bool{}
	for _, it := range got {
		titles[it.Title] = true
	}
	if len(got) != 2 || !titles["Public Movie"] || !titles["Public Show"] {
		t.Fatalf("RandomFeatured = %+v, want only public Movie and Show", got)
	}
}
