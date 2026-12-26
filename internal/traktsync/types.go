// Package traktsync implements the two-way synchronization between the local
// MeowFlix library and Trakt: settings, conflict resolution, and the sync
// engine. The merge helpers in this package are pure functions with no IO.
package traktsync

import (
	"strconv"
)

// ProgressPolicy controls how conflicting playback progress values are merged.
type ProgressPolicy string

const (
	ProgressFarthest ProgressPolicy = "farthest"
	ProgressLatest   ProgressPolicy = "latest"
	ProgressLocal    ProgressPolicy = "local"
	ProgressRemote   ProgressPolicy = "remote"
	ProgressAsk      ProgressPolicy = "ask"
)

// WatchedPolicy controls how conflicting watched states are merged.
type WatchedPolicy string

const (
	WatchedWins   WatchedPolicy = "watched_wins"
	WatchedLatest WatchedPolicy = "latest"
	WatchedLocal  WatchedPolicy = "local"
	WatchedRemote WatchedPolicy = "remote"
	WatchedAsk    WatchedPolicy = "ask"
)

// RatingPolicy controls how conflicting personal ratings are merged.
type RatingPolicy string

const (
	RatingLatest RatingPolicy = "latest"
	RatingLocal  RatingPolicy = "local"
	RatingRemote RatingPolicy = "remote"
	RatingAsk    RatingPolicy = "ask"
)

// BackfillPolicy controls how earlier unwatched episodes are handled when a
// later episode is marked watched.
type BackfillPolicy string

const (
	BackfillAsk   BackfillPolicy = "ask"
	BackfillOff   BackfillPolicy = "off"
	BackfillLocal BackfillPolicy = "local"
	BackfillSync  BackfillPolicy = "sync"
)

// Settings holds the user-configurable Trakt two-way sync settings
// (stored under the trakt.sync.* keys).
type Settings struct {
	Enabled         bool           `json:"enabled"`
	IntervalMinutes int            `json:"interval_minutes"`
	Progress        ProgressPolicy `json:"progress_policy"`
	Watched         WatchedPolicy  `json:"watched_policy"`
	Rating          RatingPolicy   `json:"rating_policy"`
	AllowReset      bool           `json:"allow_reset"`
	SeriesBackfill  BackfillPolicy `json:"series_backfill"`
	// RealtimeStatus publishes a best-effort Trakt Check-in while local
	// playback is active (watching-now only; no progress is written).
	RealtimeStatus bool `json:"realtime_status"`
	// EmbyWatchSync pushes Emby library watch progress/history recorded by
	// MeowFlix one-way to Trakt. Default off because an Emby-side Trakt plugin
	// would double-report.
	EmbyWatchSync bool `json:"emby_watch_sync"`
}

// Baseline is the last synchronized state of one entity.
//
// WatchedAt is the time of the watched event that established Watched=true
// (0 when Watched is false); it lets Merge detect a newer remote watch/rewatch
// event even when the boolean value did not change.
type Baseline struct {
	Watched   bool
	WatchedAt int64
	Progress  float64 // 0..100 completion percentage
	Rating    int     // 1..10; 0 means unrated
}

// RemoteState is the current snapshot of one entity on Trakt.
type RemoteState struct {
	Watched    bool
	WatchedAt  int64
	Progress   float64 // 0..100 completion percentage; 0 = no playback progress
	ProgressAt int64
	Rating     int // 1..10; 0 means unrated
	RatedAt    int64
}

// LocalApply describes the changes the engine must apply to local storage.
// A nil pointer means "leave unchanged"; a non-nil pointer carries the new
// value. ClearProgress removes the local playback progress. The *At fields
// are the change timestamps for the corresponding values.
type LocalApply struct {
	Watched          *bool
	WatchedAt        int64
	ClearProgress    bool
	ProgressPercent  *float64
	ProgressAt       int64
	Rating           *int
	RatingAt         int64
	LocalOnlyWatched *bool
}

// PushOp is one write that must be sent to Trakt.
// Field is "watched", "progress" or "rating"; Op is "set", "clear" or
// "reset_progress". Value is the watched flag (0/1), progress percentage, or
// rating (0 = clear).
type PushOp struct {
	Field string
	Op    string
	Value float64
}

// Conflict records a both-sides-changed field. Resolution is "pending" for
// the ask policy, or "auto:<policy>" when the policy resolved it
// automatically. LocalValue/RemoteValue are canonical strings: "true"/"false"
// for watched, a decimal percentage for progress (e.g. "5", "10") and an
// integer for rating (e.g. "8", "0").
type Conflict struct {
	ID            int64  `json:"id"`
	Entity        string `json:"entity"`
	Field         string `json:"field"`
	LocalValue    string `json:"local_value"`
	RemoteValue   string `json:"remote_value"`
	LocalAt       int64  `json:"local_at"`
	RemoteAt      int64  `json:"remote_at"`
	Resolution    string `json:"resolution"`
	ResolvedValue string `json:"resolved_value"`
	CreatedAt     int64  `json:"created_at"`
	ResolvedAt    int64  `json:"resolved_at"`
}

// Decision is the pure merge result for one entity.
//
// Local holds the changes to apply locally, Push the operations to send to
// Trakt, Conflict the first pending conflict (or first conflict when none is
// pending) for compatibility, Conflicts every conflict in field order
// (watched, progress, rating; both pending and auto-resolved), and Baseline
// the baseline to persist after the decision is applied/pushed.
type Decision struct {
	Local     LocalApply
	Push      []PushOp
	Conflict  *Conflict
	Conflicts []Conflict
	Baseline  Baseline
}

// MovieEntity returns the sync entity key of a movie ("movie:<tmdb>").
func MovieEntity(tmdb int64) string {
	return "movie:" + strconv.FormatInt(tmdb, 10)
}

// EpisodeEntity returns the sync entity key of a single episode
// ("episode:<show_tmdb>:<season>:<episode>").
func EpisodeEntity(show int64, s, e int) string {
	return "episode:" + strconv.FormatInt(show, 10) + ":" + strconv.Itoa(s) + ":" + strconv.Itoa(e)
}
