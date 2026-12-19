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
// would otherwise show a tab). Handles the caller already redirected
// (a pipe or a file, e.g. `meowflix lib overview > out.json`) are kept.
func setupConsole(attach bool) {
	if !attach {
		return
	}
	stdoutOK := stdHandleUsable(os.Stdout)
	stderrOK := stdHandleUsable(os.Stderr)
	if stdoutOK && stderrOK {
		return
	}
	if r, _, _ := procAttachConsole.Call(0xFFFFFFFF); r == 0 { // ATTACH_PARENT_PROCESS
		return
	}
	if f, err := os.OpenFile("CONOUT$", os.O_WRONLY, 0); err == nil {
		if !stdoutOK {
			os.Stdout = f
		}
		if !stderrOK {
			os.Stderr = f
		}
	}
}

// stdHandleUsable reports whether f was inherited or redirected with a real
// handle. A console-less GUI process starts with an invalid handle, so Stat
// fails; a redirected file or pipe answers Stat successfully.
func stdHandleUsable(f *os.File) bool {
	if f == nil {
		return false
	}
	_, err := f.Stat()
	return err == nil
}
