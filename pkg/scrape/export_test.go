package scrape

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestExportNFO(t *testing.T) {
	root := t.TempDir()
	movieDir := filepath.Join(root, "Inception (2010)")
	if err := os.MkdirAll(movieDir, 0o755); err != nil {
		t.Fatal(err)
	}
	movieFile := filepath.Join(movieDir, "Inception.2010.1080p.mkv")
	if err := os.WriteFile(movieFile, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	seriesDir := filepath.Join(root, "Show")
	if err := os.MkdirAll(filepath.Join(seriesDir, "Season 1"), 0o755); err != nil {
		t.Fatal(err)
	}
	epFile := filepath.Join(seriesDir, "Season 1", "Show.S01E02.mkv")
	if err := os.WriteFile(epFile, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	items := []*Item{
		{Kind: KindMovie, Title: "Inception", Year: 2010, Overview: "A <dream> heist", Rating: 8.4,
			Runtime: 148, Genres: []string{"科幻", "动作"}, TMDBID: 27205, State: MatchAuto,
			Paths: []string{movieFile}},
		{Kind: KindSeries, Title: "Show & Tell", Year: 2020, TMDBID: 99, State: MatchAuto,
			Genres: []string{"剧情"}, Paths: []string{seriesDir}},
		{Kind: KindEpisode, Title: "第二集", Season: 1, Episode: 2, Overview: "ep plot",
			Rating: 8, Runtime: 45, State: MatchAuto, Paths: []string{epFile}},
	}
	ex := NewExporter(ExportOptions{NFO: true})
	st := ex.Export(context.Background(), items, nil)
	if st.NFO != 3 || st.Failed != 0 {
		t.Fatalf("stats = %+v", st)
	}

	movieNFO, err := os.ReadFile(filepath.Join(movieDir, "Inception.2010.1080p.nfo"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"<movie>", "<title>Inception</title>", "<year>2010</year>",
		"<uniqueid type=\"tmdb\" default=\"true\">27205</uniqueid>", "A &lt;dream&gt; heist", "<genre>科幻</genre>"} {
		if !strings.Contains(string(movieNFO), want) {
			t.Errorf("movie nfo missing %q:\n%s", want, movieNFO)
		}
	}

	seriesNFO, err := os.ReadFile(filepath.Join(seriesDir, "tvshow.nfo"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(seriesNFO), "<tvshow>") || !strings.Contains(string(seriesNFO), "Show &amp; Tell") {
		t.Fatalf("series nfo = %s", seriesNFO)
	}

	epNFO, err := os.ReadFile(filepath.Join(seriesDir, "Season 1", "Show.S01E02.nfo"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"<episodedetails>", "<season>1</season>", "<episode>2</episode>", "<title>第二集</title>"} {
		if !strings.Contains(string(epNFO), want) {
			t.Errorf("episode nfo missing %q:\n%s", want, epNFO)
		}
	}
}

func TestExportImages(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/w500/") && !strings.HasPrefix(r.URL.Path, "/w1280/") {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/jpeg")
		w.Write([]byte("JPEG" + r.URL.Path))
	}))
	defer srv.Close()

	root := t.TempDir()
	movieFile := filepath.Join(root, "movie.mkv")
	os.WriteFile(movieFile, []byte("x"), 0o644)
	items := []*Item{{
		Kind: KindMovie, Title: "Movie", State: MatchAuto, Poster: "/p.jpg", Backdrop: "/b.jpg",
		Paths: []string{movieFile},
	}}
	ex := NewExporter(ExportOptions{Images: true, ImageBase: srv.URL})
	st := ex.Export(context.Background(), items, nil)
	if st.Images != 2 || st.Failed != 0 {
		t.Fatalf("stats = %+v", st)
	}
	// Generic file name -> folder style poster.jpg/fanart.jpg.
	for _, name := range []string{"poster.jpg", "fanart.jpg"} {
		data, err := os.ReadFile(filepath.Join(root, name))
		if err != nil || !strings.HasPrefix(string(data), "JPEG") {
			t.Fatalf("%s = %q %v", name, data, err)
		}
	}
	// Existing images are skipped on the next run.
	st = ex.Export(context.Background(), items, nil)
	if st.Skipped != 2 || st.Images != 0 {
		t.Fatalf("second run stats = %+v", st)
	}
}

func TestExportSkipsPrivateItems(t *testing.T) {
	var mu sync.Mutex
	var requests []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		requests = append(requests, r.URL.Path)
		mu.Unlock()
		w.Header().Set("Content-Type", "image/jpeg")
		_, _ = w.Write([]byte("JPEG"))
	}))
	defer srv.Close()

	root := t.TempDir()
	publicFile := filepath.Join(root, "Public.2020.mkv")
	if err := os.WriteFile(publicFile, []byte("public"), 0o644); err != nil {
		t.Fatal(err)
	}
	secretFile := filepath.Join(root, "Secret.2020.mkv")
	if err := os.WriteFile(secretFile, []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	showDir := filepath.Join(root, "PrivateShow")
	if err := os.MkdirAll(showDir, 0o755); err != nil {
		t.Fatal(err)
	}
	epFile := filepath.Join(showDir, "PrivateShow.S01E01.mkv")
	if err := os.WriteFile(epFile, []byte("ep"), 0o644); err != nil {
		t.Fatal(err)
	}

	items := []*Item{
		{Kind: KindMovie, Title: "Public Movie", State: MatchAuto,
			Poster: "/public-poster.jpg", Backdrop: "/public-backdrop.jpg", Paths: []string{publicFile}},
		{Kind: KindMovie, Title: "Secret Movie", State: MatchAuto, Private: true,
			Poster: "/secret-poster.jpg", Backdrop: "/secret-backdrop.jpg", Paths: []string{secretFile}},
		{Kind: KindSeries, Title: "Private Show", State: MatchAuto, Private: true,
			Poster: "/secret-series-poster.jpg", Backdrop: "/secret-series-backdrop.jpg", Paths: []string{showDir}},
		{Kind: KindEpisode, Title: "Private Episode", Season: 1, Episode: 1, State: MatchAuto, Private: true,
			Poster: "/secret-episode-thumb.jpg", Paths: []string{epFile}},
	}

	var currents []string
	ex := NewExporter(ExportOptions{NFO: true, Images: true, ImageBase: srv.URL})
	st := ex.Export(context.Background(), items, func(done, total int, current string) {
		currents = append(currents, current)
	})
	if st.NFO != 1 || st.Images != 2 || st.Failed != 0 {
		t.Fatalf("stats = %+v, want NFO=1 Images=2 Failed=0", st)
	}

	// Only the public item produced a sidecar and downloaded artwork.
	if _, err := os.Stat(filepath.Join(root, "Public.2020.nfo")); err != nil {
		t.Fatalf("public NFO missing: %v", err)
	}
	for _, name := range []string{"Public.2020-poster.jpg", "Public.2020-fanart.jpg"} {
		if data, err := os.ReadFile(filepath.Join(root, name)); err != nil || string(data) != "JPEG" {
			t.Fatalf("public image %s = %q %v", name, data, err)
		}
	}
	for _, p := range []string{
		filepath.Join(root, "Secret.2020.nfo"),
		filepath.Join(root, "Secret.2020-poster.jpg"),
		filepath.Join(root, "Secret.2020-fanart.jpg"),
		filepath.Join(showDir, "tvshow.nfo"),
		filepath.Join(showDir, "poster.jpg"),
		filepath.Join(showDir, "fanart.jpg"),
		filepath.Join(showDir, "PrivateShow.S01E01.nfo"),
		filepath.Join(showDir, "PrivateShow.S01E01-thumb.jpg"),
	} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Fatalf("private export wrote %s (err=%v)", p, err)
		}
	}
	// No artwork download may reference a private item's images.
	mu.Lock()
	gotRequests := append([]string(nil), requests...)
	mu.Unlock()
	if len(gotRequests) != 2 {
		t.Fatalf("image requests = %v, want exactly the 2 public images", gotRequests)
	}
	for _, req := range gotRequests {
		if strings.Contains(strings.ToLower(req), "secret") {
			t.Fatalf("private image request leaked: %s", req)
		}
	}
	if len(currents) != len(items) {
		t.Fatalf("progress callbacks = %d, want %d", len(currents), len(items))
	}
	for _, cur := range currents {
		lower := strings.ToLower(cur)
		if strings.Contains(lower, "secret") || strings.Contains(lower, "private") {
			t.Fatalf("progress leaked a private title: %q", cur)
		}
	}
}

func TestExportAbsoluteImageURLs(t *testing.T) {
	imgSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/cover.jpg", "/fanart.jpg":
			w.Header().Set("Content-Type", "image/jpeg")
			_, _ = w.Write([]byte("IMG" + r.URL.Path))
		default:
			http.NotFound(w, r)
		}
	}))
	defer imgSrv.Close()

	root := t.TempDir()
	movieFile := filepath.Join(root, "movie.mkv")
	if err := os.WriteFile(movieFile, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	items := []*Item{{
		Kind: KindMovie, Title: "Adult Film", Adult: true, State: MatchAuto,
		Poster: imgSrv.URL + "/cover.jpg", Backdrop: imgSrv.URL + "/fanart.jpg",
		Paths: []string{movieFile},
	}}
	// ImageBase points at an unreachable host: absolute URLs must be fetched
	// directly instead of being appended to the TMDB image base.
	ex := NewExporter(ExportOptions{Images: true, ImageBase: "http://127.0.0.1:1"})
	st := ex.Export(context.Background(), items, nil)
	if st.Images != 2 || st.Failed != 0 {
		t.Fatalf("absolute URL export stats = %+v, want Images=2 Failed=0", st)
	}
	for name, want := range map[string]string{
		"poster.jpg": "IMG/cover.jpg", "fanart.jpg": "IMG/fanart.jpg",
	} {
		data, err := os.ReadFile(filepath.Join(root, name))
		if err != nil || string(data) != want {
			t.Fatalf("%s = %q err=%v, want %q", name, data, err, want)
		}
	}

	// Non-http(s) schemes are rejected without creating files.
	badRoot := t.TempDir()
	badFile := filepath.Join(badRoot, "bad.mkv")
	if err := os.WriteFile(badFile, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	bad := []*Item{{
		Kind: KindMovie, Title: "Bad", Adult: true, State: MatchAuto,
		Poster: "file:///etc/passwd", Backdrop: "ftp://example.com/fan.jpg",
		Paths: []string{badFile},
	}}
	st = NewExporter(ExportOptions{Images: true, ImageBase: imgSrv.URL}).Export(context.Background(), bad, nil)
	if st.Images != 0 || st.Failed != 2 {
		t.Fatalf("invalid scheme stats = %+v, want Images=0 Failed=2", st)
	}
	for _, name := range []string{"poster.jpg", "fanart.jpg"} {
		if _, err := os.Stat(filepath.Join(badRoot, name)); !os.IsNotExist(err) {
			t.Fatalf("%s must not be written for an invalid URL scheme", name)
		}
	}
}

func TestResolveImageURL(t *testing.T) {
	got, err := resolveImageURL("/p.jpg", "w500", "https://img.example/t/p")
	if err != nil || got != "https://img.example/t/p/w500/p.jpg" {
		t.Fatalf("relative = %q err=%v", got, err)
	}
	abs := "https://cdn.example/cover.jpg?sig=1"
	if got, err := resolveImageURL(abs, "w500", "https://img.example/t/p"); err != nil || got != abs {
		t.Fatalf("absolute = %q err=%v", got, err)
	}
	for _, bad := range []string{"file:///etc/passwd", "ftp://example.com/a.jpg", "javascript:alert(1)", "http://", "https://user:pass@example.com/a.jpg"} {
		if got, err := resolveImageURL(bad, "w500", "https://img.example/t/p"); err == nil {
			t.Fatalf("resolveImageURL(%q) = %q, want error", bad, got)
		}
	}
}
