package instance

// Locating the Flutter desktop shell. The directory rule lives in
// internal/uidir so the updater and self-heal cannot drift from it.

import "github.com/EasyTidy/MeowFlix/internal/uidir"

// UIExecutable returns the shell executable for this build when ui.shell
// allows it and a matching ui-<version>/ directory contains the binary.
//
// shell values: "web" never uses the shell; "auto" and "" use it when it is
// installed; "flutter" requires it but still falls back to the browser when it
// is missing (the caller decides the fallback).
func UIExecutable(exePath, shell, version string) string {
	if shell == "web" {
		return ""
	}
	p, _ := uidir.Executable(exePath, version)
	return p
}
