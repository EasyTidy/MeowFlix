//go:build windows

package ui

import (
	"os/exec"
	"syscall"
)

// hideWindow keeps console helpers such as ffprobe from opening a console
// window when the GUI-subsystem daemon spawns them.
func hideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000} // CREATE_NO_WINDOW
}
