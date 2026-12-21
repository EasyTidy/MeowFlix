package daemon

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/EasyTidy/MeowFlix/internal/ui"
	"github.com/EasyTidy/MeowFlix/pkg/scrape"
)

func privateQueueStore(t *testing.T) (*scrape.Store, map[string]int64) {
	t.Helper()
	st, err := scrape.Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	lib, err := st.AddLibrary("/media", "auto")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.ReplaceItems(lib.ID, []*scrape.Item{
		{Key: "m:1", Kind: scrape.KindMovie, Title: "Movie 1", Paths: []string{"/m1.mkv"}},
		{Key: "m:2", Kind: scrape.KindMovie, Title: "Movie 2", Paths: []string{"/m2.mkv"}},
		{Key: "m:3", Kind: scrape.KindMovie, Title: "Movie 3", Paths: []string{"/m3.mkv"}},
		{Key: "s:show", Kind: scrape.KindSeries, Title: "Show", SeriesKey: "s:show", Paths: []string{"/show"}},
		{Key: "e:s:show:1:1", Kind: scrape.KindEpisode, Title: "E1", SeriesKey: "s:show", Season: 1, Episode: 1, Paths: []string{"/show/e1.mkv"}},
		{Key: "e:s:show:1:2", Kind: scrape.KindEpisode, Title: "E2", SeriesKey: "s:show", Season: 1, Episode: 2, Paths: []string{"/show/e2.mkv"}},
		{Key: "e:s:show:1:3", Kind: scrape.KindEpisode, Title: "E3", SeriesKey: "s:show", Season: 1, Episode: 3, Paths: []string{"/show/e3.mkv"}},
	}); err != nil {
		t.Fatal(err)
	}
	ids := map[string]int64{}
	for _, k := range []string{"m:1", "m:2", "m:3", "s:show", "e:s:show:1:1", "e:s:show:1:2", "e:s:show:1:3"} {
		kind := scrape.KindMovie
		if k[0] == 'e' {
			kind = scrape.KindEpisode
		} else if k[0] == 's' {
			kind = scrape.KindSeries
		}
		it, err := st.ItemByKey(kind, k)
		if err != nil || it == nil {
			t.Fatalf("item %s: %v %v", k, it, err)
		}
		ids[k] = it.ID
	}
	if err := st.SetPrivate([]int64{ids["m:2"], ids["e:s:show:1:2"]}, true); err != nil {
		t.Fatal(err)
	}
	return st, ids
}

func equalIDs(a, b []int64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestLocalPlayQueueExcludesPrivateWhenLocked(t *testing.T) {
	st, ids := privateQueueStore(t)
	p, err := st.CreatePlaylist("Mixed")
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"m:1", "m:2", "m:3"} {
		if _, err := st.AddToPlaylist(p.ID, ids[k]); err != nil {
			t.Fatal(err)
		}
	}
	d := &Daemon{}

	// Locked: new queues skip private entries and private episodes.
	got, start, err := d.localPlayQueue(st, ids["m:1"], ui.LocalPlayOptions{PlaylistID: p.ID})
	if err != nil || start != 0 || !equalIDs(got, []int64{ids["m:1"], ids["m:3"]}) {
		t.Fatalf("locked playlist queue = %v start=%d err=%v, want [m1 m3]", got, start, err)
	}
	got, start, err = d.localPlayQueue(st, ids["e:s:show:1:1"], ui.LocalPlayOptions{FromHere: true})
	if err != nil || start != 0 || !equalIDs(got, []int64{ids["e:s:show:1:1"], ids["e:s:show:1:3"]}) {
		t.Fatalf("locked from-here queue = %v start=%d err=%v, want [e1 e3]", got, start, err)
	}
	for _, id := range []int64{ids["m:2"], ids["e:s:show:1:2"]} {
		if _, _, err := d.localPlayQueue(st, id, ui.LocalPlayOptions{}); err == nil {
			t.Fatalf("locked queue started private item %d", id)
		}
	}

	// A resumed private episode is not selected as the series play target
	// while locked.
	if err := st.SetProgress(ids["e:s:show:1:2"], 10, 100); err != nil {
		t.Fatal(err)
	}
	target, _, err := resolveLocalPlayTarget(st, ids["s:show"], d.localVisibility())
	if err != nil || target.ID != ids["e:s:show:1:1"] {
		t.Fatalf("locked resolve target = %+v err=%v, want public e1", target, err)
	}

	// Unlocked: private movies and episodes join new queues again.
	installPrivateTestManager(t, d, true, "secret1")
	got, start, err = d.localPlayQueue(st, ids["m:1"], ui.LocalPlayOptions{PlaylistID: p.ID})
	if err != nil || start != 0 || !equalIDs(got, []int64{ids["m:1"], ids["m:2"], ids["m:3"]}) {
		t.Fatalf("unlocked playlist queue = %v start=%d err=%v, want [m1 m2 m3]", got, start, err)
	}
	got, start, err = d.localPlayQueue(st, ids["e:s:show:1:1"], ui.LocalPlayOptions{FromHere: true})
	if err != nil || start != 0 || !equalIDs(got, []int64{ids["e:s:show:1:1"], ids["e:s:show:1:2"], ids["e:s:show:1:3"]}) {
		t.Fatalf("unlocked from-here queue = %v start=%d err=%v, want [e1 e2 e3]", got, start, err)
	}
	got, start, err = d.localPlayQueue(st, ids["e:s:show:1:2"], ui.LocalPlayOptions{FromHere: true})
	if err != nil || start != 0 || !equalIDs(got, []int64{ids["e:s:show:1:2"], ids["e:s:show:1:3"]}) {
		t.Fatalf("unlocked private from-here queue = %v start=%d err=%v, want [e2 e3]", got, start, err)
	}
	target, _, err = resolveLocalPlayTarget(st, ids["s:show"], d.localVisibility())
	if err != nil || target.ID != ids["e:s:show:1:2"] {
		t.Fatalf("unlocked resolve target = %+v err=%v, want resumed private e2", target, err)
	}
}

func TestStatusAndScrapeCountsFollowVisibility(t *testing.T) {
	st, err := scrape.Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	lib, err := st.AddLibrary("/media", "movies")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.ReplaceItems(lib.ID, []*scrape.Item{
		{Key: "m:pub", Kind: scrape.KindMovie, Title: "Pub", Genres: []string{"Drama"}},
		{Key: "m:priv", Kind: scrape.KindMovie, Title: "Priv", Private: true, Genres: []string{"Secret"}},
		{Key: "m:adult", Kind: scrape.KindMovie, Title: "Adult", Adult: true, Genres: []string{"Late"}},
	}); err != nil {
		t.Fatal(err)
	}
	d := New(Options{ConfigPath: filepath.Join(t.TempDir(), "meowflix.yaml")})
	d.local.Store(st)
	installPrivateTestManager(t, d, false, "secret1")

	check := func(want int) {
		t.Helper()
		if got := d.Status("en").LocalItems; got != want {
			t.Fatalf("Status.LocalItems = %d, want %d", got, want)
		}
		if got := d.ScrapeStatus().Counts["movie"]; got != want {
			t.Fatalf("ScrapeStatus.Counts[movie] = %d, want %d", got, want)
		}
	}
	// Locked: public + adult count; private is hidden.
	check(2)
	if err := d.PrivateUnlock("password", "secret1"); err != nil {
		t.Fatal(err)
	}
	// Unlocked: private joins the counts too.
	check(3)
}

func TestTraktSkipsPrivateItems(t *testing.T) {
	d, st := newSyncTestDaemon(t)
	byKey := seedSyncTestItems(t, st)
	movieID := byKey["m:movie"].ID
	epID := byKey["e:s:show:1:1"].ID
	if err := st.SetPrivate([]int64{movieID, epID}, true); err != nil {
		t.Fatal(err)
	}
	movie, err := st.GetItem(movieID)
	if err != nil || !movie.Private {
		t.Fatalf("private movie = %+v %v", movie, err)
	}
	ep, err := st.GetItem(epID)
	if err != nil || !ep.Private {
		t.Fatalf("private episode = %+v %v", ep, err)
	}

	if _, ok := traktEntityFor(st, movie); ok {
		t.Fatal("traktEntityFor mapped a private movie")
	}
	if _, ok := traktEntityFor(st, ep); ok {
		t.Fatal("traktEntityFor mapped a private episode")
	}
	if _, ok := d.traktMediaFor(st, movie); ok {
		t.Fatal("traktMediaFor mapped a private movie")
	}
	if _, ok := d.traktMediaFor(st, ep); ok {
		t.Fatal("traktMediaFor mapped a private episode")
	}
	if _, ok := d.traktHistoryFor(st, movie); ok {
		t.Fatal("traktHistoryFor mapped a private movie")
	}

	// Watched/unwatched still updates locally but writes no outbox row.
	if err := d.LocalWatched(movieID, true); err != nil {
		t.Fatal(err)
	}
	if out := syncOutbox(t, st); len(out) != 0 {
		t.Fatalf("private LocalWatched enqueued: %+v", out)
	}
	info, err := st.ProgressBatch([]int64{movieID})
	if err != nil || !info[movieID].Watched {
		t.Fatalf("private LocalWatched local state = %+v %v, want watched", info, err)
	}
	if err := d.LocalWatched(movieID, false); err != nil {
		t.Fatal(err)
	}
	if err := d.LocalWatched(epID, true); err != nil {
		t.Fatal(err)
	}
	if out := syncOutbox(t, st); len(out) != 0 {
		t.Fatalf("private episode LocalWatched enqueued: %+v", out)
	}

	// Clearing progress is local-only too.
	if err := st.SetProgress(movieID, 30, 100); err != nil {
		t.Fatal(err)
	}
	if err := d.LocalClearProgress(movieID); err != nil {
		t.Fatal(err)
	}
	if out := syncOutbox(t, st); len(out) != 0 {
		t.Fatalf("private LocalClearProgress enqueued: %+v", out)
	}
	if pos, _, ok := st.Progress(movieID); ok && pos != 0 {
		t.Fatalf("private progress after clear = %v, want cleared", pos)
	}

	// Progress saves stay local.
	state := &progressSyncState{}
	if !d.saveLocalProgress(st, movie, 40, 100, state, true, time.Unix(1_700_000_000, 0)) {
		t.Fatal("saveLocalProgress failed")
	}
	if out := syncOutbox(t, st); len(out) != 0 {
		t.Fatalf("private saveLocalProgress enqueued: %+v", out)
	}
	if pos, _, ok := st.Progress(movieID); !ok || pos != 40 {
		t.Fatalf("private local progress = %v ok=%v, want 40", pos, ok)
	}

	// Legacy (sync-disabled) scrobbles and watched pushes skip private items.
	paths := make(chan string, 16)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case paths <- r.URL.Path:
		default:
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	d.traktAPIBase = srv.URL
	mustSaveSyncSettings(t, d, disabledSyncSettings())
	if err := st.SetSettings(map[string]string{
		keyTraktClientID: "cid",
		keyTraktAccess:   "at",
		keyTraktExpires:  strconv.FormatInt(time.Now().Add(time.Hour).Unix(), 10),
	}); err != nil {
		t.Fatal(err)
	}
	if scr := d.startTraktScrobble(st, movie, 0); scr != nil {
		scr.finish()
		t.Fatal("startTraktScrobble started for a private movie")
	}
	d.traktPushWatched(st, movie, true)
	select {
	case p := <-paths:
		t.Fatalf("private item reached Trakt: %s", p)
	case <-time.After(150 * time.Millisecond):
	}

	// Sanity check: once unmarked, the legacy scrobble does reach the server.
	if err := st.SetPrivate([]int64{movieID}, false); err != nil {
		t.Fatal(err)
	}
	public, err := st.GetItem(movieID)
	if err != nil || public.Private {
		t.Fatalf("unmarked movie = %+v %v", public, err)
	}
	scr := d.startTraktScrobble(st, public, 0)
	if scr == nil {
		t.Fatal("unmarked movie did not start a legacy scrobble")
	}
	scr.progress(10, 100)
	waitSyncPath(t, paths, "/scrobble/start")
	scr.finish()
	waitSyncPath(t, paths, "/scrobble/stop")
}

func TestTraktPresenceSkipsPrivateItem(t *testing.T) {
	d, st, byKey, ps := newPresenceTestDaemon(t)
	movie := byKey["m:movie"]
	if err := st.SetPrivate([]int64{movie.ID}, true); err != nil {
		t.Fatal(err)
	}
	private, err := st.GetItem(movie.ID)
	if err != nil || !private.Private {
		t.Fatalf("private movie = %+v %v", private, err)
	}
	if p := d.startTraktPresence(st, private); p != nil {
		p.finish()
		t.Fatal("presence started for a private movie")
	}
	time.Sleep(100 * time.Millisecond)
	if got := ps.count(); got != 0 {
		t.Fatalf("private presence made %d Trakt requests", got)
	}
}

func TestStartedPlaybackQueueContinuesPrivateAfterLock(t *testing.T) {
	d, st, ids := newBuiltinTestDaemon(t)
	if err := st.SetPrivate([]int64{ids["m:2"]}, true); err != nil {
		t.Fatal(err)
	}
	p, err := st.CreatePlaylist("Mixed")
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"m:1", "m:2", "e1"} {
		if _, err := st.AddToPlaylist(p.ID, ids[k]); err != nil {
			t.Fatal(err)
		}
	}
	// Queue started while unlocked includes the private movie.
	installPrivateTestManager(t, d, true, "secret1")
	sess, err := d.CreatePlaybackSession(ui.PlaybackSessionRequest{ItemID: ids["m:1"], PlaylistID: p.ID})
	if err != nil {
		t.Fatal(err)
	}
	if sess.QueueLen != 3 {
		t.Fatalf("queue len = %d, want 3", sess.QueueLen)
	}
	// Auto-lock mid-playback must not drop the already queued private movie.
	if err := d.PrivateLock(); err != nil {
		t.Fatal(err)
	}
	next, err := d.AdvancePlaybackSession(sess.ID, 1, 90, 100)
	if err != nil {
		t.Fatalf("advance to private item: %v", err)
	}
	if next == nil || next.ItemID != ids["m:2"] || next.Title != "Movie 2" {
		t.Fatalf("advance after lock = %+v, want private movie 2", next)
	}
	next, err = d.AdvancePlaybackSession(sess.ID, 1, 90, 100)
	if err != nil {
		t.Fatalf("advance past private item: %v", err)
	}
	if next == nil || next.ItemID != ids["e1"] || next.Title != "S1E1" {
		t.Fatalf("next after private item = %+v, want episode e1", next)
	}
}
