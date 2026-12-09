package ui

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"
)

// Event names pushed on GET /api/events. Each event carries the complete
// current value (except "library", which lists changed ids), so a reconnect
// only needs the snapshot sent right after the connection opens.
const (
	EventStatus     = "status"
	EventNowPlaying = "now_playing"
	EventScrape     = "scrape"
	EventLibrary    = "library"
	EventConfig     = "config"
	EventTrakt      = "trakt"
)

const (
	// eventHeartbeat is the comment interval that keeps idle connections and
	// proxies from dropping the stream.
	eventHeartbeat = 15 * time.Second
	// eventQueue is how many pending events a slow subscriber may fall behind
	// before events are dropped. Subscribers always get a fresh snapshot after
	// a drop, so a gap is recoverable.
	eventQueue = 32
)

// Event is one server-sent event. Data is marshalled as JSON.
type Event struct {
	Name string
	Data any
}

// EventHub fans events out to connected shells. It is safe for concurrent use
// and does nothing when nobody is listening.
type EventHub struct {
	mu   sync.Mutex
	subs map[chan Event]struct{}
}

// NewEventHub creates an empty hub.
func NewEventHub() *EventHub {
	return &EventHub{subs: map[chan Event]struct{}{}}
}

// Publish queues ev for every subscriber. A subscriber whose queue is full
// loses the event rather than blocking the daemon.
func (h *EventHub) Publish(name string, data any) {
	if h == nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.subs {
		select {
		case ch <- Event{Name: name, Data: data}:
		default:
		}
	}
}

// Subscribe registers a subscriber. The returned cancel function must be
// called when the connection ends.
func (h *EventHub) Subscribe() (<-chan Event, func()) {
	ch := make(chan Event, eventQueue)
	h.mu.Lock()
	h.subs[ch] = struct{}{}
	h.mu.Unlock()
	return ch, func() {
		h.mu.Lock()
		delete(h.subs, ch)
		h.mu.Unlock()
	}
}

// SubscribeFunc registers fn as a listener. fn runs on the publisher's
// goroutine, so it must not block.
func (h *EventHub) SubscribeFunc(fn func(Event)) func() {
	ch, cancel := h.Subscribe()
	done := make(chan struct{})
	go func() {
		for {
			select {
			case <-done:
				return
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

// events streams daemon state to the desktop shell. The first three events are
// a snapshot, so the shell never has to fetch an initial state separately.
func (h *handler) events(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		writeErr(w, r, http.StatusInternalServerError, fmt.Errorf("streaming unsupported"))
		return
	}
	lang := reqLang(r)
	ch, cancel := h.eventsHub.Subscribe()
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
		if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev.Name, payload); err != nil {
			return false
		}
		fl.Flush()
		return true
	}

	snapshot := []Event{
		{Name: EventStatus, Data: h.b.Status(lang)},
		{Name: EventNowPlaying, Data: h.b.Status(lang).NowPlaying},
		{Name: EventScrape, Data: h.b.ScrapeStatus()},
	}
	for _, ev := range snapshot {
		if !send(ev) {
			return
		}
	}

	heartbeat := time.NewTicker(eventHeartbeat)
	defer heartbeat.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-heartbeat.C:
			if _, err := fmt.Fprint(w, ": ping\n\n"); err != nil {
				return
			}
			fl.Flush()
		case ev := <-ch:
			if !send(ev) {
				return
			}
		}
	}
}
