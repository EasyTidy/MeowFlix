package ui

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/EasyTidy/MeowFlix/internal/agent"
	"github.com/EasyTidy/MeowFlix/pkg/scrape"
)

func TestLocalItemsMergeVirtualWatchlogAndMarkMatchedLocal(t *testing.T) {
	s, b := startTest(t)
	b.local = agentLib{items: []scrape.Item{
		{ID: 1, Kind: scrape.KindMovie, Title: "Inside", Year: 2020, TMDBID: 100, Paths: []string{"/m/1.mkv"}},
		{ID: 2, Kind: scrape.KindMovie, Title: "Other", Year: 2021, TMDBID: 200, Paths: []string{"/m/2.mkv"}},
	}}
	b.watchRecs = map[int64]agent.WatchlogRecord{
		1: {ID: 1, Title: "Inside", Year: 2020, Kind: "movie", TMDBID: 100, WatchedAt: "2026-01-01", Venue: "Cinema"},
		2: {ID: 2, Title: "External Only", Year: 2022, Kind: "movie", TMDBID: 300, WatchedAt: "2026-02-02", Venue: "TV"},
		3: {ID: 3, Title: "External Series", Year: 2023, Kind: "series", TMDBID: 400, WatchedAt: "2026-03-03"},
	}
	b.watchLocalMatch = func(tmdbID int64, _ string, _ int, _ string) []int64 {
		if tmdbID == 100 {
			return []int64{1}
		}
		return nil
	}

	code, body := do(t, "GET", s.URL()+"api/local/items?kind=movie&limit=60", "", nil)
	if code != 200 {
		t.Fatalf("local items: %d %s", code, body)
	}
	var resp struct {
		Items []map[string]any `json:"items"`
		Total int              `json:"total"`
	}
	if err := json.Unmarshal([]byte(body), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Total != 3 || len(resp.Items) != 3 {
		t.Fatalf("total=%d items=%d body=%s", resp.Total, len(resp.Items), body)
	}
	// Local matched item carries the watch-log marker.
	byID := map[float64]map[string]any{}
	for _, it := range resp.Items {
		byID[it["id"].(float64)] = it
	}
	inside := byID[1]
	if inside == nil || inside["watched_externally"] != true || inside["external_watch_id"].(float64) != 1 || inside["external_venue"] != "Cinema" {
		t.Fatalf("matched local item = %v", inside)
	}
	if inside["watchlog_only"] == true {
		t.Fatalf("matched local item marked virtual: %v", inside)
	}
	// Unmatched movie watch record appears as a non-playable virtual card
	// with a negative id; the series record belongs to TV only.
	virtual := byID[-2]
	if virtual == nil || virtual["watchlog_only"] != true || virtual["name"] != "External Only" || virtual["type"] != "Movie" {
		t.Fatalf("virtual item = %v (items %v)", virtual, resp.Items)
	}
	if byID[-3] != nil {
		t.Fatalf("series watch record leaked into movie grid: %v", byID[-3])
	}
	// Plain search excludes virtual watch-log cards (no local file to play).
	code, body = do(t, "GET", s.URL()+"api/local/items?kind=movie&search=External", "", nil)
	if code != 200 || strings.Contains(body, `"watchlog_only":true`) {
		t.Fatalf("search returned virtual card: %d %s", code, body)
	}
}

func TestLocalItemDetailShowsWatchedExternally(t *testing.T) {
	s, b := startTest(t)
	b.local = agentLib{items: []scrape.Item{
		{ID: 1, Kind: scrape.KindMovie, Title: "Inside", Year: 2020, TMDBID: 100, Paths: []string{"/m/1.mkv"}},
	}}
	b.watchRecs = map[int64]agent.WatchlogRecord{
		1: {ID: 9, Title: "Inside", Year: 2020, Kind: "movie", TMDBID: 100, WatchedAt: "2026-01-01", Venue: "Cinema"},
	}
	code, body := do(t, "GET", s.URL()+"api/local/item/1", "", nil)
	if code != 200 {
		t.Fatalf("detail: %d %s", code, body)
	}
	var doc struct {
		Item localItem `json:"item"`
	}
	if err := json.Unmarshal([]byte(body), &doc); err != nil {
		t.Fatal(err)
	}
	if !doc.Item.WatchedExternally || doc.Item.ExternalWatchID != 9 || doc.Item.ExternalWatchedAt != "2026-01-01" || doc.Item.ExternalVenue != "Cinema" {
		t.Fatalf("detail watch log fields = %+v", doc.Item)
	}
}

func TestWatchlogListLocalMatchesPassesTitleYear(t *testing.T) {
	s, b := startTest(t)
	b.watchRecs = map[int64]agent.WatchlogRecord{
		1: {ID: 1, Title: "Inside", Year: 2020, Kind: "movie", WatchedAt: "2026-01-01"},
	}
	var gotTitle string
	var gotYear int
	var gotKind string
	b.watchLocalMatch = func(_ int64, title string, year int, kind string) []int64 {
		gotTitle, gotYear, gotKind = title, year, kind
		return []int64{42}
	}
	code, body := do(t, "GET", s.URL()+"api/external-watches", "", nil)
	if code != 200 || !strings.Contains(body, `"local_matches":[42]`) {
		t.Fatalf("watchlog list: %d %s", code, body)
	}
	if gotTitle != "Inside" || gotYear != 2020 || gotKind != "movie" {
		t.Fatalf("match lookup args = %q %d %q", gotTitle, gotYear, gotKind)
	}
}
