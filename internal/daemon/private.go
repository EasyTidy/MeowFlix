package daemon

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"path/filepath"
	"time"

	"github.com/EasyTidy/MeowFlix/internal/config"
	"github.com/EasyTidy/MeowFlix/internal/private"
	"github.com/EasyTidy/MeowFlix/internal/ui"
	"github.com/EasyTidy/MeowFlix/internal/winhello"
	"github.com/EasyTidy/MeowFlix/pkg/scrape"
	"github.com/EasyTidy/MeowFlix/pkg/source"
)

// configurePrivate loads the private-library manager on first use and applies
// the private config section. It runs on every config apply: disabling
// private.enabled locks immediately, and an auto_lock_minutes change takes
// effect without restarting the cast session or the unlocked session.
func (d *Daemon) configurePrivate(pc config.PrivateConfig) {
	m, err := d.ensurePrivateManager()
	if err != nil {
		if d.log != nil {
			d.log.Error("private library unavailable", slog.String("err", err.Error()))
		}
		return
	}
	wasUnlocked := m.Unlocked()
	m.SetConfig(pc.Enabled, pc.AutoLockMinutes)
	// Disabling the library locks it without going through the HTTP lock
	// route; broadcast the transition so open shells drop their cached lists
	// immediately instead of waiting for the next auto-lock poll.
	if wasUnlocked && !m.Unlocked() {
		d.publishPrivateLocked()
	}
	if pc.Enabled {
		// Warm the Windows Hello capability probe so the first status request
		// after enabling can report it instead of racing a background probe.
		winhello.AvailableFunc()
	}
}

// ensurePrivateManager returns the lock state machine, creating it on first
// use. Credentials live in private.auth next to the config file.
func (d *Daemon) ensurePrivateManager() (*private.Manager, error) {
	d.privateMu.Lock()
	defer d.privateMu.Unlock()
	if d.privateMgr != nil {
		return d.privateMgr, nil
	}
	dir := ""
	if d.opts.ConfigPath != "" {
		dir = filepath.Dir(d.opts.ConfigPath)
	}
	m, err := private.New(dir)
	if err != nil {
		return nil, err
	}
	pc := d.privateConfig()
	m.SetConfig(pc.Enabled, pc.AutoLockMinutes)
	d.privateMgr = m
	return m, nil
}

// privateConfig returns the applied private config section, or the safe
// defaults before the first config was loaded.
func (d *Daemon) privateConfig() config.PrivateConfig {
	if cfg := d.config(); cfg != nil {
		return cfg.Private
	}
	return config.Default().Private
}

// loadedPrivateManager returns the manager without creating it, so hot paths
// never touch the filesystem and a zero-value daemon stays locked.
func (d *Daemon) loadedPrivateManager() *private.Manager {
	d.privateMu.Lock()
	defer d.privateMu.Unlock()
	return d.privateMgr
}

// PrivateUnlocked implements ui.Backend.
func (d *Daemon) PrivateUnlocked() bool {
	m := d.loadedPrivateManager()
	return m != nil && m.Unlocked()
}

// PrivateTouch implements ui.Backend: authenticated local UI activity refreshes
// the idle auto-lock timer. Touch is a no-op while the private library is
// locked or disabled, so the default configuration has no side effects.
func (d *Daemon) PrivateTouch() {
	if m := d.loadedPrivateManager(); m != nil {
		m.Touch()
	}
}

// ---- desktop session lock -----------------------------------------------------

var (
	// privateLockPollInterval is how often the session watcher checks the OS
	// session state. Thirty seconds matches the lock-screen trigger latency
	// budget without needing a message loop in the daemon process.
	privateLockPollInterval = 30 * time.Second
	// sessionStateLocked reports whether the desktop session is locked or
	// disconnected. Replaced in tests to simulate a lock without Windows.
	sessionStateLocked = platformSessionLocked
)

// watchPrivateLock polls the desktop session state until ctx ends. It locks
// the private library when the session locks, switches user, or resumes from
// sleep (detected as a wall-clock jump between ticks). Playback already in
// progress is not touched.
func (d *Daemon) watchPrivateLock(ctx context.Context) {
	interval := privateLockPollInterval
	if interval <= 0 {
		return
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	last := time.Now()
	wasLocked := true
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			resumed := privateResumed(last, now, interval)
			last = now
			switch {
			case sessionStateLocked():
				if d.onSessionLock() {
					wasLocked = true
				}
			case resumed:
				if d.lockPrivateForReason("session resumed from sleep") {
					wasLocked = true
				}
			}
			wasLocked = d.privateIdleTick(wasLocked)
		}
	}
}

// privateResumed reports whether the gap between two poll ticks is long enough
// to be a sleep/hibernate resume rather than ordinary scheduling jitter.
func privateResumed(last, now time.Time, interval time.Duration) bool {
	return now.Sub(last) > interval+interval/2
}

// onSessionLock locks the private library for a desktop lock / switch-user
// event. It reports whether it locked an unlocked session.
func (d *Daemon) onSessionLock() bool {
	return d.lockPrivateForReason("desktop session locked")
}

// lockPrivateForReason locks the private library and broadcasts the lock
// transition. The log records why the lock happened (session lock, sleep
// resume, ...) and never includes titles or paths.
func (d *Daemon) lockPrivateForReason(reason string) bool {
	m := d.loadedPrivateManager()
	if m == nil {
		return false
	}
	wasUnlocked := m.Unlocked()
	m.Lock()
	if !wasUnlocked {
		return false
	}
	d.log.Info("private library locked", slog.String("reason", reason))
	d.publishPrivateLocked()
	return true
}

// privateIdleTick applies the idle timeout and broadcasts a lock transition so
// open shells leave a private page even when no request observes the timeout.
func (d *Daemon) privateIdleTick(wasLocked bool) bool {
	m := d.loadedPrivateManager()
	if m == nil {
		return true
	}
	st := m.Status(false)
	if !st.Locked {
		return false
	}
	if !wasLocked {
		d.publishPrivateLocked()
	}
	return true
}

// publishPrivateLocked tells connected local shells that the private library
// is locked now. The payload carries no titles or paths.
func (d *Daemon) publishPrivateLocked() {
	if d.events == nil || d.events.Len() == 0 {
		return
	}
	d.events.Publish(ui.EventPrivate, ui.PrivateEvent{Type: "private", Locked: true})
}

// sourcePathPrivate reports whether path belongs to a private item in a
// library backed by sourceID. Item paths are stored as JSON (source-relative
// paths); the host-relative comparison also accepts the unclean form.
func (d *Daemon) sourcePathPrivate(sourceID int64, path string) (bool, error) {
	st := d.local.Load()
	if st == nil {
		return false, nil
	}
	clean := path
	if c, err := source.CleanPath(path); err == nil {
		clean = c
	}
	rows, err := st.DB().Query(`SELECT i.paths FROM items i
		JOIN libraries l ON l.id = i.library_id
		WHERE i.is_private = 1 AND (l.source_id = ? OR i.source_id = ?)`, sourceID, sourceID)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return false, err
		}
		var paths []string
		if json.Unmarshal([]byte(raw), &paths) != nil {
			continue
		}
		for _, p := range paths {
			if p == path || p == clean {
				return true, nil
			}
			if c, err := source.CleanPath(p); err == nil && c == clean {
				return true, nil
			}
		}
	}
	return false, rows.Err()
}

// uiVisibility mirrors the local UI's query visibility (ui.handler.vis):
// private items are visible only while the private library is unlocked;
// adult items belong to the local library UI and are always visible there.
func (d *Daemon) uiVisibility() scrape.Visibility {
	return scrape.Visibility{IncludePrivate: d.PrivateUnlocked(), IncludeAdult: true}
}

// localVisibility is the visibility used when the local UI starts a new
// playback queue. It shares uiVisibility so counts, genres and queues agree.
func (d *Daemon) localVisibility() scrape.Visibility { return d.uiVisibility() }

// hiddenFromTrakt reports whether the item must stay out of Trakt sync. A nil
// item is treated as hidden so guards stay safe for missing rows.
func hiddenFromTrakt(it *scrape.Item) bool { return it == nil || it.Private || it.Adult }

// itemVisible reports whether it is allowed by vis.
func itemVisible(it *scrape.Item, vis scrape.Visibility) bool {
	if it == nil {
		return false
	}
	if it.Private && !vis.IncludePrivate {
		return false
	}
	if it.Adult && !vis.IncludeAdult {
		return false
	}
	return true
}

// filterVisibleItems keeps only items allowed by vis.
func filterVisibleItems(items []scrape.Item, vis scrape.Visibility) []scrape.Item {
	out := make([]scrape.Item, 0, len(items))
	for i := range items {
		if itemVisible(&items[i], vis) {
			out = append(out, items[i])
		}
	}
	return out
}

// PrivateStatus implements ui.Backend. A damaged credential file reports a
// locked, password-only status instead of pretending the library is unlocked.
// Windows Hello availability is only queried when the private library is
// enabled (Available itself is cached and never blocks on the probe).
func (d *Daemon) PrivateStatus() ui.PrivateStatus {
	m, err := d.ensurePrivateManager()
	if err != nil {
		pc := d.privateConfig()
		hello := false
		if pc.Enabled {
			hello = winhello.AvailableFunc()
		}
		return ui.PrivateStatus{
			Enabled:         pc.Enabled,
			Locked:          true,
			HelloAvailable:  hello,
			AutoLockMinutes: pc.AutoLockMinutes,
		}
	}
	st := m.Status(false)
	if st.Enabled {
		st.HelloAvailable = winhello.AvailableFunc()
	}
	return ui.PrivateStatus{
		Enabled:         st.Enabled,
		Locked:          st.Locked,
		HelloAvailable:  st.HelloAvailable,
		HelloEnabled:    st.HelloEnabled,
		AutoLockMinutes: st.AutoLockMinutes,
		LastActivity:    st.LastActivity,
	}
}

// PrivateUnlock implements ui.Backend. The "hello" method is only called by
// the local UI handler after a successful Windows Hello verification.
func (d *Daemon) PrivateUnlock(method, password string) error {
	m, err := d.ensurePrivateManager()
	if err != nil {
		return err
	}
	switch method {
	case "password":
		return m.UnlockPassword(password)
	case "hello":
		return m.UnlockHello()
	default:
		return fmt.Errorf("unknown unlock method %q", method)
	}
}

// PrivateLock implements ui.Backend. Playback already in progress is not
// touched; locking only closes browse/unlock access.
func (d *Daemon) PrivateLock() error {
	m, err := d.ensurePrivateManager()
	if err != nil {
		// Without a loaded manager there is no unlocked session to close.
		return nil
	}
	m.Lock()
	return nil
}

// PrivateSetPassword implements ui.Backend.
func (d *Daemon) PrivateSetPassword(oldPassword, newPassword string) error {
	m, err := d.ensurePrivateManager()
	if err != nil {
		return err
	}
	return m.SetPassword(oldPassword, newPassword)
}

// PrivateSetHello implements ui.Backend. Enabling is only requested by the
// local UI handler after a successful Windows Hello verification.
func (d *Daemon) PrivateSetHello(enabled bool) error {
	m, err := d.ensurePrivateManager()
	if err != nil {
		return err
	}
	return m.SetHelloEnabled(enabled)
}

// PrivateReset implements ui.Backend.
func (d *Daemon) PrivateReset() error {
	m, err := d.ensurePrivateManager()
	if err != nil {
		return err
	}
	return m.Reset()
}
