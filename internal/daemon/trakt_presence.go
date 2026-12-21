package daemon

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/EasyTidy/MeowFlix/internal/trakt"
	"github.com/EasyTidy/MeowFlix/pkg/scrape"
)

// traktPresence publishes a best-effort Trakt Check-in while local playback is
// active. It is a transient watching-now status only: it never sends progress,
// history or ratings, never touches the sync outbox/baseline, and is never
// retried through the outbox. Durable changes still go through the sync
// engine.
type traktPresence struct {
	d      *Daemon
	client *trakt.Client
	media  trakt.Media
	entity string
	itemID int64
	log    *slog.Logger

	startCh   chan struct{}
	stopCh    chan struct{}
	startOnce sync.Once
	stopOnce  sync.Once
	done      chan struct{}
}

const traktPresenceTimeout = 6 * time.Second

// startTraktPresence creates a presence tracker for a playback session when
// two-way sync owns writes, the realtime-status setting is enabled and the
// item maps to a Trakt movie/episode. It returns nil otherwise (leaving the
// legacy scrobble or no realtime status in charge).
func (d *Daemon) startTraktPresence(st *scrape.Store, it *scrape.Item) *traktPresence {
	// Private items are never reported to Trakt.
	if st == nil || it == nil || it.Private || !d.syncOwnsWrites(st) || !d.syncSettings(st).RealtimeStatus {
		return nil
	}
	c := d.traktClient(st)
	if c == nil || !c.Connected() {
		return nil
	}
	media, ok := d.traktMediaFor(st, it)
	if !ok {
		return nil
	}
	entity, ok := traktEntityFor(st, it)
	if !ok {
		return nil
	}
	p := &traktPresence{
		d: d, client: c, media: media, entity: entity, itemID: it.ID, log: d.log,
		startCh: make(chan struct{}),
		stopCh:  make(chan struct{}),
		done:    make(chan struct{}),
	}
	d.safeGo("trakt presence", p.loop)
	return p
}

// progress reports playback progress. The first tick starts the check-in;
// subsequent ticks are ignored (check-in is fire-and-forget).
func (p *traktPresence) progress(pos, dur float64) {
	p.startOnce.Do(func() { close(p.startCh) })
}

// finish ends the presence session. Calling it more than once is safe.
func (p *traktPresence) finish() {
	p.stopOnce.Do(func() { close(p.stopCh) })
}

// finishAndThen cancels the check-in (if we created one) and invokes fn once
// cleanup has completed. It never blocks the caller.
func (p *traktPresence) finishAndThen(fn func()) {
	p.finish()
	if fn == nil {
		return
	}
	go func() {
		<-p.done
		fn()
	}()
}

func (p *traktPresence) loop() {
	defer close(p.done)
	defer p.d.clearTraktPlaybackEchoActive(p.entity)
	select {
	case <-p.stopCh:
		return
	case <-p.startCh:
	}
	// A stop can arrive right after the first tick; never check in then.
	select {
	case <-p.stopCh:
		return
	default:
	}

	ctx, cancel := context.WithTimeout(context.Background(), traktPresenceTimeout)
	err := p.client.Checkin(ctx, p.media)
	cancel()
	checkedIn := false
	switch {
	case err == nil:
		checkedIn = true
		p.d.markTraktPlaybackEcho(p.entity)
	case errors.Is(err, trakt.ErrCheckinConflict):
		// Another device or manual check-in is active. Leave it alone: a
		// blind DELETE /checkin would cancel someone else's session.
		if p.log != nil {
			p.log.Debug("trakt presence: another checkin is already active",
				slog.Int64("item_id", p.itemID))
		}
	default:
		// Presence is best-effort and must not affect playback or sync state.
		if p.log != nil {
			p.log.Debug("trakt presence: checkin failed",
				slog.Int64("item_id", p.itemID), slog.String("err", err.Error()))
		}
	}
	if !checkedIn {
		return
	}

	<-p.stopCh
	ctx, cancel = context.WithTimeout(context.Background(), traktPresenceTimeout)
	err = p.client.DeleteCheckin(ctx)
	cancel()
	if err != nil && p.log != nil {
		p.log.Debug("trakt presence: delete checkin failed",
			slog.Int64("item_id", p.itemID), slog.String("err", err.Error()))
	}
}

// setPresence replaces the current playback's presence tracker.
func (d *Daemon) setPresence(p *traktPresence) {
	d.traktMu.Lock()
	old := d.traktPresence
	d.traktPresence = p
	d.traktMu.Unlock()
	if old != nil && old != p {
		old.finish()
	}
}

// stopPresence ends the current presence session, if any.
func (d *Daemon) stopPresence() {
	d.traktMu.Lock()
	p := d.traktPresence
	d.traktPresence = nil
	d.traktMu.Unlock()
	if p != nil {
		p.finish()
	}
}

// cancelPresenceForItem cancels the active check-in only when it belongs to
// itemID. Used at the watched threshold so another item's session is not
// disturbed.
func (d *Daemon) cancelPresenceForItem(itemID int64) {
	d.traktMu.Lock()
	p := d.traktPresence
	d.traktMu.Unlock()
	if p != nil && p.itemID == itemID {
		p.finish()
	}
}

func (d *Daemon) markTraktPlaybackEcho(entity string) {
	if entity == "" {
		return
	}
	d.traktMu.Lock()
	if d.traktPlaybackEcho == nil {
		d.traktPlaybackEcho = map[string]bool{}
	}
	d.traktPlaybackEcho[entity] = true
	d.traktPlaybackEchoActive = entity
	d.traktMu.Unlock()
}

func (d *Daemon) clearTraktPlaybackEchoActive(entity string) {
	d.traktMu.Lock()
	if d.traktPlaybackEchoActive == entity {
		d.traktPlaybackEchoActive = ""
	}
	d.traktMu.Unlock()
}

func (d *Daemon) hasTraktPlaybackEcho(entity string) bool {
	if entity == "" {
		return false
	}
	d.traktMu.Lock()
	defer d.traktMu.Unlock()
	return d.traktPlaybackEcho[entity]
}

// shouldIgnoreRemotePlayback reports whether engine should ignore remote
// playback-progress changes for entity because our own Check-in generated
// them (or just saved elapsed progress when cancelled).
func (d *Daemon) shouldIgnoreRemotePlayback(entity string) bool {
	return d.hasTraktPlaybackEcho(entity)
}

// clearTraktPlaybackEchoesAfterSync drops echo suppression once a successful
// sync round has pushed the local final state, keeping an entity that is still
// actively checked in suppressed.
func (d *Daemon) clearTraktPlaybackEchoesAfterSync() {
	d.traktMu.Lock()
	for entity := range d.traktPlaybackEcho {
		if entity != d.traktPlaybackEchoActive {
			delete(d.traktPlaybackEcho, entity)
		}
	}
	d.traktMu.Unlock()
}
