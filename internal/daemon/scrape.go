package daemon

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/EasyTidy/MeowFlix/internal/config"
	"github.com/EasyTidy/MeowFlix/internal/ffprobe"
	"github.com/EasyTidy/MeowFlix/internal/i18n"
	"github.com/EasyTidy/MeowFlix/internal/ui"
	"github.com/EasyTidy/MeowFlix/pkg/scrape"
	"github.com/EasyTidy/MeowFlix/pkg/source"
	"github.com/EasyTidy/MeowFlix/pkg/tmdbproxy"
)

// Wire the scanner's clip duration hook to the shared ffprobe helper.
func init() {
	scrape.ClipDurationProbe = func(ctx context.Context, path string) int {
		secs, err := ffprobe.ProbeDuration(ctx, path)
		if err != nil {
			return 0
		}
		return secs
	}
}

// Scraping controls for the settings page: start/cancel a scan, report
// progress, search TMDB for manual matches.

func (d *Daemon) scrapeConfig() config.ScrapeConfig {
	if v, ok := d.scrapeCfg.Load().(config.ScrapeConfig); ok {
		return v
	}
	return config.ScrapeConfig{}
}

func tmdbAvailable(c config.ScrapeConfig) bool {
	return tmdbproxy.Available(c.TMDB.APIKey, c.TMDB.APIBase)
}

func tmdbOptions(c config.ScrapeConfig) (scrape.TMDBOptions, bool) {
	base, useProxy := tmdbproxy.Resolve(c.TMDB.APIKey, c.TMDB.APIBase)
	ok := strings.TrimSpace(c.TMDB.APIKey) != "" || useProxy
	return scrape.TMDBOptions{
		APIKey:    c.TMDB.APIKey,
		APIBase:   base,
		ImageBase: c.TMDB.ImageBase,
		Language:  c.TMDB.Language,
		Proxy:     scrape.ProxyConfig{Mode: c.Proxy.Mode, URL: c.Proxy.URL},
		UseProxy:  useProxy,
	}, ok
}

func (d *Daemon) newMatcher() (scrape.Matcher, error) {
	opts, ok := tmdbOptions(d.scrapeConfig())
	if !ok {
		return nil, nil
	}
	return scrape.NewTMDB(opts)
}

// adultOptionsFromConfig converts the adult scraping configuration into
// scrape.AdultOptions. It returns nil when adult scraping is disabled or has
// no provider. The TMDB provider falls back to scrape.tmdb.* for its key/base/
// language; the other providers never inherit the TMDB API key because they
// talk to a different service.
func adultOptionsFromConfig(c config.ScrapeConfig) *scrape.AdultOptions {
	a := c.Adult
	if !a.Enabled || strings.TrimSpace(a.Provider) == "" {
		return nil
	}
	opts := &scrape.AdultOptions{
		Enabled:     true,
		Provider:    strings.TrimSpace(a.Provider),
		APIBase:     strings.TrimSpace(a.APIBase),
		APIKey:      a.APIKey,
		Providers:   append([]string(nil), a.Providers...),
		Language:    strings.TrimSpace(a.Language),
		Sites:       a.Sites,
		Timeout:     time.Duration(a.TimeoutSeconds) * time.Second,
		Concurrency: a.Concurrency,
		Template:    a.Template,
		ImageBase:   c.TMDB.ImageBase,
		Proxy:       scrape.ProxyConfig{Mode: c.Proxy.Mode, URL: c.Proxy.URL},
	}
	if opts.Timeout <= 0 {
		opts.Timeout = 15 * time.Second
	}
	if opts.Concurrency <= 0 {
		opts.Concurrency = 1
	}
	if strings.EqualFold(opts.Provider, "tmdb") {
		if opts.APIKey == "" {
			opts.APIKey = c.TMDB.APIKey
		}
		if opts.APIBase == "" {
			opts.APIBase = c.TMDB.APIBase
		}
		base, useProxy := tmdbproxy.Resolve(opts.APIKey, opts.APIBase)
		opts.APIBase = base
		opts.UseProxy = useProxy
		if opts.ImageBase == "" {
			opts.ImageBase = c.TMDB.ImageBase
		}
	}
	if opts.Language == "" {
		opts.Language = c.TMDB.Language
	}
	return opts
}

// adultScrapeOptions returns the adult options for the current config, or nil
// when adult scraping is disabled.
func (d *Daemon) adultScrapeOptions() *scrape.AdultOptions {
	return adultOptionsFromConfig(d.scrapeConfig())
}

// ScrapeStatus implements ui.Backend.
func (d *Daemon) ScrapeStatus() ui.ScrapeStatus {
	c := d.scrapeConfig()
	roots := make([]string, 0, len(c.Roots))
	for _, r := range c.Roots {
		roots = append(roots, r.Path)
	}
	counts := map[string]int{}
	adultUnscraped := 0
	if st := d.local.Load(); st != nil {
		if m, err := st.Counts(0, d.uiVisibility()); err == nil {
			for k, v := range m {
				counts[string(k)] = v
			}
		}
		adultUnscraped, _ = st.UnscrapedAdultCount()
	}
	d.scrapeMu.Lock()
	st := ui.ScrapeStatus{
		Roots: roots, Counts: counts, Running: d.scrapeRunning, Phase: d.scrapePhase,
		Total: d.scrapeTotal, Done: d.scrapeDone, Matched: d.scrapeMatched,
		Failed: d.scrapeFailed, Current: d.scrapeCurrent, Error: d.scrapeErr,
		Dirs: d.scrapeDirs, EmptyDirs: d.scrapeEmpty,
		TMDB: tmdbAvailable(c), DB: c.DB, AdultUnscraped: adultUnscraped,
	}
	d.scrapeMu.Unlock()
	d.identifyMu.Lock()
	st.IdentifyRunning, st.IdentifyCurrent = d.identifyRunning, d.identifyCurrent
	st.IdentifyDone, st.IdentifyTotal = d.identifyDone, d.identifyTotal
	st.IdentifyError, st.IdentifyFinished = d.identifyErr, d.identifyFinished
	d.identifyMu.Unlock()
	d.repairMu.Lock()
	st.RepairRunning, st.RepairCurrent = d.repairRunning, d.repairCurrent
	st.RepairDone, st.RepairTotal = d.repairDone, d.repairTotal
	st.RepairFixed, st.RepairError, st.RepairFinished = d.repairFixed, d.repairErr, d.repairFinished
	d.repairMu.Unlock()
	d.artworkMu.Lock()
	st.Artwork = d.artworkStatus
	d.artworkMu.Unlock()
	return st
}

// ScrapeStart implements ui.Backend. root may be empty to scan every
// configured root.
func (d *Daemon) ScrapeStart(root string) error {
	st := d.local.Load()
	if st == nil {
		return i18n.Errorf(i18n.KeyLibraryLocalDisabled)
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
		return i18n.Errorf(i18n.KeyLibraryNoFolders)
	}
	matcher, err := d.newMatcher()
	if err != nil {
		return err
	}
	adultOpts := adultOptionsFromConfig(c)

	d.scrapeMu.Lock()
	if d.scrapeRunning {
		d.scrapeMu.Unlock()
		return i18n.Errorf(i18n.KeyScrapeAlreadyRunning)
	}
	ctx, cancel := context.WithCancel(context.Background())
	d.scrapeRunning = true
	d.scrapeCancel = cancel
	d.scrapePhase, d.scrapeCurrent, d.scrapeErr = "scan", "", ""
	d.scrapeTotal, d.scrapeDone, d.scrapeMatched, d.scrapeFailed = 0, 0, 0, 0
	d.scrapeDirs, d.scrapeEmpty = 0, 0
	d.scrapeMu.Unlock()
	d.publishScrape()

	var exporter *scrape.Exporter
	if c.WriteNFO || c.DownloadImages {
		exporter = scrape.NewExporter(scrape.ExportOptions{
			NFO: c.WriteNFO, Images: c.DownloadImages, ImageBase: c.TMDB.ImageBase,
			Proxy: scrape.ProxyConfig{Mode: c.Proxy.Mode, URL: c.Proxy.URL},
		})
	}
	d.safeGo("scrape", func() { d.runScrape(ctx, st, roots, matcher, adultOpts, exporter) })
	return nil
}

func (d *Daemon) runScrape(ctx context.Context, st *scrape.Store, roots []string, matcher scrape.Matcher, adultOpts *scrape.AdultOptions, exporter *scrape.Exporter) {
	engine := &scrape.Engine{Store: st}
	var lastErr error
	var warning string
	// The grid follows a scan through library events. Publishing on every
	// progress tick would make the shell refetch constantly, so throttle it.
	var lastLibraryPublish time.Time
	for _, root := range roots {
		// The database is authoritative for a library's type; the config only
		// seeds it. Looking it up here stops a page-triggered scan of a
		// disabled library from resetting its kind to "auto".
		kind := "auto"
		adultRoot := false
		lib, libErr := st.LibraryByRoot(root)
		if libErr == nil {
			if lib.Kind != "" {
				kind = lib.Kind
			}
			adultRoot = lib.Adult
		}
		for _, r := range d.scrapeConfig().Roots {
			if r.Path == root {
				if libErr != nil && r.Kind != "" {
					kind = r.Kind
				}
				// scrape.roots[].adult (seeded into the library row, or set
				// directly in the config) marks new items as adult.
				if r.Adult {
					adultRoot = true
				}
			}
		}
		var src source.Source
		var scanRoot string
		var sourceID int64
		if lib, lerr := st.LibraryByRoot(root); lerr == nil && lib.SourceID > 0 {
			sourceID = lib.SourceID
			if _, p, ok := parseSourceLibraryRoot(root); ok {
				scanRoot = p
			}
			resolved, serr := d.sourceByID(lib.SourceID)
			if serr != nil {
				lastErr = serr
				break
			}
			src = resolved
		}
		runExporter := exporter
		cinemaFolder := ""
		if src == nil {
			if cfg := d.config(); cfg != nil {
				cinemaFolder = cfg.Playback.Cinema.Folder
			}
		}
		noNFO := !d.scrapeConfig().ReuseNFO
		if src != nil {
			runExporter = nil
			noNFO = true
		}
		res, err := engine.Run(ctx, scrape.RunOptions{
			Root: root, Kind: kind, Matcher: matcher, Exporter: runExporter,
			NoNFOReuse:    noNFO,
			Source:        src,
			ScanRoot:      scanRoot,
			SourceID:      sourceID,
			Adult:         adultRoot,
			AdultOptions:  adultOpts,
			CinemaFolder:  cinemaFolder,
			GenreLanguage: d.scrapeConfig().TMDB.Language,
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
				d.publishScrape()
				if time.Since(lastLibraryPublish) >= 2*time.Second {
					lastLibraryPublish = time.Now()
					d.publishLibrary()
				}
			},
		})
		if err != nil {
			lastErr = err
			break
		}
		if res != nil && res.Warning != "" {
			warning = res.Warning
			d.log.Warn("scrape partial", slog.String("warning", warning))
		}
		if ctx.Err() != nil {
			break
		}
	}
	if ctx.Err() == nil && lastErr == nil {
		// The scanner runs root by root; now that every root is in, join the
		// same movie/episode and the same show's split seasons.
		if n, err := st.MergeDuplicates(); err != nil {
			d.log.Warn("duplicate merge failed", slog.String("err", err.Error()))
		} else if n > 0 {
			d.log.Info("merged duplicate library items", slog.Int("keys", n))
			d.publishLibrary()
		}
		if warning == "" {
			if n, err := scrape.BackfillYears(ctx, st, matcher, 500); n > 0 {
				d.log.Info("year backfill finished", slog.Int("items", n))
			} else if err != nil && ctx.Err() == nil {
				d.log.Warn("year backfill stopped", slog.String("err", err.Error()))
			}
			if n, err := scrape.BackfillCertifications(ctx, st, matcher, 500); n > 0 {
				d.log.Info("certification backfill finished", slog.Int("items", n))
			} else if err != nil && ctx.Err() == nil {
				d.log.Warn("certification backfill stopped", slog.String("err", err.Error()))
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
	}
	d.scrapeMu.Lock()
	cancelled := ctx.Err() != nil
	d.scrapeRunning = false
	d.scrapePhase = ""
	d.scrapeCurrent = ""
	if ctx.Err() != nil {
		d.scrapeErr = i18n.T(i18n.Default(), i18n.KeyScrapeCancelled)
	} else if lastErr != nil {
		d.scrapeErr = lastErr.Error()
		d.log.Error("scrape failed", slog.String("err", lastErr.Error()))
	} else if warning != "" {
		d.scrapeErr = warning
	}
	if cancel := d.scrapeCancel; cancel != nil {
		cancel()
		d.scrapeCancel = nil
	}
	d.scrapeMu.Unlock()
	d.publishScrape()
	d.publishLibrary() // items were added, removed or re-matched
	if lastErr == nil && matcher != nil && !cancelled {
		_ = d.queueArtwork(st, false)
	}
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
		return nil, i18n.Errorf(i18n.KeyScrapeNoAPIKey)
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

// LocalItemImages lists the poster and backdrop paths TMDB offers for a
// matched item, with the item's current choice first. For an episode the
// candidates are its still images (stored in the item's poster path) from the
// parent series' TMDB id, season and episode number. The UI turns each path
// into a proxied URL; saving writes one back through SetLocalItemImages.
func (d *Daemon) LocalItemImages(ctx context.Context, itemID int64) (posters, backdrops []string, err error) {
	st := d.local.Load()
	if st == nil {
		return nil, nil, i18n.Errorf(i18n.KeyLibraryLocalDisabled)
	}
	it, err := st.GetItem(itemID)
	if err != nil {
		return nil, nil, err
	}
	if it.Kind == scrape.KindEpisode {
		if it.SeriesKey == "" || it.Season <= 0 || it.Episode <= 0 {
			return nil, nil, i18n.Errorf(i18n.KeyLibraryImagesNotMatched)
		}
		series, serr := st.ItemByKey(scrape.KindSeries, it.SeriesKey)
		if serr != nil {
			return nil, nil, serr
		}
		if series == nil || series.TMDBID <= 0 {
			return nil, nil, i18n.Errorf(i18n.KeyLibraryImagesNotMatched)
		}
		m, merr := d.newMatcher()
		if merr != nil {
			return nil, nil, merr
		}
		if m == nil {
			return nil, nil, i18n.Errorf(i18n.KeyScrapeNoAPIKey)
		}
		tm, ok := m.(*scrape.TMDB)
		if !ok {
			return nil, nil, errors.New("unexpected matcher")
		}
		stills, eerr := tm.EpisodeImages(ctx, series.TMDBID, it.Season, it.Episode)
		if eerr != nil {
			return nil, nil, eerr
		}
		return imagePaths(stills, it.Poster), nil, nil
	}
	if it.TMDBID <= 0 {
		return nil, nil, i18n.Errorf(i18n.KeyLibraryImagesNotMatched)
	}
	m, err := d.newMatcher()
	if err != nil {
		return nil, nil, err
	}
	if m == nil {
		return nil, nil, i18n.Errorf(i18n.KeyScrapeNoAPIKey)
	}
	tm, ok := m.(*scrape.TMDB)
	if !ok {
		return nil, nil, errors.New("unexpected matcher")
	}
	var images scrape.Images
	if it.Kind == scrape.KindSeries {
		detail, derr := tm.TV(ctx, it.TMDBID)
		if derr != nil {
			return nil, nil, derr
		}
		images = detail.Images
	} else {
		detail, derr := tm.Movie(ctx, it.TMDBID)
		if derr != nil {
			return nil, nil, derr
		}
		images = detail.Images
	}
	return imagePaths(images.Posters, it.Poster), imagePaths(images.Backdrops, it.Backdrop), nil
}

// imagePaths flattens a TMDB image list, keeping the item's current choice
// first even when the language filter dropped it.
func imagePaths(list []scrape.Image, current string) []string {
	seen := map[string]struct{}{}
	out := make([]string, 0, len(list)+1)
	if current != "" {
		out = append(out, current)
		seen[current] = struct{}{}
	}
	for _, img := range list {
		if img.FilePath == "" {
			continue
		}
		if _, ok := seen[img.FilePath]; ok {
			continue
		}
		seen[img.FilePath] = struct{}{}
		out = append(out, img.FilePath)
		if len(out) >= 24 {
			break
		}
	}
	return out
}

// EditLocalItem saves the user-edited metadata of a local item and publishes
// the change so open grids and the detail page reload. A non-nil UserRating
// updates the personal rating separately from the TMDB rating and, when it
// changed, is recorded in the Trakt sync outbox.
func (d *Daemon) EditLocalItem(itemID int64, meta scrape.ItemMetadata) error {
	st := d.local.Load()
	if st == nil {
		return i18n.Errorf(i18n.KeyLibraryLocalDisabled)
	}
	if _, err := st.GetItem(itemID); err != nil {
		return err
	}
	oldRating := 0
	if meta.UserRating != nil {
		if r := *meta.UserRating; r < 0 || r > 10 {
			return fmt.Errorf("scrape: user rating %d out of range (0..10)", r)
		}
		var err error
		if oldRating, err = st.UserRating(itemID); err != nil {
			return err
		}
	}
	if err := st.SetItemMetadata(itemID, meta); err != nil {
		return err
	}
	if meta.UserRating != nil && *meta.UserRating != oldRating {
		if err := st.SetUserRating(itemID, *meta.UserRating); err != nil {
			return err
		}
		it, err := st.GetItem(itemID)
		if err != nil {
			return err
		}
		op, value := "clear", 0.0
		if *meta.UserRating > 0 {
			op, value = "set", float64(*meta.UserRating)
		}
		if _, ok := d.enqueueTraktChange(st, it, "rating", op, value, time.Now().Unix()); ok {
			d.requestTraktSync()
		}
	}
	d.publishLibrary(itemID)
	return nil
}

// SetLocalItemImages writes the chosen poster/backdrop paths of a local item.
// Episodes keep their selected still in the poster column.
func (d *Daemon) SetLocalItemImages(itemID int64, poster, backdrop string) error {
	st := d.local.Load()
	if st == nil {
		return i18n.Errorf(i18n.KeyLibraryLocalDisabled)
	}
	if _, err := st.GetItem(itemID); err != nil {
		return err
	}
	if err := st.SetItemImages(itemID, poster, backdrop); err != nil {
		return err
	}
	d.publishLibrary(itemID)
	return nil
}

// identifyTask is one queued manual identification.
type identifyTask struct {
	itemID int64
	tmdbID int64
	state  scrape.MatchState
	title  string
}

// enqueueIdentify validates and queues a manual match. It returns as soon as
// the job is queued: the work continues in the daemon when the settings window
// is closed, and the page follows it through ScrapeStatus.
func (d *Daemon) enqueueIdentify(t identifyTask) error {
	d.identifyMu.Lock()
	if d.identifyQueue == nil {
		d.identifyQueue = make(chan identifyTask, 64)
		go d.identifyWorker(d.identifyQueue)
	}
	if !d.identifyRunning && d.identifyDone >= d.identifyTotal {
		d.identifyDone, d.identifyTotal, d.identifyErr = 0, 0, ""
	}
	d.identifyTotal++
	ch := d.identifyQueue
	d.identifyMu.Unlock()
	select {
	case ch <- t:
		return nil
	default:
		d.identifyMu.Lock()
		d.identifyTotal--
		d.identifyMu.Unlock()
		return i18n.Errorf(i18n.KeyLibraryQueueFull)
	}
}

func (d *Daemon) identifyWorker(ch <-chan identifyTask) {
	for t := range ch {
		d.identifyMu.Lock()
		d.identifyRunning, d.identifyCurrent, d.identifyErr = true, t.title, ""
		d.identifyMu.Unlock()
		d.refreshTray()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		err := func() (err error) {
			defer func() {
				if r := recover(); r != nil {
					err = i18n.Errorf(i18n.KeyScrapeIdentifyFailed, r)
				}
			}()
			return d.matchItem(ctx, t.itemID, t.tmdbID, t.state, true)
		}()
		cancel()
		d.identifyMu.Lock()
		d.identifyDone++
		if err != nil {
			d.identifyErr = err.Error()
		}
		if d.identifyDone >= d.identifyTotal {
			d.identifyRunning = false
		}
		d.identifyFinished++
		d.identifyMu.Unlock()
		if err == nil {
			d.publishLibrary(t.itemID)
		}
		d.refreshTray()
	}
}

// repairHint finds an explicit {tmdb-...} annotation on a path or its parents.
func repairHint(p string) int64 {
	d := p
	for depth := 0; depth < 3; depth++ {
		if id := scrape.TMDBHint(filepath.Base(d)); id > 0 {
			return id
		}
		parent := filepath.Dir(d)
		if parent == d {
			break
		}
		d = parent
	}
	return 0
}

// matchUpdateFromItem converts a matched Item into the store's update shape.
func matchUpdateFromItem(it *scrape.Item) scrape.MatchUpdate {
	return scrape.MatchUpdate{
		Title: it.Title, Year: it.Year, EndYear: it.EndYear, Status: it.Status,
		Overview: it.Overview, Poster: it.Poster, Backdrop: it.Backdrop, Logo: it.Logo,
		Certification: it.Certification,
		CollectionID:  it.CollectionID, CollectionName: it.CollectionName,
		CollectionPoster: it.CollectionPoster, CollectionBackdrop: it.CollectionBackdrop,
		Rating: it.Rating, Runtime: it.Runtime, Genres: it.Genres, People: it.People,
		TMDBID: it.TMDBID, State: it.State, Score: it.Score,
	}
}

// ScrapeRepair starts a background pass that refetches details for matched
// items with missing metadata and retries failed matches.
func (d *Daemon) ScrapeRepair() error {
	st := d.local.Load()
	if st == nil {
		return i18n.Errorf(i18n.KeyLibraryLocalDisabled)
	}
	m, err := d.newMatcher()
	if err != nil {
		return err
	}
	if m == nil {
		return i18n.Errorf(i18n.KeyScrapeNoAPIKey)
	}
	d.scrapeMu.Lock()
	scanning := d.scrapeRunning
	d.scrapeMu.Unlock()
	d.identifyMu.Lock()
	identifying := d.identifyRunning
	d.identifyMu.Unlock()
	d.repairMu.Lock()
	if d.repairRunning || scanning || identifying {
		d.repairMu.Unlock()
		return i18n.Errorf(i18n.KeyLibraryTaskRunning)
	}
	d.repairRunning = true
	d.repairCurrent, d.repairErr = "", ""
	d.repairDone, d.repairTotal, d.repairFixed = 0, 0, 0
	d.repairMu.Unlock()
	d.refreshTray()
	d.safeGo("repair metadata", func() { d.runRepair(st, m) })
	return nil
}

func (d *Daemon) runRepair(st *scrape.Store, m scrape.Matcher) {
	defer func() {
		d.repairMu.Lock()
		d.repairRunning = false
		d.repairFinished++
		d.repairMu.Unlock()
		d.publishLibrary() // repaired metadata changes what the grid renders
		d.refreshTray()
	}()
	missing, err := st.ItemsMissingMetadata(5000)
	if err != nil {
		d.setRepairErr(err)
		return
	}
	failed, err := st.ItemsFailed(5000)
	if err != nil {
		d.setRepairErr(err)
		return
	}
	// Repair only talks to the regular TMDB matcher; adult items are owned by
	// the adult scraper and must never fall back to it (they can be scraped
	// through the manual adult-scrape action instead).
	withoutAdult := func(items []scrape.Item) []scrape.Item {
		out := items[:0]
		for _, it := range items {
			if !it.Adult {
				out = append(out, it)
			}
		}
		return out
	}
	missing = withoutAdult(missing)
	failed = withoutAdult(failed)
	all := make([]scrape.Item, 0, len(missing)+len(failed))
	all = append(all, missing...)
	all = append(all, failed...)
	d.repairMu.Lock()
	d.repairTotal = len(all)
	d.repairMu.Unlock()
	base := d.ctx
	if base == nil {
		base = context.Background()
	}
	for i := range all {
		it := &all[i]
		d.repairMu.Lock()
		d.repairCurrent = it.DisplayTitle()
		d.repairMu.Unlock()
		ctx, cancel := context.WithTimeout(base, 3*time.Minute)
		ok := false
		var rerr error
		if it.TMDBID > 0 {
			state := it.State
			if state != scrape.MatchAuto && state != scrape.MatchManual {
				state = scrape.MatchAuto
			}
			rerr = d.matchItem(ctx, it.ID, it.TMDBID, state, false)
			if rerr == nil {
				if after, aerr := st.GetItem(it.ID); aerr == nil {
					ok = metadataChanged(it, after)
				}
			}
		} else {
			var hint int64
			if len(it.Paths) > 0 {
				hint = repairHint(it.Paths[0])
			}
			cand := &scrape.Item{
				ID: it.ID, LibraryID: it.LibraryID, Key: it.Key, Kind: it.Kind,
				Title: it.Title, Year: it.Year, Paths: it.Paths, TMDBHint: hint,
			}
			rerr = scrape.MatchItem(ctx, m, cand)
			if rerr == nil && cand.State == scrape.MatchAuto {
				if uerr := st.UpdateMatch(it.ID, matchUpdateFromItem(cand)); uerr != nil {
					rerr = uerr
				} else {
					if cand.Kind == scrape.KindSeries {
						_ = st.UpdateSeriesEpisodes(cand.Key, cand.Genres, cand.State, cand.Score)
					}
					ok = true
				}
			}
		}
		cancel()
		d.repairMu.Lock()
		d.repairDone++
		if rerr != nil && d.repairErr == "" {
			d.repairErr = rerr.Error()
		}
		if ok {
			d.repairFixed++
		}
		d.repairMu.Unlock()
	}
}

// metadataChanged reports whether a detail refetch filled anything.
func metadataChanged(before, after *scrape.Item) bool {
	return before.Poster != after.Poster || before.Backdrop != after.Backdrop ||
		before.Overview != after.Overview || before.Year != after.Year ||
		before.EndYear != after.EndYear || before.Status != after.Status ||
		before.Runtime != after.Runtime || before.Logo != after.Logo ||
		before.Certification != after.Certification ||
		before.CollectionID != after.CollectionID || before.CollectionName != after.CollectionName ||
		before.CollectionChecked != after.CollectionChecked ||
		!slices.Equal(before.Genres, after.Genres) || !slices.Equal(before.People, after.People)
}

func (d *Daemon) setRepairErr(err error) {
	d.repairMu.Lock()
	d.repairErr = err.Error()
	d.repairMu.Unlock()
}

// ScrapeMatch applies a TMDB match by id (manual correction). The work is
// queued and runs in the background.
func (d *Daemon) ScrapeMatch(ctx context.Context, itemID, tmdbID int64) error {
	st := d.local.Load()
	if st == nil {
		return i18n.Errorf(i18n.KeyLibraryLocalDisabled)
	}
	if tmdbID <= 0 {
		return i18n.Errorf(i18n.KeyScrapeInvalidTMDBID)
	}
	it, err := st.GetItem(itemID)
	if err != nil {
		return err
	}
	return d.enqueueIdentify(identifyTask{itemID: itemID, tmdbID: tmdbID, state: scrape.MatchManual, title: it.DisplayTitle()})
}

// ScrapeRefresh re-fetches metadata for the item's current TMDB id without
// changing how it was matched. The card menu's "刷新元数据" must not silently
// turn an automatic match into a manual one.
func (d *Daemon) ScrapeRefresh(ctx context.Context, itemID int64) error {
	st := d.local.Load()
	if st == nil {
		return i18n.Errorf(i18n.KeyLibraryLocalDisabled)
	}
	it, err := st.GetItem(itemID)
	if err != nil {
		return err
	}
	if it.TMDBID == 0 {
		return i18n.Errorf(i18n.KeyLibraryNotMatched)
	}
	state := it.State
	if state != scrape.MatchAuto && state != scrape.MatchManual {
		state = scrape.MatchAuto
	}
	return d.enqueueIdentify(identifyTask{itemID: itemID, tmdbID: it.TMDBID, state: state, title: it.DisplayTitle()})
}

func (d *Daemon) matchItem(ctx context.Context, itemID, tmdbID int64, state scrape.MatchState, exportSidecars bool) error {
	st := d.local.Load()
	if st == nil {
		return i18n.Errorf(i18n.KeyLibraryLocalDisabled)
	}
	it, err := st.GetItem(itemID)
	if err != nil {
		return err
	}
	// A manual re-match must not rewrite an adult item's NFO without its adult
	// fields: GetItem does not load adult_meta, so attach the stored payload
	// before exporting. The exporter still skips private items.
	if it.Adult {
		if _, payload, aerr := st.AdultMeta(it.ID); aerr == nil && payload != "" {
			it.AdultMeta = payload
		}
	}
	m, err := d.newMatcher()
	if err != nil {
		return err
	}
	if m == nil {
		return i18n.Errorf(i18n.KeyScrapeNoAPIKey)
	}
	tm, ok := m.(*scrape.TMDB)
	if !ok {
		return errors.New("unexpected matcher")
	}
	c := d.scrapeConfig()
	var exporter *scrape.Exporter
	if exportSidecars {
		exporter = scrape.NewExporter(scrape.ExportOptions{
			NFO: c.WriteNFO, Images: c.DownloadImages, ImageBase: c.TMDB.ImageBase,
			Overwrite: it.TMDBID != tmdbID, // refreshing the same match must not overwrite local artwork
			Proxy:     scrape.ProxyConfig{Mode: c.Proxy.Mode, URL: c.Proxy.URL},
		})
	}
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
			Rating: mv.Rating, Runtime: mv.Runtime,
			Genres: scrape.NormalizeGenreNames(scrape.GenreNames(mv.Genres), c.TMDB.Language),
			People: scrape.PeopleFromCredits(mv.Credits),
			TMDBID: tmdbID, State: state, Score: 1,
		}); err != nil {
			return err
		}
		it.CollectionID, it.CollectionName = collectionID, collectionName
		it.CollectionPoster, it.CollectionBackdrop = collectionPoster, collectionBackdrop
		it.CollectionChecked = true
		it.Title, it.Overview, it.Poster, it.Backdrop, it.Logo = mv.Title, mv.Overview, mv.PosterPath, mv.Backdrop, mv.Logo
		it.Year = max(scrape.YearOf(mv.Release), it.Year)
		it.Rating, it.Runtime, it.Genres, it.People = mv.Rating, mv.Runtime, scrape.NormalizeGenreNames(scrape.GenreNames(mv.Genres), c.TMDB.Language), scrape.PeopleFromCredits(mv.Credits)
		it.State, it.TMDBID = state, tmdbID
		if exporter != nil {
			if saved, err := st.GetItem(it.ID); err == nil {
				it.Poster, it.Backdrop = saved.Poster, saved.Backdrop
			}
			exporter.Export(ctx, []*scrape.Item{it}, nil)
		}
		return nil
	case scrape.KindSeries:
		tv, err := tm.TV(ctx, tmdbID)
		if err != nil {
			return err
		}
		genres := scrape.NormalizeGenreNames(scrape.GenreNames(tv.Genres), c.TMDB.Language)
		if err := st.UpdateMatch(itemID, scrape.MatchUpdate{
			Title: tv.Name, Year: max(scrape.YearOf(tv.FirstAir), 0), EndYear: max(scrape.YearOf(tv.LastAir), 0),
			Status: tv.Status, Overview: tv.Overview, Poster: tv.PosterPath, Backdrop: tv.Backdrop, Logo: tv.Logo,
			Rating: tv.Rating, Genres: genres, People: scrape.PeopleFromCredits(tv.Credits),
			TMDBID: tmdbID, State: state, Score: 1,
		}); err != nil {
			return err
		}
		if err := st.UpdateSeriesEpisodes(it.Key, genres, state, 1); err != nil {
			return err
		}
		it.Title, it.Overview, it.Poster, it.Backdrop, it.Logo = tv.Name, tv.Overview, tv.PosterPath, tv.Backdrop, tv.Logo
		it.Year, it.EndYear, it.Status = max(scrape.YearOf(tv.FirstAir), it.Year), max(scrape.YearOf(tv.LastAir), it.EndYear), tv.Status
		it.Rating, it.Genres, it.People, it.State, it.TMDBID = tv.Rating, genres, scrape.PeopleFromCredits(tv.Credits), state, tmdbID
		if exporter != nil {
			if saved, err := st.GetItem(it.ID); err == nil {
				it.Poster, it.Backdrop = saved.Poster, saved.Backdrop
			}
			exporter.Export(ctx, []*scrape.Item{it}, nil)
		}
		if exportSidecars {
			_ = d.queueArtwork(st, false)
		}
		return nil
	}
	return i18n.Errorf(i18n.KeyScrapeUnsupportedMatch)
}

// ManualAdultScrape implements ui.Backend: it runs the configured adult
// scraper for the given item ids (all visible adult items when ids is empty).
// It returns how many items were scraped successfully and how many failed. It
// returns ui.ErrAdultScraperDisabled while scrape.adult.enabled is off.
func (d *Daemon) ManualAdultScrape(ctx context.Context, ids []int64) (processed, failed int, err error) {
	st := d.local.Load()
	if st == nil {
		return 0, 0, i18n.Errorf(i18n.KeyLibraryLocalDisabled)
	}
	c := d.scrapeConfig()
	opts := adultOptionsFromConfig(c)
	if opts == nil {
		return 0, 0, ui.ErrAdultScraperDisabled
	}
	scraper, err := scrape.NewAdultScraper(*opts)
	if err != nil {
		return 0, 0, err
	}
	vis := scrape.Visibility{IncludePrivate: d.PrivateUnlocked(), IncludeAdult: true}
	var items []*scrape.Item
	if len(ids) > 0 {
		seen := make(map[int64]struct{}, len(ids))
		for _, id := range ids {
			if id <= 0 {
				continue
			}
			if _, dup := seen[id]; dup {
				continue
			}
			seen[id] = struct{}{}
			it, ierr := st.GetItem(id)
			if ierr != nil {
				failed++
				continue
			}
			if it == nil || !it.Adult {
				continue
			}
			if it.Private && !vis.IncludePrivate {
				continue
			}
			items = append(items, it)
		}
	} else {
		list, _, lerr := st.ListItems(scrape.Query{Kind: scrape.KindAny, Limit: 5000, Visibility: vis})
		if lerr != nil {
			return 0, 0, lerr
		}
		for i := range list {
			if list[i].Adult {
				cp := list[i]
				items = append(items, &cp)
			}
		}
	}
	if len(items) == 0 {
		return 0, 0, nil
	}
	workers := opts.Concurrency
	if workers < 1 {
		workers = 1
	}
	if workers > len(items) {
		workers = len(items)
	}
	var mu sync.Mutex
	var succeeded []*scrape.Item
	jobs := make(chan *scrape.Item)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for it := range jobs {
				if ctx.Err() != nil {
					return
				}
				_, serr := scrape.ScrapeAdultItem(ctx, st, scraper, it)
				mu.Lock()
				if serr != nil {
					failed++
				} else {
					processed++
					succeeded = append(succeeded, it)
				}
				mu.Unlock()
			}
		}()
	}
send:
	for _, it := range items {
		select {
		case jobs <- it:
		case <-ctx.Done():
			break send
		}
	}
	close(jobs)
	wg.Wait()
	d.publishLibrary()
	d.publishScrape()
	if ctx.Err() != nil {
		return processed, failed, ctx.Err()
	}
	// Like a manual match, write sidecars for the scraped items when the user
	// enabled NFO/artwork export.
	if len(succeeded) > 0 && (c.WriteNFO || c.DownloadImages) {
		exporter := scrape.NewExporter(scrape.ExportOptions{
			NFO: c.WriteNFO, Images: c.DownloadImages, ImageBase: c.TMDB.ImageBase,
			Overwrite: true,
			Proxy:     scrape.ProxyConfig{Mode: c.Proxy.Mode, URL: c.Proxy.URL},
		})
		exporter.Export(ctx, succeeded, nil)
	}
	return processed, failed, nil
}

// SetLocalItemFlags implements ui.Backend: it marks items private and/or adult
// in one transaction. Nil pointers leave the corresponding flag unchanged.
func (d *Daemon) SetLocalItemFlags(ids []int64, private, adult *bool) error {
	st := d.local.Load()
	if st == nil {
		return i18n.Errorf(i18n.KeyLibraryLocalDisabled)
	}
	if len(ids) == 0 {
		return nil
	}
	if private != nil {
		if err := st.SetPrivate(ids, *private); err != nil {
			return err
		}
	}
	if adult != nil {
		if err := st.SetAdult(ids, *adult); err != nil {
			return err
		}
	}
	d.publishLibrary()
	if adult != nil {
		d.publishScrape()
	}
	return nil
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

// parseSourceLibraryRoot splits a stored remote library root such as
// "source://2/Movies" into its source id and VFS path.
func parseSourceLibraryRoot(root string) (int64, string, bool) {
	if !strings.HasPrefix(root, "source://") {
		return 0, "", false
	}
	rest := strings.TrimPrefix(root, "source://")
	i := strings.IndexByte(rest, '/')
	if i <= 0 {
		return 0, "", false
	}
	id, err := strconv.ParseInt(rest[:i], 10, 64)
	if err != nil || id <= 0 {
		return 0, "", false
	}
	p := rest[i:]
	if p == "" {
		p = "/"
	}
	return id, p, true
}
