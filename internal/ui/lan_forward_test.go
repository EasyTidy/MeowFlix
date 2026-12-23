package ui

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/EasyTidy/MeowFlix/internal/agent"
)

// loopbackAgentHandler builds the loopback settings router around b plus a
// fresh Bearer session token, without opening a TCP listener.
func loopbackAgentHandler(t *testing.T, b *fakeBackend, log *slog.Logger) (http.Handler, string) {
	t.Helper()
	if log == nil {
		log = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	auth := NewAuth()
	h := &handler{
		b: b, log: log, auth: auth, cookie: "meowflix_session_18096",
		hosts: allowedHosts("127.0.0.1:18096", 18096), eventsHub: NewEventHub(),
	}
	return h.routes(), auth.NewSession()
}

func loopbackRequest(t *testing.T, h http.Handler, token, method, path, body, remoteAddr string, lc *agent.LANContext) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, "http://127.0.0.1:18096/"+strings.TrimLeft(path, "/"), strings.NewReader(body))
	req.RemoteAddr = remoteAddr
	req.Header.Set("Authorization", "Bearer "+token)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if lc != nil {
		raw, _ := json.Marshal(*lc)
		req.Header.Set(agent.LANContextHeader, string(raw))
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// TestLoopbackHonorsForwardedLANContext: an in-process LAN MCP tool call hits
// the loopback agent API with the loopback UI's LAN context header; the
// handlers must apply allow_playback/allow_stream, build links from the
// original LAN Host/scheme and bind the real source IP.
func TestLoopbackHonorsForwardedLANContext(t *testing.T) {
	b := &fakeBackend{path: t.TempDir() + "/meowflix.yaml", playbackOn: true, streamOn: true}
	agentFixture(b)
	h, tok := loopbackAgentHandler(t, b, nil)

	// allow_stream=false, allow_playback=true.
	lcNoStream := agent.LANContext{ClientIP: "192.168.31.50", Host: "192.168.31.10:18097", AllowPlayback: true, AllowStream: false}
	rec := loopbackRequest(t, h, tok, http.MethodGet, "api/agent/targets", "", "127.0.0.1:55555", &lcNoStream)
	if rec.Code != 200 {
		t.Fatalf("targets: %d %s", rec.Code, rec.Body.String())
	}
	var targets agentPlayTargets
	if err := json.Unmarshal(rec.Body.Bytes(), &targets); err != nil {
		t.Fatalf("targets JSON: %v (%s)", err, rec.Body.String())
	}
	if targets.Device.Enabled || !targets.Server.Enabled {
		t.Fatalf("targets with allow_stream=false = %+v", targets)
	}
	rec = loopbackRequest(t, h, tok, http.MethodPost, "api/agent/play", `{"source":"local","id":"1","target":"device"}`, "127.0.0.1:55555", &lcNoStream)
	if rec.Code != 403 || !strings.Contains(rec.Body.String(), `"code":"stream_disabled"`) {
		t.Fatalf("device target with allow_stream=false: %d %s", rec.Code, rec.Body.String())
	}

	// allow_playback=false, allow_stream=true.
	lcNoPlayback := agent.LANContext{ClientIP: "192.168.31.50", Host: "192.168.31.10:18097", AllowPlayback: false, AllowStream: true}
	targets = agentPlayTargets{}
	rec = loopbackRequest(t, h, tok, http.MethodGet, "api/agent/targets", "", "127.0.0.1:55555", &lcNoPlayback)
	if rec.Code != 200 {
		t.Fatalf("targets: %d %s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &targets); err != nil {
		t.Fatalf("targets JSON: %v", err)
	}
	if targets.Server.Enabled || !targets.Device.Enabled {
		t.Fatalf("targets with allow_playback=false = %+v", targets)
	}
	for _, tc := range []struct {
		path, body string
	}{
		{"api/agent/play", `{"source":"local","id":"1","target":"server"}`},
		{"api/agent/play", `{"source":"local","id":"1"}`},
		{"api/agent/playback", `{"command":"pause"}`},
	} {
		rec = loopbackRequest(t, h, tok, http.MethodPost, tc.path, tc.body, "127.0.0.1:55555", &lcNoPlayback)
		if rec.Code != 403 || !strings.Contains(rec.Body.String(), `"code":"playback_disabled"`) {
			t.Fatalf("%s %s with allow_playback=false: %d %s", tc.path, tc.body, rec.Code, rec.Body.String())
		}
	}

	// Both LAN permissions on: no public_base_url uses the forwarded LAN Host,
	// and bind_client_ip receives the real source IP, not the loopback peer.
	lcLAN := agent.LANContext{ClientIP: "192.168.31.50", Host: "192.168.31.10:18097", AllowPlayback: true, AllowStream: true}
	b.issueCalls = nil
	rec = loopbackRequest(t, h, tok, http.MethodPost, "api/agent/stream", `{"source":"local","id":"1"}`, "127.0.0.1:55555", &lcLAN)
	if rec.Code != 200 {
		t.Fatalf("stream with LAN context: %d %s", rec.Code, rec.Body.String())
	}
	var link agent.StreamLink
	if err := json.Unmarshal(rec.Body.Bytes(), &link); err != nil {
		t.Fatalf("stream link JSON: %v (%s)", err, rec.Body.String())
	}
	if link.ReachableFrom != "lan" || !strings.HasPrefix(link.StreamURL, "http://192.168.31.10:18097/api/agent/stream/") {
		t.Fatalf("LAN stream link = %+v", link)
	}
	if len(b.issueCalls) != 1 || b.issueCalls[0].Base != "http://192.168.31.10:18097" || b.issueCalls[0].IP != "192.168.31.50" {
		t.Fatalf("issue calls = %+v", b.issueCalls)
	}

	// Forwarded TLS selects https:// in the link base.
	lcTLS := lcLAN
	lcTLS.TLS = true
	rec = loopbackRequest(t, h, tok, http.MethodPost, "api/agent/play", `{"source":"local","id":"1","target":"device"}`, "127.0.0.1:55555", &lcTLS)
	if rec.Code != 200 {
		t.Fatalf("device target with TLS LAN context: %d %s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &link); err != nil {
		t.Fatalf("stream link JSON: %v", err)
	}
	if !strings.HasPrefix(link.StreamURL, "https://192.168.31.10:18097/api/agent/stream/") {
		t.Fatalf("TLS LAN stream_url = %q, want https LAN host", link.StreamURL)
	}

	// The internal header is only valid from a loopback connection.
	before := len(b.issueCalls)
	rec = loopbackRequest(t, h, tok, http.MethodPost, "api/agent/stream", `{"source":"local","id":"1"}`, "192.168.31.50:5555", &lcLAN)
	if rec.Code != 403 {
		t.Fatalf("non-loopback internal LAN header: %d %s, want 403", rec.Code, rec.Body.String())
	}
	if len(b.issueCalls) != before {
		t.Fatalf("non-loopback internal header issued a link: %+v", b.issueCalls)
	}

	// A malformed header from loopback is refused too.
	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:18096/api/agent/stream", strings.NewReader(`{"source":"local","id":"1"}`))
	req.RemoteAddr = "127.0.0.1:55555"
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(agent.LANContextHeader, "not-json")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 403 {
		t.Fatalf("malformed internal LAN header: %d %s, want 403", rec.Code, rec.Body.String())
	}
}

// TestLANStripsForgedInternalLANHeader: a LAN client must not be able to inject
// the internal loopback header; the LAN middleware strips it and builds the
// real LAN context from the actual connection and listener settings.
func TestLANStripsForgedInternalLANHeader(t *testing.T) {
	b := &fakeBackend{path: t.TempDir() + "/meowflix.yaml"}
	agentFixture(b)
	h := &handler{b: b, log: slog.New(slog.NewTextHandler(io.Discard, nil))}

	var got agent.LANContext
	var gotOK, forged bool
	mcpHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		forged = r.Header.Get(agent.LANContextHeader) != ""
		got, gotOK = agent.LANContextFrom(r.Context())
		w.WriteHeader(http.StatusOK)
	})
	lan := h.LANHandler(LANOptions{Token: "secret", AllowPlayback: true, AllowStream: false}, mcpHandler)

	req := httptest.NewRequest(http.MethodPost, "http://192.168.31.10:18097/mcp", strings.NewReader(`{}`))
	req.RemoteAddr = "192.168.31.50:5555"
	req.Header.Set("Authorization", "Bearer secret")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(agent.LANContextHeader, `{"client_ip":"10.0.0.9","allow_stream":true,"allow_playback":false,"host":"evil.example"}`)
	rec := httptest.NewRecorder()
	lan.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("LAN mcp status = %d %s", rec.Code, rec.Body.String())
	}
	if forged {
		t.Fatal("forged internal LAN header reached the MCP handler")
	}
	if !gotOK {
		t.Fatal("LAN middleware did not attach the LAN context")
	}
	want := agent.LANContext{
		ClientIP:      "192.168.31.50",
		Host:          "192.168.31.10:18097",
		TLS:           false,
		AllowPlayback: true,
		AllowStream:   false,
	}
	if got != want {
		t.Fatalf("LAN context = %+v, want %+v", got, want)
	}
}

func TestStreamIssueAuditLog(t *testing.T) {
	assertIssueLog := func(t *testing.T, logged, origin string, itemID int64) {
		t.Helper()
		var issueLine string
		for _, line := range strings.Split(logged, "\n") {
			if strings.Contains(line, "agent stream link issued") {
				issueLine = line
			}
		}
		if issueLine == "" {
			t.Fatalf("missing stream issue audit log in %q", logged)
		}
		for _, want := range []string{
			fmt.Sprintf("item_id=%d", itemID),
			"origin=" + origin,
			"adult=false",
			"expires_at=",
		} {
			if !strings.Contains(issueLine, want) {
				t.Fatalf("audit log %q missing %q", issueLine, want)
			}
		}
		// The audit line never carries the token, URL, path or target device.
		for _, banned := range []string{"api/agent/stream", "fake.", "/secret/path.mkv", "token="} {
			if strings.Contains(issueLine, banned) {
				t.Fatalf("audit log %q leaks %q", issueLine, banned)
			}
		}
	}

	t.Run("lan", func(t *testing.T) {
		var buf bytes.Buffer
		log := slog.New(slog.NewTextHandler(&buf, nil))
		b := &fakeBackend{path: t.TempDir() + "/meowflix.yaml", playbackOn: true, streamOn: true}
		agentFixture(b)
		h := &handler{b: b, log: log}
		lan := h.LANHandler(LANOptions{Token: "secret", AllowStream: true}, nil)
		req := httptest.NewRequest(http.MethodPost, "http://192.168.31.10:18097/api/agent/stream", strings.NewReader(`{"source":"local","id":"1"}`))
		req.RemoteAddr = "192.168.31.50:5555"
		req.Header.Set("Authorization", "Bearer secret")
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		lan.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("LAN stream: %d %s", rec.Code, rec.Body.String())
		}
		assertIssueLog(t, buf.String(), "lan", 1)
		if strings.Contains(buf.String(), "fake.1") || strings.Contains(buf.String(), "/secret/path.mkv") {
			t.Fatalf("LAN log leaked token/URL/path: %s", buf.String())
		}
	})

	t.Run("local", func(t *testing.T) {
		var buf bytes.Buffer
		log := slog.New(slog.NewTextHandler(&buf, nil))
		b := &fakeBackend{path: t.TempDir() + "/meowflix.yaml", playbackOn: true, streamOn: true}
		agentFixture(b)
		h, tok := loopbackAgentHandler(t, b, log)
		rec := loopbackRequest(t, h, tok, http.MethodPost, "api/agent/stream", `{"source":"local","id":"1"}`, "127.0.0.1:5555", nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("local stream: %d %s", rec.Code, rec.Body.String())
		}
		assertIssueLog(t, buf.String(), "local", 1)
	})
}
