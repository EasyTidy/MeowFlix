package ui

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/EasyTidy/MeowFlix/internal/config"
	"github.com/EasyTidy/MeowFlix/internal/private"
	"github.com/EasyTidy/MeowFlix/internal/winhello"
)

func decodeStatus(t *testing.T, body string) PrivateStatus {
	t.Helper()
	var st PrivateStatus
	if err := json.Unmarshal([]byte(body), &st); err != nil {
		t.Fatalf("status JSON: %v (%s)", err, body)
	}
	return st
}

// hookVerify replaces winhello.VerifyFunc for the duration of one test.
func hookVerify(t *testing.T, fn func() error) *int {
	t.Helper()
	orig := winhello.VerifyFunc
	t.Cleanup(func() { winhello.VerifyFunc = orig })
	calls := new(int)
	winhello.VerifyFunc = func() error {
		*calls++
		return fn()
	}
	return calls
}

func TestPrivateRoutes(t *testing.T) {
	s, b := startTest(t)
	b.privatePassword = "secret"
	b.privateHelloAvailable = true
	b.privateAutoLock = 15

	// 1) Status exposes the full status shape even when fields are false/zero.
	code, body := do(t, "GET", s.URL()+"api/private/status", "", nil)
	if code != http.StatusOK {
		t.Fatalf("status: %d %s", code, body)
	}
	for _, key := range []string{`"enabled"`, `"locked"`, `"hello_available"`, `"hello_enabled"`, `"auto_lock_minutes"`, `"last_activity"`} {
		if !strings.Contains(body, key) {
			t.Fatalf("status JSON missing %s: %s", key, body)
		}
	}
	st := decodeStatus(t, body)
	if !st.Enabled || !st.Locked || !st.HelloAvailable || st.HelloEnabled || st.AutoLockMinutes != 15 || st.LastActivity != 0 {
		t.Fatalf("initial status = %+v", st)
	}

	// Unlock with the password.
	code, body = do(t, "POST", s.URL()+"api/private/unlock", `{"method":"password","password":"secret"}`, jsonHdr)
	if code != http.StatusOK {
		t.Fatalf("unlock: %d %s", code, body)
	}
	if st = decodeStatus(t, body); st.Locked {
		t.Fatalf("unlock status still locked: %+v", st)
	}
	if !b.PrivateUnlocked() {
		t.Fatal("unlock did not reach the backend")
	}
	code, body = do(t, "GET", s.URL()+"api/private/status", "", nil)
	if code != http.StatusOK || !strings.Contains(body, `"locked":false`) {
		t.Fatalf("status after unlock: %d %s", code, body)
	}

	// Lock.
	code, body = do(t, "POST", s.URL()+"api/private/lock", `{}`, jsonHdr)
	if code != http.StatusOK {
		t.Fatalf("lock: %d %s", code, body)
	}
	if st = decodeStatus(t, body); !st.Locked || b.PrivateUnlocked() {
		t.Fatalf("lock status = %+v unlocked=%v", st, b.PrivateUnlocked())
	}

	// Change password: wrong old password -> 401 unlock_failed.
	code, body = do(t, "POST", s.URL()+"api/private/password", `{"old_password":"wrong","new_password":"newpass1"}`, jsonHdr)
	if code != http.StatusUnauthorized || !strings.Contains(body, `"code":"unlock_failed"`) {
		t.Fatalf("wrong old password: %d %s, want 401 unlock_failed", code, body)
	}
	// Weak new password -> 400 bad_request.
	code, body = do(t, "POST", s.URL()+"api/private/password", `{"old_password":"secret","new_password":"abc"}`, jsonHdr)
	if code != http.StatusBadRequest || !strings.Contains(body, `"code":"bad_request"`) {
		t.Fatalf("weak password: %d %s, want 400 bad_request", code, body)
	}
	// Correct old password changes it and returns the latest status.
	code, body = do(t, "POST", s.URL()+"api/private/password", `{"old_password":"secret","new_password":"newpass1"}`, jsonHdr)
	if code != http.StatusOK {
		t.Fatalf("change password: %d %s", code, body)
	}
	if b.privatePassword != "newpass1" {
		t.Fatalf("password not changed: %q", b.privatePassword)
	}
	// The old password no longer unlocks; the new one does.
	code, body = do(t, "POST", s.URL()+"api/private/unlock", `{"method":"password","password":"secret"}`, jsonHdr)
	if code != http.StatusUnauthorized || !strings.Contains(body, `"code":"unlock_failed"`) {
		t.Fatalf("old password unlock: %d %s", code, body)
	}
	code, body = do(t, "POST", s.URL()+"api/private/unlock", `{"method":"password","password":"newpass1"}`, jsonHdr)
	if code != http.StatusOK {
		t.Fatalf("new password unlock: %d %s", code, body)
	}

	// Windows Hello toggle: enabling verifies with Windows Hello first,
	// disabling does not need another prompt.
	calls := hookVerify(t, func() error { return nil })
	code, body = do(t, "POST", s.URL()+"api/private/hello", `{"enabled":true}`, jsonHdr)
	if code != http.StatusOK {
		t.Fatalf("enable hello: %d %s", code, body)
	}
	if st = decodeStatus(t, body); !st.HelloEnabled || !st.HelloAvailable {
		t.Fatalf("enable hello status = %+v", st)
	}
	if *calls != 1 {
		t.Fatalf("enable hello Verify calls = %d, want 1", *calls)
	}
	code, body = do(t, "POST", s.URL()+"api/private/hello", `{"enabled":false}`, jsonHdr)
	if code != http.StatusOK {
		t.Fatalf("disable hello: %d %s", code, body)
	}
	if st = decodeStatus(t, body); st.HelloEnabled {
		t.Fatalf("disable hello status = %+v", st)
	}
	if *calls != 1 {
		t.Fatalf("disable hello must not prompt, Verify calls = %d", *calls)
	}

	// Unlock with Windows Hello: Verify runs before the backend unlock.
	code, body = do(t, "POST", s.URL()+"api/private/hello", `{"enabled":true}`, jsonHdr)
	if code != http.StatusOK {
		t.Fatalf("re-enable hello: %d %s", code, body)
	}
	if code, body = do(t, "POST", s.URL()+"api/private/lock", `{}`, jsonHdr); code != http.StatusOK {
		t.Fatalf("lock: %d %s", code, body)
	}
	code, body = do(t, "POST", s.URL()+"api/private/unlock", `{"method":"hello"}`, jsonHdr)
	if code != http.StatusOK {
		t.Fatalf("hello unlock: %d %s", code, body)
	}
	if st = decodeStatus(t, body); st.Locked || !b.PrivateUnlocked() {
		t.Fatalf("hello unlock status = %+v unlocked=%v", st, b.PrivateUnlocked())
	}
}

func TestPrivateUnlockErrors(t *testing.T) {
	s, b := startTest(t)
	b.privatePassword = "secret"

	// Malformed / unknown method -> 400 bad_request.
	code, body := do(t, "POST", s.URL()+"api/private/unlock", `{"method":"magic"}`, jsonHdr)
	if code != http.StatusBadRequest || !strings.Contains(body, `"code":"bad_request"`) {
		t.Fatalf("unknown method: %d %s", code, body)
	}
	code, body = do(t, "POST", s.URL()+"api/private/unlock", `not json`, jsonHdr)
	if code != http.StatusBadRequest || !strings.Contains(body, `"code":"bad_request"`) {
		t.Fatalf("bad JSON: %d %s", code, body)
	}
	if b.PrivateUnlocked() {
		t.Fatal("rejected requests must not unlock")
	}

	// Five wrong passwords -> 401 unlock_failed each; the next attempt is rate limited.
	for i := 1; i <= 5; i++ {
		code, body = do(t, "POST", s.URL()+"api/private/unlock", `{"method":"password","password":"wrong"}`, jsonHdr)
		if code != http.StatusUnauthorized || !strings.Contains(body, `"code":"unlock_failed"`) {
			t.Fatalf("wrong password #%d: %d %s, want 401 unlock_failed", i, code, body)
		}
	}
	code, body = do(t, "POST", s.URL()+"api/private/unlock", `{"method":"password","password":"secret"}`, jsonHdr)
	if code != http.StatusTooManyRequests || !strings.Contains(body, `"code":"rate_limited"`) {
		t.Fatalf("after 5 failures: %d %s, want 429 rate_limited", code, body)
	}
	if b.PrivateUnlocked() {
		t.Fatal("rate limited unlock must not unlock")
	}

	// Hello verification failing with unavailable -> 409 hello_unavailable.
	// Hello must be enabled on the backend so the request reaches Verify.
	b.privateFails = 0
	b.privateHello = true
	unavailCalls := hookVerify(t, func() error { return winhello.ErrUnavailable })
	code, body = do(t, "POST", s.URL()+"api/private/unlock", `{"method":"hello"}`, jsonHdr)
	if code != http.StatusConflict || !strings.Contains(body, `"code":"hello_unavailable"`) {
		t.Fatalf("hello unavailable: %d %s, want 409 hello_unavailable", code, body)
	}
	if *unavailCalls != 1 {
		t.Fatalf("hello unavailable Verify calls = %d, want 1", *unavailCalls)
	}
	if b.PrivateUnlocked() {
		t.Fatal("unavailable hello must not unlock")
	}
	// Canceled prompt is not an unlock; it carries its own code so the UI does
	// not show "wrong password", and the backend is not called.
	calls := hookVerify(t, func() error { return winhello.ErrCanceled })
	code, body = do(t, "POST", s.URL()+"api/private/unlock", `{"method":"hello"}`, jsonHdr)
	if code != http.StatusUnauthorized || !strings.Contains(body, `"code":"hello_canceled"`) {
		t.Fatalf("hello canceled: %d %s, want 401 hello_canceled", code, body)
	}
	if *calls != 1 || b.PrivateUnlocked() {
		t.Fatalf("canceled hello: calls=%d unlocked=%v", *calls, b.PrivateUnlocked())
	}
	// Other prompt failures use hello_failed too, never unlock_failed.
	failedCalls := hookVerify(t, func() error { return winhello.ErrFailed })
	code, body = do(t, "POST", s.URL()+"api/private/unlock", `{"method":"hello"}`, jsonHdr)
	if code != http.StatusUnauthorized || !strings.Contains(body, `"code":"hello_failed"`) {
		t.Fatalf("hello failed: %d %s, want 401 hello_failed", code, body)
	}
	if *failedCalls != 1 || b.PrivateUnlocked() {
		t.Fatalf("failed hello: calls=%d unlocked=%v", *failedCalls, b.PrivateUnlocked())
	}
	// Hello disabled on the backend -> 409 hello_unavailable without prompting.
	noPrompt := hookVerify(t, func() error { return nil })
	b.privateHello = false
	code, body = do(t, "POST", s.URL()+"api/private/unlock", `{"method":"hello"}`, jsonHdr)
	if code != http.StatusConflict || !strings.Contains(body, `"code":"hello_unavailable"`) {
		t.Fatalf("hello disabled: %d %s, want 409 hello_unavailable", code, body)
	}
	if *noPrompt != 0 {
		t.Fatalf("hello disabled must not prompt, Verify calls = %d", *noPrompt)
	}
	if b.PrivateUnlocked() {
		t.Fatal("hello unlock with hello disabled must not unlock")
	}
}

func TestPrivateHelloRequiresPassword(t *testing.T) {
	s, b := startTest(t)
	calls := hookVerify(t, func() error { return nil })
	code, body := do(t, "POST", s.URL()+"api/private/hello", `{"enabled":true}`, jsonHdr)
	if code != http.StatusBadRequest || !strings.Contains(body, `"code":"bad_request"`) {
		t.Fatalf("hello without password: %d %s, want 400 bad_request", code, body)
	}
	if *calls != 1 {
		t.Fatalf("hello enable Verify calls = %d, want 1", *calls)
	}
	if b.privateHello {
		t.Fatal("hello enabled without a password")
	}
}

func TestPrivateResetRequiresUnlock(t *testing.T) {
	s, b := startTest(t)
	b.privatePassword = "secret"
	b.privateHello = true

	code, body := do(t, "POST", s.URL()+"api/private/reset", `{}`, jsonHdr)
	if code != http.StatusForbidden || !strings.Contains(body, `"code":"private_locked"`) {
		t.Fatalf("reset while locked: %d %s, want 403 private_locked", code, body)
	}
	if !strings.Contains(strings.ToLower(body), "locked") {
		t.Fatalf("reset while locked message should explain the lock: %s", body)
	}
	if b.privatePassword != "secret" {
		t.Fatal("locked reset cleared the password")
	}

	code, body = do(t, "POST", s.URL()+"api/private/unlock", `{"method":"password","password":"secret"}`, jsonHdr)
	if code != http.StatusOK {
		t.Fatalf("unlock: %d %s", code, body)
	}
	code, body = do(t, "POST", s.URL()+"api/private/reset", `{}`, jsonHdr)
	if code != http.StatusOK {
		t.Fatalf("reset unlocked: %d %s", code, body)
	}
	if st := decodeStatus(t, body); !st.Locked || st.HelloEnabled {
		t.Fatalf("reset status = %+v", st)
	}
	if b.privatePassword != "" || b.privateHello || b.PrivateUnlocked() {
		t.Fatalf("reset left state: password=%q hello=%v unlocked=%v", b.privatePassword, b.privateHello, b.PrivateUnlocked())
	}
	// With no password set, unlocking reports bad_request (no password).
	code, body = do(t, "POST", s.URL()+"api/private/unlock", `{"method":"password","password":"secret"}`, jsonHdr)
	if code != http.StatusBadRequest || !strings.Contains(body, `"code":"bad_request"`) {
		t.Fatalf("unlock after reset: %d %s, want 400 bad_request", code, body)
	}
}

func TestPrivateRoutesNotOnLAN(t *testing.T) {
	b := &fakeBackend{}
	b.privatePassword = "secret"
	h := NewLANHandler(b, slog.New(slog.NewTextHandler(io.Discard, nil)), LANOptions{Token: "tok"}, nil)
	srv := httptest.NewServer(h)
	defer srv.Close()

	send := func(method, path, body string) int {
		t.Helper()
		req, err := http.NewRequest(method, srv.URL+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer tok")
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		_, _ = io.Copy(io.Discard, resp.Body)
		return resp.StatusCode
	}

	if code := send("GET", "/api/private/status", ""); code != http.StatusNotFound {
		t.Fatalf("LAN GET /api/private/status = %d, want 404", code)
	}
	if code := send("POST", "/api/private/unlock", `{"method":"password","password":"secret"}`); code != http.StatusNotFound {
		t.Fatalf("LAN POST /api/private/unlock = %d, want 404", code)
	}
	if code := send("POST", "/api/private/lock", `{}`); code != http.StatusNotFound {
		t.Fatalf("LAN POST /api/private/lock = %d, want 404", code)
	}
	if b.PrivateUnlocked() {
		t.Fatal("LAN request must not reach the private backend")
	}
}

func TestPrivateUnlockBroadcastsEvent(t *testing.T) {
	b := &fakeBackend{}
	b.privatePassword = "secret"
	hub := NewEventHub()
	h := &handler{b: b, log: slog.New(slog.NewTextHandler(io.Discard, nil)), auth: NewAuth(), eventsHub: hub}
	mux := http.NewServeMux()
	h.privateRoutes(mux)
	ch, _, cancel := hub.Subscribe()
	defer cancel()

	post := func(path, body string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest("POST", path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}
	waitEvent := func(wantLocked bool) {
		t.Helper()
		select {
		case ev := <-ch:
			if ev.Name != EventPrivate {
				t.Fatalf("event name = %q, want %q", ev.Name, EventPrivate)
			}
			raw, err := json.Marshal(ev.Data)
			if err != nil {
				t.Fatal(err)
			}
			var got map[string]any
			if err := json.Unmarshal(raw, &got); err != nil {
				t.Fatalf("event data: %v (%s)", err, raw)
			}
			if got["type"] != "private" || got["locked"] != wantLocked {
				t.Fatalf("event data = %s, want type=private locked=%v", raw, wantLocked)
			}
		case <-time.After(time.Second):
			t.Fatalf("no event published")
		}
	}

	if rec := post("/api/private/unlock", `{"method":"password","password":"secret"}`); rec.Code != http.StatusOK {
		t.Fatalf("unlock: %d %s", rec.Code, rec.Body.String())
	}
	waitEvent(false)
	if rec := post("/api/private/lock", `{}`); rec.Code != http.StatusOK {
		t.Fatalf("lock: %d %s", rec.Code, rec.Body.String())
	}
	waitEvent(true)
}

func TestPrivateConfigRoundTrip(t *testing.T) {
	s, b := startTest(t)

	// Fresh config includes the private section with safe defaults.
	code, body := do(t, "GET", s.URL()+"api/config", "", nil)
	if code != http.StatusOK || !strings.Contains(body, `"private":`) {
		t.Fatalf("config without private section: %d %s", code, body)
	}

	put := `{"server":{"enabled":false},"private":{"enabled":true,"auto_lock_minutes":25,"hide_when_locked":true}}`
	code, body = do(t, "PUT", s.URL()+"api/config", put, jsonHdr)
	if code != http.StatusOK {
		t.Fatalf("put private config: %d %s", code, body)
	}
	if b.reloads.Load() != 1 {
		t.Fatalf("private config save reloads = %d, want 1", b.reloads.Load())
	}
	code, body = do(t, "GET", s.URL()+"api/config", "", nil)
	if code != http.StatusOK {
		t.Fatalf("get config: %d %s", code, body)
	}
	var doc struct {
		Config struct {
			Private config.PrivateConfig `json:"private"`
		} `json:"config"`
	}
	if err := json.Unmarshal([]byte(body), &doc); err != nil {
		t.Fatalf("config JSON: %v (%s)", err, body)
	}
	want := config.PrivateConfig{Enabled: true, AutoLockMinutes: 25, HideWhenLocked: true}
	if doc.Config.Private != want {
		t.Fatalf("private config = %+v, want %+v", doc.Config.Private, want)
	}

	// hide_when_locked is fixed at true and auto_lock_minutes is capped.
	for _, bad := range []string{
		`{"private":{"enabled":true,"auto_lock_minutes":25,"hide_when_locked":false}}`,
		`{"private":{"enabled":true,"auto_lock_minutes":1441,"hide_when_locked":true}}`,
		`{"private":{"enabled":true,"auto_lock_minutes":-1,"hide_when_locked":true}}`,
	} {
		code, body = do(t, "PUT", s.URL()+"api/config", bad, jsonHdr)
		if code != http.StatusUnprocessableEntity {
			t.Fatalf("invalid private config %s: %d %s, want 422", bad, code, body)
		}
	}
	if b.reloads.Load() != 1 {
		t.Fatalf("invalid config must not reload: reloads=%d", b.reloads.Load())
	}

	// A save that omits the private section keeps the stored values.
	code, body = do(t, "PUT", s.URL()+"api/config", `{"players":{"default":"mpv"}}`, jsonHdr)
	if code != http.StatusOK {
		t.Fatalf("partial save: %d %s", code, body)
	}
	code, body = do(t, "GET", s.URL()+"api/config", "", nil)
	if err := json.Unmarshal([]byte(body), &doc); err != nil {
		t.Fatalf("config JSON after partial save: %v (%s)", err, body)
	}
	if doc.Config.Private != want {
		t.Fatalf("private config after partial save = %+v, want %+v", doc.Config.Private, want)
	}
}

func TestPrivateTouchOnlyOnLocalUIActivity(t *testing.T) {
	s, b := startTest(t)
	b.privateUnlocked = true
	b.touchCalls = 0

	// Passive polls and agent reads do not extend the unlocked session, so a
	// window left open still auto-locks after the idle timeout.
	for _, path := range []string{"api/status", "api/scrape/status", "api/private/status", "api/agent/overview"} {
		if code, body := do(t, "GET", s.URL()+path, "", nil); code != 200 {
			t.Fatalf("GET %s: %d %s", path, code, body)
		}
	}
	if b.touchCalls != 0 {
		t.Fatalf("passive polls touched the private timer %d times", b.touchCalls)
	}

	// Authenticated local UI operations refresh the idle timer.
	if code, body := do(t, "GET", s.URL()+"api/config", "", nil); code != 200 {
		t.Fatalf("get config: %d %s", code, body)
	}
	if b.touchCalls != 1 {
		t.Fatalf("local UI GET touch calls = %d, want 1", b.touchCalls)
	}
	if code, body := do(t, "POST", s.URL()+"api/reload", `{}`, jsonHdr); code != 200 {
		t.Fatalf("reload: %d %s", code, body)
	}
	if b.touchCalls != 2 {
		t.Fatalf("local UI POST touch calls = %d, want 2", b.touchCalls)
	}

	// Built-in player progress heartbeats (including paused:true ticks) do not
	// extend the idle timer; otherwise a paused player would never auto-lock.
	if code, body := do(t, "POST", s.URL()+"api/playback/sessions/1/progress",
		`{"position":12,"duration":100,"paused":true}`, jsonHdr); code != 200 {
		t.Fatalf("progress heartbeat: %d %s", code, body)
	}
	if b.touchCalls != 2 {
		t.Fatalf("progress heartbeat touched the private timer: calls=%d, want 2", b.touchCalls)
	}
	// Explicit playback controls still refresh the timer.
	if code, body := do(t, "POST", s.URL()+"api/local/playstate",
		`{"command":"Pause"}`, jsonHdr); code != 200 {
		t.Fatalf("playstate: %d %s", code, body)
	}
	if b.touchCalls != 3 {
		t.Fatalf("explicit playstate touch calls = %d, want 3", b.touchCalls)
	}

	// Unauthenticated local requests never touch.
	before := b.touchCalls
	resp, err := http.Get(s.URL() + "api/config")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized || b.touchCalls != before {
		t.Fatalf("unauthenticated local GET: status=%d touchCalls=%d, want 401 and unchanged %d",
			resp.StatusCode, b.touchCalls, before)
	}

	// LAN requests (and their agent routes) never touch the local unlock state.
	lan := NewLANHandler(b, slog.New(slog.NewTextHandler(io.Discard, nil)), LANOptions{Token: "tok"}, nil)
	srv := httptest.NewServer(lan)
	defer srv.Close()
	req, err := http.NewRequest("GET", srv.URL+"/api/agent/overview", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer tok")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("LAN agent overview: %d", resp.StatusCode)
	}
	if b.touchCalls != before {
		t.Fatalf("LAN request touched the private timer: %d, want %d", b.touchCalls, before)
	}
}

func TestSourceStreamTokenPrivateLockedResponse(t *testing.T) {
	s, b := startTest(t)
	b.streamTokenErr = private.ErrLocked
	code, body := do(t, "POST", s.URL()+"api/local/sources/1/stream-token",
		`{"path":"/secret.mkv","ttl_seconds":60}`, jsonHdr)
	if code != http.StatusForbidden || !strings.Contains(body, `"code":"private_locked"`) {
		t.Fatalf("locked private stream token: %d %s, want 403 private_locked", code, body)
	}
	b.streamTokenErr = nil
	code, body = do(t, "POST", s.URL()+"api/local/sources/1/stream-token",
		`{"path":"/public.mkv","ttl_seconds":60}`, jsonHdr)
	if code != http.StatusOK || !strings.Contains(body, `"token":"abc.def"`) {
		t.Fatalf("public stream token: %d %s", code, body)
	}
}
