package scrape

import (
	"context"
	"fmt"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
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
}

// Result is what a pass produced.
type Result struct {
	Library *Library
	Run     *Run
	Scan    *ScanResult
	Export  ExportStats
}

// Run scans opts.Root, matches items when a Matcher is given, and stores the
// result. Items that cannot be matched keep their parsed names so the local
// library is still usable without TMDB.
func (e *Engine) Run(ctx context.Context, opts RunOptions) (*Result, error) {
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
	rawProgress := opts.Progress
	if rawProgress == nil {
		rawProgress = func(Progress) {}
	}
	// Progress is reported from several matching workers; serialize callbacks
	// so callers can update their state without locking.
	var progressMu sync.Mutex
	progress := func(p Progress) {
		progressMu.Lock()
		defer progressMu.Unlock()
		rawProgress(p)
	}

	scanRes, err := ScanWithProgress(ctx, opts.Root, func(dirs int) {
		progress(Progress{LibraryID: lib.ID, Phase: "scan", Dirs: dirs})
	})
	if err != nil {
		run.Status, run.Message = "failed", err.Error()
		_ = e.Store.FinishRun(run)
		return nil, err
	}
	all := scanRes.All()
	total := len(all)
	progress(Progress{LibraryID: lib.ID, Phase: "scan", Total: total,
		Dirs: scanRes.Dirs, EmptyDirs: scanRes.EmptyDirs})

	failRun := func(err error) (*Result, error) {
		run.Status, run.Message = "failed", err.Error()
		_ = e.Store.FinishRun(run)
		return nil, err
	}

	// Publish the fresh scan right away (parsed titles only). Matching can
	// take minutes, and the library page should not stay empty until it ends.
	if err := e.Store.ReplaceItems(lib.ID, all); err != nil {
		return failRun(err)
	}

	matched, failed := 0, 0
	var messages []string
	if opts.Matcher != nil {
		// Publish matches in small batches while they happen. The final write
		// below is authoritative; these upserts are best effort so a transient
		// error does not abort the scan.
		var flushMu sync.Mutex
		var pending []*Item
		lastFlush := time.Now()
		persist := func(it *Item, force bool) {
			flushMu.Lock()
			if it != nil {
				pending = append(pending, it)
			}
			if len(pending) == 0 || (!force && time.Since(lastFlush) < 500*time.Millisecond) {
				flushMu.Unlock()
				return
			}
			batch := pending
			pending = nil
			lastFlush = time.Now()
			flushMu.Unlock()
			_ = e.Store.UpsertItems(lib.ID, batch)
		}
		// Flush on a timer too: when several workers finish at once, only the
		// first completion would otherwise be visible until the next one.
		stopFlush := make(chan struct{})
		var flushWG sync.WaitGroup
		flushWG.Add(1)
		go func() {
			defer flushWG.Done()
			ticker := time.NewTicker(500 * time.Millisecond)
			defer ticker.Stop()
			for {
				select {
				case <-stopFlush:
					return
				case <-ticker.C:
					persist(nil, true)
				}
			}
		}()
		matched, failed, messages = matchAll(ctx, opts.Matcher, all, func(done, matched, failed int, current string, it *Item) {
			progress(Progress{LibraryID: lib.ID, Phase: "match", Total: total, Done: done,
				Matched: matched, Failed: failed, Current: current})
			if ctx.Err() == nil {
				persist(it, false)
			}
		})
		close(stopFlush)
		flushWG.Wait()
		persist(nil, true)

		dedupeByTMDB(scanRes)
		// Episodes follow their series.
		byKey := map[string]*Item{}
		for _, it := range all {
			if it.Kind == KindSeries {
				byKey[it.Key] = it
			}
		}
		for _, ep := range scanRes.Episodes {
			s := byKey[ep.SeriesKey]
			if s == nil {
				continue
			}
			ep.State = s.State
			ep.Score = s.Score
			ep.Genres = s.Genres
		}
		// Merged duplicates disappear from the index here.
		if err := e.Store.ReplaceItems(lib.ID, scanRes.All()); err != nil {
			return failRun(err)
		}

		enrichEpisodes(ctx, opts.Matcher, scanRes)
		all = scanRes.All()
		total = len(all)
		matched, failed = 0, 0
		for _, it := range all {
			switch it.State {
			case MatchAuto:
				matched++
			case MatchFailed:
				failed++
			}
		}
		// Episode titles/stills are complete; persist before artwork downloads
		// so a long "write" phase does not keep the index stale.
		if err := e.Store.ReplaceItems(lib.ID, all); err != nil {
			return failRun(err)
		}
	}

	var exportStats ExportStats
	if opts.Exporter != nil && ctx.Err() == nil {
		progress(Progress{LibraryID: lib.ID, Phase: "write", Total: len(all)})
		exportStats = opts.Exporter.Export(ctx, all, func(done, total int, current string) {
			progress(Progress{LibraryID: lib.ID, Phase: "write", Total: total, Done: done, Current: current})
		})
	}
	if ctx.Err() != nil {
		run.Status = "cancelled"
	} else {
		run.Status = "done"
	}
	run.Total, run.Matched, run.Failed = total, matched, failed
	if len(messages) > 0 {
		run.Message = strings.Join(messages, "; ")
	}
	if err := e.Store.FinishRun(run); err != nil {
		return nil, err
	}
	return &Result{Library: lib, Run: run, Scan: scanRes, Export: exportStats}, nil
}

// matchWorkers is how many items are matched against TMDB at once. Matching is
// network-bound, so a small pool overlaps request latency without hammering
// the API (the TMDB client still paces all requests through one limiter).
const matchWorkers = 4

// matchAll matches movies and series concurrently and returns the counts.
// progress is called after each item with the item itself so callers can
// publish it before the whole pass finishes.
func matchAll(ctx context.Context, m Matcher, items []*Item, progress func(done, matched, failed int, current string, it *Item)) (matched, failed int, messages []string) {
	if len(items) == 0 {
		return 0, 0, nil
	}
	workers := matchWorkers
	if len(items) < workers {
		workers = len(items)
	}
	var mu sync.Mutex
	done := 0
	jobs := make(chan *Item)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for it := range jobs {
				if ctx.Err() != nil {
					return
				}
				var err error
				switch it.Kind {
				case KindMovie:
					err = matchMovie(ctx, m, it)
				case KindSeries:
					err = matchSeries(ctx, m, it)
				}
				mu.Lock()
				done++
				if err != nil {
					failed++
					if len(messages) < 5 {
						messages = append(messages, fmt.Sprintf("%s: %v", it.Title, err))
					}
				} else if it.State == MatchAuto {
					matched++
				}
				d, ma, fa := done, matched, failed
				mu.Unlock()
				progress(d, ma, fa, it.Title, it)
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
	return matched, failed, messages
}

// alternativeTitles returns extra TMDB queries from the release name when the
// parsed title does not match: Chinese names in brackets
// ("[大话西游之月光宝盒].A.Chinese.Odyssey...") and, for movies, the folder name.
func alternativeTitles(it *Item) []string {
	if len(it.Paths) == 0 {
		return nil
	}
	var out []string
	seen := map[string]bool{NormKey(it.Title): true}
	add := func(s string) {
		s = strings.TrimSpace(s)
		k := NormKey(s)
		if k == "" || seen[k] || genericName(s) || meaninglessTitle(s) {
			return
		}
		seen[k] = true
		out = append(out, s)
	}
	path := it.Paths[0]
	for _, t := range BracketedTitles(path) {
		add(t)
	}
	if it.Kind == KindMovie {
		parent := filepath.Base(filepath.Dir(path))
		if p := ParseName(parent); p.Title != "" {
			add(p.Title)
		}
		for _, t := range BracketedTitles(parent) {
			add(t)
		}
	}
	if len(out) > 3 {
		out = out[:3]
	}
	return out
}

func matchMovie(ctx context.Context, m Matcher, it *Item) error {
	best, score, err := searchBest(ctx, m.SearchMovie, it.Title, it.Year, false)
	if err != nil {
		it.State = MatchFailed
		return err
	}
	// Release names often keep only a mangled English title; the Chinese name
	// in brackets or the movie's folder name is a better query.
	for _, alt := range alternativeTitles(it) {
		if score >= MatchThreshold {
			break
		}
		if cand, s, aerr := searchBest(ctx, m.SearchMovie, alt, it.Year, false); aerr == nil && s > score {
			best, score = cand, s
		}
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
	for _, alt := range alternativeTitles(it) {
		if score >= MatchThreshold {
			break
		}
		if cand, s, aerr := searchBest(ctx, m.SearchTV, alt, it.Year, true); aerr == nil && s > score {
			best, score = cand, s
		}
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
		it.Poster, it.Backdrop, it.Logo = d.PosterPath, d.Backdrop, d.Logo
		it.Rating = d.Rating
		it.Genres = genreNames(d.Genres)
		if y := yearFromDate(d.FirstAir); y > 0 {
			it.Year = y
		}
		if y := yearFromDate(d.LastAir); y > 0 {
			it.EndYear = y
		}
		it.Status = d.Status
		it.People = PeopleFromCredits(d.Credits)
	} else {
		applySearchHit(it, *best)
	}
	return nil
}

// enrichEpisodes fills episode titles/overviews/stills from TMDB seasons.
// Seasons are fetched concurrently; each job owns a disjoint set of episodes.
func enrichEpisodes(ctx context.Context, m Matcher, r *ScanResult) {
	type job struct {
		series *Item
		season int
		eps    []*Item
	}
	bySeries := map[string][]*Item{}
	for _, ep := range r.Episodes {
		bySeries[ep.SeriesKey] = append(bySeries[ep.SeriesKey], ep)
	}
	seriesByKey := map[string]*Item{}
	for _, s := range r.Series {
		seriesByKey[s.Key] = s
	}
	var jobs []job
	for key, eps := range bySeries {
		s := seriesByKey[key]
		if s == nil || s.State != MatchAuto || s.TMDBID == 0 {
			continue
		}
		bySeason := map[int][]*Item{}
		for _, ep := range eps {
			bySeason[ep.Season] = append(bySeason[ep.Season], ep)
		}
		for season, list := range bySeason {
			jobs = append(jobs, job{s, season, list})
		}
	}
	if len(jobs) == 0 {
		return
	}
	workers := matchWorkers
	if len(jobs) < workers {
		workers = len(jobs)
	}
	ch := make(chan job)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range ch {
				if ctx.Err() != nil {
					return
				}
				info, err := m.Season(ctx, j.series.TMDBID, j.season)
				if err != nil {
					continue
				}
				byNum := make(map[int]EpisodeInfo, len(info))
				for _, e := range info {
					byNum[e.Number] = e
				}
				for _, ep := range j.eps {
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
		}()
	}
send:
	for _, j := range jobs {
		select {
		case ch <- j:
		case <-ctx.Done():
			break send
		}
	}
	close(ch)
	wg.Wait()
}

func applyMovieDetail(it *Item, d *MovieDetail) {
	it.Title = orDefault(d.Title, it.Title)
	it.Overview = d.Overview
	it.Poster, it.Backdrop, it.Logo = d.PosterPath, d.Backdrop, d.Logo
	it.Rating = d.Rating
	it.Runtime = d.Runtime
	it.Genres = genreNames(d.Genres)
	if y := yearFromDate(d.Release); y > 0 {
		it.Year = y
	}
	it.People = PeopleFromCredits(d.Credits)
	it.CollectionChecked = true
	if c := d.Collection; c != nil && c.ID > 0 {
		it.CollectionID, it.CollectionName = c.ID, c.Name
		it.CollectionPoster, it.CollectionBackdrop = c.PosterPath, c.BackdropPath
	}
}

// PeopleFromCredits keeps the top-billed cast plus key crew (director,
// writer/creator), dropping duplicates and empty names. It is exported so
// manual matches can reuse the same rules.
func PeopleFromCredits(c Credits) []Person {
	var out []Person
	seen := map[string]bool{}
	add := func(name, role, profile string) {
		name = strings.TrimSpace(name)
		if name == "" || seen[name] || len(out) >= 24 {
			return
		}
		seen[name] = true
		out = append(out, Person{Name: name, Role: strings.TrimSpace(role), Profile: profile})
	}
	for _, p := range c.Cast {
		if len(out) >= 20 {
			break
		}
		add(p.Name, p.Character, p.ProfilePath)
	}
	for _, p := range c.Crew {
		switch p.Job {
		case "Director", "Writer", "Screenplay", "Creator", "Story":
			add(p.Name, p.Job, p.ProfilePath)
		}
	}
	return out
}

func applySearchHit(it *Item, r SearchResult) {
	it.Title = orDefault(r.displayTitle(), it.Title)
	it.Overview = r.Overview
	it.Poster, it.Backdrop = r.PosterPath, r.BackdropPath
	it.Rating = r.VoteAverage
	if y := r.Year(); y > 0 && it.Year == 0 {
		it.Year = y
	}
}

// BackfillPeople fills cast/crew for matched movies and series that were
// indexed before credits were stored.
func BackfillPeople(ctx context.Context, st *Store, m Matcher, limit int) (int, error) {
	if st == nil || m == nil {
		return 0, nil
	}
	items, err := st.ItemsMissingPeople(limit)
	if err != nil {
		return 0, err
	}
	done := 0
	for _, it := range items {
		if err := ctx.Err(); err != nil {
			return done, err
		}
		var people []Person
		switch it.Kind {
		case KindMovie:
			if d, err := m.Movie(ctx, it.TMDBID); err == nil {
				people = PeopleFromCredits(d.Credits)
			}
		case KindSeries:
			if d, err := m.TV(ctx, it.TMDBID); err == nil {
				people = PeopleFromCredits(d.Credits)
			}
		}
		if len(people) > 0 {
			if err := st.SetItemPeople(it.ID, people); err == nil {
				done++
			}
		}
	}
	return done, nil
}

// BackfillCollections fills TMDB collection (franchise) data for matched
// movies indexed before collections were stored. Movies without a collection
// are marked as checked so they are not requested again.
func BackfillCollections(ctx context.Context, st *Store, m Matcher, limit int) (int, error) {
	if st == nil || m == nil {
		return 0, nil
	}
	items, err := st.ItemsMissingCollection(limit)
	if err != nil {
		return 0, err
	}
	done := 0
	for _, it := range items {
		if err := ctx.Err(); err != nil {
			return done, err
		}
		d, err := m.Movie(ctx, it.TMDBID)
		if err != nil {
			continue // stay unchecked; the next run retries
		}
		var cid int64
		var name, poster, backdrop string
		if c := d.Collection; c != nil && c.ID > 0 {
			cid, name, poster, backdrop = c.ID, c.Name, c.PosterPath, c.BackdropPath
			done++
		}
		if err := st.SetItemCollection(it.ID, cid, name, poster, backdrop); err != nil {
			continue
		}
	}
	return done, nil
}

// YearOf extracts the four-digit year from a TMDB date string.
func YearOf(s string) int { return yearFromDate(s) }

// yearFromDate extracts the four-digit year from a TMDB date string.
func yearFromDate(s string) int {
	if len(s) < 4 {
		return 0
	}
	y, err := strconv.Atoi(s[:4])
	if err != nil {
		return 0
	}
	return y
}

// searchBest tries the title and its simplified variants and keeps the best
// hit. lenientYear makes the year a bonus only (series folders often carry a
// season year, not the show's first-air year).
func searchBest(ctx context.Context, search func(context.Context, string, int) ([]SearchResult, error),
	title string, year int, lenientYear bool) (*SearchResult, float64, error) {
	var best *SearchResult
	bestScore := 0.0
	var firstErr error
	pass := func(y int) {
		for _, q := range TitleVariants(title) {
			if ctx.Err() != nil {
				return
			}
			hits, err := search(ctx, q, y)
			if err != nil {
				if firstErr == nil {
					firstErr = err
				}
				continue
			}
			if cand, score := bestMatch(q, y, hits, lenientYear); cand != nil && score > bestScore {
				best, bestScore = cand, score
			}
		}
	}
	pass(year)
	if bestScore < MatchThreshold && year > 0 {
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

// BackfillLogos fetches title logos for matched movies and series that were
// stored without one (for example when a detail request failed during a
// scan). It is safe to call repeatedly; only rows with an empty logo are read.
func BackfillLogos(ctx context.Context, st *Store, m Matcher, limit int) (int, error) {
	if st == nil || m == nil {
		return 0, nil
	}
	items, err := st.ItemsMissingLogo(limit)
	if err != nil {
		return 0, err
	}
	done := 0
	for _, it := range items {
		if err := ctx.Err(); err != nil {
			return done, err
		}
		var logo string
		switch it.Kind {
		case KindMovie:
			if d, err := m.Movie(ctx, it.TMDBID); err == nil {
				logo = d.Logo
			}
		case KindSeries:
			if d, err := m.TV(ctx, it.TMDBID); err == nil {
				logo = d.Logo
			}
		}
		if logo != "" {
			if err := st.SetItemLogo(it.ID, logo); err == nil {
				done++
			}
		}
	}
	return done, nil
}

// BackfillYears fills missing first/last air years for matched movies and
// series (for indexes created before the end_year column existed).
func BackfillYears(ctx context.Context, st *Store, m Matcher, limit int) (int, error) {
	if st == nil || m == nil {
		return 0, nil
	}
	items, err := st.ItemsMissingYears(limit)
	if err != nil {
		return 0, err
	}
	done := 0
	for _, it := range items {
		if err := ctx.Err(); err != nil {
			return done, err
		}
		year, end, status := it.Year, it.EndYear, it.Status
		switch it.Kind {
		case KindMovie:
			if d, err := m.Movie(ctx, it.TMDBID); err == nil {
				if y := yearFromDate(d.Release); y > 0 {
					year = y
				}
			}
		case KindSeries:
			if d, err := m.TV(ctx, it.TMDBID); err == nil {
				if y := yearFromDate(d.FirstAir); y > 0 {
					year = y
				}
				if y := yearFromDate(d.LastAir); y > 0 {
					end = y
				}
				if d.Status != "" {
					status = d.Status
				}
			}
		}
		if year != it.Year || end != it.EndYear || status != it.Status {
			if err := st.SetItemYears(it.ID, year, end, status); err == nil {
				done++
			}
		}
	}
	return done, nil
}
