package daemon

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/fsnotify/fsnotify"

	"github.com/EasyTidy/MeowFlix/pkg/scrape"
)

const watchDebounce = 3 * time.Second

func (d *Daemon) mediaWatchEnabled() bool {
	return d.scrapeConfig().Watch.Enabled
}

// reconfigureMediaWatch restarts the folder watcher using the current
// libraries and watch setting. Safe to call when the daemon is not running or
// the setting is disabled.
func (d *Daemon) reconfigureMediaWatch() {
	d.mediaWatchMu.Lock()
	defer d.mediaWatchMu.Unlock()
	if d.mediaWatchCancel != nil {
		d.mediaWatchCancel()
		d.mediaWatchCancel = nil
		if d.mediaWatchDone != nil {
			select {
			case <-d.mediaWatchDone:
			case <-time.After(time.Second):
			}
		}
		d.mediaWatchDone = nil
	}
	if d.ctx == nil || d.local.Load() == nil || !d.mediaWatchEnabled() {
		return
	}
	ctx, cancel := context.WithCancel(d.ctx)
	done := make(chan struct{})
	d.mediaWatchCancel, d.mediaWatchDone = cancel, done
	go func() {
		defer close(done)
		d.runMediaWatch(ctx)
	}()
}

type watchedLibrary struct {
	lib  scrape.Library
	root string
}

func (d *Daemon) watchLibraries() []watchedLibrary {
	st := d.local.Load()
	if st == nil {
		return nil
	}
	libs, err := st.Libraries()
	if err != nil {
		return nil
	}
	out := make([]watchedLibrary, 0, len(libs))
	for _, l := range libs {
		if !l.Enabled || l.SourceID > 0 || strings.HasPrefix(l.Root, "source://") {
			continue
		}
		root := filepath.Clean(l.Root)
		if fi, err := os.Stat(root); err != nil || !fi.IsDir() {
			continue
		}
		out = append(out, watchedLibrary{lib: l, root: root})
	}
	return out
}

func (d *Daemon) runMediaWatch(ctx context.Context) {
	targets := d.watchLibraries()
	if len(targets) == 0 {
		return
	}
	w, err := fsnotify.NewWatcher()
	if err != nil {
		d.log.Warn("media folder watcher unavailable", slog.String("err", err.Error()))
		return
	}
	defer w.Close()

	addTree := func(path string, emit bool, pending map[int64]map[string]struct{}, libID int64) {
		_ = filepath.WalkDir(path, func(p string, de fs.DirEntry, err error) error {
			if ctx.Err() != nil {
				return filepath.SkipAll
			}
			if err != nil {
				return nil
			}
			if !de.IsDir() {
				if emit && scrape.IsVideoFile(de.Name()) {
					addPending(pending, libID, p)
				}
				return nil
			}
			if p != path {
				if scrape.IsIgnoredDir(de.Name()) || scrape.IsExtrasDir(de.Name()) {
					return filepath.SkipDir
				}
			}
			if err := w.Add(p); err != nil && d.log != nil {
				d.log.Warn("watch media folder failed", slog.String("path", p), slog.String("err", err.Error()))
			}
			return nil
		})
	}

	pending := map[int64]map[string]struct{}{}
	for _, t := range targets {
		addTree(t.root, false, pending, t.lib.ID)
	}
	var timer *time.Timer
	var timerC <-chan time.Time
	arm := func() {
		if timer != nil {
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
		}
		timer = time.NewTimer(watchDebounce)
		timerC = timer.C
	}
	findTarget := func(path string) (watchedLibrary, bool) {
		clean := filepath.Clean(path)
		var best watchedLibrary
		found := false
		for _, t := range targets {
			if clean == t.root || strings.HasPrefix(clean, t.root+string(filepath.Separator)) {
				if !found || len(t.root) > len(best.root) {
					best, found = t, true
				}
			}
		}
		return best, found
	}
	handleEvent := func(ev fsnotify.Event) {
		if ev.Op&(fsnotify.Create|fsnotify.Rename|fsnotify.Write) == 0 {
			return
		}
		target, ok := findTarget(ev.Name)
		if !ok {
			return
		}
		p := filepath.Clean(ev.Name)
		fi, err := os.Stat(p)
		if err != nil {
			return
		}
		if fi.IsDir() {
			// A newly created movie/show folder may receive files before its
			// watch is registered; walk it once and queue existing videos.
			addTree(p, true, pending, target.lib.ID)
			arm()
			return
		}
		if !scrape.IsVideoFile(filepath.Base(p)) {
			return
		}
		addPending(pending, target.lib.ID, p)
		arm()
	}

	for {
		select {
		case <-ctx.Done():
			if timer != nil {
				timer.Stop()
			}
			return
		case ev, ok := <-w.Events:
			if !ok {
				return
			}
			handleEvent(ev)
		case err, ok := <-w.Errors:
			if !ok {
				return
			}
			if d.log != nil {
				d.log.Warn("media folder watcher error", slog.String("err", err.Error()))
			}
		case <-timerC:
			timerC = nil
			batch := pending
			pending = map[int64]map[string]struct{}{}
			for libID, set := range batch {
				paths := make([]string, 0, len(set))
				for p := range set {
					paths = append(paths, p)
				}
				d.safeGo("media watch scan", func() { d.scanWatchedFiles(ctx, libID, paths) })
			}
		}
	}
}

func addPending(pending map[int64]map[string]struct{}, libID int64, path string) {
	set := pending[libID]
	if set == nil {
		set = map[string]struct{}{}
		pending[libID] = set
	}
	set[filepath.Clean(path)] = struct{}{}
}

// scanWatchedFiles incrementally scans newly detected files for one library.
// It waits for an in-progress manual scan to finish instead of racing it.
func (d *Daemon) scanWatchedFiles(ctx context.Context, libID int64, paths []string) {
	if len(paths) == 0 {
		return
	}
	d.watchScanMu.Lock()
	defer d.watchScanMu.Unlock()
	for {
		if ctx.Err() != nil {
			return
		}
		st := d.local.Load()
		if st == nil {
			return
		}
		lib, err := st.LibraryByID(libID)
		if err != nil || lib == nil || !lib.Enabled {
			return
		}
		d.scrapeMu.Lock()
		running := d.scrapeRunning
		d.scrapeMu.Unlock()
		if !running {
			break
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(2 * time.Second):
		}
	}
	st := d.local.Load()
	if st == nil {
		return
	}
	lib, err := st.LibraryByID(libID)
	if err != nil || lib == nil || !lib.Enabled {
		return
	}
	c := d.scrapeConfig()
	matcher, err := d.newMatcher()
	if err != nil && d.log != nil {
		d.log.Warn("media watch matcher failed", slog.String("err", err.Error()))
	}
	var exporter *scrape.Exporter
	if c.WriteNFO || c.DownloadImages {
		exporter = scrape.NewExporter(scrape.ExportOptions{
			NFO: c.WriteNFO, Images: c.DownloadImages, ImageBase: c.TMDB.ImageBase,
			Proxy: scrape.ProxyConfig{Mode: c.Proxy.Mode, URL: c.Proxy.URL},
		})
	}
	var lastPublish time.Time
	res, err := (&scrape.Engine{Store: st}).Run(ctx, scrape.RunOptions{
		Root: lib.Root, Kind: lib.Kind, Matcher: matcher, Exporter: exporter,
		NoNFOReuse: !c.ReuseNFO, GenreLanguage: c.TMDB.Language,
		Adult: lib.Adult, AdultOptions: adultOptionsFromConfig(c),
		Incremental: true, Paths: paths,
		Progress: func(scrape.Progress) {
			if d.ctx != nil && time.Since(lastPublish) >= 2*time.Second {
				lastPublish = time.Now()
				d.publishLibrary()
			}
		},
	})
	if err != nil {
		if d.log != nil && !errors.Is(err, context.Canceled) {
			d.log.Warn("media watch incremental scan failed", slog.String("root", lib.Root), slog.String("err", err.Error()))
		}
		return
	}
	if res != nil && d.log != nil {
		d.log.Info("media watch incremental scan finished", slog.String("root", lib.Root), slog.Int("files", len(paths)), slog.Int("items", len(res.Scan.All())))
	}
	d.publishLibrary()
	if matcher != nil {
		_ = d.queueArtwork(st, false)
	}
}
