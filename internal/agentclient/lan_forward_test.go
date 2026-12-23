package agentclient

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/EasyTidy/MeowFlix/internal/agent"
	"github.com/EasyTidy/MeowFlix/internal/instance"
)

// TestInProcessClientForwardsLANContext: the LAN listener's in-process MCP
// caller must forward the original LAN request facts (permissions, Host, TLS,
// source IP) to the loopback settings server so the agent handlers apply the
// LAN gates and build LAN-reachable stream links.
func TestInProcessClientForwardsLANContext(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/session":
			w.Write([]byte(`{"token":"tok"}`))
		case "/api/agent/targets":
			got = r.Header.Get(agent.LANContextHeader)
			w.Write([]byte(`{}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	cfg := t.TempDir() + "/meowflix.yaml"
	writeRecord(srv.URL, cfg, "key1")
	c, err := NewInProcess(cfg)
	if err != nil {
		t.Fatal(err)
	}
	want := agent.LANContext{
		ClientIP:      "192.168.31.50",
		Host:          "192.168.31.10:18097",
		TLS:           true,
		AllowPlayback: false,
		AllowStream:   true,
	}
	if _, err := c.Call(agent.WithLANContext(context.Background(), want), "list_play_targets", nil); err != nil {
		t.Fatal(err)
	}
	var decoded agent.LANContext
	if err := json.Unmarshal([]byte(got), &decoded); err != nil || decoded != want {
		t.Fatalf("forwarded LAN context = %q (err %v), want %+v", got, err, want)
	}
}

// TestLocalClientDoesNotForwardLANContext: only the in-process LAN caller may
// send the internal LAN header; the local CLI/MCP client stays local.
func TestLocalClientDoesNotForwardLANContext(t *testing.T) {
	var got string
	gotPresent := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/session":
			w.Write([]byte(`{"token":"tok"}`))
		case "/api/agent/targets":
			got = r.Header.Get(agent.LANContextHeader)
			_, gotPresent = r.Header[agent.LANContextHeader]
			w.Write([]byte(`{}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c, err := newWithRecord(&instance.Record{URL: srv.URL, Key: "key1"}, "meowflix.yaml")
	if err != nil {
		t.Fatal(err)
	}
	ctx := agent.WithLANContext(context.Background(), agent.LANContext{AllowStream: true, Host: "192.168.31.10:18097"})
	if _, err := c.Call(ctx, "list_play_targets", nil); err != nil {
		t.Fatal(err)
	}
	if gotPresent || got != "" {
		t.Fatalf("local client forwarded LAN context %q", got)
	}
}

func TestStreamDisabledExitCode(t *testing.T) {
	if got := CodeExit("stream_disabled"); got != 3 {
		t.Fatalf("CodeExit(stream_disabled) = %d, want 3", got)
	}
}
