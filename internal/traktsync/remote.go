package traktsync

import (
	"context"
	"time"

	"github.com/EasyTidy/MeowFlix/internal/trakt"
)

// Remote is the subset of the Trakt API used by the sync engine. The
// production implementation is a thin adapter over *trakt.Client (NewRemote);
// tests substitute a fake.
type Remote interface {
	AccountID(ctx context.Context) (string, error)
	LastActivities(ctx context.Context) (*trakt.LastActivities, error)
	HistorySince(ctx context.Context, page, limit int, startAt time.Time) ([]trakt.HistoryEvent, int, error)
	Playback(ctx context.Context, page, limit int) ([]trakt.PlaybackEntry, int, error)
	DeletePlayback(ctx context.Context, id int64) error
	Ratings(ctx context.Context, page, limit int) ([]trakt.RatingItem, error)
	AddHistory(ctx context.Context, h trakt.History) error
	RemoveHistory(ctx context.Context, h trakt.History) error
	SetRatings(ctx context.Context, updates []trakt.RatingUpdate) error
	RemoveRatings(ctx context.Context, targets []trakt.RatingUpdate) error
	// Scrobble reports playback progress; the engine uses action "pause" to
	// push unfinished progress.
	Scrobble(ctx context.Context, media trakt.Media, action string, progress float64) error
}

type clientRemote struct {
	c *trakt.Client
}

// NewRemote wraps a Trakt API client as an engine Remote.
func NewRemote(c *trakt.Client) Remote {
	return &clientRemote{c: c}
}

func (r *clientRemote) AccountID(ctx context.Context) (string, error) {
	return r.c.AccountID(ctx)
}

func (r *clientRemote) LastActivities(ctx context.Context) (*trakt.LastActivities, error) {
	return r.c.LastActivities(ctx)
}

func (r *clientRemote) HistorySince(ctx context.Context, page, limit int, startAt time.Time) ([]trakt.HistoryEvent, int, error) {
	return r.c.HistorySince(ctx, page, limit, startAt)
}

func (r *clientRemote) Playback(ctx context.Context, page, limit int) ([]trakt.PlaybackEntry, int, error) {
	return r.c.Playback(ctx, page, limit)
}

func (r *clientRemote) DeletePlayback(ctx context.Context, id int64) error {
	return r.c.DeletePlayback(ctx, id)
}

func (r *clientRemote) Ratings(ctx context.Context, page, limit int) ([]trakt.RatingItem, error) {
	return r.c.Ratings(ctx, page, limit)
}

func (r *clientRemote) AddHistory(ctx context.Context, h trakt.History) error {
	return r.c.AddHistory(ctx, h)
}

func (r *clientRemote) RemoveHistory(ctx context.Context, h trakt.History) error {
	return r.c.RemoveHistory(ctx, h)
}

func (r *clientRemote) SetRatings(ctx context.Context, updates []trakt.RatingUpdate) error {
	return r.c.SetRatings(ctx, updates)
}

func (r *clientRemote) RemoveRatings(ctx context.Context, targets []trakt.RatingUpdate) error {
	return r.c.RemoveRatings(ctx, targets)
}

func (r *clientRemote) Scrobble(ctx context.Context, media trakt.Media, action string, progress float64) error {
	return r.c.Scrobble(ctx, media, action, progress)
}
