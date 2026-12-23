package scrape

import (
	"math/rand"
	"testing"
)

func TestSelectPreRollPool(t *testing.T) {
	clips := []CinemaClip{
		{ID: 1, ItemID: 10, ClipKind: "trailer", DurationSeconds: 120},
		{ID: 2, ItemID: 10, ClipKind: "featurette", DurationSeconds: 300},
		{ID: 3, ItemID: 20, ClipKind: "featurette", DurationSeconds: 90, Private: true},
		{ID: 4, ItemID: 30, ClipKind: "extra", DurationSeconds: 400},
		{ID: 5, ItemID: 40, ClipKind: "trailer", DurationSeconds: 600, Adult: true},
	}
	opts := PreRollOptions{
		Sources:        map[string]bool{"trailers": true, "featurettes": true},
		CurrentItemID:  10,
		ExcludeCurrent: true,
		MaxClipMinutes: 5,
		Unlocked:       false,
		IncludeAdult:   false,
		RecentIDs:      []int64{7},
		Count:          2,
		Rand:           rand.New(rand.NewSource(1)),
	}
	got := SelectPreRollClips(clips, opts)
	if len(got) != 1 || got[0].ID != 1 {
		t.Fatalf("filtered pool = %+v, want only clip 1", got)
	}

	// Unlocked + adult on: clip 3 becomes eligible (clip 4 still excluded by
	// sources/duration, clip 2 by exclude_current, clip 5 by duration).
	extra := append(clips,
		CinemaClip{ID: 6, ItemID: 50, ClipKind: "featurette", DurationSeconds: 100},
		CinemaClip{ID: 7, ItemID: 60, ClipKind: "featurette", DurationSeconds: 200})
	opts.Unlocked = true
	opts.IncludeAdult = true
	opts.Count = 4
	got = SelectPreRollClips(extra, opts)
	if len(got) != 4 {
		t.Fatalf("unlocked pool len = %d (%+v), want 4", len(got), got)
	}
	seen := map[int64]bool{}
	for _, c := range got {
		if seen[c.ID] {
			t.Fatalf("duplicate clip selected: %+v", got)
		}
		seen[c.ID] = true
		if c.ID == 2 || c.ID == 4 {
			t.Fatalf("ineligible clip selected: %+v", got)
		}
	}

	// Recent IDs are skipped while enough fresh candidates exist.
	opts.Count = 2
	opts.RecentIDs = []int64{1, 3}
	got = SelectPreRollClips(extra, opts)
	for _, c := range got {
		if c.ID == 1 || c.ID == 3 {
			t.Fatalf("recent clip selected while pool was sufficient: %+v", got)
		}
	}
	// Pool shortage falls back to recent clips oldest first, then still caps
	// at Count and shuffles.
	opts.Count = 4
	opts.RecentIDs = []int64{3, 1}
	got = SelectPreRollClips(extra, opts)
	if len(got) != 4 {
		t.Fatalf("shortage pool len = %d (%+v), want 4", len(got), got)
	}
	seen = map[int64]bool{}
	for _, c := range got {
		if seen[c.ID] {
			t.Fatalf("duplicate in shortage pool: %+v", got)
		}
		seen[c.ID] = true
	}
}

func TestSelectPreRollClipKindMapping(t *testing.T) {
	clips := []CinemaClip{
		{ID: 1, ClipKind: "trailer"},
		{ID: 2, ClipKind: "featurette"},
		{ID: 3, ClipKind: "extra"},
	}
	for _, tc := range []struct {
		sources map[string]bool
		want    []int64
	}{
		{map[string]bool{"trailers": true}, []int64{1}},
		{map[string]bool{"featurettes": true}, []int64{2}},
		{map[string]bool{"extras": true}, []int64{3}},
		{map[string]bool{"trailers": true, "extras": true}, []int64{1, 3}},
		{map[string]bool{"trailer": true, "featurette": true}, []int64{1, 2}},
	} {
		got := SelectPreRollClips(clips, PreRollOptions{Sources: tc.sources, Count: 10, Rand: rand.New(rand.NewSource(1))})
		if len(got) != len(tc.want) {
			t.Fatalf("sources %v => %+v, want %v", tc.sources, got, tc.want)
		}
		gotSet := map[int64]bool{}
		for _, c := range got {
			gotSet[c.ID] = true
		}
		for _, id := range tc.want {
			if !gotSet[id] {
				t.Fatalf("sources %v => %+v, want %v", tc.sources, got, tc.want)
			}
		}
	}
}

func TestCinemaRecent(t *testing.T) {
	st := newTestStore(t)
	ids, err := st.CinemaRecent()
	if err != nil || len(ids) != 0 {
		t.Fatalf("empty recent = %v %v", ids, err)
	}
	if err := st.SetCinemaRecent([]int64{3, 1, 2}); err != nil {
		t.Fatal(err)
	}
	ids, err = st.CinemaRecent()
	if err != nil || len(ids) != 3 || ids[0] != 3 || ids[1] != 1 || ids[2] != 2 {
		t.Fatalf("recent roundtrip = %v %v", ids, err)
	}
	// Aliases used by callers/tests stay in sync.
	if err := st.SetCinemaRecentIDs([]int64{9}); err != nil {
		t.Fatal(err)
	}
	ids, err = st.CinemaRecentIDs()
	if err != nil || len(ids) != 1 || ids[0] != 9 {
		t.Fatalf("alias roundtrip = %v %v", ids, err)
	}
}
