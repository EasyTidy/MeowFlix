package ui

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"
)

// Event names pushed on GET /api/events. Each event carries the complete
// current value (except "library", which carries a revision and changed ids),
// so a reconnect only needs the snapshot sent right after the connection opens.
const (
	EventStatus     = "status"
	EventNowPlaying = "now_playing"
	EventScrape     = "scrape"
	EventLibrary    = "library"
	EventConfig     = "config"
	EventTrakt      = "trakt"
	// EventResync tells the shell that it fell behind and the value it has is
	// no longer complete. The daemon follows it with a fresh snapshot.
	EventResync = "resync"
)

const (
	// eventHeartbeat is the comment interval that keeps idle connections and
	// proxies from dropping the stream.
	eventHeartbeat = 15 * time.Second
	// eventQueue is how many pending events a slow subscriber may fall behind
	// before it is marked for a resync. The event itself is not queued; the
	// subscriber is told to reload the snapshot instead.
	eventQueue = 32
)

// LibrarySnapshot is the payload of a "library" event. Revision increases on
// every local-library change and lets the shell discard an older snapshot that
// arrives after a newer one. IDs lists the changed items; an empty list means
// "reload everything".
type LibrarySnapshot struct {
	Revision int64   `json:"revision"`
	IDs      []int64 `json:"ids"`
}

// ResyncEvent is the payload of a "resync" event.
type ResyncEvent struct {
	Reason string `json:"reason"`
}

// Event is one server-sent event. Data is marshalled as JSON.
type Event struct {
	Name string
	Data any
}

// subscription is one connected shell's queue. resync is a one-slot signal
// that survives a full queue, so a slow subscriber learns that it missed
// something instead of silently falling out of sync.
type subscription struct {
	ch     chan Event
	resync chan struct{}
}

// EventHub fans events out to connected shells. It is safe for concurrent use
// and does nothing when nobody is listening.
type EventHub struct {
	mu   sync.Mutex
	subs map[*subscription]struct{}
}

// NewEventHub creates an empty hub.
func NewEventHub() *EventHub {
	return &EventHub{subs: map[*subscription]struct{}{}}
}

// Publish queues ev for every subscriber. A subscriber whose queue is full is
// marked for resync rather than blocking the daemon; the stream handler turns
// that mark into a fresh snapshot.
func (h *EventHub) Publish(name string, data any) {
	if h == nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for sub := range h.subs {
		select {
		case sub.ch <- Event{Name: name, Data: data}:
		default:
			select {
			case sub.resync <- struct{}{}:
			default:
			}
		}
	}
}

// Subscribe registers a subscriber. The returned cancel function must be
// called when the connection ends. resync receives a value when the subscriber
// fell behind and needs a fresh snapshot.
func (h *EventHub) Subscribe() (events <-chan Event, resync <-chan struct{}, cancel func()) {
	sub := &subscription{ch: make(chan Event, eventQueue), resync: make(chan struct{}, 1)}
	h.mu.Lock()
	h.subs[sub] = struct{}{}
	h.mu.Unlock()
	return sub.ch, sub.resync, func() {
		h.mu.Lock()
		delete(h.subs, sub)
		h.mu.Unlock()
	}
}

// SubscribeFunc registers fn as a listener. fn runs on the publisher's
// goroutine, so it must not block. When this subscriber falls behind, fn is
// called with an EventResync event instead of losing state silently.
func (h *EventHub) SubscribeFunc(fn func(Event)) func() {
	ch, resync, cancel := h.Subscribe()
	done := make(chan struct{})
	go func() {
		for {
			select {
			case <-done:
				return
			case <-resync:
				fn(Event{Name: EventResync, Data: ResyncEvent{Reason: "overflow"}})
			case ev := <-ch:
				fn(ev)
			}
		}
	}()
	return func() {
		cancel()
		close(done)
	}
}

// Len reports the number of live subscribers.
func (h *EventHub) Len() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.subs)
}

// LibraryRevisioner is implemented by backends that can report the current
// library revision, so a fresh connection's snapshot can include it.
type LibraryRevisioner interface {
	LibraryRevision() int64
}

// snapshotEvents is the state a shell needs on (re)connect. Status is fetched
// once and reused for now_playing, so a change between the two cannot make the
// snapshot disagree with itself.
func (h *handler) snapshotEvents(lang string) []Event {
	st := h.b.Status(lang)
	var rev int64
	if r, ok := h.b.(LibraryRevisioner); ok {
		rev = r.LibraryRevision()
	}
	return []Event{
		{Name: EventStatus, Data: st},
		{Name: EventNowPlaying, Data: st.NowPlaying},
		{Name: EventScrape, Data: h.b.ScrapeStatus()},
		{Name: EventTrakt, Data: h.b.TraktStatus()},
		{Name: EventLibrary, Data: LibrarySnapshot{Revision: rev, IDs: []int64{}}},
		{Name: EventConfig, Data: h.configDoc()},
	}
}

// events streams daemon state to the desktop shell. The first six events are
// a snapshot, so the shell never has to fetch an initial state separately.
func (h *handler) events(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		writeErr(w, r, http.StatusInternalServerError, fmt.Errorf("streaming unsupported"))
		return
	}
	lang := reqLang(r)
	ch, resync, cancel := h.eventsHub.Subscribe()
	defer cancel()

	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Connection", "keep-alive")
	w.WriteHeader(http.StatusOK)

	send := func(ev Event) bool {
		payload, err := json.Marshal(ev.Data)
		if err != nil {
			return true
		}
		// A client that stops reading must not pin this goroutine forever.
		// Swallow ErrNotSupported: test recorders and some wrappers lack it.
		_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(30 * time.Second))
		if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev.Name, payload); err != nil {
			return false
		}
		fl.Flush()
		return true
	}
	sendSnapshot := func() bool {
		for _, ev := range h.snapshotEvents(lang) {
			if !send(ev) {
				return false
			}
		}
		return true
	}

	if !sendSnapshot() {
		return
	}

	heartbeat := time.NewTicker(eventHeartbeat)
	defer heartbeat.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-heartbeat.C:
			_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(30 * time.Second))
			if _, err := fmt.Fprint(w, ": ping\n\n"); err != nil {
				return
			}
			fl.Flush()
		case <-resync:
			// This subscriber's own queue overflowed. Announce it and reload
			// the authoritative state instead of leaving a silent gap.
			if !send(Event{Name: EventResync, Data: ResyncEvent{Reason: "overflow"}}) {
				return
			}
			if !sendSnapshot() {
				return
			}
		case ev := <-ch:
			// An upstream hub (the daemon's) also reports overflow this way.
			// It is a state signal, not data, so answer with a snapshot.
			if ev.Name == EventResync {
				if !sendSnapshot() {
					return
				}
				continue
			}
			if !send(ev) {
				return
			}
		}
	}
}
