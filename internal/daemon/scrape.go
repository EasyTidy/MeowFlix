package daemon

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/EasyTidy/MeowFlix/internal/config"
	"github.com/EasyTidy/MeowFlix/internal/i18n"
	"github.com/EasyTidy/MeowFlix/internal/ui"
	"github.com/EasyTidy/MeowFlix/pkg/scrape"
)

// Scraping controls for the settings page: start/cancel a scan, report
// progress, search TMDB for manual matches.

func (d *Daemon) scrapeConfig() config.ScrapeConfig {
	if v, ok := d.scrapeCfg.Load().(config.ScrapeConfig); ok {
		return v
	}
	return config.ScrapeConfig{}
}

func (d *Daemon) newMatcher() (scrape.Matcher, error) {
	c := d.scrapeConfig()
	if c.TMDB.APIKey == "" {
		return nil, nil
	}
	return scrape.NewTMDB(scrape.TMDBOptions{
		APIKey:    c.TMDB.APIKey,
		APIBase:   c.TMDB.APIBase,
		ImageBase: c.TMDB.ImageBase,
		Language:  c.TMDB.Language,
	})
}

// ScrapeStatus implements ui.Backend.
func (d *Daemon) ScrapeStatus() ui.ScrapeStatus {
	c := d.scrapeConfig()
	roots := make([]string, 0, len(c.Roots))
	for _, r := range c.Roots {
		roots = append(roots, r.Path)
	}
	counts := map[string]int{}
	if st := d.local.Load(); st != nil {
		if m, err := st.Counts(0); err == nil {
			for k, v := range m {
				counts[string(k)] = v
			}
		}
	}
	d.scrapeMu.Lock()
	defer d.scrapeMu.Unlock()
	return ui.ScrapeStatus{
		Roots: roots, Counts: counts, Running: d.scrapeRunning, Phase: d.scrapePhase,
		Total: d.scrapeTotal, Done: d.scrapeDone, Matched: d.scrapeMatched,
		Failed: d.scrapeFailed, Current: d.scrapeCurrent, Error: d.scrapeErr,
		Dirs: d.scrapeDirs, EmptyDirs: d.scrapeEmpty,
		TMDB: c.TMDB.APIKey != "", DB: c.DB,
	}
}

// ScrapeStart implements ui.Backend. root may be empty to scan every
// configured root.
func (d *Daemon) ScrapeStart(root string) error {
	st := d.local.Load()
	if st == nil {
		return i18n.Errorf("本地刮削库未启用或不可用")
	}
	c := d.scrapeConfig()
	var roots []string
	if root != "" {
		roots = []string{root}
	} else {
		for _, r := range c.Roots {
			roots = append(roots, r.Path)
		}
	}
	if len(roots) == 0 {
		return i18n.Errorf("没有配置媒体目录")
	}
	matcher, err := d.newMatcher()
	if err != nil {
		return err
	}

	d.scrapeMu.Lock()
	if d.scrapeRunning {
		d.scrapeMu.Unlock()
		return i18n.Errorf("已有扫描在进行中")
	}
	ctx, cancel := context.WithCancel(context.Background())
	d.scrapeRunning = true
	d.scrapeCancel = cancel
	d.scrapePhase, d.scrapeCurrent, d.scrapeErr = "scan", "", ""
	d.scrapeTotal, d.scrapeDone, d.scrapeMatched, d.scrapeFailed = 0, 0, 0, 0
	d.scrapeDirs, d.scrapeEmpty = 0, 0
	d.scrapeMu.Unlock()

	var exporter *scrape.Exporter
	if c.WriteNFO || c.DownloadImages {
		exporter = scrape.NewExporter(scrape.ExportOptions{
			NFO: c.WriteNFO, Images: c.DownloadImages, ImageBase: c.TMDB.ImageBase,
		})
	}
	go d.runScrape(ctx, st, roots, matcher, exporter)
	return nil
}

func (d *Daemon) runScrape(ctx context.Context, st *scrape.Store, roots []string, matcher scrape.Matcher, exporter *scrape.Exporter) {
	engine := &scrape.Engine{Store: st}
	var lastErr error
	for _, root := range roots {
		kind := "auto"
		for _, r := range d.scrapeConfig().Roots {
			if r.Path == root && r.Kind != "" {
				kind = r.Kind
			}
		}
		_, err := engine.Run(ctx, scrape.RunOptions{
			Root: root, Kind: kind, Matcher: matcher, Exporter: exporter,
			Progress: func(p scrape.Progress) {
				d.scrapeMu.Lock()
				d.scrapePhase, d.scrapeTotal, d.scrapeDone = p.Phase, p.Total, p.Done
				d.scrapeMatched, d.scrapeFailed, d.scrapeCurrent = p.Matched, p.Failed, p.Current
				// The walk reports these before matching starts; later
				// phases do not carry them, so keep the last values.
				if p.Dirs > 0 {
					d.scrapeDirs = p.Dirs
				}
				if p.EmptyDirs > 0 {
					d.scrapeEmpty = p.EmptyDirs
				}
				d.scrapeMu.Unlock()
			},
		})
		if err != nil {
			lastErr = err
			break
		}
		if ctx.Err() != nil {
			break
		}
	}
	if ctx.Err() == nil && lastErr == nil {
		if n, err := scrape.BackfillLogos(ctx, st, matcher, 500); n > 0 {
			d.log.Info("logo backfill finished", slog.Int("items", n))
		} else if err != nil && ctx.Err() == nil {
			d.log.Warn("logo backfill stopped", slog.String("err", err.Error()))
		}
		if n, err := scrape.BackfillYears(ctx, st, matcher, 500); n > 0 {
			d.log.Info("year backfill finished", slog.Int("items", n))
		} else if err != nil && ctx.Err() == nil {
			d.log.Warn("year backfill stopped", slog.String("err", err.Error()))
		}
		if n, err := scrape.BackfillPeople(ctx, st, matcher, 500); n > 0 {
			d.log.Info("people backfill finished", slog.Int("items", n))
		} else if err != nil && ctx.Err() == nil {
			d.log.Warn("people backfill stopped", slog.String("err", err.Error()))
		}
		if n, err := scrape.BackfillCollections(ctx, st, matcher, 500); n > 0 {
			d.log.Info("collection backfill finished", slog.Int("items", n))
		} else if err != nil && ctx.Err() == nil {
			d.log.Warn("collection backfill stopped", slog.String("err", err.Error()))
		}
	}
	d.scrapeMu.Lock()
	d.scrapeRunning = false
	d.scrapePhase = ""
	d.scrapeCurrent = ""
	if ctx.Err() != nil {
		d.scrapeErr = i18n.T(i18n.Default(), "扫描已取消")
	} else if lastErr != nil {
		d.scrapeErr = lastErr.Error()
		d.log.Error("scrape failed", slog.String("err", lastErr.Error()))
	}
	if cancel := d.scrapeCancel; cancel != nil {
		cancel()
		d.scrapeCancel = nil
	}
	d.scrapeMu.Unlock()
	d.log.Info("scrape finished")
}

// ScrapeCancel implements ui.Backend.
func (d *Daemon) ScrapeCancel() {
	d.scrapeMu.Lock()
	cancel := d.scrapeCancel
	d.scrapeMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// ScrapeSearch searches TMDB for the manual-match dialog.
func (d *Daemon) ScrapeSearch(ctx context.Context, query, kind string) ([]ui.ScrapeHit, error) {
	m, err := d.newMatcher()
	if err != nil {
		return nil, err
	}
	if m == nil {
		return nil, i18n.Errorf("未配置 TMDB API Key")
	}
	tm, ok := m.(*scrape.TMDB)
	if !ok {
		return nil, errors.New("unexpected matcher")
	}
	var hits []scrape.SearchResult
	if kind == "tv" || kind == "series" {
		hits, err = tm.SearchTV(ctx, query, 0)
	} else {
		hits, err = tm.SearchMovie(ctx, query, 0)
	}
	if err != nil {
		return nil, err
	}
	out := make([]ui.ScrapeHit, 0, len(hits))
	for i, h := range hits {
		if i >= 12 {
			break
		}
		out = append(out, ui.ScrapeHit{
			ID: h.ID, Title: h.DisplayTitle(), Year: h.Year(), Overview: h.Overview, Poster: h.PosterPath,
		})
	}
	return out, nil
}

// ScrapeMatch applies a TMDB match by id (manual correction).
func (d *Daemon) ScrapeMatch(ctx context.Context, itemID, tmdbID int64) error {
	st := d.local.Load()
	if st == nil {
		return i18n.Errorf("本地刮削库未启用或不可用")
	}
	it, err := st.GetItem(itemID)
	if err != nil {
		return err
	}
	m, err := d.newMatcher()
	if err != nil {
		return err
	}
	if m == nil {
		return i18n.Errorf("未配置 TMDB API Key")
	}
	tm, ok := m.(*scrape.TMDB)
	if !ok {
		return errors.New("unexpected matcher")
	}
	c := d.scrapeConfig()
	exporter := scrape.NewExporter(scrape.ExportOptions{
		NFO: c.WriteNFO, Images: c.DownloadImages, ImageBase: c.TMDB.ImageBase,
	})
	switch it.Kind {
	case scrape.KindMovie:
		mv, err := tm.Movie(ctx, tmdbID)
		if err != nil {
			return err
		}
		var collectionID int64
		var collectionName, collectionPoster, collectionBackdrop string
		if c := mv.Collection; c != nil && c.ID > 0 {
			collectionID, collectionName = c.ID, c.Name
			collectionPoster, collectionBackdrop = c.PosterPath, c.BackdropPath
		}
		if err := st.UpdateMatch(itemID, scrape.MatchUpdate{
			Title: mv.Title, Year: max(scrape.YearOf(mv.Release), 0), Overview: mv.Overview,
			Poster: mv.PosterPath, Backdrop: mv.Backdrop, Logo: mv.Logo,
			CollectionID: collectionID, CollectionName: collectionName,
			CollectionPoster: collectionPoster, CollectionBackdrop: collectionBackdrop,
			Rating: mv.Rating, Runtime: mv.Runtime, Genres: scrape.GenreNames(mv.Genres),
			People: scrape.PeopleFromCredits(mv.Credits),
			TMDBID: tmdbID, State: scrape.MatchManual, Score: 1,
		}); err != nil {
			return err
		}
		it.CollectionID, it.CollectionName = collectionID, collectionName
		it.CollectionPoster, it.CollectionBackdrop = collectionPoster, collectionBackdrop
		it.CollectionChecked = true
		it.Title, it.Overview, it.Poster, it.Backdrop, it.Logo = mv.Title, mv.Overview, mv.PosterPath, mv.Backdrop, mv.Logo
		it.Year = max(scrape.YearOf(mv.Release), it.Year)
		it.Rating, it.Runtime, it.Genres, it.People = mv.Rating, mv.Runtime, scrape.GenreNames(mv.Genres), scrape.PeopleFromCredits(mv.Credits)
		it.State, it.TMDBID = scrape.MatchManual, tmdbID
		exporter.Export(ctx, []*scrape.Item{it}, nil)
		return nil
	case scrape.KindSeries:
		tv, err := tm.TV(ctx, tmdbID)
		if err != nil {
			return err
		}
		genres := scrape.GenreNames(tv.Genres)
		if err := st.UpdateMatch(itemID, scrape.MatchUpdate{
			Title: tv.Name, Year: max(scrape.YearOf(tv.FirstAir), 0), EndYear: max(scrape.YearOf(tv.LastAir), 0),
			Status: tv.Status, Overview: tv.Overview, Poster: tv.PosterPath, Backdrop: tv.Backdrop, Logo: tv.Logo,
			Rating: tv.Rating, Genres: genres, People: scrape.PeopleFromCredits(tv.Credits),
			TMDBID: tmdbID, State: scrape.MatchManual, Score: 1,
		}); err != nil {
			return err
		}
		if err := st.UpdateSeriesEpisodes(it.Key, genres, scrape.MatchManual, 1); err != nil {
			return err
		}
		it.Title, it.Overview, it.Poster, it.Backdrop, it.Logo = tv.Name, tv.Overview, tv.PosterPath, tv.Backdrop, tv.Logo
		it.Year, it.EndYear, it.Status = max(scrape.YearOf(tv.FirstAir), it.Year), max(scrape.YearOf(tv.LastAir), it.EndYear), tv.Status
		it.Rating, it.Genres, it.People, it.State, it.TMDBID = tv.Rating, genres, scrape.PeopleFromCredits(tv.Credits), scrape.MatchManual, tmdbID
		exporter.Export(ctx, []*scrape.Item{it}, nil)
		return nil
	}
	return i18n.Errorf("该条目类型不支持手动匹配")
}

// cancelScrape stops a scan on shutdown.
func (d *Daemon) cancelScrape() {
	d.ScrapeCancel()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		d.scrapeMu.Lock()
		running := d.scrapeRunning
		d.scrapeMu.Unlock()
		if !running {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
}
