package daemon

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/EasyTidy/MeowFlix/internal/trakt"
	"github.com/EasyTidy/MeowFlix/pkg/mediaserver"
	"github.com/EasyTidy/MeowFlix/pkg/playback"
	"github.com/EasyTidy/MeowFlix/pkg/scrape"
)

// embyWatchTrakt is the narrow Trakt API surface used by the one-way Emby
// watch push worker. *trakt.Client satisfies it.
type embyWatchTrakt interface {
	AddHistory(context.Context, trakt.History) error
	Scrobble(context.Context, trakt.Media, string, float64) error
}

type embyWatchObserver struct {
	d         *Daemon
	serverKey string
	mu        sync.Mutex
	notified  map[string]bool // item id -> watched already queued this playback session
}

func (o *embyWatchObserver) ObservePlayback(ev playback.PlaybackEvent) {
	o.d.handleEmbyWatchEvent(o, ev)
}

func normalizeEmbyServerKey(addr string) string {
	return strings.ToLower(strings.TrimRight(strings.TrimSpace(addr), "/"))
}

func (d *Daemon) newEmbyWatchObserver(serverKey string) playback.PlaybackObserver {
	return &embyWatchObserver{d: d, serverKey: normalizeEmbyServerKey(serverKey), notified: map[string]bool{}}
}

func parsePositiveID(v string) int64 {
	n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
	if err != nil || n <= 0 {
		return 0
	}
	return n
}

func embyWatchRecord(baseKey string, item *mediaserver.MediaItem) scrape.EmbyWatchRecord {
	rec := scrape.EmbyWatchRecord{
		ServerKey: baseKey, ItemID: item.ID, ItemType: item.Type,
		Title: item.Name, SeriesTitle: item.SeriesName,
		Season: item.SeasonNumber, Episode: item.EpisodeNumber,
	}
	switch item.Type {
	case "Movie":
		rec.TMDBID = parsePositiveID(item.ProviderIDs["tmdb"])
		rec.IMDbID = strings.TrimSpace(item.ProviderIDs["imdb"])
	case "Episode":
		rec.TMDBID = parsePositiveID(item.SeriesProviderIDs["tmdb"])
		rec.IMDbID = strings.TrimSpace(item.SeriesProviderIDs["imdb"])
	}
	return rec
}

func embyWatchEntity(rec scrape.EmbyWatchRecord) (string, bool) {
	if rec.TMDBID <= 0 {
		return "", false
	}
	switch rec.ItemType {
	case "Movie":
		return fmt.Sprintf("movie:%d", rec.TMDBID), true
	case "Episode":
		if rec.Season < 0 || rec.Episode <= 0 {
			return "", false
		}
		return fmt.Sprintf("episode:%d:%d:%d", rec.TMDBID, rec.Season, rec.Episode), true
	}
	return "", false
}

func (d *Daemon) handleEmbyWatchEvent(o *embyWatchObserver, ev playback.PlaybackEvent) {
	if ev.Item == nil {
		return
	}
	item := ev.Item
	if item.Type != "Movie" && item.Type != "Episode" {
		return
	}
	st := d.local.Load()
	if st == nil {
		return
	}
	rec := embyWatchRecord(o.serverKey, item)
	dur := ev.Duration
	if dur <= 0 && item.RunTimeTicks > 0 {
		dur = float64(item.RunTimeTicks) / 1e7
	}

	switch ev.Phase {
	case playback.PlaybackStart:
		o.mu.Lock()
		if o.notified == nil {
			o.notified = map[string]bool{}
		}
		o.notified[item.ID] = false
		o.mu.Unlock()
		rec.Position = ev.Position
		rec.Duration = dur
		if err := st.SaveEmbyWatchProgress(rec); err != nil {
			d.log.Warn("save emby watch progress failed", slog.String("err", err.Error()))
		}
		return

	case playback.PlaybackProgress, playback.PlaybackStopped:
		// Keep the per-session watched marker until after this event has been
		// evaluated: a stop at >=95% right after a threshold progress tick must
		// not enqueue the same watched event again.
		if ev.Phase == playback.PlaybackStopped {
			defer func() {
				o.mu.Lock()
				delete(o.notified, item.ID)
				o.mu.Unlock()
			}()
		}
	default:
		return
	}

	threshold := dur > 0 && ev.Position >= dur*0.95
	if threshold {
		o.mu.Lock()
		if o.notified == nil {
			o.notified = map[string]bool{}
		}
		already := o.notified[item.ID]
		if !already {
			o.notified[item.ID] = true
		}
		o.mu.Unlock()
		if already {
			return
		}
		now := time.Now().Unix()
		rec.Position = 0
		rec.Duration = dur
		if err := st.MarkEmbyWatchWatched(rec, now); err != nil {
			d.log.Warn("mark emby watch watched failed", slog.String("err", err.Error()))
			return
		}
		if entity, ok := embyWatchEntity(rec); ok {
			push := scrape.EmbyWatchPush{
				ServerKey: rec.ServerKey, ItemID: rec.ItemID, EntityKey: entity,
				ItemType: rec.ItemType, TMDBID: rec.TMDBID, Season: rec.Season,
				Episode: rec.Episode, Value: 1, ChangedAt: now,
			}
			if err := st.EnqueueEmbyWatchWatched(push); err != nil {
				d.log.Warn("enqueue emby watch watched failed", slog.String("err", err.Error()))
			} else {
				d.wakeEmbyWatch()
			}
		}
		return
	}

	rec.Position = ev.Position
	rec.Duration = dur
	if err := st.SaveEmbyWatchProgress(rec); err != nil {
		d.log.Warn("save emby watch progress failed", slog.String("err", err.Error()))
		return
	}
	entity, ok := embyWatchEntity(rec)
	if !ok {
		return
	}
	stopped := ev.Phase == playback.PlaybackStopped
	pct := -1.0
	if dur > 0 {
		pct = ev.Position / dur * 100
	}
	if stopped && (dur <= 0 || pct < 1) {
		if err := st.DeleteEmbyWatchProgress(entity); err != nil {
			d.log.Warn("clear emby watch progress failed", slog.String("err", err.Error()))
		}
		return
	}
	if pct < 1 || pct >= 95 {
		return
	}
	push := scrape.EmbyWatchPush{
		ServerKey: rec.ServerKey, ItemID: rec.ItemID, EntityKey: entity,
		ItemType: rec.ItemType, TMDBID: rec.TMDBID, Season: rec.Season,
		Episode: rec.Episode, Value: pct, ChangedAt: time.Now().Unix(),
	}
	if err := st.EnqueueEmbyWatchProgress(push, stopped); err != nil {
		d.log.Warn("enqueue emby watch progress failed", slog.String("err", err.Error()))
		return
	}
	d.wakeEmbyWatch()
}

// ---- one-way Trakt push worker ----------------------------------------------

type embyWatchOp struct{ cancel context.CancelFunc }

func (d *Daemon) wakeEmbyWatch() {
	if d == nil || d.embyWatchWake == nil {
		return
	}
	select {
	case d.embyWatchWake <- struct{}{}:
	default:
	}
}

func (d *Daemon) cancelEmbyWatchOp() {
	d.embyWatchMu.Lock()
	op := d.embyWatchOp
	d.embyWatchOp = nil
	d.embyWatchMu.Unlock()
	if op != nil {
		op.cancel()
	}
}

func (d *Daemon) embyWatchOpContext(parent context.Context) (context.Context, func()) {
	ctx, cancel := context.WithTimeout(parent, 20*time.Second)
	op := &embyWatchOp{cancel: cancel}
	d.embyWatchMu.Lock()
	d.embyWatchOp = op
	d.embyWatchMu.Unlock()
	return ctx, func() {
		cancel()
		d.embyWatchMu.Lock()
		if d.embyWatchOp == op {
			d.embyWatchOp = nil
		}
		d.embyWatchMu.Unlock()
	}
}

func (d *Daemon) embyWatchAPIClient(st *scrape.Store) embyWatchTrakt {
	if st == nil {
		return nil
	}
	if d.embyWatchClient != nil {
		return d.embyWatchClient(st)
	}
	c := d.traktClient(st)
	if c == nil || !c.Connected() {
		return nil
	}
	return c
}

func (d *Daemon) embyWatchReady(st *scrape.Store) bool {
	if st == nil {
		return false
	}
	if !d.syncSettings(st).EmbyWatchSync {
		return false
	}
	kv, err := st.Settings()
	if err != nil || kv[keyTraktAccess] == "" {
		return false
	}
	return d.embyWatchAPIClient(st) != nil
}

func embyWatchBackoff(attempt int) time.Duration {
	switch {
	case attempt <= 1:
		return time.Minute
	case attempt == 2:
		return 5 * time.Minute
	case attempt == 3:
		return 15 * time.Minute
	case attempt == 4:
		return 30 * time.Minute
	default:
		return time.Hour
	}
}

func (d *Daemon) sendEmbyWatchPush(ctx context.Context, api embyWatchTrakt, p scrape.EmbyWatchPush) error {
	if p.Field == "watched" {
		h := trakt.History{}
		if p.ItemType == "Movie" {
			h.Movies = []int64{p.TMDBID}
		} else {
			h.Shows = []trakt.Show{{
				TMDB:    p.TMDBID,
				Seasons: []trakt.Season{{Number: p.Season, Episodes: []int{p.Episode}}},
			}}
		}
		return api.AddHistory(ctx, h)
	}
	media := trakt.Media{}
	if p.ItemType == "Movie" {
		media.MovieTMDB = p.TMDBID
	} else {
		media.ShowTMDB = p.TMDBID
		media.Season = p.Season
		media.Episode = p.Episode
	}
	pct := p.Value
	if pct < 1 {
		pct = 1
	}
	if pct > 95 {
		pct = 95
	}
	return api.Scrobble(ctx, media, "pause", pct)
}

func (d *Daemon) drainEmbyWatchPushes(ctx context.Context) error {
	st := d.local.Load()
	if !d.embyWatchReady(st) {
		return nil
	}
	api := d.embyWatchAPIClient(st)
	if api == nil {
		return nil
	}
	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		due, err := st.DueEmbyWatchPushes(time.Now().Unix(), 20)
		if err != nil {
			return err
		}
		if len(due) == 0 {
			return nil
		}
		progressed := false
		for _, p := range due {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if !d.embyWatchReady(st) {
				return nil
			}
			opCtx, done := d.embyWatchOpContext(ctx)
			serr := d.sendEmbyWatchPush(opCtx, api, p)
			done()
			if serr == nil {
				if derr := st.DeleteEmbyWatchPush(p.ID); derr != nil {
					return derr
				}
				progressed = true
				continue
			}
			if errors.Is(serr, context.Canceled) {
				return serr
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
			attempts := p.Attempts + 1
			next := time.Now().Add(embyWatchBackoff(attempts)).Unix()
			if rerr := st.RetryEmbyWatchPush(p.ID, attempts, next); rerr != nil && d.log != nil {
				d.log.Warn("schedule emby watch retry failed", slog.String("err", rerr.Error()))
			}
			if d.log != nil {
				d.log.Warn("emby watch trakt push failed",
					slog.String("entity", p.EntityKey), slog.String("field", p.Field),
					slog.Int("attempt", attempts), slog.String("err", serr.Error()))
			}
		}
		if !progressed {
			return nil
		}
	}
}

func (d *Daemon) runEmbyWatchWorker(ctx context.Context) {
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	d.wakeEmbyWatch()
	for {
		select {
		case <-ctx.Done():
			d.cancelEmbyWatchOp()
			return
		case <-d.embyWatchWake:
		case <-ticker.C:
		}
		if err := d.drainEmbyWatchPushes(ctx); err != nil && ctx.Err() == nil && !errors.Is(err, context.Canceled) && d.log != nil {
			d.log.Warn("emby watch push worker failed", slog.String("err", err.Error()))
		}
	}
}
