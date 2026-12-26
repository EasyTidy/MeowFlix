package main

// The `scrape` subcommand indexes media folders into the local SQLite
// library, optionally matching against TMDB. It is the same code path the
// settings UI (and, later, the C-shared API) will call:
//
//	meowflix scrape -config meowflix.yaml                 # every enabled library
//	meowflix scrape -config meowflix.yaml "Z:\电影" "Z:\剧集"  # explicit folders
//	meowflix scrape -config meowflix.yaml -library 2      # one library by id
//	meowflix scrape -config meowflix.yaml -no-match -json # index only
//	meowflix scrape -config meowflix.yaml -tmdb-key KEY -tmdb-api URL -tmdb-image URL
//	                                                    # override TMDB for this run
import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/EasyTidy/MeowFlix/internal/config"
	"github.com/EasyTidy/MeowFlix/pkg/scrape"
	"github.com/EasyTidy/MeowFlix/pkg/tmdbproxy"
)

type multiFlag []string

func (m *multiFlag) String() string     { return strings.Join(*m, ",") }
func (m *multiFlag) Set(v string) error { *m = append(*m, v); return nil }

func runScrape(args []string) {
	fs := flag.NewFlagSet("scrape", flag.ExitOnError)
	cfgPath := fs.String("config", "meowflix.yaml", "path to config file")
	dbPath := fs.String("db", "", "SQLite index path (default: scrape.db from the config)")
	kind := fs.String("kind", "auto", "auto | movies | tv (applies to -root)")
	noMatch := fs.Bool("no-match", false, "scan only; do not call TMDB")
	jsonOut := fs.Bool("json", false, "print a JSON summary")
	listN := fs.Int("list", 0, "after the scan, print up to N indexed items per library")
	libraryID := fs.Int64("library", 0, "scan one library from the SQLite index by id (see the Media Libraries tab)")
	tmdbKey := fs.String("tmdb-key", "", "override the TMDB API key for this run")
	tmdbAPI := fs.String("tmdb-api", "", "override the TMDB API base URL for this run")
	tmdbImage := fs.String("tmdb-image", "", "override the TMDB image base URL for this run")
	tmdbLang := fs.String("tmdb-lang", "", "override the TMDB language for this run")
	proxyMode := fs.String("proxy-mode", "", "override proxy mode for this run: system|none|http|socks5")
	proxyURL := fs.String("proxy-url", "", "override proxy URL for http/socks5 modes")
	noNFOReuse := fs.Bool("no-nfo-reuse", false, "ignore existing local .nfo files and always query TMDB")
	var roots multiFlag
	fs.Var(&roots, "root", "media folder to index (repeatable; folders may also be passed as arguments)")
	_ = fs.Parse(args)
	dirArgs := fs.Args()

	absCfg, err := filepath.Abs(*cfgPath)
	if err != nil {
		fail(fmt.Errorf("config path: %w", err))
	}
	cfg, err := config.Load(absCfg)
	if err != nil {
		fail(err)
	}
	cfgDir := filepath.Dir(absCfg)

	db := *dbPath
	if db == "" {
		db = cfg.Scrape.DB
		if db == "" {
			db = config.DefaultScrapeDB
		}
	}
	if !filepath.IsAbs(db) {
		db = filepath.Join(cfgDir, db)
	}

	store, err := scrape.Open(db)
	if err != nil {
		fail(err)
	}
	defer store.Close()

	// Settings and libraries live in SQLite (managed on the Media Libraries
	// tab); the config file only acts as the initial fallback.
	kv, _ := store.Settings()
	libs, _ := store.Libraries()
	setting := func(key, fallback string) string {
		if v, ok := kv[key]; ok && v != "" {
			return v
		}
		return fallback
	}
	tmdbKeyVal := setting("tmdb.api_key", cfg.Scrape.TMDB.APIKey)
	tmdbAPIVal := setting("tmdb.api_base", cfg.Scrape.TMDB.APIBase)
	tmdbImageVal := setting("tmdb.image_base", cfg.Scrape.TMDB.ImageBase)
	tmdbLangVal := setting("tmdb.language", cfg.Scrape.TMDB.Language)
	if *tmdbKey != "" {
		tmdbKeyVal = *tmdbKey
	}
	if *tmdbAPI != "" {
		tmdbAPIVal = *tmdbAPI
	}
	if *tmdbImage != "" {
		tmdbImageVal = *tmdbImage
	}
	if *tmdbLang != "" {
		tmdbLangVal = *tmdbLang
	}
	writeNFO := cfg.Scrape.WriteNFO
	if v, ok := kv["scrape.write_nfo"]; ok {
		writeNFO, _ = strconv.ParseBool(v)
	}
	downloadImages := cfg.Scrape.DownloadImages
	if v, ok := kv["scrape.download_images"]; ok {
		downloadImages, _ = strconv.ParseBool(v)
	}
	proxyModeVal := setting("proxy.mode", cfg.Scrape.Proxy.Mode)
	if proxyModeVal == "" {
		proxyModeVal = "system"
	}
	proxyURLVal := setting("proxy.url", cfg.Scrape.Proxy.URL)
	if *proxyMode != "" {
		proxyModeVal = *proxyMode
	}
	if *proxyURL != "" {
		proxyURLVal = *proxyURL
	}
	proxyCfg := scrape.ProxyConfig{Mode: proxyModeVal, URL: proxyURLVal}
	reuseNFO := cfg.Scrape.ReuseNFO
	if v, ok := kv["scrape.reuse_nfo"]; ok {
		reuseNFO, _ = strconv.ParseBool(v)
	}
	if *noNFOReuse {
		reuseNFO = false
	}

	kindFor := func(path string) string {
		clean := filepath.Clean(path)
		for _, l := range libs {
			if filepath.Clean(l.Root) == clean && l.Kind != "" {
				return l.Kind
			}
		}
		return *kind
	}
	adultFor := func(path string) bool {
		clean := filepath.Clean(path)
		for _, l := range libs {
			if filepath.Clean(l.Root) == clean {
				return l.Adult
			}
		}
		for _, r := range cfg.Scrape.Roots {
			if filepath.Clean(r.Path) == clean {
				return r.Adult
			}
		}
		return false
	}
	type target struct {
		path, kind string
		adult      bool
	}
	var targets []target
	for _, dir := range append(append([]string{}, roots...), dirArgs...) {
		targets = append(targets, target{dir, kindFor(dir), adultFor(dir)})
	}
	if *libraryID > 0 {
		found := false
		for _, l := range libs {
			if l.ID == *libraryID {
				targets = append(targets, target{l.Root, l.Kind, l.Adult})
				found = true
				break
			}
		}
		if !found {
			fail(fmt.Errorf("library %d not found in %s", *libraryID, db))
		}
	}
	if len(targets) == 0 {
		for _, l := range libs {
			if l.Enabled {
				targets = append(targets, target{l.Root, l.Kind, l.Adult})
			}
		}
	}
	if len(targets) == 0 {
		for _, r := range cfg.Scrape.Roots {
			targets = append(targets, target{r.Path, r.Kind, r.Adult})
		}
	}
	if len(targets) == 0 {
		fail(fmt.Errorf("no media folders: pass folders as arguments, use -library, or add libraries in the web UI"))
	}

	var matcher scrape.Matcher
	if !*noMatch {
		apiBase, useProxy := tmdbproxy.Resolve(tmdbKeyVal, tmdbAPIVal)
		if tmdbKeyVal == "" && !useProxy {
			fmt.Fprintln(os.Stderr, "note: no TMDB API key configured; indexing without matching")
		} else {
			t, err := scrape.NewTMDB(scrape.TMDBOptions{
				APIKey: tmdbKeyVal, APIBase: apiBase, ImageBase: tmdbImageVal, Language: tmdbLangVal,
				Proxy: proxyCfg, UseProxy: useProxy,
			})
			if err != nil {
				fail(err)
			}
			matcher = t
		}
	}

	engine := &scrape.Engine{Store: store}
	var exporter *scrape.Exporter
	if writeNFO || downloadImages {
		exporter = scrape.NewExporter(scrape.ExportOptions{
			NFO: writeNFO, Images: downloadImages, ImageBase: tmdbImageVal, Proxy: proxyCfg,
		})
	}
	type rootResult struct {
		Root      string      `json:"root"`
		Run       *scrape.Run `json:"run"`
		Movies    int         `json:"movies"`
		Series    int         `json:"series"`
		Episodes  int         `json:"episodes"`
		NFO       int         `json:"nfo"`
		Images    int         `json:"images"`
		Dirs      int         `json:"dirs"`
		EmptyDirs int         `json:"empty_dirs"`
		Warning   string      `json:"warning,omitempty"`
	}
	var results []rootResult
	var firstErr error
	for _, t := range targets {
		var last time.Time
		res, err := engine.Run(context.Background(), scrape.RunOptions{
			Root: t.path, Kind: t.kind, Matcher: matcher, Exporter: exporter, NoNFOReuse: !reuseNFO,
			Adult: t.adult,
			Progress: func(p scrape.Progress) {
				if *jsonOut || !last.IsZero() && time.Since(last) < 300*time.Millisecond {
					return
				}
				last = time.Now()
				fmt.Fprintf(os.Stderr, "\r%-8s %d/%d  matched=%d failed=%d  %-40s",
					p.Phase, p.Done, p.Total, p.Matched, p.Failed, truncate(p.Current, 40))
			},
		})
		if !*jsonOut {
			fmt.Fprintln(os.Stderr)
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: %s: %v\n", t.path, err)
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		results = append(results, rootResult{
			Root: t.path, Run: res.Run,
			Movies: len(res.Scan.Movies), Series: len(res.Scan.Series), Episodes: len(res.Scan.Episodes),
			NFO: res.Export.NFO, Images: res.Export.Images,
			Dirs: res.Scan.Dirs, EmptyDirs: res.Scan.EmptyDirs, Warning: res.Warning,
		})
		if res.Warning != "" {
			fmt.Fprintln(os.Stderr, "warning:", res.Warning)
		}
	}

	if *jsonOut {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(map[string]any{"database": db, "results": results})
	} else {
		for _, r := range results {
			fmt.Printf("%s\n  movies=%d series=%d episodes=%d  matched=%d failed=%d  status=%s\n",
				r.Root, r.Movies, r.Series, r.Episodes, r.Run.Matched, r.Run.Failed, r.Run.Status)
			if r.Dirs > 0 {
				fmt.Printf("  dirs=%d  skipped %d folders without videos\n", r.Dirs, r.EmptyDirs)
			}
		}
		fmt.Printf("index: %s\n", db)
	}
	if *listN > 0 && !*jsonOut {
		printIndex(store, *listN)
	}
	if firstErr != nil {
		os.Exit(1)
	}
}

// printIndex shows what the library now contains, so a scan can be checked
// from the command line before the UI exists.
func printIndex(st *scrape.Store, n int) {
	libs, err := st.Libraries()
	if err != nil {
		fmt.Fprintln(os.Stderr, "list:", err)
		return
	}
	for _, lib := range libs {
		counts, _ := st.Counts(lib.ID)
		fmt.Printf("\n%s  (movies=%d series=%d episodes=%d)\n", lib.Root, counts[scrape.KindMovie], counts[scrape.KindSeries], counts[scrape.KindEpisode])
		for _, kind := range []scrape.Kind{scrape.KindMovie, scrape.KindSeries} {
			items, total, err := st.ListItems(scrape.Query{LibraryID: lib.ID, Kind: kind, Limit: n})
			if err != nil || len(items) == 0 {
				continue
			}
			for _, it := range items {
				line := fmt.Sprintf("  %-7s %s", kind, it.Title)
				if it.Year > 0 {
					line += fmt.Sprintf(" (%d)", it.Year)
				}
				line += fmt.Sprintf("  [%s %.2f]", it.State, it.Score)
				if it.TMDBID > 0 {
					line += fmt.Sprintf(" tmdb=%d", it.TMDBID)
				}
				fmt.Println(line)
			}
			if total > len(items) {
				fmt.Printf("  … %d more %s\n", total-len(items), kind)
			}
		}
	}
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "scrape:", err)
	os.Exit(1)
}
