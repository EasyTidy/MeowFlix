package skip

import (
	"context"
	"time"

	"github.com/EasyTidy/MeowFlix/pkg/scrape"
)

// DefaultExternalTTL is how long an external lookup (including a negative
// result) is trusted before querying again.
const DefaultExternalTTL = 7 * 24 * time.Hour

// MarkerStore is the persistence side used by the providers; *scrape.Store
// implements it.
type MarkerStore interface {
	SkipMarkers(targetKey string) ([]scrape.SkipMarkerRow, error)
	SaveSkipMarker(row scrape.SkipMarkerRow) error
	DeleteSkipMarker(targetKey, source string) error
}

func emptyMarkers() Markers {
	return Markers{Sources: map[Field]string{}}
}

func rowMarkers(r *scrape.SkipMarkerRow) Markers {
	m := Markers{
		IntroStart: r.IntroStart, IntroEnd: r.IntroEnd,
		OutroStart: r.OutroStart, OutroEnd: r.OutroEnd,
		Sources:    map[Field]string{},
		Confidence: r.Confidence,
	}
	if r.IntroStart != nil {
		m.Sources[FieldIntroStart] = r.Source
	}
	if r.IntroEnd != nil {
		m.Sources[FieldIntroEnd] = r.Source
	}
	if r.OutroStart != nil {
		m.Sources[FieldOutroStart] = r.Source
	}
	if r.OutroEnd != nil {
		m.Sources[FieldOutroEnd] = r.Source
	}
	return m
}

func markerRow(targetKey, source string, m Markers, now time.Time) scrape.SkipMarkerRow {
	return scrape.SkipMarkerRow{
		TargetKey: targetKey, Source: source,
		IntroStart: m.IntroStart, IntroEnd: m.IntroEnd,
		OutroStart: m.OutroStart, OutroEnd: m.OutroEnd,
		Confidence: m.Confidence, FetchedAt: now,
	}
}

func findRow(rows []scrape.SkipMarkerRow, source string) *scrape.SkipMarkerRow {
	for i := range rows {
		if rows[i].Source == source {
			return &rows[i]
		}
	}
	return nil
}

// ManualProvider returns the user's manual markers.
type ManualProvider struct{ Store MarkerStore }

func (ManualProvider) Name() string { return "manual" }

func (p ManualProvider) Lookup(_ context.Context, t Target) (Markers, error) {
	if p.Store == nil || t.Key == "" {
		return emptyMarkers(), nil
	}
	rows, err := p.Store.SkipMarkers(t.Key)
	if err != nil {
		return emptyMarkers(), err
	}
	if r := findRow(rows, "manual"); r != nil {
		return rowMarkers(r), nil
	}
	return emptyMarkers(), nil
}

// ChapterProvider probes ffprobe chapters on the local file and caches the
// result (including "no matching chapter") in the chapters row.
type ChapterProvider struct {
	Store MarkerStore
	Probe func(ctx context.Context, path string) ([]Chapter, error)
}

func (ChapterProvider) Name() string { return "chapters" }

func (p ChapterProvider) Lookup(ctx context.Context, t Target) (Markers, error) {
	if p.Store == nil || t.Key == "" || len(t.LocalPaths) == 0 {
		return emptyMarkers(), nil
	}
	rows, err := p.Store.SkipMarkers(t.Key)
	if err != nil {
		return emptyMarkers(), err
	}
	if r := findRow(rows, "chapters"); r != nil {
		return rowMarkers(r), nil
	}
	if p.Probe == nil {
		return emptyMarkers(), nil
	}
	chapters, err := p.Probe(ctx, t.LocalPaths[0])
	if err != nil {
		return emptyMarkers(), err
	}
	m := MatchChapters(chapters)
	if err := p.Store.SaveSkipMarker(markerRow(t.Key, "chapters", m, time.Now())); err != nil {
		return m, err
	}
	return m, nil
}

// ExternalProvider queries an external intro database and caches results
// (including negative results) for TTL. Errors are not cached.
type ExternalProvider struct {
	Store  MarkerStore
	Client ExternalClient
	TTL    time.Duration
	Now    func() time.Time
}

func (ExternalProvider) Name() string { return "external" }

func (p ExternalProvider) Lookup(ctx context.Context, t Target) (Markers, error) {
	if p.Store == nil || p.Client == nil || t.Key == "" {
		return emptyMarkers(), nil
	}
	now := time.Now()
	if p.Now != nil {
		now = p.Now()
	}
	ttl := p.TTL
	if ttl <= 0 {
		ttl = DefaultExternalTTL
	}
	rows, err := p.Store.SkipMarkers(t.Key)
	if err != nil {
		return emptyMarkers(), err
	}
	if r := findRow(rows, "external"); r != nil && !r.FetchedAt.IsZero() && now.Sub(r.FetchedAt) < ttl {
		return rowMarkers(r), nil
	}
	m, err := p.Client.Lookup(ctx, t)
	if err != nil {
		return emptyMarkers(), err
	}
	if m.Sources == nil {
		m.Sources = map[Field]string{}
	}
	for _, f := range []Field{FieldIntroStart, FieldIntroEnd, FieldOutroStart, FieldOutroEnd} {
		if !hasField(m, f) {
			delete(m.Sources, f)
		}
	}
	if err := p.Store.SaveSkipMarker(markerRow(t.Key, "external", m, now)); err != nil {
		return m, err
	}
	return m, nil
}

func hasField(m Markers, f Field) bool {
	switch f {
	case FieldIntroStart:
		return m.IntroStart != nil
	case FieldIntroEnd:
		return m.IntroEnd != nil
	case FieldOutroStart:
		return m.OutroStart != nil
	case FieldOutroEnd:
		return m.OutroEnd != nil
	}
	return false
}

// Resolver walks its providers in priority order, ignores individual provider
// failures, and merges the results field by field.
type Resolver struct {
	Providers []Provider
	Now       func() time.Time
}

// Resolve returns the merged markers for t. Provider errors are silent
// fallbacks; the returned error is always nil today, kept for interface
// symmetry.
func (r *Resolver) Resolve(ctx context.Context, t Target) (Markers, error) {
	if t.Key == "" {
		t.Key = TargetKey(t)
	}
	var results []ProviderResult
	for _, p := range r.Providers {
		if p == nil {
			continue
		}
		m, err := p.Lookup(ctx, t)
		if err != nil {
			continue
		}
		results = append(results, ProviderResult{Name: p.Name(), Markers: m})
	}
	return MergeProviderResults(results, t.Runtime), nil
}

var _ Provider = ManualProvider{}
var _ Provider = ChapterProvider{}
var _ Provider = ExternalProvider{}
var _ = markerRow
