//go:build windows

package main

import "syscall"

var (
	user32           = syscall.NewLazyDLL("user32.dll")
	getConsoleWindow = user32.NewProc("GetConsoleWindow")
	showWindow       = user32.NewProc("ShowWindow")
)

// hideConsole hides the console window of GUI-style launches (daemon,
// settings, window). CLI commands keep their console for output.
func hideConsole() {
	if h, _, _ := getConsoleWindow.Call(); h != 0 {
		_, _, _ = showWindow.Call(h, 0) // SW_HIDE
	}
}
