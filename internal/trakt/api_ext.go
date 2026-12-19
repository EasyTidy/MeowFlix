package trakt

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// ActivityStamps are the per-type activity timestamps from
// /sync/last_activities. Missing fields stay zero.
//
// Trakt's playback activity field is "paused_at" (the same name used by
// /sync/playback); older saved cursors and some responses used "playback_at".
// UnmarshalJSON accepts both, preferring "paused_at" when both are present.
type ActivityStamps struct {
	WatchedAt  time.Time `json:"watched_at"`
	PlaybackAt time.Time `json:"playback_at"`
	RatedAt    time.Time `json:"rated_at"`
}

func (a *ActivityStamps) UnmarshalJSON(data []byte) error {
	var raw struct {
		WatchedAt  time.Time `json:"watched_at"`
		PausedAt   time.Time `json:"paused_at"`
		PlaybackAt time.Time `json:"playback_at"`
		RatedAt    time.Time `json:"rated_at"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	a.WatchedAt = raw.WatchedAt
	a.RatedAt = raw.RatedAt
	if !raw.PausedAt.IsZero() {
		a.PlaybackAt = raw.PausedAt
	} else {
		a.PlaybackAt = raw.PlaybackAt
	}
	return nil
}

// LastActivities is the response of /sync/last_activities.
type LastActivities struct {
	All      time.Time      `json:"all"`
	Movies   ActivityStamps `json:"movies"`
	Episodes ActivityStamps `json:"episodes"`
	Shows    ActivityStamps `json:"shows"`
}

// HistoryEvent is one watched entry returned by /sync/history, including its
// action so callers can distinguish scrobbles from explicit watches.
type HistoryEvent struct {
	Type      string // movie | episode
	PlayedAt  time.Time
	Action    string
	MovieTMDB int64
	ShowTMDB  int64
	Season    int
	Episode   int
}

// PlaybackEntry is one paused playback item from /sync/playback.
type PlaybackEntry struct {
	ID        int64
	Type      string
	Progress  float64
	PausedAt  time.Time
	MovieTMDB int64
	ShowTMDB  int64
	Season    int
	Episode   int
}

// RatingUpdate identifies a movie or episode to rate (or unrate) on Trakt.
// Rating is 1..10 and only sent by SetRatings.
type RatingUpdate struct {
	MovieTMDB int64
	ShowTMDB  int64
	Season    int
	Episode   int
	Rating    int // 1..10
}

// LastActivities fetches the user's latest activity timestamps.
func (c *Client) LastActivities(ctx context.Context) (*LastActivities, error) {
	status, data, header, err := c.sendFull(ctx, http.MethodGet, "/sync/last_activities", nil, true)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, apiErrorH(status, data, header)
	}
	var la LastActivities
	if err := json.Unmarshal(data, &la); err != nil {
		return nil, fmt.Errorf("trakt: decode last activities: %w", err)
	}
	return &la, nil
}

// HistorySince returns one page of watched history, optionally starting at
// startAt (UTC). Unlike History it keeps the action and returns the total
// page count from the X-Pagination-Page-Count header.
func (c *Client) HistorySince(ctx context.Context, page, limit int, startAt time.Time) (events []HistoryEvent, totalPages int, err error) {
	data, totalPages, err := c.getPaged(ctx, historySincePath(page, limit, startAt))
	if err != nil {
		return nil, 0, err
	}
	var raw []struct {
		WatchedAt time.Time    `json:"watched_at"`
		PlayedAt  time.Time    `json:"played_at"`
		Action    string       `json:"action"`
		Type      string       `json:"type"`
		Movie     *syncMedia   `json:"movie"`
		Show      *syncMedia   `json:"show"`
		Episode   *syncEpisode `json:"episode"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, 0, fmt.Errorf("trakt: decode history: %w", err)
	}
	events = make([]HistoryEvent, 0, len(raw))
	for _, e := range raw {
		ev := HistoryEvent{Type: e.Type, PlayedAt: e.WatchedAt, Action: e.Action}
		if ev.PlayedAt.IsZero() {
			ev.PlayedAt = e.PlayedAt
		}
		if e.Movie != nil {
			ev.MovieTMDB = e.Movie.IDs.TMDB
		}
		if e.Show != nil {
			ev.ShowTMDB = e.Show.IDs.TMDB
		}
		if e.Episode != nil {
			ev.Season, ev.Episode = e.Episode.Season, e.Episode.Number
		}
		events = append(events, ev)
	}
	return events, totalPages, nil
}

// historySincePath builds the paged /sync/history path with a start_at filter.
// page/limit follow syncPage's clamping rules; the UTC RFC3339 timestamp is
// appended verbatim (its characters are valid in a query string).
func historySincePath(page, limit int, startAt time.Time) string {
	if page < 1 {
		page = 1
	}
	if limit <= 0 || limit > 100 {
		limit = 100
	}
	p := "/sync/history?page=" + strconv.Itoa(page) + "&limit=" + strconv.Itoa(limit)
	if !startAt.IsZero() {
		p += "&start_at=" + startAt.UTC().Format(time.RFC3339)
	}
	return p
}

// Playback returns one page of the user's paused playback items.
func (c *Client) Playback(ctx context.Context, page, limit int) (entries []PlaybackEntry, totalPages int, err error) {
	data, totalPages, err := c.getPaged(ctx, syncPage("/sync/playback", page, limit))
	if err != nil {
		return nil, 0, err
	}
	var raw []struct {
		ID       int64        `json:"id"`
		Type     string       `json:"type"`
		Progress float64      `json:"progress"`
		PausedAt time.Time    `json:"paused_at"`
		Movie    *syncMedia   `json:"movie"`
		Show     *syncMedia   `json:"show"`
		Episode  *syncEpisode `json:"episode"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, 0, fmt.Errorf("trakt: decode playback: %w", err)
	}
	entries = make([]PlaybackEntry, 0, len(raw))
	for _, e := range raw {
		entry := PlaybackEntry{
			ID:       e.ID,
			Type:     e.Type,
			Progress: e.Progress,
			PausedAt: e.PausedAt,
		}
		if e.Movie != nil {
			entry.MovieTMDB = e.Movie.IDs.TMDB
		}
		if e.Show != nil {
			entry.ShowTMDB = e.Show.IDs.TMDB
		}
		if e.Episode != nil {
			entry.Season, entry.Episode = e.Episode.Season, e.Episode.Number
		}
		entries = append(entries, entry)
	}
	return entries, totalPages, nil
}

// DeletePlayback removes a paused playback item. Trakt answers 204; a 404 is
// returned as an error so callers can tell the item was already gone.
func (c *Client) DeletePlayback(ctx context.Context, id int64) error {
	status, data, header, err := c.sendFull(ctx, http.MethodDelete, "/sync/playback/"+strconv.FormatInt(id, 10), nil, true)
	if err != nil {
		return err
	}
	if status < 200 || status >= 300 {
		return apiErrorH(status, data, header)
	}
	return nil
}

// SetRatings adds or updates movie/episode ratings (1..10).
func (c *Client) SetRatings(ctx context.Context, updates []RatingUpdate) error {
	return c.ratings(ctx, "/sync/ratings", updates, true)
}

// RemoveRatings removes movie/episode ratings. The request targets the same
// entities as SetRatings but omits the rating value.
func (c *Client) RemoveRatings(ctx context.Context, targets []RatingUpdate) error {
	return c.ratings(ctx, "/sync/ratings/remove", targets, false)
}

func (c *Client) ratings(ctx context.Context, path string, updates []RatingUpdate, withRating bool) error {
	body := ratingsBody(updates, withRating)
	if len(body) == 0 {
		return nil
	}
	status, data, header, err := c.sendFull(ctx, http.MethodPost, path, body, true)
	if err != nil {
		return err
	}
	if status < 200 || status >= 300 {
		return apiErrorH(status, data, header)
	}
	return nil
}

func ratingsBody(updates []RatingUpdate, withRating bool) map[string]any {
	var movies, episodes []any
	for _, u := range updates {
		switch {
		case u.MovieTMDB > 0:
			obj := map[string]any{"ids": map[string]any{"tmdb": u.MovieTMDB}}
			if withRating {
				obj["rating"] = u.Rating
			}
			movies = append(movies, obj)
		case u.ShowTMDB > 0:
			obj := map[string]any{
				"show":    map[string]any{"ids": map[string]any{"tmdb": u.ShowTMDB}},
				"episode": map[string]any{"season": u.Season, "number": u.Episode},
			}
			if withRating {
				obj["rating"] = u.Rating
			}
			episodes = append(episodes, obj)
		}
	}
	out := map[string]any{}
	if len(movies) > 0 {
		out["movies"] = movies
	}
	if len(episodes) > 0 {
		out["episodes"] = episodes
	}
	return out
}

func (c *Client) getPaged(ctx context.Context, path string) ([]byte, int, error) {
	status, data, header, err := c.sendFull(ctx, http.MethodGet, path, nil, true)
	if err != nil {
		return nil, 0, err
	}
	if status < 200 || status >= 300 {
		return nil, 0, apiErrorH(status, data, header)
	}
	return data, pageCount(header), nil
}

// pageCount reads X-Pagination-Page-Count. It returns 0 when the header is
// missing or invalid so callers never mistreat the first page as the last;
// callers paginate until a short/empty page.
func pageCount(header http.Header) int {
	if n, err := strconv.Atoi(strings.TrimSpace(header.Get("X-Pagination-Page-Count"))); err == nil && n > 0 {
		return n
	}
	return 0
}
