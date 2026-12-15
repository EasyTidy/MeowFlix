// Package uidir owns the layout rule for the Flutter shell directory:
// ui-<version>/ beside the daemon executable, or in the system install
// location. The launcher, updater and self-heal all use this one rule so they
// cannot drift apart.
package uidir

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// Prefix is the versioned shell directory prefix: ui-<version>.
const Prefix = "ui-"

// DirName returns the versioned directory name for a daemon version tag.
func DirName(version string) string { return Prefix + version }

// ValidVersion rejects strings that would escape the install directory when
// used as a file name.
func ValidVersion(version string) bool {
	return version != "" && !strings.ContainsAny(version, `/\`) && version != "." && version != ".."
}

// ExecutablePaths are the possible shell binary paths inside one ui-<version>
// directory, in preference order.
func ExecutablePaths() []string {
	switch runtime.GOOS {
	case "windows":
		return []string{"meowflix_ui.exe"}
	case "darwin":
		// Flutter names the bundle after PRODUCT_NAME (app/macos/Runner/
		// Configs/AppInfo.xcconfig); the binary is inside Contents/MacOS.
		return []string{
			filepath.Join("meowflix_ui.app", "Contents", "MacOS", "meowflix_ui"),
			"meowflix_ui",
		}
	}
	return []string{"meowflix_ui"}
}

// ExecutableInDir finds the shell binary inside dir.
func ExecutableInDir(dir string) (string, bool) {
	for _, rel := range ExecutablePaths() {
		p := filepath.Join(dir, rel)
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
			return p, true
		}
	}
	return "", false
}

// SystemDirs are the system-wide install locations from the migration plan
// (Linux /usr/lib/meowflix, macOS /usr/local/lib/meowflix).
func SystemDirs() []string {
	switch runtime.GOOS {
	case "linux":
		return []string{"/usr/lib/meowflix"}
	case "darwin":
		return []string{"/usr/local/lib/meowflix"}
	}
	return nil
}

// Executable returns the shell binary for version, looking beside the daemon
// executable first and then in the system install directory. It returns false
// for an invalid version or when no matching directory contains the binary.
func Executable(exePath, version string) (string, bool) {
	if !ValidVersion(version) {
		return "", false
	}
	var dirs []string
	if exePath != "" {
		dirs = append(dirs, filepath.Dir(exePath))
	}
	dirs = append(dirs, SystemDirs()...)
	for _, dir := range dirs {
		if p, ok := ExecutableInDir(filepath.Join(dir, DirName(version))); ok {
			return p, true
		}
	}
	return "", false
}
