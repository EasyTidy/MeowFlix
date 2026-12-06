//go:build windows

package main

import (
	"os"
	"syscall"
)

var (
	consoleKernel32   = syscall.NewLazyDLL("kernel32.dll")
	procAttachConsole = consoleKernel32.NewProc("AttachConsole")
)

// setupConsole reattaches stdout/stderr to the parent terminal for CLI
// subcommands. The executable is built with -H=windowsgui so the daemon,
// settings and window launches never allocate a console (Windows Terminal
// would otherwise show a tab).
func setupConsole(attach bool) {
	if !attach {
		return
	}
	if r, _, _ := procAttachConsole.Call(0xFFFFFFFF); r == 0 { // ATTACH_PARENT_PROCESS
		return
	}
	if f, err := os.OpenFile("CONOUT$", os.O_WRONLY, 0); err == nil {
		os.Stdout = f
		os.Stderr = f
	}
}
