package daemon

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/EasyTidy/MeowFlix/internal/config"
	"github.com/EasyTidy/MeowFlix/internal/ui"
	"github.com/EasyTidy/MeowFlix/pkg/scrape"
)

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

type adultTestServer struct {
	srv *httptest.Server
}

func newAdultTestServer(t *testing.T) *adultTestServer {
	t.Helper()
	s := &adultTestServer{}
	s.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/movies/search":
			if got := r.URL.Query().Get("q"); got != "ABC-123" {
				t.Errorf("search q = %q, want ABC-123", got)
			}
			fmt.Fprint(w, `{"data":[{"provider":"PROV","id":"one","number":"ABC-123","title":"Example Release"}]}`)
		case "/v1/movies/PROV/one":
			fmt.Fprintf(w, `{
				"provider":"PROV","id":"one","number":"ABC-123",
				"title":"Scraped Adult Title","outline":"Scraped outline",
				"release_date":"2021-05-01","rating":8.5,
				"studio":"Maker Studio",
				"cover":%q,
				"backdrop":%q
			}`, s.srv.URL+"/cover.jpg", s.srv.URL+"/fanart.jpg")
		case "/cover.jpg":
			w.Header().Set("Content-Type", "image/jpeg")
			_, _ = w.Write([]byte("COVER"))
		case "/fanart.jpg":
			w.Header().Set("Content-Type", "image/jpeg")
			_, _ = w.Write([]byte("FANART"))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(s.srv.Close)
	return s
}

func TestAdultOptionsFromConfig(t *testing.T) {
	c := config.Default()
	c.Scrape.TMDB = config.TMDBConfig{
		APIKey: "tmdb-secret", APIBase: "https://tmdb.example/3",
		ImageBase: "https://img.example/t/p", Language: "en-US",
	}
	c.Scrape.Proxy = config.ProxyConfig{Mode: "http", URL: "http://127.0.0.1:7890"}

	// Disabled or provider-less config yields nil options.
	if got := adultOptionsFromConfig(c.Scrape); got != nil {
		t.Fatalf("disabled adult options = %+v, want nil", got)
	}
	c.Scrape.Adult.Enabled = true
	if got := adultOptionsFromConfig(c.Scrape); got != nil {
		t.Fatalf("provider-less adult options = %+v, want nil", got)
	}

	// The tmdb provider falls back to scrape.tmdb.* settings.
	c.Scrape.Adult.Provider = "tmdb"
	c.Scrape.Adult.Language = ""
	c.Scrape.Adult.TimeoutSeconds = 15
	c.Scrape.Adult.Concurrency = 2
	got := adultOptionsFromConfig(c.Scrape)
	if got == nil {
		t.Fatal("tmdb adult options = nil")
	}
	if !got.Enabled || got.Provider != "tmdb" || got.APIKey != "tmdb-secret" ||
		got.APIBase != "https://tmdb.example/3" || got.ImageBase != "https://img.example/t/p" ||
		got.Language != "en-US" || got.Timeout != 15*time.Second || got.Concurrency != 2 ||
		got.Proxy.Mode != "http" || got.Proxy.URL != "http://127.0.0.1:7890" {
		t.Fatalf("tmdb adult options = %+v", got)
	}

	// Custom/metatube keep their own settings (including the template) and
	// never inherit the TMDB API key.
	c.Scrape.Adult = config.ScrapeAdultConfig{
		Enabled: true, Provider: "custom", APIBase: "https://meta.example",
		APIKey: "", Language: "", Providers: []string{"p1"},
		Sites: map[string]string{"site1": "https://s1.example"}, Template: `{"search":{}}`,
		TimeoutSeconds: 20, Concurrency: 2,
	}
	got = adultOptionsFromConfig(c.Scrape)
	if got == nil {
		t.Fatal("custom adult options = nil")
	}
	if got.Provider != "custom" || got.APIBase != "https://meta.example" || got.APIKey != "" ||
		got.Template != `{"search":{}}` || got.Sites["site1"] != "https://s1.example" ||
		len(got.Providers) != 1 || got.Timeout != 20*time.Second || got.Concurrency != 2 ||
		got.Language != "en-US" || got.Proxy.Mode != "http" || got.Proxy.URL != "http://127.0.0.1:7890" {
		t.Fatalf("custom adult options = %+v", got)
	}
}

func TestMergeScrapeSettingsSeedsAdultRoot(t *testing.T) {
	st, err := scrape.Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	d := &Daemon{log: discardLogger()}
	adultRoot := filepath.Join(t.TempDir(), "adult")
	normalRoot := filepath.Join(t.TempDir(), "normal")
	c := config.Default().Scrape
	c.Roots = []config.ScrapeRoot{
		{Path: adultRoot, Kind: "movies", Adult: true},
		{Path: normalRoot, Kind: "movies"},
	}
	merged := d.mergeScrapeSettings(st, c)
	libs, err := st.Libraries()
	if err != nil || len(libs) != 2 {
		t.Fatalf("libraries = %+v err=%v", libs, err)
	}
	for _, l := range libs {
		want := filepath.Clean(l.Root) == filepath.Clean(adultRoot)
		if l.Adult != want {
			t.Fatalf("library %q adult = %v, want %v", l.Root, l.Adult, want)
		}
	}
	for _, r := range merged.Roots {
		want := filepath.Clean(r.Path) == filepath.Clean(adultRoot)
		if r.Adult != want {
			t.Fatalf("merged root %q adult = %v, want %v", r.Path, r.Adult, want)
		}
	}

	// A library that already existed (adult flag false in SQLite) still gets
	// the config root's adult flag in the merged root list.
	st2, err := scrape.Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st2.Close()
	if _, err := st2.AddLibraryFull("adult", adultRoot, "movies"); err != nil {
		t.Fatal(err)
	}
	d2 := &Daemon{log: discardLogger()}
	merged2 := d2.mergeScrapeSettings(st2, c)
	if len(merged2.Roots) != 1 || !merged2.Roots[0].Adult {
		t.Fatalf("existing library merged roots = %+v, want adult=true from config", merged2.Roots)
	}
}

func TestScrapeStartWiresAdultRoot(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "ABC-123.mkv"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	st, err := scrape.Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	d := &Daemon{log: discardLogger()}
	d.local.Store(st)
	d.scrapeCfg.Store(config.ScrapeConfig{
		Enabled:  true,
		TMDB:     config.TMDBConfig{ImageBase: config.DefaultTMDBImages},
		Roots:    []config.ScrapeRoot{{Path: root, Kind: "movies", Adult: true}},
		ReuseNFO: true,
		Proxy:    config.ProxyConfig{Mode: "none"},
	})
	if err := d.ScrapeStart(""); err != nil {
		t.Fatal(err)
	}
	if !waitUntil(t, 5*time.Second, func() bool { return !d.ScrapeStatus().Running }) {
		t.Fatal("scrape did not finish")
	}
	items, _, err := st.ListItems(scrape.Query{Kind: scrape.KindMovie, Visibility: scrape.Visibility{IncludePrivate: true, IncludeAdult: true}})
	if err != nil || len(items) != 1 {
		t.Fatalf("items = %+v err=%v", items, err)
	}
	if !items[0].Adult {
		t.Fatalf("item Adult = false, want true from scrape.roots[].adult: %+v", items[0])
	}
	if _, adult, err := st.ItemFlags(items[0].ID); err != nil || !adult {
		t.Fatalf("item flags adult = %v err=%v, want true", adult, err)
	}
}

func TestManualAdultScrape(t *testing.T) {
	srv := newAdultTestServer(t)
	root := t.TempDir()
	media := filepath.Join(root, "ABC-123.mkv")
	if err := os.WriteFile(media, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	st, err := scrape.Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	lib, err := st.AddLibrary(root, "movies")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.ReplaceItems(lib.ID, []*scrape.Item{{
		Key: "m:abc", Kind: scrape.KindMovie, Title: "ABC-123", Adult: true,
		Paths: []string{media}, State: scrape.MatchUnmatched,
	}}); err != nil {
		t.Fatal(err)
	}
	it, err := st.ItemByKey(scrape.KindMovie, "m:abc")
	if err != nil || it == nil {
		t.Fatalf("item = %+v err=%v", it, err)
	}

	d := &Daemon{log: discardLogger()}
	d.local.Store(st)
	d.scrapeCfg.Store(config.ScrapeConfig{
		Enabled: true,
		TMDB:    config.TMDBConfig{ImageBase: config.DefaultTMDBImages},
		Adult:   config.ScrapeAdultConfig{Enabled: false, Provider: "metatube", APIBase: srv.srv.URL, TimeoutSeconds: 2, Concurrency: 1},
		WriteNFO: true, DownloadImages: true,
		Proxy: config.ProxyConfig{Mode: "none"},
	})
	if _, _, err := d.ManualAdultScrape(context.Background(), []int64{it.ID}); !errors.Is(err, ui.ErrAdultScraperDisabled) {
		t.Fatalf("disabled ManualAdultScrape err = %v, want ErrAdultScraperDisabled", err)
	}
	if got := d.ScrapeStatus().AdultUnscraped; got != 1 {
		t.Fatalf("ScrapeStatus adult_unscraped before scrape = %d, want 1", got)
	}

	cfg := d.scrapeConfig()
	cfg.Adult.Enabled = true
	d.scrapeCfg.Store(cfg)
	processed, failed, err := d.ManualAdultScrape(context.Background(), []int64{it.ID})
	if err != nil || processed != 1 || failed != 0 {
		t.Fatalf("ManualAdultScrape = processed %d failed %d err %v, want 1/0/nil", processed, failed, err)
	}
	after, err := st.GetItem(it.ID)
	if err != nil {
		t.Fatal(err)
	}
	coverURL, fanURL := srv.srv.URL+"/cover.jpg", srv.srv.URL+"/fanart.jpg"
	if after.State != scrape.MatchAuto || after.Title != "Scraped Adult Title" ||
		after.Overview != "Scraped outline" || after.Poster != coverURL ||
		after.Backdrop != fanURL || after.Year != 2021 || after.Rating != 8.5 {
		t.Fatalf("scraped item = %+v", after)
	}
	provider, payload, err := st.AdultMeta(it.ID)
	if err != nil || provider != "PROV" || !strings.Contains(payload, "Scraped Adult Title") {
		t.Fatalf("adult_meta = provider %q payload %q err=%v", provider, payload, err)
	}
	if got := d.ScrapeStatus().AdultUnscraped; got != 0 {
		t.Fatalf("ScrapeStatus adult_unscraped after scrape = %d, want 0", got)
	}
	// Manual adult scrapes write sidecars when export is enabled, including
	// absolute-URL artwork and the adult NFO fields.
	nfoData, err := os.ReadFile(filepath.Join(root, "ABC-123.nfo"))
	if err != nil || !strings.Contains(string(nfoData), "<num>ABC-123</num>") ||
		!strings.Contains(string(nfoData), "<maker>Maker Studio</maker>") {
		t.Fatalf("manual adult scrape NFO = %q err=%v", nfoData, err)
	}
	for name, want := range map[string]string{"ABC-123-poster.jpg": "COVER", "ABC-123-fanart.jpg": "FANART"} {
		data, err := os.ReadFile(filepath.Join(root, name))
		if err != nil || string(data) != want {
			t.Fatalf("%s = %q err=%v, want %q", name, data, err, want)
		}
	}

	// Scraping every adult item (empty ids) works too.
	processed, failed, err = d.ManualAdultScrape(context.Background(), nil)
	if err != nil || processed != 1 || failed != 0 {
		t.Fatalf("ManualAdultScrape(all) = processed %d failed %d err %v, want 1/0/nil", processed, failed, err)
	}
}

func TestMatchItemKeepsAdultNFOFields(t *testing.T) {
	tmdb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"id":42,"title":"TMDB Title","release_date":"2020-01-01","overview":"tmdb overview","poster_path":"/p.jpg"}`)
	}))
	defer tmdb.Close()

	root := t.TempDir()
	media := filepath.Join(root, "ABC-123.mkv")
	if err := os.WriteFile(media, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	st, err := scrape.Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	lib, err := st.AddLibrary(root, "movies")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.ReplaceItems(lib.ID, []*scrape.Item{{
		Key: "m:abc", Kind: scrape.KindMovie, Title: "ABC-123", Adult: true,
		Paths: []string{media}, State: scrape.MatchAuto,
	}}); err != nil {
		t.Fatal(err)
	}
	it, err := st.ItemByKey(scrape.KindMovie, "m:abc")
	if err != nil || it == nil {
		t.Fatalf("item = %+v err=%v", it, err)
	}
	payload := `{"num":"ABC-123","original_title":"ADULT-123","studio":"Maker Studio","release_date":"2021-05-01"}`
	if err := st.SaveAdultMeta(it.ID, "PROV", payload); err != nil {
		t.Fatal(err)
	}

	d := &Daemon{log: discardLogger()}
	d.local.Store(st)
	d.scrapeCfg.Store(config.ScrapeConfig{
		TMDB: config.TMDBConfig{APIKey: "k", APIBase: tmdb.URL, Language: "zh-CN"},
		WriteNFO: true, Proxy: config.ProxyConfig{Mode: "none"},
	})
	if err := d.matchItem(context.Background(), it.ID, 42, scrape.MatchManual, true); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(root, "ABC-123.nfo"))
	if err != nil {
		t.Fatalf("adult NFO missing: %v", err)
	}
	nfo := string(data)
	for _, want := range []string{"<title>TMDB Title</title>", "<num>ABC-123</num>", "<maker>Maker Studio</maker>"} {
		if !strings.Contains(nfo, want) {
			t.Fatalf("NFO missing %q after manual match:\n%s", want, nfo)
		}
	}
}
