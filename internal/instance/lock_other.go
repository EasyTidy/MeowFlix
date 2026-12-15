//go:build !windows

package instance

import (
	"os"
	"path/filepath"
	"syscall"
)

// Lock takes an OS-level exclusive lock for cfgPath. flock is atomic and is
// released automatically when the process exits.
func Lock(cfgPath string) (release func(), ok bool) {
	path := filepath.Join(filepath.Dir(cfgPath), ".meowflix-"+lockName(cfgPath)+".lock")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return func() {}, true // cannot lock; keep the old behaviour
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		return nil, false
	}
	return func() {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		_ = f.Close()
	}, true
}
