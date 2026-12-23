package scrape

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/EasyTidy/MeowFlix/pkg/source"
)

func TestScanCollectsClips(t *testing.T) {
	root := t.TempDir()
	movieDir := filepath.Join(root, "Movies", "Dune (2021)")
	moviePath := filepath.Join(movieDir, "Dune.2021.mkv")
	trailerPath := filepath.Join(movieDir, "Dune.2021.trailer.mkv")
	featurettePath := filepath.Join(movieDir, "featurette", "behind.mp4")
	extraPath := filepath.Join(movieDir, "extras", "bonus.mkv")
	samplePath := filepath.Join(movieDir, "sample.mkv")
	for _, p := range []string{moviePath, trailerPath, featurettePath, extraPath, samplePath} {
		touch(t, p)
	}

	res, err := Scan(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Movies) != 1 {
		t.Fatalf("movies = %d (%+v), want only the main feature", len(res.Movies), res.Movies)
	}
	m := res.Movies[0]
	if len(m.Paths) != 1 || m.Paths[0] != moviePath {
		t.Fatalf("movie paths = %v, want only %s", m.Paths, moviePath)
	}
	if len(res.Clips) != 3 {
		t.Fatalf("clips = %d (%+v), want 3", len(res.Clips), res.Clips)
	}
	byPath := map[string]CinemaClip{}
	for _, c := range res.Clips {
		byPath[c.Path] = c
		if c.Title == "" {
			t.Fatalf("clip has no title: %+v", c)
		}
		if c.itemKey != m.Key {
			t.Fatalf("clip %s itemKey = %q, want movie key %q", c.Path, c.itemKey, m.Key)
		}
	}
	if byPath[trailerPath].ClipKind != "trailer" {
		t.Fatalf("trailer kind = %q", byPath[trailerPath].ClipKind)
	}
	if byPath[featurettePath].ClipKind != "featurette" {
		t.Fatalf("featurette kind = %q", byPath[featurettePath].ClipKind)
	}
	if byPath[extraPath].ClipKind != "extra" {
		t.Fatalf("extra kind = %q", byPath[extraPath].ClipKind)
	}
	if _, ok := byPath[samplePath]; ok {
		t.Fatal("sample.mkv must stay skipped, not become a clip")
	}
	// Regression: a season episode whose title starts with "Trailer" stays a
	// regular series item, not a clip.
	root2 := t.TempDir()
	touch(t, filepath.Join(root2, "Trailer.Park.Boys.S01E01.mkv"))
	res2, err := Scan(root2)
	if err != nil {
		t.Fatal(err)
	}
	if len(res2.Series) != 1 || len(res2.Episodes) != 1 || len(res2.Clips) != 0 {
		t.Fatalf("Trailer.Park.Boys scan = series %d episodes %d clips %d", len(res2.Series), len(res2.Episodes), len(res2.Clips))
	}
}

func TestScanClipFolder(t *testing.T) {
	dir := t.TempDir()
	a := filepath.Join(dir, "bonus.mkv")
	b := filepath.Join(dir, "trailer", "teaser.mp4")
	c := filepath.Join(dir, "Behind the Scenes", "making.webm")
	for _, p := range []string{a, b, c} {
		touch(t, p)
	}
	clips, err := ScanClipFolder(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(clips) != 3 {
		t.Fatalf("folder clips = %d (%+v), want 3", len(clips), clips)
	}
	byPath := map[string]CinemaClip{}
	for _, c := range clips {
		byPath[c.Path] = c
		if c.ItemID != 0 || c.SourceID != 0 {
			t.Fatalf("folder clip ids = item %d source %d", c.ItemID, c.SourceID)
		}
	}
	if byPath[a].ClipKind != "extra" {
		t.Fatalf("default folder clip kind = %q, want extra", byPath[a].ClipKind)
	}
	if byPath[b].ClipKind != "trailer" {
		t.Fatalf("trailer folder kind = %q", byPath[b].ClipKind)
	}
	if byPath[c].ClipKind != "featurette" {
		t.Fatalf("behind-the-scenes kind = %q", byPath[c].ClipKind)
	}
}

func TestScanSourceCollectsClips(t *testing.T) {
	root := t.TempDir()
	movieDir := filepath.Join(root, "Movies", "Dune (2021)")
	touch(t, filepath.Join(movieDir, "Dune.2021.mkv"))
	touch(t, filepath.Join(movieDir, "Dune.2021.trailer.mkv"))
	touch(t, filepath.Join(movieDir, "extras", "bonus.mkv"))
	src, err := source.New(source.Config{Kind: "local", Root: root})
	if err != nil {
		t.Fatal(err)
	}
	res, err := ScanSource(context.Background(), src, "/", "movies", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Movies) != 1 || len(res.Clips) != 2 {
		t.Fatalf("movies=%d clips=%d (%+v)", len(res.Movies), len(res.Clips), res.Clips)
	}
	byPath := map[string]CinemaClip{}
	for _, c := range res.Clips {
		byPath[c.Path] = c
		if !strings.HasPrefix(c.Path, "/Movies/Dune (2021)/") {
			t.Fatalf("remote clip path = %q, want source-relative", c.Path)
		}
		if c.itemKey != res.Movies[0].Key {
			t.Fatalf("remote clip itemKey = %q, want %q", c.itemKey, res.Movies[0].Key)
		}
	}
	if byPath["/Movies/Dune (2021)/Dune.2021.trailer.mkv"].ClipKind != "trailer" {
		t.Fatalf("remote trailer = %+v", byPath["/Movies/Dune (2021)/Dune.2021.trailer.mkv"])
	}
	if byPath["/Movies/Dune (2021)/extras/bonus.mkv"].ClipKind != "extra" {
		t.Fatalf("remote extra = %+v", byPath["/Movies/Dune (2021)/extras/bonus.mkv"])
	}
}

func TestEngineSyncsCinemaClipsAndInheritsFlags(t *testing.T) {
	root := t.TempDir()
	movieDir := filepath.Join(root, "Dune (2021)")
	touch(t, filepath.Join(movieDir, "Dune.2021.mkv"))
	touch(t, filepath.Join(movieDir, "Dune.2021.trailer.mkv"))
	touch(t, filepath.Join(movieDir, "extras", "bonus.mkv"))
	folder := t.TempDir()
	folderClip := filepath.Join(folder, "standalone.mkv")
	touch(t, folderClip)

	st, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	eng := &Engine{Store: st}
	res, err := eng.Run(context.Background(), RunOptions{Root: root, Kind: "movies", Adult: true, CinemaFolder: folder, NoNFOReuse: true})
	if err != nil {
		t.Fatal(err)
	}
	_ = res
	stored, err := st.CinemaClips()
	if err != nil || len(stored) != 3 {
		t.Fatalf("stored clips = %+v err=%v, want 3", stored, err)
	}
	items, _, err := st.ListItems(Query{Visibility: Visibility{IncludeAdult: true}})
	if err != nil || len(items) != 1 {
		t.Fatalf("items = %+v err=%v", items, err)
	}
	itemID := items[0].ID
	for _, c := range stored {
		if c.Path == folderClip {
			if c.ItemID != 0 || c.Adult {
				t.Fatalf("folder clip = %+v, want item 0 and no inherited adult", c)
			}
			continue
		}
		if c.ItemID != itemID {
			t.Fatalf("clip %s item_id=%d, want %d", c.Path, c.ItemID, itemID)
		}
		if !c.Adult {
			t.Fatalf("clip %s did not inherit adult flag from parent", c.Path)
		}
	}

	// Rescan removes clips dropped from disk, and manual private flags survive.
	if err := st.SetPrivate([]int64{itemID}, true); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(movieDir, "extras", "bonus.mkv")); err != nil {
		t.Fatal(err)
	}
	if _, err := eng.Run(context.Background(), RunOptions{Root: root, Kind: "movies", NoNFOReuse: true}); err != nil {
		t.Fatal(err)
	}
	stored, _ = st.CinemaClips()
	for _, c := range stored {
		if filepath.Base(c.Path) == "bonus.mkv" {
			t.Fatalf("removed clip still stored: %+v", c)
		}
	}
	var trailer CinemaClip
	for _, c := range stored {
		if strings.HasSuffix(c.Path, "Dune.2021.trailer.mkv") {
			trailer = c
		}
	}
	if !trailer.Private {
		t.Fatalf("trailer lost inherited private flag: %+v", trailer)
	}
}
