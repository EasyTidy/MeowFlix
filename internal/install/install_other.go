//go:build !windows

package install

import (
	"os"
	"path/filepath"
)

// LocalDataDir is the per-user folder for the downloaded ffprobe. Windows uses
// %LOCALAPPDATA%; the other platforms follow the OS config directory.
func LocalDataDir() (string, error) {
	if base := os.Getenv("LOCALAPPDATA"); base != "" {
		return filepath.Join(base, currentName()), nil
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, currentName()), nil
}

// MigrateLegacy moves the pre-rename data folder when it is safe to do so.
func MigrateLegacy(string, string) error {
	// A dev build has its own identity and must never touch the release data.
	if Dev() {
		return nil
	}
	current, err := LocalDataDir()
	if err != nil {
		return err
	}
	base := filepath.Dir(current)
	return migrateDir(filepath.Join(base, LegacyAppName), current)
}

// Get reports Supported=false outside Windows.
func Get(o Options) Status { return Status{Exe: o.Exe, Config: o.Config} }

func InstallAutostart(Options) error       { return ErrUnsupported }
func UninstallAutostart(Options) error     { return ErrUnsupported }
func CreateShortcut(Options) error         { return ErrUnsupported }
func RemoveShortcut(Options) error         { return ErrUnsupported }
func InstallService(string, string) error  { return ErrUnsupported }
func UninstallService() error              { return ErrUnsupported }
func StartService() error                  { return ErrUnsupported }
func StopService() error                   { return ErrUnsupported }
func RunElevated(string, []string) error   { return ErrUnsupported }
func ServiceState() (string, string, bool) { return "", "", false }

// SpawnDetached is unsupported outside Windows.
func SpawnDetached(string, ...string) error { return ErrUnsupported }
