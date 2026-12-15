package skip

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func introDBTestServer(t *testing.T, handler http.HandlerFunc) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	return srv
}

func TestIntroDBTVEpisodeLookup(t *testing.T) {
	var gotQuery map[string]string
	srv := introDBTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/segments" {
			t.Errorf("path = %q", r.URL.Path)
		}
		gotQuery = map[string]string{
			"imdb_id": r.URL.Query().Get("imdb_id"),
			"season":  r.URL.Query().Get("season"),
			"episode": r.URL.Query().Get("episode"),
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"imdb_id": "tt0903747", "media_type": "tv", "is_movie": false,
			"intro": map[string]any{"start_sec": 10.0, "end_sec": 55.5, "confidence": 0.9},
			"outro": map[string]any{"start_sec": 3431, "end_sec": 3500, "confidence": 1.0},
		})
	})
	c := &IntroDBClient{BaseURL: srv.URL}
	m, err := c.Lookup(context.Background(), Target{ImdbID: "tt0903747", Season: 1, Episode: 2})
	if err != nil {
		t.Fatal(err)
	}
	if gotQuery["imdb_id"] != "tt0903747" || gotQuery["season"] != "1" || gotQuery["episode"] != "2" {
		t.Fatalf("query = %+v", gotQuery)
	}
	if m.IntroStart == nil || *m.IntroStart != 10 || m.IntroEnd == nil || *m.IntroEnd != 55.5 {
		t.Fatalf("intro = %v-%v", m.IntroStart, m.IntroEnd)
	}
	if m.OutroStart == nil || *m.OutroStart != 3431 || m.OutroEnd == nil || *m.OutroEnd != 3500 {
		t.Fatalf("outro = %v-%v", m.OutroStart, m.OutroEnd)
	}
}

func TestIntroDBMovieLookup(t *testing.T) {
	var got map[string]string
	srv := introDBTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		got = map[string]string{
			"imdb_id":  r.URL.Query().Get("imdb_id"),
			"is_movie": r.URL.Query().Get("is_movie"),
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"imdb_id": "tt0137523", "media_type": "movie", "is_movie": true,
			"intro": nil,
			"outro": map[string]any{"start_ms": 7650000, "end_ms": 7800000},
		})
	})
	c := &IntroDBClient{BaseURL: srv.URL}
	m, err := c.Lookup(context.Background(), Target{ImdbID: "tt0137523"})
	if err != nil {
		t.Fatal(err)
	}
	if got["imdb_id"] != "tt0137523" || got["is_movie"] != "true" {
		t.Fatalf("query = %+v", got)
	}
	if m.OutroStart == nil || *m.OutroStart != 7650 || m.OutroEnd == nil || *m.OutroEnd != 7800 {
		t.Fatalf("outro from ms = %v-%v", m.OutroStart, m.OutroEnd)
	}
}

func TestIntroDBNon2xx(t *testing.T) {
	srv := introDBTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"error":"Invalid query params."}`, http.StatusBadRequest)
	})
	c := &IntroDBClient{BaseURL: srv.URL}
	if _, err := c.Lookup(context.Background(), Target{ImdbID: "tt0137523"}); err == nil {
		t.Fatal("400 must return an error")
	}
}

func TestIntroDBTimeout(t *testing.T) {
	srv := introDBTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(300 * time.Millisecond)
		w.WriteHeader(http.StatusOK)
	})
	c := &IntroDBClient{BaseURL: srv.URL, HTTPClient: &http.Client{Timeout: 30 * time.Millisecond}}
	if _, err := c.Lookup(context.Background(), Target{ImdbID: "tt0137523"}); err == nil {
		t.Fatal("timeout must return an error")
	}
}

func TestIntroDBBadJSON(t *testing.T) {
	srv := introDBTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("not-json"))
	})
	c := &IntroDBClient{BaseURL: srv.URL}
	if _, err := c.Lookup(context.Background(), Target{ImdbID: "tt0137523"}); err == nil {
		t.Fatal("bad JSON must return an error")
	}
}

func TestIntroDBResolvesIMDBFromTMDB(t *testing.T) {
	var gotImdb string
	srv := introDBTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		gotImdb = r.URL.Query().Get("imdb_id")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"imdb_id": gotImdb, "media_type": "tv", "is_movie": false,
			"intro": map[string]any{"start_sec": 1, "end_sec": 2},
		})
	})
	called := 0
	c := &IntroDBClient{
		BaseURL: srv.URL,
		ResolveIMDB: func(_ context.Context, tgt Target) (string, error) {
			called++
			if tgt.TMDBID != 1396 {
				t.Errorf("tmdb id = %d", tgt.TMDBID)
			}
			return "tt0903747", nil
		},
	}
	m, err := c.Lookup(context.Background(), Target{TMDBID: 1396, Season: 1, Episode: 1})
	if err != nil {
		t.Fatal(err)
	}
	if called != 1 || gotImdb != "tt0903747" || m.IntroStart == nil || *m.IntroStart != 1 {
		t.Fatalf("called=%d imdb=%q markers=%+v", called, gotImdb, m)
	}
}

func TestIntroDBNoIDsIsEmpty(t *testing.T) {
	called := false
	srv := introDBTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		called = true
		w.WriteHeader(http.StatusOK)
	})
	c := &IntroDBClient{BaseURL: srv.URL}
	m, err := c.Lookup(context.Background(), Target{})
	if err != nil || m.HasAny() || called {
		t.Fatalf("no ids: m=%+v err=%v called=%v", m, err, called)
	}
}
