package daemon

import (
	"bytes"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/EasyTidy/MeowFlix/internal/agent"
	"github.com/EasyTidy/MeowFlix/internal/agentclient"
	"github.com/EasyTidy/MeowFlix/internal/config"
	"github.com/EasyTidy/MeowFlix/internal/instance"
	"github.com/EasyTidy/MeowFlix/internal/mcp"
	"github.com/EasyTidy/MeowFlix/internal/ui"
	"github.com/EasyTidy/MeowFlix/pkg/scrape"
)

// lanMCPHarness builds the real production path for LAN MCP: a loopback UI
// server, the instance record for the in-process caller, and a LAN handler
// whose MCP tool caller goes through agentclient to that loopback server.
func lanMCPHarness(t *testing.T, cfg *config.Config, allowPlayback, allowStream bool) (*Daemon, map[string]int64, http.Handler, *bytes.Buffer) {
	t.Helper()
	dir := t.TempDir()
	video := writeStreamFile(t, dir, "movie.mkv", []byte("lan-stream-body"))
	d, _, ids := newStreamTestDaemon(t, cfg, []*scrape.Item{
		{Key: "m:one", Kind: scrape.KindMovie, Title: "One", Year: 2024, Paths: []string{video}},
	})
	var logBuf bytes.Buffer
	d.log = slog.New(slog.NewTextHandler(&logBuf, nil))
	auth := ui.NewAuth()
	uiSrv, err := ui.Start("127.0.0.1:0", d, auth, d.log)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(uiSrv.Close)
	if err := instance.Write(d.opts.ConfigPath, instance.Record{
		PID: os.Getpid(), URL: uiSrv.URL(), Key: auth.Key(), Config: d.opts.ConfigPath,
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { instance.Remove(d.opts.ConfigPath, os.Getpid()) })
	caller := agentclient.NewInProcessCaller(d.opts.ConfigPath)
	opts := ui.LANOptions{Token: "lan-token", AllowPlayback: allowPlayback, AllowStream: allowStream}
	handler := ui.NewLANHandler(d, d.log, opts, mcp.HTTPHandler(mcp.NewCore(caller)))
	return d, ids, handler, &logBuf
}

type lanMCPResult struct {
	Text    string
	IsError bool
}

func lanMCPCall(t *testing.T, h http.Handler, tool string, args map[string]any, remoteAddr, host string, useTLS bool) lanMCPResult {
	t.Helper()
	params, _ := json.Marshal(map[string]any{"name": tool, "arguments": args})
	msg, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": json.RawMessage(params)})
	req := httptest.NewRequest(http.MethodPost, "http://"+host+"/mcp", bytes.NewReader(msg))
	req.Host = host
	req.RemoteAddr = remoteAddr
	if useTLS {
		req.TLS = &tls.ConnectionState{}
	}
	req.Header.Set("Authorization", "Bearer lan-token")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("LAN /mcp %s: status %d body %s", tool, rec.Code, rec.Body.String())
	}
	var env struct {
		Result struct {
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
			IsError bool `json:"isError"`
		} `json:"result"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("LAN /mcp %s response: %v (%s)", tool, err, rec.Body.String())
	}
	if env.Error != nil {
		t.Fatalf("LAN /mcp %s RPC error: %s", tool, env.Error.Message)
	}
	if len(env.Result.Content) == 0 {
		t.Fatalf("LAN /mcp %s has no content: %s", tool, rec.Body.String())
	}
	return lanMCPResult{Text: env.Result.Content[0].Text, IsError: env.Result.IsError}
}

// TestLANMCPStreamDisabled: over the real LAN /mcp path, allow_stream=false
// must deny target=device and list_play_targets must report the effective LAN
// permission, not just the global agent.stream.enabled.
func TestLANMCPStreamDisabled(t *testing.T) {
	cfg := streamTestConfig()
	cfg.Agent.Playback.Enabled = true
	cfg.Agent.Stream.Enabled = true
	_, ids, h, _ := lanMCPHarness(t, cfg, true, false)
	id := strconv.FormatInt(ids["m:one"], 10)

	targets := lanMCPCall(t, h, "list_play_targets", nil, "192.168.31.50:5555", "192.168.31.10:18097", false)
	if targets.IsError {
		t.Fatalf("list_play_targets failed: %s", targets.Text)
	}
	var parsed struct {
		Server struct {
			Enabled bool `json:"enabled"`
		} `json:"server"`
		Device struct {
			Enabled bool `json:"enabled"`
		} `json:"device"`
	}
	if err := json.Unmarshal([]byte(targets.Text), &parsed); err != nil {
		t.Fatalf("targets JSON: %v (%s)", err, targets.Text)
	}
	if parsed.Device.Enabled || !parsed.Server.Enabled {
		t.Fatalf("LAN list_play_targets = %+v, want device off (allow_stream=false), server on", parsed)
	}

	res := lanMCPCall(t, h, "play_item", map[string]any{"source": "local", "id": id, "target": "device"}, "192.168.31.50:5555", "192.168.31.10:18097", false)
	if !res.IsError || !strings.Contains(res.Text, "stream_disabled") {
		t.Fatalf("LAN play_item target=device with allow_stream=false = %+v, want stream_disabled", res)
	}
}

// TestLANMCPPlaybackDisabled: over the real LAN /mcp path, allow_playback=false
// must deny target=server and playback_control and be reported by
// list_play_targets.
func TestLANMCPPlaybackDisabled(t *testing.T) {
	cfg := streamTestConfig()
	cfg.Agent.Playback.Enabled = true
	cfg.Agent.Stream.Enabled = true
	_, ids, h, _ := lanMCPHarness(t, cfg, false, true)
	id := strconv.FormatInt(ids["m:one"], 10)

	targets := lanMCPCall(t, h, "list_play_targets", nil, "192.168.31.50:5555", "192.168.31.10:18097", false)
	if targets.IsError {
		t.Fatalf("list_play_targets failed: %s", targets.Text)
	}
	var parsed struct {
		Server struct {
			Enabled bool `json:"enabled"`
		} `json:"server"`
		Device struct {
			Enabled bool `json:"enabled"`
		} `json:"device"`
	}
	if err := json.Unmarshal([]byte(targets.Text), &parsed); err != nil {
		t.Fatalf("targets JSON: %v (%s)", err, targets.Text)
	}
	if parsed.Server.Enabled || !parsed.Device.Enabled {
		t.Fatalf("LAN list_play_targets = %+v, want server off (allow_playback=false), device on", parsed)
	}

	for _, tc := range []struct {
		tool string
		args map[string]any
	}{
		{"play_item", map[string]any{"source": "local", "id": id, "target": "server"}},
		{"play_item", map[string]any{"source": "local", "id": id}},
		{"playback_control", map[string]any{"command": "pause"}},
	} {
		res := lanMCPCall(t, h, tc.tool, tc.args, "192.168.31.50:5555", "192.168.31.10:18097", false)
		if !res.IsError || !strings.Contains(res.Text, "playback_disabled") {
			t.Fatalf("LAN %s %v with allow_playback=false = %+v, want playback_disabled", tc.tool, tc.args, res)
		}
	}
}

// TestLANMCPDeviceLinkLANHostAndClientIP: an allowed LAN /mcp play_item
// target=device must return a link based on the LAN request Host (http or
// https), mark reachable_from=lan and bind bind_client_ip to the real LAN
// source IP, and log the issuance without secrets.
func TestLANMCPDeviceLinkLANHostAndClientIP(t *testing.T) {
	const host = "192.168.31.10:18097"
	const clientAddr = "192.168.31.50:5555"
	cfg := streamTestConfig()
	cfg.Agent.Playback.Enabled = true
	cfg.Agent.Stream.Enabled = true
	cfg.Agent.Stream.BindClientIP = true
	d, ids, h, logBuf := lanMCPHarness(t, cfg, true, true)
	id := strconv.FormatInt(ids["m:one"], 10)

	res := lanMCPCall(t, h, "play_item", map[string]any{"source": "local", "id": id, "target": "device"}, clientAddr, host, false)
	if res.IsError {
		t.Fatalf("LAN play_item target=device failed: %s", res.Text)
	}
	var link agent.StreamLink
	if err := json.Unmarshal([]byte(res.Text), &link); err != nil {
		t.Fatalf("stream link JSON: %v (%s)", err, res.Text)
	}
	if link.Target != "device" || link.ReachableFrom != "lan" {
		t.Fatalf("LAN stream link = %+v, want target=device reachable_from=lan", link)
	}
	base := "http://" + host
	if !strings.HasPrefix(link.StreamURL, base+"/api/agent/stream/") {
		t.Fatalf("stream_url = %q, want LAN Host base %q", link.StreamURL, base)
	}

	// bind_client_ip=true bound the token to the real LAN client IP: the same
	// device can fetch it, a different address is refused, and loopback is not
	// accepted even though the in-process caller itself connected from there.
	tok := streamTokenFromURL(t, link.StreamURL, base)
	if rec := serveStream(t, d, http.MethodGet, tok, clientAddr, ""); rec.Code != http.StatusOK || rec.Body.String() != "lan-stream-body" {
		t.Fatalf("LAN device fetch = %d %q, want 200 body", rec.Code, rec.Body.String())
	}
	for _, other := range []string{"192.168.31.99:5555", "127.0.0.1:5555"} {
		if rec := serveStream(t, d, http.MethodGet, tok, other, ""); rec.Code != http.StatusForbidden {
			t.Fatalf("stream fetch from %s = %d, want 403", other, rec.Code)
		}
	}

	// TLS LAN requests produce an https base URL.
	tlsRes := lanMCPCall(t, h, "play_item", map[string]any{"source": "local", "id": id, "target": "device"}, clientAddr, host, true)
	if tlsRes.IsError {
		t.Fatalf("TLS LAN play_item target=device failed: %s", tlsRes.Text)
	}
	if err := json.Unmarshal([]byte(tlsRes.Text), &link); err != nil {
		t.Fatalf("TLS stream link JSON: %v", err)
	}
	if !strings.HasPrefix(link.StreamURL, "https://"+host+"/api/agent/stream/") || link.ReachableFrom != "lan" {
		t.Fatalf("TLS LAN stream link = %+v, want https LAN Host base", link)
	}

	// The issuance audit line records item, LAN origin, expiry and adult flag
	// without the token, URL or file path.
	logged := logBuf.String()
	var issueLine string
	for _, line := range strings.Split(logged, "\n") {
		if strings.Contains(line, "agent stream link issued") {
			issueLine = line
		}
	}
	if issueLine == "" {
		t.Fatalf("missing stream issuance audit log in %q", logged)
	}
	for _, want := range []string{fmt.Sprintf("item_id=%d", ids["m:one"]), "origin=lan", "expires_at=", "adult=false"} {
		if !strings.Contains(issueLine, want) {
			t.Fatalf("audit log %q missing %q", issueLine, want)
		}
	}
	for _, banned := range []string{"api/agent/stream", "movie.mkv", tok} {
		if strings.Contains(logged, banned) {
			t.Fatalf("log leaked %q: %s", banned, logged)
		}
	}
}
