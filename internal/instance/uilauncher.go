package instance

// Locating the Flutter desktop shell.
//
// The shell ships in a directory named after the daemon version (ui-<tag>/)
// next to the executable, or in the system install location. The directory is
// versioned so a running shell never blocks an in-place upgrade; the daemon
// only ever launches the directory that matches its own version.

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// ShellDirName is the versioned directory name that holds one build's shell.
func ShellDirName(version string) string { return "ui-" + version }

// validShellVersion rejects strings that would escape the install directory
// when used as a file name.
func validShellVersion(version string) bool {
	return version != "" && !strings.ContainsAny(version, `/\`) && version != "." && version != ".."
}

// UIExecutable returns the shell executable for this build when ui.shell
// allows it and a matching ui-<version>/ directory exists.
//
// shell values: "web" never uses the shell; "auto" and "" use it when it is
// installed; "flutter" requires it but still falls back to the browser when it
// is missing (the caller decides the fallback).
func UIExecutable(exePath, shell, version string) string {
	if shell == "web" || !validShellVersion(version) {
		return ""
	}
	dirs := []string{}
	if exePath != "" {
		dirs = append(dirs, filepath.Dir(exePath))
	}
	dirs = append(dirs, systemShellDirs()...)
	for _, dir := range dirs {
		if p, ok := shellExecutableIn(filepath.Join(dir, ShellDirName(version))); ok {
			return p
		}
	}
	return ""
}

// systemShellDirs are the system-wide install locations from the migration
// plan (6.1): Linux /usr/lib/meowflix, macOS /usr/local/lib/meowflix.
func systemShellDirs() []string {
	switch runtime.GOOS {
	case "linux":
		return []string{"/usr/lib/meowflix"}
	case "darwin":
		return []string{"/usr/local/lib/meowflix"}
	}
	return nil
}

// shellExecutableIn finds the shell binary inside dir.
func shellExecutableIn(dir string) (string, bool) {
	for _, rel := range shellExecutablePaths() {
		p := filepath.Join(dir, rel)
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
			return p, true
		}
	}
	return "", false
}

func shellExecutablePaths() []string {
	switch runtime.GOOS {
	case "windows":
		return []string{"meowflix_ui.exe"}
	case "darwin":
		// Flutter names the bundle after PRODUCT_NAME (app/macos/Runner/
		// Configs/AppInfo.xcconfig), with the binary inside Contents/MacOS.
		return []string{
			filepath.Join("meowflix_ui.app", "Contents", "MacOS", "meowflix_ui"),
			"meowflix_ui",
		}
	}
	return []string{"meowflix_ui"}
}
