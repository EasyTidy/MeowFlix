package ui

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"testing"

	"github.com/EasyTidy/MeowFlix/pkg/scrape"
)

func playlistTestServer(t *testing.T) (*Server, *fakeBackend, []scrape.Item) {
	t.Helper()
	st, err := scrape.Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	lib, _ := st.AddLibrary("/media/movies", "movies")
	if err := st.ReplaceItems(lib.ID, []*scrape.Item{
		{Key: "m:1", Kind: scrape.KindMovie, Title: "A", Paths: []string{"/a.mkv"}},
		{Key: "m:2", Kind: scrape.KindMovie, Title: "B", Paths: []string{"/b.mkv"}},
	}); err != nil {
		t.Fatal(err)
	}
	items, _, _ := st.ListItems(scrape.Query{Kind: scrape.KindMovie, Sort: scrape.SortTitle})
	s, b := startTest(t)
	b.local = st
	return s, b, items
}

func TestPlaylistHTTPLifecycle(t *testing.T) {
	s, _, items := playlistTestServer(t)
	hdr := map[string]string{"Content-Type": "application/json"}

	code, body := do(t, "POST", s.URL()+"api/local/playlists", `{"name":"  Watch later  "}`, hdr)
	if code != http.StatusOK {
		t.Fatalf("create: %d %s", code, body)
	}
	var created struct {
		Playlist scrape.Playlist `json:"playlist"`
	}
	if err := json.Unmarshal([]byte(body), &created); err != nil {
		t.Fatal(err)
	}
	if created.Playlist.ID == 0 || created.Playlist.Name != "Watch later" {
		t.Fatalf("created = %+v", created.Playlist)
	}
	pid := created.Playlist.ID

	code, body = do(t, "POST", s.URL()+"api/local/playlists", `{"name":"  "}`, hdr)
	if code != http.StatusBadRequest {
		t.Fatalf("blank name: %d %s", code, body)
	}

	for _, id := range []int64{items[1].ID, items[0].ID} {
		req := `{"item_id":` + strconvInt(id) + `}`
		code, body = do(t, "POST", s.URL()+"api/local/playlists/"+strconvInt(pid)+"/items", req, hdr)
		if code != http.StatusOK {
			t.Fatalf("add %d: %d %s", id, code, body)
		}
	}
	code, body = do(t, "GET", s.URL()+"api/local/playlists/"+strconvInt(pid), "", nil)
	if code != http.StatusOK {
		t.Fatalf("get: %d %s", code, body)
	}
	var detail struct {
		Playlist scrape.Playlist `json:"playlist"`
		Items    []localItem     `json:"items"`
	}
	if err := json.Unmarshal([]byte(body), &detail); err != nil {
		t.Fatal(err)
	}
	if detail.Playlist.Count != 2 || len(detail.Items) != 2 || detail.Items[0].ID != items[1].ID || detail.Items[1].ID != items[0].ID {
		t.Fatalf("detail = %s", body)
	}

	order := `{"item_ids":[` + strconvInt(items[0].ID) + `,` + strconvInt(items[1].ID) + `]}`
	code, body = do(t, "PUT", s.URL()+"api/local/playlists/"+strconvInt(pid)+"/order", order, hdr)
	if code != http.StatusOK {
		t.Fatalf("reorder: %d %s", code, body)
	}
	_, body = do(t, "GET", s.URL()+"api/local/playlists/"+strconvInt(pid), "", nil)
	json.Unmarshal([]byte(body), &detail)
	if detail.Items[0].ID != items[0].ID {
		t.Fatalf("reorder not saved: %s", body)
	}
	code, _ = do(t, "PUT", s.URL()+"api/local/playlists/"+strconvInt(pid)+"/order", `{"item_ids":[`+strconvInt(items[0].ID)+`]}`, hdr)
	if code != http.StatusBadRequest {
		t.Fatalf("bad order status = %d", code)
	}

	code, body = do(t, "DELETE", s.URL()+"api/local/playlists/"+strconvInt(pid)+"/items/"+strconvInt(items[0].ID), "", nil)
	if code != http.StatusOK {
		t.Fatalf("remove item: %d %s", code, body)
	}
	code, body = do(t, "PUT", s.URL()+"api/local/playlists/"+strconvInt(pid), `{"name":"Renamed"}`, hdr)
	if code != http.StatusOK {
		t.Fatalf("rename: %d %s", code, body)
	}
	code, body = do(t, "GET", s.URL()+"api/local/playlists", "", nil)
	if code != http.StatusOK || !contains(body, `"name":"Renamed"`) {
		t.Fatalf("list: %d %s", code, body)
	}
	code, body = do(t, "DELETE", s.URL()+"api/local/playlists/"+strconvInt(pid), "", nil)
	if code != http.StatusOK {
		t.Fatalf("delete: %d %s", code, body)
	}
	code, _ = do(t, "GET", s.URL()+"api/local/playlists/"+strconvInt(pid), "", nil)
	if code != http.StatusNotFound {
		t.Fatalf("deleted playlist status = %d", code)
	}
}

func strconvInt(v int64) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
