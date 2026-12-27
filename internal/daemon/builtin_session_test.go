package daemon

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"

	"github.com/EasyTidy/MeowFlix/internal/config"
	"github.com/EasyTidy/MeowFlix/internal/ffprobe"
	"github.com/EasyTidy/MeowFlix/internal/ui"
	"github.com/EasyTidy/MeowFlix/pkg/scrape"
)

func newBuiltinTestDaemon(t *testing.T) (*Daemon, *scrape.Store, map[string]int64) {
	t.Helper()
	st, ids := queueTestStore(t)
	cfg := config.Default()
	off := false
	cfg.Playback.Skip.ExternalLookup = &off
	d := &Daemon{
		log:    slog.New(slog.NewTextHandler(io.Discard, nil)),
		events: ui.NewEventHub(),
	}
	d.cfgAtomic.Store(cfg)
	d.local.Store(st)
	return d, st, ids
}

func TestBuiltinSessionCreateAndProgressSaves(t *testing.T) {
	d, st, ids := newBuiltinTestDaemon(t)
	sess, err := d.CreatePlaybackSession(ui.PlaybackSessionRequest{ItemID: ids["m:1"]})
	if err != nil {
		t.Fatal(err)
	}
	if sess.Player != "builtin" || sess.MediaURL != "/m1.mkv" || sess.Title != "Movie 1" || sess.QueueLen != 1 {
		t.Fatalf("session = %+v", sess)
	}
	res, err := d.ReportPlaybackProgress(sess.ID, ui.PlaybackProgressRequest{Position: 30, Duration: 100, State: "playing"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Skip != nil {
		t.Fatalf("unexpected skip: %+v", res.Skip)
	}
	pos, dur, ok := st.Progress(ids["m:1"])
	if !ok || pos != 30 || dur != 100 {
		t.Fatalf("saved progress = %v/%v ok=%v", pos, dur, ok)
	}
	np := d.builtinNowPlaying()
	if np == nil || np.Player != "builtin" || np.Position != 30 {
		t.Fatalf("now playing = %+v", np)
	}
	if _, err := d.PlaybackSession(sess.ID); err != nil {
		t.Fatalf("get session: %v", err)
	}
}

func TestBuiltinSessionStaleIDRejected(t *testing.T) {
	d, _, ids := newBuiltinTestDaemon(t)
	first, err := d.CreatePlaybackSession(ui.PlaybackSessionRequest{ItemID: ids["m:1"]})
	if err != nil {
		t.Fatal(err)
	}
	second, err := d.CreatePlaybackSession(ui.PlaybackSessionRequest{ItemID: ids["m:2"]})
	if err != nil {
		t.Fatal(err)
	}
	if second.ID == first.ID {
		t.Fatal("new session reused the old id")
	}
	_, err = d.ReportPlaybackProgress(first.ID, ui.PlaybackProgressRequest{Position: 5, Duration: 100})
	if !errors.Is(err, ui.ErrPlaybackSessionStale) {
		t.Fatalf("old session progress err = %v, want stale", err)
	}
	if _, err := d.ReportPlaybackProgress(second.ID, ui.PlaybackProgressRequest{Position: 5, Duration: 100}); err != nil {
		t.Fatalf("current session progress: %v", err)
	}
	if _, err := d.ReportPlaybackProgress("never-seen", ui.PlaybackProgressRequest{Position: 1}); !errors.Is(err, ui.ErrPlaybackSessionNotFound) {
		t.Fatalf("unknown id err = %v, want not found", err)
	}
	if err := d.StopPlaybackSession(second.ID, 0, 0); err != nil {
		t.Fatal(err)
	}
	// Stop is idempotent once the session has settled.
	if err := d.StopPlaybackSession(second.ID, 0, 0); err != nil {
		t.Fatalf("second stop: %v", err)
	}
}

func TestBuiltinSessionEndedFinalizesOnce(t *testing.T) {
	d, st, ids := newBuiltinTestDaemon(t)
	sess, err := d.CreatePlaybackSession(ui.PlaybackSessionRequest{ItemID: ids["m:1"]})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.ReportPlaybackProgress(sess.ID, ui.PlaybackProgressRequest{Position: 96, Duration: 100, State: "ended"}); err != nil {
		t.Fatal(err)
	}
	if np := d.builtinNowPlaying(); np != nil {
		t.Fatalf("now playing after end = %+v", np)
	}
	info, err := st.ProgressBatch([]int64{ids["m:1"]})
	if err != nil {
		t.Fatal(err)
	}
	if !info[ids["m:1"]].Watched {
		t.Fatalf("ended near the end did not mark watched: %+v", info)
	}
	if _, err := d.ReportPlaybackProgress(sess.ID, ui.PlaybackProgressRequest{Position: 99, Duration: 100}); !errors.Is(err, ui.ErrPlaybackSessionStale) {
		t.Fatalf("progress after end err = %v, want stale", err)
	}
	if err := d.StopPlaybackSession(sess.ID, 99, 100); err != nil {
		t.Fatalf("stop after end: %v", err)
	}
}

func TestBuiltinSkipReturnedInProgress(t *testing.T) {
	d, st, ids := newBuiltinTestDaemon(t)
	all, _, err := st.ListItems(scrape.Query{Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	var movie *scrape.Item
	for i := range all {
		if all[i].ID == ids["m:1"] {
			movie = &all[i]
			break
		}
	}
	if movie == nil {
		t.Fatal("movie missing")
	}
	start, end := 10.0, 90.0
	if err := st.SaveSkipMarker(scrape.SkipMarkerRow{
		TargetKey: localSkipTarget(nil, movie).Key, Source: "manual",
		IntroStart: &start, IntroEnd: &end,
	}); err != nil {
		t.Fatal(err)
	}
	sess, err := d.CreatePlaybackSession(ui.PlaybackSessionRequest{ItemID: ids["m:1"]})
	if err != nil {
		t.Fatal(err)
	}
	res, err := d.ReportPlaybackProgress(sess.ID, ui.PlaybackProgressRequest{Position: 5, Duration: 100})
	if err != nil {
		t.Fatal(err)
	}
	if res.PollMS != 1000 {
		t.Fatalf("poll_ms near intro = %d, want 1000", res.PollMS)
	}
	res, err = d.ReportPlaybackProgress(sess.ID, ui.PlaybackProgressRequest{Position: 12, Duration: 100})
	if err != nil {
		t.Fatal(err)
	}
	if res.Skip == nil || res.Skip.Kind != "intro" || res.Skip.SeekTo != 90 {
		t.Fatalf("skip = %+v", res.Skip)
	}
}

func TestLocalPlaystateRejectsBuiltin(t *testing.T) {
	d, _, ids := newBuiltinTestDaemon(t)
	if _, err := d.CreatePlaybackSession(ui.PlaybackSessionRequest{ItemID: ids["m:1"]}); err != nil {
		t.Fatal(err)
	}
	if err := d.LocalPlaystate("PlayPause", 0); !errors.Is(err, ui.ErrBuiltinControlled) {
		t.Fatalf("playstate during builtin = %v, want ErrBuiltinControlled", err)
	}
	if err := d.LocalPlaystate("Stop", 0); !errors.Is(err, ui.ErrBuiltinControlled) {
		t.Fatalf("stop playstate during builtin = %v, want ErrBuiltinControlled", err)
	}
}

func TestPrepareLocalItemMatchesExternal(t *testing.T) {
	d, st, ids := newBuiltinTestDaemon(t)
	prep, err := d.prepareLocalItem(st, ids["m:1"], true, ui.LocalPlayOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if prep.title != "Movie 1" || len(prep.paths) != 1 || prep.paths[0] != "/m1.mkv" || prep.start != 0 {
		t.Fatalf("prep = %+v", prep)
	}
	// A saved position below the watched threshold becomes the resume point.
	if err := st.SetProgress(ids["m:1"], 42, 100); err != nil {
		t.Fatal(err)
	}
	prep, err = d.prepareLocalItem(st, ids["m:1"], true, ui.LocalPlayOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if prep.start != 42 {
		t.Fatalf("resume start = %v, want 42", prep.start)
	}
	prep, err = d.prepareLocalItem(st, ids["m:1"], true, ui.LocalPlayOptions{FromStart: true})
	if err != nil {
		t.Fatal(err)
	}
	if prep.start != 0 {
		t.Fatalf("from_start start = %v, want 0", prep.start)
	}
}

func TestStatusIncludesPlayerDefault(t *testing.T) {
	d, _, _ := newBuiltinTestDaemon(t)
	cfg := d.config()
	cfg.Players.Default = "builtin"
	d.cfgAtomic.Store(cfg)
	if got := d.Status("en").PlayerDefault; got != "builtin" {
		t.Fatalf("player_default = %q, want builtin", got)
	}
}

func TestBuiltinStopBeforeAnyProgressKeepsStoredDuration(t *testing.T) {
	d, st, ids := newBuiltinTestDaemon(t)
	if err := st.SetProgress(ids["m:1"], 42, 100); err != nil {
		t.Fatal(err)
	}
	sess, err := d.CreatePlaybackSession(ui.PlaybackSessionRequest{ItemID: ids["m:1"]})
	if err != nil {
		t.Fatal(err)
	}
	if sess.Position != 42 {
		t.Fatalf("resume position = %v, want 42", sess.Position)
	}
	// Opening fails before any tick: stop(0,0) must not rewrite play_history.
	if err := d.StopPlaybackSession(sess.ID, 0, 0); err != nil {
		t.Fatal(err)
	}
	pos, dur, ok := st.Progress(ids["m:1"])
	if !ok || pos != 42 || dur != 100 {
		t.Fatalf("progress after early stop = %v/%v ok=%v, want 42/100", pos, dur, ok)
	}
}

func TestBuiltinStopBelowThresholdDoesNotMarkWatched(t *testing.T) {
	d, st, ids := newBuiltinTestDaemon(t)
	sess, err := d.CreatePlaybackSession(ui.PlaybackSessionRequest{ItemID: ids["m:1"]})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.ReportPlaybackProgress(sess.ID, ui.PlaybackProgressRequest{Position: 30, Duration: 100}); err != nil {
		t.Fatal(err)
	}
	if err := d.StopPlaybackSession(sess.ID, 40, 100); err != nil {
		t.Fatal(err)
	}
	info, err := st.ProgressBatch([]int64{ids["m:1"]})
	if err != nil {
		t.Fatal(err)
	}
	w := info[ids["m:1"]]
	if w.Watched {
		t.Fatalf("stop at 40%% marked watched: %+v", w)
	}
	if w.Position != 40 || w.Duration != 100 {
		t.Fatalf("final progress = %v/%v, want 40/100", w.Position, w.Duration)
	}
}

func TestBuiltinProgressTickWithoutDurationKeepsStoredDuration(t *testing.T) {
	d, st, ids := newBuiltinTestDaemon(t)
	if err := st.SetProgress(ids["m:1"], 10, 200); err != nil {
		t.Fatal(err)
	}
	sess, err := d.CreatePlaybackSession(ui.PlaybackSessionRequest{ItemID: ids["m:1"], FromStart: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.ReportPlaybackProgress(sess.ID, ui.PlaybackProgressRequest{Position: 20}); err != nil {
		t.Fatal(err)
	}
	pos, dur, ok := st.Progress(ids["m:1"])
	if !ok || pos != 20 || dur != 200 {
		t.Fatalf("progress after duration-less tick = %v/%v ok=%v, want 20/200", pos, dur, ok)
	}
}

func TestBuiltinSkipOnlyFiresOnce(t *testing.T) {
	d, st, ids := newBuiltinTestDaemon(t)
	all, _, err := st.ListItems(scrape.Query{Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	var movie *scrape.Item
	for i := range all {
		if all[i].ID == ids["m:1"] {
			movie = &all[i]
			break
		}
	}
	start, end := 10.0, 90.0
	if err := st.SaveSkipMarker(scrape.SkipMarkerRow{
		TargetKey: localSkipTarget(nil, movie).Key, Source: "manual",
		IntroStart: &start, IntroEnd: &end,
	}); err != nil {
		t.Fatal(err)
	}
	sess, err := d.CreatePlaybackSession(ui.PlaybackSessionRequest{ItemID: ids["m:1"]})
	if err != nil {
		t.Fatal(err)
	}
	res, err := d.ReportPlaybackProgress(sess.ID, ui.PlaybackProgressRequest{Position: 12, Duration: 100})
	if err != nil || res.Skip == nil || res.Skip.Kind != "intro" {
		t.Fatalf("first skip = %+v err=%v", res.Skip, err)
	}
	res, err = d.ReportPlaybackProgress(sess.ID, ui.PlaybackProgressRequest{Position: 13, Duration: 100})
	if err != nil {
		t.Fatal(err)
	}
	if res.Skip != nil {
		t.Fatalf("skip fired again: %+v", res.Skip)
	}
}

func TestBuiltinProgressAndStopConcurrent(t *testing.T) {
	d, st, ids := newBuiltinTestDaemon(t)
	sess, err := d.CreatePlaybackSession(ui.PlaybackSessionRequest{ItemID: ids["m:1"]})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 60; i++ {
			_, _ = d.ReportPlaybackProgress(sess.ID, ui.PlaybackProgressRequest{Position: float64(i), Duration: 100})
		}
	}()
	if err := d.StopPlaybackSession(sess.ID, 96, 100); err != nil {
		t.Fatal(err)
	}
	<-done
	if _, err := d.ReportPlaybackProgress(sess.ID, ui.PlaybackProgressRequest{Position: 1, Duration: 100}); !errors.Is(err, ui.ErrPlaybackSessionStale) {
		t.Fatalf("progress after stop err = %v, want stale", err)
	}
	info, err := st.ProgressBatch([]int64{ids["m:1"]})
	if err != nil {
		t.Fatal(err)
	}
	if !info[ids["m:1"]].Watched {
		t.Fatalf("stop at 96%% did not mark watched: %+v", info)
	}
}

func TestBuiltinSessionChaptersAndAudioTrack(t *testing.T) {
	old := probeChaptersFile
	probeChaptersFile = func(context.Context, string) ([]ffprobe.Chapter, error) {
		return []ffprobe.Chapter{{Start: 0, End: 30, Title: "Opening"}, {Start: 30, End: 100, Title: "Main"}}, nil
	}
	t.Cleanup(func() { probeChaptersFile = old })
	d, _, ids := newBuiltinTestDaemon(t)
	sess, err := d.CreatePlaybackSession(ui.PlaybackSessionRequest{ItemID: ids["m:1"], Audio: 2})
	if err != nil {
		t.Fatal(err)
	}
	if sess.AudioTrack != 2 || len(sess.Chapters) != 2 || sess.Chapters[0].Title != "Opening" {
		t.Fatalf("chapters/audio = %+v audio=%d", sess.Chapters, sess.AudioTrack)
	}
}

func TestBuiltinSessionAdvanceSettlesPreviousItem(t *testing.T) {
	d, st, ids := newBuiltinTestDaemon(t)
	p, err := st.CreatePlaylist("List")
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []int64{ids["m:1"], ids["m:2"]} {
		if _, err := st.AddToPlaylist(p.ID, id); err != nil {
			t.Fatal(err)
		}
	}
	sess, err := d.CreatePlaybackSession(ui.PlaybackSessionRequest{ItemID: ids["m:1"], PlaylistID: p.ID})
	if err != nil {
		t.Fatal(err)
	}
	if sess.QueueLen != 2 || sess.QueueIndex != 0 {
		t.Fatalf("queue = %d/%d", sess.QueueIndex, sess.QueueLen)
	}
	if _, err := d.ReportPlaybackProgress(sess.ID, ui.PlaybackProgressRequest{Position: 96, Duration: 100}); err != nil {
		t.Fatal(err)
	}
	next, err := d.AdvancePlaybackSession(sess.ID, 1, 96, 100)
	if err != nil || next == nil {
		t.Fatalf("next = %+v err=%v", next, err)
	}
	if next.ID != sess.ID || next.ItemID != ids["m:2"] || next.QueueIndex != 1 || next.Position != 0 || next.MediaURL != "/m2.mkv" {
		t.Fatalf("next session = %+v", next)
	}
	info, err := st.ProgressBatch([]int64{ids["m:1"]})
	if err != nil || !info[ids["m:1"]].Watched {
		t.Fatalf("previous item watched = %+v err=%v", info, err)
	}
	// Queue exhausted: next returns done and settles the session.
	done, err := d.AdvancePlaybackSession(sess.ID, 1, 30, 100)
	if err != nil || done != nil {
		t.Fatalf("last next = %+v err=%v, want done", done, err)
	}
	if err := d.StopPlaybackSession(sess.ID, 0, 0); err != nil {
		t.Fatalf("stop after done: %v", err)
	}
	if _, err := d.ReportPlaybackProgress(sess.ID, ui.PlaybackProgressRequest{Position: 1}); !errors.Is(err, ui.ErrPlaybackSessionStale) {
		t.Fatalf("progress after done err = %v, want stale", err)
	}
}

func TestBuiltinSessionPreviousAtFirst(t *testing.T) {
	d, _, ids := newBuiltinTestDaemon(t)
	sess, err := d.CreatePlaybackSession(ui.PlaybackSessionRequest{ItemID: ids["m:1"]})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.AdvancePlaybackSession(sess.ID, -1, 0, 0); !errors.Is(err, ui.ErrPlaybackSessionNoSibling) {
		t.Fatalf("previous at first err = %v, want no sibling", err)
	}
}

func TestBuiltinSessionManualSkip(t *testing.T) {
	d, st, ids := newBuiltinTestDaemon(t)
	all, _, err := st.ListItems(scrape.Query{Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	var movie *scrape.Item
	for i := range all {
		if all[i].ID == ids["m:1"] {
			movie = &all[i]
			break
		}
	}
	start, end := 10.0, 90.0
	if err := st.SaveSkipMarker(scrape.SkipMarkerRow{TargetKey: localSkipTarget(nil, movie).Key, Source: "manual", IntroStart: &start, IntroEnd: &end}); err != nil {
		t.Fatal(err)
	}
	sess, err := d.CreatePlaybackSession(ui.PlaybackSessionRequest{ItemID: ids["m:1"]})
	if err != nil {
		t.Fatal(err)
	}
	action, err := d.SkipPlaybackSession(sess.ID, "intro")
	if err != nil || action.Kind != "intro" || action.SeekTo != 90 {
		t.Fatalf("manual skip = %+v err=%v", action, err)
	}
	if _, err := d.SkipPlaybackSession(sess.ID, "outro"); !errors.Is(err, ui.ErrPlaybackSessionNoSkip) {
		t.Fatalf("skip outro err = %v, want no skip", err)
	}
}

func TestBuiltinSessionEpisodeQueuesNextAndReportsAutoNext(t *testing.T) {
	d, _, ids := newBuiltinTestDaemon(t)
	sess, err := d.CreatePlaybackSession(ui.PlaybackSessionRequest{ItemID: ids["e2"]})
	if err != nil {
		t.Fatal(err)
	}
	if sess.QueueLen != 2 || sess.QueueIndex != 0 || sess.AutoNext {
		t.Fatalf("episode session queue=%d index=%d autoNext=%v", sess.QueueLen, sess.QueueIndex, sess.AutoNext)
	}
	if sess.Next == nil || sess.Next.ItemID != ids["e3"] || sess.Next.Season != 2 || sess.Next.Episode != 1 {
		t.Fatalf("next item = %+v", sess.Next)
	}
	next, err := d.AdvancePlaybackSession(sess.ID, 1, 90, 100)
	if err != nil || next == nil || next.ItemID != ids["e3"] || next.QueueIndex != 1 || next.Next != nil {
		t.Fatalf("advance next = %+v err=%v", next, err)
	}
	if next.Season != 2 || next.Episode != 1 {
		t.Fatalf("next season/episode = %d/%d", next.Season, next.Episode)
	}

	// A series plays its whole episode list starting at the resume episode.
	d2, _, ids2 := newBuiltinTestDaemon(t)
	series, err := d2.CreatePlaybackSession(ui.PlaybackSessionRequest{ItemID: ids2["s:show"]})
	if err != nil {
		t.Fatal(err)
	}
	if series.QueueLen != 3 || series.QueueIndex != 0 || series.Next == nil || series.Next.ItemID != ids2["e2"] {
		t.Fatalf("series session = %+v next=%+v", series, series.Next)
	}

	cfg := d.config()
	cfg.Playback.AutoNext = true
	d.cfgAtomic.Store(cfg)
	enabled, err := d.CreatePlaybackSession(ui.PlaybackSessionRequest{ItemID: ids["e2"]})
	if err != nil {
		t.Fatal(err)
	}
	if !enabled.AutoNext {
		t.Fatalf("auto_next setting not reflected: %+v", enabled)
	}
}
