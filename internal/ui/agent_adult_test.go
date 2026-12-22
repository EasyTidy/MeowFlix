package ui

import (
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/EasyTidy/MeowFlix/internal/trakt"
	"github.com/EasyTidy/MeowFlix/pkg/playback"
	"github.com/EasyTidy/MeowFlix/pkg/scrape"
)

type agentAdultFixture struct {
	st                          *scrape.Store
	pubID, adultID, privAdultID int64
}

// agentAdultTestStore opens a real temporary index with one public movie, one
// adult movie and one movie that is both adult and private.
func agentAdultTestStore(t *testing.T) agentAdultFixture {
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
		{Key: "m:pub", Kind: scrape.KindMovie, Title: "Public Movie", Year: 2020, Rating: 7.5,
			TMDBID: 1001, Genres: []string{"PublicGenre"}, Paths: []string{"/public.mkv"},
			People: []scrape.Person{{Name: "Public Person"}}},
		{Key: "m:adult", Kind: scrape.KindMovie, Title: "Adult Movie", Year: 2022, Rating: 9.8,
			TMDBID: 3003, Genres: []string{"AdultGenre"}, Paths: []string{"/adult.mkv"},
			People: []scrape.Person{{Name: "Adult Person"}}},
		{Key: "m:privadult", Kind: scrape.KindMovie, Title: "Private Adult Movie", Year: 2023, Rating: 9.9,
			TMDBID: 4004, Genres: []string{"PrivateAdultGenre"}, Paths: []string{"/privadult.mkv"},
			People: []scrape.Person{{Name: "PrivateAdult Person"}}},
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
	pubID, adultID, privAdultID := idOf("m:pub"), idOf("m:adult"), idOf("m:privadult")
	if err := st.SetAdult([]int64{adultID, privAdultID}, true); err != nil {
		t.Fatal(err)
	}
	if err := st.SetPrivate([]int64{privAdultID}, true); err != nil {
		t.Fatal(err)
	}
	// Only the public movie is watched; all three are favorites and all three
	// rate high enough to become gems when not watched.
	if err := st.SetProgress(pubID, 100, 100); err != nil {
		t.Fatal(err)
	}
	for _, id := range []int64{pubID, adultID, privAdultID} {
		if err := st.SetItemFavorite(id, true); err != nil {
			t.Fatal(err)
		}
	}
	return agentAdultFixture{st: st, pubID: pubID, adultID: adultID, privAdultID: privAdultID}
}

// assertNoAdultLeak fails when body names any adult fixture item or genre.
func assertNoAdultLeak(t *testing.T, name, body string) {
	t.Helper()
	for _, leak := range []string{"Adult Movie", "AdultGenre", "Adult Person", "PrivateAdult", `"adult":true`} {
		if strings.Contains(body, leak) {
			t.Fatalf("%s leaked %q: %s", name, leak, body)
		}
	}
}

func TestAgentHidesAdultByDefault(t *testing.T) {
	fx := agentAdultTestStore(t)
	pubIDStr := strconv.FormatInt(fx.pubID, 10)
	adultIDStr := strconv.FormatInt(fx.adultID, 10)
	privIDStr := strconv.FormatInt(fx.privAdultID, 10)
	hdr := map[string]string{"Content-Type": "application/json"}

	for _, unlocked := range []bool{false, true} {
		t.Run(fmt.Sprintf("unlocked=%v", unlocked), func(t *testing.T) {
			s, b := startTest(t)
			b.local = fx.st
			b.playbackOn = true
			b.privateUnlocked = unlocked // unlocking the UI never relaxes the agent
			b.traktHist = []trakt.HistoryItem{
				{Type: "movie", MovieTMDB: 1001, Title: "Trakt Public"},
				{Type: "movie", MovieTMDB: 3003, Title: "Trakt Adult"},
				{Type: "movie", MovieTMDB: 4004, Title: "Trakt Private Adult"},
			}
			if b.AgentIncludeAdult() {
				t.Fatal("fakeBackend.AgentIncludeAdult must default to false")
			}

			// search & candidates: adult items are absent.
			code, body := do(t, "GET", s.URL()+"api/agent/search?search=Adult", "", nil)
			if code != 200 || !strings.Contains(body, `"total":0`) {
				t.Fatalf("search: %d %s, want total 0", code, body)
			}
			assertNoAdultLeak(t, "search", body)

			code, body = do(t, "GET", s.URL()+"api/agent/candidates?source=local&watched=all", "", nil)
			if code != 200 || !strings.Contains(body, "Public Movie") || !strings.Contains(body, `"total":1`) {
				t.Fatalf("candidates: %d %s, want only Public Movie", code, body)
			}
			assertNoAdultLeak(t, "candidates", body)

			// overview: counts and genres only cover the public movie.
			code, body = do(t, "GET", s.URL()+"api/agent/overview", "", nil)
			if code != 200 {
				t.Fatalf("overview: %d %s", code, body)
			}
			var ov struct {
				Local struct {
					Counts map[string]int `json:"counts"`
					Genres []struct {
						Name  string `json:"name"`
						Count int    `json:"count"`
					} `json:"genres"`
				} `json:"local"`
			}
			if err := json.Unmarshal([]byte(body), &ov); err != nil {
				t.Fatalf("overview JSON: %v (%s)", err, body)
			}
			if ov.Local.Counts["movie"] != 1 || len(ov.Local.Counts) != 1 {
				t.Fatalf("overview counts = %v, want only the 1 public movie", ov.Local.Counts)
			}
			if len(ov.Local.Genres) != 1 || ov.Local.Genres[0].Name != "PublicGenre" || ov.Local.Genres[0].Count != 1 {
				t.Fatalf("overview genres = %+v, want only PublicGenre", ov.Local.Genres)
			}
			assertNoAdultLeak(t, "overview", body)

			// history: Trakt entries stay, but adult ones never align with a
			// local item.
			code, body = do(t, "GET", s.URL()+"api/agent/history?source=local", "", nil)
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
			byTitle := map[string]struct {
				inLib      bool
				source, id string
			}{}
			for _, it := range hist.Items {
				byTitle[it.Title] = struct {
					inLib      bool
					source, id string
				}{it.InLibrary, it.Source, it.ID}
			}
			if got := byTitle["Trakt Public"]; !got.inLib || got.source != "local" || got.id != pubIDStr {
				t.Fatalf("history public entry = %+v, want in_library local %s: %s", got, pubIDStr, body)
			}
			for _, title := range []string{"Trakt Adult", "Trakt Private Adult"} {
				got, ok := byTitle[title]
				if !ok {
					t.Fatalf("history missing %q: %s", title, body)
				}
				if got.inLib || got.source != "" || got.id != "" {
					t.Fatalf("history %q aligned with hidden item: %+v (%s)", title, got, body)
				}
			}
			for _, leak := range []string{"Adult Movie", "PrivateAdult", `"id":"` + adultIDStr + `"`, `"id":"` + privIDStr + `"`} {
				if strings.Contains(body, leak) {
					t.Fatalf("history leaked %q: %s", leak, body)
				}
			}

			// taste: watched/favorites/genres/gems exclude adult items.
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
				t.Fatalf("taste gems leaked hidden unwatched items: %s", body)
			}
			assertNoAdultLeak(t, "taste", body)

			// item detail: adult (and private-adult) items are not found.
			for _, tc := range []struct {
				name, id string
			}{
				{"adult", adultIDStr},
				{"private adult", privIDStr},
			} {
				code, body = do(t, "GET", s.URL()+"api/agent/item?source=local&id="+tc.id, "", nil)
				if code != http.StatusNotFound || !strings.Contains(body, `"code":"not_found"`) {
					t.Fatalf("item %s: %d %s, want 404 not_found", tc.name, code, body)
				}
				assertNoAdultLeak(t, "item "+tc.name, body)
			}

			// play: refused without starting playback.
			for _, tc := range []struct {
				name, id string
			}{
				{"adult", adultIDStr},
				{"private adult", privIDStr},
			} {
				b.localPlayed = nil
				code, body = do(t, "POST", s.URL()+"api/agent/play", `{"source":"local","id":"`+tc.id+`"}`, hdr)
				if code != http.StatusBadRequest && code != http.StatusNotFound {
					t.Fatalf("play %s: %d %s, want 400 or 404", tc.name, code, body)
				}
				if !strings.Contains(body, `"code":"not_playable"`) && !strings.Contains(body, `"code":"not_found"`) {
					t.Fatalf("play %s code: %s, want not_playable/not_found", tc.name, body)
				}
				if len(b.localPlayed) != 0 {
					t.Fatalf("play %s started hidden item: %v", tc.name, b.localPlayed)
				}
				assertNoAdultLeak(t, "play "+tc.name, body)
			}

			// now_playing: an adult local session stays masked by default.
			b.localNow = &playback.NowPlaying{ItemID: adultIDStr, Title: "Adult Movie", Position: 5, Duration: 60}
			code, body = do(t, "GET", s.URL()+"api/agent/now_playing", "", nil)
			if code != 200 {
				t.Fatalf("now_playing: %d %s", code, body)
			}
			assertMaskedNowPlaying(t, body)
			assertNoAdultLeak(t, "now_playing", body)
		})
	}
}

func TestAgentIncludeAdultToggle(t *testing.T) {
	fx := agentAdultTestStore(t)
	pubIDStr := strconv.FormatInt(fx.pubID, 10)
	adultIDStr := strconv.FormatInt(fx.adultID, 10)
	privIDStr := strconv.FormatInt(fx.privAdultID, 10)
	hdr := map[string]string{"Content-Type": "application/json"}

	s, b := startTest(t)
	b.local = fx.st
	b.includeAdult = true
	b.privateUnlocked = true // still cannot reveal private adult items
	b.playbackOn = true
	b.traktHist = []trakt.HistoryItem{
		{Type: "movie", MovieTMDB: 1001, Title: "Trakt Public"},
		{Type: "movie", MovieTMDB: 3003, Title: "Trakt Adult"},
		{Type: "movie", MovieTMDB: 4004, Title: "Trakt Private Adult"},
	}

	// search: the adult movie is listed and tagged adult, the private adult one
	// stays hidden.
	code, body := do(t, "GET", s.URL()+"api/agent/search?search=Adult", "", nil)
	if code != 200 || !strings.Contains(body, "Adult Movie") || !strings.Contains(body, `"adult":true`) {
		t.Fatalf("search: %d %s, want Adult Movie with adult:true", code, body)
	}
	for _, leak := range []string{"Private Adult Movie", "PrivateAdult"} {
		if strings.Contains(body, leak) {
			t.Fatalf("search leaked %q: %s", leak, body)
		}
	}

	// candidates: both visible movies appear; only the adult one carries the
	// adult flag.
	code, body = do(t, "GET", s.URL()+"api/agent/candidates?source=local&watched=all", "", nil)
	if code != 200 || !strings.Contains(body, `"total":2`) || !strings.Contains(body, `"adult":true`) {
		t.Fatalf("candidates: %d %s, want 2 items with adult:true", code, body)
	}
	var list struct {
		Items []struct {
			ID    string `json:"id"`
			Title string `json:"title"`
			Adult bool   `json:"adult"`
		} `json:"items"`
	}
	if err := json.Unmarshal([]byte(body), &list); err != nil {
		t.Fatalf("candidates JSON: %v (%s)", err, body)
	}
	seen := map[string]bool{}
	for _, it := range list.Items {
		seen[it.ID] = true
		switch it.ID {
		case pubIDStr:
			if it.Adult {
				t.Fatalf("public item marked adult: %s", body)
			}
		case adultIDStr:
			if !it.Adult {
				t.Fatalf("adult item not marked adult: %s", body)
			}
		default:
			t.Fatalf("unexpected candidate %+v (private adult must stay hidden): %s", it, body)
		}
	}
	if !seen[pubIDStr] || !seen[adultIDStr] {
		t.Fatalf("candidates missing visible items: %s", body)
	}
	if strings.Contains(body, "PrivateAdult") || strings.Contains(body, "Private Adult Movie") {
		t.Fatalf("candidates leaked private adult item: %s", body)
	}

	// item detail: adult visible with adult:true; private adult is 404.
	code, body = do(t, "GET", s.URL()+"api/agent/item?source=local&id="+adultIDStr, "", nil)
	if code != 200 || !strings.Contains(body, "Adult Movie") || !strings.Contains(body, `"adult":true`) {
		t.Fatalf("adult item: %d %s, want 200 with adult:true", code, body)
	}
	code, body = do(t, "GET", s.URL()+"api/agent/item?source=local&id="+privIDStr, "", nil)
	if code != http.StatusNotFound || !strings.Contains(body, `"code":"not_found"`) || strings.Contains(body, "PrivateAdult") || strings.Contains(body, "Private Adult Movie") {
		t.Fatalf("private adult item: %d %s, want 404 not_found without leaks", code, body)
	}

	// overview: counts and genres now include the non-private adult movie.
	code, body = do(t, "GET", s.URL()+"api/agent/overview", "", nil)
	if code != 200 {
		t.Fatalf("overview: %d %s", code, body)
	}
	var ov struct {
		Local struct {
			Counts map[string]int `json:"counts"`
			Genres []struct {
				Name  string `json:"name"`
				Count int    `json:"count"`
			} `json:"genres"`
		} `json:"local"`
	}
	if err := json.Unmarshal([]byte(body), &ov); err != nil {
		t.Fatalf("overview JSON: %v (%s)", err, body)
	}
	if ov.Local.Counts["movie"] != 2 || len(ov.Local.Counts) != 1 {
		t.Fatalf("overview counts = %v, want 2 movies", ov.Local.Counts)
	}
	genres := map[string]int{}
	for _, g := range ov.Local.Genres {
		genres[g.Name] = g.Count
	}
	if genres["PublicGenre"] != 1 || genres["AdultGenre"] != 1 || len(genres) != 2 {
		t.Fatalf("overview genres = %v, want PublicGenre + AdultGenre only", genres)
	}
	if strings.Contains(body, "PrivateAdult") {
		t.Fatalf("overview leaked private adult genre: %s", body)
	}

	// history: the adult Trakt entry now aligns with local; private adult never.
	code, body = do(t, "GET", s.URL()+"api/agent/history?source=local", "", nil)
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
	byTitle := map[string]struct {
		inLib      bool
		source, id string
	}{}
	for _, it := range hist.Items {
		byTitle[it.Title] = struct {
			inLib      bool
			source, id string
		}{it.InLibrary, it.Source, it.ID}
	}
	if got := byTitle["Trakt Adult"]; !got.inLib || got.source != "local" || got.id != adultIDStr {
		t.Fatalf("history adult entry = %+v, want in_library local %s: %s", got, adultIDStr, body)
	}
	if got := byTitle["Trakt Private Adult"]; got.inLib || got.source != "" || got.id != "" {
		t.Fatalf("history private adult aligned: %+v (%s)", got, body)
	}
	if strings.Contains(body, "PrivateAdult") || strings.Contains(body, `"id":"`+privIDStr+`"`) {
		t.Fatalf("history leaked private adult item: %s", body)
	}

	// taste: the adult movie contributes a favorite, its genre and a gem; the
	// private adult movie contributes nothing. Trakt is cleared so the counts
	// only reflect the local library sample.
	b.traktHist = nil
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
	if profile.WatchedCount != 2 || profile.FavoriteCount != 2 {
		t.Fatalf("taste watched/favorites = %d/%d, want 2/2: %s",
			profile.WatchedCount, profile.FavoriteCount, body)
	}
	genres = map[string]int{}
	for _, g := range profile.Genres {
		genres[g.Name] = g.Count
	}
	if genres["PublicGenre"] != 1 || genres["AdultGenre"] != 1 || len(genres) != 2 {
		t.Fatalf("taste genres = %v, want PublicGenre + AdultGenre only", genres)
	}
	if len(profile.GemsUnwatched) != 1 || profile.GemsUnwatched[0].Title != "Adult Movie" {
		t.Fatalf("taste gems = %+v, want only Adult Movie: %s", profile.GemsUnwatched, body)
	}
	for _, leak := range []string{"PrivateAdult", "Private Adult Movie", "Private Adult Person"} {
		if strings.Contains(body, leak) {
			t.Fatalf("taste leaked %q: %s", leak, body)
		}
	}

	// play: the visible adult movie can be played.
	b.localPlayed = nil
	code, body = do(t, "POST", s.URL()+"api/agent/play", `{"source":"local","id":"`+adultIDStr+`"}`, hdr)
	if code != 200 || len(b.localPlayed) != 1 || b.localPlayed[0] != fx.adultID {
		t.Fatalf("adult play: %d %s played=%v, want [%d]", code, body, b.localPlayed, fx.adultID)
	}
	// The private adult movie is still refused.
	b.localNow = nil
	b.localPlayed = nil
	code, body = do(t, "POST", s.URL()+"api/agent/play", `{"source":"local","id":"`+privIDStr+`"}`, hdr)
	if code != http.StatusBadRequest && code != http.StatusNotFound {
		t.Fatalf("private adult play: %d %s, want 400 or 404", code, body)
	}
	if len(b.localPlayed) != 0 {
		t.Fatalf("private adult play started playback: %v", b.localPlayed)
	}
	if strings.Contains(body, "PrivateAdult") || strings.Contains(body, "Private Adult Movie") {
		t.Fatalf("private adult play leaked item: %s", body)
	}

	// now_playing: a non-private adult session is described; a private adult
	// session stays masked even with include_adult=true and UI unlocked.
	b.localNow = &playback.NowPlaying{ItemID: adultIDStr, Title: "Adult Movie", Position: 5, Duration: 60}
	code, body = do(t, "GET", s.URL()+"api/agent/now_playing", "", nil)
	if code != 200 || !strings.Contains(body, "Adult Movie") || !strings.Contains(body, `"id":"`+adultIDStr+`"`) || strings.Contains(body, `"private"`) {
		t.Fatalf("adult now_playing: %d %s, want described session", code, body)
	}
	b.localNow = &playback.NowPlaying{ItemID: privIDStr, Title: "Private Adult Movie", Position: 5, Duration: 60}
	code, body = do(t, "GET", s.URL()+"api/agent/now_playing", "", nil)
	if code != 200 {
		t.Fatalf("private adult now_playing: %d %s", code, body)
	}
	assertMaskedNowPlaying(t, body)
	if strings.Contains(body, "PrivateAdult") || strings.Contains(body, "Private Adult Movie") || strings.Contains(body, privIDStr) {
		t.Fatalf("now_playing leaked private adult item: %s", body)
	}
}
