package trakt

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

func newTestClient(base string) *Client {
	c := New("cid", "csecret", Tokens{AccessToken: "at", ExpiresAt: time.Now().Add(time.Hour)}, nil)
	c.SetBase(base)
	return c
}

func TestLastActivitiesParsesTimestamps(t *testing.T) {
	var mu sync.Mutex
	var gotPath, gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		gotPath, gotAuth = r.URL.Path, r.Header.Get("Authorization")
		mu.Unlock()
		if r.Method != http.MethodGet {
			t.Errorf("method = %s", r.Method)
		}
		w.Write([]byte(`{
			"all":"2026-12-19T00:00:00.000Z",
			"movies":{"watched_at":"2026-12-18T01:00:00.000Z","paused_at":"2026-12-18T02:00:00.000Z","playback_at":"2026-12-18T08:00:00.000Z","rated_at":"2026-12-18T03:00:00.000Z"},
			"episodes":{"watched_at":"2026-12-18T04:00:00.000Z","playback_at":"2026-12-18T05:00:00.000Z","rated_at":"2026-12-18T06:00:00.000Z"},
			"shows":{"rated_at":"2026-12-18T07:00:00.000Z"}
		}`))
	}))
	defer srv.Close()

	c := newTestClient(srv.URL)
	la, err := c.LastActivities(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := func(y int, mo time.Month, d, h int) time.Time {
		return time.Date(y, mo, d, h, 0, 0, 0, time.UTC)
	}
	if !la.All.Equal(want(2026, 12, 19, 0)) {
		t.Errorf("All = %v", la.All)
	}
	if !la.Movies.WatchedAt.Equal(want(2026, 12, 18, 1)) ||
		!la.Movies.PlaybackAt.Equal(want(2026, 12, 18, 2)) ||
		!la.Movies.RatedAt.Equal(want(2026, 12, 18, 3)) {
		t.Errorf("Movies = %+v", la.Movies)
	}
	if !la.Episodes.WatchedAt.Equal(want(2026, 12, 18, 4)) ||
		!la.Episodes.PlaybackAt.Equal(want(2026, 12, 18, 5)) ||
		!la.Episodes.RatedAt.Equal(want(2026, 12, 18, 6)) {
		t.Errorf("Episodes = %+v", la.Episodes)
	}
	if !la.Shows.RatedAt.Equal(want(2026, 12, 18, 7)) {
		t.Errorf("Shows = %+v", la.Shows)
	}
	if !la.Shows.WatchedAt.IsZero() || !la.Shows.PlaybackAt.IsZero() {
		t.Errorf("missing show stamps must stay zero: %+v", la.Shows)
	}
	mu.Lock()
	defer mu.Unlock()
	if gotPath != "/sync/last_activities" {
		t.Errorf("path = %q", gotPath)
	}
	if gotAuth != "Bearer at" {
		t.Errorf("authorization = %q", gotAuth)
	}
}

func TestHistoryPagedWithStartAt(t *testing.T) {
	var mu sync.Mutex
	var gotQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		gotQuery = r.URL.RawQuery
		mu.Unlock()
		if r.URL.Path != "/sync/history" {
			t.Errorf("path = %q", r.URL.Path)
		}
		w.Header().Set("X-Pagination-Page-Count", "3")
		w.Write([]byte(`[
			{"watched_at":"2026-12-19T01:02:03.000Z","action":"scrobble","type":"movie",
			 "movie":{"title":"Inception","year":2010,"ids":{"tmdb":27205}}},
			{"watched_at":"2026-12-19T02:03:04.000Z","action":"watch","type":"episode",
			 "show":{"title":"Severance","ids":{"tmdb":95396}},
			 "episode":{"season":2,"number":5}}
		]`))
	}))
	defer srv.Close()

	c := newTestClient(srv.URL)
	startAt := time.Date(2026, 12, 19, 0, 0, 0, 0, time.UTC)
	events, totalPages, err := c.HistorySince(context.Background(), 1, 100, startAt)
	if err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	q := gotQuery
	mu.Unlock()
	if q != "page=1&limit=100&start_at=2026-12-19T00:00:00Z" {
		t.Errorf("query = %q", q)
	}
	if totalPages != 3 {
		t.Errorf("totalPages = %d, want 3", totalPages)
	}
	if len(events) != 2 {
		t.Fatalf("events = %+v", events)
	}
	m := events[0]
	if m.Type != "movie" || m.Action != "scrobble" || m.MovieTMDB != 27205 || m.ShowTMDB != 0 ||
		m.Season != 0 || m.Episode != 0 || !m.PlayedAt.Equal(time.Date(2026, 12, 19, 1, 2, 3, 0, time.UTC)) {
		t.Errorf("movie event = %+v", m)
	}
	ep := events[1]
	if ep.Type != "episode" || ep.Action != "watch" || ep.ShowTMDB != 95396 || ep.MovieTMDB != 0 ||
		ep.Season != 2 || ep.Episode != 5 || !ep.PlayedAt.Equal(time.Date(2026, 12, 19, 2, 3, 4, 0, time.UTC)) {
		t.Errorf("episode event = %+v", ep)
	}
}

func TestPlaybackPaged(t *testing.T) {
	var mu sync.Mutex
	var gotPath, gotQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		gotPath, gotQuery = r.URL.Path, r.URL.RawQuery
		mu.Unlock()
		w.Header().Set("X-Pagination-Page-Count", "4")
		w.Write([]byte(`[
			{"id":42,"type":"movie","progress":37.5,"paused_at":"2026-12-18T10:20:30.000Z",
			 "movie":{"title":"Arrival","ids":{"tmdb":329865}}},
			{"id":43,"type":"episode","progress":12.25,"paused_at":"2026-12-18T11:00:00.000Z",
			 "show":{"title":"Game of Thrones","ids":{"tmdb":1399}},
			 "episode":{"season":1,"number":2}}
		]`))
	}))
	defer srv.Close()

	c := newTestClient(srv.URL)
	entries, totalPages, err := c.Playback(context.Background(), 2, 5)
	if err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	path, query := gotPath, gotQuery
	mu.Unlock()
	if path != "/sync/playback" {
		t.Errorf("path = %q", path)
	}
	if query != "limit=5&page=2" {
		t.Errorf("query = %q", query)
	}
	if totalPages != 4 {
		t.Errorf("totalPages = %d, want 4", totalPages)
	}
	if len(entries) != 2 {
		t.Fatalf("entries = %+v", entries)
	}
	m := entries[0]
	if m.ID != 42 || m.Type != "movie" || m.Progress != 37.5 || m.MovieTMDB != 329865 || m.ShowTMDB != 0 ||
		m.Season != 0 || m.Episode != 0 || !m.PausedAt.Equal(time.Date(2026, 12, 18, 10, 20, 30, 0, time.UTC)) {
		t.Errorf("movie entry = %+v", m)
	}
	ep := entries[1]
	if ep.ID != 43 || ep.Type != "episode" || ep.Progress != 12.25 || ep.ShowTMDB != 1399 || ep.MovieTMDB != 0 ||
		ep.Season != 1 || ep.Episode != 2 || !ep.PausedAt.Equal(time.Date(2026, 12, 18, 11, 0, 0, 0, time.UTC)) {
		t.Errorf("episode entry = %+v", ep)
	}
}

func TestDeletePlayback(t *testing.T) {
	var mu sync.Mutex
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		got = append(got, r.Method+" "+r.URL.Path)
		mu.Unlock()
		if r.URL.Path == "/sync/playback/42" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.WriteHeader(http.StatusNotFound)
		w.Write([]byte(`{"error":"not found"}`))
	}))
	defer srv.Close()

	c := newTestClient(srv.URL)
	if err := c.DeletePlayback(context.Background(), 42); err != nil {
		t.Fatalf("DeletePlayback(42) = %v", err)
	}
	err := c.DeletePlayback(context.Background(), 99)
	if err == nil || !strings.Contains(err.Error(), "404") {
		t.Fatalf("DeletePlayback(99) = %v, want 404 error", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(got) != 2 || got[0] != "DELETE /sync/playback/42" || got[1] != "DELETE /sync/playback/99" {
		t.Errorf("requests = %v", got)
	}
}

func TestRatingsSetAndRemove(t *testing.T) {
	type req struct {
		method, path string
		body         map[string]any
	}
	var mu sync.Mutex
	var reqs []req
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		mu.Lock()
		reqs = append(reqs, req{method: r.Method, path: r.URL.Path, body: body})
		mu.Unlock()
		w.WriteHeader(http.StatusCreated)
		w.Write([]byte(`{"added":{"movies":1,"episodes":1}}`))
	}))
	defer srv.Close()

	updates := []RatingUpdate{
		{MovieTMDB: 1, Rating: 8},
		{ShowTMDB: 2, Season: 1, Episode: 2, Rating: 7},
	}
	c := newTestClient(srv.URL)
	if err := c.SetRatings(context.Background(), updates); err != nil {
		t.Fatal(err)
	}
	if err := c.RemoveRatings(context.Background(), updates); err != nil {
		t.Fatal(err)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(reqs) != 2 {
		t.Fatalf("requests = %+v", reqs)
	}
	if reqs[0].method != http.MethodPost || reqs[0].path != "/sync/ratings" ||
		reqs[1].method != http.MethodPost || reqs[1].path != "/sync/ratings/remove" {
		t.Fatalf("requests = %+v", reqs)
	}
	wantSet := decodeJSON(t, `{"movies":[{"ids":{"tmdb":1},"rating":8}],"episodes":[{"show":{"ids":{"tmdb":2}},"episode":{"season":1,"number":2},"rating":7}]}`)
	if !reflect.DeepEqual(reqs[0].body, wantSet) {
		t.Errorf("set body = %v, want %v", reqs[0].body, wantSet)
	}
	wantRemove := decodeJSON(t, `{"movies":[{"ids":{"tmdb":1}}],"episodes":[{"show":{"ids":{"tmdb":2}},"episode":{"season":1,"number":2}}]}`)
	if !reflect.DeepEqual(reqs[1].body, wantRemove) {
		t.Errorf("remove body = %v, want %v", reqs[1].body, wantRemove)
	}
}

func TestRatingsAPIError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnprocessableEntity)
		w.Write([]byte(`{"error":"invalid rating"}`))
	}))
	defer srv.Close()
	c := newTestClient(srv.URL)
	err := c.SetRatings(context.Background(), []RatingUpdate{{MovieTMDB: 1, Rating: 11}})
	if err == nil || !strings.Contains(err.Error(), "HTTP 422") {
		t.Fatalf("SetRatings error = %v, want HTTP 422", err)
	}
}

func TestRatingsEpisodeFields(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`[{"rated_at":"2026-02-01T00:00:00.000Z","rating":7,"type":"episode",
			"show":{"title":"Severance","ids":{"tmdb":95396}},
			"episode":{"season":3,"number":4}}]`))
	}))
	defer srv.Close()
	c := newTestClient(srv.URL)
	items, err := c.Ratings(context.Background(), 1, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].ShowTMDB != 95396 || items[0].Season != 3 || items[0].Episode != 4 || items[0].Rating != 7 {
		t.Fatalf("ratings = %+v", items)
	}
}

func TestAccountID(t *testing.T) {
	var mu sync.Mutex
	var gotMethod, gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		gotMethod, gotPath = r.Method, r.URL.Path
		mu.Unlock()
		w.Write([]byte(`{"user":{"username":"rick","ids":{"slug":"rick"}}}`))
	}))
	defer srv.Close()
	c := newTestClient(srv.URL)
	id, err := c.AccountID(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if id != "rick" {
		t.Errorf("AccountID = %q, want rick", id)
	}
	mu.Lock()
	defer mu.Unlock()
	if gotMethod != http.MethodGet || gotPath != "/users/settings" {
		t.Errorf("request = %s %s", gotMethod, gotPath)
	}
}

func decodeJSON(t *testing.T, raw string) any {
	t.Helper()
	dec := json.NewDecoder(bytes.NewReader([]byte(raw)))
	var v any
	if err := dec.Decode(&v); err != nil {
		t.Fatalf("decode expected JSON: %v", err)
	}
	return v
}

func TestAPIErrorRetryAfterAndStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "120")
		w.WriteHeader(http.StatusTooManyRequests)
		w.Write([]byte(`{"error":"rate limited"}`))
	}))
	defer srv.Close()
	c := newTestClient(srv.URL)
	_, err := c.LastActivities(context.Background())
	if err == nil {
		t.Fatal("LastActivities succeeded, want 429 error")
	}
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("error = %T %v, want *APIError", err, err)
	}
	if apiErr.Status != 429 || apiErr.StatusCode() != 429 {
		t.Fatalf("Status = %d / %d, want 429", apiErr.Status, apiErr.StatusCode())
	}
	if apiErr.RetryAfter() != 120*time.Second {
		t.Fatalf("RetryAfter = %v, want 2m", apiErr.RetryAfter())
	}
	if !strings.Contains(apiErr.Error(), "HTTP 429") {
		t.Fatalf("Error() = %q, want HTTP 429", apiErr.Error())
	}
}

func TestDeletePlaybackNotFoundAPIError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		w.Write([]byte(`{"error":"not found"}`))
	}))
	defer srv.Close()
	c := newTestClient(srv.URL)
	err := c.DeletePlayback(context.Background(), 99)
	if err == nil {
		t.Fatal("DeletePlayback(99) succeeded, want 404 error")
	}
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Status != 404 {
		t.Fatalf("DeletePlayback error = %v, want *APIError status 404", err)
	}
}

func TestPageCountMissingHeaderReturnsZero(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`[]`))
	}))
	defer srv.Close()
	c := newTestClient(srv.URL)
	_, totalPages, err := c.HistorySince(context.Background(), 1, 100, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if totalPages != 0 {
		t.Fatalf("totalPages without header = %d, want 0", totalPages)
	}
}
