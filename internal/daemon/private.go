package daemon

import (
	"fmt"
	"log/slog"
	"path/filepath"

	"github.com/EasyTidy/MeowFlix/internal/config"
	"github.com/EasyTidy/MeowFlix/internal/private"
	"github.com/EasyTidy/MeowFlix/internal/ui"
	"github.com/EasyTidy/MeowFlix/internal/winhello"
	"github.com/EasyTidy/MeowFlix/pkg/scrape"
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
	m.SetConfig(pc.Enabled, pc.AutoLockMinutes)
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

// localVisibility is the visibility used when the local UI starts a new
// playback queue. Private items join a new queue only while the private
// library is unlocked; adult items are part of the local library UI.
func (d *Daemon) localVisibility() scrape.Visibility {
	return scrape.Visibility{IncludePrivate: d.PrivateUnlocked(), IncludeAdult: true}
}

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
