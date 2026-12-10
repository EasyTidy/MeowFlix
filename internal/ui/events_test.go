package ui

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

// TestSessionExchange covers the handshake the desktop shell performs: the
// launch key trades for a Bearer token, which then opens the API without a
// cookie. A wrong key must not mint a token.
func TestSessionExchange(t *testing.T) {
	auth := NewAuth()
	s, err := Start("127.0.0.1:0", &fakeBackend{}, auth, discardLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	post := func(key string) (int, sessionResponse) {
		req, _ := http.NewRequest(http.MethodPost, s.URL()+"api/session", strings.NewReader("{}"))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set(LaunchKeyHeader, key)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var body sessionResponse
		_ = json.NewDecoder(resp.Body).Decode(&body)
		return resp.StatusCode, body
	}

	if code, _ := post("wrong"); code != http.StatusForbidden {
		t.Fatalf("wrong launch key: %d, want 403", code)
	}
	code, body := post(auth.Key())
	if code != http.StatusOK {
		t.Fatalf("session: %d", code)
	}
	if body.Token == "" || body.APIVersion != APIVersion {
		t.Fatalf("session response %+v", body)
	}

	req, _ := http.NewRequest(http.MethodGet, s.URL()+"api/status", nil)
	req.Header.Set("Authorization", "Bearer "+body.Token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("bearer token rejected: %d", resp.StatusCode)
	}
}

// TestSnapshotEvents checks that a connecting shell gets every event kind, and
// that Status is fetched once so status and now_playing cannot disagree.
func TestSnapshotEvents(t *testing.T) {
	b := &fakeBackend{path: filepath.Join(t.TempDir(), "meowflix.yaml")}
	h := &handler{b: b}
	events := h.snapshotEvents("en")

	var names []string
	for _, ev := range events {
		names = append(names, ev.Name)
	}
	want := []string{
		EventStatus, EventNowPlaying, EventScrape, EventTrakt, EventLibrary, EventConfig,
	}
	if strings.Join(names, ",") != strings.Join(want, ",") {
		t.Fatalf("snapshot events = %v, want %v", names, want)
	}
	if got := b.statusCalls.Load(); got != 1 {
		t.Fatalf("Status called %d times, want 1", got)
	}
	lib, ok := events[4].Data.(LibrarySnapshot)
	if !ok || lib.Revision != 7 || lib.IDs == nil || len(lib.IDs) != 0 {
		t.Fatalf("library snapshot = %#v", events[4].Data)
	}
}

// TestEventsStreamPush subscribes to the real SSE endpoint and checks that an
// event published on the backend's hub reaches the client.
func TestEventsStreamPush(t *testing.T) {
	b := &fakeBackend{path: filepath.Join(t.TempDir(), "meowflix.yaml"), hub: NewEventHub()}
	auth := NewAuth()
	s, err := Start("127.0.0.1:0", b, auth, discardLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, s.URL()+"api/events", nil)
	req.Header.Set("Authorization", "Bearer "+auth.NewSession())
	req.Header.Set(LangHeader, "en")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("events: %d", resp.StatusCode)
	}

	events := make(chan Event, 16)
	go readSSE(resp.Body, events)

	for i, want := range []string{
		EventStatus, EventNowPlaying, EventScrape, EventTrakt, EventLibrary, EventConfig,
	} {
		select {
		case ev := <-events:
			if ev.Name != want {
				t.Fatalf("snapshot event %d = %q, want %q", i, ev.Name, want)
			}
		case <-ctx.Done():
			t.Fatalf("timed out waiting for snapshot event %d (%s)", i, want)
		}
	}

	b.hub.Publish(EventScrape, map[string]any{"running": true})
	select {
	case ev := <-events:
		if ev.Name != EventScrape {
			t.Fatalf("pushed event = %q, want scrape", ev.Name)
		}
		raw, _ := ev.Data.(json.RawMessage)
		if !strings.Contains(string(raw), `"running":true`) {
			t.Fatalf("pushed payload = %s", raw)
		}
	case <-ctx.Done():
		t.Fatal("timed out waiting for the pushed event")
	}
	if got := b.statusCalls.Load(); got != 1 {
		t.Fatalf("Status called %d times, want 1", got)
	}
}

// TestEventHubOverflowSignalsResync: a full queue must leave a resync signal,
// not silently discard the newest event.
func TestEventHubOverflowSignalsResync(t *testing.T) {
	h := NewEventHub()
	ch, resync, cancel := h.Subscribe()
	defer cancel()

	for i := 0; i < eventQueue; i++ {
		h.Publish("scrape", i)
	}
	select {
	case <-resync:
		t.Fatal("resync signalled before the queue filled")
	default:
	}
	h.Publish("scrape", "overflow")
	select {
	case <-resync:
	case <-time.After(time.Second):
		t.Fatal("overflow did not signal resync")
	}
	if len(ch) != eventQueue {
		t.Fatalf("queue length = %d, want %d (queued events must be kept)", len(ch), eventQueue)
	}
}

// TestSubscribeFuncForwardsResync: the daemon forwards its hub through
// SubscribeFunc into the server hub; the resync sentinel must survive that hop.
func TestSubscribeFuncForwardsResync(t *testing.T) {
	h := NewEventHub()
	got := make(chan string, 4)
	cancel := h.SubscribeFunc(func(ev Event) {
		select {
		case got <- ev.Name:
		default:
		}
	})
	defer cancel()

	h.Publish(EventResync, ResyncEvent{Reason: "overflow"})
	select {
	case name := <-got:
		if name != EventResync {
			t.Fatalf("forwarded event = %q, want %q", name, EventResync)
		}
	case <-time.After(time.Second):
		t.Fatal("resync was not forwarded")
	}
}

func readSSE(r io.Reader, out chan<- Event) {
	sc := bufio.NewScanner(r)
	var name string
	var data strings.Builder
	emit := func() bool {
		if name == "" || data.Len() == 0 {
			name, data = "", strings.Builder{}
			return true
		}
		ev := Event{Name: name, Data: json.RawMessage(data.String())}
		name, data = "", strings.Builder{}
		select {
		case out <- ev:
			return true
		default:
			return false
		}
	}
	for sc.Scan() {
		line := sc.Text()
		switch {
		case line == "":
			if !emit() {
				return
			}
		case strings.HasPrefix(line, ":"):
			// heartbeat comment
		case strings.HasPrefix(line, "event:"):
			name = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
		case strings.HasPrefix(line, "data:"):
			data.WriteString(strings.TrimLeft(strings.TrimPrefix(line, "data:"), " "))
		}
	}
	emit()
}
