//go:build windows

package instance

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Alive reports whether a process with pid exists. Access denied (e.g. the
// daemon runs as a service under SYSTEM) still means it exists.
func Alive(pid int) bool {
	if pid <= 0 {
		return false
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return errors.Is(err, windows.ERROR_ACCESS_DENIED)
	}
	defer windows.CloseHandle(h)
	var code uint32
	if err := windows.GetExitCodeProcess(h, &code); err != nil {
		return true
	}
	const stillActive = 259
	return code == stillActive
}

// SameImage reports whether pid still runs this executable. A reused pid
// belongs to an unrelated process and must not block a new daemon.
func SameImage(pid int) bool {
	self, err := os.Executable()
	if err != nil {
		return true
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		// Access denied: assume it is still ours rather than start a duplicate.
		return errors.Is(err, windows.ERROR_ACCESS_DENIED)
	}
	defer windows.CloseHandle(h)
	buf := make([]uint16, windows.MAX_PATH)
	if err := windows.GetModuleFileNameEx(h, 0, unsafe.SliceData(buf), uint32(len(buf))); err != nil {
		return true
	}
	return strings.EqualFold(filepath.Clean(windows.UTF16ToString(buf)), filepath.Clean(self))
}
