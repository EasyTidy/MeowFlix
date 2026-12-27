package scrape

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Two same-named shows in separate folders with different TMDB hints must not
// share a series key or swap episodes.
func TestScanSeparatesSameTitleByTMDBHint(t *testing.T) {
	root := t.TempDir()
	touch(t, filepath.Join(root, "凡人修仙传.2025.4K", "凡人修仙传.S01E01.2025.mp4"))
	touch(t, filepath.Join(root, "凡人修仙传(2020) {tmdb-288233}", "Season 1 风起天南 重置版", "S01E001.风起天南01.mkv"))

	res, err := Scan(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Series) != 2 {
		t.Fatalf("series = %d: %+v", len(res.Series), res.Series)
	}
	if len(res.Episodes) != 2 {
		t.Fatalf("episodes = %d: %+v", len(res.Episodes), res.Episodes)
	}
	keys := map[string]bool{}
	for _, s := range res.Series {
		keys[s.Key] = true
		if s.Key != s.SeriesKey {
			t.Errorf("series key %q != series_key %q", s.Key, s.SeriesKey)
		}
	}
	for _, want := range []string{"s:凡人修仙传#288233", "s:凡人修仙传#y2025"} {
		if !keys[want] {
			t.Errorf("missing series key %q (got %v)", want, keys)
		}
	}
	for _, ep := range res.Episodes {
		if len(ep.Paths) != 1 {
			t.Errorf("episode %s merged paths from both shows: %v", ep.Key, ep.Paths)
		}
	}
}

// The old MergeDuplicates query matched the surviving series row itself:
// series keys became e:s:<show>:0:0 and episodes were re-keyed onto that
// corrupt key. Repair restores the canonical key and re-attaches episodes.
func TestMergeSeriesRepairsCorruptKeys(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	libA, _ := st.AddLibrary("/media/a", "tv")
	libB, _ := st.AddLibrary("/media/b", "tv")
	if err := st.ReplaceItems(libA.ID, []*Item{
		{Key: "e:s:show:0:0", Kind: KindSeries, Title: "Show", SeriesKey: "s:show",
			Paths: []string{"/media/a/show"}, State: MatchNFO, TMDBID: 42},
		{Key: "e:s:show:2:1", Kind: KindEpisode, Title: "S2E1", SeriesKey: "s:show",
			Season: 2, Episode: 1, Paths: []string{"/media/a/s2e1.mkv"}},
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.ReplaceItems(libB.ID, []*Item{
		{Key: "e:e:s:show:0:0:1:1", Kind: KindEpisode, Title: "S1E1",
			SeriesKey: "e:s:show:0:0", Season: 1, Episode: 1, Paths: []string{"/media/b/s1e1.mkv"}},
	}); err != nil {
		t.Fatal(err)
	}
	// The corrupt merge also pinned the series folder as an override.
	series, _ := st.ItemByKey(KindSeries, "e:s:show:0:0")
	epB, _ := st.ItemByKey(KindEpisode, "e:e:s:show:0:0:1:1")
	if series == nil || epB == nil {
		t.Fatalf("fixtures missing: series=%v ep=%v", series, epB)
	}
	if _, err := st.DB().Exec(`INSERT INTO path_overrides(path,item_id,library_id) VALUES (?,?,?)`,
		"/media/b/show", series.ID, libB.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB().Exec(`INSERT INTO path_overrides(path,item_id,library_id) VALUES (?,?,?)`,
		"/media/b/s1e1.mkv", epB.ID, libB.ID); err != nil {
		t.Fatal(err)
	}

	if _, err := st.MergeDuplicates(); err != nil {
		t.Fatal(err)
	}
	list, _, err := st.ListItems(Query{Kind: KindSeries})
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 {
		t.Fatalf("series = %+v", list)
	}
	if list[0].Key != "s:show" || list[0].SeriesKey != "s:show" {
		t.Fatalf("series key = %q / %q, want s:show", list[0].Key, list[0].SeriesKey)
	}
	eps, _, err := st.ListItems(Query{Kind: KindEpisode, SeriesKey: "s:show", Sort: SortSeasonEp, Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	if len(eps) != 2 {
		t.Fatalf("episodes = %d: %+v", len(eps), eps)
	}
	for _, ep := range eps {
		want := "e:s:show:" + itoa(ep.Season) + ":" + itoa(ep.Episode)
		if ep.Key != want || ep.SeriesKey != "s:show" {
			t.Errorf("episode key=%q series_key=%q, want %q / s:show", ep.Key, ep.SeriesKey, want)
		}
	}
	overrides, err := st.OverriddenPaths(libB.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := overrides["/media/b/show"]; ok {
		t.Errorf("series folder override was not removed: %v", overrides)
	}
	if _, ok := overrides["/media/b/s1e1.mkv"]; !ok {
		t.Errorf("episode path override missing: %v", overrides)
	}
}

// NFO-matched series with the same TMDB id merge too (one folder had a
// {tmdb-...} hint, the other did not).
func TestDedupeByTMDBMergesNFOSeries(t *testing.T) {
	res := &ScanResult{
		Series: []*Item{
			{Key: "s:show#42", Kind: KindSeries, Title: "Show", SeriesKey: "s:show#42",
				Paths: []string{"/a/show"}, State: MatchNFO, TMDBID: 42},
			{Key: "s:show", Kind: KindSeries, Title: "Show", SeriesKey: "s:show",
				Paths: []string{"/b/show"}, State: MatchNFO, TMDBID: 42},
		},
		Episodes: []*Item{
			{Key: "e:s:show#42:1:1", Kind: KindEpisode, Title: "E1", SeriesKey: "s:show#42",
				Season: 1, Episode: 1, Paths: []string{"/a/s1e1.mkv"}},
			{Key: "e:s:show:1:1", Kind: KindEpisode, Title: "E1", SeriesKey: "s:show",
				Season: 1, Episode: 1, Paths: []string{"/b/s1e1.mkv"}},
		},
	}
	dedupeByTMDB(res)
	if len(res.Series) != 1 {
		t.Fatalf("series = %+v", res.Series)
	}
	if len(res.Series[0].Paths) != 2 {
		t.Fatalf("series paths = %v", res.Series[0].Paths)
	}
	if len(res.Episodes) != 1 || len(res.Episodes[0].Paths) != 2 {
		t.Fatalf("episodes = %+v", res.Episodes)
	}
	if res.Episodes[0].SeriesKey != res.Series[0].Key {
		t.Fatalf("episode series_key = %q, series key = %q", res.Episodes[0].SeriesKey, res.Series[0].Key)
	}
}

// A season/download folder inside a show folder reuses the parent tvshow.nfo.
func TestReuseNFOSeriesFromParentFolder(t *testing.T) {
	root := t.TempDir()
	showDir := filepath.Join(root, "流人")
	seasonDir := filepath.Join(showDir, "Slow.Horses.S05.MULTi.FRENCH.HDR.DV.2160p.WEB.H265")
	if err := os.MkdirAll(seasonDir, 0o755); err != nil {
		t.Fatal(err)
	}
	nfo := `<?xml version="1.0" encoding="utf-8"?><tvshow><title>流人</title><tmdbid>95480</tmdbid></tvshow>`
	if err := os.WriteFile(filepath.Join(showDir, "tvshow.nfo"), []byte(nfo), 0o644); err != nil {
		t.Fatal(err)
	}
	it := &Item{Key: "s:slowhorsesmultifrench", Kind: KindSeries, Title: "Slow Horses MULTi FRENCH",
		SeriesKey: "s:slowhorsesmultifrench", Paths: []string{seasonDir}, State: MatchUnmatched}
	if !applyNFO(it) {
		t.Fatal("parent tvshow.nfo was not reused")
	}
	if it.Title != "流人" || it.TMDBID != 95480 || it.State != MatchNFO {
		t.Fatalf("item = %+v", it)
	}
}

func writeShowNFO(t *testing.T, dir string, tmdbID int) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	nfo := `<?xml version="1.0" encoding="utf-8"?><tvshow><title>Show</title><tmdbid>` +
		itoa(tmdbID) + `</tmdbid></tvshow>`
	if err := os.WriteFile(filepath.Join(dir, "tvshow.nfo"), []byte(nfo), 0o644); err != nil {
		t.Fatal(err)
	}
}

// Without any {tmdb-...} folder hint, a tvshow.nfo ids still tell two shows
// with the same title apart.
func TestScanSeparatesSameTitleByNfoIds(t *testing.T) {
	root := t.TempDir()
	drama := filepath.Join(root, "凡人修仙传.2025.4K")
	anime := filepath.Join(root, "凡人修仙传(2020)")
	writeShowNFO(t, drama, 243224)
	writeShowNFO(t, anime, 288233)
	touch(t, filepath.Join(drama, "凡人修仙传.S01E01.2025.mp4"))
	touch(t, filepath.Join(anime, "Season 1", "凡人修仙传.S01E01.2020.mkv"))

	res, err := Scan(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Series) != 2 || len(res.Episodes) != 2 {
		for _, s := range res.Series {
			t.Logf("S %s %q %v", s.Key, s.Title, s.Paths)
		}
		for _, e := range res.Episodes {
			t.Logf("E %s sk=%s %q", e.Key, e.SeriesKey, e.Title)
		}
		t.Fatalf("series=%d episodes=%d", len(res.Series), len(res.Episodes))
	}
	keys := map[string]bool{}
	for _, s := range res.Series {
		keys[s.Key] = true
	}
	for _, want := range []string{"s:凡人修仙传#243224", "s:凡人修仙传#288233"} {
		if !keys[want] {
			t.Errorf("missing key %q (got %v)", want, keys)
		}
	}
	for _, ep := range res.Episodes {
		if len(ep.Paths) != 1 {
			t.Errorf("episode paths merged: %+v", ep)
		}
	}
}

// No hints and no NFO: different folder years keep same-title shows apart.
func TestScanSeparatesSameTitleByFolderYear(t *testing.T) {
	root := t.TempDir()
	touch(t, filepath.Join(root, "Show.2020", "Show.S01E01.mkv"))
	touch(t, filepath.Join(root, "Show.2025", "Show.S01E01.mkv"))

	res, err := Scan(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Series) != 2 || len(res.Episodes) != 2 {
		t.Fatalf("series=%d episodes=%d: %+v %+v", len(res.Series), len(res.Episodes), res.Series, res.Episodes)
	}
	keys := map[string]bool{}
	for _, s := range res.Series {
		keys[s.Key] = true
	}
	for _, want := range []string{"s:show#y2020", "s:show#y2025"} {
		if !keys[want] {
			t.Errorf("missing key %q (got %v)", want, keys)
		}
	}
}

// No hints, no NFO and the same year: folders stay provisional separate
// series (each with its own path hash) until matching gives them identities.
func TestScanSeparatesSameTitleSameYearWithoutMetadata(t *testing.T) {
	root := t.TempDir()
	touch(t, filepath.Join(root, "disk-a", "Show", "Show.S01E01.mkv"))
	touch(t, filepath.Join(root, "disk-b", "Show", "Show.S01E01.mkv"))

	res, err := Scan(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Series) != 2 || len(res.Episodes) != 2 {
		t.Fatalf("series=%d episodes=%d: %+v %+v", len(res.Series), len(res.Episodes), res.Series, res.Episodes)
	}
	for _, s := range res.Series {
		if !strings.Contains(s.Key, "#d") {
			t.Errorf("series key %q has no folder discriminator", s.Key)
		}
	}
	if res.Series[0].Key == res.Series[1].Key {
		t.Fatalf("keys collided: %q", res.Series[0].Key)
	}
}

// Multiple folders of the same show that carry the same tvshow.nfo TMDB id
// stay grouped in one series without any folder hint.
func TestScanGroupsFoldersSharingNfoId(t *testing.T) {
	root := t.TempDir()
	show := filepath.Join(root, "Show")
	writeShowNFO(t, show, 42)
	s1 := filepath.Join(show, "Show S01")
	s2 := filepath.Join(show, "Show S02")
	touch(t, filepath.Join(s1, "Show.S01E01.mkv"))
	touch(t, filepath.Join(s2, "Show.S02E01.mkv"))

	res, err := Scan(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Series) != 1 || len(res.Episodes) != 2 {
		t.Fatalf("series=%d episodes=%d: %+v", len(res.Series), len(res.Episodes), res.Series)
	}
	if res.Series[0].Key != "s:show" {
		t.Fatalf("series key = %q, want s:show", res.Series[0].Key)
	}
	for _, ep := range res.Episodes {
		if ep.SeriesKey != "s:show" {
			t.Errorf("episode series_key = %q", ep.SeriesKey)
		}
	}
}
