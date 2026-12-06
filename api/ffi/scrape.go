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
	"sync"
	"time"

	"github.com/EasyTidy/MeowFlix/internal/config"
	"github.com/EasyTidy/MeowFlix/pkg/scrape"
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

// MeowflixScrapeStart starts a scan of the configured media folders.
// Progress is delivered through MeowflixSetEventCallback as {"type":"scrape"}.
// Returns 0 on success, 2 for a config error, 1 if a scan is already running.
//
//export MeowflixScrapeStart
func MeowflixScrapeStart(cfgPath *C.char) C.int {
	path, err := filepath.Abs(C.GoString(cfgPath))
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
	if cfg.Scrape.TMDB.APIKey != "" {
		if t, terr := scrape.NewTMDB(scrape.TMDBOptions{
			APIKey: cfg.Scrape.TMDB.APIKey, APIBase: cfg.Scrape.TMDB.APIBase,
			ImageBase: cfg.Scrape.TMDB.ImageBase, Language: cfg.Scrape.TMDB.Language,
		}); terr == nil {
			matcher = t
		} else {
			setErr(terr)
		}
	}
	var exporter *scrape.Exporter
	if cfg.Scrape.WriteNFO || cfg.Scrape.DownloadImages {
		exporter = scrape.NewExporter(scrape.ExportOptions{
			NFO: cfg.Scrape.WriteNFO, Images: cfg.Scrape.DownloadImages,
			ImageBase: cfg.Scrape.TMDB.ImageBase,
		})
	}

	go func() {
		defer store.Close()
		engine := &scrape.Engine{Store: store}
		var lastErr error
		for _, root := range cfg.Scrape.Roots {
			kind := root.Kind
			if kind == "" {
				kind = "auto"
			}
			if _, err := engine.Run(ctx, scrape.RunOptions{
				Root: root.Path, Kind: kind, Matcher: matcher, Exporter: exporter,
				Progress: func(p scrape.Progress) {
					scrapeMu.Lock()
					scrapeState.Phase = p.Phase
					scrapeState.Total, scrapeState.Done = p.Total, p.Done
					scrapeState.Matched, scrapeState.Failed = p.Matched, p.Failed
					scrapeState.Current = p.Current
					scrapeMu.Unlock()
					emitScrape(false)
				},
			}); err != nil {
				lastErr = err
				break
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
// {"items":[...],"total":n}. state is unmatched|auto|manual|failed|"",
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
	if cfg.Scrape.TMDB.APIKey == "" {
		return jsonC(map[string]string{"error": "TMDB API key is not configured"})
	}
	tm, err := scrape.NewTMDB(scrape.TMDBOptions{
		APIKey: cfg.Scrape.TMDB.APIKey, APIBase: cfg.Scrape.TMDB.APIBase,
		ImageBase: cfg.Scrape.TMDB.ImageBase, Language: cfg.Scrape.TMDB.Language,
	})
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
	if cfg.Scrape.TMDB.APIKey == "" {
		setErr(fmt.Errorf("TMDB API key is not configured"))
		return 1
	}
	tm, err := scrape.NewTMDB(scrape.TMDBOptions{
		APIKey: cfg.Scrape.TMDB.APIKey, APIBase: cfg.Scrape.TMDB.APIBase,
		ImageBase: cfg.Scrape.TMDB.ImageBase, Language: cfg.Scrape.TMDB.Language,
	})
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
	exporter := scrape.NewExporter(scrape.ExportOptions{
		NFO: cfg.Scrape.WriteNFO, Images: cfg.Scrape.DownloadImages,
		ImageBase: cfg.Scrape.TMDB.ImageBase,
	})
	switch it.Kind {
	case scrape.KindMovie:
		mv, err := tm.Movie(ctx, int64(tmdbID))
		if err != nil {
			setErr(err)
			return 1
		}
		err = store.UpdateMatch(it.ID, scrape.MatchUpdate{
			Title: mv.Title, Overview: mv.Overview, Poster: mv.PosterPath, Backdrop: mv.Backdrop,
			Rating: mv.Rating, Runtime: mv.Runtime, Genres: scrape.GenreNames(mv.Genres),
			TMDBID: int64(tmdbID), State: scrape.MatchManual, Score: 1,
		})
		if err == nil {
			it.Title, it.Overview, it.Poster, it.Backdrop = mv.Title, mv.Overview, mv.PosterPath, mv.Backdrop
			it.Rating, it.Runtime, it.Genres = mv.Rating, mv.Runtime, scrape.GenreNames(mv.Genres)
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
			Title: tv.Name, Overview: tv.Overview, Poster: tv.PosterPath, Backdrop: tv.Backdrop,
			Rating: tv.Rating, Genres: genres, TMDBID: int64(tmdbID), State: scrape.MatchManual, Score: 1,
		})
		if err == nil {
			err = store.UpdateSeriesEpisodes(it.Key, genres, scrape.MatchManual, 1)
		}
		if err == nil {
			it.Title, it.Overview, it.Poster, it.Backdrop = tv.Name, tv.Overview, tv.PosterPath, tv.Backdrop
			it.Rating, it.Genres, it.State, it.TMDBID = tv.Rating, genres, scrape.MatchManual, int64(tmdbID)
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
