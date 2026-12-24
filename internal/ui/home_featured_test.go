package ui

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/EasyTidy/MeowFlix/pkg/scrape"
)

func TestHomeFeaturedExcludesPrivateAndAdult(t *testing.T) {
	st, err := scrape.Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	lib, err := st.AddLibrary("/media/movies", "movies")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.ReplaceItems(lib.ID, []*scrape.Item{
		{Key: "m:keep", Kind: scrape.KindMovie, Title: "Keep Movie", Paths: []string{"/keep.mkv"}, Backdrop: "/b.jpg", Overview: "keep"},
		{Key: "m:priv", Kind: scrape.KindMovie, Title: "Private Movie", Paths: []string{"/priv.mkv"}, Backdrop: "/b.jpg", Overview: "private"},
		{Key: "m:adult", Kind: scrape.KindMovie, Title: "Adult Movie", Paths: []string{"/adult.mkv"}, Backdrop: "/b.jpg", Overview: "adult"},
	}); err != nil {
		t.Fatal(err)
	}

	s, b := startTest(t)
	b.local = st
	// Even unlocked, private and adult items must never enter the billboard.
	b.privateUnlocked = true

	type homeDoc struct {
		Featured []struct {
			ID   int64  `json:"id"`
			Name string `json:"name"`
		} `json:"featured"`
	}
	featuredNames := func() []string {
		t.Helper()
		code, body := do(t, "GET", s.URL()+"api/local/home", "", nil)
		if code != 200 {
			t.Fatalf("home: %d %s", code, body)
		}
		var doc homeDoc
		if err := json.Unmarshal([]byte(body), &doc); err != nil {
			t.Fatalf("home JSON: %v (%s)", err, body)
		}
		names := make([]string, 0, len(doc.Featured))
		for _, it := range doc.Featured {
			names = append(names, it.Name)
		}
		return names
	}

	// Populate the daemon's cached billboard while everything is public.
	// RandomFeatured draws all three, so all three are cached.
	if got := featuredNames(); len(got) != 3 {
		t.Fatalf("initial featured = %v, want all 3 public items", got)
	}

	ids := map[string]int64{}
	for _, key := range []string{"m:keep", "m:priv", "m:adult"} {
		it, err := st.ItemByKey(scrape.KindMovie, key)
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

	// The cached draw must drop the newly flagged items as well.
	got := featuredNames()
	if len(got) != 1 || got[0] != "Keep Movie" {
		t.Fatalf("featured after flags = %v, want only Keep Movie", got)
	}
}
