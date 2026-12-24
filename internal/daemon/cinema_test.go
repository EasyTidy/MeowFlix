package daemon

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/EasyTidy/MeowFlix/internal/config"
	"github.com/EasyTidy/MeowFlix/internal/ui"
	"github.com/EasyTidy/MeowFlix/pkg/scrape"
)

type cinemaFixture struct {
	d      *Daemon
	st     *scrape.Store
	ids    map[string]int64
	clips  []scrape.CinemaClip
	logBuf *bytes.Buffer
}

func cinemaTestDaemon(t *testing.T, configure func(*config.Config)) *cinemaFixture {
	t.Helper()
	st, ids := queueTestStore(t)
	d := &Daemon{}
	cfg := config.Default()
	off := false
	cfg.Playback.Skip.ExternalLookup = &off
	cfg.Playback.Cinema.Enabled = true
	cfg.Playback.Cinema.PreRollMin = 2
	cfg.Playback.Cinema.PreRollMax = 2
	if configure != nil {
		configure(cfg)
	}
	d.cfgAtomic.Store(cfg)
	d.local.Store(st)
	buf := &bytes.Buffer{}
	d.log = slog.New(slog.NewTextHandler(buf, nil))
	d.events = ui.NewEventHub()

	dir := t.TempDir()
	paths := []string{
		filepath.Join(dir, "clip1.mkv"),
		filepath.Join(dir, "clip2.mkv"),
		filepath.Join(dir, "clip3.mkv"),
	}
	for _, p := range paths {
		if err := os.WriteFile(p, []byte("clip"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	clips := []scrape.CinemaClip{
		{ItemID: 999, Path: paths[0], ClipKind: "trailer", Title: "Trailer One", DurationSeconds: 60},
		{ItemID: 999, Path: paths[1], ClipKind: "featurette", Title: "Featurette Two", DurationSeconds: 90},
		{ItemID: 999, Path: paths[2], ClipKind: "extra", Title: "Extra Three", DurationSeconds: 30},
	}
	if err := st.SyncCinemaClips(0, dir, clips); err != nil {
		t.Fatal(err)
	}
	return &cinemaFixture{d: d, st: st, ids: ids, clips: clips, logBuf: buf}
}

func TestPreRollEligibility(t *testing.T) {
	fx := cinemaTestDaemon(t, nil)
	d, st, ids := fx.d, fx.st, fx.ids

	// Enabled, movie, from start -> preroll with 2 clips.
	sess, err := d.CreatePlaybackSession(ui.PlaybackSessionRequest{ItemID: ids["m:1"], FromStart: true})
	if err != nil {
		t.Fatal(err)
	}
	if sess.Phase != "preroll" || sess.PreRoll == nil || sess.PreRoll.Total != 2 || sess.PreRoll.Index != 1 {
		t.Fatalf("from-start movie session = %+v pre_roll=%+v", sess, sess.PreRoll)
	}
	if sess.MediaURL == "" || sess.MediaURL == "/m1.mkv" {
		t.Fatalf("preroll media url = %q, want clip path", sess.MediaURL)
	}

	// Existing progress without FromStart -> resume, no preroll.
	if err := st.SetProgress(ids["m:1"], 30, 100); err != nil {
		t.Fatal(err)
	}
	sess, err = d.CreatePlaybackSession(ui.PlaybackSessionRequest{ItemID: ids["m:1"]})
	if err != nil {
		t.Fatal(err)
	}
	if sess.Phase == "preroll" || sess.PreRoll != nil || sess.MediaURL != "/m1.mkv" || sess.Position != 30 {
		t.Fatalf("resume session = %+v pre_roll=%+v", sess, sess.PreRoll)
	}

	// Episode -> no preroll.
	sess, err = d.CreatePlaybackSession(ui.PlaybackSessionRequest{ItemID: ids["e1"], FromStart: true})
	if err != nil {
		t.Fatal(err)
	}
	if sess.Phase == "preroll" || sess.PreRoll != nil {
		t.Fatalf("episode session got preroll: %+v", sess)
	}

	// Playlist -> no preroll.
	p, err := st.CreatePlaylist("List")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.AddToPlaylist(p.ID, ids["m:1"]); err != nil {
		t.Fatal(err)
	}
	if _, err := st.AddToPlaylist(p.ID, ids["m:2"]); err != nil {
		t.Fatal(err)
	}
	sess, err = d.CreatePlaybackSession(ui.PlaybackSessionRequest{ItemID: ids["m:1"], PlaylistID: p.ID, FromStart: true})
	if err != nil {
		t.Fatal(err)
	}
	if sess.Phase == "preroll" || sess.PreRoll != nil {
		t.Fatalf("playlist session got preroll: %+v", sess)
	}

	// FromHere -> no preroll.
	sess, err = d.CreatePlaybackSession(ui.PlaybackSessionRequest{ItemID: ids["m:1"], FromHere: true, FromStart: true})
	if err != nil {
		t.Fatal(err)
	}
	if sess.Phase == "preroll" || sess.PreRoll != nil {
		t.Fatalf("from-here session got preroll: %+v", sess)
	}

	// Disabled config -> no preroll.
	cfg := d.config()
	cfg.Playback.Cinema.Enabled = false
	d.cfgAtomic.Store(cfg)
	sess, err = d.CreatePlaybackSession(ui.PlaybackSessionRequest{ItemID: ids["m:1"], FromStart: true})
	if err != nil {
		t.Fatal(err)
	}
	if sess.Phase == "preroll" || sess.PreRoll != nil {
		t.Fatalf("disabled cinema session got preroll: %+v", sess)
	}
}

func TestPreRollEmptyPoolPlaysMain(t *testing.T) {
	fx := cinemaTestDaemon(t, nil)
	// Clear the clip pool.
	if err := fx.st.SyncCinemaClips(0, filepath.Dir(fx.clips[0].Path), nil); err != nil {
		t.Fatal(err)
	}
	sess, err := fx.d.CreatePlaybackSession(ui.PlaybackSessionRequest{ItemID: fx.ids["m:1"], FromStart: true})
	if err != nil {
		t.Fatal(err)
	}
	if sess.Phase == "preroll" || sess.PreRoll != nil || sess.MediaURL != "/m1.mkv" || sess.Position != 0 {
		t.Fatalf("empty pool session = %+v pre_roll=%+v", sess, sess.PreRoll)
	}
}

func TestPreRollDoesNotTouchHistory(t *testing.T) {
	fx := cinemaTestDaemon(t, nil)
	d, st, ids := fx.d, fx.st, fx.ids
	sess, err := d.CreatePlaybackSession(ui.PlaybackSessionRequest{ItemID: ids["m:1"], FromStart: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.ReportPlaybackProgress(sess.ID, ui.PlaybackProgressRequest{Position: 20, Duration: 60}); err != nil {
		t.Fatal(err)
	}
	info, err := st.ProgressBatch([]int64{ids["m:1"]})
	if err != nil {
		t.Fatal(err)
	}
	if w, ok := info[ids["m:1"]]; ok && (w.Position != 0 || w.Watched) {
		t.Fatalf("preroll progress leaked into main history: %+v", w)
	}
	var hist int
	if err := st.DB().QueryRow(`SELECT COUNT(*) FROM play_history`).Scan(&hist); err != nil || hist != 0 {
		t.Fatalf("play_history rows = %d err=%v, want 0 during preroll", hist, err)
	}

	// Skipping to the main feature starts at 0 and then progress saves again.
	main, err := d.SkipPreRoll(sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	if main.Phase == "preroll" || main.Position != 0 || main.MediaURL != "/m1.mkv" {
		t.Fatalf("main session = %+v", main)
	}
	if _, err := d.ReportPlaybackProgress(sess.ID, ui.PlaybackProgressRequest{Position: 15, Duration: 100}); err != nil {
		t.Fatal(err)
	}
	pos, dur, ok := st.Progress(ids["m:1"])
	if !ok || pos != 15 || dur != 100 {
		t.Fatalf("main progress = %v/%v ok=%v, want 15/100", pos, dur, ok)
	}
	info, _ = st.ProgressBatch([]int64{ids["m:1"]})
	if info[ids["m:1"]].Watched {
		t.Fatalf("main feature marked watched during preroll test")
	}
}

func TestSkipPreRollAndAdvance(t *testing.T) {
	fx := cinemaTestDaemon(t, nil)
	d, ids := fx.d, fx.ids

	// Advance through clips automatically, then into the main feature.
	sess, err := d.CreatePlaybackSession(ui.PlaybackSessionRequest{ItemID: ids["m:1"], FromStart: true})
	if err != nil {
		t.Fatal(err)
	}
	firstPath := sess.MediaURL
	next, err := d.AdvancePlaybackSession(sess.ID, 1, 60, 60)
	if err != nil || next == nil {
		t.Fatalf("advance clip: %+v %v", next, err)
	}
	if next.Phase != "preroll" || next.PreRoll == nil || next.PreRoll.Index != 2 || next.MediaURL == firstPath {
		t.Fatalf("second clip session = %+v pre_roll=%+v", next, next.PreRoll)
	}
	// State=ended also advances the preroll.
	if _, err := d.ReportPlaybackProgress(sess.ID, ui.PlaybackProgressRequest{Position: 90, Duration: 90, State: "ended"}); err != nil {
		t.Fatal(err)
	}
	third, err := d.PlaybackSession(sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	if third.Phase == "preroll" || third.PreRoll != nil || third.MediaURL != "/m1.mkv" {
		t.Fatalf("after ended preroll session = %+v pre_roll=%+v", third, third.PreRoll)
	}

	// Explicit skip jumps straight to the main feature.
	sess, err = d.CreatePlaybackSession(ui.PlaybackSessionRequest{ItemID: ids["m:1"], FromStart: true})
	if err != nil {
		t.Fatal(err)
	}
	main, err := d.SkipPreRoll(sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	if main.Phase == "preroll" || main.PreRoll != nil || main.MediaURL != "/m1.mkv" {
		t.Fatalf("skip preroll session = %+v pre_roll=%+v", main, main.PreRoll)
	}
}

func TestPreRollSkipsUnplayableClip(t *testing.T) {
	fx := cinemaTestDaemon(t, nil)
	d, ids := fx.d, fx.ids
	// Remove the second clip so advancing from clip 1 must skip it and enter
	// the main feature.
	if err := os.Remove(fx.clips[1].Path); err != nil {
		t.Fatal(err)
	}
	sess, err := d.CreatePlaybackSession(ui.PlaybackSessionRequest{ItemID: ids["m:1"], FromStart: true})
	if err != nil {
		t.Fatal(err)
	}
	if sess.Phase != "preroll" || sess.PreRoll == nil || sess.PreRoll.Total != 2 {
		t.Fatalf("initial session = %+v", sess)
	}
	after, err := d.AdvancePlaybackSession(sess.ID, 1, 60, 60)
	if err != nil || after == nil {
		t.Fatalf("advance = %+v %v", after, err)
	}
	if after.Phase == "preroll" || after.MediaURL != "/m1.mkv" {
		t.Fatalf("unplayable clip not skipped: %+v", after)
	}
	storedClips, cerr := fx.st.CinemaClips()
	if cerr != nil {
		t.Fatal(cerr)
	}
	var skippedID int64
	for _, c := range storedClips {
		if c.Path == fx.clips[1].Path {
			skippedID = c.ID
		}
	}
	if skippedID == 0 || !strings.Contains(fx.logBuf.String(), "clip_id="+itoa64(skippedID)) {
		t.Fatalf("log missing skipped clip id %d: %s", skippedID, fx.logBuf.String())
	}

	// If every clip is unplayable, playback starts directly with the movie.
	for _, c := range fx.clips {
		_ = os.Remove(c.Path)
	}
	sess, err = d.CreatePlaybackSession(ui.PlaybackSessionRequest{ItemID: ids["m:1"], FromStart: true})
	if err != nil {
		t.Fatal(err)
	}
	if sess.Phase == "preroll" || sess.MediaURL != "/m1.mkv" {
		t.Fatalf("all-unplayable session = %+v", sess)
	}
}

func itoa64(n int64) string {
	return strings.TrimSpace(strings.ReplaceAll(slog.Int64Value(n).String(), "=", ""))
}

func TestPreRollNowPlayingExposesPhase(t *testing.T) {
	fx := cinemaTestDaemon(t, nil)
	d, ids := fx.d, fx.ids
	sess, err := d.CreatePlaybackSession(ui.PlaybackSessionRequest{ItemID: ids["m:1"], FromStart: true})
	if err != nil {
		t.Fatal(err)
	}
	_ = sess
	np := d.LocalNowPlaying()
	if np == nil || np.Phase != "preroll" || np.ClipTitle == "" || np.ClipKind == "" || np.ClipTotal != 2 || np.ClipIndex != 1 {
		t.Fatalf("now playing preroll = %+v", np)
	}
	if np.UpcomingItemID != itoa64(ids["m:1"]) || np.UpcomingTitle != "Movie 1" || np.UpcomingKind != "movie" {
		t.Fatalf("upcoming in now playing = %+v", np)
	}
	// Entering main clears the preroll fields.
	if _, err := d.SkipPreRoll(sess.ID); err != nil {
		t.Fatal(err)
	}
	np = d.LocalNowPlaying()
	if np == nil || np.Phase != "" || np.ClipTitle != "" || np.Title != "Movie 1" {
		t.Fatalf("now playing main = %+v", np)
	}
	_ = context.Background()
}
