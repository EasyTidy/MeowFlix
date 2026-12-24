package daemon

import (
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/EasyTidy/MeowFlix/internal/config"
	"github.com/EasyTidy/MeowFlix/internal/i18n"
	"github.com/EasyTidy/MeowFlix/internal/ui"
	"github.com/EasyTidy/MeowFlix/pkg/scrape"
)

// prerollEligible reports whether CreatePlaybackSession should prepend cinema
// clips: cinema mode on, a movie, from the beginning (not a resume, playlist
// or "from here") and only a single main item in the queue.
func (d *Daemon) prerollEligible(st *scrape.Store, target *scrape.Item, opts ui.LocalPlayOptions, ids []int64, start int) bool {
	cfg := d.config()
	if cfg == nil || !cfg.Playback.Cinema.Enabled || target == nil {
		return false
	}
	if target.Kind != scrape.KindMovie {
		return false
	}
	if opts.PlaylistID > 0 || opts.FromHere {
		return false
	}
	if len(ids) != 1 || start != 0 || ids[0] != target.ID {
		return false
	}
	if opts.FromStart {
		return true
	}
	// Saved in-progress position means this is a resume, not a fresh start.
	if pos, dur, ok := st.Progress(target.ID); ok && pos > 0 && (dur <= 0 || pos < dur*0.95) {
		return false
	}
	return true
}

// buildPreRoll selects the clips for a movie start and records them in the
// recent list so they are not repeated immediately.
func (d *Daemon) buildPreRoll(st *scrape.Store, item *scrape.Item, cfg *config.Config) []scrape.CinemaClip {
	if cfg == nil || st == nil || item == nil {
		return nil
	}
	cinema := cfg.Playback.Cinema
	clips, err := st.CinemaClips()
	if err != nil || len(clips) == 0 {
		return nil
	}
	lo, hi := cinema.PreRollMin, cinema.PreRollMax
	if lo < 0 {
		lo = 0
	}
	if hi < lo {
		hi = lo
	}
	count := lo
	if hi > lo {
		if d.cinemaRand != nil {
			count += d.cinemaRand.Intn(hi - lo + 1)
		} else {
			count += rand.New(rand.NewSource(time.Now().UnixNano())).Intn(hi - lo + 1)
		}
	}
	if count <= 0 {
		return nil
	}
	sources := make(map[string]bool, len(cinema.Sources))
	for _, src := range cinema.Sources {
		sources[src] = true
	}
	recent, _ := st.CinemaRecent()
	opts := scrape.PreRollOptions{
		Sources:        sources,
		CurrentItemID:  item.ID,
		ExcludeCurrent: cinema.ExcludeCurrent,
		MaxClipMinutes: cinema.MaxClipMinutes,
		Unlocked:       d.PrivateUnlocked(),
		IncludeAdult:   cinema.IncludeAdult && cfg.Scrape.Adult.Enabled,
		RecentIDs:      recent,
		Count:          count,
		Rand:           d.cinemaRand,
	}
	chosen := scrape.SelectPreRollClips(clips, opts)
	if len(chosen) == 0 {
		return nil
	}
	updated := append(append([]int64{}, recent...), clipIDs(chosen)...)
	if cinema.NoRepeatRecent > 0 {
		if len(updated) > cinema.NoRepeatRecent {
			updated = updated[len(updated)-cinema.NoRepeatRecent:]
		}
	} else {
		updated = nil
	}
	_ = st.SetCinemaRecent(updated)
	return chosen
}

func clipIDs(clips []scrape.CinemaClip) []int64 {
	out := make([]int64, 0, len(clips))
	for _, c := range clips {
		out = append(out, c.ID)
	}
	return out
}

// prepareClip resolves a clip to a playable URL/path and checks that a local
// file exists. Remote clips go through the source Stream Bridge.
func (d *Daemon) prepareClip(clip scrape.CinemaClip) (title, path string, err error) {
	title = strings.TrimSpace(clip.Title)
	if title == "" {
		title = filepath.Base(clip.Path)
	}
	p := clip.Path
	if clip.SourceID > 0 {
		token, terr := daemonSourceBridge.Sign(clip.SourceID, p, 2*time.Hour)
		if terr != nil {
			return "", "", terr
		}
		p = d.sourceStreamBase() + "/api/stream/" + token
	} else if !strings.HasPrefix(p, "http://") && !strings.HasPrefix(p, "https://") {
		if _, serr := os.Stat(p); serr != nil {
			return "", "", serr
		}
	}
	return title, p, nil
}

// pickInitialClip returns the first playable clip, logging and skipping the
// rest. ok=false means no clip could be prepared.
func (d *Daemon) pickInitialClip(clips []scrape.CinemaClip) (idx int, title, path string, ok bool) {
	for i, clip := range clips {
		t, p, err := d.prepareClip(clip)
		if err != nil {
			if d.log != nil {
				d.log.Warn("cinema preroll clip skipped", "clip_id", clip.ID, "err", err.Error())
			}
			continue
		}
		return i, t, p, true
	}
	return 0, "", "", false
}

// advancePreRoll moves from the current clip to the next playable clip, or
// enters the main feature when the list is exhausted. Progress/history are
// never written for clips.
func (d *Daemon) advancePreRoll(sess *builtinSession) {
	for {
		sess.mu.Lock()
		if sess.finished {
			sess.mu.Unlock()
			return
		}
		clips := sess.preroll
		idx := sess.prerollIdx + 1
		sess.mu.Unlock()
		if idx >= len(clips) {
			d.enterMain(sess)
			return
		}
		clip := clips[idx]
		title, path, err := d.prepareClip(clip)
		if err != nil {
			if d.log != nil {
				d.log.Warn("cinema preroll clip skipped", "clip_id", clip.ID, "err", err.Error())
			}
			sess.mu.Lock()
			sess.prerollIdx = idx
			sess.mu.Unlock()
			continue
		}
		chs := d.chaptersForPath(path)
		subs := d.externalSubtitlesFor(path)
		sess.mu.Lock()
		if sess.finished {
			sess.mu.Unlock()
			return
		}
		sess.prerollIdx = idx
		sess.phase = "preroll"
		sess.title = title
		sess.paths = []string{path}
		sess.tracker = nil
		sess.chapters = chs
		sess.audio = 0
		sess.seriesKey = ""
		sess.externalSubs = subs
		sess.position = 0
		sess.duration = float64(clip.DurationSeconds)
		sess.paused = false
		sess.lastSave = time.Time{}
		sess.published = false
		sess.received = false
		sess.mu.Unlock()
		d.publishNowPlaying()
		return
	}
}

// enterMain switches the session from pre-roll clips to the main feature:
// clears pre-roll state, restores the main prep (tracker, subtitles, skip
// markers) and starts Trakt scrobble/presence now that the feature began.
func (d *Daemon) enterMain(sess *builtinSession) {
	sess.saveMu.Lock()
	sess.mu.Lock()
	if sess.finished || sess.phase != "preroll" {
		sess.mu.Unlock()
		sess.saveMu.Unlock()
		return
	}
	prep := sess.mainPrep
	st := sess.st
	opts := sess.opts
	sess.phase = ""
	sess.preroll = nil
	sess.prerollIdx = 0
	sess.mainPrep = nil
	if prep != nil {
		sess.target = prep.target
		sess.title = prep.title
		sess.paths = prep.paths
		sess.tracker = prep.tracker
		sess.audio = prep.audio
		sess.seriesKey = prep.target.SeriesKey
		sess.syncState = &progressSyncState{resetPending: opts.FromStart}
		sess.position = prep.start
		sess.duration = 0
		sess.paused = false
		sess.lastSave = time.Time{}
		sess.published = false
		sess.received = false
	}
	target := sess.target
	if prep == nil {
		sess.mu.Unlock()
		sess.saveMu.Unlock()
		d.publishNowPlaying()
		return
	}
	sess.mu.Unlock()

	// These may read files/ffprobe; do them before starting the feature.
	chs := d.chaptersForPath(prep.paths[0])
	subs := d.externalSubtitlesFor(prep.paths[0])
	scr := d.startTraktScrobble(st, prep.target, prep.start)
	d.setScrobble(scr)
	pres := d.startTraktPresence(st, prep.target)
	d.setPresence(pres)

	sess.mu.Lock()
	if sess.finished {
		sess.mu.Unlock()
		sess.saveMu.Unlock()
		return
	}
	sess.chapters = chs
	sess.externalSubs = subs
	sess.scrobble = scr
	sess.presence = pres
	sess.mu.Unlock()
	sess.saveMu.Unlock()
	_ = target
	d.publishNowPlaying()
}

// SkipPreRoll implements ui.Backend: jump straight to the main feature.
func (d *Daemon) SkipPreRoll(id string) (*ui.PlaybackSession, error) {
	sess, err := d.activeBuiltin(id)
	if err != nil {
		return nil, err
	}
	d.enterMain(sess)
	return d.builtinSessionDTO(sess), nil
}

// CinemaClips implements ui.Backend.
func (d *Daemon) CinemaClips() ([]scrape.CinemaClip, error) {
	st := d.local.Load()
	if st == nil {
		return nil, i18n.Errorf(i18n.KeyLibraryLocalDisabled)
	}
	return st.CinemaClips()
}

// UpdateCinemaClipFlags implements ui.Backend.
func (d *Daemon) UpdateCinemaClipFlags(id int64, private, adult *bool) error {
	st := d.local.Load()
	if st == nil {
		return i18n.Errorf(i18n.KeyLibraryLocalDisabled)
	}
	return st.UpdateCinemaClipFlags(id, private, adult)
}

// DeleteCinemaClip implements ui.Backend.
func (d *Daemon) DeleteCinemaClip(id int64) error {
	st := d.local.Load()
	if st == nil {
		return i18n.Errorf(i18n.KeyLibraryLocalDisabled)
	}
	return st.DeleteCinemaClip(id)
}

// RescanCinemaClips implements ui.Backend: rescans the configured extra clips
// folder (if any) into the clip pool.
func (d *Daemon) RescanCinemaClips() error {
	st := d.local.Load()
	if st == nil {
		return i18n.Errorf(i18n.KeyLibraryLocalDisabled)
	}
	cfg := d.config()
	if cfg == nil {
		return nil
	}
	folder := strings.TrimSpace(cfg.Playback.Cinema.Folder)
	if folder == "" {
		return nil
	}
	clips, err := scrape.ScanClipFolder(folder)
	if err != nil {
		return err
	}
	return st.SyncCinemaClips(0, folder, clips)
}
