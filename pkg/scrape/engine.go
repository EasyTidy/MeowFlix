package scrape

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

	"github.com/EasyTidy/MeowFlix/pkg/source"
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
	// GenreLanguage is the configured TMDB language (e.g. zh-CN/en-US) used
	// to canonicalize genre names written by the scan (including NFO reuse
	// and TMDB details). Empty keeps names as-is.
	GenreLanguage string
	// Source, when set, scans a remote/local VFS instead of the host disk.
	// Root is the library identifier in the index; ScanRoot is the VFS path.
	Source   source.Source
	ScanRoot string
	SourceID int64
	// Adult marks the root as an adult library. Newly inserted items inherit
	// it (is_adult=1); existing rows keep their stored flag.
	Adult bool
	// CinemaFolder is an extra local folder of trailers/featurettes scanned
	// into cinema_clips (item_id=0). Ignored for remote sources.
	CinemaFolder string
	// AdultOptions configures metadata scraping for items marked is_adult=1.
	// Nil (or Enabled=false) skips adult scraping: the items are still indexed
	// and their local NFO files are reused, but they are never sent to the
	// regular Matcher.
	AdultOptions *AdultOptions
	// Incremental scans only Paths (newly detected files) and upserts them
	// without deleting anything from the library. Root and Kind still identify
	// the library the files belong to.
	Incremental bool
	Paths       []string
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
func (e *Engine) Run(ctx context.Context, opts RunOptions) (*Result, error) {
	if e.Store == nil {
		return nil, fmt.Errorf("scrape: engine has no store")
	}
	var lib *Library
	var err error
	if opts.Source != nil {
		lib, err = e.Store.AddLibraryFullSource("", opts.Root, opts.Kind, opts.SourceID)
	} else {
		lib, err = e.Store.AddLibrary(opts.Root, opts.Kind)
	}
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

	var scanRes *ScanResult
	if opts.Incremental {
		scanRes, err = ScanPaths(opts.Root, opts.Kind, opts.Paths)
		progress(Progress{LibraryID: lib.ID, Phase: "scan", Total: len(scanRes.All())})
	} else if opts.Source != nil {
		scanRes, err = ScanSource(ctx, opts.Source, opts.ScanRoot, opts.Kind, func(dirs int) {
			progress(Progress{LibraryID: lib.ID, Phase: "scan", Dirs: dirs})
		})
	} else {
		scanRes, err = ScanWithProgressKind(ctx, opts.Root, opts.Kind, func(dirs int) {
			progress(Progress{LibraryID: lib.ID, Phase: "scan", Dirs: dirs})
		})
	}
	if err != nil {
		run.Status, run.Message = "failed", err.Error()
		_ = e.Store.FinishRun(run)
		return nil, err
	}
	// Files the user split out of a multi-version item are not part of the
	// scan any more; their rows stay in place and are protected on publish.
	if overrides, oerr := e.Store.OverriddenPaths(lib.ID); oerr != nil {
		run.Status, run.Message = "failed", oerr.Error()
		_ = e.Store.FinishRun(run)
		return nil, oerr
	} else if len(overrides) > 0 {
		stripOverriddenPaths(scanRes, overrides)
	}
	// Items removed from the library stay out until the library is deleted,
	// even though their files are still on disk.
	hidden, herr := e.Store.HiddenKeys(lib.ID)
	if herr != nil {
		run.Status, run.Message = "failed", herr.Error()
		_ = e.Store.FinishRun(run)
		return nil, herr
	}
	scanned := len(scanRes.All())
	if len(hidden) > 0 {
		stripHiddenItems(scanRes, hidden)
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

	// Adult roots/sources mark newly inserted items as adult. The flag is
	// resolved from the run option, the library row (SetLibraryAdult) and,
	// for source libraries, the media source row. Only items with no row in
	// the previous index inherit it; matched rows keep their stored flag
	// (including a manual SetAdult(id,false)), so rescans and key renames
	// never overwrite the user's mark.
	adultRoot := opts.Adult || lib.Adult
	if opts.SourceID > 0 {
		srcRow, serr := e.Store.MediaSource(opts.SourceID)
		if serr != nil {
			return failRun(serr)
		}
		if srcRow != nil && srcRow.Adult {
			adultRoot = true
		}
	}

	// Adult items are only ever matched by the adult scraper. When adult
	// scraping is disabled (nil options or Enabled=false) they are skipped by
	// matching altogether and never fall back to the regular TMDB matcher.
	var adultScraper AdultScraper
	var adultConcurrency int
	var adultNotice string
	if opts.AdultOptions != nil && opts.AdultOptions.Enabled {
		if sc, aerr := NewAdultScraper(*opts.AdultOptions); aerr != nil {
			adultNotice = fmt.Sprintf("adult scraper unavailable: %v", aerr)
		} else {
			adultScraper = sc
			adultConcurrency = opts.AdultOptions.Concurrency
		}
	}

	// A scan that could not read everything (cancelled, offline disk, an
	// unreadable subtree) must never delete rows: the missing items are
	// unknown, not gone.
	complete := !opts.Incremental && !scanRes.Incomplete && ctx.Err() == nil

	// Carry match state and metadata over from the previous index. Without
	// this an upsert of the freshly parsed (unmatched) items would wipe every
	// manual match and every poster on each rescan.
	prev, err := e.Store.ItemsByLibrary(lib.ID)
	if err != nil {
		return failRun(err)
	}
	hadItems := len(prev) > 0
	// Remember the parsed name before the previous match's metadata (which
	// may be wrong) is carried over: the search must use the file name.
	for _, it := range all {
		it.searchTitle, it.searchYear, it.searchSet = it.Title, it.Year, true
	}
	renames := applyPreviousMatchesAdult(all, prev, adultRoot)
	if opts.Incremental {
		// A newly added version of an existing movie/episode shares its key;
		// keep the previously indexed files alongside the new one.
		for _, it := range all {
			old := prev[it.Key]
			if old == nil || old.Kind != it.Kind {
				continue
			}
			seen := make(map[string]struct{}, len(it.Paths))
			for _, p := range it.Paths {
				seen[p] = struct{}{}
			}
			for _, p := range old.Paths {
				if _, ok := seen[p]; !ok {
					it.Paths = append(it.Paths, p)
				}
			}
		}
	}
	// Reuse metadata from local NFO files unless disabled. Manual matches in
	// the database are the user's explicit decision and are left untouched.
	if !opts.NoNFOReuse && opts.Source == nil {
		reuseNFO(ctx, all, opts.GenreLanguage, func(done int, current string) {
			progress(Progress{LibraryID: lib.ID, Phase: "nfo", Total: total, Done: done, Current: current})
		})
	}
	if complete && len(all) == 0 && hadItems && scanned == 0 {
		return failRun(fmt.Errorf("scrape: scan found no media files; kept the existing library (delete it explicitly if the folder is really empty)"))
	}

	// Publish the fresh scan right away (parsed titles only). Matching can
	// take minutes, and the library page should not stay empty until it ends.
	// Upsert, not replace: dedupe may still move rows between keys, and
	// deleting here would drop favorites and playback history.
	if err := e.Store.UpsertItems(lib.ID, all); err != nil {
		return failRun(err)
	}
	if (opts.Matcher == nil && adultScraper == nil) || ctx.Err() != nil {
		// Without matching there is no dedupe step; move user data from the
		// old keys to the new ones now.
		if err := e.Store.MigrateRenamedItems(lib.ID, renames); err != nil {
			return failRun(err)
		}
	}

	matched, failed := 0, 0
	var messages []string
	var warning string
	if adultNotice != "" {
		messages = append(messages, adultNotice)
	}
	if (opts.Matcher != nil || adultScraper != nil) && ctx.Err() == nil {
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
		matched, failed, messages, warning = matchAll(ctx, opts.Matcher, adultScraper, adultConcurrency, all, opts.GenreLanguage, func(done, matched, failed int, current string, it *Item) {
			progress(Progress{LibraryID: lib.ID, Phase: "match", Total: total, Done: done,
				Matched: matched, Failed: failed, Current: current})
			if ctx.Err() == nil {
				persist(it, false)
			}
		})
		close(stopFlush)
		flushWG.Wait()
		persist(nil, true)

		// A failed search must not erase an earlier good match (TMDB is often
		// unreachable for a moment); put the previous metadata back.
		restorePreviousMatches(all, prev)
		for oldKey, newKey := range dedupeByTMDB(scanRes) {
			renames[oldKey] = newKey
		}
		// Episodes follow their series.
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
		// Merged duplicates disappear from the index here. Do not delete yet:
		// the only destructive write is the final publish below.
		if err := e.Store.UpsertItems(lib.ID, scanRes.All()); err != nil {
			return failRun(err)
		}
		// The old rows still exist, so progress/favorites can move to the new
		// keys before the final publish deletes them.
		if err := e.Store.MigrateRenamedItems(lib.ID, renames); err != nil {
			return failRun(err)
		}

		if warning == "" && ctx.Err() == nil && opts.Matcher != nil {
			enrichEpisodes(ctx, opts.Matcher, scanRes)
		}
		all = scanRes.All()
		total = len(all)
		matched, failed = 0, 0
		for _, it := range all {
			switch it.State {
			case MatchAuto, MatchNFO:
				matched++
			case MatchFailed:
				failed++
			}
		}
		// Episode titles/stills are complete; persist before artwork downloads
		// so a long "write" phase does not keep the index stale.
		if err := e.publishFinal(lib.ID, all, complete); err != nil {
			return failRun(err)
		}
	} else if err := e.publishFinal(lib.ID, all, complete); err != nil {
		return failRun(err)
	}
	// adult_meta is keyed by item id, which the freshly scanned Item values only
	// learn once the publish above assigned/kept the row. Save after publishing.
	if err := e.saveAdultMeta(lib.ID, all); err != nil {
		return failRun(err)
	}
	if !opts.Incremental {
		if err := e.syncCinemaClips(lib.ID, opts, scanRes, renames); err != nil {
			return failRun(err)
		}
	}

	var exportStats ExportStats
	if opts.Exporter != nil && ctx.Err() == nil && warning == "" {
		e.attachAdultMeta(lib.ID, all)
		progress(Progress{LibraryID: lib.ID, Phase: "write", Total: len(all), Matched: matched, Failed: failed})
		exportStats = opts.Exporter.Export(ctx, all, func(done, total int, current string) {
			progress(Progress{LibraryID: lib.ID, Phase: "write", Total: total, Done: done,
				Matched: matched, Failed: failed, Current: current})
		})
	}
	if ctx.Err() != nil {
		run.Status = "cancelled"
	} else {
		run.Status = "done"
		if !complete {
			messages = append(messages, "scan incomplete: entries that could not be read were kept")
		}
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

// stripOverriddenPaths removes manually split files from a scan result. Their
// rows already exist in the store and are kept by ReplaceItems because of the
// path_overrides rows.
func stripOverriddenPaths(res *ScanResult, overrides map[string]struct{}) {
	filter := func(items []*Item) []*Item {
		out := items[:0]
		for _, it := range items {
			kept := it.Paths[:0]
			for _, p := range it.Paths {
				if _, split := overrides[p]; !split {
					kept = append(kept, p)
				}
			}
			it.Paths = kept
			if len(it.Paths) > 0 {
				out = append(out, it)
			}
		}
		return out
	}
	res.Movies = filter(res.Movies)
	res.Series = filter(res.Series)
	res.Episodes = filter(res.Episodes)
}

// stripHiddenItems drops entries the user removed from the library. A hidden
// series key also hides any episode carrying it, including newly added files.
func stripHiddenItems(res *ScanResult, hidden map[string]struct{}) {
	drop := func(it *Item) bool {
		if _, ok := hidden[it.Key]; ok {
			return true
		}
		if it.Kind == KindEpisode && it.SeriesKey != "" {
			if _, ok := hidden[it.SeriesKey]; ok {
				return true
			}
		}
		return false
	}
	filter := func(items []*Item) []*Item {
		out := items[:0]
		for _, it := range items {
			if !drop(it) {
				out = append(out, it)
			}
		}
		return out
	}
	res.Movies = filter(res.Movies)
	res.Series = filter(res.Series)
	res.Episodes = filter(res.Episodes)
}

// attachAdultMeta fills Item.AdultMeta from the stored adult_meta rows before
// NFO export, so later scans keep the adult fields of previously scraped
// items. A payload set during the current pass (fresh scrape) wins.
func (e *Engine) attachAdultMeta(libraryID int64, items []*Item) {
	if e.Store == nil || len(items) == 0 {
		return
	}
	needed := false
	for _, it := range items {
		if it != nil && it.Adult && it.AdultMeta == "" {
			needed = true
			break
		}
	}
	if !needed {
		return
	}
	metas, err := e.Store.AdultMetaPayloads(libraryID)
	if err != nil || len(metas) == 0 {
		return
	}
	for _, it := range items {
		if it != nil && it.Adult && it.AdultMeta == "" {
			if payload := metas[it.Key]; payload != "" {
				it.AdultMeta = payload
			}
		}
	}
}

// publishFinal writes the authoritative result of a pass. Only a complete scan
// may delete rows that vanished from the disk; an incomplete one is an upsert.
func (e *Engine) publishFinal(libraryID int64, items []*Item, complete bool) error {
	if complete {
		return e.Store.ReplaceItems(libraryID, items)
	}
	return e.Store.UpsertItems(libraryID, items)
}

// applyAdultDetail copies the generic item fields an adult provider supplies
// onto the item. Fields the provider left blank do not erase earlier values
// (a sparse provider response must not wipe existing artwork/overview); the
// platform-specific fields live in the adult_meta payload.
func applyAdultDetail(it *Item, d *AdultDetail) {
	if it == nil || d == nil {
		return
	}
	if title := strings.TrimSpace(d.Title); title != "" {
		it.Title = title
	}
	if strings.TrimSpace(d.Outline) != "" {
		it.Overview = d.Outline
	}
	if strings.TrimSpace(d.Cover) != "" {
		it.Poster = d.Cover
	}
	if strings.TrimSpace(d.Fanart) != "" {
		it.Backdrop = d.Fanart
	}
	if y := yearFromDate(d.ReleaseDate); y > 0 {
		it.Year = y
	}
	if d.Rating > 0 {
		it.Rating = d.Rating
	}
}

// adultDetailJSON renders an AdultDetail as the adult_meta payload.
func adultDetailJSON(d *AdultDetail) (string, error) {
	if d == nil {
		return "{}", nil
	}
	b, err := json.Marshal(d)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// adultMatchUpdate builds the Store.MatchUpdate for an adult-scraped item so
// the generic fields and match state can be written with UpdateMatch.
func adultMatchUpdate(it *Item) MatchUpdate {
	return MatchUpdate{
		Title: it.Title, Year: it.Year, EndYear: it.EndYear, Status: it.Status,
		Overview: it.Overview, Poster: it.Poster, Backdrop: it.Backdrop, Logo: it.Logo,
		Certification: it.Certification,
		CollectionID:  it.CollectionID, CollectionName: it.CollectionName,
		CollectionPoster: it.CollectionPoster, CollectionBackdrop: it.CollectionBackdrop,
		Rating: it.Rating, Runtime: it.Runtime, Genres: it.Genres, People: it.People,
		TMDBID: it.TMDBID, State: it.State, Score: it.Score,
	}
}

// ScrapeAdultItem runs the adult scraper for one stored item, fills its generic
// metadata fields and persists the row plus its adult_meta payload. On failure
// an item that had no earlier match is recorded as failed; an earlier match is
// left untouched so a temporary provider outage does not erase good metadata.
// It is used by the manual "scrape now" action; scans use the batched path in
// Engine.Run.
func ScrapeAdultItem(ctx context.Context, st *Store, scraper AdultScraper, it *Item) (*AdultDetail, error) {
	if it == nil {
		return nil, fmt.Errorf("scrape: adult match: nil item")
	}
	detail, err := MatchAdultItem(ctx, scraper, it)
	if err != nil {
		if st != nil && it.ID > 0 && it.State != MatchAuto && it.State != MatchManual && it.State != MatchNFO {
			it.State = MatchFailed
			_ = st.UpdateMatch(it.ID, adultMatchUpdate(it))
		}
		return nil, err
	}
	payload, err := adultDetailJSON(detail)
	if err != nil {
		return nil, err
	}
	applyAdultDetail(it, detail)
	it.AdultMeta = payload
	it.State, it.Score = MatchAuto, 1
	if st != nil && it.ID > 0 {
		if err := st.UpdateMatch(it.ID, adultMatchUpdate(it)); err != nil {
			return nil, err
		}
		if err := st.SaveAdultMeta(it.ID, detail.Provider, payload); err != nil {
			return nil, err
		}
	}
	return detail, nil
}

// saveAdultMeta persists the adult_meta payloads gathered during this pass.
// The payload lives on an adult item in memory until the publish step has
// created or kept its row; the row id is then resolved by (library, key).
func (e *Engine) saveAdultMeta(libraryID int64, items []*Item) error {
	if e.Store == nil {
		return nil
	}
	for _, it := range items {
		if it == nil || !it.Adult || strings.TrimSpace(it.AdultMeta) == "" {
			continue
		}
		provider := ""
		var detail AdultDetail
		if err := json.Unmarshal([]byte(it.AdultMeta), &detail); err == nil {
			provider = detail.Provider
		}
		id, err := e.Store.ItemIDByLibraryKey(libraryID, it.Key)
		if err != nil {
			if errors.Is(err, ErrItemNotFound) {
				continue
			}
			return err
		}
		if err := e.Store.SaveAdultMeta(id, provider, it.AdultMeta); err != nil {
			return err
		}
	}
	return nil
}

// applyPreviousMatches copies match state and metadata from the previous index
// onto the freshly scanned items. Manual matches are carried over verbatim and
// are later skipped by the matcher; automatic matches keep their metadata until
// a new lookup succeeds. Rows are matched by key first and, when a parse fix
// changed the key, by a shared file path. It returns the old→new key renames
// so playback history and favorites can follow the row.
func applyPreviousMatches(items []*Item, prev map[string]*Item) map[string]string {
	return applyPreviousMatchesAdult(items, prev, false)
}

// applyPreviousMatchesAdult is applyPreviousMatches with the root's adult
// flag. Matched previous rows keep their stored adult mark (so a manual
// SetAdult(id,false) survives rescans, renames and dedupe merges); rows with
// no previous match are new and inherit adultRoot.
func applyPreviousMatchesAdult(items []*Item, prev map[string]*Item, adultRoot bool) map[string]string {
	renames := map[string]string{}
	byPath := map[string]*Item{}
	for _, old := range prev {
		for _, p := range old.Paths {
			if _, ok := byPath[p]; !ok {
				byPath[p] = old
			}
		}
	}
	for _, it := range items {
		old := prev[it.Key]
		renamed := false
		if old == nil {
			for _, p := range it.Paths {
				if cand := byPath[p]; cand != nil && cand.Kind == it.Kind {
					old, renamed = cand, true
					break
				}
			}
		}
		if old == nil {
			if adultRoot {
				it.Adult = true
			}
			continue
		}
		if renamed {
			renames[old.Key] = it.Key
		}
		it.Favorite = it.Favorite || old.Favorite
		// Private/adult flags are user marks on the old row; a key change must
		// not silently drop them when the fresh scan carries no flags. Adult
		// takes the stored value verbatim: a fresh adult root must not turn a
		// cleared mark back on.
		it.Private = it.Private || old.Private
		it.Adult = old.Adult
		it.CreatedAt = old.CreatedAt
		switch old.State {
		case MatchManual:
			copyMatchFields(it, old)
			it.State, it.Score = MatchManual, old.Score
		case MatchAuto:
			// Adult matches come from the adult provider and carry no TMDB id;
			// their metadata must still survive a rescan.
			if old.TMDBID == 0 && !old.Adult {
				continue
			}
			copyMatchFields(it, old)
			it.State, it.Score = MatchAuto, old.Score
		}
	}
	return renames
}

// restorePreviousMatches undoes a failed lookup that overwrote an earlier good
// match: the old metadata wins instead of the item losing its poster/title.
func restorePreviousMatches(items []*Item, prev map[string]*Item) {
	for _, it := range items {
		if it.State != MatchFailed {
			continue
		}
		old := prev[it.Key]
		if old == nil || (old.State != MatchAuto && old.State != MatchManual) {
			continue
		}
		if old.State == MatchAuto && old.TMDBID == 0 && !old.Adult {
			continue
		}
		copyMatchFields(it, old)
		it.State, it.Score = old.State, old.Score
	}
}

func copyMatchFields(dst, src *Item) {
	dst.Title, dst.Year, dst.EndYear, dst.Status = src.Title, src.Year, src.EndYear, src.Status
	dst.TMDBID, dst.Overview = src.TMDBID, src.Overview
	dst.Poster, dst.Backdrop, dst.Logo = src.Poster, src.Backdrop, src.Logo
	dst.Certification = src.Certification
	dst.Rating, dst.Runtime = src.Rating, src.Runtime
	dst.Genres, dst.People = src.Genres, src.People
	dst.CollectionID, dst.CollectionName = src.CollectionID, src.CollectionName
	dst.CollectionPoster, dst.CollectionBackdrop = src.CollectionPoster, src.CollectionBackdrop
	dst.CollectionChecked = src.CollectionChecked
	dst.Favorite = dst.Favorite || src.Favorite
}

// matchWorkers is how many items are matched against TMDB at once. Matching is
// network-bound, so a small pool overlaps request latency without hammering
// the API (the TMDB client still paces all requests through one limiter).
const matchWorkers = 4

// matchAll matches movies and series concurrently and returns the counts.
// progress is called after each item with the item itself so callers can
// publish it before the whole pass finishes.
//
// Items marked Adult are routed only to adultScraper. When adultScraper is nil
// they are skipped (left for a later manual scrape) and never sent to m; a
// failed adult lookup is recorded as such and never falls back to m either.
// Non-adult items are skipped when m is nil (adult-only pass).
func matchAll(ctx context.Context, m Matcher, adultScraper AdultScraper, adultConcurrency int, items []*Item, genreLang string, progress func(done, matched, failed int, current string, it *Item)) (matched, failed int, messages []string, warning string) {
	if len(items) == 0 {
		return 0, 0, nil, ""
	}
	const maxConsecutiveErrors = 2
	workers := matchWorkers
	if len(items) < workers {
		workers = len(items)
	}
	var adultSem chan struct{}
	if adultScraper != nil {
		n := adultConcurrency
		if n <= 0 {
			n = 1
		}
		adultSem = make(chan struct{}, n)
	}
	matchCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	var mu sync.Mutex
	var aborted int32
	var adultAborted int32
	done, errStreak, adultErrStreak := 0, 0, 0
	jobs := make(chan *Item)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for it := range jobs {
				if matchCtx.Err() != nil || atomic.LoadInt32(&aborted) != 0 {
					return
				}
				// A manual match or a local NFO match is authoritative; never replace it.
				if it.State == MatchManual || it.State == MatchNFO {
					mu.Lock()
					done++
					if it.State == MatchNFO {
						matched++
					}
					d, ma, fa := done, matched, failed
					mu.Unlock()
					progress(d, ma, fa, it.DisplayTitle(), it)
					continue
				}
				// Adult items only ever go to the adult scraper. With adult
				// scraping off they are skipped here; the regular Matcher must
				// never see them.
				if it.Adult || m == nil {
					if it.Adult && adultScraper != nil {
						// After repeated adult service failures, skip remaining
						// adult items without sending more requests; they keep
						// their previous state for a later retry. Ordinary
						// items keep matching through the regular matcher.
						skipAdult := func() {
							mu.Lock()
							done++
							d, ma, fa := done, matched, failed
							mu.Unlock()
							progress(d, ma, fa, it.DisplayTitle(), it)
						}
						if atomic.LoadInt32(&adultAborted) != 0 {
							skipAdult()
							continue
						}
						select {
						case adultSem <- struct{}{}:
						case <-matchCtx.Done():
							return
						}
						if matchCtx.Err() != nil {
							<-adultSem
							return
						}
						if atomic.LoadInt32(&adultAborted) != 0 {
							<-adultSem
							skipAdult()
							continue
						}
						detail, aerr := MatchAdultItem(matchCtx, adultScraper, it)
						if matchCtx.Err() != nil || atomic.LoadInt32(&aborted) != 0 {
							<-adultSem
							return
						}
						mu.Lock()
						done++
						if aerr != nil {
							// Record the failure and continue: no retry loop and
							// no fallback to the regular TMDB matcher. A previous
							// match is restored later by restorePreviousMatches.
							it.State = MatchFailed
							failed++
							if len(messages) < 5 {
								messages = append(messages, fmt.Sprintf("%s: %v", it.DisplayTitle(), aerr))
							}
							if isAdultServiceFailure(aerr) {
								adultErrStreak++
								if adultErrStreak >= maxConsecutiveErrors && warning == "" {
									warning = fmt.Sprintf("成人刮削连续请求失败，已跳过后续成人匹配并保留未处理条目（请检查网络或代理设置）：%v", aerr)
									atomic.StoreInt32(&adultAborted, 1)
								}
							} else if errors.Is(aerr, ErrAdultNoCandidates) {
								// A successful search with no hits is not a
								// network failure; keep processing the rest.
								adultErrStreak = 0
							}
						} else {
							adultErrStreak = 0
							applyAdultDetail(it, detail)
							if payload, perr := adultDetailJSON(detail); perr == nil {
								it.AdultMeta = payload
							}
							it.State, it.Score = MatchAuto, 1
							matched++
						}
						d, ma, fa := done, matched, failed
						mu.Unlock()
						<-adultSem
						progress(d, ma, fa, it.DisplayTitle(), it)
						continue
					}
					mu.Lock()
					done++
					d, ma, fa := done, matched, failed
					mu.Unlock()
					progress(d, ma, fa, it.DisplayTitle(), it)
					continue
				}
				err := MatchItem(matchCtx, m, it)
				if atomic.LoadInt32(&aborted) != 0 {
					return
				}
				mu.Lock()
				done++
				if err != nil {
					failed++
					if len(messages) < 5 {
						messages = append(messages, fmt.Sprintf("%s: %v", it.DisplayTitle(), err))
					}
					errStreak++
					if errStreak >= maxConsecutiveErrors && warning == "" {
						warning = fmt.Sprintf("TMDB 连续请求失败，已跳过后续匹配并保留本地索引（请检查网络或代理设置）：%v", err)
						atomic.StoreInt32(&aborted, 1)
						cancel()
					}
				} else {
					errStreak = 0
					it.Genres = NormalizeGenreNames(it.Genres, genreLang)
					if it.State == MatchAuto {
						matched++
					}
				}
				d, ma, fa := done, matched, failed
				mu.Unlock()
				progress(d, ma, fa, it.DisplayTitle(), it)
				if atomic.LoadInt32(&aborted) != 0 {
					return
				}
			}
		}()
	}
send:
	for _, it := range items {
		if atomic.LoadInt32(&aborted) != 0 {
			break
		}
		select {
		case jobs <- it:
		case <-matchCtx.Done():
			break send
		}
	}
	close(jobs)
	wg.Wait()
	return matched, failed, messages, warning
}

// alternativeTitles returns extra TMDB queries from the release name when the
// parsed title does not match: Chinese names in brackets
// ("[大话西游之月光宝盒].A.Chinese.Odyssey...") and, for movies, the folder name.
func alternativeTitles(it *Item) []string {
	if len(it.Paths) == 0 {
		return nil
	}
	var out []string
	// Seed with the parsed name, not a previous (possibly wrong) match title.
	seen := map[string]bool{NormKey(it.searchName()): true}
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

// englishSearcher is optionally implemented by matchers that can run a search
// with en-US titles while detail requests keep the configured language. A
// release folder often carries only the English title while the localized
// TMDB result lists the Chinese one ("The Captain" -> 中国机长, "Hi Mom" ->
// 你好，李焕英); the localized search then finds the right film but scores 0.
type englishSearcher interface {
	SearchMovieEnglish(ctx context.Context, query string, year int) ([]SearchResult, error)
	SearchTVEnglish(ctx context.Context, query string, year int) ([]SearchResult, error)
}

// MatchItem runs the same matching rules as a scan for one item (movie or
// series) and fills its match metadata in place. It lets callers re-identify a
// single item without walking a folder.
func MatchItem(ctx context.Context, m Matcher, it *Item) error {
	switch it.Kind {
	case KindMovie:
		return matchMovie(ctx, m, it)
	case KindSeries:
		return matchSeries(ctx, m, it)
	}
	return nil
}

func matchMovie(ctx context.Context, m Matcher, it *Item) error {
	// An explicit {tmdb-...} annotation is authoritative.
	if it.TMDBHint > 0 {
		if d, derr := m.Movie(ctx, it.TMDBHint); derr == nil {
			it.State, it.Score, it.TMDBID = MatchAuto, 1, it.TMDBHint
			applyMovieDetail(it, d)
			return nil
		}
	}
	name, year := it.searchName(), it.searchYearOr()
	best, score, err := searchBest(ctx, m.SearchMovie, name, year, false)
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
		if cand, s, aerr := searchBest(ctx, m.SearchMovie, alt, year, false); aerr == nil && s > score {
			best, score = cand, s
		}
	}
	if needsEnglishFallback(best, score, year, name) {
		if en, ok := m.(englishSearcher); ok {
			// A popularity tie-break is only safe for the main title: an
			// alternative query (the folder name) can be ambiguous, and two
			// equal matches there must not displace the specific file name.
			for i, q := range append([]string{name}, alternativeTitles(it)...) {
				if ctx.Err() != nil {
					break
				}
				cand, s, aerr := searchBest(ctx, en.SearchMovieEnglish, q, year, false)
				if aerr != nil {
					continue
				}
				if (i == 0 && betterMatch(cand, s, best, score)) || (i > 0 && s > score) {
					best, score = cand, s
				}
			}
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
	// A folder/season label is not a show; never search TMDB for it (a lone
	// "Special" folder used to match "LOL: ... Halloween Special").
	name, year := it.searchName(), it.searchYearOr()
	if titleIsContainer(name) {
		it.State, it.Score = MatchFailed, 0
		return nil
	}
	if it.TMDBHint > 0 {
		if d, derr := m.TV(ctx, it.TMDBHint); derr == nil {
			it.State, it.Score, it.TMDBID = MatchAuto, 1, it.TMDBHint
			applyTVDetail(it, d)
			return nil
		}
	}
	best, score, err := searchBest(ctx, m.SearchTV, name, year, true)
	if err != nil {
		it.State = MatchFailed
		return err
	}
	for _, alt := range alternativeTitles(it) {
		if score >= MatchThreshold {
			break
		}
		if cand, s, aerr := searchBest(ctx, m.SearchTV, alt, year, true); aerr == nil && s > score {
			best, score = cand, s
		}
	}
	if needsEnglishFallback(best, score, year, name) {
		if en, ok := m.(englishSearcher); ok {
			for i, q := range append([]string{name}, alternativeTitles(it)...) {
				if ctx.Err() != nil {
					break
				}
				cand, s, aerr := searchBest(ctx, en.SearchTVEnglish, q, year, true)
				if aerr != nil {
					continue
				}
				if (i == 0 && betterMatch(cand, s, best, score)) || (i > 0 && s > score) {
					best, score = cand, s
				}
			}
		}
	}
	if best == nil || score < MatchThreshold {
		it.State = MatchFailed
		it.Score = score
		return nil
	}
	it.State, it.Score, it.TMDBID = MatchAuto, score, best.ID
	if d, err := m.TV(ctx, best.ID); err == nil {
		applyTVDetail(it, d)
	} else {
		applySearchHit(it, *best)
	}
	return nil
}

// needsEnglishFallback decides whether a localized search result is good
// enough to stop. A confident hit from the right year does not need the extra
// request; an exact title from another year does (the localized TMDB entry
// often only has the Chinese name, which scores 0 for an English folder).
// Latin titles that only matched by containment also get a second look: the
// en-US search often finds the exact title (Your Name vs What's Your Name?).
// Mixed Han+Latin names are always checked, because splitting them can make a
// short Chinese segment ("战斗天使") match an unrelated film exactly while the
// full release name ("阿丽塔：战斗天使 Alita Battle Angel") is still the real one.
func needsEnglishFallback(best *SearchResult, score float64, year int, query string) bool {
	if best == nil || score < MatchThreshold {
		return true
	}
	if year > 0 && best.year() != year {
		return true
	}
	han, latin := titleScripts(query)
	if len(latin) > 0 && len(han) > 0 {
		return true
	}
	return len(latin) > 0 && score < 0.999
}

// titleCoverage counts how many words/Han runs of the full title appear in
// any name of the candidate. It breaks equal-score ties in favour of the hit
// that actually explains the whole release name.
func titleCoverage(full string, cand *SearchResult) int {
	if cand == nil {
		return 0
	}
	names := []string{cand.Title, cand.Name, cand.OriginalTitle, cand.OriginalName}
	nk := make([]string, 0, len(names))
	for _, n := range names {
		if k := NormKey(n); k != "" {
			nk = append(nk, k)
		}
	}
	var segs []string
	var cur strings.Builder
	flush := func() {
		if cur.Len() > 0 {
			if k := NormKey(cur.String()); k != "" {
				segs = append(segs, k)
			}
			cur.Reset()
		}
	}
	for _, r := range strings.ToLower(full) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			cur.WriteRune(r)
		} else {
			flush()
		}
	}
	flush()
	covered := 0
	for _, seg := range segs {
		for _, n := range nk {
			if strings.Contains(n, seg) {
				covered++
				break
			}
		}
	}
	return covered
}

// betterMatch reports whether cand should replace the current best result.
// Equal scores prefer the more popular title, which breaks ties between a
// feature film and a short/extra with an identical name.
func betterMatch(cand *SearchResult, score float64, best *SearchResult, bestScore float64) bool {
	if cand == nil {
		return false
	}
	if score > bestScore {
		return true
	}
	if score < bestScore {
		return false
	}
	return score > 0 && (best == nil || cand.Popularity > best.Popularity)
}

// titleScripts reports whether a title contains Han characters and/or Latin
// letters/digits (separators and punctuation are ignored).
func titleScripts(s string) (han, latin []rune) {
	for _, r := range s {
		switch {
		case r >= 0x4e00 && r <= 0x9fff:
			han = append(han, r)
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			latin = append(latin, r)
		}
	}
	return han, latin
}

// applyTVDetail copies a series detail response onto the item.
func applyTVDetail(it *Item, d *TVDetail) {
	it.Title = orDefault(d.Name, it.Title)
	it.Overview = d.Overview
	it.Poster, it.Backdrop, it.Logo = d.PosterPath, d.Backdrop, d.Logo
	it.Certification = d.Certification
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
		// Adult series must never be sent to the regular TMDB matcher, not even
		// when a previously-matched show was later marked adult (it keeps its
		// old MatchAuto state + TMDBID across rescans).
		if s == nil || s.Adult || (s.State != MatchAuto && s.State != MatchManual) || s.TMDBID == 0 {
			continue
		}
		bySeason := map[int][]*Item{}
		for _, ep := range eps {
			if ep.Adult {
				continue
			}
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
	it.Certification = d.Certification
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
				// Network/proxy errors repeat for every variant and alternative
				// query; stop here instead of multiplying timeouts.
				return false
			}
			// Always score against the parsed year, even when the request drops
			// the server-side year filter. A mirror that ignores the filter must
			// not make an exact title from the wrong year (The Captain, 2013 vs
			// the 2019 folder) look like a perfect match.
			// On equal scores prefer the hit that covers more of the full
			// title: the sequel "方世玉续集" must not lose to the shorter,
			// more popular "方世玉", and "Alita: Battle Angel" must not lose
			// to the unrelated "战斗天使".
			cand, score := bestMatch(q, year, hits, lenientYear)
			if cand != nil && (score > bestScore ||
				(score == bestScore && score > 0 && best != nil && titleCoverage(title, cand) > titleCoverage(title, best))) {
				best, bestScore = cand, score
			}
			// A perfect title+year hit needs no further variants.
			if bestScore >= 0.999 {
				return true
			}
		}
		return true
	}
	ok := pass(year)
	if ok && bestScore < MatchThreshold && year > 0 && firstErr == nil {
		// The year may have filtered out the right title (season-pack year,
		// localized release year); retry without the server-side filter.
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
	qLoose := looseTitleKey(title)
	qWords := looseWords(title)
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
		case qLoose != "" && qLoose == looseTitleKey(name):
			// Same title differing only in connector words: "Once Upon A Time
			// In China America" vs "Once Upon a Time in China and America".
			titleScore = max(titleScore, 0.9)
		case len(qWords) >= 3 && wordsInOrder(qWords, looseWords(name)):
			// Every query word appears in order, with extra subtitle words in
			// the TMDB title.
			titleScore = max(titleScore, 0.8)
		default:
			titleScore = max(titleScore, 0.6*tokenOverlap(qt, rt))
		}
	}
	if titleScore == 0 {
		return 0
	}
	yearScore := 0.0
	if year > 0 {
		switch d := r.year() - year; {
		case d == 0 && r.year() > 0:
			yearScore = 0.1
		case (d == 1 || d == -1) && r.year() > 0:
			yearScore = 0.05
		case r.year() == 0:
			// A hit without a release date is not evidence for the year; it
			// used to score as a perfect match ("The Captain" 1473130).
			yearScore = -0.25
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

// titleStopWords are short English connectors that release names and TMDB
// titles disagree on ("Once Upon a Time in China and America").
var titleStopWords = map[string]bool{
	"a": true, "an": true, "the": true, "and": true, "of": true,
	"in": true, "on": true, "to": true, "at": true, "for": true, "with": true,
}

// looseWords tokenises a title, drops the connector words above and turns
// Roman numerals into digits ("Episode II" -> ["episode","2"]).
func looseWords(s string) []string {
	var words []string
	var cur strings.Builder
	flush := func() {
		if cur.Len() > 0 {
			words = append(words, cur.String())
			cur.Reset()
		}
	}
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			cur.WriteRune(r)
		} else {
			flush()
		}
	}
	flush()
	out := words[:0]
	for _, w := range words {
		if titleStopWords[w] {
			continue
		}
		if n, ok := romanNumeral[w]; ok {
			w = strconv.Itoa(n)
		}
		out = append(out, w)
	}
	return out
}

// looseTitleKey removes separators and the connector words above, so titles
// that differ only by them compare equal. Non-Latin scripts are kept as-is.
func looseTitleKey(s string) string {
	return strings.Join(looseWords(s), "")
}

// wordsInOrder reports whether every word of q appears in t in order. It
// bridges subtitle differences such as "Demon Slayer the Movie Mugen Train"
// against "Demon Slayer -Kimetsu no Yaiba- The Movie: Mugen Train".
func wordsInOrder(q, t []string) bool {
	i := 0
	for _, w := range t {
		if i < len(q) && w == q[i] {
			i++
		}
	}
	return i == len(q)
}

// romanNumeral maps the Roman numerals used in film titles (I–XIII).
var romanNumeral = map[string]int{
	"i": 1, "ii": 2, "iii": 3, "iv": 4, "v": 5, "vi": 6, "vii": 7,
	"viii": 8, "ix": 9, "x": 10, "xi": 11, "xii": 12, "xiii": 13,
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
// differently named folders). It returns old→new key renames for the merged
// rows so their playback history can be moved before deletion.
func dedupeByTMDB(r *ScanResult) map[string]string {
	renames := map[string]string{}
	keptSeries := map[int64]*Item{}
	remap := map[string]string{}
	series := r.Series[:0]
	for _, s := range r.Series {
		// Local NFO matches carry an explicit TMDB id too; two folders of the
		// same show (one with a {tmdb-...} hint, one without) must merge just
		// like two auto matches.
		if s.TMDBID == 0 || (s.State != MatchAuto && s.State != MatchNFO) {
			series = append(series, s)
			continue
		}
		if k, ok := keptSeries[s.TMDBID]; ok {
			remap[s.Key] = k.Key
			renames[s.Key] = k.Key
			k.Paths = append(k.Paths, s.Paths...)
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
		oldKey := ep.Key
		if nk, ok := remap[ep.SeriesKey]; ok {
			ep.SeriesKey = nk
			ep.Key = "e:" + nk + ":" + itoa(ep.Season) + ":" + itoa(ep.Episode)
			renames[oldKey] = ep.Key
		}
		if kept, ok := epByKey[ep.Key]; ok {
			kept.Paths = append(kept.Paths, ep.Paths...)
			renames[oldKey] = kept.Key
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
			renames[m.Key] = k.Key
			continue
		}
		keptMovies[m.TMDBID] = m
		movies = append(movies, m)
	}
	r.Movies = movies
	return renames
}

// SortedPaths is a helper for callers that need the main file first.
func SortedPaths(paths []string) []string {
	out := append([]string(nil), paths...)
	sort.Slice(out, func(i, j int) bool { return qualityRank(out[i]) > qualityRank(out[j]) })
	return out
}

// BackfillArtwork fills missing poster/backdrop/logo paths for matched movies
// and series from their TMDB detail. NFO-reused items skip the normal match
// request, so without this pass their shelves stay image-less; existing
// artwork is never overwritten.
func BackfillArtwork(ctx context.Context, st *Store, m Matcher, limit int) (int, error) {
	if st == nil || m == nil {
		return 0, nil
	}
	items, err := st.ItemsMissingArtwork(limit)
	if err != nil {
		return 0, err
	}
	done := 0
	for _, it := range items {
		if err := ctx.Err(); err != nil {
			return done, err
		}
		var poster, backdrop, logo string
		switch it.Kind {
		case KindMovie:
			if d, err := m.Movie(ctx, it.TMDBID); err == nil {
				poster, backdrop, logo = d.PosterPath, d.Backdrop, d.Logo
			}
		case KindSeries:
			if d, err := m.TV(ctx, it.TMDBID); err == nil {
				poster, backdrop, logo = d.PosterPath, d.Backdrop, d.Logo
			}
		}
		changed := (it.Poster == "" && poster != "") ||
			(it.Backdrop == "" && backdrop != "") ||
			(it.Logo == "" && logo != "")
		if !changed {
			continue
		}
		if err := st.SetItemArtwork(it.ID, poster, backdrop, logo); err == nil {
			done++
		}
	}
	return done, nil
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

// BackfillCertifications fills missing US certifications for matched movies
// and series, so indexes created before the column existed catch up without a
// full rescan.
func BackfillCertifications(ctx context.Context, st *Store, m Matcher, limit int) (int, error) {
	if st == nil || m == nil {
		return 0, nil
	}
	items, err := st.ItemsMissingCertifications(limit)
	if err != nil {
		return 0, err
	}
	done := 0
	for _, it := range items {
		if err := ctx.Err(); err != nil {
			return done, err
		}
		var certification string
		switch it.Kind {
		case KindMovie:
			if d, err := m.Movie(ctx, it.TMDBID); err == nil {
				certification = d.Certification
			}
		case KindSeries:
			if d, err := m.TV(ctx, it.TMDBID); err == nil {
				certification = d.Certification
			}
		}
		if certification != "" {
			if err := st.SetItemCertification(it.ID, certification); err == nil {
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

// syncCinemaClips resolves scanned clip parent keys to item ids, inherits the
// parent private/adult flags and stores the clip set for the scanned root.
func (e *Engine) syncCinemaClips(libraryID int64, opts RunOptions, scanRes *ScanResult, renames map[string]string) error {
	if e.Store == nil || scanRes == nil {
		return nil
	}
	sourceID := opts.SourceID
	root := opts.Root
	if opts.Source != nil {
		root = opts.ScanRoot
		if root == "" {
			root = "/"
		}
	}
	clips := append([]CinemaClip(nil), scanRes.Clips...)
	for i := range clips {
		key := clips[i].itemKey
		if newKey, ok := renames[key]; ok && newKey != "" {
			key = newKey
		}
		if key == "" {
			continue
		}
		id, err := e.Store.ItemIDByLibraryKey(libraryID, key)
		if err != nil {
			continue
		}
		clips[i].ItemID = id
		if it, ierr := e.Store.GetItem(id); ierr == nil && it != nil {
			clips[i].Private = clips[i].Private || it.Private
			clips[i].Adult = clips[i].Adult || it.Adult
		}
	}
	if err := e.Store.SyncCinemaClips(sourceID, root, clips); err != nil {
		return err
	}
	if opts.CinemaFolder != "" && opts.Source == nil {
		folderClips, ferr := ScanClipFolder(opts.CinemaFolder)
		if ferr == nil {
			if err := e.Store.SyncCinemaClips(0, opts.CinemaFolder, folderClips); err != nil {
				return err
			}
		}
	}
	return nil
}
