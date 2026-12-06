package scrape

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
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
