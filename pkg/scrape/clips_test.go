package scrape

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestSyncCinemaClips(t *testing.T) {
	st := newTestStore(t)
	root := filepath.Join(t.TempDir(), "movies")
	otherRoot := filepath.Join(t.TempDir(), "other")
	clips := []CinemaClip{
		{ItemID: 10, SourceID: 0, Path: filepath.Join(root, "Dune.2021.trailer.mkv"), ClipKind: "trailer", Title: "Dune trailer", DurationSeconds: 120},
		{ItemID: 10, SourceID: 0, Path: filepath.Join(root, "extras", "bonus.mkv"), ClipKind: "extra", Title: "Bonus", DurationSeconds: 300},
	}
	if err := st.SyncCinemaClips(0, root, clips); err != nil {
		t.Fatal(err)
	}
	if err := st.SyncCinemaClips(1, otherRoot, []CinemaClip{
		{Path: filepath.Join(otherRoot, "keep.mkv"), ClipKind: "trailer", Title: "Keep"},
	}); err != nil {
		t.Fatal(err)
	}

	got, err := st.CinemaClips()
	if err != nil || len(got) != 3 {
		t.Fatalf("CinemaClips = %+v err=%v, want 3", got, err)
	}
	byPath := map[string]CinemaClip{}
	for _, c := range got {
		byPath[c.Path] = c
	}
	trailer := byPath[filepath.Join(root, "Dune.2021.trailer.mkv")]
	if trailer.ID == 0 || trailer.ItemID != 10 || trailer.ClipKind != "trailer" || trailer.DurationSeconds != 120 {
		t.Fatalf("trailer = %+v", trailer)
	}

	// Upsert via UNIQUE(source_id, path): title/duration/kind update.
	clips[0].Title = "Dune trailer v2"
	clips[0].DurationSeconds = 150
	clips[0].ClipKind = "featurette"
	if err := st.SyncCinemaClips(0, root, clips); err != nil {
		t.Fatal(err)
	}
	got, _ = st.CinemaClips()
	if len(got) != 3 {
		t.Fatalf("after upsert clips = %d, want 3", len(got))
	}
	for _, c := range got {
		if c.Path == clips[0].Path && (c.Title != "Dune trailer v2" || c.DurationSeconds != 150 || c.ClipKind != "featurette") {
			t.Fatalf("upserted clip = %+v", c)
		}
	}

	// Rescan with one clip missing deletes only that row under root; another
	// source and the same source outside root stay.
	if err := st.SyncCinemaClips(0, root, clips[:1]); err != nil {
		t.Fatal(err)
	}
	got, _ = st.CinemaClips()
	if len(got) != 2 {
		t.Fatalf("after rescan clips = %+v, want 2", got)
	}
	for _, c := range got {
		if c.Path == filepath.Join(root, "extras", "bonus.mkv") {
			t.Fatalf("missing clip not deleted: %+v", c)
		}
		if c.Path == filepath.Join(otherRoot, "keep.mkv") && c.SourceID != 1 {
			t.Fatalf("other source affected: %+v", c)
		}
	}
}

func TestCinemaClipFlagsAndDelete(t *testing.T) {
	st := newTestStore(t)
	root := t.TempDir()
	priv, adult := true, false
	if err := st.SyncCinemaClips(0, root, []CinemaClip{
		{Path: filepath.Join(root, "a.mkv"), ClipKind: "trailer", Title: "A", Private: false},
		{Path: filepath.Join(root, "b.mkv"), ClipKind: "extra", Title: "B"},
	}); err != nil {
		t.Fatal(err)
	}
	clips, err := st.CinemaClips()
	if err != nil || len(clips) != 2 {
		t.Fatalf("clips = %+v err=%v", clips, err)
	}
	id := clips[0].ID
	if err := st.UpdateCinemaClipFlags(id, &priv, &adult); err != nil {
		t.Fatal(err)
	}
	clips, _ = st.CinemaClips()
	var one CinemaClip
	for _, c := range clips {
		if c.ID == id {
			one = c
		}
	}
	if !one.Private || one.Adult {
		t.Fatalf("flags = private:%v adult:%v, want true/false", one.Private, one.Adult)
	}
	onlyAdult := true
	if err := st.UpdateCinemaClipFlags(id, nil, &onlyAdult); err != nil {
		t.Fatal(err)
	}
	clips, _ = st.CinemaClips()
	for _, c := range clips {
		if c.ID == id && (!c.Private || !c.Adult) {
			t.Fatalf("nil patch overwrote private: %+v", c)
		}
	}
	if err := st.UpdateCinemaClipFlags(99999, &priv, nil); !errors.Is(err, ErrCinemaClipNotFound) {
		t.Fatalf("update missing = %v", err)
	}
	if err := st.DeleteCinemaClip(id); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteCinemaClip(id); !errors.Is(err, ErrCinemaClipNotFound) {
		t.Fatalf("delete missing = %v", err)
	}
	clips, _ = st.CinemaClips()
	if len(clips) != 1 || clips[0].Title != "B" {
		t.Fatalf("after delete = %+v", clips)
	}
}
