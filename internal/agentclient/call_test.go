package agentclient

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCallMapsToolsToEndpoints(t *testing.T) {
	var gotPath, gotMethod, gotBody, gotQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotMethod, gotQuery = r.URL.Path, r.Method, r.URL.RawQuery
		buf := make([]byte, 4096)
		n, _ := r.Body.Read(buf)
		gotBody = string(buf[:n])
		w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()
	c := NewRemote(srv.URL, "tok")

	// read tool -> GET with query
	text, err := c.Call(context.Background(), "search_titles", map[string]any{"search": "inception", "limit": 5})
	if err != nil || gotMethod != http.MethodGet || gotPath != "/api/agent/search" {
		t.Fatalf("search: %q %s %s err %v", text, gotMethod, gotPath, err)
	}
	if !contains(gotQuery, "search=inception") || !contains(gotQuery, "limit=5") || text == "" {
		t.Fatalf("search query: %q", gotQuery)
	}

	// write tool -> POST with JSON body
	_, err = c.Call(context.Background(), "play_item", map[string]any{"source": "local", "id": "7"})
	if err != nil || gotMethod != http.MethodPost || gotPath != "/api/agent/play" {
		t.Fatalf("play: %s %s err %v", gotMethod, gotPath, err)
	}
	var body map[string]any
	if err := json.Unmarshal([]byte(gotBody), &body); err != nil || body["id"] != "7" {
		t.Fatalf("play body: %q err %v", gotBody, err)
	}

	// unknown tool -> error (no request)
	if _, err := c.Call(context.Background(), "no_such_tool", nil); err == nil {
		t.Fatal("unknown tool should error")
	}
}

func TestCallPlayTargets(t *testing.T) {
	var gotPath, gotMethod, gotBody, gotQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotMethod, gotQuery = r.URL.Path, r.Method, r.URL.RawQuery
		buf := make([]byte, 4096)
		n, _ := r.Body.Read(buf)
		gotBody = string(buf[:n])
		w.Write([]byte(`{"server":{"enabled":true},"device":{"enabled":true,"public_base_url_set":false},"hints":[]}`))
	}))
	defer srv.Close()
	c := NewRemote(srv.URL, "tok")

	// list_play_targets is read-only: GET with no query.
	text, err := c.Call(context.Background(), "list_play_targets", map[string]any{})
	if err != nil || gotMethod != http.MethodGet || gotPath != "/api/agent/targets" || gotQuery != "" {
		t.Fatalf("targets: %q %s %s?%s err %v", text, gotMethod, gotPath, gotQuery, err)
	}
	if !contains(text, "public_base_url_set") {
		t.Fatalf("targets text = %q", text)
	}

	// play_item forwards target=device in the POST JSON body.
	_, err = c.Call(context.Background(), "play_item", map[string]any{"source": "local", "id": "7", "target": "device"})
	if err != nil || gotMethod != http.MethodPost || gotPath != "/api/agent/play" {
		t.Fatalf("play device: %s %s err %v", gotMethod, gotPath, err)
	}
	var body map[string]any
	if err := json.Unmarshal([]byte(gotBody), &body); err != nil {
		t.Fatalf("play body: %q err %v", gotBody, err)
	}
	if body["source"] != "local" || body["id"] != "7" || body["target"] != "device" {
		t.Fatalf("play body = %v, want source=local id=7 target=device", body)
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

func TestWatchlogRoutesAndExitCode(t *testing.T) {
	var gotPath, gotMethod, gotBody, gotQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotMethod, gotQuery = r.URL.Path, r.Method, r.URL.RawQuery
		buf := make([]byte, 4096)
		n, _ := r.Body.Read(buf)
		gotBody = string(buf[:n])
		if r.URL.Path == "/api/agent/external-watches" && r.Method == http.MethodPost {
			w.WriteHeader(http.StatusForbidden)
			w.Write([]byte(`{"error":"watchlog writes are disabled","code":"watchlog_disabled"}`))
			return
		}
		w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()
	c := NewRemote(srv.URL, "tok")

	if _, err := c.Call(context.Background(), "add_external_watch", map[string]any{"title": "Dune"}); err == nil {
		t.Fatal("expected watchlog_disabled error")
	} else if !strings.Contains(err.Error(), "watchlog_disabled") {
		t.Fatalf("error = %v", err)
	}
	if gotMethod != http.MethodPost || gotPath != "/api/agent/external-watches" {
		t.Fatalf("add route = %s %s", gotMethod, gotPath)
	}

	if _, err := c.Call(context.Background(), "list_external_watches", map[string]any{"favorite": true, "limit": 5}); err != nil {
		t.Fatal(err)
	}
	if gotMethod != http.MethodGet || gotPath != "/api/agent/external-watches" {
		t.Fatalf("list route = %s %s", gotMethod, gotPath)
	}
	if !contains(gotQuery, "favorite=true") || !contains(gotQuery, "limit=5") {
		t.Fatalf("list query = %q", gotQuery)
	}

	if _, err := c.Call(context.Background(), "update_external_watch", map[string]any{"id": float64(7), "favorite": false}); err != nil {
		t.Fatal(err)
	}
	if gotMethod != http.MethodPatch || gotPath != "/api/agent/external-watches/7" {
		t.Fatalf("update route = %s %s", gotMethod, gotPath)
	}
	var body map[string]any
	if err := json.Unmarshal([]byte(gotBody), &body); err != nil {
		t.Fatalf("update body = %q err %v", gotBody, err)
	}
	if _, hasID := body["id"]; hasID {
		t.Fatalf("update body should not include id: %v", body)
	}
	if fav, ok := body["favorite"]; !ok || fav != false {
		t.Fatalf("update body = %v", body)
	}

	if _, err := c.Call(context.Background(), "remove_external_watch", map[string]any{"id": "9"}); err != nil {
		t.Fatal(err)
	}
	if gotMethod != http.MethodDelete || gotPath != "/api/agent/external-watches/9" {
		t.Fatalf("remove route = %s %s", gotMethod, gotPath)
	}

	if _, err := c.Call(context.Background(), "remove_external_watch", map[string]any{}); err == nil {
		t.Fatal("remove without id should error")
	}
	if got := CodeExit("watchlog_disabled"); got != 3 {
		t.Fatalf("CodeExit(watchlog_disabled) = %d, want 3", got)
	}
	if got := CodeExit("not_found"); got != 1 {
		t.Fatalf("CodeExit(not_found) = %d, want 1", got)
	}
}
