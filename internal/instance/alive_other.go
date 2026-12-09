//go:build !windows

package instance

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"syscall"
)

// Alive reports whether a process with pid exists.
func Alive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

// SameImage reports whether pid still runs this executable (Linux only; other
// platforms cannot inspect it cheaply and keep the old, lenient behaviour).
func SameImage(pid int) bool {
	if runtime.GOOS != "linux" {
		return true
	}
	self, err := os.Executable()
	if err != nil {
		return true
	}
	target, err := os.Readlink(fmt.Sprintf("/proc/%d/exe", pid))
	if err != nil {
		return true
	}
	return target == self
}
