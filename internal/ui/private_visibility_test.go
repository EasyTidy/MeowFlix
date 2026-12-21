package ui

import (
	"fmt"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/EasyTidy/MeowFlix/pkg/playback"
	"github.com/EasyTidy/MeowFlix/pkg/scrape"
)

// privateTestStore opens a real temporary index with one public movie and one
// private movie. It returns the store and both item ids.
func privateTestStore(t *testing.T) (*scrape.Store, int64, int64) {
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
		{Key: "m:public", Kind: scrape.KindMovie, Title: "Public Movie", Year: 2020, Paths: []string{"/public.mkv"}},
		{Key: "m:secret", Kind: scrape.KindMovie, Title: "Secret Movie", Year: 2021, Paths: []string{"/secret.mkv"}},
	}); err != nil {
		t.Fatal(err)
	}
	pub, err := st.ItemByKey(scrape.KindMovie, "m:public")
	if err != nil || pub == nil {
		t.Fatalf("public item: %v %v", pub, err)
	}
	sec, err := st.ItemByKey(scrape.KindMovie, "m:secret")
	if err != nil || sec == nil {
		t.Fatalf("private item: %v %v", sec, err)
	}
	if err := st.SetPrivate([]int64{sec.ID}, true); err != nil {
		t.Fatal(err)
	}
	return st, pub.ID, sec.ID
}

func TestLockedHidesPrivateEverywhere(t *testing.T) {
	st, pubID, secID := privateTestStore(t)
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
	st, _, secID := privateTestStore(t)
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
			if strings.Contains(body, "Secret Movie") || strings.Contains(body, secIDJSON) {
				t.Fatalf("search leaked private item: %s", body)
			}

			code, body = do(t, "GET", s.URL()+"api/agent/candidates?source=local", "", nil)
			if code != 200 {
				t.Fatalf("candidates: %d %s", code, body)
			}
			if strings.Contains(body, "Secret Movie") || strings.Contains(body, secIDJSON) {
				t.Fatalf("candidates leaked private item: %s", body)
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
			if strings.Contains(body, "Secret Movie") || strings.Contains(body, secIDJSON) {
				t.Fatalf("taste leaked private item: %s", body)
			}

			code, body = do(t, "GET", s.URL()+"api/agent/history?source=local", "", nil)
			if code != 200 {
				t.Fatalf("history: %d %s", code, body)
			}
			if strings.Contains(body, "Secret Movie") || strings.Contains(body, secIDJSON) {
				t.Fatalf("history leaked private item: %s", body)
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

func TestAgentNowPlayingMasksPrivateWhenLocked(t *testing.T) {
	st, _, secID := privateTestStore(t)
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
			if code != 200 || !strings.Contains(body, `"playing":true`) || !strings.Contains(body, `"private":true`) {
				t.Fatalf("now_playing: %d %s", code, body)
			}
			if strings.Contains(body, "Secret") || strings.Contains(body, `"id"`) {
				t.Fatalf("now_playing leaked private item: %s", body)
			}
		})
	}
}
