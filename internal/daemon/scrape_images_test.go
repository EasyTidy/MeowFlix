package daemon

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/EasyTidy/MeowFlix/internal/config"
	"github.com/EasyTidy/MeowFlix/internal/i18n"
	"github.com/EasyTidy/MeowFlix/pkg/scrape"
)

func imageTestDaemon(t *testing.T, apiBase string) (*Daemon, *scrape.Store, *scrape.Library) {
	t.Helper()
	st, err := scrape.Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	lib, err := st.AddLibrary("/media/tv", "tv")
	if err != nil {
		t.Fatal(err)
	}
	d := &Daemon{}
	d.local.Store(st)
	d.scrapeCfg.Store(config.ScrapeConfig{
		TMDB:  config.TMDBConfig{APIKey: "k", APIBase: apiBase, Language: "zh-CN"},
		Proxy: config.ProxyConfig{Mode: "none"},
	})
	return d, st, lib
}

func TestLocalItemImagesEpisodeStills(t *testing.T) {
	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		w.Write([]byte(`{"stills":[{"file_path":"/current.jpg"},{"file_path":"/other.jpg"}]}`))
	}))
	defer srv.Close()
	d, st, lib := imageTestDaemon(t, srv.URL)
	if err := st.ReplaceItems(lib.ID, []*scrape.Item{
		{Key: "s:show", Kind: scrape.KindSeries, Title: "Show", SeriesKey: "s:show", TMDBID: 42, Paths: []string{"/media/tv/show"}},
		{Key: "e:s:show:1:3", Kind: scrape.KindEpisode, Title: "E3", SeriesKey: "s:show", Season: 1, Episode: 3, Poster: "/current.jpg", Paths: []string{"/media/tv/show/e3.mkv"}},
	}); err != nil {
		t.Fatal(err)
	}
	ep, err := st.ItemByKey(scrape.KindEpisode, "e:s:show:1:3")
	if err != nil || ep == nil {
		t.Fatalf("episode = %+v err=%v", ep, err)
	}
	posters, backdrops, err := d.LocalItemImages(context.Background(), ep.ID)
	if err != nil {
		t.Fatal(err)
	}
	if gotPath != "/tv/42/season/1/episode/3/images" {
		t.Fatalf("TMDB path = %q", gotPath)
	}
	if strings.Join(posters, ",") != "/current.jpg,/other.jpg" || len(backdrops) != 0 {
		t.Fatalf("posters=%v backdrops=%v", posters, backdrops)
	}
}

func TestLocalItemImagesEpisodeRequiresMatchedSeries(t *testing.T) {
	d, st, lib := imageTestDaemon(t, "http://127.0.0.1:1")
	if err := st.ReplaceItems(lib.ID, []*scrape.Item{
		{Key: "s:show", Kind: scrape.KindSeries, Title: "Show", SeriesKey: "s:show", Paths: []string{"/media/tv/show"}},
		{Key: "e:s:show:1:3", Kind: scrape.KindEpisode, Title: "E3", SeriesKey: "s:show", Season: 1, Episode: 3, Paths: []string{"/media/tv/show/e3.mkv"}},
	}); err != nil {
		t.Fatal(err)
	}
	ep, err := st.ItemByKey(scrape.KindEpisode, "e:s:show:1:3")
	if err != nil || ep == nil {
		t.Fatalf("episode = %+v err=%v", ep, err)
	}
	_, _, err = d.LocalItemImages(context.Background(), ep.ID)
	if err == nil {
		t.Fatal("unmatched series must not list episode stills")
	}
	if got := i18n.ErrorIn(err, "zh"); !strings.Contains(got, "无法获取 TMDB 图像") {
		t.Fatalf("error = %q", got)
	}
}
