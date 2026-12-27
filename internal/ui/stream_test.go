package ui

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/EasyTidy/MeowFlix/internal/agent"
	"github.com/EasyTidy/MeowFlix/pkg/playback"
	"github.com/EasyTidy/MeowFlix/pkg/scrape"
)

// newStreamLANServer builds a LAN listener around a fake backend whose flags a
// test can tune before the listener starts.
func newStreamLANServer(t *testing.T, cfg LANOptions, configure func(*fakeBackend)) (*httptest.Server, *fakeBackend) {
	t.Helper()
	b := &fakeBackend{path: t.TempDir() + "/meowflix.yaml", playbackOn: true}
	agentFixture(b)
	if configure != nil {
		configure(b)
	}
	h := &handler{b: b, log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	s := httptest.NewServer(h.LANHandler(cfg, nil))
	t.Cleanup(s.Close)
	return s, b
}

// lanStreamRequest sends a JSON request to the LAN listener. token is optional
// (stream serve URLs are bearer capabilities), as is a Host override.
func lanStreamRequest(t *testing.T, url, method, token, body, host string) (int, string, http.Header) {
	t.Helper()
	req, err := http.NewRequest(method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	req.Header.Set("Content-Type", "application/json")
	if host != "" {
		req.Host = host
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(raw), resp.Header
}

func TestStreamHandlerReachability(t *testing.T) {
	s, b := startTest(t)
	agentFixture(b)
	b.streamOn = true

	// Enabled: POST /api/agent/stream returns a StreamLink. With no
	// public_base_url a loopback request must resolve to 127.0.0.1 and be
	// marked local_only.
	code, body := do(t, "POST", s.URL()+"api/agent/stream", `{"source":"local","id":"1"}`, jsonHdr)
	if code != 200 {
		t.Fatalf("stream enabled: %d %s", code, body)
	}
	var link agent.StreamLink
	if err := json.Unmarshal([]byte(body), &link); err != nil {
		t.Fatalf("stream link JSON: %v (%s)", err, body)
	}
	if link.Target != "device" || link.Item.ID != "1" || !link.DirectPlay {
		t.Fatalf("stream link = %+v", link)
	}
	if link.ReachableFrom != "local_only" {
		t.Fatalf("reachable_from = %q, want local_only", link.ReachableFrom)
	}
	if !strings.HasPrefix(link.StreamURL, "http://127.0.0.1:") || !strings.Contains(link.StreamURL, "/api/agent/stream/") {
		t.Fatalf("stream_url = %q, want loopback agent stream URL", link.StreamURL)
	}
	if strings.Contains(body, "/secret/path.mkv") || strings.Contains(body, "paths") {
		t.Fatalf("stream response leaks a file path: %s", body)
	}
	if len(b.issueCalls) != 1 {
		t.Fatalf("issue calls = %+v, want 1", b.issueCalls)
	}
	call := b.issueCalls[0]
	if call.ItemID != 1 || call.IP != "127.0.0.1" {
		t.Fatalf("issue call = %+v, want item 1 from 127.0.0.1", call)
	}
	if !strings.HasPrefix(call.Base, "http://127.0.0.1:") || !strings.HasPrefix(link.StreamURL, call.Base+"/api/agent/stream/") {
		t.Fatalf("issue base = %q, stream_url = %q", call.Base, link.StreamURL)
	}

	// Disabled: 403 stream_disabled, nothing issued.
	b.streamOn = false
	code, body = do(t, "POST", s.URL()+"api/agent/stream", `{"source":"local","id":"1"}`, jsonHdr)
	if code != 403 || !strings.Contains(body, `"code":"stream_disabled"`) {
		t.Fatalf("stream disabled: %d %s, want 403 stream_disabled", code, body)
	}
	if len(b.issueCalls) != 1 {
		t.Fatalf("disabled stream issued a link: %+v", b.issueCalls)
	}
	b.streamOn = true

	// source=emby is not supported by the device stream endpoint.
	code, body = do(t, "POST", s.URL()+"api/agent/stream", `{"source":"emby","id":"e1"}`, jsonHdr)
	if code != 400 || !strings.Contains(body, `"code":"bad_request"`) || !strings.Contains(body, "local") {
		t.Fatalf("emby stream: %d %s, want 400 bad_request naming local", code, body)
	}

	// Malformed requests are bad requests.
	for _, payload := range []string{`not json`, `{"source":"local"}`, `{"source":"local","id":"abc"}`} {
		code, body = do(t, "POST", s.URL()+"api/agent/stream", payload, jsonHdr)
		if code != 400 || !strings.Contains(body, `"code":"bad_request"`) {
			t.Fatalf("bad payload %q: %d %s, want 400 bad_request", payload, code, body)
		}
	}

	// public_base_url takes precedence and is trimmed of a trailing slash.
	b.streamCfg.PublicBaseURL = "http://192.168.31.10:18096/"
	code, body = do(t, "POST", s.URL()+"api/agent/stream", `{"source":"local","id":"1"}`, jsonHdr)
	if code != 200 {
		t.Fatalf("stream with public_base_url: %d %s", code, body)
	}
	if err := json.Unmarshal([]byte(body), &link); err != nil {
		t.Fatalf("stream link JSON: %v (%s)", err, body)
	}
	if link.ReachableFrom != "configured" || !strings.HasPrefix(link.StreamURL, "http://192.168.31.10:18096/api/agent/stream/") {
		t.Fatalf("public base link = %+v", link)
	}
	if got := b.issueCalls[len(b.issueCalls)-1].Base; got != "http://192.168.31.10:18096" {
		t.Fatalf("issue base with public_base_url = %q", got)
	}
	b.streamCfg.PublicBaseURL = ""

	// Private and hidden adult items are reported as not_found without
	// revealing their titles; adult items become issuable only when
	// include_adult is on.
	base := b.local.(agentLib)
	base.items = append(base.items,
		scrape.Item{ID: 3, Kind: scrape.KindMovie, Title: "Private Title", Private: true, Paths: []string{"/private.mkv"}},
		scrape.Item{ID: 4, Kind: scrape.KindMovie, Title: "Adult Title", Adult: true, Paths: []string{"/adult.mkv"}},
	)
	b.local = base
	for _, id := range []string{"3", "4"} {
		code, body = do(t, "POST", s.URL()+"api/agent/stream", `{"source":"local","id":"`+id+`"}`, jsonHdr)
		if code != 404 || !strings.Contains(body, `"code":"not_found"`) {
			t.Fatalf("hidden item %s: %d %s, want 404 not_found", id, code, body)
		}
		if strings.Contains(body, "Private Title") || strings.Contains(body, "Adult Title") {
			t.Fatalf("hidden item %s leaked a title: %s", id, body)
		}
	}
	b.includeAdult = true
	code, body = do(t, "POST", s.URL()+"api/agent/stream", `{"source":"local","id":"4"}`, jsonHdr)
	if code != 200 {
		t.Fatalf("adult stream with include_adult: %d %s", code, body)
	}
	code, body = do(t, "POST", s.URL()+"api/agent/stream", `{"source":"local","id":"3"}`, jsonHdr)
	if code != 404 || !strings.Contains(body, `"code":"not_found"`) {
		t.Fatalf("private stream with include_adult: %d %s, want 404 not_found", code, body)
	}
	b.includeAdult = false

	// Backend errors map onto the documented codes.
	for _, tc := range []struct {
		name   string
		err    error
		status int
		code   string
	}{
		{"not_found", agent.ErrNotFound, 404, "not_found"},
		{"not_playable", agent.ErrStreamNotPlayable, 400, "not_playable"},
		{"client_ip", agent.ErrStreamClientIPRequired, 400, "bad_request"},
		{"internal", errors.New("boom"), 500, "internal_error"},
	} {
		b.issueErr = tc.err
		code, body = do(t, "POST", s.URL()+"api/agent/stream", `{"source":"local","id":"1"}`, jsonHdr)
		if code != tc.status || !strings.Contains(body, `"code":"`+tc.code+`"`) {
			t.Fatalf("%s: %d %s, want %d %s", tc.name, code, body, tc.status, tc.code)
		}
		if strings.Contains(body, "boom") {
			t.Fatalf("%s leaked internal error detail: %s", tc.name, body)
		}
	}
	b.issueErr = nil
}

// TestStreamBaseUsesBoundLoopbackHost: when ui.listen binds [::1] the local
// stream base must point at [::1], not at the unlistened 127.0.0.1.
func TestStreamBaseUsesBoundLoopbackHost(t *testing.T) {
	b := &fakeBackend{path: filepath.Join(t.TempDir(), "meowflix.yaml")}
	agentFixture(b)
	b.streamOn = true
	s, err := Start("[::1]:0", b, NewAuth(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Skipf("IPv6 loopback unavailable: %v", err)
	}
	t.Cleanup(s.Close)
	jar, _ := cookiejar.New(nil)
	prevClient := client
	client = &http.Client{Jar: jar}
	t.Cleanup(func() { client = prevClient })
	if code, _ := do(t, "GET", s.LoginURL(), "", nil); code != 200 {
		t.Fatalf("login: %d", code)
	}

	code, body := do(t, "POST", s.URL()+"api/agent/stream", `{"source":"local","id":"1"}`, jsonHdr)
	if code != 200 {
		t.Fatalf("stream on [::1]: %d %s", code, body)
	}
	var link agent.StreamLink
	if err := json.Unmarshal([]byte(body), &link); err != nil {
		t.Fatalf("stream link JSON: %v (%s)", err, body)
	}
	base := strings.TrimRight(s.URL(), "/")
	if !strings.HasPrefix(base, "http://[::1]:") {
		t.Fatalf("test server URL = %q, want IPv6 loopback", base)
	}
	if !strings.HasPrefix(link.StreamURL, base+"/api/agent/stream/") {
		t.Fatalf("stream_url = %q, want base %q", link.StreamURL, base)
	}
	if strings.Contains(link.StreamURL, "127.0.0.1") {
		t.Fatalf("stream_url = %q, must not point at 127.0.0.1 when listening on [::1]", link.StreamURL)
	}
	if len(b.issueCalls) != 1 || b.issueCalls[0].Base != base {
		t.Fatalf("issue calls = %+v, want base %q", b.issueCalls, base)
	}
}

// TestLANStreamLogRedactsToken: non-canonical paths that bypass the LAN token
// gate for stream serving must still have their token redacted in the log.
func TestLANStreamLogRedactsToken(t *testing.T) {
	var buf bytes.Buffer
	log := slog.New(slog.NewTextHandler(&buf, nil))
	b := &fakeBackend{path: filepath.Join(t.TempDir(), "meowflix.yaml")}
	agentFixture(b)
	h := &handler{b: b, log: log}
	lan := h.LANHandler(LANOptions{Token: "secret"}, nil)

	req := httptest.NewRequest(http.MethodGet, "http://192.168.31.10:18097/api/agent/./stream/super-secret-token", nil)
	rec := httptest.NewRecorder()
	lan.ServeHTTP(rec, req)
	if rec.Code == http.StatusUnauthorized {
		t.Fatalf("non-canonical stream path was rejected by LAN bearer gate: %d", rec.Code)
	}
	logged := buf.String()
	if strings.Contains(logged, "super-secret-token") {
		t.Fatalf("LAN log leaked stream token: %s", logged)
	}
	if !strings.Contains(logged, "/api/agent/stream/<redacted>") {
		t.Fatalf("LAN log did not redact stream path: %s", logged)
	}
}

func TestStreamServeNoSession(t *testing.T) {
	s, b := startTest(t)
	agentFixture(b)

	// The signed stream URL is fetched without any session cookie or bearer.
	req, err := http.NewRequest(http.MethodGet, s.URL()+"api/agent/stream/tok123", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || string(raw) != "agent-stream:tok123" {
		t.Fatalf("sessionless stream: %d %s", resp.StatusCode, raw)
	}
	if len(b.serveCalls) != 1 || b.serveCalls[0] != "tok123" {
		t.Fatalf("serve calls = %+v, want [tok123]", b.serveCalls)
	}

	// HEAD is served through the same handler.
	headReq, _ := http.NewRequest(http.MethodHead, s.URL()+"api/agent/stream/tok456", nil)
	headResp, err := http.DefaultClient.Do(headReq)
	if err != nil {
		t.Fatal(err)
	}
	headResp.Body.Close()
	if headResp.StatusCode != 200 {
		t.Fatalf("HEAD stream: %d, want 200", headResp.StatusCode)
	}

	// Other methods are not served.
	code, _ := do(t, "POST", s.URL()+"api/agent/stream/tok123", "{}", jsonHdr)
	if code != http.StatusMethodNotAllowed {
		t.Fatalf("POST stream serve: %d, want 405", code)
	}
	code, _ = do(t, "GET", s.URL()+"api/agent/stream/", "", nil)
	if code != http.StatusNotFound {
		t.Fatalf("empty stream token: %d, want 404", code)
	}
}

func TestDeviceTargetDoesNotStartServerPlayback(t *testing.T) {
	s, b := agentPlayFixture(t)
	b.streamOn = true

	// Device playback is independent of agent.playback.enabled: with server
	// playback off, target=device still issues a link and touches no player.
	b.playbackOn = false
	code, body := do(t, "POST", s.URL()+"api/agent/play", `{"source":"local","id":"1","target":"device"}`, jsonHdr)
	if code != 200 {
		t.Fatalf("device target: %d %s", code, body)
	}
	var link agent.StreamLink
	if err := json.Unmarshal([]byte(body), &link); err != nil {
		t.Fatalf("device target JSON: %v (%s)", err, body)
	}
	if link.Target != "device" || link.StreamURL == "" || !link.DirectPlay {
		t.Fatalf("device target link = %+v", link)
	}
	if len(b.localPlayed) != 0 || len(b.issueCalls) != 1 || b.issueCalls[0].ItemID != 1 {
		t.Fatalf("device target played=%v issue=%+v", b.localPlayed, b.issueCalls)
	}
	code, body = do(t, "GET", s.URL()+"api/agent/now_playing", "", nil)
	if code != 200 || !strings.Contains(body, `"playing":false`) {
		t.Fatalf("now_playing after device target: %d %s", code, body)
	}

	// An active session is neither interrupted nor reported as busy: target
	// device ignores playback_busy and replace.
	b.localNow = &playback.NowPlaying{ItemID: "1", Title: "电影", Position: 10, Duration: 100}
	code, body = do(t, "POST", s.URL()+"api/agent/play", `{"source":"local","id":"1","target":"device","replace":true,"from_start":true}`, jsonHdr)
	if code != 200 {
		t.Fatalf("device target while playing: %d %s", code, body)
	}
	if b.localNow == nil || b.localNow.Title != "电影" || b.localNow.Position != 10 {
		t.Fatalf("device target changed now_playing: %+v", b.localNow)
	}
	if len(b.localPlayed) != 0 || len(b.issueCalls) != 2 {
		t.Fatalf("busy device target played=%v issue=%+v", b.localPlayed, b.issueCalls)
	}
	b.localNow = nil

	// target=device only supports source=local.
	code, body = do(t, "POST", s.URL()+"api/agent/play", `{"source":"emby","id":"em1","target":"device"}`, jsonHdr)
	if code != 400 || !strings.Contains(body, `"code":"bad_request"`) || !strings.Contains(body, "local") {
		t.Fatalf("emby device target: %d %s, want 400 bad_request naming local", code, body)
	}

	// Unknown target is rejected; target=device still needs the stream switch.
	code, body = do(t, "POST", s.URL()+"api/agent/play", `{"source":"local","id":"1","target":"tv"}`, jsonHdr)
	if code != 400 || !strings.Contains(body, `"code":"bad_request"`) {
		t.Fatalf("unknown target: %d %s, want 400 bad_request", code, body)
	}
	b.streamOn = false
	code, body = do(t, "POST", s.URL()+"api/agent/play", `{"source":"local","id":"1","target":"device"}`, jsonHdr)
	if code != 403 || !strings.Contains(body, `"code":"stream_disabled"`) {
		t.Fatalf("device target stream off: %d %s, want 403 stream_disabled", code, body)
	}
	// Server playback was disabled above, so target=server reports its own gate.
	code, body = do(t, "POST", s.URL()+"api/agent/play", `{"source":"local","id":"1","target":"server"}`, jsonHdr)
	if code != 403 || !strings.Contains(body, `"code":"playback_disabled"`) {
		t.Fatalf("server target playback off: %d %s, want 403 playback_disabled", code, body)
	}

	// target omitted and target=server keep the original server-playback path.
	b.playbackOn = true
	b.streamOn = true
	b.localPlayed = nil
	beforeIssue := len(b.issueCalls)
	code, body = do(t, "POST", s.URL()+"api/agent/play", `{"source":"local","id":"1"}`, jsonHdr)
	if code != 200 || !strings.Contains(body, `"playing"`) {
		t.Fatalf("default target: %d %s", code, body)
	}
	if len(b.localPlayed) != 1 || b.localPlayed[0] != 1 {
		t.Fatalf("default target played = %v, want [1]", b.localPlayed)
	}
	if len(b.issueCalls) != beforeIssue {
		t.Fatalf("default target issued a stream link")
	}
	code, body = do(t, "POST", s.URL()+"api/agent/play", `{"source":"local","id":"1","target":"server"}`, jsonHdr)
	if code != 200 || len(b.localPlayed) != 2 {
		t.Fatalf("server target: %d %s played=%v", code, body, b.localPlayed)
	}
	if len(b.issueCalls) != beforeIssue {
		t.Fatalf("server target issued a stream link")
	}
}

func TestLANStreamDoubleGate(t *testing.T) {
	const tok = "secret"
	cases := []struct {
		name          string
		streamOn      bool
		allowStream   bool
		allowPlayback bool
		wantStream    int
		wantDevice    int
		wantServer    int
	}{
		{"global off", false, true, true, 403, 403, 200},
		{"lan stream off", true, false, true, 403, 403, 200},
		{"lan stream off playback off", true, false, false, 403, 403, 403},
		{"lan stream on playback off", true, true, false, 200, 200, 403},
		{"both on", true, true, true, 200, 200, 200},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s, b := newStreamLANServer(t, LANOptions{Token: tok, AllowStream: tc.allowStream, AllowPlayback: tc.allowPlayback}, func(b *fakeBackend) {
				b.streamOn = tc.streamOn
			})
			host := "192.168.31.10:18097"
			code, body, _ := lanStreamRequest(t, s.URL+"/api/agent/stream", "POST", tok, `{"source":"local","id":"1"}`, host)
			if code != tc.wantStream {
				t.Fatalf("POST /api/agent/stream: %d %s, want %d", code, body, tc.wantStream)
			}
			if tc.wantStream == 200 {
				var link agent.StreamLink
				if err := json.Unmarshal([]byte(body), &link); err != nil {
					t.Fatalf("stream link JSON: %v (%s)", err, body)
				}
				if !strings.HasPrefix(link.StreamURL, "http://"+host+"/api/agent/stream/") {
					t.Fatalf("LAN stream_url = %q, want request Host base", link.StreamURL)
				}
				if link.ReachableFrom != "lan" {
					t.Fatalf("reachable_from = %q, want lan", link.ReachableFrom)
				}
				if len(b.issueCalls) != 1 || b.issueCalls[0].Base != "http://"+host {
					t.Fatalf("LAN issue calls = %+v, want base http://%s", b.issueCalls, host)
				}
			} else if !strings.Contains(body, `"code":"stream_disabled"`) {
				t.Fatalf("stream 403 body = %s, want stream_disabled", body)
			}

			issueBefore := len(b.issueCalls)
			code, body, _ = lanStreamRequest(t, s.URL+"/api/agent/play", "POST", tok, `{"source":"local","id":"1","target":"device"}`, host)
			if code != tc.wantDevice {
				t.Fatalf("play target=device: %d %s, want %d", code, body, tc.wantDevice)
			}
			if tc.wantDevice == 403 && !strings.Contains(body, `"code":"stream_disabled"`) {
				t.Fatalf("device 403 body = %s, want stream_disabled", body)
			}
			if tc.wantDevice == 200 && len(b.issueCalls) != issueBefore+1 {
				t.Fatalf("device target did not issue a link: %+v", b.issueCalls)
			}
			if len(b.localPlayed) != 0 {
				t.Fatalf("LAN device target started server playback: %v", b.localPlayed)
			}

			code, body, _ = lanStreamRequest(t, s.URL+"/api/agent/play", "POST", tok, `{"source":"local","id":"1","target":"server"}`, host)
			if code != tc.wantServer {
				t.Fatalf("play target=server: %d %s, want %d", code, body, tc.wantServer)
			}
			if tc.wantServer == 403 && !strings.Contains(body, `"code":"playback_disabled"`) {
				t.Fatalf("server 403 body = %s, want playback_disabled", body)
			}
		})
	}

	// public_base_url still wins over the LAN request Host.
	s, b := newStreamLANServer(t, LANOptions{Token: tok, AllowStream: true}, func(b *fakeBackend) {
		b.streamOn = true
		b.streamCfg.PublicBaseURL = "https://media.example"
	})
	code, body, _ := lanStreamRequest(t, s.URL+"/api/agent/stream", "POST", tok, `{"source":"local","id":"1"}`, "192.168.31.10:18097")
	if code != 200 {
		t.Fatalf("LAN public base: %d %s", code, body)
	}
	var link agent.StreamLink
	if err := json.Unmarshal([]byte(body), &link); err != nil {
		t.Fatalf("stream link JSON: %v (%s)", err, body)
	}
	if link.ReachableFrom != "configured" || !strings.HasPrefix(link.StreamURL, "https://media.example/api/agent/stream/") {
		t.Fatalf("LAN public base link = %+v", link)
	}
	if b.issueCalls[0].Base != "https://media.example" {
		t.Fatalf("LAN public base issue = %+v", b.issueCalls)
	}

	// The stream serve path accepts only the signed URL: no LAN bearer token
	// is needed for GET, while every other path still enforces it.
	code, body, _ = lanStreamRequest(t, s.URL+"/api/agent/stream/signed.token", "GET", "", "", "")
	if code != 200 || body != "agent-stream:signed.token" {
		t.Fatalf("LAN stream serve without bearer: %d %s", code, body)
	}
	// The optional trailing file name (for the player's display title) is
	// accepted and ignored for authorization: the token alone decides.
	code, body, _ = lanStreamRequest(t, s.URL+"/api/agent/stream/signed.token/movie.mkv", "GET", "", "", "")
	if code != 200 || body != "agent-stream:signed.token" {
		t.Fatalf("LAN stream serve with file name: %d %s", code, body)
	}
	code, _, _ = lanStreamRequest(t, s.URL+"/api/agent/stream/signed.token", "POST", "", "{}", "")
	if code != 401 {
		t.Fatalf("LAN POST stream serve without bearer: %d, want 401", code)
	}
	code, _, _ = lanStreamRequest(t, s.URL+"/api/agent/play", "POST", "", `{"source":"local","id":"1","target":"device"}`, "")
	if code != 401 {
		t.Fatalf("LAN play without bearer: %d, want 401", code)
	}
}

func TestStreamRevokeAll(t *testing.T) {
	s, b := startTest(t)
	agentFixture(b)
	b.streamOn = true

	code, body := do(t, "POST", s.URL()+"api/agent/stream-revoke", "{}", jsonHdr)
	if code != 200 || !strings.Contains(body, `"ok":true`) {
		t.Fatalf("revoke: %d %s, want 200 ok", code, body)
	}
	if b.revokeCalls != 1 {
		t.Fatalf("revoke calls = %d, want 1", b.revokeCalls)
	}

	b.revokeErr = errors.New("boom")
	code, body = do(t, "POST", s.URL()+"api/agent/stream-revoke", "{}", jsonHdr)
	if code != 500 || !strings.Contains(body, `"code":"revoke_failed"`) {
		t.Fatalf("revoke failure: %d %s, want 500 revoke_failed", code, body)
	}
	b.revokeErr = nil

	// The revoke endpoint exists only on the loopback settings server; on LAN
	// it is not routed at all.
	lanS, lanB := newStreamLANServer(t, LANOptions{Token: "secret", AllowStream: true}, nil)
	code, body, _ = lanStreamRequest(t, lanS.URL+"/api/agent/stream-revoke", "POST", "secret", "{}", "")
	if code != 404 {
		t.Fatalf("LAN revoke: %d %s, want 404", code, body)
	}
	if lanB.revokeCalls != 0 {
		t.Fatalf("LAN revoke reached backend: %d", lanB.revokeCalls)
	}
}

func TestListPlayTargets(t *testing.T) {
	s, b := startTest(t)
	agentFixture(b)

	type targetsResp struct {
		Server struct {
			Enabled bool `json:"enabled"`
		} `json:"server"`
		Device struct {
			Enabled          bool `json:"enabled"`
			PublicBaseURLSet bool `json:"public_base_url_set"`
		} `json:"device"`
		Hints []string `json:"hints"`
	}
	get := func(t *testing.T, url string, hdr map[string]string) targetsResp {
		t.Helper()
		code, body := do(t, "GET", url+"api/agent/targets", "", hdr)
		if code != 200 {
			t.Fatalf("targets: %d %s", code, body)
		}
		var out targetsResp
		if err := json.Unmarshal([]byte(body), &out); err != nil {
			t.Fatalf("targets JSON: %v (%s)", err, body)
		}
		if len(out.Hints) == 0 {
			t.Fatalf("targets hints empty: %s", body)
		}
		for _, hint := range out.Hints {
			if strings.TrimSpace(hint) == "" {
				t.Fatalf("targets has an empty hint: %s", body)
			}
		}
		return out
	}

	got := get(t, s.URL(), nil)
	if got.Server.Enabled || got.Device.Enabled || got.Device.PublicBaseURLSet {
		t.Fatalf("default targets = %+v, want all off", got)
	}
	b.playbackOn = true
	if got = get(t, s.URL(), nil); !got.Server.Enabled || got.Device.Enabled {
		t.Fatalf("playback on targets = %+v", got)
	}
	b.streamOn = true
	if got = get(t, s.URL(), nil); !got.Server.Enabled || !got.Device.Enabled || got.Device.PublicBaseURLSet {
		t.Fatalf("stream on targets = %+v", got)
	}
	b.streamCfg.PublicBaseURL = "http://192.168.31.10:18096"
	if got = get(t, s.URL(), nil); !got.Device.PublicBaseURLSet {
		t.Fatalf("public base targets = %+v", got)
	}

	// On the LAN listener the effective permissions include allow_*.
	lanS, _ := newStreamLANServer(t, LANOptions{Token: "secret"}, func(b *fakeBackend) {
		b.playbackOn = true
		b.streamOn = true
	})
	code, body, _ := lanStreamRequest(t, lanS.URL+"/api/agent/targets", "GET", "secret", "", "")
	if code != 200 {
		t.Fatalf("LAN targets: %d %s", code, body)
	}
	var lanTargets targetsResp
	if err := json.Unmarshal([]byte(body), &lanTargets); err != nil {
		t.Fatalf("LAN targets JSON: %v (%s)", err, body)
	}
	if lanTargets.Server.Enabled || lanTargets.Device.Enabled || lanTargets.Device.PublicBaseURLSet {
		t.Fatalf("LAN targets with allow_* off = %+v", lanTargets)
	}

	lanS2, _ := newStreamLANServer(t, LANOptions{Token: "secret", AllowPlayback: true, AllowStream: true}, func(b *fakeBackend) {
		b.playbackOn = true
		b.streamOn = true
		b.streamCfg.PublicBaseURL = "https://media.example"
	})
	code, body, _ = lanStreamRequest(t, lanS2.URL+"/api/agent/targets", "GET", "secret", "", "")
	if code != 200 {
		t.Fatalf("LAN targets allow: %d %s", code, body)
	}
	lanTargets = targetsResp{}
	if err := json.Unmarshal([]byte(body), &lanTargets); err != nil {
		t.Fatalf("LAN targets JSON: %v (%s)", err, body)
	}
	if !lanTargets.Server.Enabled || !lanTargets.Device.Enabled || !lanTargets.Device.PublicBaseURLSet {
		t.Fatalf("LAN targets with allow_* on = %+v", lanTargets)
	}
}
