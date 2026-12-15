//go:build windows

package instance

import (
	"errors"

	"golang.org/x/sys/windows"
)

// Lock takes an OS-level exclusive lock for cfgPath. Unlike the "read the
// PID record, then write it" check, the mutex is atomic: two processes
// starting at the same moment cannot both win. release must be called on
// shutdown; the lock disappears with the process even after a crash.
func Lock(cfgPath string) (release func(), ok bool) {
	name, err := windows.UTF16PtrFromString(`Local\MeowFlixInstance-` + lockName(cfgPath))
	if err != nil {
		return func() {}, true // cannot name a lock; keep the old behaviour
	}
	h, err := windows.CreateMutex(nil, true, name)
	if err != nil {
		if errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
			if h != 0 {
				_ = windows.CloseHandle(h)
			}
			return nil, false
		}
		return func() {}, true
	}
	return func() {
		_ = windows.ReleaseMutex(h)
		_ = windows.CloseHandle(h)
	}, true
}
