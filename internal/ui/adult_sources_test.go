package ui

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/EasyTidy/MeowFlix/pkg/scrape"
)

// adultSourcesBackend serves the media-source routes from a real store, so the
// JSON `adult` flag goes through the same SQL that production uses.
type adultSourcesBackend struct {
	*fakeBackend
	st *scrape.Store
}

func (b *adultSourcesBackend) MediaSources() ([]scrape.MediaSourceRow, error) {
	return b.st.MediaSources()
}

func (b *adultSourcesBackend) SaveMediaSource(row scrape.MediaSourceRow) (int64, error) {
	return b.st.SaveMediaSource(row)
}

// TestSourceAdultFlagRoundTrip covers the HTTP side of the source adult flag:
// POST/PUT carry `adult`, GET returns it when true, and a whole-row save that
// omits the boolean clears it (the settings page must send it every time).
func TestSourceAdultFlagRoundTrip(t *testing.T) {
	st, err := scrape.Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })

	b := &adultSourcesBackend{
		fakeBackend: &fakeBackend{path: filepath.Join(t.TempDir(), "meowflix.yaml")},
		st:          st,
	}
	s, err := Start("127.0.0.1:0", b, NewAuth(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	jar, _ := cookiejar.New(nil)
	client = &http.Client{Jar: jar}
	if code, _ := do(t, "GET", s.LoginURL(), "", nil); code != 200 {
		t.Fatalf("login: %d", code)
	}
	hdr := map[string]string{"Content-Type": "application/json"}

	code, body := do(t, "POST", s.URL()+"api/local/sources",
		`{"kind":"local","name":"Adult","config_json":"{\"root\":\"/adult\"}","enabled":true,"adult":true}`, hdr)
	if code != 200 {
		t.Fatalf("create: %d %s", code, body)
	}
	var created struct {
		ID int64 `json:"id"`
	}
	if err := json.Unmarshal([]byte(body), &created); err != nil || created.ID <= 0 {
		t.Fatalf("create body = %s err=%v", body, err)
	}
	base := s.URL() + "api/local/sources/" + strconv.FormatInt(created.ID, 10)

	code, body = do(t, "GET", s.URL()+"api/local/sources", "", nil)
	if code != 200 || !strings.Contains(body, `"adult":true`) {
		t.Fatalf("list after create: %d %s, want adult:true", code, body)
	}

	// An edit that sends adult:true back keeps the flag.
	code, body = do(t, "PUT", base,
		`{"kind":"local","name":"Adult 2","config_json":"{\"root\":\"/adult\"}","enabled":true,"adult":true}`, hdr)
	if code != 200 {
		t.Fatalf("update: %d %s", code, body)
	}
	code, body = do(t, "GET", s.URL()+"api/local/sources", "", nil)
	if !strings.Contains(body, `"adult":true`) || !strings.Contains(body, `"name":"Adult 2"`) {
		t.Fatalf("list after update: %d %s, want adult:true and name Adult 2", code, body)
	}

	// Omitting adult clears the flag: the row is overwritten, which is why the
	// settings page must send the boolean explicitly on every save.
	code, body = do(t, "PUT", base,
		`{"kind":"local","name":"Adult 2","config_json":"{\"root\":\"/adult\"}","enabled":true}`, hdr)
	if code != 200 {
		t.Fatalf("update without adult: %d %s", code, body)
	}
	row, err := st.MediaSource(created.ID)
	if err != nil || row == nil {
		t.Fatalf("store read: row=%v err=%v", row, err)
	}
	if row.Adult {
		t.Fatal("omitting adult must clear the flag on a whole-row save")
	}
	code, body = do(t, "GET", s.URL()+"api/local/sources", "", nil)
	if code != 200 || strings.Contains(body, `"adult":true`) {
		t.Fatalf("list after clearing adult: %d %s", code, body)
	}
}
