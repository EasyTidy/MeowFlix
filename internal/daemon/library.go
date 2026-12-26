package daemon

// Media library management for the settings page, stored in SQLite like
// tinyMediaManager's library sources. The config file only seeds the database
// on first run; afterwards the database is authoritative.

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"

	"github.com/EasyTidy/MeowFlix/internal/config"
	"github.com/EasyTidy/MeowFlix/internal/i18n"
	"github.com/EasyTidy/MeowFlix/internal/ui"
	"github.com/EasyTidy/MeowFlix/pkg/scrape"
	"github.com/EasyTidy/MeowFlix/pkg/source"
	"github.com/EasyTidy/MeowFlix/pkg/tmdbproxy"
)

const (
	setTMDBKey      = "tmdb.api_key"
	setTMDBAPI      = "tmdb.api_base"
	setTMDBImage    = "tmdb.image_base"
	setTMDBLanguage = "tmdb.language"
	setWriteNFO     = "scrape.write_nfo"
	setImages       = "scrape.download_images"
	// setRootsImported records that the config's roots were imported once.
	// Without it, deleting the last library made the next reload import the
	// (still present) config root again as a new library with a new ID.
	setRootsImported = "scrape.roots_imported"
	setProxyMode     = "proxy.mode"
	setProxyURL      = "proxy.url"
	setReuseNFO      = "scrape.reuse_nfo"
	setWatchEnabled  = "scrape.watch_enabled"
)

// mergeScrapeSettings overlays the SQLite settings on the config (seeding the
// database from the config once) and imports config roots as libraries.
func (d *Daemon) mergeScrapeSettings(st *scrape.Store, c config.ScrapeConfig) config.ScrapeConfig {
	kv, err := st.Settings()
	if err != nil {
		d.log.Warn("read scrape settings", "err", err)
		return c
	}
	seed := map[string]string{}
	if _, ok := kv[setTMDBAPI]; !ok && c.TMDB.APIBase != "" {
		seed[setTMDBAPI] = c.TMDB.APIBase
	}
	if _, ok := kv[setTMDBImage]; !ok && c.TMDB.ImageBase != "" {
		seed[setTMDBImage] = c.TMDB.ImageBase
	}
	if _, ok := kv[setTMDBLanguage]; !ok && c.TMDB.Language != "" {
		seed[setTMDBLanguage] = c.TMDB.Language
	}
	if _, ok := kv[setTMDBKey]; !ok && c.TMDB.APIKey != "" {
		seed[setTMDBKey] = c.TMDB.APIKey
	}
	if _, ok := kv[setWriteNFO]; !ok {
		seed[setWriteNFO] = strconv.FormatBool(c.WriteNFO)
	}
	if _, ok := kv[setImages]; !ok {
		seed[setImages] = strconv.FormatBool(c.DownloadImages)
	}
	if _, ok := kv[setReuseNFO]; !ok {
		seed[setReuseNFO] = strconv.FormatBool(c.ReuseNFO)
	}
	if _, ok := kv[setWatchEnabled]; !ok {
		seed[setWatchEnabled] = strconv.FormatBool(c.Watch.Enabled)
	}
	if _, ok := kv[setProxyMode]; !ok && c.Proxy.Mode != "" {
		seed[setProxyMode] = c.Proxy.Mode
	}
	if _, ok := kv[setProxyURL]; !ok && c.Proxy.URL != "" {
		seed[setProxyURL] = c.Proxy.URL
	}
	if len(seed) > 0 {
		if err := st.SetSettings(seed); err != nil {
			d.log.Warn("seed scrape settings", "err", err)
		}
		for k, v := range seed {
			kv[k] = v
		}
	}

	if v, ok := kv[setTMDBKey]; ok {
		c.TMDB.APIKey = v
	}
	// An empty value is meaningful ("use the official/default endpoint");
	// ignoring it kept the old mirror address in use after the page cleared it.
	if v, ok := kv[setTMDBAPI]; ok {
		c.TMDB.APIBase = v
	}
	if v, ok := kv[setTMDBImage]; ok {
		c.TMDB.ImageBase = v
	}
	if v, ok := kv[setTMDBLanguage]; ok {
		c.TMDB.Language = v
	}
	if v, ok := kv[setWriteNFO]; ok {
		c.WriteNFO, _ = strconv.ParseBool(v)
	}
	if v, ok := kv[setImages]; ok {
		c.DownloadImages, _ = strconv.ParseBool(v)
	}
	if v, ok := kv[setReuseNFO]; ok {
		c.ReuseNFO, _ = strconv.ParseBool(v)
	}
	if v, ok := kv[setWatchEnabled]; ok {
		c.Watch.Enabled, _ = strconv.ParseBool(v)
	}
	if v, ok := kv[setProxyMode]; ok && v != "" {
		c.Proxy.Mode = v
	}
	if c.Proxy.Mode == "" {
		c.Proxy.Mode = "system"
	}
	if v, ok := kv[setProxyURL]; ok {
		c.Proxy.URL = v
	}

	libs, err := st.Libraries()
	if err != nil {
		d.log.Warn("read libraries", "err", err)
		return c
	}
	// Import the config roots exactly once. Re-importing after the user
	// deleted every library resurrected it with a fresh id and no items.
	if _, done := kv[setRootsImported]; !done && len(c.Roots) > 0 {
		if len(libs) == 0 {
			for _, r := range c.Roots {
				lib, err := st.AddLibraryFull(filepath.Base(filepath.Clean(r.Path)), r.Path, r.Kind)
				if err != nil {
					d.log.Warn("import scrape root", "path", r.Path, "err", err)
					continue
				}
				// scrape.roots[].adult seeds the library's adult flag so new
				// items inherit is_adult=1 on every later scan.
				if r.Adult && lib != nil {
					if err := st.SetLibraryAdult(lib.ID, true); err != nil {
						d.log.Warn("mark adult library", "path", r.Path, "err", err)
					}
				}
			}
			if libs, err = st.Libraries(); err != nil {
				return c
			}
		}
		// Mark the config as consumed even when the DB already had rows, so a
		// later "delete all libraries" cannot resurrect the YAML roots.
		_ = st.SetSettings(map[string]string{setRootsImported: "1"})
	}
	// Backfill names for libraries created before the column existed.
	for i := range libs {
		if libs[i].Name == "" {
			name := filepath.Base(filepath.Clean(libs[i].Root))
			if err := st.UpdateLibrary(libs[i].ID, name, libs[i].Root, libs[i].Kind, libs[i].Enabled); err == nil {
				libs[i].Name = name
			}
		}
	}
	// Build a new slice: reusing c.Roots' backing array mutated the caller's
	// config when the lengths differed (M8), so every settings save looked
	// like a change and reopened SQLite / restarted the cast session.
	// scrape.roots[].adult from the config is OR-ed with the stored library
	// flag so an existing library imported before the flag existed still scans
	// its new items as adult.
	configAdult := map[string]bool{}
	for _, r := range c.Roots {
		if r.Adult {
			configAdult[r.Path] = true
			configAdult[filepath.Clean(r.Path)] = true
		}
	}
	roots := make([]config.ScrapeRoot, 0, len(libs))
	for _, l := range libs {
		if l.Enabled {
			adult := l.Adult || configAdult[l.Root] || configAdult[filepath.Clean(l.Root)]
			roots = append(roots, config.ScrapeRoot{Path: l.Root, Kind: l.Kind, Adult: adult})
		}
	}
	c.Roots = roots
	return c
}

// refreshScrapeConfig reloads settings and roots from the database.
func (d *Daemon) refreshScrapeConfig() {
	st := d.local.Load()
	if st == nil {
		return
	}
	c := d.mergeScrapeSettings(st, d.scrapeConfig())
	if c.TMDB.ImageBase == "" {
		c.TMDB.ImageBase = config.DefaultTMDBImages
	}
	d.imageBase.Store(c.TMDB.ImageBase)
	d.scrapeCfg.Store(c)
}

// Libraries implements ui.Backend.
func (d *Daemon) Libraries() ([]scrape.Library, error) {
	st := d.local.Load()
	if st == nil {
		return nil, i18n.Errorf(i18n.KeyLibraryLocalDisabled)
	}
	return st.Libraries()
}

// AddLibrary implements ui.Backend.
func (d *Daemon) AddLibrary(name, path, kind string) (*scrape.Library, error) {
	st := d.local.Load()
	if st == nil {
		return nil, i18n.Errorf(i18n.KeyLibraryLocalDisabled)
	}
	lib, err := st.AddLibraryFull(name, path, kind)
	if err != nil {
		return nil, err
	}
	d.refreshScrapeConfig()
	d.reconfigureMediaWatch()
	d.publishLibrary()
	return lib, nil
}

// AddLibraryWithSource registers a library backed by a media source. The
// stored root carries a source:// prefix so scans and playback can resolve it
// back to the source + VFS path without colliding with local folders.
func (d *Daemon) AddLibraryWithSource(name, path, kind string, sourceID int64) (*scrape.Library, error) {
	st := d.local.Load()
	if st == nil {
		return nil, i18n.Errorf(i18n.KeyLibraryLocalDisabled)
	}
	if sourceID > 0 {
		if _, err := d.sourceByID(sourceID); err != nil {
			return nil, err
		}
		clean, err := source.CleanPath(path)
		if err != nil {
			return nil, err
		}
		path = fmt.Sprintf("source://%d%s", sourceID, clean)
	}
	lib, err := st.AddLibraryFullSource(name, path, kind, sourceID)
	if err != nil {
		return nil, err
	}
	d.refreshScrapeConfig()
	d.reconfigureMediaWatch()
	d.publishLibrary()
	return lib, nil
}

// UpdateLibrary implements ui.Backend.
func (d *Daemon) UpdateLibrary(id int64, name, path, kind string, enabled bool) error {
	st := d.local.Load()
	if st == nil {
		return i18n.Errorf(i18n.KeyLibraryLocalDisabled)
	}
	if err := st.UpdateLibrary(id, name, path, kind, enabled); err != nil {
		return err
	}
	d.refreshScrapeConfig()
	d.reconfigureMediaWatch()
	d.publishLibrary()
	return nil
}

// DeleteLibrary implements ui.Backend.
func (d *Daemon) DeleteLibrary(id int64) error {
	st := d.local.Load()
	if st == nil {
		return i18n.Errorf(i18n.KeyLibraryLocalDisabled)
	}
	if err := st.DeleteLibrary(id); err != nil {
		return err
	}
	d.refreshScrapeConfig()
	d.reconfigureMediaWatch()
	d.publishLibrary()
	return nil
}

// ScrapeSettings implements ui.Backend.
func (d *Daemon) ScrapeSettings() ui.ScrapeSettings {
	c := d.scrapeConfig()
	return ui.ScrapeSettings{
		TMDBAPI: c.TMDB.APIBase, TMDBImage: c.TMDB.ImageBase, TMDBLanguage: c.TMDB.Language,
		BuiltinProxy: tmdbproxy.Enabled(),
		WriteNFO:     c.WriteNFO, DownloadImages: c.DownloadImages,
		ProxyMode: c.Proxy.Mode, ProxyURL: c.Proxy.URL, ReuseNFO: c.ReuseNFO,
		WatchEnabled: c.Watch.Enabled,
	}
}

// ScrapeSettingsKeySet reports whether a TMDB key is configured (without
// exposing it to the page).
func (d *Daemon) ScrapeSettingsKeySet() bool { return d.scrapeConfig().TMDB.APIKey != "" }

// SaveScrapeSettings implements ui.Backend. The API key is only replaced when
// a non-empty value is sent.
func (d *Daemon) SaveScrapeSettings(s ui.ScrapeSettings) error {
	st := d.local.Load()
	if st == nil {
		return i18n.Errorf(i18n.KeyLibraryLocalDisabled)
	}
	mode := scrape.NormalizeProxyMode(s.ProxyMode)
	switch mode {
	case scrape.ProxyModeSystem, scrape.ProxyModeNone, scrape.ProxyModeHTTP, scrape.ProxyModeSOCKS5:
	default:
		return i18n.Errorf(i18n.KeyScrapeInvalidProxyMode)
	}
	if (mode == scrape.ProxyModeHTTP || mode == scrape.ProxyModeSOCKS5) && strings.TrimSpace(s.ProxyURL) == "" {
		return i18n.Errorf(i18n.KeyScrapeProxyURLRequired)
	}
	if err := scrape.ValidateProxyConfig(scrape.ProxyConfig{Mode: mode, URL: s.ProxyURL}); err != nil {
		return i18n.Errorf(i18n.KeyScrapeProxyURLInvalid, err)
	}
	kv := map[string]string{
		setTMDBAPI:      s.TMDBAPI,
		setTMDBImage:    s.TMDBImage,
		setTMDBLanguage: s.TMDBLanguage,
		setWriteNFO:     strconv.FormatBool(s.WriteNFO),
		setImages:       strconv.FormatBool(s.DownloadImages),
		setProxyMode:    mode,
		setProxyURL:     strings.TrimSpace(s.ProxyURL),
		setReuseNFO:     strconv.FormatBool(s.ReuseNFO),
		setWatchEnabled: strconv.FormatBool(s.WatchEnabled),
	}
	if s.TMDBKey != "" {
		kv[setTMDBKey] = s.TMDBKey
	}
	if err := st.SetSettings(kv); err != nil {
		return err
	}
	d.refreshScrapeConfig()
	d.reconfigureMediaWatch()
	return nil
}

// BrowseDirs lists subdirectories of path ("" = drives) for the folder picker.
func (d *Daemon) BrowseDirs(path string) ([]ui.DirEntry, error) {
	if strings.TrimSpace(path) == "" {
		var out []ui.DirEntry
		if runtime.GOOS == "windows" {
			for c := 'A'; c <= 'Z'; c++ {
				root := string(c) + ":\\"
				if fi, err := os.Stat(root); err == nil && fi.IsDir() {
					out = append(out, ui.DirEntry{Name: root, Path: root})
				}
			}
		} else {
			out = append(out, ui.DirEntry{Name: "/", Path: "/"})
		}
		return out, nil
	}
	dir := filepath.Clean(path)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	out := make([]ui.DirEntry, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		out = append(out, ui.DirEntry{Name: e.Name(), Path: filepath.Join(dir, e.Name())})
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out, nil
}
