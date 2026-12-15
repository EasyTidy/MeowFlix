// Command ffi exposes the MeowFlix daemon as a C-shared library so it can
// be embedded by native hosts (Electron/Tauri sidecars, Qt/WinUI shells, other
// languages via their C FFI). Build it with:
//
//	go build -buildmode=c-shared -o meowflix.dll ./api/ffi     # Windows
//	go build -buildmode=c-shared -o libmeowflix.so ./api/ffi   # Linux
//	go build -buildmode=c-shared -o libmeowflix.dylib ./api/ffi # macOS
//
// This produces the shared library plus a generated meowflix.h header.
//
// Lifecycle model: a single daemon instance per process. Call MeowflixStart
// with a config-file path; it runs on a background goroutine. Register an event
// callback (MeowflixSetEventCallback) BEFORE starting to receive lifecycle
// events as JSON (see EVENTS.md for the schema). Call MeowflixStop to shut down.
package main

/*
#include <stdlib.h>

// Event callback: receives a NUL-terminated JSON string owned by the library.
// The pointer is only valid for the duration of the call; copy it if you need
// to keep it. Invoked from a Go goroutine, so the host must be thread-safe.
typedef void (*meowflix_event_cb)(const char* json_event);

// Bridge so cgo can invoke a C function pointer stored on the Go side.
static inline void meowflix_invoke_cb(meowflix_event_cb cb, const char* s) {
    if (cb != NULL) {
        cb(s);
    }
}
*/
import "C"

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unsafe"

	"github.com/EasyTidy/MeowFlix/internal/app"
	"github.com/EasyTidy/MeowFlix/internal/config"
)

// version is overridable via -ldflags "-X main.version=...".
var version = "dev"

var (
	mu       sync.Mutex
	cancel   context.CancelFunc
	done     chan struct{}
	running  bool
	lastErr  string
	eventCB  C.meowflix_event_cb
	cbActive bool
)

func main() {} // required for c-shared, never called

// event is the JSON envelope delivered to the host callback. See EVENTS.md.
type event struct {
	Type     string          `json:"type"`               // starting | running | stopped | error | scrape
	Time     string          `json:"time"`               // RFC3339
	Message  string          `json:"message,omitempty"`  // human-readable detail
	Progress *scrapeProgress `json:"progress,omitempty"` // for type "scrape"
}

// emit sends an event to the registered callback, if any.
func emit(t, msg string) {
	payload, err := json.Marshal(event{
		Type:    t,
		Time:    time.Now().UTC().Format(time.RFC3339),
		Message: msg,
	})
	if err != nil {
		return
	}
	emitRaw(string(payload))
}

// emitRaw delivers an already-encoded JSON event to the host callback.
func emitRaw(payload string) {
	mu.Lock()
	cb := eventCB
	active := cbActive
	mu.Unlock()
	if !active {
		return
	}
	cs := C.CString(payload)
	C.meowflix_invoke_cb(cb, cs)
	C.free(unsafe.Pointer(cs))
}

// MeowflixVersion returns the library version as a NUL-terminated C string.
// The caller must free the returned pointer with MeowflixFreeString.
//
//export MeowflixVersion
func MeowflixVersion() *C.char {
	return C.CString(version)
}

// MeowflixFreeString frees a string returned by this library.
//
//export MeowflixFreeString
func MeowflixFreeString(s *C.char) {
	C.free(unsafe.Pointer(s))
}

// MeowflixSetEventCallback registers a callback for lifecycle events. Pass NULL
// to clear. Register before MeowflixStart to catch the "starting" event.
//
//export MeowflixSetEventCallback
func MeowflixSetEventCallback(cb C.meowflix_event_cb) {
	mu.Lock()
	eventCB = cb
	cbActive = cb != nil
	mu.Unlock()
}

// MeowflixStart loads the config at cfgPath and starts the daemon on a
// background goroutine. Returns 0 on success, non-zero if already running or on
// a config error (see MeowflixLastError). Non-blocking.
//
//export MeowflixStart
func MeowflixStart(cfgPath *C.char) C.int {
	mu.Lock()
	if running {
		lastErr = "already running"
		mu.Unlock()
		return 1
	}

	path := C.GoString(cfgPath)
	abs := path
	if p, err := filepath.Abs(path); err == nil {
		abs = p
	}
	cfg, err := config.Load(abs)
	if err != nil {
		lastErr = fmt.Sprintf("load config: %v", err)
		mu.Unlock()
		return 2
	}

	log := newLogger(cfg.Log)
	ctx, cancelFn := context.WithCancel(context.Background())
	cancel = cancelFn
	done = make(chan struct{})
	running = true
	lastErr = ""
	// emit() takes mu itself; releasing it first avoids a self-deadlock
	// (Go mutexes are not re-entrant).
	mu.Unlock()

	emit("starting", "loading configuration")
	go func() {
		emit("running", "daemon started")
		runErr := app.New(cfg, log, filepath.Dir(abs)).Run(ctx)
		mu.Lock()
		running = false
		if runErr != nil {
			lastErr = runErr.Error()
		}
		mu.Unlock()
		if runErr != nil {
			emit("error", runErr.Error())
		} else {
			emit("stopped", "daemon exited")
		}
		close(done)
	}()
	return 0
}

// MeowflixStop signals the daemon to shut down and blocks up to timeoutMs for a
// clean exit (<=0 means wait indefinitely). Returns 0 on clean stop, 1 if not
// running, 2 on timeout.
//
//export MeowflixStop
func MeowflixStop(timeoutMs C.int) C.int {
	mu.Lock()
	if !running || cancel == nil {
		mu.Unlock()
		return 1
	}
	cancelFn := cancel
	d := done
	mu.Unlock()

	cancelFn()
	if timeoutMs <= 0 {
		<-d
		return 0
	}
	select {
	case <-d:
		return 0
	case <-time.After(time.Duration(timeoutMs) * time.Millisecond):
		return 2
	}
}

// MeowflixIsRunning returns 1 if the daemon is currently running, else 0.
//
//export MeowflixIsRunning
func MeowflixIsRunning() C.int {
	mu.Lock()
	defer mu.Unlock()
	if running {
		return 1
	}
	return 0
}

// MeowflixLastError returns the last error message (empty string if none) as a
// NUL-terminated C string. The caller must free it with MeowflixFreeString.
//
//export MeowflixLastError
func MeowflixLastError() *C.char {
	mu.Lock()
	defer mu.Unlock()
	return C.CString(lastErr)
}

// newLogger builds a logger for the embedded daemon, honouring the config's
// level and optional file (falling back to stderr).
func newLogger(c config.LogConfig) *slog.Logger {
	level := slog.LevelInfo
	switch strings.ToLower(c.Level) {
	case "debug":
		level = slog.LevelDebug
	case "warn":
		level = slog.LevelWarn
	case "error":
		level = slog.LevelError
	}
	w := os.Stderr
	if c.File != "" {
		if f, err := os.OpenFile(c.File, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600); err == nil {
			w = f
		}
	}
	return slog.New(slog.NewTextHandler(w, &slog.HandlerOptions{Level: level}))
}
