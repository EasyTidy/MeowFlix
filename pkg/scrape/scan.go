package scrape

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// ScanResult is one scan of a library root.
type ScanResult struct {
	Movies   []*Item
	Series   []*Item
	Episodes []*Item
	Skipped  int
	// Dirs is how many directories were read. EmptyDirs is how many of them
	// had no video file anywhere below them; such subtrees produced no items.
	Dirs      int
	EmptyDirs int
}

// All returns movies, series and episodes in a stable order.
func (r *ScanResult) All() []*Item {
	out := make([]*Item, 0, len(r.Movies)+len(r.Series)+len(r.Episodes))
	out = append(out, r.Movies...)
	out = append(out, r.Series...)
	out = append(out, r.Episodes...)
	return out
}

// scanWorkers is how many directories are read at once. Media roots often sit
// on network shares where a ReadDir costs a round trip; reading eight at a
// time is much faster than walking the tree one directory at a time.
const scanWorkers = 8

// Scan walks root and groups video files into movies, series and episodes.
// Hidden folders, samples, extras and recycle bins are skipped. Directories
// with no video file anywhere below them are excluded from the result.
func Scan(root string) (*ScanResult, error) {
	return ScanWithProgress(context.Background(), root, nil)
}

// ScanWithProgress is Scan with a callback reporting how many directories have
// been read so far (throttled), and cancellation through ctx. It is used for
// the scan-phase progress bar and for the Cancel button.
func ScanWithProgress(ctx context.Context, root string, progress func(scannedDirs int)) (*ScanResult, error) {
	root = filepath.Clean(root)
	res := &ScanResult{}

	var videos []string
	var scanned, skipped int64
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

	info, err := os.Stat(root)
	if err != nil {
		// Match filepath.WalkDir's lenient behaviour: an unreadable root is
		// counted as skipped instead of failing the whole scan.
		res.Skipped = 1
		return res, nil
	}
	if !info.IsDir() {
		if IsVideoFile(info.Name()) && !isJunkFile(info.Name()) {
			videos = []string{root}
		} else {
			res.Skipped = 1
		}
	} else {
		// Breadth-first traversal in levels: each level is read by a pool of
		// workers, then the next level is queued. A directory that cannot be
		// read is skipped; its subtree is not visited.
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
						entries, rerr := os.ReadDir(dir)
						if rerr != nil {
							atomic.AddInt64(&skipped, 1)
							atomic.AddInt64(&scanned, 1)
							report(false)
							continue
						}
						var found, children []string
						for _, e := range entries {
							if e.IsDir() {
								if IsIgnoredDir(e.Name()) {
									continue
								}
								children = append(children, filepath.Join(dir, e.Name()))
								continue
							}
							if IsVideoFile(e.Name()) && !isJunkFile(e.Name()) {
								found = append(found, filepath.Join(dir, e.Name()))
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
				break
			}
			frontier = next
		}
	}
	report(true)

	res.Skipped = int(atomic.LoadInt64(&skipped))
	res.Dirs = int(atomic.LoadInt64(&scanned))

	movies := map[string]*Item{}
	series := map[string]*Item{}
	episodes := map[string]*Item{}
	for _, path := range videos {
		p := ParseName(path)
		if !p.HasEpisode {
			p = episodeFromFolder(path, p)
		}
		if p.HasEpisode {
			addEpisode(episodes, series, path, p)
			continue
		}
		addMovie(movies, path, p)
	}

	// Every directory above a video file is media-bearing; everything else
	// that was read is a directory without films.
	if info.IsDir() {
		mediaDirs := make(map[string]struct{})
		for _, path := range videos {
			dir := filepath.Dir(path)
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
		sort.Slice(it.Paths, func(i, j int) bool {
			return qualityRank(it.Paths[i]) > qualityRank(it.Paths[j])
		})
	}
	return res, nil
}

func addMovie(movies map[string]*Item, path string, p Parsed) {
	title, year := p.Title, p.Year
	if title == "" || genericName(title) {
		parent := ParseName(filepath.Base(filepath.Dir(path)))
		if parent.Title != "" && !genericName(parent.Title) {
			title = parent.Title
			if year == 0 {
				year = parent.Year
			}
		}
	}
	if title == "" {
		title = filepath.Base(filepath.Dir(path))
	}
	key := "m:" + NormKey(title) + ":" + itoa(year)
	if it, ok := movies[key]; ok {
		it.Paths = append(it.Paths, path)
		return
	}
	movies[key] = &Item{
		Key: key, Kind: KindMovie, Title: title, Year: year,
		Paths: []string{path}, State: MatchUnmatched,
	}
}

// episodeFromFolder recovers the episode number when the file name itself has
// none: either the folder is an episode folder ("Show.S01E02.../x.mkv") or a
// season folder with bare numbers ("Season 1/03.mkv").
func episodeFromFolder(path string, p Parsed) Parsed {
	parent := filepath.Base(filepath.Dir(path))
	if pp := ParseName(parent); pp.HasEpisode {
		p.HasEpisode, p.Season, p.Episode = true, pp.Season, pp.Episode
		if p.Title == "" {
			p.Title = pp.Title
		}
		return p
	}
	if season, ok := SeasonOfDir(parent); ok {
		if n, ok := NumberOnlyFile(filepath.Base(path)); ok {
			p.HasEpisode, p.Season, p.Episode = true, season, n
		}
	}
	return p
}

func addEpisode(episodes, series map[string]*Item, path string, p Parsed) {
	seriesDir := filepath.Dir(path)
	if _, ok := SeasonOfDir(filepath.Base(seriesDir)); ok {
		seriesDir = filepath.Dir(seriesDir)
	}
	dirName := filepath.Base(seriesDir)
	sp := ParseName(dirName)
	title := sp.Title
	if sp.HasEpisode || HasSeasonMarker(dirName) {
		if prefix := TitlePrefix(dirName); prefix != "" {
			title = prefix
		}
	}
	if title == "" || genericName(title) {
		title = dirName
	}
	year := sp.Year
	if year == 0 {
		year = p.Year
	}
	// Key without the year: season packs of one show often differ only by a
	// year in the folder name (S01 without, S02 with 2024).
	seriesKey := "s:" + NormKey(title)
	if s, ok := series[seriesKey]; !ok {
		series[seriesKey] = &Item{
			Key: seriesKey, Kind: KindSeries, Title: title, Year: year,
			SeriesKey: seriesKey, Paths: []string{seriesDir}, State: MatchUnmatched,
		}
	} else if s.Year == 0 && year > 0 {
		s.Year = year
	}
	key := "e:" + seriesKey + ":" + itoa(p.Season) + ":" + itoa(p.Episode)
	if _, ok := episodes[key]; ok {
		return // duplicate episode numbers: first wins
	}
	episodes[key] = &Item{
		Key: key, Kind: KindEpisode, Title: p.Title, Year: year,
		Season: p.Season, Episode: p.Episode, SeriesKey: seriesKey,
		Paths: []string{path}, State: MatchUnmatched,
	}
}

func sortedItems(m map[string]*Item) []*Item {
	out := make([]*Item, 0, len(m))
	for _, it := range m {
		out = append(out, it)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Title < out[j].Title })
	return out
}

func isJunkFile(name string) bool {
	l := strings.ToLower(name)
	for _, bad := range []string{"sample", "trailer", "featurette"} {
		if strings.Contains(l, bad) {
			return true
		}
	}
	return strings.HasPrefix(l, ".")
}

func genericName(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", "movie", "video", "index", "main", "title", "feature", "cd1", "cd2", "part1", "part2",
		"bdmv", "video_ts", "stream":
		return true
	}
	return false
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b [12]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}
