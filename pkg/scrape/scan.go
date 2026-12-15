package scrape

import (
	"context"
	"io/fs"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// ScanResult is one scan of a library root.
type ScanResult struct {
	Movies   []*Item
	Series   []*Item
	Episodes []*Item
	Skipped  int
}

// All returns movies, series and episodes in a stable order.
func (r *ScanResult) All() []*Item {
	out := make([]*Item, 0, len(r.Movies)+len(r.Series)+len(r.Episodes))
	out = append(out, r.Movies...)
	out = append(out, r.Series...)
	out = append(out, r.Episodes...)
	return out
}

// ScanProgress reports directory-walk progress: the number of video files
// discovered so far and the path currently being visited.
type ScanProgress struct {
	Videos  int
	Entries int
	Current string
}

// Scan walks root and groups video files into movies, series and episodes.
// Hidden folders, samples, extras and recycle bins are skipped.
func Scan(root string) (*ScanResult, error) {
	return ScanContext(context.Background(), root, nil)
}

// ScanContext is Scan with cancellation and throttled progress reporting.
func ScanContext(ctx context.Context, root string, progress func(ScanProgress)) (*ScanResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	root = filepath.Clean(root)
	res := &ScanResult{}
	movies := map[string]*Item{}
	series := map[string]*Item{}
	episodes := map[string]*Item{}
	var sp ScanProgress
	var lastReport time.Time
	report := func(path string) {
		sp.Current = path
		if progress == nil {
			return
		}
		if !lastReport.IsZero() && time.Since(lastReport) < 100*time.Millisecond {
			return
		}
		lastReport = time.Now()
		progress(sp)
	}

	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if cerr := ctx.Err(); cerr != nil {
			return cerr
		}
		sp.Entries++
		if err != nil {
			res.Skipped++ // unreadable folder: keep going
			if d != nil && d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		name := d.Name()
		if d.IsDir() {
			if path != root && IsIgnoredDir(name) {
				return fs.SkipDir
			}
			return nil
		}
		if !IsVideoFile(name) || isJunkFile(name) {
			res.Skipped++
			return nil
		}
		sp.Videos++

		p := ParseName(path)
		if !p.HasEpisode {
			p = episodeFromFolder(path, p)
		}
		if p.HasEpisode {
			addEpisode(episodes, series, path, p)
			report(path)
			return nil
		}
		addMovie(movies, path, p)
		report(path)
		return nil
	})
	if err != nil {
		return nil, err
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
	if progress != nil {
		sp.Current = ""
		progress(sp)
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
