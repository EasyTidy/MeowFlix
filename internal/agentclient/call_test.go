package agentclient

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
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

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
