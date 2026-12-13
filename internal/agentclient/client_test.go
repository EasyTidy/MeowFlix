package agentclient

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/EasyTidy/MeowFlix/internal/instance"
)

func TestSessionExchangeAndGet(t *testing.T) {
	var gotKey, gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/session":
			gotKey = r.Header.Get("X-MeowFlix-Launch-Key")
			w.Write([]byte(`{"token":"tok","api_level":1}`))
		case "/api/agent/overview":
			gotAuth = r.Header.Get("Authorization")
			w.Write([]byte(`{"playback_control":"disabled"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c, err := newWithRecord(&instance.Record{URL: srv.URL, Key: "launch-key"}, "meowflix.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if gotKey != "launch-key" {
		t.Fatalf("launch key = %q", gotKey)
	}
	body, err := c.Get(context.Background(), "api/agent/overview", url.Values{})
	if err != nil {
		t.Fatal(err)
	}
	if gotAuth != "Bearer tok" || !strings.Contains(string(body), "playback_control") {
		t.Fatalf("auth = %q, body = %s", gotAuth, body)
	}
}

func TestDaemonNotRunning(t *testing.T) {
	_, err := New(t.TempDir() + "/missing.yaml")
	var e *Error
	if !errors.As(err, &e) || e.Code != "daemon_not_running" || CodeExit(e.Code) != 2 {
		t.Fatalf("err = %v", err)
	}
}

func TestErrorCodeMapping(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusForbidden)
		json.NewEncoder(w).Encode(map[string]string{"error": "playback is disabled", "code": "playback_disabled"})
	}))
	defer srv.Close()
	c := NewRemote(srv.URL, "tok")
	_, err := c.Get(context.Background(), "api/agent/overview", url.Values{})
	var e *Error
	if !errors.As(err, &e) || e.Code != "playback_disabled" || CodeExit(e.Code) != 3 {
		t.Fatalf("err = %v", err)
	}
}
