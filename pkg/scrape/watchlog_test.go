package scrape

import (
	"errors"
	"testing"
)

func TestWatchlogDedupe(t *testing.T) {
	st := newTestStore(t)
	a, dup, err := st.CreateExternalWatch(ExternalWatch{
		Title: "Dune", Year: 2021, WatchedAt: "2026-12-01", Venue: "Cinema",
	}, false)
	if err != nil || dup {
		t.Fatalf("first create: rec=%+v dup=%v err=%v", a, dup, err)
	}
	if a.ID == 0 || a.Kind != "movie" || a.MatchState != "unmatched" {
		t.Fatalf("created = %+v", a)
	}

	// Same title+year+watched_at dedupes.
	got, dup, err := st.CreateExternalWatch(ExternalWatch{
		Title: "dune", Year: 2021, WatchedAt: "2026-12-01",
	}, false)
	if err != nil || !dup || got.ID != a.ID {
		t.Fatalf("duplicate: rec=%+v dup=%v err=%v, want id %d", got, dup, err, a.ID)
	}

	// Different watched_at creates a new record.
	b, dup, err := st.CreateExternalWatch(ExternalWatch{
		Title: "Dune", Year: 2021, WatchedAt: "2026-12-02",
	}, false)
	if err != nil || dup || b.ID == a.ID {
		t.Fatalf("different date: rec=%+v dup=%v err=%v", b, dup, err)
	}

	// force=true creates even when duplicate.
	c, dup, err := st.CreateExternalWatch(ExternalWatch{
		Title: "Dune", Year: 2021, WatchedAt: "2026-12-01",
	}, true)
	if err != nil || dup || c.ID == a.ID {
		t.Fatalf("force: rec=%+v dup=%v err=%v", c, dup, err)
	}

	// Same tmdb_id with a different title on the same date dedupes.
	d, dup, err := st.CreateExternalWatch(ExternalWatch{
		Title: "Dune Part One", Year: 2021, TMDBID: 438631, WatchedAt: "2026-12-03",
	}, false)
	if err != nil || dup {
		t.Fatalf("tmdb create: %+v %v %v", d, dup, err)
	}
	d2, dup, err := st.CreateExternalWatch(ExternalWatch{
		Title: "完全不同的名字", Year: 2021, TMDBID: 438631, WatchedAt: "2026-12-03",
	}, false)
	if err != nil || !dup || d2.ID != d.ID {
		t.Fatalf("tmdb dedupe: %+v %v %v, want id %d", d2, dup, err, d.ID)
	}

	// Year 0 only compares title, still date-scoped.
	e, dup, err := st.CreateExternalWatch(ExternalWatch{Title: "Anime", WatchedAt: ""}, false)
	if err != nil || dup {
		t.Fatalf("no-year create: %+v %v %v", e, dup, err)
	}
	e2, dup, err := st.CreateExternalWatch(ExternalWatch{Title: "Anime", Year: 2024, WatchedAt: ""}, false)
	if err != nil || !dup || e2.ID != e.ID {
		t.Fatalf("no-year dedupe: %+v %v %v, want id %d", e2, dup, err, e.ID)
	}

	// Different year with a real year does not dedupe.
	f, dup, err := st.CreateExternalWatch(ExternalWatch{Title: "Dune", Year: 1984, WatchedAt: "2026-12-01"}, false)
	if err != nil || dup || f.ID == a.ID {
		t.Fatalf("different year: %+v %v %v", f, dup, err)
	}
}

func TestWatchlogValidation(t *testing.T) {
	st := newTestStore(t)
	bad := []ExternalWatch{
		{Title: "   "},
		{Title: "X", Rating: -0.1},
		{Title: "X", Rating: 10.1},
		{Title: "X", WatchedAt: "2026/1/1"},
		{Title: "X", WatchedAt: "2026-13-01"},
		{Title: "X", VenueKind: "theater"},
		{Title: "X", Kind: "documentary"},
		{Title: "X", Year: -1},
	}
	for i, w := range bad {
		if _, _, err := st.CreateExternalWatch(w, false); err == nil {
			t.Fatalf("case %d (%+v) should fail validation", i, w)
		}
	}
	ok := ExternalWatch{Title: "  Dune  ", Rating: 0, WatchedAt: "2026-02-29"}
	if _, _, err := st.CreateExternalWatch(ok, false); err == nil {
		t.Fatalf("invalid leap date should fail")
	}
	w, _, err := st.CreateExternalWatch(ExternalWatch{Title: "  Dune  ", WatchedAt: "2024-02-29", VenueKind: "cinema"}, false)
	if err != nil || w.Title != "Dune" || w.VenueKind != "cinema" {
		t.Fatalf("valid create: %+v %v", w, err)
	}

	if _, err := st.UpdateExternalWatch(w.ID, WatchlogPatch{Rating: ptrFloat(11)}); err == nil {
		t.Fatalf("update should reject rating 11")
	}
	got, err := st.UpdateExternalWatch(w.ID, WatchlogPatch{Favorite: ptrBool(true)})
	if err != nil || !got.Favorite || got.Title != "Dune" {
		t.Fatalf("update favorite: %+v %v", got, err)
	}
	if _, err := st.UpdateExternalWatch(99999, WatchlogPatch{Favorite: ptrBool(true)}); !errors.Is(err, ErrExternalWatchNotFound) {
		t.Fatalf("update missing = %v", err)
	}
	if err := st.DeleteExternalWatch(99999); !errors.Is(err, ErrExternalWatchNotFound) {
		t.Fatalf("delete missing = %v", err)
	}
	if err := st.DeleteExternalWatch(w.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := st.GetExternalWatch(w.ID); !errors.Is(err, ErrExternalWatchNotFound) {
		t.Fatalf("get deleted = %v", err)
	}
}

func TestWatchlogIsolatedFromLibrary(t *testing.T) {
	st := newTestStore(t)
	id := mustInsert(t, st, Item{Key: "m:local", Kind: KindMovie, Title: "Local Movie", Year: 2021, TMDBID: 438631, Genres: []string{"Sci-Fi"}})
	if err := st.SetProgress(id, 50, 100); err != nil {
		t.Fatal(err)
	}

	_, _, err := st.CreateExternalWatch(ExternalWatch{
		Title: "Dune", Year: 2021, TMDBID: 438631, WatchedAt: "2026-12-01", Favorite: true,
	}, false)
	if err != nil {
		t.Fatal(err)
	}
	items, total, err := st.ListItems(Query{Visibility: Visibility{IncludePrivate: true, IncludeAdult: true}})
	if err != nil || total != 1 || len(items) != 1 || items[0].Title != "Local Movie" {
		t.Fatalf("ListItems after watchlog = %+v total=%d err=%v", items, total, err)
	}
	// On an otherwise empty index an external watch id must never resolve as
	// a library item: the tables and id sequences are independent.
	empty := newTestStore(t)
	ew, _, err := empty.CreateExternalWatch(ExternalWatch{Title: "Only External"}, false)
	if err != nil {
		t.Fatal(err)
	}
	if it, gerr := empty.GetItem(ew.ID); gerr == nil || it != nil {
		t.Fatalf("GetItem(%d) resolved an external watch: %+v %v", ew.ID, it, gerr)
	}
	counts, err := st.Counts(0, Visibility{IncludePrivate: true, IncludeAdult: true})
	if err != nil || counts[KindMovie] != 1 {
		t.Fatalf("Counts = %v err=%v", counts, err)
	}
	cont, err := st.Continue(0, 10, Visibility{IncludePrivate: true, IncludeAdult: true})
	if err != nil || len(cont) != 1 || cont[0].Item.ID != id {
		t.Fatalf("Continue = %+v err=%v", cont, err)
	}
	genres, err := st.GenreCounts(0, Visibility{IncludePrivate: true, IncludeAdult: true})
	if err != nil || len(genres) != 1 || genres[0].Name != "Sci-Fi" {
		t.Fatalf("GenreCounts = %+v err=%v", genres, err)
	}
	var histCount int
	if err := st.DB().QueryRow(`SELECT COUNT(*) FROM play_history`).Scan(&histCount); err != nil || histCount != 1 {
		t.Fatalf("play_history rows = %d err=%v, want only the local item's", histCount, err)
	}
	if pos, dur, ok := empty.Progress(ew.ID); ok && (pos != 0 || dur != 0) {
		t.Fatalf("watch record got progress: %v %v %v", pos, dur, ok)
	}
	matches, err := st.LocalItemsByTMDB(438631)
	if err != nil || len(matches) != 1 || matches[0] != id {
		t.Fatalf("LocalItemsByTMDB = %v err=%v", matches, err)
	}
}

func TestWatchlogListFilters(t *testing.T) {
	st := newTestStore(t)
	mk := func(w ExternalWatch) *ExternalWatch {
		rec, _, err := st.CreateExternalWatch(w, true)
		if err != nil {
			t.Fatal(err)
		}
		return rec
	}
	a := mk(ExternalWatch{Title: "Dune", Year: 2021, WatchedAt: "2026-12-01", VenueKind: "cinema", Venue: "Wanda", Rating: 8, Favorite: true, Note: "IMAX"})
	b := mk(ExternalWatch{Title: "Arrival", Year: 2016, WatchedAt: "2026-11-15", VenueKind: "streaming", Venue: "Netflix", Rating: 9})
	c := mk(ExternalWatch{Title: "Heat", Year: 1995, WatchedAt: "", VenueKind: "tv", Rating: 7, Note: "rewatch"})
	adult := mk(ExternalWatch{Title: "Adult Film", Year: 2022, WatchedAt: "2026-12-10", IsAdult: true})

	ids := func(list []ExternalWatch) map[int64]bool {
		m := map[int64]bool{}
		for _, w := range list {
			m[w.ID] = true
		}
		return m
	}

	list, total, err := st.ListExternalWatches(WatchlogFilter{})
	if err != nil || total != 3 || len(list) != 3 {
		t.Fatalf("default list: %+v total=%d err=%v", list, total, err)
	}
	if ids(list)[adult.ID] {
		t.Fatalf("default list leaked adult record")
	}
	list, total, err = st.ListExternalWatches(WatchlogFilter{IncludeAdult: true})
	if err != nil || total != 4 || len(list) != 4 {
		t.Fatalf("include adult: total=%d err=%v", total, err)
	}

	list, total, err = st.ListExternalWatches(WatchlogFilter{Query: "imax"})
	if err != nil || total != 1 || list[0].ID != a.ID {
		t.Fatalf("query note: %+v total=%d err=%v", list, total, err)
	}
	list, total, err = st.ListExternalWatches(WatchlogFilter{Query: "dune"})
	if err != nil || total != 1 || list[0].ID != a.ID {
		t.Fatalf("query title: %+v total=%d err=%v", list, total, err)
	}
	list, _, _ = st.ListExternalWatches(WatchlogFilter{Year: 2016})
	if len(list) != 1 || list[0].ID != b.ID {
		t.Fatalf("year filter: %+v", list)
	}
	list, _, _ = st.ListExternalWatches(WatchlogFilter{VenueKind: "cinema"})
	if len(list) != 1 || list[0].ID != a.ID {
		t.Fatalf("venue filter: %+v", list)
	}
	list, _, _ = st.ListExternalWatches(WatchlogFilter{Favorite: ptrBool(true)})
	if len(list) != 1 || list[0].ID != a.ID {
		t.Fatalf("favorite filter: %+v", list)
	}
	list, _, _ = st.ListExternalWatches(WatchlogFilter{Favorite: ptrBool(false)})
	if len(list) != 2 || ids(list)[a.ID] {
		t.Fatalf("non-favorite filter: %+v", list)
	}
	list, _, _ = st.ListExternalWatches(WatchlogFilter{From: "2026-11-15", To: "2026-12-01"})
	if len(list) != 2 || !ids(list)[a.ID] || !ids(list)[b.ID] {
		t.Fatalf("date range: %+v", list)
	}

	// Sorting: watched_at desc leaves empty dates last; rating desc; added desc.
	list, _, _ = st.ListExternalWatches(WatchlogFilter{Sort: "watched_at"})
	if len(list) != 3 || list[0].ID != a.ID || list[1].ID != b.ID || list[2].ID != c.ID {
		t.Fatalf("watched_at sort: %+v", list)
	}
	list, _, _ = st.ListExternalWatches(WatchlogFilter{Sort: "rating"})
	if len(list) != 3 || list[0].ID != b.ID || list[1].ID != a.ID || list[2].ID != c.ID {
		t.Fatalf("rating sort: %+v", list)
	}
	list, _, _ = st.ListExternalWatches(WatchlogFilter{Sort: "added"})
	if len(list) != 3 || list[0].ID != c.ID || list[2].ID != a.ID {
		t.Fatalf("added sort: %+v", list)
	}

	// Pagination returns total across all matches.
	list, total, err = st.ListExternalWatches(WatchlogFilter{Limit: 1, Offset: 1, Sort: "rating"})
	if err != nil || total != 3 || len(list) != 1 || list[0].ID != a.ID {
		t.Fatalf("page: %+v total=%d err=%v", list, total, err)
	}
	list, total, err = st.ListExternalWatches(WatchlogFilter{Limit: 1000})
	if err != nil || total != 3 || len(list) != 3 {
		t.Fatalf("limit cap: total=%d len=%d err=%v", total, len(list), err)
	}
}

func ptrBool(b bool) *bool        { return &b }
func ptrFloat(f float64) *float64 { return &f }

func TestLocalItemsForExternalWatchMatchesByTMDBAndTitleYear(t *testing.T) {
	st := newTestStore(t)
	lib, err := st.AddLibrary("/tv", "tv")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.ReplaceItems(lib.ID, []*Item{
		{Key: "m:1", Kind: KindMovie, Title: "Local Movie", Year: 2021, Paths: []string{"/m/1.mkv"}, TMDBID: 438631},
		{Key: "m:2", Kind: KindMovie, Title: "同名电影", Year: 2020, Paths: []string{"/m/2.mkv"}},
		{Key: "m:3", Kind: KindMovie, Title: "同名电影", Year: 2025, Paths: []string{"/m/3.mkv"}},
		{Key: "s:1", Kind: KindSeries, Title: "Local Show", SeriesKey: "s:1", Year: 2022, Paths: []string{"/tv/1"}, TMDBID: 99},
		{Key: "m:private", Kind: KindMovie, Title: "Secret", Year: 2021, Paths: []string{"/m/p.mkv"}, TMDBID: 777, Private: true},
	}); err != nil {
		t.Fatal(err)
	}
	// TMDB match.
	ids, err := st.LocalItemsForExternalWatch(438631, "Dune", 2021, "movie")
	if err != nil || len(ids) != 1 || ids[0] == 0 {
		t.Fatalf("tmdb match = %v err=%v", ids, err)
	}
	// Title+year fallback when one side has no TMDB id (and year must agree).
	ids, err = st.LocalItemsForExternalWatch(0, "同名电影", 2020, "movie")
	if err != nil || len(ids) != 1 || ids[0] == 0 {
		t.Fatalf("title+year match = %v err=%v", ids, err)
	}
	if it, _ := st.GetItem(ids[0]); it == nil || it.Year != 2020 {
		t.Fatalf("matched wrong year: %+v", it)
	}
	// Kind mismatch: a movie record never matches a series row.
	if ids, _ := st.LocalItemsForExternalWatch(99, "Local Show", 2022, "movie"); len(ids) != 0 {
		t.Fatalf("series matched a movie record: %v", ids)
	}
	// Private items never match.
	if ids, _ := st.LocalItemsForExternalWatch(777, "Secret", 2021, "movie"); len(ids) != 0 {
		t.Fatalf("private item matched: %v", ids)
	}
}
