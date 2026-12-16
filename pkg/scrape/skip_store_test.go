package scrape

import (
	"path/filepath"
	"testing"
	"time"
)

func ptr(v float64) *float64 { return &v }

func TestSkipMarkersRoundTrip(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "skip.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	if _, err := st.DB().Exec(`INSERT INTO skip_markers
		(target_key, source, intro_start, intro_end, outro_start, outro_end, confidence, fetched_at)
		VALUES ('tmdb:1:demo', 'chapters', 42, 132, NULL, NULL, 0.5, 1700000000)`); err != nil {
		t.Fatalf("table missing or insert failed: %v", err)
	}
	rows, err := st.SkipMarkers("tmdb:1:demo")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 {
		t.Fatalf("skip markers = %d, want 1", len(rows))
	}
	r := rows[0]
	if r.TargetKey != "tmdb:1:demo" || r.Source != "chapters" {
		t.Fatalf("row = %+v", r)
	}
	if r.IntroStart == nil || *r.IntroStart != 42 || r.IntroEnd == nil || *r.IntroEnd != 132 {
		t.Fatalf("intro = %v-%v", r.IntroStart, r.IntroEnd)
	}
	if r.OutroStart != nil || r.OutroEnd != nil {
		t.Fatalf("outro should be nil: %+v", r)
	}
	if r.FetchedAt.Unix() != 1700000000 {
		t.Fatalf("fetched_at = %v", r.FetchedAt)
	}
}

func TestSaveSkipMarkerUpsertReplaces(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "skip.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	fetched := time.Unix(1700000000, 0)
	if err := st.SaveSkipMarker(SkipMarkerRow{
		TargetKey: "tmdb:2", Source: "manual", IntroStart: ptr(10), IntroEnd: ptr(80),
		Confidence: 1, FetchedAt: fetched,
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveSkipMarker(SkipMarkerRow{
		TargetKey: "tmdb:2", Source: "chapters", OutroStart: ptr(500), OutroEnd: ptr(560),
		FetchedAt: fetched,
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveSkipMarker(SkipMarkerRow{
		TargetKey: "tmdb:2", Source: "manual", IntroStart: ptr(12), IntroEnd: ptr(90),
		Confidence: 1, FetchedAt: fetched.Add(time.Hour),
	}); err != nil {
		t.Fatal(err)
	}
	rows, err := st.SkipMarkers("tmdb:2")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("rows = %d, want 2 (upsert must not duplicate)", len(rows))
	}
	bySource := map[string]SkipMarkerRow{}
	for _, r := range rows {
		bySource[r.Source] = r
	}
	if m := bySource["manual"]; m.IntroStart == nil || *m.IntroStart != 12 || *m.IntroEnd != 90 {
		t.Fatalf("manual = %+v", m)
	}
	if c := bySource["chapters"]; c.OutroStart == nil || *c.OutroStart != 500 {
		t.Fatalf("chapters = %+v", c)
	}
	if err := st.DeleteSkipMarker("tmdb:2", "manual"); err != nil {
		t.Fatal(err)
	}
	rows, _ = st.SkipMarkers("tmdb:2")
	if len(rows) != 1 || rows[0].Source != "chapters" {
		t.Fatalf("after delete = %+v", rows)
	}
}

func TestSchemaVersionMatchesConstant(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "skip.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	var v int
	if err := st.DB().QueryRow(`PRAGMA user_version`).Scan(&v); err != nil {
		t.Fatal(err)
	}
	if v != schemaVersion {
		t.Fatalf("user_version = %d, want %d", v, schemaVersion)
	}
}
