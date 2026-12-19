//go:build traktlive

package trakt

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestLiveProbe inspects the real Trakt API contract with a user's token.
//
//	go test ./internal/trakt -tags traktlive -run TestLiveProbe -v
//
// Required: TRAKT_CLIENT_ID, TRAKT_ACCESS_TOKEN. Optional: TRAKT_CLIENT_SECRET.
// Read-only GET probes always run; POST/DELETE probes only run when
// TRAKT_LIVE_WRITE=1 and TRAKT_LIVE_MOVIE_TMDB names a disposable test movie.
func TestLiveProbe(t *testing.T) {
	runLiveProbe(t)
}

func runLiveProbe(t *testing.T) {
	t.Helper()
	clientID := strings.TrimSpace(os.Getenv("TRAKT_CLIENT_ID"))
	token := strings.TrimSpace(os.Getenv("TRAKT_ACCESS_TOKEN"))
	if clientID == "" || token == "" {
		t.Skip("set TRAKT_CLIENT_ID and TRAKT_ACCESS_TOKEN to run the live Trakt probe")
	}
	c := New(clientID, strings.TrimSpace(os.Getenv("TRAKT_CLIENT_SECRET")), Tokens{
		AccessToken: token,
		// Far-future expiry keeps ensureToken from trying to refresh.
		ExpiresAt: time.Now().Add(24 * time.Hour),
	}, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	get := func(name, path string) (int, []byte) {
		status, data, err := c.send(ctx, http.MethodGet, path, nil, true)
		if err != nil {
			t.Logf("%s: GET %s error: %v", name, path, err)
			return 0, nil
		}
		t.Logf("%s: GET %s -> HTTP %d fields=%s", name, path, status, jsonFieldPathsString(data))
		return status, data
	}

	_, activitiesBefore := get("last_activities/before", "/sync/last_activities")
	get("playback", "/sync/playback?limit=5")
	get("history", "/sync/history?limit=5")
	weekAgo := time.Now().UTC().AddDate(0, 0, -7).Format(time.RFC3339)
	get("history_start_at", "/sync/history?limit=5&start_at="+weekAgo)
	get("ratings", "/sync/ratings?limit=5")
	get("settings", "/users/settings")

	if os.Getenv("TRAKT_LIVE_WRITE") != "1" {
		t.Log("TRAKT_LIVE_WRITE!=1: skipping write probes")
		return
	}
	tmdb, err := strconv.ParseInt(strings.TrimSpace(os.Getenv("TRAKT_LIVE_MOVIE_TMDB")), 10, 64)
	if err != nil || tmdb <= 0 {
		t.Log("set TRAKT_LIVE_MOVIE_TMDB to a disposable movie TMDB id to run write probes")
		return
	}

	post := func(name, path string, body any) {
		status, data, err := c.send(ctx, http.MethodPost, path, body, true)
		if err != nil {
			t.Logf("%s: POST %s error: %v", name, path, err)
			return
		}
		t.Logf("%s: POST %s -> HTTP %d fields=%s body=%s", name, path, status, jsonFieldPathsString(data), truncate(string(data), 300))
	}

	// Probe 1: can progress be written directly through /sync/playback?
	post("playback_direct_write", "/sync/playback", map[string]any{
		"movie":    map[string]any{"ids": map[string]any{"tmdb": tmdb}},
		"progress": 12.3,
	})
	// Probe 2: does /scrobble/pause store arbitrary progress without marking watched?
	post("scrobble_pause", "/scrobble/pause", map[string]any{
		"movie":    map[string]any{"ids": map[string]any{"tmdb": tmdb}},
		"progress": 12.3,
	})
	get("playback/after_write", "/sync/playback?limit=5")
	get("history/after_pause", "/sync/history?limit=5")

	// Probe 3: DELETE /sync/playback/{id} for the just-written item.
	if entries, _, err := c.Playback(ctx, 1, 10); err != nil {
		t.Logf("playback lookup error: %v", err)
	} else {
		deleted := false
		for _, e := range entries {
			if e.MovieTMDB == tmdb {
				t.Logf("found playback id=%d progress=%.2f paused_at=%s", e.ID, e.Progress, e.PausedAt.Format(time.RFC3339))
				if err := c.DeletePlayback(ctx, e.ID); err != nil {
					t.Logf("DeletePlayback(%d) error: %v", e.ID, err)
				} else {
					t.Logf("DeletePlayback(%d) ok", e.ID)
					deleted = true
				}
				break
			}
		}
		if !deleted {
			t.Logf("no playback entry found for movie tmdb=%d", tmdb)
		}
	}

	// Probe 4: check-in sets watching-now without writing playback progress;
	// DELETE /checkin cancels it before Trakt's runtime auto-watch timer.
	post("checkin", "/checkin", map[string]any{
		"movie": map[string]any{"ids": map[string]any{"tmdb": tmdb}},
	})
	get("playback/after_checkin", "/sync/playback?limit=5")
	if err := c.DeleteCheckin(ctx); err != nil {
		t.Logf("DeleteCheckin error: %v", err)
	} else {
		t.Log("DeleteCheckin ok")
	}

	_, activitiesAfter := get("last_activities/after", "/sync/last_activities")
	if len(activitiesBefore) > 0 || len(activitiesAfter) > 0 {
		t.Logf("last_activities before=%s after=%s", truncate(string(activitiesBefore), 500), truncate(string(activitiesAfter), 500))
	}
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n] + "..."
	}
	return strings.TrimSpace(s)
}

// jsonFieldPathsString prints sorted dotted JSON field paths from data (the
// first element of arrays is sampled). It never prints field values.
func jsonFieldPathsString(data []byte) string {
	var v any
	if err := json.Unmarshal(data, &v); err != nil {
		return "<non-json>"
	}
	paths := map[string]struct{}{}
	collectJSONPaths(v, "", paths)
	out := make([]string, 0, len(paths))
	for p := range paths {
		out = append(out, p)
	}
	sort.Strings(out)
	return strings.Join(out, ", ")
}

func collectJSONPaths(v any, prefix string, out map[string]struct{}) {
	switch x := v.(type) {
	case map[string]any:
		for k, child := range x {
			p := k
			if prefix != "" {
				p = prefix + "." + k
			}
			out[p] = struct{}{}
			collectJSONPaths(child, p, out)
		}
	case []any:
		if len(x) > 0 {
			collectJSONPaths(x[0], prefix+"[]", out)
		}
	}
}
