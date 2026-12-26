package daemon

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/EasyTidy/MeowFlix/internal/trakt"
	"github.com/EasyTidy/MeowFlix/pkg/mediaserver"
	"github.com/EasyTidy/MeowFlix/pkg/playback"
	"github.com/EasyTidy/MeowFlix/pkg/scrape"
)

type fakeEmbyWatchTrakt struct {
	mu        sync.Mutex
	histories []trakt.History
	scrobbles []fakeScrobble
	err       error
}

type fakeScrobble struct {
	media    trakt.Media
	action   string
	progress float64
}

func (f *fakeEmbyWatchTrakt) AddHistory(_ context.Context, h trakt.History) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return f.err
	}
	f.histories = append(f.histories, h)
	return nil
}

func (f *fakeEmbyWatchTrakt) Scrobble(_ context.Context, m trakt.Media, action string, progress float64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return f.err
	}
	f.scrobbles = append(f.scrobbles, fakeScrobble{media: m, action: action, progress: progress})
	return nil
}

func (f *fakeEmbyWatchTrakt) calls() ([]trakt.History, []fakeScrobble) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]trakt.History(nil), f.histories...), append([]fakeScrobble(nil), f.scrobbles...)
}

func newEmbyWatchTestDaemon(t *testing.T) (*Daemon, *scrape.Store) {
	t.Helper()
	d, st := newSyncTestDaemon(t)
	if err := st.SetSettings(map[string]string{
		keyTraktClientID: "cid",
		keyTraktAccess:   "at",
		keyTraktExpires:  "9999999999",
	}); err != nil {
		t.Fatal(err)
	}
	return d, st
}

func setEmbyWatchSync(t *testing.T, st *scrape.Store, on bool) {
	t.Helper()
	v := "false"
	if on {
		v = "true"
	}
	if err := st.SetSettings(map[string]string{"trakt.sync.emby_watch_sync": v}); err != nil {
		t.Fatal(err)
	}
}

func watchMovieItem(id string, tmdb int64) *mediaserver.MediaItem {
	prov := map[string]string{}
	if tmdb > 0 {
		prov["tmdb"] = itoa(tmdb)
		prov["imdb"] = "tt1375666"
	}
	return &mediaserver.MediaItem{ID: id, Name: "Movie", Type: "Movie", ProviderIDs: prov}
}

func watchEpisodeItem(id string, seriesTMDB int64) *mediaserver.MediaItem {
	return &mediaserver.MediaItem{
		ID: id, Name: "Pilot", SeriesName: "Show", Type: "Episode",
		SeriesID: "ser1", SeasonNumber: 1, EpisodeNumber: 2,
		ProviderIDs:       map[string]string{"tmdb": "999"},
		SeriesProviderIDs: map[string]string{"tmdb": itoa(seriesTMDB), "imdb": "tt0944947"},
	}
}

func itoa(v int64) string {
	if v == 0 {
		return ""
	}
	digits := []byte{}
	for v > 0 {
		digits = append([]byte{byte('0' + v%10)}, digits...)
		v /= 10
	}
	return string(digits)
}

func dueAfter(st *scrape.Store, d time.Duration) []scrape.EmbyWatchPush {
	rows, err := st.DueEmbyWatchPushes(time.Now().Add(d).Unix(), 20)
	if err != nil {
		panic(err)
	}
	return rows
}

func TestEmbyWatchRecorderMovieAndEpisode(t *testing.T) {
	d, st := newEmbyWatchTestDaemon(t)
	obs := d.newEmbyWatchObserver("HTTP://Emby:8096/")
	movie := watchMovieItem("m1", 27205)
	d.handleEmbyWatchEvent(obs.(*embyWatchObserver), playback.PlaybackEvent{Phase: playback.PlaybackStart, Item: movie, Position: 100, Duration: 1000})
	rec, err := st.GetEmbyWatch("http://emby:8096", "m1")
	if err != nil || rec == nil || rec.Position != 100 || rec.Duration != 1000 || rec.TMDBID != 27205 || rec.IMDbID != "tt1375666" {
		t.Fatalf("movie history = %+v %v", rec, err)
	}
	d.handleEmbyWatchEvent(obs.(*embyWatchObserver), playback.PlaybackEvent{Phase: playback.PlaybackProgress, Item: movie, Position: 500, Duration: 1000})
	rows := dueAfter(st, 31*time.Second)
	if len(rows) != 1 || rows[0].EntityKey != "movie:27205" || rows[0].Field != "progress" || rows[0].Value != 50 {
		t.Fatalf("movie progress queue = %+v", rows)
	}

	ep := watchEpisodeItem("e1", 1399)
	d.handleEmbyWatchEvent(obs.(*embyWatchObserver), playback.PlaybackEvent{Phase: playback.PlaybackStart, Item: ep, Position: 0, Duration: 1000})
	d.handleEmbyWatchEvent(obs.(*embyWatchObserver), playback.PlaybackEvent{Phase: playback.PlaybackProgress, Item: ep, Position: 200, Duration: 1000})
	rec, _ = st.GetEmbyWatch("http://emby:8096", "e1")
	if rec == nil || rec.TMDBID != 1399 || rec.Season != 1 || rec.Episode != 2 || rec.IMDbID != "tt0944947" {
		t.Fatalf("episode history = %+v", rec)
	}
	rows = dueAfter(st, 31*time.Second)
	found := false
	for _, r := range rows {
		if r.EntityKey == "episode:1399:1:2" && r.Field == "progress" && r.Value == 20 {
			found = true
		}
	}
	if !found {
		t.Fatalf("episode progress queue = %+v", rows)
	}
}

func TestEmbyWatchEpisodeRequiresSeriesTMDB(t *testing.T) {
	d, st := newEmbyWatchTestDaemon(t)
	obs := d.newEmbyWatchObserver("http://emby").(*embyWatchObserver)
	ep := &mediaserver.MediaItem{
		ID: "e1", Name: "Pilot", Type: "Episode", SeasonNumber: 1, EpisodeNumber: 2,
		ProviderIDs: map[string]string{"tmdb": "999"},
	}
	d.handleEmbyWatchEvent(obs, playback.PlaybackEvent{Phase: playback.PlaybackStart, Item: ep, Position: 0, Duration: 1000})
	d.handleEmbyWatchEvent(obs, playback.PlaybackEvent{Phase: playback.PlaybackProgress, Item: ep, Position: 500, Duration: 1000})
	rec, _ := st.GetEmbyWatch("http://emby", "e1")
	if rec == nil || rec.TMDBID != 0 {
		t.Fatalf("record = %+v", rec)
	}
	if rows := dueAfter(st, time.Hour); len(rows) != 0 {
		t.Fatalf("episode with only its own TMDB must not queue: %+v", rows)
	}
}

func TestEmbyWatchSessionDedupeAndRewatch(t *testing.T) {
	d, st := newEmbyWatchTestDaemon(t)
	obs := d.newEmbyWatchObserver("http://emby").(*embyWatchObserver)
	movie := watchMovieItem("m1", 10)
	ev := func(phase playback.PlaybackPhase, pos float64) {
		d.handleEmbyWatchEvent(obs, playback.PlaybackEvent{Phase: phase, Item: movie, Position: pos, Duration: 1000})
	}
	ev(playback.PlaybackStart, 0)
	ev(playback.PlaybackProgress, 960)
	rows, _ := st.DueEmbyWatchPushes(time.Now().Unix()+5, 10)
	if len(rows) != 1 || rows[0].Field != "watched" {
		t.Fatalf("watched queue = %+v", rows)
	}
	if err := st.ClearEmbyWatchPushes(); err != nil { // simulate delivered
		t.Fatal(err)
	}
	ev(playback.PlaybackProgress, 970)
	if rows, _ := st.DueEmbyWatchPushes(time.Now().Unix()+5, 10); len(rows) != 0 {
		t.Fatalf("same session re-enqueued watched: %+v", rows)
	}
	ev(playback.PlaybackStopped, 980)
	if rows, _ := st.DueEmbyWatchPushes(time.Now().Unix()+5, 10); len(rows) != 0 {
		t.Fatalf("stop after threshold re-enqueued watched: %+v", rows)
	}
	ev(playback.PlaybackStart, 0)
	ev(playback.PlaybackProgress, 960)
	rows, _ = st.DueEmbyWatchPushes(time.Now().Unix()+5, 10)
	if len(rows) != 1 || rows[0].Field != "watched" {
		t.Fatalf("rewatch queue = %+v", rows)
	}
	rec, _ := st.GetEmbyWatch("http://emby", "m1")
	if rec == nil || !rec.Watched || rec.Position != 0 {
		t.Fatalf("watched record = %+v", rec)
	}
}

func TestEmbyWatchStoppedBelowOnePercentClearsProgress(t *testing.T) {
	d, st := newEmbyWatchTestDaemon(t)
	obs := d.newEmbyWatchObserver("http://emby").(*embyWatchObserver)
	movie := watchMovieItem("m1", 10)
	ev := func(phase playback.PlaybackPhase, pos float64) {
		d.handleEmbyWatchEvent(obs, playback.PlaybackEvent{Phase: phase, Item: movie, Position: pos, Duration: 1000})
	}
	ev(playback.PlaybackStart, 0)
	ev(playback.PlaybackProgress, 500)
	if rows := dueAfter(st, 31*time.Second); len(rows) != 1 || rows[0].Field != "progress" {
		t.Fatalf("progress queue = %+v", rows)
	}
	ev(playback.PlaybackStopped, 5)
	if rows := dueAfter(st, time.Hour); len(rows) != 0 {
		t.Fatalf("stopped below 1%% left progress queued: %+v", rows)
	}

	// A normal stop makes the final progress due immediately.
	ev(playback.PlaybackStart, 0)
	ev(playback.PlaybackProgress, 500)
	ev(playback.PlaybackStopped, 500)
	rows := dueAfter(st, 0)
	if len(rows) != 1 || rows[0].Field != "progress" || rows[0].Value != 50 {
		t.Fatalf("final progress queue = %+v", rows)
	}
}

func TestEmbyWatchRecordsWhenSyncOff(t *testing.T) {
	d, st := newEmbyWatchTestDaemon(t)
	fake := &fakeEmbyWatchTrakt{}
	d.embyWatchClient = func(*scrape.Store) embyWatchTrakt { return fake }
	setEmbyWatchSync(t, st, false)
	obs := d.newEmbyWatchObserver("http://emby").(*embyWatchObserver)
	movie := watchMovieItem("m1", 10)
	d.handleEmbyWatchEvent(obs, playback.PlaybackEvent{Phase: playback.PlaybackStart, Item: movie, Position: 0, Duration: 1000})
	d.handleEmbyWatchEvent(obs, playback.PlaybackEvent{Phase: playback.PlaybackProgress, Item: movie, Position: 500, Duration: 1000})
	rec, _ := st.GetEmbyWatch("http://emby", "m1")
	if rec == nil || rec.Position != 500 {
		t.Fatalf("local record when sync off = %+v", rec)
	}
	if rows := dueAfter(st, 31*time.Second); len(rows) != 1 {
		t.Fatalf("queue when sync off = %+v", rows)
	}
	if err := d.drainEmbyWatchPushes(context.Background()); err != nil {
		t.Fatal(err)
	}
	if h, s := fake.calls(); len(h) != 0 || len(s) != 0 {
		t.Fatalf("worker called while disabled: %+v %+v", h, s)
	}
	setEmbyWatchSync(t, st, true)
	// Let the queued progress become due instead of waiting out its throttle.
	if rows := dueAfter(st, 31*time.Second); len(rows) == 1 {
		if err := st.RetryEmbyWatchPush(rows[0].ID, 0, time.Now().Unix()); err != nil {
			t.Fatal(err)
		}
	}
	if err := d.drainEmbyWatchPushes(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, s := fake.calls(); len(s) != 1 || s[0].progress != 50 {
		t.Fatalf("worker after enable = %+v", s)
	}
}

func TestEmbyWatchWorkerSendsProgressAndWatched(t *testing.T) {
	d, st := newEmbyWatchTestDaemon(t)
	setEmbyWatchSync(t, st, true)
	fake := &fakeEmbyWatchTrakt{}
	d.embyWatchClient = func(*scrape.Store) embyWatchTrakt { return fake }
	now := time.Now().Unix()
	if err := st.EnqueueEmbyWatchProgress(scrape.EmbyWatchPush{
		ServerKey: "s", ItemID: "m1", EntityKey: "movie:1", ItemType: "Movie", TMDBID: 1, Value: 42, ChangedAt: now,
	}, true); err != nil {
		t.Fatal(err)
	}
	if err := st.EnqueueEmbyWatchWatched(scrape.EmbyWatchPush{
		ServerKey: "s", ItemID: "e1", EntityKey: "episode:1399:1:2", ItemType: "Episode",
		TMDBID: 1399, Season: 1, Episode: 2, ChangedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	if err := d.drainEmbyWatchPushes(context.Background()); err != nil {
		t.Fatal(err)
	}
	histories, scrobbles := fake.calls()
	if len(scrobbles) != 1 || scrobbles[0].action != "pause" || scrobbles[0].progress != 42 || scrobbles[0].media.MovieTMDB != 1 {
		t.Fatalf("scrobbles = %+v", scrobbles)
	}
	wantHistory := trakt.History{Shows: []trakt.Show{{TMDB: 1399, Seasons: []trakt.Season{{Number: 1, Episodes: []int{2}}}}}}
	if len(histories) != 1 || !reflect.DeepEqual(histories[0], wantHistory) {
		t.Fatalf("histories = %+v, want %+v", histories, wantHistory)
	}
	if _, ok, _ := st.NextEmbyWatchPushAt(); ok {
		t.Fatal("queue not empty after successful sends")
	}
}

func TestEmbyWatchWorkerRetriesWithBackoff(t *testing.T) {
	d, st := newEmbyWatchTestDaemon(t)
	setEmbyWatchSync(t, st, true)
	fake := &fakeEmbyWatchTrakt{err: errors.New("boom")}
	d.embyWatchClient = func(*scrape.Store) embyWatchTrakt { return fake }
	if err := st.EnqueueEmbyWatchProgress(scrape.EmbyWatchPush{
		ServerKey: "s", ItemID: "m1", EntityKey: "movie:1", ItemType: "Movie", TMDBID: 1, Value: 10, ChangedAt: time.Now().Unix(),
	}, true); err != nil {
		t.Fatal(err)
	}
	if err := d.drainEmbyWatchPushes(context.Background()); err != nil {
		t.Fatal(err)
	}
	if rows := dueAfter(st, 0); len(rows) != 0 {
		t.Fatalf("failed push still due: %+v", rows)
	}
	next, ok, err := st.NextEmbyWatchPushAt()
	if err != nil || !ok || next < time.Now().Add(50*time.Second).Unix() {
		t.Fatalf("backoff next = %v ok=%v err=%v", next, ok, err)
	}
	// Simulate the retry time arriving and the API recovering.
	if err := st.RetryEmbyWatchPush(1, 1, time.Now().Unix()); err != nil {
		t.Fatal(err)
	}
	fake.mu.Lock()
	fake.err = nil
	fake.mu.Unlock()
	if err := d.drainEmbyWatchPushes(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, s := fake.calls(); len(s) != 1 || s[0].progress != 10 {
		t.Fatalf("retry scrobbles = %+v", s)
	}
}

func TestEmbyWatchWorkerSkipsWhenDisabledOrDisconnected(t *testing.T) {
	d, st := newEmbyWatchTestDaemon(t)
	fake := &fakeEmbyWatchTrakt{}
	d.embyWatchClient = func(*scrape.Store) embyWatchTrakt { return fake }
	now := time.Now().Unix()
	if err := st.EnqueueEmbyWatchProgress(scrape.EmbyWatchPush{
		ServerKey: "s", ItemID: "m1", EntityKey: "movie:1", ItemType: "Movie", TMDBID: 1, Value: 10, ChangedAt: now,
	}, true); err != nil {
		t.Fatal(err)
	}
	setEmbyWatchSync(t, st, false)
	if err := d.drainEmbyWatchPushes(context.Background()); err != nil {
		t.Fatal(err)
	}
	setEmbyWatchSync(t, st, true)
	if err := st.SetSettings(map[string]string{keyTraktAccess: ""}); err != nil {
		t.Fatal(err)
	}
	if err := d.drainEmbyWatchPushes(context.Background()); err != nil {
		t.Fatal(err)
	}
	if h, s := fake.calls(); len(h) != 0 || len(s) != 0 {
		t.Fatalf("worker called while disabled/disconnected: %+v %+v", h, s)
	}
	if rows := dueAfter(st, 0); len(rows) != 1 {
		t.Fatalf("queue should keep pending push: %+v", rows)
	}
}

func TestTraktDisconnectClearsEmbyWatchQueue(t *testing.T) {
	d, st := newEmbyWatchTestDaemon(t)
	if err := st.EnqueueEmbyWatchProgress(scrape.EmbyWatchPush{
		ServerKey: "s", ItemID: "m1", EntityKey: "movie:1", ItemType: "Movie", TMDBID: 1, Value: 10, ChangedAt: time.Now().Unix(),
	}, true); err != nil {
		t.Fatal(err)
	}
	if err := d.TraktDisconnect(); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := st.NextEmbyWatchPushAt(); ok {
		t.Fatal("disconnect did not clear emby watch push queue")
	}
}

func TestNormalizeEmbyServerKey(t *testing.T) {
	if got := normalizeEmbyServerKey(" HTTP://Emby.Local:8096/// "); got != "http://emby.local:8096" {
		t.Fatalf("server key = %q", got)
	}
	if !strings.HasPrefix(normalizeEmbyServerKey("http://x"), "http") {
		t.Fatal("bad key")
	}
}
