// Package install manages how MeowFlix is started on Windows: the
// per-user login autostart entry, the Windows service and a desktop
// shortcut. It is the settings-page counterpart of the scripts in
// deploy/windows and writes the same registry value and launcher, so the
// two can be mixed.
package install

import (
	"errors"
	"os"
)

// migrateDir renames old to current when current does not exist yet. Used by
// the rename migration on every platform.
func migrateDir(old, current string) error {
	if old == "" || current == "" || old == current {
		return nil
	}
	if _, err := os.Stat(old); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if _, err := os.Stat(current); err == nil {
		return nil // the new folder already exists; leave the old one untouched
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return os.Rename(old, current)
}

// ErrUnsupported is returned on platforms other than Windows.
var ErrUnsupported = errors.New("install: only supported on Windows")

// ErrCancelled means the user declined the UAC prompt.
var ErrCancelled = errors.New("install: administrator permission was declined")

// AppName is the product name used for the install folder, shortcuts, the
// per-user Run value, the local data folder and the Windows service.
const AppName = "MeowFlix"

// DevAppName is the separate identity of a local development build. Every
// start method, registry value and data folder uses it, so running a dev
// binary cannot replace the installed release's entries.
const DevAppName = "MeowFlixDev"

// LegacyAppName is the pre-rename name. Existing installs are migrated: data
// folders are moved, autostart entries rewritten, and the old service is still
// recognized so it can be uninstalled before the new one is installed.
const LegacyAppName = "MeowFlixEmby"

// ServiceName is the Windows service name of a release build (matches
// cmd/meowflix). Use ServiceNameForBuild for the running build.
const ServiceName = AppName

// LegacyServiceName is the old service name, kept for migration.
const LegacyServiceName = LegacyAppName

var devMode bool

// SetDev switches this process to the isolated development identity. Call it
// once, before any install/status/local-data function.
func SetDev(on bool) { devMode = on }

// Dev reports whether this process runs with the development identity.
func Dev() bool { return devMode }

// currentName is the identity used by start methods and the local data folder.
func currentName() string {
	if devMode {
		return DevAppName
	}
	return AppName
}

// ServiceNameForBuild is the service name the running build owns.
func ServiceNameForBuild() string { return currentName() }

// Status describes every start method.
type Status struct {
	Supported bool   `json:"supported"`
	Dev       bool   `json:"dev,omitempty"`
	Exe       string `json:"exe"`
	Config    string `json:"config"`
	Elevated  bool   `json:"elevated"`

	Autostart struct {
		Installed  bool   `json:"installed"`
		Command    string `json:"command,omitempty"`
		PointsHere bool   `json:"points_here"` // starts this exe with this config
	} `json:"autostart"`

	Service struct {
		Installed  bool   `json:"installed"`
		State      string `json:"state,omitempty"` // running | stopped | start-pending | ...
		Command    string `json:"command,omitempty"`
		PointsHere bool   `json:"points_here"`
	} `json:"service"`

	Shortcut struct {
		Exists bool   `json:"exists"`
		Path   string `json:"path"`
	} `json:"shortcut"`
}

// Options identifies the installation being managed.
type Options struct {
	Exe    string // absolute meowflix.exe path
	Config string // absolute config path
	// AsService is true when the calling process is the Windows service: it
	// runs as SYSTEM, so per-user locations (HKCU, the user's desktop) are
	// not the logged-in user's. The shortcut then goes to the public desktop.
	AsService bool
	// Icon is ICO data for the desktop shortcut (optional).
	Icon []byte
}
