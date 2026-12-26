package daemon

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/EasyTidy/MeowFlix/internal/config"
	"github.com/EasyTidy/MeowFlix/internal/uidir"
)

// uiShellForTest lays out <tmp>/ui-<version>/ beside a dummy daemon
// executable and returns a Daemon whose exe and version point at them.
func uiShellForTest(t *testing.T, version string) (*Daemon, string) {
	t.Helper()
	dir := t.TempDir()
	exe := filepath.Join(dir, "meowflix.exe")
	uiDir := filepath.Join(dir, uidir.DirName(version))
	if err := os.MkdirAll(uiDir, 0o755); err != nil {
		t.Fatal(err)
	}
	uiExe := filepath.Join(uiDir, uidir.ExecutablePaths()[0])
	if err := os.WriteFile(uiExe, []byte("ui"), 0o755); err != nil {
		t.Fatal(err)
	}
	d := New(Options{
		ConfigPath: filepath.Join(dir, "meowflix.yaml"),
		Build:      BuildInfo{Version: version},
	})
	d.exeOnce.Do(func() { d.exePath = exe })
	return d, uiExe
}

// A config that failed to load must not hide the native shell: "auto" is the
// default, and the shell is how the user fills in the missing config.
func TestUIShellExecutableWithoutConfigDefaultsToAuto(t *testing.T) {
	version := "v1.7.0.20261213"
	d, want := uiShellForTest(t, version)
	if got := d.uiShellExecutable(); got != want {
		t.Fatalf("uiShellExecutable() = %q, want %q", got, want)
	}
}

func TestHeadlessBuildHasNoShell(t *testing.T) {
	version := "v1.7.0.20261213"
	d, _ := uiShellForTest(t, version)
	d.opts.Headless = true
	cfg := config.Default()
	cfg.UI.Shell = "auto"
	d.cfgAtomic.Store(cfg)
	if got := d.uiShellExecutable(); got != "" {
		t.Fatalf("headless build resolved shell %q", got)
	}
}

// ui.shell: web still wins when the config loads.
func TestUIShellExecutableHonoursWeb(t *testing.T) {
	version := "v1.7.0.20261213"
	d, _ := uiShellForTest(t, version)
	cfg := config.Default()
	cfg.UI.Shell = "web"
	d.cfgAtomic.Store(cfg)
	if got := d.uiShellExecutable(); got != "" {
		t.Fatalf("ui.shell: web returned %q", got)
	}
}
