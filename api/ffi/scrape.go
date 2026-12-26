package main

// C-shared scraping API: run a scan, report progress through the event
// callback, query the index and apply manual matches. This is the DLL
// counterpart of the settings page's "刮削" tab; it does not require the
// daemon to be running.

/*
#include <stdlib.h>
*/
import "C"

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/EasyTidy/MeowFlix/internal/config"
	"github.com/EasyTidy/MeowFlix/pkg/scrape"
	"github.com/EasyTidy/MeowFlix/pkg/tmdbproxy"
)

type scrapeProgress struct {
	Running bool   `json:"running"`
	Phase   string `json:"phase,omitempty"`
	Total   int    `json:"total"`
	Done    int    `json:"done"`
	Matched int    `json:"matched"`
	Failed  int    `json:"failed"`
	Current string `json:"current,omitempty"`
	Error   string `json:"error,omitempty"`
	DB      string `json:"db,omitempty"`
	// Scan phase: directories read, and folders with no videos below them.
	Dirs      int `json:"dirs,omitempty"`
	EmptyDirs int `json:"empty_dirs,omitempty"`
}

var (
	scrapeMu       sync.Mutex
	scrapeCancel   context.CancelFunc
	scrapeState    scrapeProgress
	scrapeLastEmit time.Time
)

func scrapeSnapshot() scrapeProgress {
	scrapeMu.Lock()
	defer scrapeMu.Unlock()
	return scrapeState
}

func emitScrape(force bool) {
	snap := scrapeSnapshot()
	now := time.Now()
	scrapeMu.Lock()
	if !force && now.Sub(scrapeLastEmit) < time.Second {
		scrapeMu.Unlock()
		return
	}
	scrapeLastEmit = now
	scrapeMu.Unlock()

	payload, err := json.Marshal(event{
		Type: "scrape", Time: now.UTC().Format(time.RFC3339), Progress: &snap,
	})
	if err != nil {
		return
	}
	emitRaw(string(payload))
}

type tmdbOverride struct{ key, api, image, language string }

func scrapeDBPath(cfg *config.Config, cfgPath string) string {
	db := cfg.Scrape.DB
	if db == "" {
		db = config.DefaultScrapeDB
	}
	if !filepath.IsAbs(db) {
		db = filepath.Join(filepath.Dir(cfgPath), db)
	}
	return db
}

func kvGet(kv map[string]string, key, def string) string {
	if v, ok := kv[key]; ok && v != "" {
		return v
	}
	return def
}

func kvBool(kv map[string]string, key string, def bool) bool {
	if v, ok := kv[key]; ok {
		return v == "true" || v == "1"
	}
	return def
}

func buildTMDB(cfg *config.Config, kv map[string]string, ov tmdbOverride) (scrape.TMDBOptions, bool) {
	proxyMode := kvGet(kv, "proxy.mode", cfg.Scrape.Proxy.Mode)
	if proxyMode == "" {
		proxyMode = "system"
	}
	o := scrape.TMDBOptions{
		APIKey:    kvGet(kv, "tmdb.api_key", cfg.Scrape.TMDB.APIKey),
		APIBase:   kvGet(kv, "tmdb.api_base", cfg.Scrape.TMDB.APIBase),
		ImageBase: kvGet(kv, "tmdb.image_base", cfg.Scrape.TMDB.ImageBase),
		Language:  kvGet(kv, "tmdb.language", cfg.Scrape.TMDB.Language),
		Proxy:     scrape.ProxyConfig{Mode: proxyMode, URL: kvGet(kv, "proxy.url", cfg.Scrape.Proxy.URL)},
	}
	if ov.key != "" {
		o.APIKey = ov.key
	}
	if ov.api != "" {
		o.APIBase = ov.api
	}
	if ov.image != "" {
		o.ImageBase = ov.image
	}
	if ov.language != "" {
		o.Language = ov.language
	}
	base, useProxy := tmdbproxy.Resolve(o.APIKey, o.APIBase)
	o.APIBase = base
	o.UseProxy = useProxy
	return o, strings.TrimSpace(o.APIKey) != "" || useProxy
}

// MeowflixScrapeStart starts a scan of the libraries stored in SQLite (or the
// config roots when the database has none). Progress is delivered through
// MeowflixSetEventCallback as {"type":"scrape"}.
// Returns 0 on success, 2 for a config error, 1 if a scan is already running.
//
//export MeowflixScrapeStart
func MeowflixScrapeStart(cfgPath *C.char) C.int {
	return scrapeStart(C.GoString(cfgPath), tmdbOverride{})
}

// MeowflixScrapeStartEx is MeowflixScrapeStart with optional TMDB overrides
// for this run (empty strings keep the stored settings). Handy for hosts that
// pass their own key or mirror instead of storing it.
//
//export MeowflixScrapeStartEx
func MeowflixScrapeStartEx(cfgPath, apiKey, apiBase, imageBase, language *C.char) C.int {
	return scrapeStart(C.GoString(cfgPath), tmdbOverride{
		key: C.GoString(apiKey), api: C.GoString(apiBase),
		image: C.GoString(imageBase), language: C.GoString(language),
	})
}

func scrapeStart(cfgArg string, ov tmdbOverride) C.int {
	path, err := filepath.Abs(cfgArg)
	if err != nil {
		setErr(err)
		return 2
	}
	cfg, err := config.Load(path)
	if err != nil {
		setErr(err)
		return 2
	}
	if !cfg.Scrape.Enabled {
		setErr(fmt.Errorf("scrape is disabled in the config"))
		return 2
	}
	db := scrapeDBPath(cfg, path)
	store, err := scrape.Open(db)
	if err != nil {
		setErr(err)
		return 2
	}
	kv, _ := store.Settings()
	libs, _ := store.Libraries()
	tmdb, hasKey := buildTMDB(cfg, kv, ov)
	writeNFO := kvBool(kv, "scrape.write_nfo", cfg.Scrape.WriteNFO)
	downloadImages := kvBool(kv, "scrape.download_images", cfg.Scrape.DownloadImages)
	reuseNFO := kvBool(kv, "scrape.reuse_nfo", cfg.Scrape.ReuseNFO)

	type target struct {
		path, kind string
		adult      bool
	}
	var targets []target
	for _, l := range libs {
		if l.Enabled {
			targets = append(targets, target{l.Root, l.Kind, l.Adult})
		}
	}
	if len(targets) == 0 {
		for _, r := range cfg.Scrape.Roots {
			targets = append(targets, target{r.Path, r.Kind, r.Adult})
		}
	}
	if len(targets) == 0 {
		store.Close()
		setErr(fmt.Errorf("no media folders configured"))
		return 2
	}

	scrapeMu.Lock()
	if scrapeState.Running {
		scrapeMu.Unlock()
		store.Close()
		setErr(fmt.Errorf("a scan is already running"))
		return 1
	}
	ctx, cancel := context.WithCancel(context.Background())
	scrapeCancel = cancel
	scrapeState = scrapeProgress{Running: true, Phase: "scan", DB: db}
	scrapeMu.Unlock()

	var matcher scrape.Matcher
	if hasKey {
		if t, terr := scrape.NewTMDB(tmdb); terr == nil {
			matcher = t
		} else {
			setErr(terr)
		}
	}
	var exporter *scrape.Exporter
	if writeNFO || downloadImages {
		exporter = scrape.NewExporter(scrape.ExportOptions{
			NFO: writeNFO, Images: downloadImages, ImageBase: tmdb.ImageBase, Proxy: tmdb.Proxy,
		})
	}

	go func() {
		defer store.Close()
		engine := &scrape.Engine{Store: store}
		var lastErr error
		var lastWarning string
		for _, t := range targets {
			kind := t.kind
			if kind == "" {
				kind = "auto"
			}
			res, err := engine.Run(ctx, scrape.RunOptions{
				Root: t.path, Kind: kind, Matcher: matcher, Exporter: exporter, NoNFOReuse: !reuseNFO,
				Adult: t.adult,
				Progress: func(p scrape.Progress) {
					scrapeMu.Lock()
					scrapeState.Phase = p.Phase
					scrapeState.Total, scrapeState.Done = p.Total, p.Done
					scrapeState.Matched, scrapeState.Failed = p.Matched, p.Failed
					scrapeState.Current = p.Current
					if p.Dirs > 0 {
						scrapeState.Dirs = p.Dirs
					}
					if p.EmptyDirs > 0 {
						scrapeState.EmptyDirs = p.EmptyDirs
					}
					scrapeMu.Unlock()
					emitScrape(false)
				},
			})
			if err != nil {
				lastErr = err
				break
			}
			if res != nil && res.Warning != "" {
				lastWarning = res.Warning
			}
			if ctx.Err() != nil {
				break
			}
		}
		scrapeMu.Lock()
		scrapeState.Running = false
		scrapeState.Phase = ""
		scrapeState.Current = ""
		if ctx.Err() != nil {
			scrapeState.Error = "cancelled"
		} else if lastErr != nil {
			scrapeState.Error = lastErr.Error()
		} else if lastWarning != "" {
			scrapeState.Error = lastWarning
		}
		if scrapeCancel != nil {
			scrapeCancel()
			scrapeCancel = nil
		}
		scrapeMu.Unlock()
		emitScrape(true)
	}()
	emitScrape(true)
	return 0
}

// MeowflixScrapeSetTMDB stores TMDB settings in SQLite for later scans.
// Empty strings leave the current value unchanged.
//
//export MeowflixScrapeSetTMDB
func MeowflixScrapeSetTMDB(cfgPath, apiKey, apiBase, imageBase, language *C.char) C.int {
	path, err := filepath.Abs(C.GoString(cfgPath))
	if err != nil {
		setErr(err)
		return 1
	}
	cfg, err := config.Load(path)
	if err != nil {
		setErr(err)
		return 1
	}
	store, err := scrape.Open(scrapeDBPath(cfg, path))
	if err != nil {
		setErr(err)
		return 1
	}
	defer store.Close()
	kv := map[string]string{}
	if v := C.GoString(apiKey); v != "" {
		kv["tmdb.api_key"] = v
	}
	if v := C.GoString(apiBase); v != "" {
		kv["tmdb.api_base"] = v
	}
	if v := C.GoString(imageBase); v != "" {
		kv["tmdb.image_base"] = v
	}
	if v := C.GoString(language); v != "" {
		kv["tmdb.language"] = v
	}
	if len(kv) == 0 {
		return 0
	}
	if err := store.SetSettings(kv); err != nil {
		setErr(err)
		return 1
	}
	return 0
}

// MeowflixScrapeCancel cancels a running scan.
//
//export MeowflixScrapeCancel
func MeowflixScrapeCancel() C.int {
	scrapeMu.Lock()
	cancel := scrapeCancel
	scrapeMu.Unlock()
	if cancel == nil {
		return 1
	}
	cancel()
	return 0
}

// MeowflixScrapeStatus returns the scan state as JSON. Free with
// MeowflixFreeString.
//
//export MeowflixScrapeStatus
func MeowflixScrapeStatus() *C.char {
	return jsonC(scrapeSnapshot())
}

// MeowflixScrapeList returns items from the local index as JSON:
// {"items":[...],"total":n}. state is unmatched|auto|manual|nfo|failed|"",
// kind is movie|series|"". Free with MeowflixFreeString.
//
//export MeowflixScrapeList
func MeowflixScrapeList(cfgPath *C.char, state *C.char, kind *C.char, limit C.int) *C.char {
	path, err := filepath.Abs(C.GoString(cfgPath))
	if err != nil {
		return jsonC(map[string]string{"error": err.Error()})
	}
	cfg, err := config.Load(path)
	if err != nil {
		return jsonC(map[string]string{"error": err.Error()})
	}
	db := cfg.Scrape.DB
	if db == "" {
		db = config.DefaultScrapeDB
	}
	if !filepath.IsAbs(db) {
		db = filepath.Join(filepath.Dir(path), db)
	}
	store, err := scrape.Open(db)
	if err != nil {
		return jsonC(map[string]string{"error": err.Error()})
	}
	defer store.Close()

	q := scrape.Query{State: scrape.MatchState(C.GoString(state)), Limit: int(limit)}
	switch C.GoString(kind) {
	case "movie":
		q.Kind = scrape.KindMovie
	case "series":
		q.Kind = scrape.KindSeries
	}
	items, total, err := store.ListItems(q)
	if err != nil {
		return jsonC(map[string]string{"error": err.Error()})
	}
	return jsonC(map[string]any{"items": items, "total": total})
}

// MeowflixScrapeSearch searches TMDB for manual matching. Returns
// {"items":[{"id","title","year","overview","poster"}]} or {"error":...}.
// kind is movie|tv. Free with MeowflixFreeString.
//
//export MeowflixScrapeSearch
func MeowflixScrapeSearch(cfgPath *C.char, query *C.char, kind *C.char) *C.char {
	path, _ := filepath.Abs(C.GoString(cfgPath))
	cfg, err := config.Load(path)
	if err != nil {
		return jsonC(map[string]string{"error": err.Error()})
	}
	store, err := scrape.Open(scrapeDBPath(cfg, path))
	if err != nil {
		return jsonC(map[string]string{"error": err.Error()})
	}
	kv, _ := store.Settings()
	store.Close()
	tmdb, hasKey := buildTMDB(cfg, kv, tmdbOverride{})
	if !hasKey {
		return jsonC(map[string]string{"error": "TMDB API key is not configured"})
	}
	tm, err := scrape.NewTMDB(tmdb)
	if err != nil {
		return jsonC(map[string]string{"error": err.Error()})
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var hits []scrape.SearchResult
	if k := C.GoString(kind); k == "tv" || k == "series" {
		hits, err = tm.SearchTV(ctx, C.GoString(query), 0)
	} else {
		hits, err = tm.SearchMovie(ctx, C.GoString(query), 0)
	}
	if err != nil {
		return jsonC(map[string]string{"error": err.Error()})
	}
	type hit struct {
		ID       int64  `json:"id"`
		Title    string `json:"title"`
		Year     int    `json:"year"`
		Overview string `json:"overview"`
		Poster   string `json:"poster"`
	}
	out := make([]hit, 0, len(hits))
	for i, h := range hits {
		if i >= 12 {
			break
		}
		out = append(out, hit{h.ID, h.DisplayTitle(), h.Year(), h.Overview, h.PosterPath})
	}
	return jsonC(map[string]any{"items": out})
}

// MeowflixScrapeMatch applies a TMDB id to an item (manual correction) and
// rewrites its NFO/artwork. Returns 0 on success, 1 on error (LastError).
//
//export MeowflixScrapeMatch
func MeowflixScrapeMatch(cfgPath *C.char, itemID C.longlong, tmdbID C.longlong) C.int {
	path, _ := filepath.Abs(C.GoString(cfgPath))
	cfg, err := config.Load(path)
	if err != nil {
		setErr(err)
		return 1
	}
	db := cfg.Scrape.DB
	if db == "" {
		db = config.DefaultScrapeDB
	}
	if !filepath.IsAbs(db) {
		db = filepath.Join(filepath.Dir(path), db)
	}
	store, err := scrape.Open(db)
	if err != nil {
		setErr(err)
		return 1
	}
	defer store.Close()
	kv, _ := store.Settings()
	tmdb, hasKey := buildTMDB(cfg, kv, tmdbOverride{})
	if !hasKey {
		setErr(fmt.Errorf("TMDB API key is not configured"))
		return 1
	}
	tm, err := scrape.NewTMDB(tmdb)
	if err != nil {
		setErr(err)
		return 1
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	it, err := store.GetItem(int64(itemID))
	if err != nil {
		setErr(err)
		return 1
	}
	// Keep the adult NFO fields when a manual re-match rewrites the sidecar:
	// GetItem does not load adult_meta, so attach the stored payload first.
	if it.Adult {
		if _, payload, aerr := store.AdultMeta(it.ID); aerr == nil && payload != "" {
			it.AdultMeta = payload
		}
	}
	exporter := scrape.NewExporter(scrape.ExportOptions{
		NFO:       kvBool(kv, "scrape.write_nfo", cfg.Scrape.WriteNFO),
		Images:    kvBool(kv, "scrape.download_images", cfg.Scrape.DownloadImages),
		ImageBase: tmdb.ImageBase,
		Overwrite: true, // a new match must replace the old artwork
		Proxy:     tmdb.Proxy,
	})
	switch it.Kind {
	case scrape.KindMovie:
		mv, err := tm.Movie(ctx, int64(tmdbID))
		if err != nil {
			setErr(err)
			return 1
		}
		// Carry every field the detail response has: the old update left the
		// year, logo, cast and collection at zero and marked the collection as
		// checked, so the backfill never repaired them.
		var collectionID int64
		var collectionName, collectionPoster, collectionBackdrop string
		if c := mv.Collection; c != nil && c.ID > 0 {
			collectionID, collectionName = c.ID, c.Name
			collectionPoster, collectionBackdrop = c.PosterPath, c.BackdropPath
		}
		err = store.UpdateMatch(it.ID, scrape.MatchUpdate{
			Title: mv.Title, Year: scrape.YearOf(mv.Release), Overview: mv.Overview,
			Poster: mv.PosterPath, Backdrop: mv.Backdrop, Logo: mv.Logo,
			CollectionID: collectionID, CollectionName: collectionName,
			CollectionPoster: collectionPoster, CollectionBackdrop: collectionBackdrop,
			Rating: mv.Rating, Runtime: mv.Runtime, Genres: scrape.GenreNames(mv.Genres),
			People: scrape.PeopleFromCredits(mv.Credits),
			TMDBID: int64(tmdbID), State: scrape.MatchManual, Score: 1,
		})
		if err == nil {
			it.Title, it.Overview, it.Poster, it.Backdrop, it.Logo = mv.Title, mv.Overview, mv.PosterPath, mv.Backdrop, mv.Logo
			it.Rating, it.Runtime, it.Genres = mv.Rating, mv.Runtime, scrape.GenreNames(mv.Genres)
			it.People = scrape.PeopleFromCredits(mv.Credits)
			it.Year = scrape.YearOf(mv.Release)
			it.CollectionID, it.CollectionName = collectionID, collectionName
			it.State, it.TMDBID = scrape.MatchManual, int64(tmdbID)
			exporter.Export(ctx, []*scrape.Item{it}, nil)
		}
	case scrape.KindSeries:
		tv, err := tm.TV(ctx, int64(tmdbID))
		if err != nil {
			setErr(err)
			return 1
		}
		genres := scrape.GenreNames(tv.Genres)
		err = store.UpdateMatch(it.ID, scrape.MatchUpdate{
			Title: tv.Name, Year: scrape.YearOf(tv.FirstAir), EndYear: scrape.YearOf(tv.LastAir),
			Status: tv.Status, Overview: tv.Overview, Poster: tv.PosterPath, Backdrop: tv.Backdrop, Logo: tv.Logo,
			Rating: tv.Rating, Genres: genres, People: scrape.PeopleFromCredits(tv.Credits),
			TMDBID: int64(tmdbID), State: scrape.MatchManual, Score: 1,
		})
		if err == nil {
			err = store.UpdateSeriesEpisodes(it.Key, genres, scrape.MatchManual, 1)
		}
		if err == nil {
			it.Title, it.Overview, it.Poster, it.Backdrop, it.Logo = tv.Name, tv.Overview, tv.PosterPath, tv.Backdrop, tv.Logo
			it.Year, it.EndYear, it.Status = scrape.YearOf(tv.FirstAir), scrape.YearOf(tv.LastAir), tv.Status
			it.Rating, it.Genres = tv.Rating, genres
			it.People = scrape.PeopleFromCredits(tv.Credits)
			it.State, it.TMDBID = scrape.MatchManual, int64(tmdbID)
			exporter.Export(ctx, []*scrape.Item{it}, nil)
		}
	default:
		err = fmt.Errorf("this item type cannot be matched")
	}
	if err != nil {
		setErr(err)
		return 1
	}
	return 0
}

func setErr(err error) {
	mu.Lock()
	lastErr = err.Error()
	mu.Unlock()
}

func jsonC(v any) *C.char {
	b, err := json.Marshal(v)
	if err != nil {
		b = []byte(`{"error":"encode failed"}`)
	}
	return C.CString(string(b))
}
