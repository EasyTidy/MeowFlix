package traktsync

import (
	"reflect"
	"testing"
)

func TestSettingsDefaultsAndRoundTrip(t *testing.T) {
	wantDefault := Settings{
		Enabled:         true,
		IntervalMinutes: 15,
		Progress:        ProgressFarthest,
		Watched:         WatchedWins,
		Rating:          RatingLatest,
		AllowReset:      true,
		SeriesBackfill:  BackfillAsk,
		RealtimeStatus:  true,
		EmbyWatchSync:   false,
	}
	if got := DefaultSettings(); got != wantDefault {
		t.Fatalf("DefaultSettings() = %+v, want %+v", got, wantDefault)
	}

	wantMap := map[string]string{
		"trakt.sync.enabled":          "true",
		"trakt.sync.interval_minutes": "15",
		"trakt.sync.progress_policy":  "farthest",
		"trakt.sync.watched_policy":   "watched_wins",
		"trakt.sync.rating_policy":    "latest",
		"trakt.sync.allow_reset":      "true",
		"trakt.sync.series_backfill":  "ask",
		"trakt.sync.realtime_status":  "true",
		"trakt.sync.emby_watch_sync":  "false",
	}
	if got := FormatSettings(wantDefault); !reflect.DeepEqual(got, wantMap) {
		t.Fatalf("FormatSettings(default) = %v, want %v", got, wantMap)
	}

	t.Run("missing keys use defaults", func(t *testing.T) {
		for _, kv := range []map[string]string{nil, {}} {
			got, err := ParseSettings(kv)
			if err != nil {
				t.Fatalf("ParseSettings(%v) error: %v", kv, err)
			}
			if got != wantDefault {
				t.Fatalf("ParseSettings(%v) = %+v, want %+v", kv, got, wantDefault)
			}
		}
	})

	t.Run("partial override", func(t *testing.T) {
		kv := map[string]string{
			"trakt.sync.enabled":          "false",
			"trakt.sync.interval_minutes": "30",
			"trakt.sync.progress_policy":  "latest",
			"trakt.sync.watched_policy":   "remote",
			"trakt.sync.rating_policy":    "ask",
			"trakt.sync.allow_reset":      "false",
			"trakt.sync.series_backfill":  "sync",
			"trakt.sync.realtime_status":  "false",
			"trakt.sync.emby_watch_sync":  "true",
		}
		got, err := ParseSettings(kv)
		if err != nil {
			t.Fatalf("ParseSettings error: %v", err)
		}
		want := Settings{
			Enabled:         false,
			IntervalMinutes: 30,
			Progress:        ProgressLatest,
			Watched:         WatchedRemote,
			Rating:          RatingAsk,
			AllowReset:      false,
			SeriesBackfill:  BackfillSync,
			RealtimeStatus:  false,
			EmbyWatchSync:   true,
		}
		if got != want {
			t.Fatalf("ParseSettings = %+v, want %+v", got, want)
		}
	})

	t.Run("valid values round trip", func(t *testing.T) {
		tests := []Settings{
			wantDefault,
			{
				Enabled:         false,
				IntervalMinutes: 0,
				Progress:        ProgressLatest,
				Watched:         WatchedLatest,
				Rating:          RatingLocal,
				AllowReset:      false,
				SeriesBackfill:  BackfillOff,
			},
			{
				Enabled:         true,
				IntervalMinutes: 5,
				Progress:        ProgressLocal,
				Watched:         WatchedLocal,
				Rating:          RatingRemote,
				AllowReset:      true,
				SeriesBackfill:  BackfillLocal,
			},
			{
				Enabled:         true,
				IntervalMinutes: 30,
				Progress:        ProgressRemote,
				Watched:         WatchedRemote,
				Rating:          RatingAsk,
				AllowReset:      false,
				SeriesBackfill:  BackfillSync,
			},
			{
				Enabled:         false,
				IntervalMinutes: 60,
				Progress:        ProgressAsk,
				Watched:         WatchedAsk,
				Rating:          RatingLatest,
				AllowReset:      true,
				SeriesBackfill:  BackfillAsk,
				RealtimeStatus:  true,
				EmbyWatchSync:   true,
			},
		}
		for _, s := range tests {
			if err := ValidateSettings(s); err != nil {
				t.Fatalf("ValidateSettings(%+v): %v", s, err)
			}
			got, err := ParseSettings(FormatSettings(s))
			if err != nil {
				t.Fatalf("ParseSettings(FormatSettings(%+v)): %v", s, err)
			}
			if got != s {
				t.Fatalf("round trip = %+v, want %+v", got, s)
			}
		}
	})

	t.Run("invalid values error", func(t *testing.T) {
		tests := []struct {
			name string
			kv   map[string]string
		}{
			{"invalid enabled", map[string]string{"trakt.sync.enabled": "maybe"}},
			{"empty enabled", map[string]string{"trakt.sync.enabled": ""}},
			{"invalid interval text", map[string]string{"trakt.sync.interval_minutes": "abc"}},
			{"unsupported interval", map[string]string{"trakt.sync.interval_minutes": "7"}},
			{"negative interval", map[string]string{"trakt.sync.interval_minutes": "-1"}},
			{"empty interval", map[string]string{"trakt.sync.interval_minutes": ""}},
			{"invalid progress", map[string]string{"trakt.sync.progress_policy": "watched_wins"}},
			{"invalid watched", map[string]string{"trakt.sync.watched_policy": "farthest"}},
			{"invalid rating", map[string]string{"trakt.sync.rating_policy": "watched_wins"}},
			{"invalid allow_reset", map[string]string{"trakt.sync.allow_reset": "yes"}},
			{"invalid backfill", map[string]string{"trakt.sync.series_backfill": "latest"}},
			{"invalid emby watch sync", map[string]string{"trakt.sync.emby_watch_sync": "yes"}},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				if _, err := ParseSettings(tt.kv); err == nil {
					t.Fatalf("ParseSettings(%v) expected error, got nil", tt.kv)
				}
			})
		}
	})

	t.Run("ValidateSettings rejects invalid", func(t *testing.T) {
		bad := []Settings{
			func() Settings { s := wantDefault; s.IntervalMinutes = 7; return s }(),
			func() Settings { s := wantDefault; s.Progress = "bogus"; return s }(),
			func() Settings { s := wantDefault; s.Watched = "bogus"; return s }(),
			func() Settings { s := wantDefault; s.Rating = "bogus"; return s }(),
			func() Settings { s := wantDefault; s.SeriesBackfill = "bogus"; return s }(),
		}
		for _, s := range bad {
			if err := ValidateSettings(s); err == nil {
				t.Fatalf("ValidateSettings(%+v) expected error, got nil", s)
			}
		}
	})
}

func TestEntityNames(t *testing.T) {
	if got := MovieEntity(550); got != "movie:550" {
		t.Fatalf("MovieEntity(550) = %q", got)
	}
	if got := EpisodeEntity(1396, 1, 2); got != "episode:1396:1:2" {
		t.Fatalf("EpisodeEntity = %q", got)
	}
}
