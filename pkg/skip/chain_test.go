package skip

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/EasyTidy/MeowFlix/pkg/scrape"
)

type memStore struct {
	rows map[string]map[string]scrape.SkipMarkerRow
}

func newMemStore() *memStore {
	return &memStore{rows: map[string]map[string]scrape.SkipMarkerRow{}}
}

func (m *memStore) SkipMarkers(targetKey string) ([]scrape.SkipMarkerRow, error) {
	var out []scrape.SkipMarkerRow
	for _, r := range m.rows[targetKey] {
		out = append(out, r)
	}
	return out, nil
}

func (m *memStore) SaveSkipMarker(r scrape.SkipMarkerRow) error {
	if m.rows[r.TargetKey] == nil {
		m.rows[r.TargetKey] = map[string]scrape.SkipMarkerRow{}
	}
	m.rows[r.TargetKey][r.Source] = r
	return nil
}

func (m *memStore) DeleteSkipMarker(targetKey, source string) error {
	if m.rows[targetKey] != nil {
		delete(m.rows[targetKey], source)
	}
	return nil
}

type staticProvider struct {
	name string
	m    Markers
	err  error
}

func (p staticProvider) Name() string { return p.name }
func (p staticProvider) Lookup(context.Context, Target) (Markers, error) {
	return p.m, p.err
}

type fakeExternal struct {
	m     Markers
	err   error
	calls int
}

func (f *fakeExternal) Lookup(context.Context, Target) (Markers, error) {
	f.calls++
	return f.m, f.err
}

func TestChainManualOverridesChaptersOverridesExternal(t *testing.T) {
	st := newMemStore()
	target := Target{Key: "tmdb:1:s1e1", LocalPaths: []string{"/a.mkv"}}
	now := time.Now()
	_ = st.SaveSkipMarker(scrape.SkipMarkerRow{TargetKey: target.Key, Source: "manual", IntroStart: fp(50), FetchedAt: now})
	_ = st.SaveSkipMarker(scrape.SkipMarkerRow{TargetKey: target.Key, Source: "chapters",
		IntroStart: fp(10), IntroEnd: fp(80), OutroStart: fp(1000), FetchedAt: now})
	_ = st.SaveSkipMarker(scrape.SkipMarkerRow{TargetKey: target.Key, Source: "external",
		IntroStart: fp(11), IntroEnd: fp(81), OutroStart: fp(1010), OutroEnd: fp(1100), FetchedAt: now})

	r := &Resolver{Providers: []Provider{
		ManualProvider{Store: st},
		ChapterProvider{Store: st},
		ExternalProvider{Store: st, Client: &fakeExternal{}, Now: time.Now},
	}}
	m, err := r.Resolve(context.Background(), target)
	if err != nil {
		t.Fatal(err)
	}
	if *m.IntroStart != 50 || *m.IntroEnd != 80 || *m.OutroStart != 1000 || *m.OutroEnd != 1100 {
		t.Fatalf("merged = %+v", m)
	}
	if m.SourceName(FieldIntroStart) != "manual" || m.SourceName(FieldIntroEnd) != "chapters" ||
		m.SourceName(FieldOutroStart) != "chapters" || m.SourceName(FieldOutroEnd) != "external" {
		t.Fatalf("sources = %+v", m.Sources)
	}
}

func TestChainChapterCached(t *testing.T) {
	st := newMemStore()
	target := Target{Key: "tmdb:2", LocalPaths: []string{"/a.mkv", "/b.mkv"}}
	calls := 0
	cp := ChapterProvider{Store: st, Probe: func(_ context.Context, path string) ([]Chapter, error) {
		calls++
		if path != "/a.mkv" {
			t.Errorf("probed %q, want first path", path)
		}
		return []Chapter{{Start: 5, End: 60, Title: "Intro"}}, nil
	}}
	r := &Resolver{Providers: []Provider{cp}}
	m, err := r.Resolve(context.Background(), target)
	if err != nil || m.IntroStart == nil || *m.IntroStart != 5 {
		t.Fatalf("first resolve: %+v %v", m, err)
	}
	if _, err := r.Resolve(context.Background(), target); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("probe called %d times, want 1 (cached)", calls)
	}
}

func TestChainChapterProbeFailureIsIgnored(t *testing.T) {
	st := newMemStore()
	target := Target{Key: "tmdb:3", LocalPaths: []string{"/a.mkv"}}
	cp := ChapterProvider{Store: st, Probe: func(context.Context, string) ([]Chapter, error) {
		return nil, errors.New("ffprobe missing")
	}}
	r := &Resolver{Providers: []Provider{
		ManualProvider{Store: st},
		cp,
		staticProvider{name: "external", m: Markers{IntroStart: fp(1), IntroEnd: fp(9)}},
	}}
	m, err := r.Resolve(context.Background(), target)
	if err != nil {
		t.Fatalf("probe failure must not fail resolve: %v", err)
	}
	if m.IntroStart == nil || *m.IntroStart != 1 {
		t.Fatalf("external fallback missing: %+v", m)
	}
	if rows, _ := st.SkipMarkers(target.Key); len(rows) != 0 {
		t.Fatalf("failed probe must not cache: %+v", rows)
	}
}

func TestChainExternalNegativeCacheTTL(t *testing.T) {
	st := newMemStore()
	now := time.Unix(1700000000, 0)
	clock := now
	ext := &fakeExternal{m: Markers{Sources: map[Field]string{}}}
	ep := ExternalProvider{Store: st, Client: ext, TTL: 7 * 24 * time.Hour, Now: func() time.Time { return clock }}
	r := &Resolver{Providers: []Provider{ep}}
	target := Target{Key: "tmdb:4", TMDBID: 4}

	if _, err := r.Resolve(context.Background(), target); err != nil {
		t.Fatal(err)
	}
	if ext.calls != 1 {
		t.Fatalf("calls = %d, want 1", ext.calls)
	}
	// Within TTL: cached negative result, no request.
	clock = now.Add(6 * 24 * time.Hour)
	if _, err := r.Resolve(context.Background(), target); err != nil {
		t.Fatal(err)
	}
	if ext.calls != 1 {
		t.Fatalf("calls within TTL = %d, want 1", ext.calls)
	}
	// After TTL: re-query.
	clock = now.Add(8 * 24 * time.Hour)
	if _, err := r.Resolve(context.Background(), target); err != nil {
		t.Fatal(err)
	}
	if ext.calls != 2 {
		t.Fatalf("calls after TTL = %d, want 2", ext.calls)
	}
}

func TestChainExternalFailureNotCached(t *testing.T) {
	st := newMemStore()
	ext := &fakeExternal{err: errors.New("timeout")}
	ep := ExternalProvider{Store: st, Client: ext, Now: time.Now}
	r := &Resolver{Providers: []Provider{ep}}
	target := Target{Key: "tmdb:5"}
	if _, err := r.Resolve(context.Background(), target); err != nil {
		t.Fatal(err)
	}
	if rows, _ := st.SkipMarkers(target.Key); len(rows) != 0 {
		t.Fatalf("failure was cached: %+v", rows)
	}
	ext.err = nil
	ext.m = Markers{IntroStart: fp(3), IntroEnd: fp(13)}
	m, _ := r.Resolve(context.Background(), target)
	if m.IntroStart == nil || ext.calls != 2 {
		t.Fatalf("retry after failure: m=%+v calls=%d", m, ext.calls)
	}
}

func TestChainClearedManualFallsBack(t *testing.T) {
	st := newMemStore()
	target := Target{Key: "tmdb:6", LocalPaths: []string{"/a.mkv"}}
	_ = st.SaveSkipMarker(scrape.SkipMarkerRow{TargetKey: target.Key, Source: "manual", IntroStart: fp(99), IntroEnd: fp(199)})
	_ = st.SaveSkipMarker(scrape.SkipMarkerRow{TargetKey: target.Key, Source: "chapters", IntroStart: fp(10), IntroEnd: fp(60)})
	r := &Resolver{Providers: []Provider{ManualProvider{Store: st}, ChapterProvider{Store: st}}}
	m, _ := r.Resolve(context.Background(), target)
	if *m.IntroStart != 99 {
		t.Fatalf("manual not used: %+v", m)
	}
	// Clearing the manual interval (row with all fields nil) falls back.
	_ = st.SaveSkipMarker(scrape.SkipMarkerRow{TargetKey: target.Key, Source: "manual"})
	m, _ = r.Resolve(context.Background(), target)
	if m.IntroStart == nil || *m.IntroStart != 10 || m.SourceName(FieldIntroStart) != "chapters" {
		t.Fatalf("fallback after clear: %+v", m)
	}
}
