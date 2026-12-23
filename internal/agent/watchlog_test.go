package agent

import (
	"strings"
	"testing"
)

func TestParseWatchlogInputValidation(t *testing.T) {
	ok, err := ParseWatchlogInput(WatchlogInput{
		Title: "  Dune  ", WatchedAt: "2026-12-01", VenueKind: "cinema", Rating: 8.5,
	})
	if err != nil {
		t.Fatalf("valid input: %v", err)
	}
	if ok.Title != "Dune" || ok.Kind != "movie" {
		t.Fatalf("normalized = %+v", ok)
	}

	cases := []struct {
		name string
		in   WatchlogInput
		want string
	}{
		{"title", WatchlogInput{Title: "  "}, "title is required"},
		{"rating high", WatchlogInput{Title: "X", Rating: 11}, "rating"},
		{"rating low", WatchlogInput{Title: "X", Rating: -1}, "rating"},
		{"date", WatchlogInput{Title: "X", WatchedAt: "2026/1/1"}, "watched_at"},
		{"venue", WatchlogInput{Title: "X", VenueKind: "theater"}, "venue_kind"},
		{"kind", WatchlogInput{Title: "X", Kind: "documentary"}, "kind"},
		{"year", WatchlogInput{Title: "X", Year: -2}, "year"},
	}
	for _, tc := range cases {
		_, err := ParseWatchlogInput(tc.in)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("%s: err = %v, want message containing %q", tc.name, err, tc.want)
		}
	}
}

func TestParseWatchlogPatchValidation(t *testing.T) {
	bad := []WatchlogPatch{
		{Title: ptr("   ")},
		{Rating: fptr(10.5)},
		{WatchedAt: ptr("2026-1-1")},
		{VenueKind: ptr("cinema2")},
		{MatchState: ptr("weird")},
	}
	for i, p := range bad {
		if _, err := ParseWatchlogPatch(p); err == nil {
			t.Fatalf("patch %d (%+v) should fail", i, p)
		}
	}
	empty := ""
	ok, err := ParseWatchlogPatch(WatchlogPatch{WatchedAt: &empty, VenueKind: ptr(" TV ")})
	if err != nil || ok.WatchedAt == nil || *ok.WatchedAt != "" || *ok.VenueKind != "tv" {
		t.Fatalf("valid empty watched_at: %+v %v", ok, err)
	}
}

func ptr(s string) *string    { return &s }
func fptr(f float64) *float64 { return &f }
