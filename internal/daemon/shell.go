package daemon

// Keeping the versioned Flutter shell directory in step with the daemon.

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/EasyTidy/MeowFlix/internal/install"
	"github.com/EasyTidy/MeowFlix/internal/instance"
	"github.com/EasyTidy/MeowFlix/internal/update"
)

// uiShellExecutable resolves the shell for the running build, honouring
// ui.shell. Empty means "use the embedded page" (web mode, a missing
// directory, or a development build).
//
// A missing or unparsable config leaves cfgAtomic nil, but it must not also
// hide the shell: "auto" is the default, and the shell's settings page is
// where the user fills the config in. Falling back to the embedded page here
// made a first run (no meowflix.yaml yet) open the browser even though the
// release ships the native interface.
func (d *Daemon) uiShellExecutable() string {
	if d.opts.Headless {
		return ""
	}
	shell := "auto"
	if cfg := d.cfgAtomic.Load(); cfg != nil {
		shell = cfg.UI.Shell
	}
	return instance.UIExecutable(d.executable(), shell, d.opts.Build.Version)
}

// cleanupShellDirs removes ui-*/ directories from other versions. The current
// one stays; a directory still in use fails to delete on Windows and is
// retried on the next start.
func (d *Daemon) cleanupShellDirs() {
	if n := update.PruneShellDirs(d.executable(), d.opts.Build.Version); n > 0 {
		d.log.Info("removed outdated interface directories", slog.Int("count", n))
	}
}

// maybeHealShell downloads the shell for the running version when ui.shell
// wants it but the directory is missing. This is the upgrade path from a
// release whose updater only extracted the daemon binary: the interface
// appears after this download, and until then opening the settings page falls
// back to the embedded web app.
func (d *Daemon) maybeHealShell() {
	if d.opts.Headless {
		return
	}
	cfg := d.cfgAtomic.Load()
	if cfg == nil || cfg.UI.Shell == "web" {
		return
	}
	if d.uiShellExecutable() != "" {
		return
	}
	if !update.IsReleaseVersion(d.opts.Build.Version) {
		return // a development build has no release archive to fetch
	}
	if !update.ShellDirWritable(d.executable()) {
		d.log.Debug("interface directory is not writable; browser fallback stays active")
		return
	}
	opts := d.updateOptions()
	d.safeGo("shell download", func() {
		ctx, cancel := context.WithTimeout(d.ctx, 20*time.Minute)
		defer cancel()
		if err := update.EnsureShell(ctx, opts); err != nil {
			d.log.Warn("interface download failed; the browser page remains available",
				slog.String("err", err.Error()))
			return
		}
		d.log.Info("interface downloaded", slog.String("version", d.opts.Build.Version))
	})
}

// openUIShellRoute starts the Flutter shell on route if this build has one.
// It returns false when the caller should use the embedded page instead.
func (d *Daemon) openUIShellRoute(route string) bool {
	uiExe := d.uiShellExecutable()
	if uiExe == "" {
		return false
	}
	if _, err := instance.SpawnUI(uiExe, d.opts.ConfigPath, route, install.Dev()); err != nil {
		d.log.Warn("cannot start the Flutter interface; falling back to the browser",
			slog.String("err", err.Error()))
		return false
	}
	return true
}

// OpenSettingsRoute implements ui.Backend: opens a new desktop settings
// window directly on route such as "/settings/agent". It fails when this
// build has no desktop shell so the caller can fall back to the web page.
func (d *Daemon) OpenSettingsRoute(route string) error {
	uiExe := d.uiShellExecutable()
	if uiExe == "" {
		return errors.New("ui: desktop shell is not available")
	}
	if !strings.HasPrefix(route, "/") {
		route = "/" + route
	}
	_, err := instance.SpawnUI(uiExe, d.opts.ConfigPath, route, install.Dev())
	return err
}
