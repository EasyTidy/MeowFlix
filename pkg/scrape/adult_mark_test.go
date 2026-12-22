package scrape

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/EasyTidy/MeowFlix/pkg/source"
)

// itemIDByPath finds the item whose paths contain a file ending with suffix.
func itemIDByPath(t *testing.T, st *Store, libID int64, suffix string) int64 {
	t.Helper()
	items, err := st.ItemsByLibrary(libID)
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range items {
		for _, p := range it.Paths {
			if strings.HasSuffix(filepath.ToSlash(p), suffix) {
				return it.ID
			}
		}
	}
	t.Fatalf("no item with path suffix %q in library %d (have %d items)", suffix, libID, len(items))
	return 0
}

func TestScanInheritsAdultFlag(t *testing.T) {
	root := t.TempDir()
	touch(t, filepath.Join(root, "Movies", "Adult Film", "Adult.Film.2020.mkv"))
	touch(t, filepath.Join(root, "TV", "Adult Show", "Season 1", "Adult.Show.S01E01.mkv"))

	st, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	eng := &Engine{Store: st}

	res, err := eng.Run(context.Background(), RunOptions{Root: root, Kind: "auto", Adult: true})
	if err != nil {
		t.Fatal(err)
	}
	items, err := st.ItemsByLibrary(res.Library.ID)
	if err != nil || len(items) < 3 {
		t.Fatalf("items = %d err=%v, want movie, series and episode", len(items), err)
	}
	for _, it := range items {
		private, adult, err := st.ItemFlags(it.ID)
		if err != nil || private || !adult {
			t.Fatalf("new item %q flags = private:%v adult:%v err=%v, want private:false adult:true", it.Key, private, adult, err)
		}
	}

	movieID := itemIDByPath(t, st, res.Library.ID, "Adult.Film.2020.mkv")
	episodeID := itemIDByPath(t, st, res.Library.ID, "Adult.Show.S01E01.mkv")

	// SetAdult and SetPrivate must not touch each other.
	if err := st.SetAdult([]int64{movieID}, false); err != nil {
		t.Fatal(err)
	}
	if private, adult, err := st.ItemFlags(movieID); err != nil || private || adult {
		t.Fatalf("after SetAdult(false): private=%v adult=%v err=%v, want false/false", private, adult, err)
	}
	if err := st.SetPrivate([]int64{movieID}, true); err != nil {
		t.Fatal(err)
	}
	if private, adult, err := st.ItemFlags(movieID); err != nil || !private || adult {
		t.Fatalf("after SetPrivate(true): private=%v adult=%v err=%v, want true/false", private, adult, err)
	}

	// A rescan must not overwrite the existing row's manual adult override.
	if _, err := eng.Run(context.Background(), RunOptions{Root: root, Kind: "auto", Adult: true}); err != nil {
		t.Fatal(err)
	}
	if private, adult, err := st.ItemFlags(movieID); err != nil || !private || adult {
		t.Fatalf("after rescan: private=%v adult=%v err=%v, want manual true/false kept", private, adult, err)
	}
	if _, adult, err := st.ItemFlags(episodeID); err != nil || !adult {
		t.Fatalf("episode after rescan: adult=%v err=%v, want true", adult, err)
	}

	// A newly added file inherits the persisted adult library flag even when
	// the run itself does not pass Adult.
	if err := st.SetLibraryAdult(res.Library.ID, true); err != nil {
		t.Fatal(err)
	}
	touch(t, filepath.Join(root, "Movies", "New Adult", "New.Adult.2021.mkv"))
	if _, err := eng.Run(context.Background(), RunOptions{Root: root, Kind: "auto"}); err != nil {
		t.Fatal(err)
	}
	newID := itemIDByPath(t, st, res.Library.ID, "New.Adult.2021.mkv")
	if _, adult, err := st.ItemFlags(newID); err != nil || !adult {
		t.Fatalf("new item in adult library: adult=%v err=%v, want true", adult, err)
	}
	if private, adult, err := st.ItemFlags(movieID); err != nil || !private || adult {
		t.Fatalf("manual override after third scan: private=%v adult=%v err=%v, want true/false", private, adult, err)
	}
}

func TestScanSourceInheritsAdultFlag(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "Movies"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "Movies", "Source.Film.2020.mkv"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	src, err := source.New(source.Config{Kind: "local", Root: root})
	if err != nil {
		t.Fatal(err)
	}
	st, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	sourceID, err := st.SaveMediaSource(MediaSourceRow{
		Kind: "local", Name: "Adult Source", Enabled: true, Adult: true,
		ConfigJSON: fmt.Sprintf(`{"kind":"local","root":%q}`, strings.ReplaceAll(root, `\`, `\\`)),
	})
	if err != nil {
		t.Fatal(err)
	}
	eng := &Engine{Store: st}
	// Adult is not passed in RunOptions: it must come from the media source row.
	res, err := eng.Run(context.Background(), RunOptions{
		Root: fmt.Sprintf("source://%d/", sourceID), Kind: "movies",
		Source: src, ScanRoot: "/", SourceID: sourceID, NoNFOReuse: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Library == nil {
		t.Fatal("source run returned no library")
	}
	items, err := st.ItemsByLibrary(res.Library.ID)
	if err != nil || len(items) != 1 {
		t.Fatalf("items = %d err=%v, want 1", len(items), err)
	}
	for _, it := range items {
		if _, adult, err := st.ItemFlags(it.ID); err != nil || !adult {
			t.Fatalf("source item %q adult=%v err=%v, want true", it.Key, adult, err)
		}
	}
}

// scanItemByPath returns the in-memory scan item whose paths contain suffix.
func scanItemByPath(t *testing.T, res *Result, suffix string) *Item {
	t.Helper()
	if res == nil || res.Scan == nil {
		t.Fatal("scan result missing")
	}
	for _, it := range res.Scan.All() {
		for _, p := range it.Paths {
			if strings.HasSuffix(filepath.ToSlash(p), suffix) {
				return it
			}
		}
	}
	t.Fatalf("no scan item with path suffix %q", suffix)
	return nil
}

func TestScanAdultManualClearSurvivesRenameAndDedupe(t *testing.T) {
	t.Run("rename", func(t *testing.T) {
		root := t.TempDir()
		touch(t, filepath.Join(root, "Film.Renamed.2020.mkv"))
		st, err := Open(filepath.Join(t.TempDir(), "index.db"))
		if err != nil {
			t.Fatal(err)
		}
		defer st.Close()
		eng := &Engine{Store: st}

		res, err := eng.Run(context.Background(), RunOptions{Root: root, Kind: "movies", Adult: true})
		if err != nil {
			t.Fatal(err)
		}
		oldID := itemIDByPath(t, st, res.Library.ID, "Film.Renamed.2020.mkv")
		if err := st.SetAdult([]int64{oldID}, false); err != nil {
			t.Fatal(err)
		}
		// Simulate a parser fix that changes the computed key while the file
		// path stays the same, forcing the path-based rename match.
		if _, err := st.DB().Exec(`UPDATE items SET key = 'legacy:' || key WHERE id = ?`, oldID); err != nil {
			t.Fatal(err)
		}
		touch(t, filepath.Join(root, "Fresh.One.2021.mkv"))

		res2, err := eng.Run(context.Background(), RunOptions{Root: root, Kind: "movies", Adult: true})
		if err != nil {
			t.Fatal(err)
		}
		renamedID := itemIDByPath(t, st, res.Library.ID, "Film.Renamed.2020.mkv")
		if _, adult, err := st.ItemFlags(renamedID); err != nil || adult {
			t.Fatalf("renamed item DB adult=%v err=%v, want false", adult, err)
		}
		if mem := scanItemByPath(t, res2, "Film.Renamed.2020.mkv"); mem.Adult {
			t.Fatalf("renamed item in memory adult=true, want false (DB/memory mismatch)")
		}
		newID := itemIDByPath(t, st, res.Library.ID, "Fresh.One.2021.mkv")
		if _, adult, err := st.ItemFlags(newID); err != nil || !adult {
			t.Fatalf("new item DB adult=%v err=%v, want true", adult, err)
		}
		if mem := scanItemByPath(t, res2, "Fresh.One.2021.mkv"); !mem.Adult {
			t.Fatal("new item in memory adult=false, want true")
		}
	})

	t.Run("dedupe", func(t *testing.T) {
		root := t.TempDir()
		// Different parsed titles give different keys, but the TMDB hint makes
		// both resolve to the same TMDB id so dedupeByTMDB merges them.
		touch(t, filepath.Join(root, "Alpha.One.{tmdb-42}.2020.mkv"))
		touch(t, filepath.Join(root, "Beta.Two.{tmdb-42}.2020.mkv"))
		st, err := Open(filepath.Join(t.TempDir(), "index.db"))
		if err != nil {
			t.Fatal(err)
		}
		defer st.Close()
		eng := &Engine{Store: st}
		m := &fakeMatcher{}

		res, err := eng.Run(context.Background(), RunOptions{Root: root, Kind: "movies", Adult: true, Matcher: m})
		if err != nil {
			t.Fatal(err)
		}
		mergedID := itemIDByPath(t, st, res.Library.ID, "Alpha.One.{tmdb-42}.2020.mkv")
		if _, adult, err := st.ItemFlags(mergedID); err != nil || !adult {
			t.Fatalf("merged item initial DB adult=%v err=%v, want true", adult, err)
		}
		if err := st.SetAdult([]int64{mergedID}, false); err != nil {
			t.Fatal(err)
		}
		touch(t, filepath.Join(root, "Fresh.Film.{tmdb-43}.2020.mkv"))

		res2, err := eng.Run(context.Background(), RunOptions{Root: root, Kind: "movies", Adult: true, Matcher: m})
		if err != nil {
			t.Fatal(err)
		}
		oldID := itemIDByPath(t, st, res.Library.ID, "Alpha.One.{tmdb-42}.2020.mkv")
		if _, adult, err := st.ItemFlags(oldID); err != nil || adult {
			t.Fatalf("deduped item DB adult=%v err=%v, want false", adult, err)
		}
		if mem := scanItemByPath(t, res2, "Alpha.One.{tmdb-42}.2020.mkv"); mem.Adult {
			t.Fatal("deduped item in memory adult=true, want false (DB/memory mismatch)")
		}
		freshID := itemIDByPath(t, st, res.Library.ID, "Fresh.Film.{tmdb-43}.2020.mkv")
		if _, adult, err := st.ItemFlags(freshID); err != nil || !adult {
			t.Fatalf("fresh item DB adult=%v err=%v, want true", adult, err)
		}
		if mem := scanItemByPath(t, res2, "Fresh.Film.{tmdb-43}.2020.mkv"); !mem.Adult {
			t.Fatal("fresh item in memory adult=false, want true")
		}
	})
}

func TestLibraryAndSourceAdultStore(t *testing.T) {
	st := newTestStore(t)
	libs, err := st.Libraries()
	if err != nil || len(libs) != 1 {
		t.Fatalf("libraries = %+v err=%v", libs, err)
	}
	lib := libs[0]
	if lib.Adult {
		t.Fatalf("new library adult = true, want false: %+v", lib)
	}
	if err := st.SetLibraryAdult(lib.ID, true); err != nil {
		t.Fatal(err)
	}
	for _, read := range []func() (*Library, error){
		func() (*Library, error) { return st.LibraryByID(lib.ID) },
		func() (*Library, error) { return st.LibraryByRoot(lib.Root) },
	} {
		got, err := read()
		if err != nil || got == nil || !got.Adult {
			t.Fatalf("library after SetLibraryAdult(true) = %+v err=%v, want adult", got, err)
		}
	}
	if all, err := st.Libraries(); err != nil || len(all) != 1 || !all[0].Adult {
		t.Fatalf("Libraries() after SetLibraryAdult(true) = %+v err=%v", all, err)
	}
	// Repeated AddLibrary / AddLibraryFullSource must keep the adult flag.
	if _, err := st.AddLibrary(lib.Root, lib.Kind); err != nil {
		t.Fatal(err)
	}
	if got, _ := st.LibraryByID(lib.ID); got == nil || !got.Adult {
		t.Fatalf("AddLibrary cleared adult: %+v", got)
	}
	srcLib, err := st.AddLibraryFullSource("Source Lib", "source://5/", "movies", 5)
	if err != nil || srcLib.Adult {
		t.Fatalf("new source library = %+v err=%v, want adult=false", srcLib, err)
	}
	if err := st.SetLibraryAdult(srcLib.ID, true); err != nil {
		t.Fatal(err)
	}
	srcLib, err = st.AddLibraryFullSource("Source Lib", "source://5/", "movies", 5)
	if err != nil || !srcLib.Adult {
		t.Fatalf("AddLibraryFullSource cleared adult: %+v err=%v", srcLib, err)
	}
	if err := st.SetLibraryAdult(lib.ID, false); err != nil {
		t.Fatal(err)
	}
	if got, err := st.LibraryByID(lib.ID); err != nil || got.Adult {
		t.Fatalf("library after SetLibraryAdult(false) = %+v err=%v, want not adult", got, err)
	}
	if err := st.SetLibraryAdult(999999, true); err == nil {
		t.Fatal("SetLibraryAdult on a missing library must fail")
	}

	// Media source adult column: insert, read, clone on update and explicit clear.
	id, err := st.SaveMediaSource(MediaSourceRow{Kind: "webdav", Name: "Adult NAS", Enabled: true, Adult: true, ConfigJSON: `{"url":"http://nas"}`})
	if err != nil || id <= 0 {
		t.Fatalf("save source id=%d err=%v", id, err)
	}
	row, err := st.MediaSource(id)
	if err != nil || row == nil || !row.Adult {
		t.Fatalf("MediaSource after insert = %+v err=%v, want adult", row, err)
	}
	if list, err := st.MediaSources(); err != nil || len(list) != 1 || !list[0].Adult {
		t.Fatalf("MediaSources after insert = %+v err=%v, want adult", list, err)
	}
	// GET -> PUT round trip carries the adult flag.
	row.Name = "Adult NAS 2"
	if _, err := st.SaveMediaSource(*row); err != nil {
		t.Fatal(err)
	}
	if got, _ := st.MediaSource(id); got == nil || !got.Adult || got.Name != "Adult NAS 2" {
		t.Fatalf("MediaSource after GET->PUT = %+v, want adult preserved", got)
	}
	// An explicit adult=false on update clears the column.
	update := *row
	update.Adult = false
	if _, err := st.SaveMediaSource(update); err != nil {
		t.Fatal(err)
	}
	if got, _ := st.MediaSource(id); got == nil || got.Adult {
		t.Fatalf("MediaSource after Adult=false update = %+v, want not adult", got)
	}
}
