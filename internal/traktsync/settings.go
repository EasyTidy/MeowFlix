package traktsync

import (
	"fmt"
	"strconv"
)

// SQLite settings keys for the trakt.sync.* settings (see design §4.4).
const (
	keySyncEnabled         = "trakt.sync.enabled"
	keySyncIntervalMinutes = "trakt.sync.interval_minutes"
	keySyncProgressPolicy  = "trakt.sync.progress_policy"
	keySyncWatchedPolicy   = "trakt.sync.watched_policy"
	keySyncRatingPolicy    = "trakt.sync.rating_policy"
	keySyncAllowReset      = "trakt.sync.allow_reset"
	keySyncSeriesBackfill  = "trakt.sync.series_backfill"
	keySyncRealtimeStatus  = "trakt.sync.realtime_status"
	keySyncEmbyWatch       = "trakt.sync.emby_watch_sync"
)

// DefaultSettings returns the default two-way sync settings from design §4.4.
func DefaultSettings() Settings {
	return Settings{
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
}

func validIntervalMinutes(v int) bool {
	switch v {
	case 0, 5, 15, 30, 60:
		return true
	}
	return false
}

func validProgressPolicy(p ProgressPolicy) bool {
	switch p {
	case ProgressFarthest, ProgressLatest, ProgressLocal, ProgressRemote, ProgressAsk:
		return true
	}
	return false
}

func validWatchedPolicy(p WatchedPolicy) bool {
	switch p {
	case WatchedWins, WatchedLatest, WatchedLocal, WatchedRemote, WatchedAsk:
		return true
	}
	return false
}

func validRatingPolicy(p RatingPolicy) bool {
	switch p {
	case RatingLatest, RatingLocal, RatingRemote, RatingAsk:
		return true
	}
	return false
}

func validBackfillPolicy(p BackfillPolicy) bool {
	switch p {
	case BackfillAsk, BackfillOff, BackfillLocal, BackfillSync:
		return true
	}
	return false
}

// ValidateSettings checks that every field holds a supported value.
func ValidateSettings(s Settings) error {
	if !validIntervalMinutes(s.IntervalMinutes) {
		return fmt.Errorf("trakt sync: unsupported interval_minutes %d (allowed: 0, 5, 15, 30, 60)", s.IntervalMinutes)
	}
	if !validProgressPolicy(s.Progress) {
		return fmt.Errorf("trakt sync: invalid progress_policy %q", s.Progress)
	}
	if !validWatchedPolicy(s.Watched) {
		return fmt.Errorf("trakt sync: invalid watched_policy %q", s.Watched)
	}
	if !validRatingPolicy(s.Rating) {
		return fmt.Errorf("trakt sync: invalid rating_policy %q", s.Rating)
	}
	if !validBackfillPolicy(s.SeriesBackfill) {
		return fmt.Errorf("trakt sync: invalid series_backfill %q", s.SeriesBackfill)
	}
	return nil
}

// ParseSettings parses the trakt.sync.* key/value pairs from the settings
// table. Missing keys fall back to DefaultSettings; unknown or malformed
// values return an error. Other keys in kv are ignored.
func ParseSettings(kv map[string]string) (Settings, error) {
	s := DefaultSettings()
	if kv == nil {
		return s, nil
	}
	if v, ok := kv[keySyncEnabled]; ok {
		b, err := parseStrictBool(keySyncEnabled, v)
		if err != nil {
			return Settings{}, err
		}
		s.Enabled = b
	}
	if v, ok := kv[keySyncIntervalMinutes]; ok {
		n, err := strconv.Atoi(v)
		if err != nil {
			return Settings{}, fmt.Errorf("trakt sync: invalid %s %q: %w", keySyncIntervalMinutes, v, err)
		}
		if !validIntervalMinutes(n) {
			return Settings{}, fmt.Errorf("trakt sync: unsupported %s %d", keySyncIntervalMinutes, n)
		}
		s.IntervalMinutes = n
	}
	if v, ok := kv[keySyncProgressPolicy]; ok {
		p := ProgressPolicy(v)
		if !validProgressPolicy(p) {
			return Settings{}, fmt.Errorf("trakt sync: invalid %s %q", keySyncProgressPolicy, v)
		}
		s.Progress = p
	}
	if v, ok := kv[keySyncWatchedPolicy]; ok {
		p := WatchedPolicy(v)
		if !validWatchedPolicy(p) {
			return Settings{}, fmt.Errorf("trakt sync: invalid %s %q", keySyncWatchedPolicy, v)
		}
		s.Watched = p
	}
	if v, ok := kv[keySyncRatingPolicy]; ok {
		p := RatingPolicy(v)
		if !validRatingPolicy(p) {
			return Settings{}, fmt.Errorf("trakt sync: invalid %s %q", keySyncRatingPolicy, v)
		}
		s.Rating = p
	}
	if v, ok := kv[keySyncAllowReset]; ok {
		b, err := parseStrictBool(keySyncAllowReset, v)
		if err != nil {
			return Settings{}, err
		}
		s.AllowReset = b
	}
	if v, ok := kv[keySyncSeriesBackfill]; ok {
		p := BackfillPolicy(v)
		if !validBackfillPolicy(p) {
			return Settings{}, fmt.Errorf("trakt sync: invalid %s %q", keySyncSeriesBackfill, v)
		}
		s.SeriesBackfill = p
	}
	if v, ok := kv[keySyncRealtimeStatus]; ok {
		b, err := parseStrictBool(keySyncRealtimeStatus, v)
		if err != nil {
			return Settings{}, err
		}
		s.RealtimeStatus = b
	}
	if v, ok := kv[keySyncEmbyWatch]; ok {
		b, err := parseStrictBool(keySyncEmbyWatch, v)
		if err != nil {
			return Settings{}, err
		}
		s.EmbyWatchSync = b
	}
	return s, nil
}

// FormatSettings serializes settings into the trakt.sync.* key/value map.
// Round-tripping through ParseSettings validates the values.
func FormatSettings(s Settings) map[string]string {
	return map[string]string{
		keySyncEnabled:         strconv.FormatBool(s.Enabled),
		keySyncIntervalMinutes: strconv.Itoa(s.IntervalMinutes),
		keySyncProgressPolicy:  string(s.Progress),
		keySyncWatchedPolicy:   string(s.Watched),
		keySyncRatingPolicy:    string(s.Rating),
		keySyncAllowReset:      strconv.FormatBool(s.AllowReset),
		keySyncSeriesBackfill:  string(s.SeriesBackfill),
		keySyncRealtimeStatus:  strconv.FormatBool(s.RealtimeStatus),
		keySyncEmbyWatch:       strconv.FormatBool(s.EmbyWatchSync),
	}
}

func parseStrictBool(key, v string) (bool, error) {
	switch v {
	case "true":
		return true, nil
	case "false":
		return false, nil
	default:
		return false, fmt.Errorf("trakt sync: invalid %s %q (expected true or false)", key, v)
	}
}
