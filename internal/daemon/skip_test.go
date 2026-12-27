package daemon

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/EasyTidy/MeowFlix/internal/config"
	"github.com/EasyTidy/MeowFlix/internal/ui"
	"github.com/EasyTidy/MeowFlix/pkg/scrape"
	"github.com/EasyTidy/MeowFlix/pkg/skip"
)

func val(v float64) *float64 { return &v }

func TestLocalSkipTargetMovie(t *testing.T) {
	it := &scrape.Item{LibraryID: 1, Key: "m:1", Kind: scrape.KindMovie, TMDBID: 27205,
		Paths: []string{"/b.mkv", "/a.mkv"}, Runtime: 120}
	tgt := localSkipTarget(nil, it)
	if tgt.Key != "tmdb:27205" || tgt.TMDBID != 27205 || tgt.Season != 0 || tgt.Episode != 0 {
		t.Fatalf("movie target = %+v", tgt)
	}
	if tgt.Runtime != 7200 {
		t.Fatalf("runtime = %v, want 7200", tgt.Runtime)
	}
	if len(tgt.LocalPaths) == 0 {
		t.Fatal("local paths missing")
	}
}

func TestLocalSkipTargetEpisode(t *testing.T) {
	it := &scrape.Item{LibraryID: 1, Key: "e:1", Kind: scrape.KindEpisode, TMDBID: 1396,
		Season: 1, Episode: 2, Paths: []string{"/e2.mkv"}}
	tgt := localSkipTarget(nil, it)
	if tgt.Key != "tmdb:1396:s1e2" || tgt.Season != 1 || tgt.Episode != 2 || !tgt.IsEpisode() {
		t.Fatalf("episode target = %+v", tgt)
	}
}

func TestLocalSkipTargetNoTMDBFallsBackItemKey(t *testing.T) {
	it := &scrape.Item{LibraryID: 3, Key: "m:abc", Kind: scrape.KindMovie, Paths: []string{"/a.mkv"}}
	tgt := localSkipTarget(nil, it)
	if tgt.Key != "item:3:m:abc" {
		t.Fatalf("fallback key = %q", tgt.Key)
	}
	series := &scrape.Item{LibraryID: 4, Key: "s:1", Kind: scrape.KindSeries, TMDBID: 1396, Paths: []string{"/tv"}}
	if got := localSkipTarget(nil, series).Key; got != "item:4:s:1" {
		t.Fatalf("series key = %q", got)
	}
}

func TestApplyManualSkipUpdate(t *testing.T) {
	existing := &scrape.SkipMarkerRow{TargetKey: "tmdb:1", Source: "manual", IntroStart: val(10), IntroEnd: val(60)}
	in := ui.SkipMarkerInput{
		IntroEnd:   ui.NullableFloat{Set: true, Value: nil},
		OutroStart: ui.NullableFloat{Set: true, Value: val(500)},
	}
	row := applyManualSkipUpdate(existing, in)
	if row.IntroStart == nil || *row.IntroStart != 10 {
		t.Fatalf("omitted intro_start changed: %+v", row)
	}
	if row.IntroEnd != nil {
		t.Fatalf("explicit null did not clear intro_end: %+v", row)
	}
	if row.OutroStart == nil || *row.OutroStart != 500 {
		t.Fatalf("outro_start not set: %+v", row)
	}
	if row.TargetKey != "tmdb:1" || row.Source != "manual" {
		t.Fatalf("row identity = %+v", row)
	}
}

func newSkipTestDaemon(t *testing.T) (*Daemon, *scrape.Store) {
	t.Helper()
	st, err := scrape.Open(filepath.Join(t.TempDir(), "skip.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	cfg := config.Default()
	off := false
	cfg.Playback.Skip.ExternalLookup = &off
	d := &Daemon{}
	d.cfgAtomic.Store(cfg)
	d.local.Store(st)
	return d, st
}

func TestDaemonSkipMarkersManualRoundTrip(t *testing.T) {
	d, _ := newSkipTestDaemon(t)
	ctx := context.Background()
	in := ui.SkipMarkerInput{
		IntroStart: ui.NullableFloat{Set: true, Value: val(42)},
		IntroEnd:   ui.NullableFloat{Set: true, Value: val(132)},
	}
	if err := d.SaveSkipMarkers(ctx, 0, "tmdb:99", in); err != nil {
		t.Fatal(err)
	}
	got, err := d.SkipMarkers(ctx, 0, "tmdb:99")
	if err != nil {
		t.Fatal(err)
	}
	if !got.Available || got.IntroStart == nil || *got.IntroStart != 42 || got.IntroEnd == nil || *got.IntroEnd != 132 {
		t.Fatalf("markers = %+v", got)
	}
	if got.Sources["intro_start"] != "manual" || got.Sources["intro_end"] != "manual" {
		t.Fatalf("sources = %+v", got.Sources)
	}
	// Clearing both fields removes the manual row.
	clear := ui.SkipMarkerInput{
		IntroStart: ui.NullableFloat{Set: true, Value: nil},
		IntroEnd:   ui.NullableFloat{Set: true, Value: nil},
	}
	if err := d.SaveSkipMarkers(ctx, 0, "tmdb:99", clear); err != nil {
		t.Fatal(err)
	}
	got, err = d.SkipMarkers(ctx, 0, "tmdb:99")
	if err != nil {
		t.Fatal(err)
	}
	if got.Available {
		t.Fatalf("markers after clear = %+v", got)
	}
}

func TestBuildSkipResolverExternalDisabled(t *testing.T) {
	d, st := newSkipTestDaemon(t)
	res := d.buildSkipResolver(st)
	if len(res.Providers) != 2 {
		t.Fatalf("providers = %d, want 2 (manual+chapters)", len(res.Providers))
	}
	if res.Providers[0].Name() != "manual" || res.Providers[1].Name() != "chapters" {
		t.Fatalf("provider order = %s, %s", res.Providers[0].Name(), res.Providers[1].Name())
	}
	on := true
	cfg := d.config()
	cfg.Playback.Skip.ExternalLookup = &on
	d.cfgAtomic.Store(cfg)
	res = d.buildSkipResolver(st)
	if len(res.Providers) != 3 || res.Providers[2].Name() != "external" {
		t.Fatalf("external provider not added: %d", len(res.Providers))
	}
	_ = skip.Target{}
}

// Episodes have no TMDB id of their own; the show's id from the series row
// is used so the external intro database can be queried.
func TestLocalSkipTargetEpisodeResolvesSeriesTMDB(t *testing.T) {
	st, err := scrape.Open(filepath.Join(t.TempDir(), "skip.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	lib, err := st.AddLibrary("/tv", "tv")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.ReplaceItems(lib.ID, []*scrape.Item{
		{Key: "s:show", Kind: scrape.KindSeries, Title: "Show", SeriesKey: "s:show", TMDBID: 284200, Paths: []string{"/tv/show"}},
		{Key: "e:s:show:1:1", Kind: scrape.KindEpisode, Title: "E1", SeriesKey: "s:show", Season: 1, Episode: 1, Paths: []string{"/tv/show/s1e1.mkv"}},
	}); err != nil {
		t.Fatal(err)
	}
	ep, err := st.ItemByKey(scrape.KindEpisode, "e:s:show:1:1")
	if err != nil || ep == nil {
		t.Fatalf("episode: %v %v", ep, err)
	}
	tgt := localSkipTarget(st, ep)
	if tgt.TMDBID != 284200 || tgt.Key != "tmdb:284200:s1e1" || tgt.Season != 1 || tgt.Episode != 1 {
		t.Fatalf("episode skip target = %+v", tgt)
	}
}
