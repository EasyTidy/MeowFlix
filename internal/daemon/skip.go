package daemon

import (
	"context"
	"time"

	"github.com/EasyTidy/MeowFlix/internal/app"
	"github.com/EasyTidy/MeowFlix/internal/config"
	"github.com/EasyTidy/MeowFlix/internal/ffprobe"
	"github.com/EasyTidy/MeowFlix/internal/i18n"
	"github.com/EasyTidy/MeowFlix/internal/ui"
	"github.com/EasyTidy/MeowFlix/pkg/scrape"
	"github.com/EasyTidy/MeowFlix/pkg/skip"
)

// buildSkipResolver assembles the manual > chapters > external provider chain
// for one open library store. The external provider is omitted when the
// config disables online lookups.
func (d *Daemon) buildSkipResolver(st *scrape.Store) *skip.Resolver {
	var cfg *config.Config
	if c := d.config(); c != nil {
		cfg = c
	}
	providers := []skip.Provider{
		skip.ManualProvider{Store: st},
		skip.ChapterProvider{
			Store: st,
			Probe: func(ctx context.Context, path string) ([]skip.Chapter, error) {
				chs, err := ffprobe.ProbeChapters(ctx, path)
				if err != nil {
					return nil, err
				}
				out := make([]skip.Chapter, len(chs))
				for i, c := range chs {
					out[i] = skip.Chapter{Start: c.Start, End: c.End, Title: c.Title}
				}
				return out, nil
			},
		},
	}
	if cfg == nil || cfg.Playback.Skip.ExternalLookupOn() {
		baseURL := ""
		if cfg != nil {
			baseURL = cfg.Playback.Skip.ExternalURL
		}
		client := &skip.IntroDBClient{BaseURL: baseURL, ResolveIMDB: d.resolveIMDB}
		providers = append(providers, skip.ExternalProvider{Store: st, Client: client})
	}
	return &skip.Resolver{Providers: providers}
}

// resolveIMDB maps a TMDB id to an IMDb id through TMDB external_ids. Missing
// TMDB API key or lookup errors return "" so the external provider is skipped.
func (d *Daemon) resolveIMDB(ctx context.Context, t skip.Target) (string, error) {
	if t.ImdbID != "" {
		return t.ImdbID, nil
	}
	if t.TMDBID <= 0 {
		return "", nil
	}
	m, err := d.newMatcher()
	if err != nil || m == nil {
		return "", nil
	}
	tm, ok := m.(*scrape.TMDB)
	if !ok {
		return "", nil
	}
	kind := "movie"
	if t.IsEpisode() {
		kind = "tv"
	}
	id, err := tm.ExternalIMDB(ctx, kind, t.TMDBID)
	if err != nil {
		return "", nil // silent fallback: external markers are optional
	}
	return id, nil
}

// localSkipTarget builds the marker target for a local library item. Series
// rows have no per-episode markers, so they fall back to their own key.
// Episodes carry no own TMDB id: the show's id from the parent series row is
// what lets the external intro database (IntroDB, addressed by IMDb/TMDB id)
// find markers for local episodes.
func localSkipTarget(st *scrape.Store, it *scrape.Item) skip.Target {
	t := skip.Target{}
	if it == nil {
		return t
	}
	if it.Kind != scrape.KindSeries {
		t.TMDBID = it.TMDBID
		t.Season, t.Episode = it.Season, it.Episode
		if it.Kind == scrape.KindMovie {
			t.Season, t.Episode = 0, 0
		}
		if it.Kind == scrape.KindEpisode && t.TMDBID == 0 && st != nil && it.SeriesKey != "" {
			if ser, err := st.ItemByKey(scrape.KindSeries, it.SeriesKey); err == nil && ser != nil {
				t.TMDBID = ser.TMDBID
			}
		}
	}
	if paths := scrape.SortedPaths(it.Paths); len(paths) > 0 {
		t.LocalPaths = paths
	}
	if it.Runtime > 0 {
		t.Runtime = float64(it.Runtime) * 60
	}
	t.Key = skip.TargetKey(t)
	if t.Key == "" || it.Kind == scrape.KindSeries {
		t.Key = skip.ItemKey(it.LibraryID, it.Key)
	}
	return t
}

// resolveSkipTarget maps an API request (item_id or explicit target key) to a
// skip target.
func (d *Daemon) resolveSkipTarget(st *scrape.Store, itemID int64, target string) (skip.Target, error) {
	if itemID > 0 {
		it, err := st.GetItem(itemID)
		if err != nil {
			return skip.Target{}, err
		}
		return localSkipTarget(st, it), nil
	}
	return skip.Target{Key: target}, nil
}

var skipFieldNames = map[skip.Field]string{
	skip.FieldIntroStart: "intro_start",
	skip.FieldIntroEnd:   "intro_end",
	skip.FieldOutroStart: "outro_start",
	skip.FieldOutroEnd:   "outro_end",
}

// SkipMarkers implements ui.Backend: merged markers plus per-field sources.
func (d *Daemon) SkipMarkers(ctx context.Context, itemID int64, target string) (ui.SkipMarkers, error) {
	st := d.local.Load()
	if st == nil {
		return ui.SkipMarkers{}, i18n.Errorf(i18n.KeyLibraryLocalDisabled)
	}
	t, err := d.resolveSkipTarget(st, itemID, target)
	if err != nil {
		return ui.SkipMarkers{}, err
	}
	m, err := d.buildSkipResolver(st).Resolve(ctx, t)
	if err != nil {
		return ui.SkipMarkers{}, err
	}
	out := ui.SkipMarkers{
		IntroStart: m.IntroStart, IntroEnd: m.IntroEnd,
		OutroStart: m.OutroStart, OutroEnd: m.OutroEnd,
		Sources: map[string]string{}, Available: m.HasAny(),
	}
	for f, src := range m.Sources {
		if name, ok := skipFieldNames[f]; ok {
			out.Sources[name] = src
		}
	}
	return out, nil
}

// applyManualSkipUpdate merges a PUT body into the existing manual row: an
// omitted field keeps its value, an explicit null clears it.
func applyManualSkipUpdate(existing *scrape.SkipMarkerRow, in ui.SkipMarkerInput) *scrape.SkipMarkerRow {
	row := &scrape.SkipMarkerRow{Source: "manual"}
	if existing != nil {
		row.TargetKey = existing.TargetKey
		row.IntroStart, row.IntroEnd = existing.IntroStart, existing.IntroEnd
		row.OutroStart, row.OutroEnd = existing.OutroStart, existing.OutroEnd
	}
	apply := func(n ui.NullableFloat, dst **float64) {
		if !n.Set {
			return
		}
		if n.Value == nil {
			*dst = nil
			return
		}
		v := *n.Value
		*dst = &v
	}
	apply(in.IntroStart, &row.IntroStart)
	apply(in.IntroEnd, &row.IntroEnd)
	apply(in.OutroStart, &row.OutroStart)
	apply(in.OutroEnd, &row.OutroEnd)
	return row
}

// SaveSkipMarkers implements ui.Backend: writes/clears the manual row.
func (d *Daemon) SaveSkipMarkers(_ context.Context, itemID int64, target string, in ui.SkipMarkerInput) error {
	st := d.local.Load()
	if st == nil {
		return i18n.Errorf(i18n.KeyLibraryLocalDisabled)
	}
	t, err := d.resolveSkipTarget(st, itemID, target)
	if err != nil {
		return err
	}
	rows, err := st.SkipMarkers(t.Key)
	if err != nil {
		return err
	}
	var existing *scrape.SkipMarkerRow
	for i := range rows {
		if rows[i].Source == "manual" {
			existing = &rows[i]
			break
		}
	}
	row := applyManualSkipUpdate(existing, in)
	if row.IntroStart == nil && row.IntroEnd == nil && row.OutroStart == nil && row.OutroEnd == nil {
		return st.DeleteSkipMarker(t.Key, "manual")
	}
	row.TargetKey = t.Key
	row.Source = "manual"
	row.Confidence = 1
	row.FetchedAt = time.Now()
	return st.SaveSkipMarker(*row)
}

// LocalSkip implements ui.Backend: a manual skip on the active playback
// (local library session or cast session).
func (d *Daemon) LocalSkip(kind string) error {
	a := d.curApp.Load()
	if a == nil {
		return app.ErrNotConnected
	}
	k := skip.Kind(kind)
	err := a.SkipActive(k)
	d.publishNowPlaying()
	return err
}

// daemonSkipResolver adapts the per-request provider chain to
// playback.SkipResolver for cast sessions.
type daemonSkipResolver struct{ d *Daemon }

func (r daemonSkipResolver) Resolve(ctx context.Context, t skip.Target) (skip.Markers, error) {
	st := r.d.local.Load()
	if st == nil {
		return skip.Markers{}, nil
	}
	return r.d.buildSkipResolver(st).Resolve(ctx, t)
}
