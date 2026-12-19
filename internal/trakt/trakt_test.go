package trakt

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestDeviceFlow(t *testing.T) {
	var mu sync.Mutex
	var gotTokenBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/oauth/device/code":
			w.Write([]byte(`{"device_code":"dc","user_code":"UC123","verification_url":"https://trakt.tv/activate","expires_in":600,"interval":5}`))
		case "/oauth/device/token":
			mu.Lock()
			json.NewDecoder(r.Body).Decode(&gotTokenBody)
			mu.Unlock()
			w.Write([]byte(`{"access_token":"at","refresh_token":"rt","expires_in":3600,"created_at":1700000000}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	var saved Tokens
	c := New("cid", "csecret", Tokens{}, func(t Tokens) { saved = t })
	c.SetBase(srv.URL)
	d, err := c.StartDevice(context.Background())
	if err != nil || d.UserCode != "UC123" || d.Interval != 5 {
		t.Fatalf("device code = %+v (%v)", d, err)
	}
	status, err := c.PollDevice(context.Background(), d.DeviceCode)
	if err != nil || status != "connected" {
		t.Fatalf("poll = %q %v", status, err)
	}
	mu.Lock()
	defer mu.Unlock()
	if gotTokenBody["code"] != "dc" || gotTokenBody["client_id"] != "cid" || gotTokenBody["client_secret"] != "csecret" {
		t.Fatalf("poll body = %v", gotTokenBody)
	}
	if !c.Connected() || saved.AccessToken != "at" || saved.RefreshToken != "rt" {
		t.Fatalf("tokens = %+v saved=%+v", c.Tokens(), saved)
	}
}

func TestScrobbleAndHistoryBodies(t *testing.T) {
	var mu sync.Mutex
	var bodies = map[string]map[string]any{}
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		bodies[r.URL.Path] = body
		paths = append(paths, r.URL.Path)
		mu.Unlock()
		w.WriteHeader(http.StatusCreated)
		w.Write([]byte(`{"added":{"movies":1}}`))
	}))
	defer srv.Close()
	c := New("cid", "csecret", Tokens{
		AccessToken: "at", ExpiresAt: time.Now().Add(time.Hour),
	}, nil)
	c.SetBase(srv.URL)
	ctx := context.Background()

	if err := c.Scrobble(ctx, Media{MovieTMDB: 11198}, "start", 12.5); err != nil {
		t.Fatal(err)
	}
	if err := c.Scrobble(ctx, Media{ShowTMDB: 91097, Season: 2, Episode: 7}, "stop", 95); err != nil {
		t.Fatal(err)
	}
	if err := c.AddHistory(ctx, History{
		Movies: []int64{11198},
		Shows:  []Show{{TMDB: 91097, Seasons: []Season{{Number: 2, Episodes: []int{7, 8}}}}},
	}); err != nil {
		t.Fatal(err)
	}
	if err := c.RemoveHistory(ctx, History{Movies: []int64{11198}}); err != nil {
		t.Fatal(err)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(paths) != 4 || paths[0] != "/scrobble/start" || paths[2] != "/sync/history" || paths[3] != "/sync/history/remove" {
		t.Fatalf("paths = %v", paths)
	}
	movie := bodies["/scrobble/start"]["movie"].(map[string]any)["ids"].(map[string]any)["tmdb"]
	if movie != float64(11198) || bodies["/scrobble/start"]["progress"] != 12.5 {
		t.Fatalf("movie scrobble = %v", bodies["/scrobble/start"])
	}
	ep := bodies["/scrobble/stop"]
	if ep["episode"].(map[string]any)["season"] != float64(2) || ep["episode"].(map[string]any)["number"] != float64(7) {
		t.Fatalf("episode scrobble = %v", ep)
	}
	shows := bodies["/sync/history"]["shows"].([]any)
	season := shows[0].(map[string]any)["seasons"].([]any)[0].(map[string]any)
	if season["number"] != float64(2) || len(season["episodes"].([]any)) != 2 {
		t.Fatalf("history shows = %v", shows)
	}
}

func TestScrobbleClampsProgressToOnePercent(t *testing.T) {
	var mu sync.Mutex
	var bodies []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		bodies = append(bodies, body)
		mu.Unlock()
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	c := New("cid", "", Tokens{AccessToken: "at", ExpiresAt: time.Now().Add(time.Hour)}, nil)
	c.SetBase(srv.URL)
	ctx := context.Background()
	for _, p := range []float64{0, 0.1386, 0.99} {
		if err := c.Scrobble(ctx, Media{MovieTMDB: 646}, "pause", p); err != nil {
			t.Fatalf("Scrobble(%v): %v", p, err)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if len(bodies) != 3 {
		t.Fatalf("scrobble requests = %d, want 3", len(bodies))
	}
	for i, body := range bodies {
		if body["progress"] != float64(1) {
			t.Fatalf("request %d progress = %v, want clamped 1", i, body["progress"])
		}
	}
}

func TestCheckinAndDeleteCheckin(t *testing.T) {
	var mu sync.Mutex
	var methods, paths []string
	var bodies []map[string]any
	var checkinStatus = http.StatusCreated
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		methods = append(methods, r.Method)
		paths = append(paths, r.URL.Path)
		if body != nil {
			bodies = append(bodies, body)
		}
		status := checkinStatus
		mu.Unlock()
		if r.URL.Path == "/checkin" && r.Method == http.MethodDelete {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.WriteHeader(status)
		if status == http.StatusCreated {
			_, _ = w.Write([]byte(`{"id":3373536622}`))
		} else if status == http.StatusConflict {
			_, _ = w.Write([]byte(`{"expires_at":"2026-12-19T12:00:00Z"}`))
		}
	}))
	defer srv.Close()
	c := New("cid", "", Tokens{AccessToken: "at", ExpiresAt: time.Now().Add(time.Hour)}, nil)
	c.SetBase(srv.URL)
	ctx := context.Background()

	if err := c.Checkin(ctx, Media{MovieTMDB: 646}); err != nil {
		t.Fatalf("Checkin movie: %v", err)
	}
	if err := c.Checkin(ctx, Media{ShowTMDB: 202, Season: 1, Episode: 2}); err != nil {
		t.Fatalf("Checkin episode: %v", err)
	}
	if err := c.DeleteCheckin(ctx); err != nil {
		t.Fatalf("DeleteCheckin: %v", err)
	}

	mu.Lock()
	if len(methods) != 3 || methods[0] != http.MethodPost || methods[1] != http.MethodPost || methods[2] != http.MethodDelete {
		mu.Unlock()
		t.Fatalf("checkin requests = %v %v", methods, paths)
	}
	movie := bodies[0]["movie"].(map[string]any)["ids"].(map[string]any)["tmdb"]
	if movie != float64(646) {
		mu.Unlock()
		t.Fatalf("movie checkin body = %v", bodies[0])
	}
	if _, hasProgress := bodies[0]["progress"]; hasProgress {
		mu.Unlock()
		t.Fatalf("movie checkin must not carry progress: %v", bodies[0])
	}
	ep := bodies[1]["episode"].(map[string]any)
	show := bodies[1]["show"].(map[string]any)["ids"].(map[string]any)["tmdb"]
	if show != float64(202) || ep["season"] != float64(1) || ep["number"] != float64(2) {
		mu.Unlock()
		t.Fatalf("episode checkin body = %v", bodies[1])
	}
	mu.Unlock()

	// 409 maps to ErrCheckinConflict so the daemon does not disturb another
	// device's active check-in.
	mu.Lock()
	checkinStatus = http.StatusConflict
	mu.Unlock()
	if err := c.Checkin(ctx, Media{MovieTMDB: 646}); !errors.Is(err, ErrCheckinConflict) {
		t.Fatalf("409 Checkin error = %v, want ErrCheckinConflict", err)
	}
}

func TestDeleteCheckinTreatsNotFoundAsCleared(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodDelete || r.URL.Path != "/checkin" {
			t.Fatalf("request = %s %s", r.Method, r.URL.Path)
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()
	c := New("cid", "", Tokens{AccessToken: "at", ExpiresAt: time.Now().Add(time.Hour)}, nil)
	c.SetBase(srv.URL)
	if err := c.DeleteCheckin(context.Background()); err != nil {
		t.Fatalf("DeleteCheckin 404: %v", err)
	}
}

func TestExpiredTokenRefreshes(t *testing.T) {
	var mu sync.Mutex
	var auth []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/oauth/token":
			w.Write([]byte(`{"access_token":"new-at","refresh_token":"new-rt","expires_in":3600}`))
		case "/scrobble/start":
			mu.Lock()
			auth = append(auth, r.Header.Get("Authorization"))
			mu.Unlock()
			w.WriteHeader(http.StatusCreated)
			w.Write([]byte(`{}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c := New("cid", "csecret", Tokens{
		AccessToken: "old-at", RefreshToken: "old-rt", ExpiresAt: time.Now().Add(-time.Hour),
	}, nil)
	c.SetBase(srv.URL)
	if err := c.Scrobble(context.Background(), Media{MovieTMDB: 1}, "start", 10); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(auth) != 1 || !strings.Contains(auth[0], "new-at") {
		t.Fatalf("authorization = %v", auth)
	}
}
