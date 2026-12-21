package daemon

import (
	"errors"

	"github.com/EasyTidy/MeowFlix/internal/ui"
)

// errPrivateUnavailable is returned by the private-library stubs until the
// real lock state machine is wired in.
var errPrivateUnavailable = errors.New("private library is not available")

// PrivateUnlocked implements ui.Backend. The private lock state machine is
// replaced by the real implementation in a later step; until then the private
// library is always locked.
func (d *Daemon) PrivateUnlocked() bool { return false }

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
