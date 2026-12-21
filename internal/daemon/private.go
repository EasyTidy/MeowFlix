package daemon

import (
	"errors"

	"github.com/EasyTidy/MeowFlix/internal/ui"
	"github.com/EasyTidy/MeowFlix/pkg/scrape"
)

// errPrivateUnavailable is returned by the private-library stubs until the
// real lock state machine is wired in.
var errPrivateUnavailable = errors.New("private library is not available")

// PrivateUnlocked implements ui.Backend. The private lock state machine is
// replaced by the real implementation in a later step; until then only tests
// flip the in-memory flag.
func (d *Daemon) PrivateUnlocked() bool { return d.privateUnlocked.Load() }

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

// PrivateStatus implements ui.Backend.
func (d *Daemon) PrivateStatus() ui.PrivateStatus {
	return ui.PrivateStatus{Enabled: false, Locked: true}
}

// PrivateUnlock implements ui.Backend.
func (d *Daemon) PrivateUnlock(method, password string) error { return errPrivateUnavailable }

// PrivateLock implements ui.Backend. An always-locked stub has nothing to do.
func (d *Daemon) PrivateLock() error { return nil }

// PrivateSetPassword implements ui.Backend.
func (d *Daemon) PrivateSetPassword(oldPassword, newPassword string) error {
	return errPrivateUnavailable
}

// PrivateSetHello implements ui.Backend.
func (d *Daemon) PrivateSetHello(enabled bool) error { return errPrivateUnavailable }

// PrivateReset implements ui.Backend.
func (d *Daemon) PrivateReset() error { return errPrivateUnavailable }
