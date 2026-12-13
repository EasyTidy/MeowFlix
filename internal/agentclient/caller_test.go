package agentclient

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/EasyTidy/MeowFlix/internal/instance"
)

// fakeDaemon is a settings server that can be "restarted": rotating the key
// and token makes the cached session stale, exactly as a real restart does.
type fakeDaemon struct {
	srv *httptest.Server

	mu       sync.Mutex
	key      string
	token    string
	sessions int
}

func newFakeDaemon(t *testing.T, key, token string) *fakeDaemon {
	t.Helper()
	d := &fakeDaemon{key: key, token: token}
	d.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		d.mu.Lock()
		key, token := d.key, d.token
		d.mu.Unlock()
		switch r.URL.Path {
		case "/api/session":
			if r.Header.Get("X-MeowFlix-Launch-Key") != key {
				http.Error(w, `{"error":"bad launch key","code":"unauthorized"}`, http.StatusUnauthorized)
				return
			}
			d.mu.Lock()
			d.sessions++
			d.mu.Unlock()
			w.Write([]byte(`{"token":"` + token + `"}`))
		case "/api/agent/overview":
			if r.Header.Get("Authorization") != "Bearer "+token {
				http.Error(w, `{"error":"session required","code":"unauthorized"}`, http.StatusUnauthorized)
				return
			}
			w.Write([]byte(`{"titles":0}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(d.srv.Close)
	return d
}

// restart issues a new launch key and token behind the same address.
func (d *fakeDaemon) restart(cfgPath, key, token string) {
	d.mu.Lock()
	d.key, d.token = key, token
	d.mu.Unlock()
	writeRecord(d.srv.URL, cfgPath, key)
}

func (d *fakeDaemon) sessionCount() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.sessions
}

// writeRecord writes the record this test process owns, the same shape the
// daemon writes for itself.
func writeRecord(url, cfgPath, key string) {
	_ = instance.Write(cfgPath, instance.Record{PID: os.Getpid(), URL: url, Key: key, Config: cfgPath})
}

func codeIs(err error, want string) bool {
	var e *Error
	return errors.As(err, &e) && e.Code == want
}

func TestRunningSkipsOurOwnRecord(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "meowflix.yaml")
	d := newFakeDaemon(t, "key1", "tok1")
	writeRecord(d.srv.URL, cfg, "key1")

	if _, err := New(cfg); !codeIs(err, "daemon_not_running") {
		t.Fatalf("New should skip our own record, got %v", err)
	}
	c, err := NewInProcess(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Call(context.Background(), "library_overview", nil); err != nil {
		t.Fatal(err)
	}
}

func TestCallerWaitsForTheDaemon(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "meowflix.yaml")
	caller := NewInProcessCaller(cfg)
	// No record yet: the LAN listener can be up before the settings server.
	if _, err := caller.Call(context.Background(), "library_overview", nil); !codeIs(err, "daemon_not_running") {
		t.Fatalf("want daemon_not_running, got %v", err)
	}
	d := newFakeDaemon(t, "key1", "tok1")
	writeRecord(d.srv.URL, cfg, "key1")
	if _, err := caller.Call(context.Background(), "library_overview", nil); err != nil {
		t.Fatal(err)
	}
}

func TestCallerReopensTheSessionAfterARestart(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "meowflix.yaml")
	d := newFakeDaemon(t, "key1", "tok1")
	writeRecord(d.srv.URL, cfg, "key1")
	caller := NewInProcessCaller(cfg)
	if _, err := caller.Call(context.Background(), "library_overview", nil); err != nil {
		t.Fatal(err)
	}

	// The daemon restarted on the same port with a new key: the cached token
	// is refused once, and the caller opens a new session instead of failing.
	d.restart(cfg, "key2", "tok2")
	if _, err := caller.Call(context.Background(), "library_overview", nil); err != nil {
		t.Fatal(err)
	}
	if got := d.sessionCount(); got != 2 {
		t.Fatalf("sessions = %d, want 2", got)
	}
}
