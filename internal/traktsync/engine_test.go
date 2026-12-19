package traktsync

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/EasyTidy/MeowFlix/internal/trakt"
	"github.com/EasyTidy/MeowFlix/pkg/scrape"
)

// ---- fake Remote -----------------------------------------------------------

type fakeScrobble struct {
	media    trakt.Media
	action   string
	progress float64
}

type fakeReadCounts struct {
	accountCalls        int
	historyPages        int
	playbackPages       int
	ratingsPages        int
	lastActivitiesCalls int
}

type fakeRemote struct {
	mu        sync.Mutex
	accountID string
	lastActs  *trakt.LastActivities
	history   []trakt.HistoryEvent
	playback  []trakt.PlaybackEntry
	ratings   []trakt.RatingItem

	accountErr        error
	lastActsErr       error
	historyErr        error
	playbackErr       error
	ratingsErr        error
	addHistoryErr     error
	removeHistoryErr  error
	scrobbleErr       error
	deletePlaybackErr error
	setRatingsErr     error
	removeRatingsErr  error

	addHistoryCalls     []trakt.History
	removeHistoryCalls  []trakt.History
	setRatingsCalls     [][]trakt.RatingUpdate
	removeRatingsCalls  [][]trakt.RatingUpdate
	scrobbleCalls       []fakeScrobble
	deletePlaybackCalls []int64
	accountCalls        int
	historyPages        int
	playbackPages       int
	ratingsPages        int
	lastActivitiesCalls int

	historyReportTotalPages int
	onAddHistory            func()

	blockLastActs   chan struct{}
	enteredLastActs chan struct{}
	enteredOnce     sync.Once
}

func newFakeRemote() *fakeRemote {
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	stamps := trakt.ActivityStamps{WatchedAt: base, PlaybackAt: base, RatedAt: base}
	return &fakeRemote{
		accountID: "acct-1",
		lastActs: &trakt.LastActivities{
			All:      base,
			Movies:   stamps,
			Episodes: stamps,
			Shows:    stamps,
		},
	}
}

func cloneHistory(h trakt.History) trakt.History {
	out := trakt.History{Movies: append([]int64(nil), h.Movies...)}
	for _, s := range h.Shows {
		show := trakt.Show{TMDB: s.TMDB}
		for _, sea := range s.Seasons {
			show.Seasons = append(show.Seasons, trakt.Season{
				Number:   sea.Number,
				Episodes: append([]int(nil), sea.Episodes...),
			})
		}
		out.Shows = append(out.Shows, show)
	}
	return out
}

func cloneRatingUpdates(in []trakt.RatingUpdate) []trakt.RatingUpdate {
	return append([]trakt.RatingUpdate(nil), in...)
}

func (f *fakeRemote) AccountID(ctx context.Context) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.accountCalls++
	if f.accountErr != nil {
		return "", f.accountErr
	}
	return f.accountID, nil
}

func (f *fakeRemote) LastActivities(ctx context.Context) (*trakt.LastActivities, error) {
	f.mu.Lock()
	entered, gate := f.enteredLastActs, f.blockLastActs
	f.mu.Unlock()
	if entered != nil {
		f.enteredOnce.Do(func() { close(entered) })
		if gate != nil {
			<-gate
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastActivitiesCalls++
	if f.lastActsErr != nil {
		return nil, f.lastActsErr
	}
	if f.lastActs == nil {
		return &trakt.LastActivities{}, nil
	}
	cp := *f.lastActs
	return &cp, nil
}

func (f *fakeRemote) HistorySince(ctx context.Context, page, limit int, startAt time.Time) ([]trakt.HistoryEvent, int, error) {
	f.mu.Lock()
	f.historyPages++
	err := f.historyErr
	list := append([]trakt.HistoryEvent(nil), f.history...)
	totalOverride := f.historyReportTotalPages
	f.mu.Unlock()
	if err != nil {
		return nil, 0, err
	}
	total := 0
	if len(list) > 0 {
		total = (len(list) + limit - 1) / limit
	}
	if totalOverride > 0 {
		total = totalOverride
	}
	start := (page - 1) * limit
	if start >= len(list) {
		return nil, total, nil
	}
	end := start + limit
	if end > len(list) {
		end = len(list)
	}
	return list[start:end], total, nil
}

func (f *fakeRemote) Playback(ctx context.Context, page, limit int) ([]trakt.PlaybackEntry, int, error) {
	f.mu.Lock()
	f.playbackPages++
	err := f.playbackErr
	list := append([]trakt.PlaybackEntry(nil), f.playback...)
	f.mu.Unlock()
	if err != nil {
		return nil, 0, err
	}
	total := 0
	if len(list) > 0 {
		total = (len(list) + limit - 1) / limit
	}
	start := (page - 1) * limit
	if start >= len(list) {
		return nil, total, nil
	}
	end := start + limit
	if end > len(list) {
		end = len(list)
	}
	return list[start:end], total, nil
}

func (f *fakeRemote) DeletePlayback(ctx context.Context, id int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.deletePlaybackCalls = append(f.deletePlaybackCalls, id)
	return f.deletePlaybackErr
}

func (f *fakeRemote) Ratings(ctx context.Context, page, limit int) ([]trakt.RatingItem, error) {
	f.mu.Lock()
	f.ratingsPages++
	err := f.ratingsErr
	list := append([]trakt.RatingItem(nil), f.ratings...)
	f.mu.Unlock()
	if err != nil {
		return nil, err
	}
	start := (page - 1) * limit
	if start >= len(list) {
		return nil, nil
	}
	end := start + limit
	if end > len(list) {
		end = len(list)
	}
	return list[start:end], nil
}

func (f *fakeRemote) AddHistory(ctx context.Context, h trakt.History) error {
	f.mu.Lock()
	f.addHistoryCalls = append(f.addHistoryCalls, cloneHistory(h))
	err := f.addHistoryErr
	cb := f.onAddHistory
	f.mu.Unlock()
	if cb != nil {
		cb()
	}
	return err
}

func (f *fakeRemote) RemoveHistory(ctx context.Context, h trakt.History) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.removeHistoryCalls = append(f.removeHistoryCalls, cloneHistory(h))
	return f.removeHistoryErr
}

func (f *fakeRemote) SetRatings(ctx context.Context, updates []trakt.RatingUpdate) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.setRatingsCalls = append(f.setRatingsCalls, cloneRatingUpdates(updates))
	return f.setRatingsErr
}

func (f *fakeRemote) RemoveRatings(ctx context.Context, targets []trakt.RatingUpdate) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.removeRatingsCalls = append(f.removeRatingsCalls, cloneRatingUpdates(targets))
	return f.removeRatingsErr
}

func (f *fakeRemote) Scrobble(ctx context.Context, m trakt.Media, action string, progress float64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.scrobbleCalls = append(f.scrobbleCalls, fakeScrobble{media: m, action: action, progress: progress})
	return f.scrobbleErr
}

func (f *fakeRemote) setAccountID(id string) {
	f.mu.Lock()
	f.accountID = id
	f.mu.Unlock()
}

func (f *fakeRemote) setHistory(events ...trakt.HistoryEvent) {
	f.mu.Lock()
	f.history = append([]trakt.HistoryEvent(nil), events...)
	f.mu.Unlock()
}

func (f *fakeRemote) setPlayback(entries ...trakt.PlaybackEntry) {
	f.mu.Lock()
	f.playback = append([]trakt.PlaybackEntry(nil), entries...)
	f.mu.Unlock()
}

func (f *fakeRemote) setRatings(items ...trakt.RatingItem) {
	f.mu.Lock()
	f.ratings = append([]trakt.RatingItem(nil), items...)
	f.mu.Unlock()
}

func (f *fakeRemote) setHistoryReportTotalPages(n int) {
	f.mu.Lock()
	f.historyReportTotalPages = n
	f.mu.Unlock()
}

func (f *fakeRemote) setOnAddHistory(cb func()) {
	f.mu.Lock()
	f.onAddHistory = cb
	f.mu.Unlock()
}

func (f *fakeRemote) totalCallCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.accountCalls + f.historyPages + f.playbackPages + f.ratingsPages + f.lastActivitiesCalls +
		len(f.addHistoryCalls) + len(f.removeHistoryCalls) + len(f.setRatingsCalls) +
		len(f.removeRatingsCalls) + len(f.scrobbleCalls) + len(f.deletePlaybackCalls)
}

func (f *fakeRemote) bumpLastActivities(d time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.lastActs == nil {
		f.lastActs = &trakt.LastActivities{}
	}
	la := *f.lastActs
	la.All = la.All.Add(d)
	bump := func(s *trakt.ActivityStamps) {
		s.WatchedAt = s.WatchedAt.Add(d)
		s.PlaybackAt = s.PlaybackAt.Add(d)
		s.RatedAt = s.RatedAt.Add(d)
	}
	bump(&la.Movies)
	bump(&la.Episodes)
	bump(&la.Shows)
	f.lastActs = &la
}

func (f *fakeRemote) writeCallCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.addHistoryCalls) + len(f.removeHistoryCalls) + len(f.setRatingsCalls) +
		len(f.removeRatingsCalls) + len(f.scrobbleCalls) + len(f.deletePlaybackCalls)
}

func (f *fakeRemote) readSummary() fakeReadCounts {
	f.mu.Lock()
	defer f.mu.Unlock()
	return fakeReadCounts{
		accountCalls:        f.accountCalls,
		historyPages:        f.historyPages,
		playbackPages:       f.playbackPages,
		ratingsPages:        f.ratingsPages,
		lastActivitiesCalls: f.lastActivitiesCalls,
	}
}

func (f *fakeRemote) addHistories() []trakt.History {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]trakt.History, len(f.addHistoryCalls))
	for i, h := range f.addHistoryCalls {
		out[i] = cloneHistory(h)
	}
	return out
}

func (f *fakeRemote) removeHistories() []trakt.History {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]trakt.History, len(f.removeHistoryCalls))
	for i, h := range f.removeHistoryCalls {
		out[i] = cloneHistory(h)
	}
	return out
}

func (f *fakeRemote) setRatingCalls() [][]trakt.RatingUpdate {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([][]trakt.RatingUpdate, len(f.setRatingsCalls))
	for i, u := range f.setRatingsCalls {
		out[i] = cloneRatingUpdates(u)
	}
	return out
}

func (f *fakeRemote) removeRatingCalls() [][]trakt.RatingUpdate {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([][]trakt.RatingUpdate, len(f.removeRatingsCalls))
	for i, u := range f.removeRatingsCalls {
		out[i] = cloneRatingUpdates(u)
	}
	return out
}

func (f *fakeRemote) scrobbles() []fakeScrobble {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]fakeScrobble(nil), f.scrobbleCalls...)
}

func (f *fakeRemote) deletedPlaybacks() []int64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]int64(nil), f.deletePlaybackCalls...)
}

// ---- engine harness --------------------------------------------------------

type engineEnv struct {
	t      *testing.T
	st     *scrape.Store
	libID  int64
	fake   *fakeRemote
	now    time.Time
	active string
	eng    *Engine
}

func newEngineEnv(t *testing.T) *engineEnv {
	t.Helper()
	st, err := scrape.Open(filepath.Join(t.TempDir(), "engine.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	lib, err := st.AddLibrary("/media/engine", "movies")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetSyncMeta("first_sync_done", "1"); err != nil {
		t.Fatal(err)
	}
	if err := st.SetSettings(map[string]string{"trakt.account_id": "acct-1"}); err != nil {
		t.Fatal(err)
	}
	env := &engineEnv{t: t, st: st, libID: lib.ID, fake: newFakeRemote(), now: time.Unix(1_800_000_000, 0)}
	env.rebuildEngine()
	return env
}

func (e *engineEnv) rebuildEngine() {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	e.eng = New(Options{
		Store:        e.st,
		Remote:       e.fake,
		Now:          func() time.Time { return e.now },
		Log:          logger,
		ActiveEntity: func() string { return e.active },
	})
}

func (e *engineEnv) addItems(items ...*scrape.Item) map[string]int64 {
	e.t.Helper()
	if err := e.st.UpsertItems(e.libID, items); err != nil {
		e.t.Fatal(err)
	}
	byKey, err := e.st.ItemsByLibrary(e.libID)
	if err != nil {
		e.t.Fatal(err)
	}
	out := map[string]int64{}
	for k, it := range byKey {
		if it != nil {
			out[k] = it.ID
		}
	}
	return out
}

func (e *engineEnv) run(s Settings) (Summary, error) {
	return e.eng.RunOnce(context.Background(), s)
}

func (e *engineEnv) syncItem(entity string) *scrape.SyncItem {
	e.t.Helper()
	it, err := e.st.GetSyncItem(entity)
	if err != nil {
		e.t.Fatal(err)
	}
	return it
}

func movieItem(key string, tmdb int64) *scrape.Item {
	return &scrape.Item{Key: key, Kind: scrape.KindMovie, Title: key, TMDBID: tmdb, Paths: []string{"/" + key + ".mkv"}, State: scrape.MatchAuto}
}

func seriesItem(key string, tmdb int64) *scrape.Item {
	return &scrape.Item{Key: key, Kind: scrape.KindSeries, Title: key, TMDBID: tmdb, Paths: []string{"/" + key}, State: scrape.MatchAuto}
}

func episodeItem(key, seriesKey string, season, ep int) *scrape.Item {
	return &scrape.Item{
		Key: key, Kind: scrape.KindEpisode, Title: key, SeriesKey: seriesKey,
		Season: season, Episode: ep, Paths: []string{"/" + key + ".mkv"}, State: scrape.MatchAuto,
	}
}

func engOutbox(t *testing.T, st *scrape.Store) []scrape.OutboxEntry {
	t.Helper()
	out, err := st.Outbox()
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func engWatch(t *testing.T, st *scrape.Store, id int64) scrape.WatchInfo {
	t.Helper()
	m, err := st.ProgressBatch([]int64{id})
	if err != nil {
		t.Fatal(err)
	}
	return m[id]
}

func engEnqueue(t *testing.T, st *scrape.Store, entity, field, op string, value float64, at, itemID int64) {
	t.Helper()
	if err := st.EnqueueOutbox(entity, field, op, value, at, itemID); err != nil {
		t.Fatal(err)
	}
}

// ---- tests -----------------------------------------------------------------

func TestEngineRemoteApplyDoesNotEcho(t *testing.T) {
	env := newEngineEnv(t)
	ids := env.addItems(movieItem("m:110", 110))
	id := ids["m:110"]
	watchedAt := time.Unix(1_700_000_100, 0)
	env.fake.setHistory(trakt.HistoryEvent{Type: "movie", MovieTMDB: 110, PlayedAt: watchedAt})

	sum, err := env.run(DefaultSettings())
	if err != nil {
		t.Fatalf("RunOnce: %v", err)
	}
	if sum.Applied != 1 || sum.Pushed != 0 {
		t.Fatalf("summary = %+v, want Applied=1 Pushed=0", sum)
	}

	info, err := env.st.ProgressBatch([]int64{id})
	if err != nil {
		t.Fatal(err)
	}
	if w := info[id]; !w.Watched {
		t.Fatalf("local watched = %+v, want watched", w)
	}
	if out := engOutbox(t, env.st); len(out) != 0 {
		t.Fatalf("outbox = %+v, want empty", out)
	}
	it := env.syncItem("movie:110")
	if it == nil || !it.BaseWatched || it.BaseWatchedAt != watchedAt.Unix() || !it.RemoteWatched {
		t.Fatalf("sync item = %+v, want watched baseline remote", it)
	}
	if n := env.fake.writeCallCount(); n != 0 {
		t.Fatalf("remote write calls = %d, want 0", n)
	}
	if meta, _ := env.st.SyncMeta("last_activities"); meta == "" {
		t.Fatal("last_activities not stored")
	}
	if meta, _ := env.st.SyncMeta("last_sync_at"); meta == "" {
		t.Fatal("last_sync_at not stored")
	}
	if meta, _ := env.st.SyncMeta("last_error"); meta != "" {
		t.Fatalf("last_error = %q, want empty", meta)
	}

	readsBefore := env.fake.readSummary()
	watchBefore := engWatch(t, env.st, id)
	sum2, err := env.run(DefaultSettings())
	if err != nil {
		t.Fatalf("second RunOnce: %v", err)
	}
	if sum2 != (Summary{}) {
		t.Fatalf("second summary = %+v, want zero", sum2)
	}
	if watchAfter := engWatch(t, env.st, id); watchAfter != watchBefore {
		t.Fatalf("local state changed on second run: %+v -> %+v", watchBefore, watchAfter)
	}
	readsAfter := env.fake.readSummary()
	if readsAfter.historyPages != readsBefore.historyPages || readsAfter.playbackPages != readsBefore.playbackPages ||
		readsAfter.ratingsPages != readsBefore.ratingsPages {
		t.Fatalf("second run pulled again: before=%+v after=%+v", readsBefore, readsAfter)
	}
	if n := env.fake.writeCallCount(); n != 0 {
		t.Fatalf("remote write calls after second run = %d, want 0", n)
	}
	if out := engOutbox(t, env.st); len(out) != 0 {
		t.Fatalf("outbox after second run = %+v, want empty", out)
	}
}

func TestEngineIgnoresCheckinEchoPlaybackProgress(t *testing.T) {
	env := newEngineEnv(t)
	ids := env.addItems(movieItem("m:126", 126))
	id := ids["m:126"]
	if err := env.st.SetProgress(id, 5.2, 100); err != nil {
		t.Fatal(err)
	}
	if err := env.st.UpsertSyncItem(scrape.SyncItem{
		Entity: "movie:126", LocalItemID: id, Kind: "movie", TMDBID: 126, TraktID: 10,
		BaseProgress: 1.1, RemoteProgress: 1.1, RemoteProgressAt: 100,
	}); err != nil {
		t.Fatal(err)
	}
	engEnqueue(t, env.st, "movie:126", "progress", "set", 5.2, 200, id)
	env.fake.setPlayback(trakt.PlaybackEntry{
		ID: 20, Type: "movie", Progress: 6.75, PausedAt: time.Unix(1_700_000_300, 0), MovieTMDB: 126,
	})
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	eng := New(Options{
		Store: env.st, Remote: env.fake, Now: func() time.Time { return env.now }, Log: logger,
		IgnoreRemoteProgress: func(entity string) bool { return entity == "movie:126" },
	})

	if _, err := eng.RunOnce(context.Background(), DefaultSettings()); err != nil {
		t.Fatalf("RunOnce: %v", err)
	}
	conflicts, err := env.st.ListConflicts(10)
	if err != nil || len(conflicts) != 0 {
		t.Fatalf("conflicts = %+v, %v; want none for own check-in echo", conflicts, err)
	}
	scrobs := env.fake.scrobbles()
	want := fakeScrobble{media: trakt.Media{MovieTMDB: 126}, action: "pause", progress: 5.2}
	if len(scrobs) != 1 || scrobs[0] != want {
		t.Fatalf("scrobbles = %+v, want [%+v] (local final must overwrite echo)", scrobs, want)
	}
	if got := env.fake.deletedPlaybacks(); len(got) != 0 {
		t.Fatalf("DeletePlayback calls = %v, want none", got)
	}
	if pos, _, _ := env.st.Progress(id); pos != 5.2 {
		t.Fatalf("local progress = %v, want 5.2", pos)
	}
	it := env.syncItem("movie:126")
	if it == nil || it.BaseProgress != 5.2 || it.RemoteProgress != 5.2 || it.TraktID != 20 {
		t.Fatalf("sync item = %+v, want base/remote 5.2 and TraktID 20", it)
	}
}

func TestEngineSubOnePercentProgressDoesNotCallTrakt(t *testing.T) {
	env := newEngineEnv(t)
	ids := env.addItems(movieItem("m:125", 125))
	id := ids["m:125"]
	if err := env.st.SetProgress(id, 0.5, 100); err != nil {
		t.Fatal(err)
	}
	engEnqueue(t, env.st, "movie:125", "progress", "set", 0.5, 100, id)

	sum, err := env.run(DefaultSettings())
	if err != nil {
		t.Fatalf("RunOnce with sub-1%% progress: %v", err)
	}
	if sum.Pushed != 0 {
		t.Fatalf("Pushed = %d, want 0", sum.Pushed)
	}
	if got := env.fake.scrobbles(); len(got) != 0 {
		t.Fatalf("scrobbles = %+v, want none", got)
	}
	if got := env.fake.deletedPlaybacks(); len(got) != 0 {
		t.Fatalf("DeletePlayback calls = %v, want none", got)
	}
	if out := engOutbox(t, env.st); len(out) != 0 {
		t.Fatalf("outbox = %+v, want empty", out)
	}
	if pos, dur, ok := env.st.Progress(id); !ok || pos != 0.5 || dur != 100 {
		t.Fatalf("local progress = %v/%v ok=%v, want unchanged 0.5/100", pos, dur, ok)
	}
	it := env.syncItem("movie:125")
	if it == nil || it.BaseProgress != 0 || it.RemoteProgress != 0 {
		t.Fatalf("sync item = %+v, want base/remote progress 0", it)
	}
}

func TestEngineProgressConflictNoRegression(t *testing.T) {
	t.Run("remote farther wins", func(t *testing.T) {
		env := newEngineEnv(t)
		ids := env.addItems(movieItem("m:120", 120))
		id := ids["m:120"]
		if err := env.st.SetProgress(id, 5, 100); err != nil {
			t.Fatal(err)
		}
		engEnqueue(t, env.st, "movie:120", "progress", "set", 5, 100, id)
		env.fake.setPlayback(trakt.PlaybackEntry{
			ID: 55, Type: "movie", Progress: 10, PausedAt: time.Unix(1_700_000_200, 0), MovieTMDB: 120,
		})

		sum, err := env.run(DefaultSettings())
		if err != nil {
			t.Fatalf("RunOnce: %v", err)
		}
		if sum.Pushed != 0 {
			t.Fatalf("Pushed = %d, want 0", sum.Pushed)
		}
		if got := env.fake.scrobbles(); len(got) != 0 {
			t.Fatalf("scrobbles = %+v, want none", got)
		}
		if got := env.fake.deletedPlaybacks(); len(got) != 0 {
			t.Fatalf("DeletePlayback calls = %v, want none", got)
		}
		pos, dur, ok := env.st.Progress(id)
		if !ok || pos != 10 || dur != 100 {
			t.Fatalf("local progress = %v/%v ok=%v, want 10/100", pos, dur, ok)
		}
		if out := engOutbox(t, env.st); len(out) != 0 {
			t.Fatalf("outbox = %+v, want empty", out)
		}
		it := env.syncItem("movie:120")
		if it == nil || it.BaseProgress != 10 || it.RemoteProgress != 10 {
			t.Fatalf("sync item = %+v, want progress 10/10", it)
		}
		conflicts, err := env.st.ListConflicts(10)
		if err != nil || len(conflicts) != 1 || conflicts[0].Resolution != "auto:farthest" || conflicts[0].ResolvedValue != "10" {
			t.Fatalf("conflicts = %+v, %v", conflicts, err)
		}
	})

	t.Run("local farther pushes", func(t *testing.T) {
		env := newEngineEnv(t)
		ids := env.addItems(movieItem("m:121", 121))
		id := ids["m:121"]
		if err := env.st.SetProgress(id, 10, 100); err != nil {
			t.Fatal(err)
		}
		engEnqueue(t, env.st, "movie:121", "progress", "set", 10, 100, id)
		env.fake.setPlayback(trakt.PlaybackEntry{
			ID: 56, Type: "movie", Progress: 5, PausedAt: time.Unix(1_700_000_200, 0), MovieTMDB: 121,
		})

		sum, err := env.run(DefaultSettings())
		if err != nil {
			t.Fatalf("RunOnce: %v", err)
		}
		if sum.Pushed != 1 {
			t.Fatalf("Pushed = %d, want 1", sum.Pushed)
		}
		scrobs := env.fake.scrobbles()
		want := fakeScrobble{media: trakt.Media{MovieTMDB: 121}, action: "pause", progress: 10}
		if len(scrobs) != 1 || scrobs[0] != want {
			t.Fatalf("scrobbles = %+v, want [%+v]", scrobs, want)
		}
		if got := env.fake.deletedPlaybacks(); len(got) != 0 {
			t.Fatalf("DeletePlayback calls = %v, want none", got)
		}
		pos, dur, ok := env.st.Progress(id)
		if !ok || pos != 10 || dur != 100 {
			t.Fatalf("local progress = %v/%v ok=%v, want 10/100", pos, dur, ok)
		}
		if out := engOutbox(t, env.st); len(out) != 0 {
			t.Fatalf("outbox = %+v, want empty", out)
		}
		it := env.syncItem("movie:121")
		if it == nil || it.BaseProgress != 10 || it.RemoteProgress != 10 {
			t.Fatalf("sync item = %+v, want progress 10/10", it)
		}
	})
}

func TestEnginePushAndBaselineUpdate(t *testing.T) {
	env := newEngineEnv(t)
	ids := env.addItems(
		movieItem("m:101", 101),
		movieItem("m:102", 102),
		movieItem("m:103", 103),
		movieItem("m:104", 104),
		movieItem("m:105", 105),
		seriesItem("s:900", 900),
		episodeItem("e:900:1:2", "s:900", 1, 2),
	)
	if err := env.st.SetProgress(ids["m:103"], 30, 100); err != nil {
		t.Fatal(err)
	}
	engEnqueue(t, env.st, "movie:101", "watched", "set", 1, 100, ids["m:101"])
	engEnqueue(t, env.st, "movie:102", "watched", "set", 1, 110, ids["m:102"])
	engEnqueue(t, env.st, "episode:900:1:2", "watched", "set", 1, 120, ids["e:900:1:2"])
	engEnqueue(t, env.st, "movie:103", "progress", "set", 30, 130, ids["m:103"])
	engEnqueue(t, env.st, "movie:104", "rating", "set", 8, 140, ids["m:104"])
	engEnqueue(t, env.st, "movie:105", "rating", "set", 9, 150, ids["m:105"])

	sum, err := env.run(DefaultSettings())
	if err != nil {
		t.Fatalf("RunOnce: %v", err)
	}
	if sum.Pushed != 6 {
		t.Fatalf("Pushed = %d, want 6", sum.Pushed)
	}
	if out := engOutbox(t, env.st); len(out) != 0 {
		t.Fatalf("outbox = %+v, want empty", out)
	}

	adds := env.fake.addHistories()
	wantHist := trakt.History{
		Movies: []int64{101, 102},
		Shows:  []trakt.Show{{TMDB: 900, Seasons: []trakt.Season{{Number: 1, Episodes: []int{2}}}}},
	}
	if len(adds) != 1 || !reflect.DeepEqual(adds[0], wantHist) {
		t.Fatalf("AddHistory calls = %+v, want [%+v]", adds, wantHist)
	}
	if got := env.fake.removeHistories(); len(got) != 0 {
		t.Fatalf("RemoveHistory calls = %+v, want none", got)
	}
	scrobs := env.fake.scrobbles()
	wantScrobble := fakeScrobble{media: trakt.Media{MovieTMDB: 103}, action: "pause", progress: 30}
	if len(scrobs) != 1 || scrobs[0] != wantScrobble {
		t.Fatalf("scrobbles = %+v, want [%+v]", scrobs, wantScrobble)
	}
	ratingSets := env.fake.setRatingCalls()
	wantRatings := []trakt.RatingUpdate{{MovieTMDB: 104, Rating: 8}, {MovieTMDB: 105, Rating: 9}}
	if len(ratingSets) != 1 || !reflect.DeepEqual(ratingSets[0], wantRatings) {
		t.Fatalf("SetRatings calls = %+v, want [%+v]", ratingSets, wantRatings)
	}
	if got := env.fake.removeRatingCalls(); len(got) != 0 {
		t.Fatalf("RemoveRatings calls = %+v, want none", got)
	}

	watchedChecks := []struct {
		entity string
		at     int64
	}{
		{"movie:101", 100},
		{"movie:102", 110},
		{"episode:900:1:2", 120},
	}
	for _, tc := range watchedChecks {
		it := env.syncItem(tc.entity)
		if it == nil || !it.BaseWatched || it.BaseWatchedAt < tc.at || !it.RemoteWatched || it.RemoteWatchedAt != it.BaseWatchedAt {
			t.Fatalf("%s sync item = %+v, want watched baseline/remote at >= %d", tc.entity, it, tc.at)
		}
	}
	progressItem := env.syncItem("movie:103")
	if progressItem == nil || progressItem.BaseProgress != 30 || progressItem.RemoteProgress != 30 {
		t.Fatalf("progress sync item = %+v, want 30/30", progressItem)
	}
	for entity, rating := range map[string]int{"movie:104": 8, "movie:105": 9} {
		it := env.syncItem(entity)
		if it == nil || it.BaseRating != rating || it.RemoteRating != rating {
			t.Fatalf("%s sync item = %+v, want rating %d", entity, it, rating)
		}
	}
}

func TestEngineRemoteRemovals(t *testing.T) {
	env := newEngineEnv(t)
	ids := env.addItems(
		movieItem("m:201", 201),
		movieItem("m:202", 202),
		movieItem("m:203", 203),
	)
	idWatched, idProgress, idRated := ids["m:201"], ids["m:202"], ids["m:203"]
	if err := env.st.SetProgress(idProgress, 0, 100); err != nil {
		t.Fatal(err)
	}
	watchAt := time.Unix(1_700_000_100, 0)
	pauseAt := time.Unix(1_700_000_200, 0)
	rateAt := time.Unix(1_700_000_300, 0)
	env.fake.setHistory(trakt.HistoryEvent{Type: "movie", MovieTMDB: 201, PlayedAt: watchAt})
	env.fake.setPlayback(trakt.PlaybackEntry{ID: 77, Type: "movie", Progress: 50, PausedAt: pauseAt, MovieTMDB: 202})
	env.fake.setRatings(trakt.RatingItem{Type: "movie", MovieTMDB: 203, Rating: 7, RatedAt: rateAt})

	if _, err := env.run(DefaultSettings()); err != nil {
		t.Fatalf("first RunOnce: %v", err)
	}
	if w := engWatch(t, env.st, idWatched); !w.Watched {
		t.Fatalf("local watched after first run = %+v, want watched", w)
	}
	if pos, dur, ok := env.st.Progress(idProgress); !ok || pos != 50 || dur != 100 {
		t.Fatalf("local progress after first run = %v/%v ok=%v, want 50/100", pos, dur, ok)
	}
	if got, err := env.st.UserRating(idRated); err != nil || got != 7 {
		t.Fatalf("local rating after first run = %d, %v; want 7", got, err)
	}

	env.fake.setHistory()
	env.fake.setPlayback()
	env.fake.setRatings()
	env.fake.bumpLastActivities(time.Hour)
	env.now = time.Unix(1_800_000_500, 0)

	sum, err := env.run(DefaultSettings())
	if err != nil {
		t.Fatalf("second RunOnce: %v", err)
	}
	if sum.Pushed != 0 || sum.Applied != 3 {
		t.Fatalf("second summary = %+v, want Pushed=0 Applied=3", sum)
	}
	if w := engWatch(t, env.st, idWatched); w.Watched {
		t.Fatalf("local watched after removal = %+v, want unwatched", w)
	}
	if w := engWatch(t, env.st, idProgress); w.Position != 0 {
		t.Fatalf("local progress after removal = %+v, want position 0", w)
	}
	if got, err := env.st.UserRating(idRated); err != nil || got != 0 {
		t.Fatalf("local rating after removal = %d, %v; want 0", got, err)
	}
	if out := engOutbox(t, env.st); len(out) != 0 {
		t.Fatalf("outbox = %+v, want empty", out)
	}
	if n := env.fake.writeCallCount(); n != 0 {
		t.Fatalf("remote write calls = %d, want 0", n)
	}
	itWatched := env.syncItem("movie:201")
	if itWatched == nil || itWatched.BaseWatched || itWatched.RemoteWatched || itWatched.BaseWatchedAt != 0 {
		t.Fatalf("watched sync item = %+v, want cleared", itWatched)
	}
	itProgress := env.syncItem("movie:202")
	if itProgress == nil || itProgress.BaseProgress != 0 || itProgress.RemoteProgress != 0 || itProgress.TraktID != 0 {
		t.Fatalf("progress sync item = %+v, want cleared", itProgress)
	}
	itRated := env.syncItem("movie:203")
	if itRated == nil || itRated.BaseRating != 0 || itRated.RemoteRating != 0 {
		t.Fatalf("rating sync item = %+v, want cleared", itRated)
	}
}

func TestEngineAppliesRemoteToAllLocalCopies(t *testing.T) {
	env := newEngineEnv(t)
	ids := env.addItems(movieItem("m:500a", 500), movieItem("m:500b", 500))
	idA, idB := ids["m:500a"], ids["m:500b"]
	if err := env.st.SetProgress(idA, 0, 100); err != nil {
		t.Fatal(err)
	}
	if err := env.st.SetProgress(idB, 0, 200); err != nil {
		t.Fatal(err)
	}
	watchAt := time.Unix(1_700_001_000, 0)
	pauseAt := time.Unix(1_700_001_100, 0)
	rateAt := time.Unix(1_700_001_050, 0)
	env.fake.setHistory(trakt.HistoryEvent{Type: "movie", MovieTMDB: 500, PlayedAt: watchAt})
	env.fake.setPlayback(trakt.PlaybackEntry{ID: 88, Type: "movie", Progress: 40, PausedAt: pauseAt, MovieTMDB: 500})
	env.fake.setRatings(trakt.RatingItem{Type: "movie", MovieTMDB: 500, Rating: 9, RatedAt: rateAt})

	sum, err := env.run(DefaultSettings())
	if err != nil {
		t.Fatalf("RunOnce: %v", err)
	}
	if sum.Pushed != 0 || sum.Applied != 1 {
		t.Fatalf("summary = %+v, want Pushed=0 Applied=1", sum)
	}
	if out := engOutbox(t, env.st); len(out) != 0 {
		t.Fatalf("outbox = %+v, want empty", out)
	}
	if n := env.fake.writeCallCount(); n != 0 {
		t.Fatalf("remote write calls = %d, want 0", n)
	}

	wA := engWatch(t, env.st, idA)
	wB := engWatch(t, env.st, idB)
	if !wA.Watched || wA.Position != 40 || wA.Duration != 100 {
		t.Fatalf("copy A = %+v, want watched at 40/100", wA)
	}
	if !wB.Watched || wB.Position != 80 || wB.Duration != 200 {
		t.Fatalf("copy B = %+v, want watched at 80/200", wB)
	}
	for _, id := range []int64{idA, idB} {
		got, err := env.st.UserRating(id)
		if err != nil || got != 9 {
			t.Fatalf("rating of item %d = %d, %v; want 9", id, got, err)
		}
	}
	it := env.syncItem("movie:500")
	if it == nil || !it.BaseWatched || it.BaseWatchedAt != watchAt.Unix() ||
		it.BaseProgress != 40 || it.BaseRating != 9 || it.RemoteRating != 9 {
		t.Fatalf("sync item = %+v", it)
	}
}

func TestEngineDefersActivePlayback(t *testing.T) {
	env := newEngineEnv(t)
	ids := env.addItems(movieItem("m:601", 601))
	id := ids["m:601"]
	if err := env.st.SetProgress(id, 25, 100); err != nil {
		t.Fatal(err)
	}
	env.fake.setPlayback(trakt.PlaybackEntry{
		ID: 66, Type: "movie", Progress: 40, PausedAt: time.Unix(1_700_002_000, 0), MovieTMDB: 601,
	})
	env.active = "movie:601"

	sum1, err := env.run(DefaultSettings())
	if err != nil {
		t.Fatalf("first RunOnce: %v", err)
	}
	if sum1.Pushed != 0 || sum1.Applied != 0 {
		t.Fatalf("first summary = %+v, want Pushed=0 Applied=0", sum1)
	}
	if pos, dur, ok := env.st.Progress(id); !ok || pos != 25 || dur != 100 {
		t.Fatalf("local progress during active playback = %v/%v ok=%v, want 25/100", pos, dur, ok)
	}
	it := env.syncItem("movie:601")
	if it == nil || it.RemoteProgress != 40 || it.BaseProgress != 0 {
		t.Fatalf("sync item after deferred run = %+v, want remote=40 base=0", it)
	}
	if out := engOutbox(t, env.st); len(out) != 0 {
		t.Fatalf("outbox = %+v, want empty", out)
	}

	env.active = ""
	sum2, err := env.run(DefaultSettings())
	if err != nil {
		t.Fatalf("second RunOnce: %v", err)
	}
	if sum2.Pushed != 0 || sum2.Applied != 1 {
		t.Fatalf("second summary = %+v, want Pushed=0 Applied=1", sum2)
	}
	if pos, dur, ok := env.st.Progress(id); !ok || pos != 40 || dur != 100 {
		t.Fatalf("local progress after playback ended = %v/%v ok=%v, want 40/100", pos, dur, ok)
	}
	it = env.syncItem("movie:601")
	if it == nil || it.BaseProgress != 40 || it.RemoteProgress != 40 {
		t.Fatalf("sync item after apply = %+v, want 40/40", it)
	}
	if n := env.fake.writeCallCount(); n != 0 {
		t.Fatalf("remote write calls = %d, want 0", n)
	}
}

func TestEngineRetainsOutboxOnError(t *testing.T) {
	for _, tc := range []struct {
		name string
		msg  string
	}{
		{"429", "trakt: HTTP 429: Too Many Requests"},
		{"500", "trakt: HTTP 500: Internal Server Error"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := newEngineEnv(t)
			ids := env.addItems(movieItem("m:130", 130))
			id := ids["m:130"]
			engEnqueue(t, env.st, "movie:130", "watched", "set", 1, 100, id)
			env.fake.mu.Lock()
			env.fake.addHistoryErr = errors.New(tc.msg)
			env.fake.mu.Unlock()

			sum, err := env.run(DefaultSettings())
			if err == nil {
				t.Fatal("RunOnce succeeded, want error")
			}
			if !strings.Contains(err.Error(), tc.name) {
				t.Fatalf("error = %v, want mention of %s", err, tc.name)
			}
			if sum.Pushed != 0 {
				t.Fatalf("Pushed = %d, want 0", sum.Pushed)
			}
			out := engOutbox(t, env.st)
			if len(out) != 1 || out[0].Entity != "movie:130" || out[0].Field != "watched" {
				t.Fatalf("outbox after failure = %+v, want retained watched entry", out)
			}
			status := env.eng.Status()
			if !strings.Contains(status.LastError, tc.name) {
				t.Fatalf("Status().LastError = %q, want %s", status.LastError, tc.name)
			}
			if status.Pending != 1 {
				t.Fatalf("Status().Pending = %d, want 1", status.Pending)
			}
			if v, _ := env.st.SyncMeta("last_sync_at"); v != "" {
				t.Fatalf("last_sync_at = %q after failed push, want empty", v)
			}
			if got := env.fake.addHistories(); len(got) != 1 {
				t.Fatalf("AddHistory attempts after failure = %d, want 1", len(got))
			}

			env.fake.mu.Lock()
			env.fake.addHistoryErr = nil
			env.fake.mu.Unlock()
			env.now = env.now.Add(time.Minute)
			sum, err = env.run(DefaultSettings())
			if err != nil {
				t.Fatalf("retry RunOnce: %v", err)
			}
			if sum.Pushed != 1 {
				t.Fatalf("retry Pushed = %d, want 1", sum.Pushed)
			}
			if out := engOutbox(t, env.st); len(out) != 0 {
				t.Fatalf("outbox after retry = %+v, want empty", out)
			}
			if got := env.fake.addHistories(); len(got) != 2 {
				t.Fatalf("AddHistory attempts after retry = %d, want 2", len(got))
			}
			status = env.eng.Status()
			if status.LastError != "" || status.Pending != 0 || status.LastSyncAt == 0 {
				t.Fatalf("Status() after retry = %+v", status)
			}
			it := env.syncItem("movie:130")
			if it == nil || !it.BaseWatched || !it.RemoteWatched {
				t.Fatalf("sync item after retry = %+v, want watched", it)
			}
		})
	}
}

func TestEngineAccountMismatchResets(t *testing.T) {
	env := newEngineEnv(t)
	ids := env.addItems(movieItem("m:140", 140))
	id := ids["m:140"]
	if err := env.st.SetSettings(map[string]string{"trakt.account_id": "acct-A"}); err != nil {
		t.Fatal(err)
	}
	if err := env.st.SetItemWatched(id, true); err != nil {
		t.Fatal(err)
	}
	engEnqueue(t, env.st, "movie:140", "watched", "set", 1, 100, id)
	if err := env.st.UpsertSyncItem(scrape.SyncItem{
		Entity: "movie:140", LocalItemID: id, Kind: "movie", TMDBID: 140,
		BaseWatched: true, BaseWatchedAt: 100,
	}); err != nil {
		t.Fatal(err)
	}
	if err := env.st.SetSyncMeta("last_activities", `{"all":"2026-01-01T00:00:00Z"}`); err != nil {
		t.Fatal(err)
	}
	if err := env.st.SetSyncMeta("last_sync_at", "123"); err != nil {
		t.Fatal(err)
	}
	env.fake.setAccountID("acct-B")
	env.fake.setHistory(trakt.HistoryEvent{Type: "movie", MovieTMDB: 140, PlayedAt: time.Unix(1_700_000_100, 0)})

	_, err := env.run(DefaultSettings())
	if !errors.Is(err, ErrInitialSyncPending) {
		t.Fatalf("RunOnce error = %v, want ErrInitialSyncPending", err)
	}
	if out := engOutbox(t, env.st); len(out) != 0 {
		t.Fatalf("outbox = %+v, want cleared", out)
	}
	if it := env.syncItem("movie:140"); it != nil {
		t.Fatalf("sync item = %+v, want cleared", it)
	}
	if v, _ := env.st.SyncMeta("first_sync_done"); v != "0" {
		t.Fatalf("first_sync_done = %q, want 0", v)
	}
	for _, k := range []string{"last_activities", "last_sync_at", "last_error"} {
		if v, _ := env.st.SyncMeta(k); v != "" {
			t.Fatalf("meta %s = %q, want cleared", k, v)
		}
	}
	kv, err := env.st.Settings()
	if err != nil {
		t.Fatal(err)
	}
	if kv["trakt.account_id"] != "acct-B" {
		t.Fatalf("trakt.account_id = %q, want acct-B", kv["trakt.account_id"])
	}
	if n := env.fake.writeCallCount(); n != 0 {
		t.Fatalf("remote write calls = %d, want 0 (old outbox must not push)", n)
	}
	if w := engWatch(t, env.st, id); !w.Watched {
		t.Fatalf("local watched = %+v, want preserved", w)
	}
	status := env.eng.Status()
	if !status.NeedsInitialSync || status.FirstSyncDone {
		t.Fatalf("Status() = %+v, want NeedsInitialSync", status)
	}
	if status.Pending != 0 || status.PendingConflicts != 0 || status.LastError != "" {
		t.Fatalf("Status() = %+v, want clean pending/error", status)
	}
}

func TestEngineRequiresFirstSyncConfirmation(t *testing.T) {
	env := newEngineEnv(t)
	ids := env.addItems(movieItem("m:150", 150))
	id := ids["m:150"]
	engEnqueue(t, env.st, "movie:150", "watched", "set", 1, 100, id)
	if err := env.st.SetSyncMeta("first_sync_done", "0"); err != nil {
		t.Fatal(err)
	}
	if _, err := env.run(DefaultSettings()); !errors.Is(err, ErrInitialSyncPending) {
		t.Fatalf("RunOnce error = %v, want ErrInitialSyncPending", err)
	}
	if out := engOutbox(t, env.st); len(out) != 1 {
		t.Fatalf("outbox = %+v, want retained", out)
	}
	if n := env.fake.writeCallCount(); n != 0 {
		t.Fatalf("remote write calls = %d, want 0", n)
	}
	if status := env.eng.Status(); !status.NeedsInitialSync || status.Pending != 1 {
		t.Fatalf("Status() = %+v", status)
	}
}

func TestEngineSingleFlight(t *testing.T) {
	env := newEngineEnv(t)
	entered := make(chan struct{})
	gate := make(chan struct{})
	env.fake.mu.Lock()
	env.fake.enteredLastActs = entered
	env.fake.blockLastActs = gate
	env.fake.mu.Unlock()

	done := make(chan error, 1)
	go func() {
		_, err := env.run(DefaultSettings())
		done <- err
	}()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("first run did not reach LastActivities")
	}
	if !env.eng.Status().Syncing {
		t.Fatal("Status().Syncing = false during run")
	}
	sum, err := env.run(DefaultSettings())
	if err != nil || sum.Skipped != 1 {
		t.Fatalf("concurrent RunOnce = %+v, %v; want Skipped=1, nil", sum, err)
	}
	close(gate)
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("first run: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("first run did not finish")
	}
	if env.eng.Status().Syncing {
		t.Fatal("Status().Syncing = true after run")
	}
}

func TestEngineWholeShowHistoryExpandsLocalEpisodes(t *testing.T) {
	env := newEngineEnv(t)
	ids := env.addItems(
		seriesItem("s:800", 800),
		episodeItem("e:800:1:1", "s:800", 1, 1),
		episodeItem("e:800:1:2", "s:800", 1, 2),
		episodeItem("e:800:0:1", "s:800", 0, 1),
	)
	playedAt := time.Unix(1_700_003_000, 0)
	env.fake.setHistory(trakt.HistoryEvent{Type: "show", ShowTMDB: 800, PlayedAt: playedAt})

	sum, err := env.run(DefaultSettings())
	if err != nil {
		t.Fatalf("RunOnce: %v", err)
	}
	if sum.Pushed != 0 || sum.Applied != 2 {
		t.Fatalf("summary = %+v, want Pushed=0 Applied=2", sum)
	}
	for _, key := range []string{"e:800:1:1", "e:800:1:2"} {
		if w := engWatch(t, env.st, ids[key]); !w.Watched {
			t.Fatalf("%s = %+v, want watched", key, w)
		}
	}
	if w := engWatch(t, env.st, ids["e:800:0:1"]); w.Watched {
		t.Fatalf("special S00E01 = %+v, want unwatched", w)
	}
	for _, entity := range []string{"episode:800:1:1", "episode:800:1:2"} {
		it := env.syncItem(entity)
		if it == nil || !it.BaseWatched || it.BaseWatchedAt != playedAt.Unix() {
			t.Fatalf("%s sync item = %+v", entity, it)
		}
	}
	if it := env.syncItem("episode:800:0:1"); it != nil {
		t.Fatalf("special sync item = %+v, want nil", it)
	}
	if out := engOutbox(t, env.st); len(out) != 0 {
		t.Fatalf("outbox = %+v, want empty", out)
	}
	if n := env.fake.writeCallCount(); n != 0 {
		t.Fatalf("remote write calls = %d, want 0", n)
	}
}

func TestEnginePushProgressClearUsesPlaybackID(t *testing.T) {
	env := newEngineEnv(t)
	ids := env.addItems(movieItem("m:350", 350))
	id := ids["m:350"]
	if err := env.st.SetProgress(id, 50, 100); err != nil {
		t.Fatal(err)
	}
	engEnqueue(t, env.st, "movie:350", "progress", "clear", 0, 100, id)
	env.fake.setPlayback(trakt.PlaybackEntry{
		ID: 99, Type: "movie", Progress: 50, PausedAt: time.Unix(1_700_004_000, 0), MovieTMDB: 350,
	})

	sum, err := env.run(DefaultSettings())
	if err != nil {
		t.Fatalf("RunOnce: %v", err)
	}
	if sum.Pushed != 1 {
		t.Fatalf("Pushed = %d, want 1", sum.Pushed)
	}
	if got := env.fake.deletedPlaybacks(); len(got) != 1 || got[0] != 99 {
		t.Fatalf("DeletePlayback calls = %v, want [99]", got)
	}
	if got := env.fake.scrobbles(); len(got) != 0 {
		t.Fatalf("scrobbles = %+v, want none", got)
	}
	if out := engOutbox(t, env.st); len(out) != 0 {
		t.Fatalf("outbox = %+v, want empty", out)
	}
	if w := engWatch(t, env.st, id); w.Position != 0 {
		t.Fatalf("local progress = %+v, want position 0", w)
	}
	it := env.syncItem("movie:350")
	if it == nil || it.BaseProgress != 0 || it.RemoteProgress != 0 || it.TraktID != 0 {
		t.Fatalf("sync item = %+v, want cleared progress and playback id", it)
	}
}

func TestEnginePushProgressClearFallsBackWithoutPlaybackID(t *testing.T) {
	env := newEngineEnv(t)
	ids := env.addItems(movieItem("m:351", 351))
	id := ids["m:351"]
	if err := env.st.SetProgress(id, 50, 100); err != nil {
		t.Fatal(err)
	}
	engEnqueue(t, env.st, "movie:351", "progress", "clear", 0, 100, id)

	sum, err := env.run(DefaultSettings())
	if err != nil {
		t.Fatalf("RunOnce: %v", err)
	}
	if sum.Pushed != 0 {
		t.Fatalf("Pushed = %d, want 0", sum.Pushed)
	}
	if sum.Skipped == 0 {
		t.Fatalf("Skipped = 0, want fallback counted")
	}
	if got := env.fake.deletedPlaybacks(); len(got) != 0 {
		t.Fatalf("DeletePlayback calls = %v, want none", got)
	}
	if got := env.fake.scrobbles(); len(got) != 0 {
		t.Fatalf("scrobbles = %+v, want none", got)
	}
	if out := engOutbox(t, env.st); len(out) != 0 {
		t.Fatalf("outbox = %+v, want empty", out)
	}
	if w := engWatch(t, env.st, id); w.Position != 0 {
		t.Fatalf("local progress = %+v, want position 0", w)
	}
	it := env.syncItem("movie:351")
	if it == nil || it.BaseProgress != 0 || it.RemoteProgress != 0 || it.TraktID != 0 {
		t.Fatalf("sync item = %+v, want cleared progress", it)
	}
}

func TestEnginePushRemovals(t *testing.T) {
	env := newEngineEnv(t)
	ids := env.addItems(
		movieItem("m:170", 170),
		movieItem("m:171", 171),
		seriesItem("s:910", 910),
		episodeItem("e:910:1:2", "s:910", 1, 2),
	)
	engEnqueue(t, env.st, "movie:170", "watched", "clear", 0, 100, ids["m:170"])
	engEnqueue(t, env.st, "episode:910:1:2", "watched", "clear", 0, 110, ids["e:910:1:2"])
	engEnqueue(t, env.st, "movie:171", "rating", "clear", 0, 120, ids["m:171"])

	sum, err := env.run(DefaultSettings())
	if err != nil {
		t.Fatalf("RunOnce: %v", err)
	}
	if sum.Pushed != 3 {
		t.Fatalf("Pushed = %d, want 3", sum.Pushed)
	}
	if out := engOutbox(t, env.st); len(out) != 0 {
		t.Fatalf("outbox = %+v, want empty", out)
	}
	if got := env.fake.addHistories(); len(got) != 0 {
		t.Fatalf("AddHistory calls = %+v, want none", got)
	}
	removes := env.fake.removeHistories()
	wantRemove := trakt.History{
		Movies: []int64{170},
		Shows:  []trakt.Show{{TMDB: 910, Seasons: []trakt.Season{{Number: 1, Episodes: []int{2}}}}},
	}
	if len(removes) != 1 || !reflect.DeepEqual(removes[0], wantRemove) {
		t.Fatalf("RemoveHistory calls = %+v, want [%+v]", removes, wantRemove)
	}
	if got := env.fake.setRatingCalls(); len(got) != 0 {
		t.Fatalf("SetRatings calls = %+v, want none", got)
	}
	ratingRemoves := env.fake.removeRatingCalls()
	wantRatingRemove := []trakt.RatingUpdate{{MovieTMDB: 171}}
	if len(ratingRemoves) != 1 || !reflect.DeepEqual(ratingRemoves[0], wantRatingRemove) {
		t.Fatalf("RemoveRatings calls = %+v, want [%+v]", ratingRemoves, wantRatingRemove)
	}
	for _, entity := range []string{"movie:170", "episode:910:1:2"} {
		it := env.syncItem(entity)
		if it == nil || it.BaseWatched || it.RemoteWatched {
			t.Fatalf("%s sync item = %+v, want unwatched", entity, it)
		}
	}
	it := env.syncItem("movie:171")
	if it == nil || it.BaseRating != 0 || it.RemoteRating != 0 {
		t.Fatalf("rating sync item = %+v, want cleared", it)
	}
}

// ---- review round 1 fixes --------------------------------------------------

type retryAfterTestError struct {
	msg string
	d   time.Duration
}

func (e *retryAfterTestError) Error() string             { return e.msg }
func (e *retryAfterTestError) RetryAfter() time.Duration { return e.d }

func TestEngineBackoffAfterFailure(t *testing.T) {
	env := newEngineEnv(t)
	ids := env.addItems(movieItem("m:160", 160))
	id := ids["m:160"]
	engEnqueue(t, env.st, "movie:160", "watched", "set", 1, 100, id)
	t0 := env.now
	env.fake.mu.Lock()
	env.fake.addHistoryErr = errors.New("trakt: HTTP 429: Too Many Requests")
	env.fake.mu.Unlock()

	if _, err := env.run(DefaultSettings()); err == nil {
		t.Fatal("RunOnce succeeded, want error")
	}
	if v, _ := env.st.SyncMeta("backoff_failures"); v != "1" {
		t.Fatalf("backoff_failures = %q, want 1", v)
	}
	wantNext := t0.Add(time.Minute).Unix()
	if v, _ := env.st.SyncMeta("next_retry_at"); v != strconv.FormatInt(wantNext, 10) {
		t.Fatalf("next_retry_at = %q, want %d", v, wantNext)
	}
	status := env.eng.Status()
	if status.NextRetryAt != wantNext {
		t.Fatalf("Status().NextRetryAt = %d, want %d", status.NextRetryAt, wantNext)
	}
	if !strings.Contains(status.LastError, "429") {
		t.Fatalf("Status().LastError = %q, want 429", status.LastError)
	}
	calls := env.fake.totalCallCount()

	sum, err := env.run(DefaultSettings())
	if !errors.Is(err, ErrBackoff) {
		t.Fatalf("RunOnce during backoff error = %v, want ErrBackoff", err)
	}
	if sum != (Summary{}) {
		t.Fatalf("summary during backoff = %+v, want zero", sum)
	}
	if got := env.fake.totalCallCount(); got != calls {
		t.Fatalf("Remote calls during backoff = %d, want %d (no calls)", got, calls)
	}
	if v, _ := env.st.SyncMeta("backoff_failures"); v != "1" {
		t.Fatalf("backoff_failures during backoff = %q, want 1", v)
	}
	if out := engOutbox(t, env.st); len(out) != 1 {
		t.Fatalf("outbox during backoff = %+v, want retained", out)
	}
	if st := env.eng.Status(); st.LastError != status.LastError {
		t.Fatalf("LastError changed during backoff: %q -> %q", status.LastError, st.LastError)
	}

	env.now = t0.Add(time.Minute - time.Second)
	if _, err := env.run(DefaultSettings()); !errors.Is(err, ErrBackoff) {
		t.Fatalf("RunOnce before next_retry_at error = %v, want ErrBackoff", err)
	}
	if got := env.fake.totalCallCount(); got != calls {
		t.Fatalf("Remote calls before next_retry_at = %d, want %d", got, calls)
	}

	env.now = t0.Add(time.Minute)
	env.fake.mu.Lock()
	env.fake.addHistoryErr = nil
	env.fake.mu.Unlock()
	sum, err = env.run(DefaultSettings())
	if err != nil {
		t.Fatalf("RunOnce after next_retry_at: %v", err)
	}
	if sum.Pushed != 1 {
		t.Fatalf("Pushed after backoff = %d, want 1", sum.Pushed)
	}
	if out := engOutbox(t, env.st); len(out) != 0 {
		t.Fatalf("outbox after success = %+v, want empty", out)
	}
	for _, k := range []string{"backoff_failures", "next_retry_at", metaLastError} {
		if v, _ := env.st.SyncMeta(k); v != "" {
			t.Fatalf("meta %s = %q, want cleared", k, v)
		}
	}
	if st := env.eng.Status(); st.NextRetryAt != 0 || st.LastError != "" || st.LastSyncAt == 0 {
		t.Fatalf("Status() after success = %+v", st)
	}
}

func TestEngineBackoffScheduleEscalates(t *testing.T) {
	env := newEngineEnv(t)
	ids := env.addItems(movieItem("m:161", 161))
	id := ids["m:161"]
	engEnqueue(t, env.st, "movie:161", "watched", "set", 1, 100, id)
	env.fake.mu.Lock()
	env.fake.addHistoryErr = errors.New("trakt: HTTP 500: boom")
	env.fake.mu.Unlock()

	delays := []time.Duration{time.Minute, 5 * time.Minute, 15 * time.Minute, 30 * time.Minute, time.Hour, time.Hour}
	for i, d := range delays {
		wantNext := env.now.Add(d).Unix()
		if _, err := env.run(DefaultSettings()); err == nil {
			t.Fatalf("failure %d: RunOnce succeeded, want error", i+1)
		}
		if v, _ := env.st.SyncMeta("backoff_failures"); v != strconv.Itoa(i+1) {
			t.Fatalf("failure %d: backoff_failures = %q, want %d", i+1, v, i+1)
		}
		if v, _ := env.st.SyncMeta("next_retry_at"); v != strconv.FormatInt(wantNext, 10) {
			t.Fatalf("failure %d: next_retry_at = %q, want %d", i+1, v, wantNext)
		}
		if st := env.eng.Status(); st.NextRetryAt != wantNext {
			t.Fatalf("failure %d: Status().NextRetryAt = %d, want %d", i+1, st.NextRetryAt, wantNext)
		}
		env.now = time.Unix(wantNext, 0)
	}
}

func TestEngineBackoffHonorsRetryAfter(t *testing.T) {
	env := newEngineEnv(t)
	ids := env.addItems(movieItem("m:162", 162))
	id := ids["m:162"]
	engEnqueue(t, env.st, "movie:162", "watched", "set", 1, 100, id)
	t0 := env.now
	env.fake.mu.Lock()
	env.fake.addHistoryErr = &retryAfterTestError{msg: "trakt: HTTP 429: slow down", d: 7 * time.Minute}
	env.fake.mu.Unlock()

	if _, err := env.run(DefaultSettings()); err == nil {
		t.Fatal("RunOnce succeeded, want error")
	}
	wantNext := t0.Add(7 * time.Minute)
	if v, _ := env.st.SyncMeta("backoff_failures"); v != "1" {
		t.Fatalf("backoff_failures = %q, want 1", v)
	}
	if v, _ := env.st.SyncMeta("next_retry_at"); v != strconv.FormatInt(wantNext.Unix(), 10) {
		t.Fatalf("next_retry_at = %q, want %d", v, wantNext.Unix())
	}
	calls := env.fake.totalCallCount()
	env.now = wantNext.Add(-time.Second)
	if _, err := env.run(DefaultSettings()); !errors.Is(err, ErrBackoff) {
		t.Fatalf("RunOnce before retry-after error = %v, want ErrBackoff", err)
	}
	if got := env.fake.totalCallCount(); got != calls {
		t.Fatalf("Remote calls during Retry-After backoff = %d, want %d", got, calls)
	}
	env.now = wantNext
	env.fake.mu.Lock()
	env.fake.addHistoryErr = nil
	env.fake.mu.Unlock()
	if _, err := env.run(DefaultSettings()); err != nil {
		t.Fatalf("RunOnce after Retry-After: %v", err)
	}
	if v, _ := env.st.SyncMeta("next_retry_at"); v != "" {
		t.Fatalf("next_retry_at after success = %q, want cleared", v)
	}
}

func TestEngineDeletePlaybackNotFoundSettlesAndPushesRatings(t *testing.T) {
	env := newEngineEnv(t)
	ids := env.addItems(movieItem("m:360", 360), movieItem("m:361", 361))
	id360, id361 := ids["m:360"], ids["m:361"]
	if err := env.st.SetProgress(id360, 50, 100); err != nil {
		t.Fatal(err)
	}
	engEnqueue(t, env.st, "movie:360", "progress", "clear", 0, 100, id360)
	engEnqueue(t, env.st, "movie:361", "rating", "set", 8, 110, id361)
	env.fake.setPlayback(trakt.PlaybackEntry{
		ID: 99, Type: "movie", Progress: 50, PausedAt: time.Unix(1_700_010_000, 0), MovieTMDB: 360,
	})
	env.fake.mu.Lock()
	env.fake.deletePlaybackErr = &trakt.APIError{Status: 404, Body: "not found"}
	env.fake.mu.Unlock()

	sum, err := env.run(DefaultSettings())
	if err != nil {
		t.Fatalf("RunOnce: %v", err)
	}
	if sum.Pushed != 2 {
		t.Fatalf("Pushed = %d, want 2", sum.Pushed)
	}
	if got := env.fake.deletedPlaybacks(); len(got) != 1 || got[0] != 99 {
		t.Fatalf("DeletePlayback calls = %v, want [99]", got)
	}
	ratings := env.fake.setRatingCalls()
	wantRatings := []trakt.RatingUpdate{{MovieTMDB: 361, Rating: 8}}
	if len(ratings) != 1 || !reflect.DeepEqual(ratings[0], wantRatings) {
		t.Fatalf("SetRatings calls = %+v, want [%+v]", ratings, wantRatings)
	}
	if out := engOutbox(t, env.st); len(out) != 0 {
		t.Fatalf("outbox = %+v, want empty", out)
	}
	if w := engWatch(t, env.st, id360); w.Position != 0 {
		t.Fatalf("local progress = %+v, want cleared", w)
	}
	it360 := env.syncItem("movie:360")
	if it360 == nil || it360.BaseProgress != 0 || it360.RemoteProgress != 0 || it360.TraktID != 0 {
		t.Fatalf("progress sync item = %+v, want cleared", it360)
	}
	it361 := env.syncItem("movie:361")
	if it361 == nil || it361.BaseRating != 8 || it361.RemoteRating != 8 {
		t.Fatalf("rating sync item = %+v, want 8/8", it361)
	}
	if v, _ := env.st.SyncMeta(metaLastError); v != "" {
		t.Fatalf("last_error = %q, want empty", v)
	}
}

func TestEngineProgressFailureDoesNotBlockRatings(t *testing.T) {
	env := newEngineEnv(t)
	ids := env.addItems(movieItem("m:370", 370), movieItem("m:371", 371))
	id370, id371 := ids["m:370"], ids["m:371"]
	if err := env.st.SetProgress(id370, 30, 100); err != nil {
		t.Fatal(err)
	}
	engEnqueue(t, env.st, "movie:370", "progress", "set", 30, 100, id370)
	engEnqueue(t, env.st, "movie:371", "rating", "set", 9, 110, id371)
	env.fake.mu.Lock()
	env.fake.scrobbleErr = &trakt.APIError{Status: 500, Body: "boom"}
	env.fake.mu.Unlock()

	sum, err := env.run(DefaultSettings())
	if err == nil || !strings.Contains(err.Error(), "500") {
		t.Fatalf("RunOnce error = %v, want 500", err)
	}
	if got := env.fake.scrobbles(); len(got) != 1 || got[0].media.MovieTMDB != 370 {
		t.Fatalf("scrobbles = %+v, want one for movie 370", got)
	}
	ratings := env.fake.setRatingCalls()
	wantRatings := []trakt.RatingUpdate{{MovieTMDB: 371, Rating: 9}}
	if len(ratings) != 1 || !reflect.DeepEqual(ratings[0], wantRatings) {
		t.Fatalf("SetRatings calls = %+v, want [%+v] (progress failure must not block ratings)", ratings, wantRatings)
	}
	out := engOutbox(t, env.st)
	if len(out) != 1 || out[0].Entity != "movie:370" || out[0].Field != "progress" {
		t.Fatalf("outbox = %+v, want only failed progress entry", out)
	}
	it370 := env.syncItem("movie:370")
	if it370 == nil || it370.BaseProgress != 0 {
		t.Fatalf("failed progress baseline advanced: %+v", it370)
	}
	it371 := env.syncItem("movie:371")
	if it371 == nil || it371.BaseRating != 9 || it371.RemoteRating != 9 {
		t.Fatalf("rating sync item = %+v, want 9/9", it371)
	}
	if sum.Pushed != 1 {
		t.Fatalf("Pushed = %d, want 1 (rating only)", sum.Pushed)
	}
	if v, _ := env.st.SyncMeta("backoff_failures"); v != "1" {
		t.Fatalf("backoff_failures = %q, want 1", v)
	}
}

func TestEngineRemoteProgressDoesNotMarkWatched(t *testing.T) {
	env := newEngineEnv(t)
	ids := env.addItems(movieItem("m:380", 380))
	id := ids["m:380"]
	if err := env.st.SetProgress(id, 10, 100); err != nil {
		t.Fatal(err)
	}
	env.fake.setPlayback(trakt.PlaybackEntry{
		ID: 72, Type: "movie", Progress: 96, PausedAt: time.Unix(1_700_021_000, 0), MovieTMDB: 380,
	})

	sum, err := env.run(DefaultSettings())
	if err != nil {
		t.Fatalf("RunOnce: %v", err)
	}
	if sum.Pushed != 0 || sum.Applied != 1 {
		t.Fatalf("summary = %+v, want Pushed=0 Applied=1", sum)
	}
	w := engWatch(t, env.st, id)
	if w.Watched {
		t.Fatalf("remote 96%% progress marked local watched: %+v", w)
	}
	if w.Position != 96 || w.Duration != 100 {
		t.Fatalf("local progress = %+v, want 96/100", w)
	}
	if out := engOutbox(t, env.st); len(out) != 0 {
		t.Fatalf("outbox = %+v, want empty", out)
	}
	it := env.syncItem("movie:380")
	if it == nil || it.BaseProgress != 96 || it.RemoteProgress != 96 {
		t.Fatalf("sync item = %+v, want progress 96/96", it)
	}
}

func TestEngineOutboxKeepsNewerEditDuringPush(t *testing.T) {
	env := newEngineEnv(t)
	ids := env.addItems(movieItem("m:390", 390))
	id := ids["m:390"]
	engEnqueue(t, env.st, "movie:390", "watched", "set", 1, 100, id)
	env.fake.setOnAddHistory(func() {
		engEnqueue(t, env.st, "movie:390", "watched", "set", 1, 200, id)
	})

	if _, err := env.run(DefaultSettings()); err != nil {
		t.Fatalf("first RunOnce: %v", err)
	}
	out := engOutbox(t, env.st)
	if len(out) != 1 || out[0].ChangedAt != 200 || out[0].Op != "set" || out[0].Value != 1 {
		t.Fatalf("outbox = %+v, want newer local edit at 200", out)
	}
	it := env.syncItem("movie:390")
	if it == nil || it.BaseWatched || it.RemoteWatched {
		t.Fatalf("sync item = %+v, want baseline not advanced to old value", it)
	}
	if got := env.fake.addHistories(); len(got) != 1 {
		t.Fatalf("AddHistory calls = %d, want 1", len(got))
	}

	env.fake.setOnAddHistory(nil)
	sum, err := env.run(DefaultSettings())
	if err != nil {
		t.Fatalf("second RunOnce: %v", err)
	}
	if sum.Pushed != 1 {
		t.Fatalf("second Pushed = %d, want 1", sum.Pushed)
	}
	if out := engOutbox(t, env.st); len(out) != 0 {
		t.Fatalf("outbox after second run = %+v, want empty", out)
	}
	it = env.syncItem("movie:390")
	if it == nil || !it.BaseWatched || !it.RemoteWatched {
		t.Fatalf("sync item after second run = %+v, want watched", it)
	}
	if got := env.fake.addHistories(); len(got) != 2 {
		t.Fatalf("AddHistory calls after second run = %d, want 2", len(got))
	}
}

func TestEngineMultiplePendingConflictFields(t *testing.T) {
	env := newEngineEnv(t)
	ids := env.addItems(movieItem("m:391", 391))
	id := ids["m:391"]
	if err := env.st.SetProgress(id, 20, 100); err != nil {
		t.Fatal(err)
	}
	if err := env.st.SetUserRating(id, 8); err != nil {
		t.Fatal(err)
	}
	engEnqueue(t, env.st, "movie:391", "progress", "set", 20, 100, id)
	engEnqueue(t, env.st, "movie:391", "rating", "set", 8, 110, id)
	env.fake.setPlayback(trakt.PlaybackEntry{
		ID: 73, Type: "movie", Progress: 40, PausedAt: time.Unix(1_700_022_000, 0), MovieTMDB: 391,
	})
	env.fake.setRatings(trakt.RatingItem{
		Type: "movie", MovieTMDB: 391, Rating: 9, RatedAt: time.Unix(1_700_022_100, 0),
	})
	s := DefaultSettings()
	s.Progress = ProgressAsk
	s.Rating = RatingAsk

	sum, err := env.run(s)
	if err != nil {
		t.Fatalf("RunOnce: %v", err)
	}
	if sum.Conflicts != 2 || sum.Pushed != 0 || sum.Applied != 0 {
		t.Fatalf("summary = %+v, want Conflicts=2 Pushed=0 Applied=0", sum)
	}
	out := engOutbox(t, env.st)
	if len(out) != 2 {
		t.Fatalf("outbox = %+v, want both pending fields preserved", out)
	}
	pending, err := env.st.PendingConflicts()
	if err != nil || len(pending) != 2 {
		t.Fatalf("pending conflicts = %+v, %v; want 2", pending, err)
	}
	fields := map[string]int{}
	for _, p := range pending {
		fields[p.Field]++
	}
	if fields["progress"] != 1 || fields["rating"] != 1 {
		t.Fatalf("pending fields = %v, want progress+rating", fields)
	}
	if pos, dur, ok := env.st.Progress(id); !ok || pos != 20 || dur != 100 {
		t.Fatalf("local progress = %v/%v ok=%v, want unchanged 20/100", pos, dur, ok)
	}
	if got, err := env.st.UserRating(id); err != nil || got != 8 {
		t.Fatalf("local rating = %d, %v; want unchanged 8", got, err)
	}
	it := env.syncItem("movie:391")
	if it == nil || it.BaseProgress != 0 || it.BaseRating != 0 || it.RemoteProgress != 40 || it.RemoteRating != 9 {
		t.Fatalf("sync item = %+v, want old baseline + pulled remote", it)
	}
	if n := env.fake.writeCallCount(); n != 0 {
		t.Fatalf("remote write calls = %d, want 0", n)
	}
}

func TestEngineHistoryPaginationIgnoresMissingTotalPages(t *testing.T) {
	env := newEngineEnv(t)
	ids := env.addItems(movieItem("m:1000", 1000))
	id := ids["m:1000"]
	if err := env.st.SetItemWatched(id, true); err != nil {
		t.Fatal(err)
	}
	if err := env.st.UpsertSyncItem(scrape.SyncItem{
		Entity: "movie:1000", LocalItemID: id, Kind: "movie", TMDBID: 1000,
		BaseWatched: true, BaseWatchedAt: 1500,
		RemoteWatched: true, RemoteWatchedAt: 1500,
	}); err != nil {
		t.Fatal(err)
	}
	events := make([]trakt.HistoryEvent, 0, 101)
	for i := 0; i < 100; i++ {
		events = append(events, trakt.HistoryEvent{Type: "movie", MovieTMDB: int64(2001 + i), PlayedAt: time.Unix(1400, 0)})
	}
	events = append(events, trakt.HistoryEvent{Type: "movie", MovieTMDB: 1000, PlayedAt: time.Unix(1500, 0)})
	env.fake.setHistory(events...)
	env.fake.setHistoryReportTotalPages(1)

	sum, err := env.run(DefaultSettings())
	if err != nil {
		t.Fatalf("RunOnce: %v", err)
	}
	if sum.Pushed != 0 {
		t.Fatalf("Pushed = %d, want 0", sum.Pushed)
	}
	if got := env.fake.readSummary().historyPages; got != 2 {
		t.Fatalf("history page calls = %d, want 2", got)
	}
	if w := engWatch(t, env.st, id); !w.Watched {
		t.Fatalf("local watched cleared by premature pagination stop: %+v", w)
	}
	it := env.syncItem("movie:1000")
	if it == nil || !it.BaseWatched || !it.RemoteWatched || it.BaseWatchedAt != 1500 {
		t.Fatalf("sync item = %+v, want watched baseline preserved", it)
	}
	if out := engOutbox(t, env.st); len(out) != 0 {
		t.Fatalf("outbox = %+v, want empty", out)
	}
	if n := env.fake.writeCallCount(); n != 0 {
		t.Fatalf("remote write calls = %d, want 0", n)
	}
}

func TestEnginePaginationOverflowDoesNotDeleteLocal(t *testing.T) {
	env := newEngineEnv(t)
	ids := env.addItems(movieItem("m:1000", 1000))
	id := ids["m:1000"]
	if err := env.st.SetItemWatched(id, true); err != nil {
		t.Fatal(err)
	}
	original := scrape.SyncItem{
		Entity: "movie:1000", LocalItemID: id, Kind: "movie", TMDBID: 1000,
		BaseWatched: true, BaseWatchedAt: 1500,
		RemoteWatched: true, RemoteWatchedAt: 1500,
	}
	if err := env.st.UpsertSyncItem(original); err != nil {
		t.Fatal(err)
	}
	// Two full pages at the configured cap; the local watched item is absent
	// from the truncated snapshot, which must not be treated as a deletion.
	events := make([]trakt.HistoryEvent, 0, 2*syncPageLimit)
	for i := 0; i < 2*syncPageLimit; i++ {
		events = append(events, trakt.HistoryEvent{
			Type: "movie", MovieTMDB: int64(3001 + i), PlayedAt: time.Unix(1400, 0),
		})
	}
	env.fake.setHistory(events...)
	env.eng.maxPages = 2

	_, err := env.run(DefaultSettings())
	if err == nil || !strings.Contains(err.Error(), "history pagination exceeded") {
		t.Fatalf("RunOnce err = %v, want history pagination exceeded", err)
	}
	if w := engWatch(t, env.st, id); !w.Watched {
		t.Fatalf("local watched cleared by truncated history snapshot: %+v", w)
	}
	it := env.syncItem("movie:1000")
	if it == nil || !it.BaseWatched || !it.RemoteWatched || it.BaseWatchedAt != 1500 {
		t.Fatalf("sync item = %+v, want unchanged watched baseline", it)
	}
	if v, _ := env.st.SyncMeta("last_activities"); v != "" {
		t.Fatalf("last_activities advanced after failed round: %q", v)
	}
	if v, _ := env.st.SyncMeta("last_sync_at"); v != "" {
		t.Fatalf("last_sync_at advanced after failed round: %q", v)
	}
	if out := engOutbox(t, env.st); len(out) != 0 {
		t.Fatalf("outbox = %+v, want empty", out)
	}
}

func TestEnginePaginationCapsReturnErrors(t *testing.T) {
	env := newEngineEnv(t)
	ctx := context.Background()

	env.eng.maxPages = 1
	fullHistory := make([]trakt.HistoryEvent, syncPageLimit)
	for i := range fullHistory {
		fullHistory[i] = trakt.HistoryEvent{Type: "movie", MovieTMDB: int64(4001 + i)}
	}
	env.fake.setHistory(fullHistory...)
	if _, err := env.eng.fetchHistory(ctx); err == nil || !strings.Contains(err.Error(), "history pagination exceeded") {
		t.Fatalf("fetchHistory at cap = %v, want history pagination exceeded", err)
	}

	fullPlayback := make([]trakt.PlaybackEntry, syncPageLimit)
	for i := range fullPlayback {
		fullPlayback[i] = trakt.PlaybackEntry{ID: int64(5001 + i), MovieTMDB: int64(4101 + i), Progress: 10}
	}
	env.fake.setPlayback(fullPlayback...)
	if _, err := env.eng.fetchPlayback(ctx); err == nil || !strings.Contains(err.Error(), "playback pagination exceeded") {
		t.Fatalf("fetchPlayback at cap = %v, want playback pagination exceeded", err)
	}

	fullRatings := make([]trakt.RatingItem, syncPageLimit)
	for i := range fullRatings {
		fullRatings[i] = trakt.RatingItem{Type: "movie", MovieTMDB: int64(4201 + i), Rating: 8}
	}
	env.fake.setRatings(fullRatings...)
	if _, err := env.eng.fetchRatings(ctx); err == nil || !strings.Contains(err.Error(), "ratings pagination exceeded") {
		t.Fatalf("fetchRatings at cap = %v, want ratings pagination exceeded", err)
	}

	// A short final page inside the cap terminates normally.
	env.fake.setHistory(fullHistory[:syncPageLimit-1]...)
	if got, err := env.eng.fetchHistory(ctx); err != nil || len(got) != syncPageLimit-1 {
		t.Fatalf("short history page = %d events, err=%v; want %d nil", len(got), err, syncPageLimit-1)
	}
}

func TestEngineConflictsListsRecords(t *testing.T) {
	env := newEngineEnv(t)
	firstID, err := env.st.AddConflict(scrape.ConflictRecord{
		Entity: "movie:101", Field: "progress",
		LocalValue: "5", RemoteValue: "10", LocalAt: 100, RemoteAt: 200,
		Resolution: "pending", CreatedAt: 300,
	})
	if err != nil {
		t.Fatal(err)
	}
	secondID, err := env.st.AddConflict(scrape.ConflictRecord{
		Entity: "episode:202:1:2", Field: "rating",
		LocalValue: "8", RemoteValue: "6", LocalAt: 50, RemoteAt: 60,
		Resolution: "auto:latest", ResolvedValue: "8", CreatedAt: 400, ResolvedAt: 400,
	})
	if err != nil {
		t.Fatal(err)
	}

	all, err := env.eng.Conflicts(10)
	if err != nil {
		t.Fatalf("Conflicts: %v", err)
	}
	if len(all) != 2 {
		t.Fatalf("Conflicts = %+v, want 2 records", all)
	}
	// Newest first (ListConflicts order).
	if all[0].ID != secondID || all[1].ID != firstID {
		t.Fatalf("conflict ids = %d, %d; want newest first %d, %d", all[0].ID, all[1].ID, secondID, firstID)
	}
	if all[1].Entity != "movie:101" || all[1].Field != "progress" ||
		all[1].LocalValue != "5" || all[1].RemoteValue != "10" ||
		all[1].LocalAt != 100 || all[1].RemoteAt != 200 ||
		all[1].Resolution != "pending" || all[1].CreatedAt != 300 {
		t.Fatalf("pending conflict = %+v", all[1])
	}
	if all[0].Resolution != "auto:latest" || all[0].ResolvedValue != "8" || all[0].ResolvedAt != 400 {
		t.Fatalf("resolved conflict = %+v", all[0])
	}

	limited, err := env.eng.Conflicts(1)
	if err != nil || len(limited) != 1 || limited[0].ID != secondID {
		t.Fatalf("limited conflicts = %+v, %v", limited, err)
	}
	if _, err := (*Engine)(nil).Conflicts(10); err == nil {
		t.Fatal("nil engine Conflicts should fail")
	}
}

func TestEngineRunOnceWaitQueuesBehindInFlight(t *testing.T) {
	env := newEngineEnv(t)
	entered := make(chan struct{})
	gate := make(chan struct{})
	env.fake.mu.Lock()
	env.fake.enteredLastActs = entered
	env.fake.blockLastActs = gate
	env.fake.mu.Unlock()

	type runResult struct {
		sum Summary
		err error
	}
	first := make(chan runResult, 1)
	go func() {
		sum, err := env.run(DefaultSettings())
		first <- runResult{sum, err}
	}()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("first run did not reach LastActivities")
	}

	second := make(chan runResult, 1)
	go func() {
		sum, err := env.eng.RunOnceWait(context.Background(), DefaultSettings())
		second <- runResult{sum, err}
	}()
	select {
	case res := <-second:
		t.Fatalf("RunOnceWait returned before the in-flight round finished: %+v, %v", res.sum, res.err)
	case <-time.After(100 * time.Millisecond):
	}

	close(gate)
	select {
	case res := <-first:
		if res.err != nil {
			t.Fatalf("first run: %v", res.err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("first run did not finish")
	}
	select {
	case res := <-second:
		if res.err != nil {
			t.Fatalf("queued RunOnceWait: %v", res.err)
		}
		if res.sum.Skipped != 0 {
			t.Fatalf("queued RunOnceWait summary = %+v, want a real round (Skipped=0)", res.sum)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("queued RunOnceWait did not run after the in-flight round")
	}
	summary := env.fake.readSummary()
	if summary.accountCalls != 2 {
		t.Fatalf("remote sync rounds (AccountID calls) = %d, want 2 (in-flight + queued)", summary.accountCalls)
	}
	if summary.lastActivitiesCalls < 2 {
		t.Fatalf("remote LastActivities calls = %d, want at least 2", summary.lastActivitiesCalls)
	}
	if env.eng.Status().Syncing {
		t.Fatal("Status().Syncing = true after queued runs")
	}
}

func TestEngineRunOnceWaitHonorsContextWhileQueued(t *testing.T) {
	env := newEngineEnv(t)
	entered := make(chan struct{})
	gate := make(chan struct{})
	env.fake.mu.Lock()
	env.fake.enteredLastActs = entered
	env.fake.blockLastActs = gate
	env.fake.mu.Unlock()

	firstDone := make(chan error, 1)
	go func() {
		_, err := env.run(DefaultSettings())
		firstDone <- err
	}()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("first run did not reach LastActivities")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := env.eng.RunOnceWait(ctx, DefaultSettings()); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("RunOnceWait while queued = %v, want context.DeadlineExceeded", err)
	}
	close(gate)
	select {
	case err := <-firstDone:
		if err != nil {
			t.Fatalf("first run: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("first run did not finish")
	}
	if env.eng.Status().Syncing {
		t.Fatal("Status().Syncing = true after runs")
	}
}

type cancelAwareRemote struct {
	*fakeRemote
	entered chan struct{}
	once    sync.Once
}

func (r *cancelAwareRemote) LastActivities(ctx context.Context) (*trakt.LastActivities, error) {
	r.once.Do(func() { close(r.entered) })
	<-ctx.Done()
	return nil, ctx.Err()
}

func TestEngineCanceledRoundDoesNotPersistErrorOrBackoff(t *testing.T) {
	env := newEngineEnv(t)
	entered := make(chan struct{})
	remote := &cancelAwareRemote{fakeRemote: env.fake, entered: entered}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	env.eng = New(Options{
		Store:        env.st,
		Remote:       remote,
		Now:          func() time.Time { return env.now },
		Log:          logger,
		ActiveEntity: func() string { return env.active },
	})

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := env.eng.RunOnce(ctx, DefaultSettings())
		done <- err
	}()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("run did not reach LastActivities")
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("cancelled run error = %v, want context.Canceled", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("cancelled run did not return")
	}
	status := env.eng.Status()
	if status.LastError != "" || status.NextRetryAt != 0 || status.Syncing {
		t.Fatalf("status after cancelled run = %+v, want no error/backoff", status)
	}
	for _, key := range []string{"last_error", "next_retry_at", "backoff_failures"} {
		if v, err := env.st.SyncMeta(key); err != nil || v != "" {
			t.Fatalf("sync meta %q = %q, %v; want empty", key, v, err)
		}
	}
	// The next run is not blocked by a backoff window.
	env.rebuildEngine()
	if _, err := env.run(DefaultSettings()); err != nil {
		t.Fatalf("follow-up run after cancelled round: %v", err)
	}
}

func TestDiffActivitiesUsesPlaybackStamp(t *testing.T) {
	base := time.Date(2026, 12, 19, 0, 0, 0, 0, time.UTC)
	stamps := trakt.ActivityStamps{WatchedAt: base, PlaybackAt: base, RatedAt: base}
	prev := &trakt.LastActivities{All: base, Movies: stamps, Episodes: stamps, Shows: stamps}
	cur := *prev
	cur.Movies.PlaybackAt = base.Add(time.Minute)

	h, p, r := diffActivities(prev, &cur)
	if h || !p || r {
		t.Fatalf("diffActivities playback change = (%v, %v, %v), want (false, true, false)", h, p, r)
	}
	cur = *prev
	cur.Movies.PlaybackAt = base
	if h, p, r := diffActivities(prev, &cur); h || p || r {
		t.Fatalf("diffActivities unchanged = (%v, %v, %v), want all false", h, p, r)
	}
}
