package ui

import (
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/EasyTidy/MeowFlix/internal/trakt"
	"github.com/EasyTidy/MeowFlix/pkg/playback"
	"github.com/EasyTidy/MeowFlix/pkg/scrape"
)

type privateFixture struct {
	st              *scrape.Store
	pub, sec, adult int64
}

// privateTestStore opens a real temporary index with one public, one private
// and one adult movie.
func privateTestStore(t *testing.T) privateFixture {
	t.Helper()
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
		{Key: "m:public", Kind: scrape.KindMovie, Title: "Public Movie", Year: 2020, Paths: []string{"/public.mkv"},
			Genres: []string{"PublicGenre"}, Certification: "PUBLICCERT"},
		{Key: "m:secret", Kind: scrape.KindMovie, Title: "Secret Movie", Year: 2021, Paths: []string{"/secret.mkv"},
			Genres: []string{"SecretGenre"}, Certification: "SECRETCERT"},
		{Key: "m:adult", Kind: scrape.KindMovie, Title: "Adult Movie", Year: 2022, Paths: []string{"/adult.mkv"},
			Genres: []string{"AdultGenre"}, Certification: "ADULTCERT"},
	}); err != nil {
		t.Fatal(err)
	}
	ids := map[string]int64{}
	for _, key := range []string{"m:public", "m:secret", "m:adult"} {
		it, err := st.ItemByKey(scrape.KindMovie, key)
		if err != nil || it == nil {
			t.Fatalf("item %s: %v %v", key, it, err)
		}
		ids[key] = it.ID
	}
	if err := st.SetPrivate([]int64{ids["m:secret"]}, true); err != nil {
		t.Fatal(err)
	}
	if err := st.SetAdult([]int64{ids["m:adult"]}, true); err != nil {
		t.Fatal(err)
	}
	return privateFixture{st: st, pub: ids["m:public"], sec: ids["m:secret"], adult: ids["m:adult"]}
}

func TestLockedHidesPrivateEverywhere(t *testing.T) {
	fx := privateTestStore(t)
	st, pubID, secID := fx.st, fx.pub, fx.sec
	s, b := startTest(t)
	b.local = st
	hdr := map[string]string{"Content-Type": "application/json"}
	secIDStr := strconv.FormatInt(secID, 10)
	secIDJSON := `"id":` + secIDStr

	// 1) Locked: private items are invisible and write operations are refused.
	b.privateUnlocked = false

	code, body := do(t, "GET", s.URL()+"api/local/items?source=local", "", nil)
	if code != 200 || !strings.Contains(body, "Public Movie") {
		t.Fatalf("locked items: %d %s", code, body)
	}
	if strings.Contains(body, "Secret") || strings.Contains(body, secIDJSON) {
		t.Fatalf("locked items leaked private entry: %s", body)
	}

	code, body = do(t, "GET", s.URL()+"api/local/search?q=Secret", "", nil)
	if code != 200 || strings.Contains(body, "Secret Movie") || strings.Contains(body, secIDJSON) {
		t.Fatalf("locked search leaked private entry: %d %s", code, body)
	}
	if !strings.Contains(body, `"total":0`) {
		t.Fatalf("locked search total should be 0: %s", body)
	}

	for i := 0; i < 20; i++ {
		code, body = do(t, "GET", s.URL()+"api/local/random?kind=all", "", nil)
		if code == 404 {
			continue
		}
		if code != 200 {
			t.Fatalf("locked random: %d %s", code, body)
		}
		if strings.Contains(body, "Secret Movie") || strings.Contains(body, secIDJSON) {
			t.Fatalf("locked random returned private entry: %s", body)
		}
	}

	if code, body = do(t, "GET", s.URL()+"api/local/item/"+secIDStr, "", nil); code != 404 {
		t.Fatalf("locked detail: %d %s, want 404", code, body)
	}

	b.localPlayed = nil
	code, body = do(t, "POST", s.URL()+"api/local/play", `{"id":`+secIDStr+`}`, hdr)
	if code != http.StatusForbidden || !strings.Contains(body, `"code":"private_locked"`) {
		t.Fatalf("locked play: %d %s, want 403 private_locked", code, body)
	}
	if len(b.localPlayed) != 0 {
		t.Fatalf("locked play reached the player: %v", b.localPlayed)
	}

	code, body = do(t, "POST", s.URL()+"api/playback/sessions", `{"item_id":`+secIDStr+`}`, hdr)
	if code != http.StatusForbidden || !strings.Contains(body, `"code":"private_locked"`) {
		t.Fatalf("locked playback session: %d %s, want 403 private_locked", code, body)
	}
	if b.playSessionReq.ItemID != 0 {
		t.Fatalf("locked playback session reached the backend: %+v", b.playSessionReq)
	}

	b.deletedID = 0
	if code, body = do(t, "DELETE", s.URL()+"api/local/item/"+secIDStr, "", nil); code != http.StatusForbidden || !strings.Contains(body, `"code":"private_locked"`) {
		t.Fatalf("locked delete: %d %s, want 403 private_locked", code, body)
	}
	if b.deletedID != 0 {
		t.Fatalf("locked delete reached the backend: %d", b.deletedID)
	}

	// 2) Unlocked: the same requests see the private item.
	b.privateUnlocked = true

	code, body = do(t, "GET", s.URL()+"api/local/items?source=local", "", nil)
	if code != 200 || !strings.Contains(body, "Secret Movie") || !strings.Contains(body, "Public Movie") {
		t.Fatalf("unlocked items: %d %s", code, body)
	}

	code, body = do(t, "GET", s.URL()+"api/local/search?q=Secret", "", nil)
	if code != 200 || !strings.Contains(body, "Secret Movie") {
		t.Fatalf("unlocked search: %d %s", code, body)
	}

	sawSecret := false
	for i := 0; i < 60 && !sawSecret; i++ {
		code, body = do(t, "GET", s.URL()+"api/local/random?kind=all", "", nil)
		if code == 200 && strings.Contains(body, "Secret Movie") {
			sawSecret = true
		}
	}
	if !sawSecret {
		t.Fatalf("unlocked random never returned the private item")
	}

	code, body = do(t, "GET", s.URL()+"api/local/item/"+secIDStr, "", nil)
	if code != 200 || !strings.Contains(body, "Secret Movie") {
		t.Fatalf("unlocked detail: %d %s", code, body)
	}

	b.localPlayed = nil
	code, body = do(t, "POST", s.URL()+"api/local/play", `{"id":`+secIDStr+`}`, hdr)
	if code != 200 {
		t.Fatalf("unlocked play: %d %s", code, body)
	}
	if len(b.localPlayed) != 1 || b.localPlayed[0] != secID {
		t.Fatalf("unlocked play calls = %v, want [%d]", b.localPlayed, secID)
	}
	if pubID == secID {
		t.Fatal("fixture ids collide")
	}
}

func TestAgentNeverSeesPrivate(t *testing.T) {
	fx := privateTestStore(t)
	st, secID, adultID := fx.st, fx.sec, fx.adult
	secIDStr := strconv.FormatInt(secID, 10)
	secIDJSON := `"id":"` + secIDStr + `"`
	hdr := map[string]string{"Content-Type": "application/json"}

	for _, unlocked := range []bool{false, true} {
		t.Run(fmt.Sprintf("unlocked=%v", unlocked), func(t *testing.T) {
			s, b := startTest(t)
			b.local = st
			b.playbackOn = true
			b.privateUnlocked = unlocked

			code, body := do(t, "GET", s.URL()+"api/agent/search?search=Secret", "", nil)
			if code != 200 {
				t.Fatalf("search: %d %s", code, body)
			}
			if strings.Contains(body, "Secret Movie") || strings.Contains(body, "Adult Movie") || strings.Contains(body, secIDJSON) {
				t.Fatalf("search leaked private/adult item: %s", body)
			}

			code, body = do(t, "GET", s.URL()+"api/agent/candidates?source=local", "", nil)
			if code != 200 {
				t.Fatalf("candidates: %d %s", code, body)
			}
			if strings.Contains(body, "Secret Movie") || strings.Contains(body, "Adult Movie") || strings.Contains(body, secIDJSON) {
				t.Fatalf("candidates leaked private/adult item: %s", body)
			}

			adultStr := strconv.FormatInt(adultID, 10)
			code, body = do(t, "GET", s.URL()+"api/agent/item?source=local&id="+adultStr, "", nil)
			if code != 404 || !strings.Contains(body, `"code":"not_found"`) {
				t.Fatalf("adult item: %d %s, want 404 not_found", code, body)
			}

			code, body = do(t, "GET", s.URL()+"api/agent/item?source=local&id="+secIDStr, "", nil)
			if code != 404 || !strings.Contains(body, `"code":"not_found"`) {
				t.Fatalf("item: %d %s, want 404 not_found", code, body)
			}
			if strings.Contains(body, "Secret Movie") {
				t.Fatalf("item leaked private title: %s", body)
			}

			code, body = do(t, "GET", s.URL()+"api/agent/taste?source=local", "", nil)
			if code != 200 {
				t.Fatalf("taste: %d %s", code, body)
			}
			if strings.Contains(body, "Secret Movie") || strings.Contains(body, "Adult Movie") || strings.Contains(body, secIDJSON) {
				t.Fatalf("taste leaked private/adult item: %s", body)
			}

			code, body = do(t, "GET", s.URL()+"api/agent/history?source=local", "", nil)
			if code != 200 {
				t.Fatalf("history: %d %s", code, body)
			}
			if strings.Contains(body, "Secret Movie") || strings.Contains(body, "Adult Movie") || strings.Contains(body, secIDJSON) {
				t.Fatalf("history leaked private/adult item: %s", body)
			}

			b.localPlayed = nil
			code, body = do(t, "POST", s.URL()+"api/agent/play", `{"source":"local","id":"`+secIDStr+`"}`, hdr)
			if code != http.StatusBadRequest && code != http.StatusNotFound {
				t.Fatalf("play: %d %s, want 400 or 404", code, body)
			}
			if strings.Contains(body, "private_locked") || strings.Contains(body, "Secret") {
				t.Fatalf("play leaked private details: %s", body)
			}
			if len(b.localPlayed) != 0 {
				t.Fatalf("agent play started private item: %v", b.localPlayed)
			}
		})
	}
}

// assertMaskedNowPlaying checks the exact placeholder shape the agent sees for
// a masked session: no id, title, source, position or other session fields.
func assertMaskedNowPlaying(t *testing.T, body string) {
	t.Helper()
	var got map[string]any
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		t.Fatalf("now_playing JSON: %v (%s)", err, body)
	}
	want := map[string]any{"playing": true, "private": true}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("now_playing = %v, want exactly %v", got, want)
	}
}

func TestAgentNowPlayingMasksPrivateWhenLocked(t *testing.T) {
	fx := privateTestStore(t)
	st, secID := fx.st, fx.sec
	secIDStr := strconv.FormatInt(secID, 10)

	for _, unlocked := range []bool{false, true} {
		t.Run(fmt.Sprintf("unlocked=%v", unlocked), func(t *testing.T) {
			s, b := startTest(t)
			b.local = st
			b.privateUnlocked = unlocked
			b.localNow = &playback.NowPlaying{
				ItemID: secIDStr, Title: "Secret Movie", Position: 12.5, Duration: 100,
			}

			code, body := do(t, "GET", s.URL()+"api/agent/now_playing", "", nil)
			if code != 200 {
				t.Fatalf("now_playing: %d %s", code, body)
			}
			assertMaskedNowPlaying(t, body)
			if strings.Contains(body, "Secret") || strings.Contains(body, secIDStr) {
				t.Fatalf("now_playing leaked private item: %s", body)
			}

			// item_detail (GET /api/agent/item) treats the private item as
			// nonexistent whether or not the local UI is unlocked.
			code, body = do(t, "GET", s.URL()+"api/agent/item?source=local&id="+secIDStr, "", nil)
			if code != http.StatusNotFound || !strings.Contains(body, `"code":"not_found"`) {
				t.Fatalf("item_detail: %d %s, want 404 not_found", code, body)
			}
			if strings.Contains(body, "Secret") || strings.Contains(body, secIDStr) {
				t.Fatalf("item_detail leaked private item: %s", body)
			}
		})
	}
}

func TestAgentNowPlayingMasksAdultAndUnknown(t *testing.T) {
	fx := privateTestStore(t)
	cases := []struct {
		name  string
		id    string
		title string
	}{
		{"adult", strconv.FormatInt(fx.adult, 10), "Adult Movie"},
		{"unknown numeric", "999999", "Deleted Secret"},
		{"malformed", "not-a-number", "Malformed Secret"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s, b := startTest(t)
			b.local = fx.st
			b.privateUnlocked = true // still masked: adult + fail closed
			b.localNow = &playback.NowPlaying{ItemID: tc.id, Title: tc.title, Position: 5, Duration: 60}

			code, body := do(t, "GET", s.URL()+"api/agent/now_playing", "", nil)
			if code != 200 {
				t.Fatalf("now_playing: %d %s", code, body)
			}
			assertMaskedNowPlaying(t, body)
			if strings.Contains(body, tc.title) || strings.Contains(body, tc.id) {
				t.Fatalf("now_playing leaked %s session: %s", tc.name, body)
			}
		})
	}

	// A resolvable, non-private, non-adult local session is still described.
	s, b := startTest(t)
	b.local = fx.st
	b.privateUnlocked = true
	b.localNow = &playback.NowPlaying{ItemID: strconv.FormatInt(fx.pub, 10), Title: "Public Movie"}
	code, body := do(t, "GET", s.URL()+"api/agent/now_playing", "", nil)
	if code != 200 || !strings.Contains(body, "Public Movie") || strings.Contains(body, `"private"`) {
		t.Fatalf("public now_playing: %d %s", code, body)
	}
}

func TestAgentOverviewExcludesPrivate(t *testing.T) {
	fx := privateTestStore(t)

	for _, unlocked := range []bool{false, true} {
		t.Run(fmt.Sprintf("unlocked=%v", unlocked), func(t *testing.T) {
			s, b := startTest(t)
			b.local = fx.st
			b.privateUnlocked = unlocked

			code, body := do(t, "GET", s.URL()+"api/agent/overview", "", nil)
			if code != 200 {
				t.Fatalf("overview: %d %s", code, body)
			}
			var out struct {
				Local struct {
					OK     bool           `json:"ok"`
					Counts map[string]int `json:"counts"`
					Genres []struct {
						Name  string `json:"name"`
						Count int    `json:"count"`
					} `json:"genres"`
				} `json:"local"`
			}
			if err := json.Unmarshal([]byte(body), &out); err != nil {
				t.Fatalf("overview JSON: %v (%s)", err, body)
			}
			if !out.Local.OK {
				t.Fatalf("local overview not ok: %s", body)
			}
			if out.Local.Counts["movie"] != 1 || len(out.Local.Counts) != 1 {
				t.Fatalf("local counts = %v, want only the 1 public movie: %s", out.Local.Counts, body)
			}
			if len(out.Local.Genres) != 1 || out.Local.Genres[0].Name != "PublicGenre" || out.Local.Genres[0].Count != 1 {
				t.Fatalf("local genres = %+v, want only PublicGenre: %s", out.Local.Genres, body)
			}
			for _, hidden := range []string{"SecretGenre", "AdultGenre"} {
				if strings.Contains(body, hidden) {
					t.Fatalf("overview leaked %q: %s", hidden, body)
				}
			}
		})
	}
}

func TestAgentHistoryAndTasteExcludePrivate(t *testing.T) {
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
		{Key: "m:pub", Kind: scrape.KindMovie, Title: "Public Movie", Year: 2020, Rating: 7.5,
			TMDBID: 1001, Genres: []string{"PublicGenre"}, Paths: []string{"/public.mkv"},
			People: []scrape.Person{{Name: "Public Person"}}},
		{Key: "m:sec", Kind: scrape.KindMovie, Title: "Secret Movie", Year: 2021, Rating: 9.9,
			TMDBID: 2002, Genres: []string{"SecretGenre"}, Paths: []string{"/secret.mkv"},
			People: []scrape.Person{{Name: "Secret Person"}}},
		{Key: "m:adult", Kind: scrape.KindMovie, Title: "Adult Movie", Year: 2022, Rating: 9.8,
			TMDBID: 3003, Genres: []string{"AdultGenre"}, Paths: []string{"/adult.mkv"},
			People: []scrape.Person{{Name: "Adult Person"}}},
	}); err != nil {
		t.Fatal(err)
	}
	idOf := func(key string) int64 {
		it, err := st.ItemByKey(scrape.KindMovie, key)
		if err != nil || it == nil {
			t.Fatalf("item %s: %v %v", key, it, err)
		}
		return it.ID
	}
	pubID, secID, adultID := idOf("m:pub"), idOf("m:sec"), idOf("m:adult")
	if err := st.SetPrivate([]int64{secID}, true); err != nil {
		t.Fatal(err)
	}
	if err := st.SetAdult([]int64{adultID}, true); err != nil {
		t.Fatal(err)
	}
	// Only the public movie is watched; all three are favorites. A leaked
	// private item would show up in watched_count/favorite_count/genres/gems.
	if err := st.SetProgress(pubID, 100, 100); err != nil {
		t.Fatal(err)
	}
	for _, id := range []int64{pubID, secID, adultID} {
		if err := st.SetItemFavorite(id, true); err != nil {
			t.Fatal(err)
		}
	}

	for _, unlocked := range []bool{false, true} {
		t.Run(fmt.Sprintf("unlocked=%v", unlocked), func(t *testing.T) {
			s, b := startTest(t)
			b.local = st
			b.privateUnlocked = unlocked
			b.traktHist = []trakt.HistoryItem{
				{Type: "movie", MovieTMDB: 1001, Title: "Trakt Public"},
				{Type: "movie", MovieTMDB: 2002, Title: "Trakt Secret"},
				{Type: "movie", MovieTMDB: 3003, Title: "Trakt Adult"},
			}
			b.traktRates = []trakt.RatingItem{{Rating: 9, MovieTMDB: 2002}}

			// history: Trakt entries stay (they are external), but none may
			// align with a private/adult local item.
			code, body := do(t, "GET", s.URL()+"api/agent/history?source=local", "", nil)
			if code != 200 {
				t.Fatalf("history: %d %s", code, body)
			}
			var hist struct {
				Items []struct {
					Title     string `json:"Title"`
					InLibrary bool   `json:"in_library"`
					Source    string `json:"source"`
					ID        string `json:"id"`
				} `json:"items"`
			}
			if err := json.Unmarshal([]byte(body), &hist); err != nil {
				t.Fatalf("history JSON: %v (%s)", err, body)
			}
			type histEntry struct {
				inLib      bool
				source, id string
			}
			byTitle := map[string]histEntry{}
			for _, it := range hist.Items {
				byTitle[it.Title] = histEntry{it.InLibrary, it.Source, it.ID}
			}
			if got := byTitle["Trakt Public"]; !got.inLib || got.source != "local" || got.id != strconv.FormatInt(pubID, 10) {
				t.Fatalf("history public entry = %+v, want in_library local %d: %s", got, pubID, body)
			}
			for _, title := range []string{"Trakt Secret", "Trakt Adult"} {
				got, ok := byTitle[title]
				if !ok {
					t.Fatalf("history missing %q: %s", title, body)
				}
				if got.inLib || got.source != "" || got.id != "" {
					t.Fatalf("history %q aligned with private item: %+v (%s)", title, got, body)
				}
			}
			for _, leak := range []string{"Secret Movie", "Adult Movie",
				`"id":"` + strconv.FormatInt(secID, 10) + `"`,
				`"id":"` + strconv.FormatInt(adultID, 10) + `"`} {
				if strings.Contains(body, leak) {
					t.Fatalf("history leaked %q: %s", leak, body)
				}
			}

			// taste: local watched/favorites/genres/gems exclude private/adult.
			code, body = do(t, "GET", s.URL()+"api/agent/taste?source=local", "", nil)
			if code != 200 {
				t.Fatalf("taste: %d %s", code, body)
			}
			var profile struct {
				WatchedCount  int `json:"watched_count"`
				FavoriteCount int `json:"favorite_count"`
				Genres        []struct {
					Name  string `json:"name"`
					Count int    `json:"count"`
				} `json:"genres"`
				GemsUnwatched []struct {
					Title string `json:"title"`
				} `json:"gems_unwatched"`
			}
			if err := json.Unmarshal([]byte(body), &profile); err != nil {
				t.Fatalf("taste JSON: %v (%s)", err, body)
			}
			if profile.WatchedCount != 1 || profile.FavoriteCount != 1 {
				t.Fatalf("taste watched/favorites = %d/%d, want 1/1: %s",
					profile.WatchedCount, profile.FavoriteCount, body)
			}
			if len(profile.Genres) != 1 || profile.Genres[0].Name != "PublicGenre" || profile.Genres[0].Count != 1 {
				t.Fatalf("taste genres = %+v, want only PublicGenre: %s", profile.Genres, body)
			}
			if len(profile.GemsUnwatched) != 0 {
				t.Fatalf("taste gems leaked unwatched private/adult items: %s", body)
			}
			for _, leak := range []string{"SecretGenre", "AdultGenre", "Secret Person", "Adult Person", "Secret Movie", "Adult Movie"} {
				if strings.Contains(body, leak) {
					t.Fatalf("taste leaked %q: %s", leak, body)
				}
			}
		})
	}
}

func TestLockedHidesPrivateCollections(t *testing.T) {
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
		{Key: "m:p1", Kind: scrape.KindMovie, Title: "Public One", Year: 2001, Paths: []string{"/p1.mkv"},
			CollectionID: 888, CollectionName: "Public Franchise", CollectionPoster: "/pf.jpg"},
		{Key: "m:p2", Kind: scrape.KindMovie, Title: "Public Two", Year: 2002, Paths: []string{"/p2.mkv"},
			CollectionID: 888, CollectionName: "Public Franchise", CollectionPoster: "/pf.jpg"},
		{Key: "m:s1", Kind: scrape.KindMovie, Title: "Secret One", Year: 2003, Paths: []string{"/s1.mkv"},
			CollectionID: 777, CollectionName: "Secret Franchise", CollectionPoster: "/sf.jpg"},
		{Key: "m:s2", Kind: scrape.KindMovie, Title: "Secret Two", Year: 2004, Paths: []string{"/s2.mkv"},
			CollectionID: 777, CollectionName: "Secret Franchise", CollectionPoster: "/sf.jpg"},
	}); err != nil {
		t.Fatal(err)
	}
	item := func(key string) *scrape.Item {
		it, err := st.ItemByKey(scrape.KindMovie, key)
		if err != nil || it == nil {
			t.Fatalf("item %s: %v %v", key, it, err)
		}
		return it
	}
	p1, s1, s2 := item("m:p1"), item("m:s1"), item("m:s2")
	if err := st.SetPrivate([]int64{s1.ID, s2.ID}, true); err != nil {
		t.Fatal(err)
	}
	secretBox, err := st.CreateCollection("Secret Box")
	if err != nil {
		t.Fatal(err)
	}
	publicBox, err := st.CreateCollection("Public Box")
	if err != nil {
		t.Fatal(err)
	}
	mixedBox, err := st.CreateCollection("Mixed Box")
	if err != nil {
		t.Fatal(err)
	}
	for _, add := range []struct {
		col, item int64
	}{
		{secretBox.ID, s1.ID}, {secretBox.ID, s2.ID},
		{publicBox.ID, p1.ID},
		{mixedBox.ID, p1.ID}, {mixedBox.ID, s1.ID},
	} {
		if err := st.AddToCollection(add.col, add.item); err != nil {
			t.Fatal(err)
		}
	}

	s, b := startTest(t)
	b.local = st
	type collectionDetail struct {
		Collection struct {
			Name      string `json:"name"`
			ItemCount int    `json:"item_count"`
		} `json:"collection"`
		Items []struct {
			Name string `json:"name"`
		} `json:"items"`
	}
	decode := func(body string) collectionDetail {
		t.Helper()
		var d collectionDetail
		if err := json.Unmarshal([]byte(body), &d); err != nil {
			t.Fatalf("detail JSON: %v (%s)", err, body)
		}
		return d
	}

	// Locked: collections whose only members are private disappear entirely,
	// including their name, poster and count. Mixed boxes count visible items only.
	b.privateUnlocked = false
	code, body := do(t, "GET", s.URL()+"api/local/collections", "", nil)
	if code != 200 {
		t.Fatalf("locked collections: %d %s", code, body)
	}
	for _, hidden := range []string{"Secret Franchise", "Secret Box", "Secret One", "Secret Two", "/sf.jpg"} {
		if strings.Contains(body, hidden) {
			t.Fatalf("locked collections leaked %q: %s", hidden, body)
		}
	}
	for _, shown := range []string{"Public Franchise", "Public Box", "Mixed Box"} {
		if !strings.Contains(body, shown) {
			t.Fatalf("locked collections missing %q: %s", shown, body)
		}
	}
	if !strings.Contains(body, `"total":3`) {
		t.Fatalf("locked collections total should be 3: %s", body)
	}
	if code, body = do(t, "GET", s.URL()+"api/local/collection/"+strconv.FormatInt(secretBox.ID, 10), "", nil); code != 404 {
		t.Fatalf("locked manual secret collection: %d %s, want 404", code, body)
	}
	if code, body = do(t, "GET", s.URL()+"api/local/collection/777", "", nil); code != 404 {
		t.Fatalf("locked TMDB secret collection: %d %s, want 404", code, body)
	}
	code, body = do(t, "GET", s.URL()+"api/local/collection/"+strconv.FormatInt(mixedBox.ID, 10), "", nil)
	if code != 200 {
		t.Fatalf("locked mixed collection: %d %s", code, body)
	}
	if d := decode(body); d.Collection.ItemCount != 1 || len(d.Items) != 1 || d.Items[0].Name != "Public One" {
		t.Fatalf("locked mixed collection = %+v", d)
	}

	// Unlocked: the private-only collections and their visible counts return.
	b.privateUnlocked = true
	code, body = do(t, "GET", s.URL()+"api/local/collections", "", nil)
	if code != 200 {
		t.Fatalf("unlocked collections: %d %s", code, body)
	}
	for _, shown := range []string{"Secret Franchise", "Secret Box", "Mixed Box", "Public Franchise"} {
		if !strings.Contains(body, shown) {
			t.Fatalf("unlocked collections missing %q: %s", shown, body)
		}
	}
	if !strings.Contains(body, `"total":5`) {
		t.Fatalf("unlocked collections total should be 5: %s", body)
	}
	code, body = do(t, "GET", s.URL()+"api/local/collection/"+strconv.FormatInt(secretBox.ID, 10), "", nil)
	if code != 200 {
		t.Fatalf("unlocked manual secret collection: %d %s", code, body)
	}
	if d := decode(body); d.Collection.ItemCount != 2 || len(d.Items) != 2 {
		t.Fatalf("unlocked manual secret collection = %+v", d)
	}
	code, body = do(t, "GET", s.URL()+"api/local/collection/777", "", nil)
	if code != 200 {
		t.Fatalf("unlocked TMDB secret collection: %d %s", code, body)
	}
	if d := decode(body); d.Collection.ItemCount != 2 || len(d.Items) != 2 {
		t.Fatalf("unlocked TMDB secret collection = %+v", d)
	}
	code, body = do(t, "GET", s.URL()+"api/local/collection/"+strconv.FormatInt(mixedBox.ID, 10), "", nil)
	if code != 200 {
		t.Fatalf("unlocked mixed collection: %d %s", code, body)
	}
	if d := decode(body); d.Collection.ItemCount != 2 || len(d.Items) != 2 {
		t.Fatalf("unlocked mixed collection = %+v", d)
	}
}

func TestLockedHidesPrivatePlaylistItems(t *testing.T) {
	fx := privateTestStore(t)
	p, err := fx.st.CreatePlaylist("Mixed List")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fx.st.AddToPlaylist(p.ID, fx.pub); err != nil {
		t.Fatal(err)
	}
	if _, err := fx.st.AddToPlaylist(p.ID, fx.sec); err != nil {
		t.Fatal(err)
	}
	s, b := startTest(t)
	b.local = fx.st
	path := s.URL() + "api/local/playlists/" + strconv.FormatInt(p.ID, 10)

	b.privateUnlocked = false
	code, body := do(t, "GET", path, "", nil)
	if code != 200 || !strings.Contains(body, "Public Movie") {
		t.Fatalf("locked playlist: %d %s", code, body)
	}
	if strings.Contains(body, "Secret Movie") || strings.Contains(body, `"id":`+strconv.FormatInt(fx.sec, 10)) {
		t.Fatalf("locked playlist leaked private item: %s", body)
	}

	b.privateUnlocked = true
	code, body = do(t, "GET", path, "", nil)
	if code != 200 || !strings.Contains(body, "Public Movie") || !strings.Contains(body, "Secret Movie") {
		t.Fatalf("unlocked playlist: %d %s", code, body)
	}
}

func TestLockedCollectionWritesDoNotLeakHiddenCollection(t *testing.T) {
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
		{Key: "m:p1", Kind: scrape.KindMovie, Title: "Public One", Year: 2001, Paths: []string{"/p1.mkv"}},
		{Key: "m:s1", Kind: scrape.KindMovie, Title: "Secret One", Year: 2003, Poster: "/secret1.jpg", Paths: []string{"/s1.mkv"}},
		{Key: "m:s2", Kind: scrape.KindMovie, Title: "Secret Two", Year: 2004, Poster: "/secret2.jpg", Paths: []string{"/s2.mkv"}},
	}); err != nil {
		t.Fatal(err)
	}
	item := func(key string) *scrape.Item {
		it, err := st.ItemByKey(scrape.KindMovie, key)
		if err != nil || it == nil {
			t.Fatalf("item %s: %v %v", key, it, err)
		}
		return it
	}
	p1, s1 := item("m:p1"), item("m:s1")
	s2 := item("m:s2")
	if err := st.SetPrivate([]int64{s1.ID, s2.ID}, true); err != nil {
		t.Fatal(err)
	}
	secretBox, err := st.CreateCollection("Secret Box")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.AddToCollection(secretBox.ID, s1.ID); err != nil {
		t.Fatal(err)
	}
	if err := st.AddToCollection(secretBox.ID, s2.ID); err != nil {
		t.Fatal(err)
	}
	mixedBox, err := st.CreateCollection("Mixed Box")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.AddToCollection(mixedBox.ID, p1.ID); err != nil {
		t.Fatal(err)
	}
	if err := st.AddToCollection(mixedBox.ID, s1.ID); err != nil {
		t.Fatal(err)
	}

	s, b := startTest(t)
	b.local = st
	hdr := map[string]string{"Content-Type": "application/json"}
	secretPath := s.URL() + "api/local/collections/" + strconv.FormatInt(secretBox.ID, 10)
	secretItemsPath := s.URL() + "api/local/collection/" + strconv.FormatInt(secretBox.ID, 10)
	secretIDJSON := strconv.FormatInt(secretBox.ID, 10)

	// Locked: rename/add/remove/delete on a hidden manual collection answer
	// 404 without revealing its name, artwork, years or count.
	b.privateUnlocked = false
	for _, req := range []struct {
		method, path, body string
	}{
		{"PUT", secretPath, `{"name":"Renamed Secret"}`},
		{"POST", secretItemsPath + "/items", `{"item_id":` + strconv.FormatInt(p1.ID, 10) + `}`},
		{"DELETE", secretItemsPath + "/items/" + strconv.FormatInt(s1.ID, 10), ""},
		{"DELETE", secretPath, ""},
	} {
		code, body := do(t, req.method, req.path, req.body, hdr)
		if code != 404 {
			t.Fatalf("locked %s %s: %d %s, want 404", req.method, req.path, code, body)
		}
		for _, leak := range []string{"Secret Box", "Renamed Secret", "secret1.jpg", secretIDJSON} {
			if strings.Contains(body, leak) {
				t.Fatalf("locked %s %s leaked %q: %s", req.method, req.path, leak, body)
			}
		}
	}
	all := scrape.Visibility{IncludePrivate: true, IncludeAdult: true}
	got, err := st.ManualCollection(secretBox.ID, all)
	if err != nil || got == nil || got.Name != "Secret Box" || got.Count != 2 {
		t.Fatalf("hidden collection mutated while locked: %+v %v", got, err)
	}
	members, err := st.ManualCollectionItems(secretBox.ID)
	if err != nil || len(members) != 2 {
		t.Fatalf("hidden collection members changed while locked: %+v %v", members, err)
	}

	// Locked: removing the last visible member from a mixed collection
	// succeeds and answers 200 with an empty visible summary (not a 404).
	mixedPath := s.URL() + "api/local/collection/" + strconv.FormatInt(mixedBox.ID, 10)
	code, body := do(t, "DELETE", mixedPath+"/items/"+strconv.FormatInt(p1.ID, 10), "", hdr)
	if code != 200 {
		t.Fatalf("locked remove last visible member: %d %s, want 200", code, body)
	}
	var resp struct {
		Collection struct {
			Name      string `json:"name"`
			ItemCount int    `json:"item_count"`
		} `json:"collection"`
		Items []struct {
			Name string `json:"name"`
		} `json:"items"`
	}
	if err := json.Unmarshal([]byte(body), &resp); err != nil {
		t.Fatalf("remove response JSON: %v (%s)", err, body)
	}
	if resp.Collection.Name != "Mixed Box" || resp.Collection.ItemCount != 0 || len(resp.Items) != 0 {
		t.Fatalf("remove last visible response = %+v body=%s", resp, body)
	}
	if strings.Contains(body, "Public One") || strings.Contains(body, "Secret One") {
		t.Fatalf("remove response leaked item: %s", body)
	}

	// Unlocked: the hidden collection survived intact (and Mixed Box now
	// holds only its private member).
	b.privateUnlocked = true
	code, body = do(t, "GET", s.URL()+"api/local/collection/"+secretIDJSON, "", nil)
	if code != 200 || !strings.Contains(body, "Secret Box") || !strings.Contains(body, "Secret One") || !strings.Contains(body, "Secret Two") {
		t.Fatalf("unlocked secret collection: %d %s", code, body)
	}
	code, body = do(t, "GET", mixedPath, "", nil)
	if code != 200 || !strings.Contains(body, "Mixed Box") || !strings.Contains(body, "Secret One") || strings.Contains(body, "Public One") {
		t.Fatalf("unlocked mixed collection: %d %s", code, body)
	}
}

func TestLockedHidesPrivateGenresCertificationsAndProgress(t *testing.T) {
	fx := privateTestStore(t)
	st := fx.st
	if err := st.SetProgress(fx.sec, 20, 100); err != nil {
		t.Fatal(err)
	}
	if err := st.SetProgress(fx.pub, 30, 100); err != nil {
		t.Fatal(err)
	}
	s, b := startTest(t)
	b.local = st

	b.privateUnlocked = false
	code, body := do(t, "GET", s.URL()+"api/local/genres", "", nil)
	if code != 200 || !strings.Contains(body, "PublicGenre") || !strings.Contains(body, "AdultGenre") {
		t.Fatalf("locked genres: %d %s", code, body)
	}
	if strings.Contains(body, "SecretGenre") {
		t.Fatalf("locked genres leaked private genre: %s", body)
	}
	code, body = do(t, "GET", s.URL()+"api/local/home", "", nil)
	if code != 200 || strings.Contains(body, "SecretGenre") || strings.Contains(body, "Secret Movie") {
		t.Fatalf("locked home leaked private genre/item: %d %s", code, body)
	}
	if !strings.Contains(body, "PublicGenre") {
		t.Fatalf("locked home missing visible genre: %s", body)
	}
	code, body = do(t, "GET", s.URL()+"api/local/certifications?kind=movie", "", nil)
	if code != 200 || !strings.Contains(body, "PUBLICCERT") || !strings.Contains(body, "ADULTCERT") {
		t.Fatalf("locked certifications: %d %s", code, body)
	}
	if strings.Contains(body, "SECRETCERT") {
		t.Fatalf("locked certifications leaked private certification: %s", body)
	}
	code, body = do(t, "GET", s.URL()+"api/local/continue", "", nil)
	if code != 200 || !strings.Contains(body, "Public Movie") || strings.Contains(body, "Secret Movie") {
		t.Fatalf("locked continue leaked private progress: %d %s", code, body)
	}

	b.privateUnlocked = true
	for _, tc := range []struct {
		path, want string
	}{
		{"api/local/genres", "SecretGenre"},
		{"api/local/home", "SecretGenre"},
		{"api/local/certifications?kind=movie", "SECRETCERT"},
		{"api/local/continue", "Secret Movie"},
	} {
		code, body = do(t, "GET", s.URL()+tc.path, "", nil)
		if code != 200 || !strings.Contains(body, tc.want) {
			t.Fatalf("unlocked %s missing %q: %d %s", tc.path, tc.want, code, body)
		}
	}
}

func TestLockedHomeShelvesExcludePrivate(t *testing.T) {
	st, err := scrape.Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	lib, err := st.AddLibrary("/media/movies", "movies")
	if err != nil {
		t.Fatal(err)
	}
	items := make([]*scrape.Item, 0, 7)
	for i := 1; i <= 6; i++ {
		items = append(items, &scrape.Item{
			Key: "m:pub" + strconv.Itoa(i), Kind: scrape.KindMovie,
			Title: "Public " + strconv.Itoa(i), Year: 2000 + i,
			Paths: []string{"/p" + strconv.Itoa(i) + ".mkv"}, Genres: []string{"PublicGenre"},
			Certification: "PGCERT", Backdrop: "/b.jpg", Overview: "overview",
		})
	}
	items = append(items, &scrape.Item{
		Key: "m:secret", Kind: scrape.KindMovie, Title: "Secret Movie", Year: 2021,
		Paths: []string{"/secret.mkv"}, Genres: []string{"SecretOnlyGenre"},
		Certification: "SECRETCERT", Backdrop: "/sb.jpg", Overview: "secret overview",
	})
	if err := st.ReplaceItems(lib.ID, items); err != nil {
		t.Fatal(err)
	}
	secret, err := st.ItemByKey(scrape.KindMovie, "m:secret")
	if err != nil || secret == nil {
		t.Fatalf("secret item: %v %v", secret, err)
	}
	pub, err := st.ItemByKey(scrape.KindMovie, "m:pub1")
	if err != nil || pub == nil {
		t.Fatalf("public item: %v %v", pub, err)
	}
	if err := st.SetPrivate([]int64{secret.ID}, true); err != nil {
		t.Fatal(err)
	}
	if err := st.SetProgress(secret.ID, 10, 100); err != nil {
		t.Fatal(err)
	}
	if err := st.SetProgress(pub.ID, 20, 100); err != nil {
		t.Fatal(err)
	}

	s, b := startTest(t)
	b.local = st

	shelfTotals := func() map[string]int {
		t.Helper()
		code, body := do(t, "GET", s.URL()+"api/local/shelves", "", nil)
		if code != 200 {
			t.Fatalf("shelves: %d %s", code, body)
		}
		var out struct {
			Shelves []struct {
				Kind  string `json:"kind"`
				Total int    `json:"total"`
			} `json:"shelves"`
		}
		if err := json.Unmarshal([]byte(body), &out); err != nil {
			t.Fatalf("shelves JSON: %v (%s)", err, body)
		}
		totals := map[string]int{}
		for _, sh := range out.Shelves {
			totals[sh.Kind] = sh.Total
		}
		return totals
	}

	b.privateUnlocked = false
	if got := shelfTotals()["recent"]; got != 6 {
		t.Fatalf("locked recent shelf total = %d, want 6", got)
	}
	code, body := do(t, "GET", s.URL()+"api/local/home", "", nil)
	if code != 200 || strings.Contains(body, "Secret Movie") || strings.Contains(body, "SecretOnlyGenre") || strings.Contains(body, "secret overview") {
		t.Fatalf("locked home leaked private data: %d %s", code, body)
	}
	code, body = do(t, "GET", s.URL()+"api/local/continue", "", nil)
	if code != 200 || strings.Contains(body, "Secret Movie") || !strings.Contains(body, `"total":1`) {
		t.Fatalf("locked continue: %d %s", code, body)
	}

	b.privateUnlocked = true
	if got := shelfTotals()["recent"]; got != 7 {
		t.Fatalf("unlocked recent shelf total = %d, want 7", got)
	}
	code, body = do(t, "GET", s.URL()+"api/local/home", "", nil)
	if code != 200 || !strings.Contains(body, "Secret Movie") || !strings.Contains(body, "SecretOnlyGenre") {
		t.Fatalf("unlocked home missing private item: %d %s", code, body)
	}
	code, body = do(t, "GET", s.URL()+"api/local/continue", "", nil)
	if code != 200 || !strings.Contains(body, "Secret Movie") || !strings.Contains(body, `"total":2`) {
		t.Fatalf("unlocked continue: %d %s", code, body)
	}
}
