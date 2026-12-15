package scrape

import (
	"context"
	"fmt"
	"sort"
	"strings"
)

// Matcher is the part of a metadata provider the engine needs. *TMDB
// implements it; tests can supply a fake.
type Matcher interface {
	SearchMovie(ctx context.Context, query string, year int) ([]SearchResult, error)
	SearchTV(ctx context.Context, query string, year int) ([]SearchResult, error)
	Movie(ctx context.Context, id int64) (*MovieDetail, error)
	TV(ctx context.Context, id int64) (*TVDetail, error)
	Season(ctx context.Context, tvID int64, season int) ([]EpisodeInfo, error)
}

// MatchThreshold is the minimum score for an automatic match.
const MatchThreshold = 0.75

// Engine scans a root, matches against TMDB and writes the index.
type Engine struct {
	Store *Store
}

// RunOptions configures one pass.
type RunOptions struct {
	Root     string
	Kind     string // auto | movies | tv
	Matcher  Matcher
	Progress func(Progress)
	Exporter *Exporter // optional NFO/artwork sidecar writer
	// NoNFOReuse disables reusing metadata from existing local .nfo files.
	// Zero value keeps the default: reuse local NFO when present.
	NoNFOReuse bool
}

// Result is what a pass produced.
type Result struct {
	Library *Library
	Run     *Run
	Scan    *ScanResult
	Export  ExportStats
	Warning string // non-fatal notice, e.g. TMDB stopped after repeated errors
}

// Run scans opts.Root, matches items when a Matcher is given, and stores the
// result. Items that cannot be matched keep their parsed names so the local
// library is still usable without TMDB.
//
// The scan is split into phases: the directory is walked locally, parsed
// titles (and any reusable NFO metadata) are written to SQLite immediately so
// the library is usable right away, and only then TMDB matching starts.
func (e *Engine) Run(ctx context.Context, opts RunOptions) (*Result, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if e.Store == nil {
		return nil, fmt.Errorf("scrape: engine has no store")
	}
	lib, err := e.Store.AddLibrary(opts.Root, opts.Kind)
	if err != nil {
		return nil, err
	}
	run, err := e.Store.StartRun(lib.ID)
	if err != nil {
		return nil, err
	}
	progress := opts.Progress
	if progress == nil {
		progress = func(Progress) {}
	}

	// Phase 1: local directory walk (cancellable, reports discovered count).
	scanRes, err := ScanContext(ctx, opts.Root, func(sp ScanProgress) {
		progress(Progress{LibraryID: lib.ID, Phase: "scan", Done: sp.Videos, Current: sp.Current})
	})
	if err != nil {
		if ctx.Err() != nil {
			run.Status, run.Message = "cancelled", "scan cancelled"
		} else {
			run.Status, run.Message = "failed", err.Error()
		}
		_ = e.Store.FinishRun(run)
		return nil, err
	}
	all := scanRes.All()

	// Reuse metadata from local NFO files before any network call.
	if !opts.NoNFOReuse {
		for _, it := range all {
			applyNFO(it)
		}
	}
	matched, failed := countStates(all)

	// Phase 2: store the locally parsed items right away, so titles show up
	// in the library while TMDB matching is still running or unavailable.
	total := len(all)
	progress(Progress{LibraryID: lib.ID, Phase: "index", Total: total})
	if err := e.Store.ReplaceItems(lib.ID, all); err != nil {
		run.Status, run.Message = "failed", err.Error()
		_ = e.Store.FinishRun(run)
		return nil, err
	}
	progress(Progress{LibraryID: lib.ID, Phase: "index", Total: total, Done: total, Matched: matched, Failed: failed})

	var messages []string
	var warning string
	if opts.Matcher != nil {
		const maxConsecutiveErrors = 2
		errStreak := 0
		for i, it := range all {
			if ctx.Err() != nil {
				run.Status = "cancelled"
				break
			}
			// Episodes follow their series; NFO-matched items are already done.
			if it.Kind == KindEpisode || it.State == MatchNFO {
				progress(Progress{LibraryID: lib.ID, Phase: "match", Total: total, Done: i + 1,
					Matched: matched, Failed: failed, Current: it.Title})
				continue
			}
			var merr error
			switch it.Kind {
			case KindMovie:
				merr = matchMovie(ctx, opts.Matcher, it)
			case KindSeries:
				merr = matchSeries(ctx, opts.Matcher, it)
			}
			if merr != nil {
				if ctx.Err() != nil {
					run.Status = "cancelled"
				} else {
					failed++
					if len(messages) < 5 {
						messages = append(messages, fmt.Sprintf("%s: %v", it.Title, merr))
					}
					errStreak++
					if errStreak >= maxConsecutiveErrors {
						warning = fmt.Sprintf("TMDB 连续请求失败，已跳过后续匹配并保留本地索引（请检查网络或代理设置）：%v", merr)
					}
				}
			} else {
				errStreak = 0
				switch it.State {
				case MatchAuto:
					matched++
				case MatchFailed:
					failed++
				}
			}
			progress(Progress{LibraryID: lib.ID, Phase: "match", Total: total, Done: i + 1,
				Matched: matched, Failed: failed, Current: it.Title})
			if warning != "" || run.Status == "cancelled" {
				break
			}
		}

		dedupeByTMDB(scanRes)
		// Episodes follow their series unless they have their own NFO.
		byKey := map[string]*Item{}
		for _, it := range all {
			if it.Kind == KindSeries {
				byKey[it.Key] = it
			}
		}
		for _, ep := range scanRes.Episodes {
			if ep.State == MatchNFO {
				continue
			}
			s := byKey[ep.SeriesKey]
			if s == nil {
				continue
			}
			ep.State = s.State
			ep.Score = s.Score
			ep.Genres = s.Genres
		}
		all = scanRes.All()
		total = len(all)
		matched, failed = countStates(all)
		if warning == "" && ctx.Err() == nil {
			progress(Progress{LibraryID: lib.ID, Phase: "match", Total: total, Done: total,
				Matched: matched, Failed: failed})
			enrichEpisodes(ctx, opts.Matcher, scanRes, func(title string) {
				progress(Progress{LibraryID: lib.ID, Phase: "match", Total: total, Done: total,
					Matched: matched, Failed: failed, Current: title})
			})
		}
	}

	var exportStats ExportStats
	if opts.Exporter != nil && ctx.Err() == nil && warning == "" {
		progress(Progress{LibraryID: lib.ID, Phase: "write", Total: len(all), Matched: matched, Failed: failed})
		exportStats = opts.Exporter.Export(ctx, all, func(done, total int, current string) {
			progress(Progress{LibraryID: lib.ID, Phase: "write", Total: total, Done: done,
				Matched: matched, Failed: failed, Current: current})
		})
	}
	if err := e.Store.ReplaceItems(lib.ID, all); err != nil {
		run.Status, run.Message = "failed", err.Error()
		_ = e.Store.FinishRun(run)
		return nil, err
	}
	if run.Status != "cancelled" {
		run.Status = "done"
	}
	run.Total, run.Matched, run.Failed = total, matched, failed
	if warning != "" {
		messages = append(messages, warning)
	}
	if len(messages) > 0 {
		run.Message = strings.Join(messages, "; ")
	}
	if err := e.Store.FinishRun(run); err != nil {
		return nil, err
	}
	return &Result{Library: lib, Run: run, Scan: scanRes, Export: exportStats, Warning: warning}, nil
}

func countStates(items []*Item) (matched, failed int) {
	for _, it := range items {
		switch it.State {
		case MatchAuto, MatchManual, MatchNFO:
			matched++
		case MatchFailed:
			failed++
		}
	}
	return matched, failed
}

func matchMovie(ctx context.Context, m Matcher, it *Item) error {
	best, score, err := searchBest(ctx, m.SearchMovie, it.Title, it.Year, false)
	if err != nil {
		it.State = MatchFailed
		return err
	}
	if best == nil || score < MatchThreshold {
		it.State = MatchFailed
		it.Score = score
		return nil
	}
	it.State, it.Score, it.TMDBID = MatchAuto, score, best.ID
	if d, err := m.Movie(ctx, best.ID); err == nil {
		applyMovieDetail(it, d)
	} else {
		applySearchHit(it, *best)
	}
	return nil
}

func matchSeries(ctx context.Context, m Matcher, it *Item) error {
	best, score, err := searchBest(ctx, m.SearchTV, it.Title, it.Year, true)
	if err != nil {
		it.State = MatchFailed
		return err
	}
	if best == nil || score < MatchThreshold {
		it.State = MatchFailed
		it.Score = score
		return nil
	}
	it.State, it.Score, it.TMDBID = MatchAuto, score, best.ID
	if d, err := m.TV(ctx, best.ID); err == nil {
		it.Title = orDefault(d.Name, it.Title)
		it.Overview = d.Overview
		it.Poster, it.Backdrop = d.PosterPath, d.Backdrop
		it.Rating = d.Rating
		it.Genres = genreNames(d.Genres)
	} else {
		applySearchHit(it, *best)
	}
	return nil
}

// enrichEpisodes fills episode titles/overviews/stills from TMDB seasons.
// progress (if set) is called with the series title before each season fetch.
func enrichEpisodes(ctx context.Context, m Matcher, r *ScanResult, progress func(string)) {
	if ctx == nil {
		ctx = context.Background()
	}
	bySeries := map[string][]*Item{}
	for _, ep := range r.Episodes {
		bySeries[ep.SeriesKey] = append(bySeries[ep.SeriesKey], ep)
	}
	seriesByKey := map[string]*Item{}
	for _, s := range r.Series {
		seriesByKey[s.Key] = s
	}
	for key, eps := range bySeries {
		if ctx.Err() != nil {
			return
		}
		s := seriesByKey[key]
		if s == nil || s.State != MatchAuto || s.TMDBID == 0 {
			continue
		}
		seasons := map[int]bool{}
		for _, ep := range eps {
			seasons[ep.Season] = true
		}
		for season := range seasons {
			if ctx.Err() != nil {
				return
			}
			if progress != nil {
				progress(s.Title)
			}
			info, err := m.Season(ctx, s.TMDBID, season)
			if err != nil {
				continue
			}
			byNum := map[int]EpisodeInfo{}
			for _, e := range info {
				byNum[e.Number] = e
			}
			for _, ep := range eps {
				if ep.Season != season || ep.State == MatchNFO {
					continue
				}
				e, ok := byNum[ep.Episode]
				if !ok {
					continue
				}
				if e.Name != "" {
					ep.Title = e.Name
				}
				ep.Overview = e.Overview
				ep.Poster = e.Still
				ep.Rating = e.Rating
				if e.Runtime > 0 {
					ep.Runtime = e.Runtime
				}
			}
		}
	}
}

func applyMovieDetail(it *Item, d *MovieDetail) {
	it.Title = orDefault(d.Title, it.Title)
	it.Overview = d.Overview
	it.Poster, it.Backdrop = d.PosterPath, d.Backdrop
	it.Rating = d.Rating
	it.Runtime = d.Runtime
	it.Genres = genreNames(d.Genres)
}

func applySearchHit(it *Item, r SearchResult) {
	it.Title = orDefault(r.displayTitle(), it.Title)
	it.Overview = r.Overview
	it.Poster, it.Backdrop = r.PosterPath, r.BackdropPath
	it.Rating = r.VoteAverage
}

// searchBest tries the title and its simplified variants and keeps the best
// hit. lenientYear makes the year a bonus only (series folders often carry a
// season year, not the show's first-air year).
func searchBest(ctx context.Context, search func(context.Context, string, int) ([]SearchResult, error),
	title string, year int, lenientYear bool) (*SearchResult, float64, error) {
	var best *SearchResult
	bestScore := 0.0
	var firstErr error
	pass := func(y int) bool {
		for _, q := range TitleVariants(title) {
			if ctx.Err() != nil {
				return false
			}
			hits, err := search(ctx, q, y)
			if err != nil {
				if firstErr == nil {
					firstErr = err
				}
				// Network/proxy errors repeat for every variant; stop here
				// instead of multiplying timeouts.
				return false
			}
			if cand, score := bestMatch(q, y, hits, lenientYear); cand != nil && score > bestScore {
				best, bestScore = cand, score
			}
			// A confident match needs no further variants.
			if bestScore >= 0.9 {
				return true
			}
		}
		return true
	}
	ok := pass(year)
	if ok && ctx.Err() == nil && bestScore < MatchThreshold && year > 0 && firstErr == nil {
		// The year may have filtered out the right title (season-pack year,
		// localized release year); retry without it.
		pass(0)
	}
	if best == nil && firstErr != nil {
		return nil, 0, firstErr
	}
	return best, bestScore, nil
}

// bestMatch picks the highest scoring search hit.
func bestMatch(title string, year int, results []SearchResult, lenientYear bool) (*SearchResult, float64) {
	var best *SearchResult
	bestScore := 0.0
	for i := range results {
		s := scoreMatch(title, year, results[i], lenientYear)
		if s > bestScore || (s == bestScore && best != nil && results[i].Popularity > best.Popularity) {
			best, bestScore = &results[i], s
		}
	}
	return best, bestScore
}

// scoreMatch rates a hit: title similarity dominates, year breaks ties and
// rejects remakes with a different year. All names of a hit are considered,
// because a zh-CN search returns localized names while the query may be in
// English.
func scoreMatch(title string, year int, r SearchResult, lenientYear bool) float64 {
	qt := NormKey(title)
	if qt == "" {
		return 0
	}
	var titleScore float64
	for _, name := range []string{r.Title, r.Name, r.OriginalTitle, r.OriginalName} {
		rt := NormKey(name)
		if rt == "" {
			continue
		}
		switch {
		case qt == rt:
			titleScore = max(titleScore, 0.9)
		case strings.Contains(rt, qt) || strings.Contains(qt, rt):
			titleScore = max(titleScore, 0.8)
		default:
			titleScore = max(titleScore, 0.6*tokenOverlap(qt, rt))
		}
	}
	if titleScore == 0 {
		return 0
	}
	yearScore := 0.0
	if year > 0 && r.year() > 0 {
		switch d := r.year() - year; {
		case d == 0:
			yearScore = 0.1
		case d == 1 || d == -1:
			yearScore = 0.05
		case !lenientYear:
			yearScore = -0.25
		}
	}
	s := titleScore + yearScore
	if s < 0 {
		s = 0
	}
	if s > 1 {
		s = 1
	}
	return s
}

// tokenOverlap is a cheap similarity for non-identical titles: characters of
// the shorter normalised string found in the longer one.
func tokenOverlap(a, b string) float64 {
	if a == "" || b == "" {
		return 0
	}
	short, long := a, b
	if len(short) > len(long) {
		short, long = long, short
	}
	hit := 0
	for _, r := range short {
		if strings.ContainsRune(long, r) {
			hit++
		}
	}
	return float64(hit) / float64(len(short))
}

// dedupeByTMDB merges items that resolved to the same TMDB entry (the same
// show stored under a Chinese and a bilingual folder, or movie versions in
// differently named folders).
func dedupeByTMDB(r *ScanResult) {
	keptSeries := map[int64]*Item{}
	remap := map[string]string{}
	series := r.Series[:0]
	for _, s := range r.Series {
		if s.State != MatchAuto || s.TMDBID == 0 {
			series = append(series, s)
			continue
		}
		if k, ok := keptSeries[s.TMDBID]; ok {
			remap[s.Key] = k.Key
			if len(s.Title) > len(k.Title) {
				k.Title = s.Title
				k.Year = s.Year
			}
			continue
		}
		keptSeries[s.TMDBID] = s
		series = append(series, s)
	}
	r.Series = series
	// Remapped episodes from two folders can collide: merge them into one
	// item with both files (multi-version).
	epByKey := map[string]*Item{}
	episodes := r.Episodes[:0]
	for _, ep := range r.Episodes {
		if nk, ok := remap[ep.SeriesKey]; ok {
			ep.SeriesKey = nk
			ep.Key = "e:" + nk + ":" + itoa(ep.Season) + ":" + itoa(ep.Episode)
		}
		if kept, ok := epByKey[ep.Key]; ok {
			kept.Paths = append(kept.Paths, ep.Paths...)
			continue
		}
		epByKey[ep.Key] = ep
		episodes = append(episodes, ep)
	}
	r.Episodes = episodes

	keptMovies := map[int64]*Item{}
	movies := r.Movies[:0]
	for _, m := range r.Movies {
		if m.State != MatchAuto || m.TMDBID == 0 {
			movies = append(movies, m)
			continue
		}
		if k, ok := keptMovies[m.TMDBID]; ok {
			k.Paths = append(k.Paths, m.Paths...)
			continue
		}
		keptMovies[m.TMDBID] = m
		movies = append(movies, m)
	}
	r.Movies = movies
}

// SortedPaths is a helper for callers that need the main file first.
func SortedPaths(paths []string) []string {
	out := append([]string(nil), paths...)
	sort.Slice(out, func(i, j int) bool { return qualityRank(out[i]) > qualityRank(out[j]) })
	return out
}
