package daemon

import (
	"context"
	"fmt"
	"strings"

	"github.com/EasyTidy/MeowFlix/internal/agent"
	"github.com/EasyTidy/MeowFlix/pkg/scrape"
)

// watchMeta is the metadata fetched from TMDB to enrich one external watch.
type watchMeta struct {
	TMDBID       int64
	Year         int
	Kind         string
	PosterPath   string
	BackdropPath string
	Overview     string
}

type watchMetaLookupFunc func(ctx context.Context, title string, year int, kind string, tmdbID int64, adult bool) (*watchMeta, error)

// AgentWatchlogEnabled implements ui.Backend.
func (d *Daemon) AgentWatchlogEnabled() bool {
	cfg := d.config()
	return cfg != nil && cfg.Agent.Watchlog.Enabled
}

func watchlogRecord(w *scrape.ExternalWatch) *agent.WatchlogRecord {
	if w == nil {
		return nil
	}
	return &agent.WatchlogRecord{
		ID: w.ID, Title: w.Title, Year: w.Year, Kind: w.Kind, TMDBID: w.TMDBID,
		WatchedAt: w.WatchedAt, Venue: w.Venue, VenueKind: w.VenueKind,
		Rating: w.Rating, Favorite: w.Favorite, Note: w.Note,
		PosterPath: w.PosterPath, BackdropPath: w.BackdropPath, Overview: w.Overview,
		IsAdult: w.IsAdult, MatchState: w.MatchState,
		CreatedAt: w.CreatedAt, UpdatedAt: w.UpdatedAt,
	}
}

func (d *Daemon) watchStore() (*scrape.Store, error) {
	st := d.local.Load()
	if st == nil {
		return nil, fmt.Errorf("local library is disabled")
	}
	return st, nil
}

// ExternalWatchCreate implements ui.Backend: insert with dedupe, then enrich
// non-duplicate records from TMDB. Enrichment failures never fail the add.
func (d *Daemon) ExternalWatchCreate(in agent.WatchlogInput) (*agent.WatchlogRecord, bool, error) {
	st, err := d.watchStore()
	if err != nil {
		return nil, false, err
	}
	w := scrape.ExternalWatch{
		Title: in.Title, Year: in.Year, Kind: in.Kind, TMDBID: in.TMDBID,
		WatchedAt: in.WatchedAt, Venue: in.Venue, VenueKind: in.VenueKind,
		Rating: in.Rating, Favorite: in.Favorite, Note: in.Note, IsAdult: in.IsAdult,
	}
	rec, dup, err := st.CreateExternalWatch(w, in.Force)
	if err != nil {
		return nil, false, err
	}
	if !dup && rec != nil {
		rec = d.enrichExternalWatch(context.Background(), st, rec)
	}
	return watchlogRecord(rec), dup, nil
}

func (d *Daemon) enrichExternalWatch(ctx context.Context, st *scrape.Store, rec *scrape.ExternalWatch) *scrape.ExternalWatch {
	// Adult records without an explicit tmdb_id are never looked up by title.
	if rec.IsAdult && rec.TMDBID == 0 {
		return rec
	}
	lookup := d.watchMetaLookup
	if lookup == nil {
		lookup = d.defaultWatchMetaLookup
	}
	meta, err := lookup(ctx, rec.Title, rec.Year, rec.Kind, rec.TMDBID, rec.IsAdult)
	if err != nil || meta == nil || meta.TMDBID == 0 {
		return rec
	}
	patch := scrape.WatchlogPatch{
		TMDBID:     &meta.TMDBID,
		MatchState: strPtr("matched"),
	}
	if meta.Year > 0 {
		patch.Year = &meta.Year
	}
	if meta.Kind != "" {
		patch.Kind = &meta.Kind
	}
	if meta.PosterPath != "" {
		patch.PosterPath = &meta.PosterPath
	}
	if meta.BackdropPath != "" {
		patch.BackdropPath = &meta.BackdropPath
	}
	if meta.Overview != "" {
		patch.Overview = &meta.Overview
	}
	updated, uerr := st.UpdateExternalWatch(rec.ID, patch)
	if uerr != nil {
		return rec
	}
	return updated
}

func strPtr(s string) *string { return &s }

// defaultWatchMetaLookup queries the configured TMDB client. It returns
// (nil, nil) when TMDB is not configured, when no unique title/year match is
// found, or when an adult record has no explicit tmdb_id (adult records are
// never sent to ordinary TMDB by title).
func (d *Daemon) defaultWatchMetaLookup(ctx context.Context, title string, year int, kind string, tmdbID int64, adult bool) (*watchMeta, error) {
	cfg := d.scrapeConfig()
	if strings.TrimSpace(cfg.TMDB.APIKey) == "" {
		return nil, nil
	}
	if adult && tmdbID == 0 {
		return nil, nil
	}
	tmdb, err := scrape.NewTMDB(scrape.TMDBOptions{
		APIKey:    cfg.TMDB.APIKey,
		APIBase:   cfg.TMDB.APIBase,
		ImageBase: cfg.TMDB.ImageBase,
		Language:  cfg.TMDB.Language,
		Proxy:     scrape.ProxyConfig{Mode: cfg.Proxy.Mode, URL: cfg.Proxy.URL},
	})
	if err != nil {
		return nil, err
	}
	isTV := kind == "series"
	if tmdbID > 0 {
		if isTV {
			detail, derr := tmdb.TV(ctx, tmdbID)
			if derr != nil {
				return nil, derr
			}
			return &watchMeta{TMDBID: tmdbID, Year: yearOfDate(detail.FirstAir), Kind: "series",
				PosterPath: detail.PosterPath, BackdropPath: detail.Backdrop, Overview: detail.Overview}, nil
		}
		detail, derr := tmdb.Movie(ctx, tmdbID)
		if derr != nil {
			return nil, derr
		}
		return &watchMeta{TMDBID: tmdbID, Year: yearOfDate(detail.Release), Kind: "movie",
			PosterPath: detail.PosterPath, BackdropPath: detail.Backdrop, Overview: detail.Overview}, nil
	}
	var hits []scrape.SearchResult
	if isTV {
		hits, err = tmdb.SearchTV(ctx, title, year)
	} else {
		hits, err = tmdb.SearchMovie(ctx, title, year)
	}
	if err != nil {
		return nil, err
	}
	var match *scrape.SearchResult
	for i := range hits {
		h := hits[i]
		if !strings.EqualFold(strings.TrimSpace(h.DisplayTitle()), strings.TrimSpace(title)) {
			continue
		}
		if year > 0 && h.Year() > 0 && h.Year() != year {
			continue
		}
		if match != nil {
			return nil, nil // ambiguous: do not guess
		}
		match = &h
	}
	if match == nil {
		return nil, nil
	}
	if isTV {
		detail, derr := tmdb.TV(ctx, match.ID)
		if derr != nil {
			return nil, derr
		}
		return &watchMeta{TMDBID: match.ID, Year: yearOfDate(detail.FirstAir), Kind: "series",
			PosterPath: detail.PosterPath, BackdropPath: detail.Backdrop, Overview: detail.Overview}, nil
	}
	detail, derr := tmdb.Movie(ctx, match.ID)
	if derr != nil {
		return nil, derr
	}
	return &watchMeta{TMDBID: match.ID, Year: yearOfDate(detail.Release), Kind: "movie",
		PosterPath: detail.PosterPath, BackdropPath: detail.Backdrop, Overview: detail.Overview}, nil
}

func yearOfDate(s string) int {
	if len(s) < 4 {
		return 0
	}
	var y int
	if _, err := fmt.Sscanf(s[:4], "%d", &y); err != nil {
		return 0
	}
	return y
}

// ExternalWatchList implements ui.Backend.
func (d *Daemon) ExternalWatchList(f agent.WatchlogFilter) ([]agent.WatchlogRecord, int, error) {
	st, err := d.watchStore()
	if err != nil {
		return nil, 0, err
	}
	rows, total, err := st.ListExternalWatches(scrape.WatchlogFilter{
		Query: f.Query, Year: f.Year, VenueKind: f.VenueKind, Favorite: f.Favorite,
		From: f.From, To: f.To, Sort: f.Sort, Limit: f.Limit, Offset: f.Offset,
		IncludeAdult: f.IncludeAdult,
	})
	if err != nil {
		return nil, 0, err
	}
	out := make([]agent.WatchlogRecord, 0, len(rows))
	for i := range rows {
		out = append(out, *watchlogRecord(&rows[i]))
	}
	return out, total, nil
}

func scrapePatch(p agent.WatchlogPatch) scrape.WatchlogPatch {
	return scrape.WatchlogPatch{
		Title: p.Title, Year: p.Year, Kind: p.Kind, TMDBID: p.TMDBID,
		WatchedAt: p.WatchedAt, Venue: p.Venue, VenueKind: p.VenueKind,
		Rating: p.Rating, Favorite: p.Favorite, Note: p.Note,
		PosterPath: p.PosterPath, BackdropPath: p.BackdropPath, Overview: p.Overview,
		IsAdult: p.IsAdult, MatchState: p.MatchState,
	}
}

// ExternalWatchUpdate implements ui.Backend. When includeAdult is false an
// existing adult record is treated as not found (the AI cannot see or edit
// it); creating/marking an adult record through a write still returns the
// updated result, matching the create visibility rule.
func (d *Daemon) ExternalWatchUpdate(id int64, patch agent.WatchlogPatch, includeAdult bool) (*agent.WatchlogRecord, error) {
	st, err := d.watchStore()
	if err != nil {
		return nil, err
	}
	cur, err := st.GetExternalWatch(id)
	if err != nil {
		return nil, err
	}
	if cur.IsAdult && !includeAdult {
		return nil, scrape.ErrExternalWatchNotFound
	}
	updated, err := st.UpdateExternalWatch(id, scrapePatch(patch))
	if err != nil {
		return nil, err
	}
	return watchlogRecord(updated), nil
}

// ExternalWatchDelete implements ui.Backend.
func (d *Daemon) ExternalWatchDelete(id int64) error {
	st, err := d.watchStore()
	if err != nil {
		return err
	}
	return st.DeleteExternalWatch(id)
}

// ExternalWatchLocalMatches implements ui.Backend.
func (d *Daemon) ExternalWatchLocalMatches(tmdbID int64) ([]int64, error) {
	st, err := d.watchStore()
	if err != nil {
		return nil, err
	}
	return st.LocalItemsByTMDB(tmdbID)
}
