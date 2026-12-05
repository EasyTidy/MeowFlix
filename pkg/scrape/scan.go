package scrape

import (
	"io/fs"
	"path/filepath"
	"sort"
	"strings"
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

// Scan walks root and groups video files into movies, series and episodes.
// Hidden folders, samples, extras and recycle bins are skipped.
func Scan(root string) (*ScanResult, error) {
	root = filepath.Clean(root)
	res := &ScanResult{}
	movies := map[string]*Item{}
	series := map[string]*Item{}
	episodes := map[string]*Item{}

	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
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

		p := ParseName(path)
		if p.HasEpisode {
			addEpisode(episodes, series, path, p)
			return nil
		}
		addMovie(movies, path, p)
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

func addEpisode(episodes, series map[string]*Item, path string, p Parsed) {
	seriesDir := filepath.Dir(path)
	if _, ok := SeasonOfDir(filepath.Base(seriesDir)); ok {
		seriesDir = filepath.Dir(seriesDir)
	}
	sp := ParseName(filepath.Base(seriesDir))
	title := sp.Title
	if title == "" || genericName(title) {
		title = filepath.Base(seriesDir)
	}
	year := sp.Year
	if year == 0 {
		year = p.Year
	}
	seriesKey := "s:" + NormKey(title) + ":" + itoa(year)
	if _, ok := series[seriesKey]; !ok {
		series[seriesKey] = &Item{
			Key: seriesKey, Kind: KindSeries, Title: title, Year: year,
			SeriesKey: seriesKey, Paths: []string{seriesDir}, State: MatchUnmatched,
		}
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
