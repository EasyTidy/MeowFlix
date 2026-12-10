package daemon

// Keeping the versioned Flutter shell directory in step with the daemon.

import (
	"context"
	"log/slog"
	"time"

	"github.com/EasyTidy/MeowFlix/internal/instance"
	"github.com/EasyTidy/MeowFlix/internal/update"
)

// uiShellExecutable resolves the shell for the running build, honouring
// ui.shell. Empty means "use the embedded page" (web mode, a missing
// directory, or a development build).
func (d *Daemon) uiShellExecutable() string {
	cfg := d.cfgAtomic.Load()
	if cfg == nil {
		return ""
	}
	return instance.UIExecutable(d.executable(), cfg.UI.Shell, d.opts.Build.Version)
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

// openUIShell starts the Flutter shell if this build has one. It returns false
// when the caller should use the embedded page instead.
func (d *Daemon) openUIShell() bool {
	uiExe := d.uiShellExecutable()
	if uiExe == "" {
		return false
	}
	if _, err := instance.SpawnUI(uiExe, d.opts.ConfigPath, "/settings"); err != nil {
		d.log.Warn("cannot start the Flutter interface; falling back to the browser",
			slog.String("err", err.Error()))
		return false
	}
	return true
}
