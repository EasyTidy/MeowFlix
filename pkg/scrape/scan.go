package scrape

import (
	"context"
	"fmt"
	"hash/fnv"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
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
	// Incomplete is set when the walk did not cover the whole tree: the root
	// could not be read, a subtree could not be read, or the context was
	// cancelled. Callers must not delete rows that are missing from an
	// incomplete result.
	Incomplete bool
	// Clips are trailers, featurettes and extras found during the scan. They
	// are registered in cinema_clips and never enter the item lists.
	Clips []CinemaClip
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
	return ScanWithProgressKind(ctx, root, "auto", progress)
}

// ScanWithProgressKind is ScanWithProgress with the library type honoured:
// "movies" treats every video file as a movie (a movie named "Show.S01E02"
// stays a movie), "tv" keeps episode grouping, "auto" infers from names.
func ScanWithProgressKind(ctx context.Context, root, kind string, progress func(scannedDirs int)) (*ScanResult, error) {
	root = filepath.Clean(root)
	res := &ScanResult{}

	var videos []string
	var clipCandidates []CinemaClip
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

	info, err := os.Stat(root)
	if err != nil {
		// An unreadable root is a failed scan, not an empty library: reporting
		// "no files" here used to wipe the whole index when the disk was
		// offline or the folder had been renamed.
		res.Incomplete = true
		return res, fmt.Errorf("scrape: cannot read root %s: %w", root, err)
	}
	if !info.IsDir() {
		if IsVideoFile(info.Name()) && !isJunkFile(info.Name()) {
			videos = []string{root}
		} else if IsVideoFile(info.Name()) {
			if kind := clipKindFor(info.Name(), filepath.Base(filepath.Dir(root))); kind != "" {
				clipCandidates = append(clipCandidates, CinemaClip{Path: root, ClipKind: kind, Title: clipTitle(root), DurationSeconds: probeClipDuration(root)})
			} else {
				res.Skipped = 1
			}
		} else {
			res.Skipped = 1
		}
	} else {
		// Breadth-first traversal in levels: each level is read by a pool of
		// workers, then the next level is queued. A directory that cannot be
		// read is skipped; its subtree is not visited.
		frontier := []scanDirJob{{path: root}}
		for len(frontier) > 0 {
			workers := scanWorkers
			if len(frontier) < workers {
				workers = len(frontier)
			}
			jobs := make(chan scanDirJob)
			var nextMu sync.Mutex
			var next []scanDirJob
			var wg sync.WaitGroup
			for i := 0; i < workers; i++ {
				wg.Add(1)
				go func() {
					defer wg.Done()
					for job := range jobs {
						dir := job.path
						if ctx.Err() != nil {
							return
						}
						entries, rerr := os.ReadDir(dir)
						if rerr != nil {
							// A subtree we could not read may still contain
							// files; the result is incomplete.
							atomic.StoreInt32(&incomplete, 1)
							atomic.AddInt64(&skipped, 1)
							atomic.AddInt64(&scanned, 1)
							report(false)
							continue
						}
						var found []string
						var children []scanDirJob
						for _, e := range entries {
							if e.IsDir() {
								if IsIgnoredDir(e.Name()) && !IsExtrasDir(e.Name()) {
									continue
								}
								children = append(children, scanDirJob{
									path:   filepath.Join(dir, e.Name()),
									extras: job.extras || IsExtrasDir(e.Name()),
								})
								continue
							}
							if !IsVideoFile(e.Name()) {
								atomic.AddInt64(&skipped, 1)
								continue
							}
							full := filepath.Join(dir, e.Name())
							if job.extras {
								kind := clipKindFor(e.Name(), filepath.Base(dir))
								if kind == "" {
									kind = "extra"
								}
								clip := CinemaClip{Path: full, ClipKind: kind, Title: clipTitle(full), DurationSeconds: probeClipDuration(full)}
								reportMu.Lock()
								clipCandidates = append(clipCandidates, clip)
								reportMu.Unlock()
								continue
							}
							if !isJunkFile(e.Name()) {
								found = append(found, full)
								continue
							}
							if kind := clipKindFor(e.Name(), filepath.Base(dir)); kind != "" {
								clip := CinemaClip{Path: full, ClipKind: kind, Title: clipTitle(full), DurationSeconds: probeClipDuration(full)}
								reportMu.Lock()
								clipCandidates = append(clipCandidates, clip)
								reportMu.Unlock()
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
			for _, job := range frontier {
				select {
				case jobs <- job:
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
	}
	if ctx.Err() != nil {
		atomic.StoreInt32(&incomplete, 1)
	}
	report(true)
	res = buildScanResult(root, kind, info.IsDir(), videos, clipCandidates,
		int(atomic.LoadInt64(&scanned)), int(atomic.LoadInt64(&skipped)),
		atomic.LoadInt32(&incomplete) != 0)
	return res, nil
}

// ScanPaths groups only the given video files (used by directory monitoring
// for incremental scans). It never walks the rest of root and never returns
// clips; callers must upsert the result instead of replacing the library.
func ScanPaths(root, kind string, paths []string) (*ScanResult, error) {
	root = filepath.Clean(root)
	seen := make(map[string]struct{}, len(paths))
	videos := make([]string, 0, len(paths))
	skipped := 0
	for _, raw := range paths {
		path := filepath.Clean(raw)
		if _, ok := seen[path]; ok {
			continue
		}
		seen[path] = struct{}{}
		if !IsVideoFile(filepath.Base(path)) || isJunkFile(filepath.Base(path)) || pathInExtras(root, path) {
			skipped++
			continue
		}
		videos = append(videos, path)
	}
	return buildScanResult(root, kind, true, videos, nil, 0, skipped, false), nil
}

func pathInExtras(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return false
	}
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		if IsExtrasDir(part) {
			return true
		}
	}
	return false
}

// buildScanResult groups parsed video files into movies, series and episodes.
func buildScanResult(root, kind string, isDir bool, videos []string, clipCandidates []CinemaClip, dirs, skipped int, incomplete bool) *ScanResult {
	res := &ScanResult{
		Incomplete: incomplete,
		Skipped:    skipped,
		Dirs:       dirs,
	}

	movies := map[string]*Item{}
	series := map[string]*Item{}
	episodes := map[string]*Item{}
	var episodeCands []episodeCandidate
	for _, path := range videos {
		// Blu-ray/DVD disc streams (BDMV/STREAM/00002.m2ts,
		// VIDEO_TS/VTS_01_1.VOB) belong to one movie named after the disc
		// folder; indexing them individually produced "00002" movies.
		if dir, ok := discMovieDir(path); ok {
			folder := ParseName(filepath.Base(dir))
			title, year := folder.Title, folder.Year
			if title == "" || genericName(title) || meaninglessTitle(title) {
				title = filepath.Base(dir)
			}
			addMovieTitle(movies, path, title, year)
			continue
		}
		p := ParseName(path)
		if kind == "movies" {
			// The library is explicitly movies: an episode-looking name is
			// just a title (e.g. "Star.Wars.Episode.4.mkv").
			addMovie(movies, path, p)
			continue
		}
		if !p.HasEpisode {
			p = episodeFromFolder(path, p)
		}
		if p.HasEpisode {
			episodeCands = append(episodeCands, makeEpisodeCandidate(path, p))
			continue
		}
		addMovie(movies, path, p)
	}
	groupEpisodes(episodes, series, episodeCands, seriesNFOTMDB)

	// Every directory above a video file is media-bearing; everything else
	// that was read is a directory without films.
	if isDir {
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
		byDisc := false
		for _, p := range it.Paths {
			if _, ok := discMovieDir(p); ok {
				byDisc = true
				break
			}
		}
		sort.SliceStable(it.Paths, func(i, j int) bool {
			qi, qj := qualityRank(it.Paths[i]), qualityRank(it.Paths[j])
			if qi != qj {
				return qi > qj
			}
			if byDisc {
				// The main feature is the largest stream; menus/extras are small.
				return fileSize(it.Paths[i]) > fileSize(it.Paths[j])
			}
			return false
		})
	}
	res.Clips = clipCandidates
	sort.Slice(res.Clips, func(i, j int) bool { return res.Clips[i].Path < res.Clips[j].Path })
	assignLocalClipKeys(res.Clips, res.All(), root)
	return res
}
func addMovie(movies map[string]*Item, path string, p Parsed) {
	title, year := p.Title, p.Year
	if title == "" || genericName(title) || meaninglessTitle(title) {
		parent := ParseName(filepath.Base(filepath.Dir(path)))
		if parent.Title != "" && !genericName(parent.Title) && !meaninglessTitle(parent.Title) {
			title = parent.Title
			if year == 0 {
				year = parent.Year
			}
		}
	}
	if title == "" || meaninglessTitle(title) {
		title = filepath.Base(filepath.Dir(path))
	}
	addMovieTitle(movies, path, title, year)
}

func addMovieTitle(movies map[string]*Item, path, title string, year int) {
	key := "m:" + NormKey(title) + ":" + itoa(year)
	hint := nameHint(path)
	if it, ok := movies[key]; ok {
		it.Paths = append(it.Paths, path)
		if it.TMDBHint == 0 {
			it.TMDBHint = hint
		}
		return
	}
	movies[key] = &Item{
		Key: key, Kind: KindMovie, Title: title, Year: year, TMDBHint: hint,
		Paths: []string{path}, State: MatchUnmatched,
	}
}

// nameHint finds an explicit "{tmdb-123}" annotation on the file name or one
// of its parent folders (Emby/Jellyfin convention).
func nameHint(path string) int64 {
	dir := path
	for depth := 0; depth < 3; depth++ {
		if id := TMDBHint(filepath.Base(dir)); id > 0 {
			return id
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return 0
}

// meaninglessTitle reports titles that cannot identify a movie: bare stream
// numbers ("00002"), punctuation, or single digits. Four-digit years such as
// "1917"/"2012" are real titles and stay.
func meaninglessTitle(s string) bool {
	s = strings.TrimSpace(s)
	if s == "" {
		return true
	}
	digits := true
	for _, r := range s {
		if unicode.IsLetter(r) {
			return false
		}
		if !unicode.IsDigit(r) {
			digits = false
		}
	}
	if !digits {
		return true
	}
	if n, err := strconv.Atoi(s); err == nil && len(s) == 4 && n >= 1900 && n <= 2099 {
		return false
	}
	return true
}

// discMovieDir maps a BDMV/VIDEO_TS stream to the folder that holds the
// movie. It returns false for ordinary video files.
func discMovieDir(path string) (string, bool) {
	parts := strings.Split(filepath.ToSlash(filepath.Dir(path)), "/")
	for i := len(parts) - 1; i >= 0; i-- {
		name := strings.ToLower(parts[i])
		if name != "bdmv" && name != "video_ts" {
			continue
		}
		root := i - 1
		if root >= 0 {
			switch strings.ToLower(parts[root]) {
			case "bd_video", "bdvideo", "video_ts", "bdmv":
				root--
			}
		}
		if root < 0 {
			return "", false
		}
		return filepath.FromSlash(strings.Join(parts[:root+1], "/")), true
	}
	return "", false
}

func fileSize(path string) int64 {
	if fi, err := os.Stat(path); err == nil {
		return fi.Size()
	}
	return 0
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

type episodeCandidate struct {
	path      string
	p         Parsed
	seriesDir string
	title     string
	year      int
	hint      int64
}

// makeEpisodeCandidate works out the show folder, title, year and TMDB hint
// for one episode file without deciding the final series key yet.
func makeEpisodeCandidate(path string, p Parsed) episodeCandidate {
	seriesDir := filepath.Dir(path)
	// Walk out of season/special folders. The lenient check also catches
	// spellings SeasonOfDir does not know ("Season 5 - 2160p", "Special").
	for depth := 0; depth < 4 && looksLikeSeasonDir(filepath.Base(seriesDir)); depth++ {
		parent := filepath.Dir(seriesDir)
		if parent == seriesDir {
			break
		}
		seriesDir = parent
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
	// Files scattered directly in a downloads/TV folder ("Show.A.S01E01.mkv"
	// next to "Show.B.S01E01.mkv") carry the show name themselves; using the
	// shared folder name merged unrelated shows. Only container folders get
	// this treatment: inside a real show folder the file name often carries
	// the episode title ("Show.S01E01.The.Title") and must not split the show.
	if p.Title != "" && containerDir(dirName) && !genericName(p.Title) && !meaninglessTitle(p.Title) {
		title = p.Title
	}
	year := sp.Year
	if year == 0 {
		year = p.Year
	}
	return episodeCandidate{
		path: path, p: p, seriesDir: seriesDir, title: title, year: year,
		hint: nameHint(seriesDir),
	}
}

// seriesNFOTMDB reads a tvshow.nfo next to the show folder or one level up.
// Only called for folders that share a title with another folder, so the
// extra read cannot slow down ordinary scans.
func seriesNFOTMDB(seriesDir string) int64 {
	for _, cand := range []string{
		filepath.Join(seriesDir, "tvshow.nfo"),
		filepath.Join(filepath.Dir(seriesDir), "tvshow.nfo"),
	} {
		if info, ok := ReadNFO(cand); ok && info.TMDBID > 0 {
			return info.TMDBID
		}
	}
	return 0
}

func shortPathHash(p string) string {
	h := fnv.New32a()
	_, _ = h.Write([]byte(strings.ToLower(filepath.Clean(p))))
	return fmt.Sprintf("%08x", h.Sum32())
}

// groupEpisodes turns episode candidates into series and episode items.
//
// Folders sharing a parsed title normally belong to one show (season packs in
// separate folders, the same show on two disks), but the same title can also
// be two different shows (an animation and a live-action adaptation of the
// same novel). When one title comes from several folders, each folder is
// identified by its {tmdb-...} hint, its tvshow.nfo TMDB id, its folder year,
// or finally its path. Folders with different identities get separate keys and
// only merge later when matching resolves them to the same TMDB id, so their
// episodes can never collide.
func groupEpisodes(episodes, series map[string]*Item, cands []episodeCandidate, nfoTMDB func(string) int64) {
	byBase := map[string]map[string]episodeCandidate{}
	for _, c := range cands {
		base := "s:" + NormKey(c.title)
		dirs := byBase[base]
		if dirs == nil {
			dirs = map[string]episodeCandidate{}
			byBase[base] = dirs
		}
		if prev, ok := dirs[c.seriesDir]; !ok || (prev.hint == 0 && c.hint > 0) || (prev.year == 0 && c.year > 0) {
			dirs[c.seriesDir] = c
		}
	}
	keys := map[string]string{}
	// Key by base title as well: a container folder with scattered episode
	// files ("Show A S01E01.mkv" / "Show B S01E01.mkv") gives the same folder
	// two different titles.
	keyID := func(base, dir string) string { return base + "\x00" + dir }
	nfoCache := map[string]int64{}
	nfoFor := func(dir string) int64 {
		if nfoTMDB == nil {
			return 0
		}
		if id, ok := nfoCache[dir]; ok {
			return id
		}
		id := nfoTMDB(dir)
		nfoCache[dir] = id
		return id
	}
	for base, dirs := range byBase {
		dirPaths := make([]string, 0, len(dirs))
		for d := range dirs {
			dirPaths = append(dirPaths, d)
		}
		sort.Strings(dirPaths)
		suffixes := map[string]string{} // dir -> identity suffix ("" = bare base)
		distinct := map[string]bool{}
		hintOnly := map[string]bool{}
		for _, d := range dirPaths {
			c := dirs[d]
			switch {
			case c.hint > 0:
				id := strconv.FormatInt(c.hint, 10)
				suffixes[d] = id
				hintOnly[id] = true
			default:
				if id := nfoFor(d); id > 0 {
					suffixes[d] = strconv.FormatInt(id, 10)
				} else if c.year > 0 {
					suffixes[d] = "y" + strconv.Itoa(c.year)
				} else {
					suffixes[d] = "d" + shortPathHash(d)
				}
			}
			distinct[suffixes[d]] = true
		}
		switch {
		case len(dirPaths) == 1:
			d := dirPaths[0]
			if dirs[d].hint > 0 {
				keys[keyID(base, d)] = base + "#" + suffixes[d]
			} else {
				keys[keyID(base, d)] = base
			}
		case len(distinct) == 1:
			d := dirPaths[0]
			if dirs[d].hint > 0 && hintOnly[suffixes[d]] {
				keys[keyID(base, d)] = base + "#" + suffixes[d]
			} else {
				keys[keyID(base, d)] = base
			}
			for _, other := range dirPaths[1:] {
				keys[keyID(base, other)] = keys[keyID(base, d)]
			}
		default:
			for _, d := range dirPaths {
				keys[keyID(base, d)] = base + "#" + suffixes[d]
			}
		}
	}
	for _, c := range cands {
		seriesKey := keys[keyID("s:"+NormKey(c.title), c.seriesDir)]
		if seriesKey == "" {
			seriesKey = "s:" + NormKey(c.title)
		}
		if s, ok := series[seriesKey]; !ok {
			series[seriesKey] = &Item{
				Key: seriesKey, Kind: KindSeries, Title: c.title, Year: c.year, TMDBHint: c.hint,
				SeriesKey: seriesKey, Paths: []string{c.seriesDir}, State: MatchUnmatched,
			}
		} else {
			if s.Year == 0 && c.year > 0 {
				s.Year = c.year
			}
			if s.TMDBHint == 0 {
				s.TMDBHint = c.hint
			}
			hasDir := false
			for _, p := range s.Paths {
				if p == c.seriesDir {
					hasDir = true
					break
				}
			}
			if !hasDir {
				s.Paths = append(s.Paths, c.seriesDir)
			}
		}
		key := "e:" + seriesKey + ":" + itoa(c.p.Season) + ":" + itoa(c.p.Episode)
		if ep, ok := episodes[key]; ok {
			// Same episode in several versions. Keep every file and order them
			// by quality (then name), so the result does not depend on which
			// worker happened to read the directory first.
			ep.Paths = append(ep.Paths, c.path)
			sort.SliceStable(ep.Paths, func(i, j int) bool {
				qi, qj := qualityRank(ep.Paths[i]), qualityRank(ep.Paths[j])
				if qi != qj {
					return qi > qj
				}
				return ep.Paths[i] < ep.Paths[j]
			})
			continue
		}
		episodes[key] = &Item{
			Key: key, Kind: KindEpisode, Title: c.p.Title, Year: c.year,
			Season: c.p.Season, Episode: c.p.Episode, SeriesKey: seriesKey,
			Paths: []string{c.path}, State: MatchUnmatched,
		}
	}
}

func sortedItems(m map[string]*Item) []*Item {
	out := make([]*Item, 0, len(m))
	for _, it := range m {
		out = append(out, it)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Title != out[j].Title {
			return out[i].Title < out[j].Title
		}
		return out[i].Key < out[j].Key
	})
	return out
}

// isJunkFile reports sample/extra files. Only a token that stands alone or
// ends the name counts: "Trailer.Park.Boys.S01E01.mkv" is an episode, not a
// trailer, while "Show.S01E01.sample.mkv" and "trailer.mkv" are junk.
func isJunkFile(name string) bool {
	l := strings.ToLower(name)
	if strings.HasPrefix(l, ".") {
		return true
	}
	base := strings.TrimSuffix(l, filepath.Ext(l))
	tokens := strings.FieldsFunc(base, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r >= 0x4e00 && r <= 0x9fff)
	})
	for i, tok := range tokens {
		switch tok {
		case "sample", "featurette":
			return true
		case "trailer":
			if i == len(tokens)-1 || (i == 0 && !hasReleaseStructure(base)) {
				return true
			}
		}
	}
	return false
}

// hasReleaseStructure reports whether the name carries an episode marker or a
// release year, i.e. it looks like a real feature rather than an extra.
func hasReleaseStructure(base string) bool {
	if HasSeasonMarker(base) {
		return true
	}
	return len(findYearTokens(base)) > 0
}

// containerDir reports whether a directory is a generic container (downloads,
// TV shows, a library root) rather than one specific show.
func containerDir(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "downloads", "download", "tv", "tv shows", "tvshows", "series", "shows", "show",
		"videos", "video", "media", "movies", "movie", "television", "anime", "complete",
		"剧集", "电视剧", "连续剧", "动漫", "影视", "电影":
		return true
	}
	return false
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
