package scrape

import (
	"context"
	"fmt"
	"path/filepath"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/EasyTidy/MeowFlix/pkg/source"
)

// ScanSource walks a remote/local media source through its VFS and groups the
// video files exactly like the local scanner. Paths stored on items are
// source-relative paths (e.g. /Movies/Film.mkv).
func ScanSource(ctx context.Context, src source.Source, root, kind string, progress func(scannedDirs int)) (*ScanResult, error) {
	if root == "" {
		root = "/"
	}
	cleanRoot, err := source.CleanPath(root)
	if err != nil {
		return &ScanResult{Incomplete: true}, fmt.Errorf("scrape: invalid source root %q: %w", root, err)
	}
	root = cleanRoot
	if _, err := src.ReadDir(ctx, root); err != nil {
		return &ScanResult{Incomplete: true}, fmt.Errorf("scrape: cannot read source root %s: %w", root, err)
	}
	res := &ScanResult{}
	var videos []string
	var scanned, skipped int64
	var incomplete int32
	var reportMu sync.Mutex
	var lastReport time.Time
	report := func(force bool) {
		if progress == nil {
			return
		}
		reportMu.Lock()
		defer reportMu.Unlock()
		if !force && time.Since(lastReport) < 150*time.Millisecond {
			return
		}
		lastReport = time.Now()
		progress(int(atomic.LoadInt64(&scanned)))
	}

	frontier := []string{root}
	for len(frontier) > 0 {
		workers := scanWorkers
		if len(frontier) < workers {
			workers = len(frontier)
		}
		jobs := make(chan string)
		var nextMu sync.Mutex
		var next []string
		var wg sync.WaitGroup
		for i := 0; i < workers; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for dir := range jobs {
					if ctx.Err() != nil {
						return
					}
					entries, rerr := src.ReadDir(ctx, dir)
					if rerr != nil {
						atomic.StoreInt32(&incomplete, 1)
						atomic.AddInt64(&skipped, 1)
						atomic.AddInt64(&scanned, 1)
						report(false)
						continue
					}
					var found, children []string
					for _, e := range entries {
						child := e.Path
						if child == "" {
							child = filepath.ToSlash(filepath.Join(dir, e.Name))
						}
						if e.IsDir {
							if IsIgnoredDir(e.Name) {
								continue
							}
							children = append(children, child)
							continue
						}
						if IsVideoFile(e.Name) && !isJunkFile(e.Name) {
							found = append(found, child)
							continue
						}
						atomic.AddInt64(&skipped, 1)
					}
					if len(found) > 0 {
						reportMu.Lock()
						videos = append(videos, found...)
						reportMu.Unlock()
					}
					if len(children) > 0 {
						nextMu.Lock()
						next = append(next, children...)
						nextMu.Unlock()
					}
					atomic.AddInt64(&scanned, 1)
					report(false)
				}
			}()
		}
		cancelled := false
		for _, dir := range frontier {
			select {
			case jobs <- dir:
			case <-ctx.Done():
				cancelled = true
			}
			if cancelled {
				break
			}
		}
		close(jobs)
		wg.Wait()
		if cancelled {
			atomic.StoreInt32(&incomplete, 1)
			break
		}
		frontier = next
	}
	if ctx.Err() != nil {
		atomic.StoreInt32(&incomplete, 1)
	}
	report(true)
	res.Incomplete = atomic.LoadInt32(&incomplete) != 0
	res.Skipped = int(atomic.LoadInt64(&skipped))
	res.Dirs = int(atomic.LoadInt64(&scanned))

	movies := map[string]*Item{}
	series := map[string]*Item{}
	episodes := map[string]*Item{}
	for _, p := range videos {
		if dir, ok := discMovieDir(p); ok {
			folder := ParseName(filepath.Base(dir))
			title, year := folder.Title, folder.Year
			if title == "" || genericName(title) || meaninglessTitle(title) {
				title = filepath.Base(dir)
			}
			addMovieTitle(movies, p, title, year)
			continue
		}
		parsed := ParseName(p)
		if kind == "movies" {
			addMovie(movies, p, parsed)
			continue
		}
		if !parsed.HasEpisode {
			parsed = episodeFromFolder(p, parsed)
		}
		if parsed.HasEpisode {
			addEpisode(episodes, series, p, parsed)
			continue
		}
		addMovie(movies, p, parsed)
	}
	// Mark directories without media as empty (best effort for remote paths).
	mediaDirs := make(map[string]struct{})
	for _, p := range videos {
		dir := filepath.Dir(p)
		for {
			mediaDirs[dir] = struct{}{}
			if dir == root {
				break
			}
			parent := filepath.Dir(dir)
			if parent == dir {
				break
			}
			dir = parent
		}
	}
	if n := res.Dirs - len(mediaDirs); n > 0 {
		res.EmptyDirs = n
	}
	res.Movies = sortedItems(movies)
	res.Series = sortedItems(series)
	res.Episodes = sortedItems(episodes)
	sort.Slice(res.Episodes, func(i, j int) bool {
		a, b := res.Episodes[i], res.Episodes[j]
		if a.SeriesKey != b.SeriesKey {
			return a.SeriesKey < b.SeriesKey
		}
		if a.Season != b.Season {
			return a.Season < b.Season
		}
		return a.Episode < b.Episode
	})
	for _, it := range res.Movies {
		sort.SliceStable(it.Paths, func(i, j int) bool {
			qi, qj := qualityRank(it.Paths[i]), qualityRank(it.Paths[j])
			if qi != qj {
				return qi > qj
			}
			return false
		})
	}
	return res, nil
}
