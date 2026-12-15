package trakt

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestHistoryAndRatings(t *testing.T) {
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path+"?"+r.URL.RawQuery)
		switch r.URL.Path {
		case "/sync/history":
			w.Write([]byte(`[{"watched_at":"2026-01-02T03:04:05.000Z","type":"movie",
				"movie":{"title":"Inception","year":2010,"ids":{"tmdb":27205}}},
				{"watched_at":"2026-01-03T00:00:00.000Z","type":"episode",
				"show":{"title":"Severance","ids":{"tmdb":95396}},
				"episode":{"season":1,"number":3}}]`))
		case "/sync/ratings":
			w.Write([]byte(`[{"rated_at":"2026-02-01T00:00:00.000Z","rating":9,"type":"movie",
				"movie":{"title":"Inception","year":2010,"ids":{"tmdb":27205}}}]`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c := New("cid", "csecret", Tokens{AccessToken: "at", ExpiresAt: time.Now().Add(time.Hour)}, nil)
	c.SetBase(srv.URL)

	h, err := c.History(context.Background(), 2, 50)
	if err != nil || len(h) != 2 {
		t.Fatalf("history = %+v (%v)", h, err)
	}
	if h[0].MovieTMDB != 27205 || h[0].Type != "movie" || h[0].Year != 2010 || h[0].WatchedAt.IsZero() {
		t.Errorf("movie entry = %+v", h[0])
	}
	if h[1].ShowTMDB != 95396 || h[1].Season != 1 || h[1].Episode != 3 {
		t.Errorf("episode entry = %+v", h[1])
	}

	r, err := c.Ratings(context.Background(), 1, 50)
	if err != nil || len(r) != 1 || r[0].Rating != 9 || r[0].MovieTMDB != 27205 {
		t.Fatalf("ratings = %+v (%v)", r, err)
	}
	if len(paths) == 0 || paths[0] != "/sync/history?limit=50&page=2" {
		t.Errorf("history request = %v", paths)
	}
}
