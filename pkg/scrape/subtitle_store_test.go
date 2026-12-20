package scrape

import (
	"path/filepath"
	"testing"
)

func TestSubtitlePrefsRoundTrip(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if p, err := st.SubtitlePref(7); err != nil || p != nil {
		t.Fatalf("empty pref = %+v err=%v", p, err)
	}
	if err := st.SaveSubtitlePref(SubtitlePref{ItemID: 7, TrackKind: "external", TrackKey: "file.srt", DelayMS: -250, StyleJSON: `{"font_size":60}`}); err != nil {
		t.Fatal(err)
	}
	p, err := st.SubtitlePref(7)
	if err != nil || p == nil || p.TrackKind != "external" || p.TrackKey != "file.srt" || p.DelayMS != -250 || p.StyleJSON != `{"font_size":60}` {
		t.Fatalf("pref = %+v err=%v", p, err)
	}
	// Off is a persisted choice too.
	if err := st.SaveSubtitlePref(SubtitlePref{ItemID: 7, TrackKind: "off"}); err != nil {
		t.Fatal(err)
	}
	p, _ = st.SubtitlePref(7)
	if p == nil || p.TrackKind != "off" || p.DelayMS != 0 {
		t.Fatalf("off pref = %+v", p)
	}
	if !ValidSubtitleKind("inner") || ValidSubtitleKind("bogus") {
		t.Fatal("kind validation wrong")
	}

	if err := st.SaveSeriesSubtitlePref(SeriesSubtitlePref{SeriesKey: "s:1", Language: "zh", PreferASS: true}); err != nil {
		t.Fatal(err)
	}
	sp, err := st.SeriesSubtitlePref("s:1")
	if err != nil || sp == nil || sp.Language != "zh" || !sp.PreferASS {
		t.Fatalf("series pref = %+v err=%v", sp, err)
	}
	if sp, _ := st.SeriesSubtitlePref("missing"); sp != nil {
		t.Fatalf("missing series pref = %+v", sp)
	}
}
