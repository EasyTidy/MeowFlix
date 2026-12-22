package scrape

import (
	"path/filepath"
	"testing"
)

func TestUnscrapedAdultCount(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	lib, err := st.AddLibrary("/media", "movies")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.ReplaceItems(lib.ID, []*Item{
		{Key: "m:unmatched", Kind: KindMovie, Title: "A", Adult: true, State: MatchUnmatched, Paths: []string{"/a.mkv"}},
		{Key: "m:failed", Kind: KindMovie, Title: "B", Adult: true, State: MatchFailed, Paths: []string{"/b.mkv"}},
		{Key: "m:auto", Kind: KindMovie, Title: "C", Adult: true, State: MatchAuto, Paths: []string{"/c.mkv"}},
		{Key: "m:manual", Kind: KindMovie, Title: "D", Adult: true, State: MatchManual, Paths: []string{"/d.mkv"}},
		{Key: "s:nfo", Kind: KindSeries, Title: "E", Adult: true, State: MatchNFO, Paths: []string{"/e"}},
		{Key: "m:normal", Kind: KindMovie, Title: "F", State: MatchUnmatched, Paths: []string{"/f.mkv"}},
	}); err != nil {
		t.Fatal(err)
	}
	n, err := st.UnscrapedAdultCount()
	if err != nil || n != 2 {
		t.Fatalf("UnscrapedAdultCount = %d, %v; want 2", n, err)
	}
	manual, err := st.ItemByKey(KindMovie, "m:manual")
	if err != nil || manual == nil {
		t.Fatalf("manual item = %v err=%v", manual, err)
	}
	if err := st.SetAdult([]int64{manual.ID}, false); err != nil {
		t.Fatal(err)
	}
	n, err = st.UnscrapedAdultCount()
	if err != nil || n != 2 {
		t.Fatalf("after clearing adult flag count = %d, %v; want 2", n, err)
	}
	auto, err := st.ItemByKey(KindMovie, "m:auto")
	if err != nil || auto == nil {
		t.Fatalf("auto item = %v err=%v", auto, err)
	}
	if err := st.SetAdult([]int64{auto.ID}, false); err != nil {
		t.Fatal(err)
	}
	// m:manual was cleared; m:auto cleared; still the two unscraped ones.
	n, err = st.UnscrapedAdultCount()
	if err != nil || n != 2 {
		t.Fatalf("after clearing matched adult flags count = %d, %v; want 2", n, err)
	}
	unmatched, err := st.ItemByKey(KindMovie, "m:unmatched")
	if err != nil || unmatched == nil {
		t.Fatalf("unmatched item = %v err=%v", unmatched, err)
	}
	if err := st.SetAdult([]int64{unmatched.ID}, false); err != nil {
		t.Fatal(err)
	}
	n, err = st.UnscrapedAdultCount()
	if err != nil || n != 1 {
		t.Fatalf("after clearing one unscraped flag count = %d, %v; want 1", n, err)
	}
}
