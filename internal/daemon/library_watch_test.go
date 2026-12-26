package daemon

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/EasyTidy/MeowFlix/internal/config"
	"github.com/EasyTidy/MeowFlix/pkg/scrape"
)

func TestScrapeSettingsWatchRoundTrip(t *testing.T) {
	st, err := scrape.Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	d := &Daemon{log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	d.local.Store(st)
	cfg := config.Default()
	cfg.Scrape.Watch.Enabled = true
	merged := d.mergeScrapeSettings(st, cfg.Scrape)
	if !merged.Watch.Enabled {
		t.Fatal("config watch setting was not seeded/merged")
	}
	d.scrapeCfg.Store(merged)
	if !d.ScrapeSettings().WatchEnabled {
		t.Fatal("ScrapeSettings did not expose watch_enabled")
	}
	s := d.ScrapeSettings()
	s.WatchEnabled = false
	if err := d.SaveScrapeSettings(s); err != nil {
		t.Fatal(err)
	}
	if d.ScrapeSettings().WatchEnabled {
		t.Fatal("watch_enabled did not persist false")
	}
}

func TestScanWatchedFilesAddsOnlyNewItems(t *testing.T) {
	root := t.TempDir()
	oldMovie := filepath.Join(root, "Old.Movie.2001.mkv")
	writeTestVideo := func(p string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	writeTestVideo(oldMovie)
	st, err := scrape.Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	lib, err := st.AddLibraryFull("Movies", root, "movies")
	if err != nil {
		t.Fatal(err)
	}
	eng := &scrape.Engine{Store: st}
	if _, err := eng.Run(context.Background(), scrape.RunOptions{Root: root, Kind: "movies"}); err != nil {
		t.Fatal(err)
	}
	cfg := config.Default()
	cfg.Scrape.Watch.Enabled = true
	d := &Daemon{log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	d.local.Store(st)
	d.scrapeCfg.Store(cfg.Scrape)
	d.ctx = context.Background()

	newMovie := filepath.Join(root, "New.Movie.2024.mkv")
	writeTestVideo(newMovie)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	d.scanWatchedFiles(ctx, lib.ID, []string{newMovie})

	items, _, err := st.ListItems(scrape.Query{Kind: scrape.KindMovie, LibraryID: lib.ID, Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 {
		t.Fatalf("movies after watch scan = %+v, want old + new", items)
	}
	titles := map[string]bool{}
	for _, it := range items {
		titles[it.Title] = true
	}
	if !titles["Old Movie"] || !titles["New Movie"] {
		t.Fatalf("titles = %v, want old and new", titles)
	}
}

func TestMediaWatcherDetectsNewFile(t *testing.T) {
	root := t.TempDir()
	st, err := scrape.Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	lib, err := st.AddLibraryFull("Movies", root, "movies")
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.Default()
	cfg.Scrape.Watch.Enabled = true
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	d := &Daemon{log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	d.local.Store(st)
	d.scrapeCfg.Store(cfg.Scrape)
	d.ctx = ctx
	d.reconfigureMediaWatch()
	defer func() {
		cancel()
		d.mediaWatchMu.Lock()
		c := d.mediaWatchCancel
		d.mediaWatchCancel = nil
		d.mediaWatchMu.Unlock()
		if c != nil {
			c()
		}
	}()

	path := filepath.Join(root, "Watched.Movie.2025.mkv")
	// Give the fsnotify watcher a moment to register the root.
	time.Sleep(300 * time.Millisecond)
	if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		items, _, err := st.ListItems(scrape.Query{Kind: scrape.KindMovie, LibraryID: lib.ID, Limit: 10})
		if err == nil && len(items) == 1 && items[0].Title == "Watched Movie" {
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
	t.Fatal("media watcher did not index the new file in time")
}
