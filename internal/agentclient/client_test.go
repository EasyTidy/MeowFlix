package agentclient

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/EasyTidy/MeowFlix/internal/instance"
)

func TestSessionExchangeAndGet(t *testing.T) {
	var gotKey, gotAuth, gotCT, gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/session":
			gotKey = r.Header.Get("X-MeowFlix-Launch-Key")
			gotCT = r.Header.Get("Content-Type")
			raw, _ := io.ReadAll(r.Body)
			gotBody = string(raw)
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
	// The settings page guard rejects non-GET requests that are not JSON, so the
	// session exchange must look like one (this is what failed against the real
	// daemon before the body/header were sent).
	if gotCT != "application/json" || strings.TrimSpace(gotBody) != "{}" {
		t.Fatalf("session request content-type = %q, body = %q", gotCT, gotBody)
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

func TestSkillsEnabledReadsStatus(t *testing.T) {
	cases := []struct {
		name string
		body string
		want bool
	}{
		{"on", `{"version":"v1","agent_skills_enabled":true}`, true},
		{"off", `{"version":"v1","agent_skills_enabled":false}`, false},
		{"older daemon", `{"version":"v1"}`, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/api/status" {
					http.NotFound(w, r)
					return
				}
				w.Write([]byte(c.body))
			}))
			defer srv.Close()
			client := NewRemote(srv.URL, "tok")
			got, err := client.SkillsEnabled(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if got != c.want {
				t.Fatalf("SkillsEnabled = %v, want %v", got, c.want)
			}
		})
	}
	if CodeExit("skills_disabled") != 3 {
		t.Fatalf("skills_disabled exit = %d, want 3", CodeExit("skills_disabled"))
	}
	if CodeExit("player_not_configured") != 3 {
		t.Fatalf("player_not_configured exit = %d, want 3", CodeExit("player_not_configured"))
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
