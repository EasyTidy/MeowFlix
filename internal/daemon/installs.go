package daemon

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/EasyTidy/MeowFlix/internal/i18n"
	"github.com/EasyTidy/MeowFlix/internal/install"
	"github.com/EasyTidy/MeowFlix/internal/tray"
)

// Start-method management for the settings page (Windows only).

func (d *Daemon) installOptions() install.Options {
	exe, _ := os.Executable()
	return install.Options{
		Exe:       exe,
		Config:    d.opts.ConfigPath,
		AsService: d.opts.Mode == ModeService,
		Icon:      tray.Icon(d.iconStyleLocked()),
	}
}

func (d *Daemon) iconStyleLocked() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.iconStyle()
}

// InstallStatus implements ui.Backend.
func (d *Daemon) InstallStatus() install.Status {
	st := install.Get(d.installOptions())
	return st
}

// IsService reports whether this process is the Windows service.
func (d *Daemon) IsService() bool { return d.opts.Mode == ModeService }

// InstallAction implements ui.Backend: it returns a message in lang.
func (d *Daemon) InstallAction(ctx context.Context, action, lang string) (string, error) {
	msg, err := d.installAction(ctx, action)
	if err != nil {
		return "", errors.New(i18n.ErrorIn(err, lang))
	}
	return msg.In(lang), nil
}

// joinMsg concatenates sentences, each translated when rendered.
func joinMsg(parts []i18n.Key) i18n.Msg {
	format := strings.Repeat("%s", len(parts))
	args := make([]any, len(parts))
	for i, p := range parts {
		args[i] = i18n.M(p)
	}
	return i18n.M(i18n.Key(format), args...)
}

func (d *Daemon) installAction(ctx context.Context, action string) (i18n.Msg, error) {
	o := d.installOptions()
	st := install.Get(o)
	if !st.Supported {
		return i18n.Msg{}, install.ErrUnsupported
	}
	d.log.Info("start-method action", slog.String("action", action))
	switch action {
	case "autostart-install":
		if st.Service.Installed {
			return i18n.Msg{}, i18n.Errorf(i18n.KeyStartServiceBothInstalled)
		}
		if err := install.InstallAutostart(o); err != nil {
			return i18n.Msg{}, err
		}
		return i18n.M(i18n.KeyStartAutostartAdded), nil
	case "autostart-uninstall":
		if err := install.UninstallAutostart(o); err != nil {
			return i18n.Msg{}, err
		}
		return i18n.M(i18n.KeyStartAutostartRemoved), nil
	case "shortcut-create":
		if err := install.CreateShortcut(o); err != nil {
			return i18n.Msg{}, err
		}
		return i18n.M(i18n.KeyStartShortcutCreated), nil
	case "shortcut-remove":
		if err := install.RemoveShortcut(o); err != nil {
			return i18n.Msg{}, err
		}
		return i18n.M(i18n.KeyStartShortcutDeleted), nil
	case "service-install", "service-start":
		return d.handOverToService(o, st, action == "service-install")
	case "service-stop", "service-uninstall":
		return d.stopService(o, action == "service-uninstall")
	}
	return i18n.Msg{}, fmt.Errorf("unknown action %q", action)
}

// handOverToService installs and/or starts the service, then stops this
// console instance so the service (which waits for it) takes over, and
// reopens the settings page once the service is up.
func (d *Daemon) handOverToService(o install.Options, st install.Status, installIt bool) (i18n.Msg, error) {
	if d.IsService() {
		return i18n.Msg{}, i18n.Errorf(i18n.KeyStartServiceAlreadyRunning)
	}
	if installIt && st.Service.Installed {
		return i18n.Msg{}, i18n.Errorf(i18n.KeyStartServiceAlreadyInstalled)
	}
	if !installIt && !st.Service.Installed {
		return i18n.Msg{}, i18n.Errorf(i18n.KeyStartServiceNotInstalled)
	}
	steps := "start"
	if installIt {
		steps = "install,start"
	}
	if err := install.RunElevated(o.Exe, []string{"-service", steps, "-config", o.Config}); err != nil {
		if errors.Is(err, install.ErrCancelled) {
			return i18n.Msg{}, i18n.Errorf(i18n.KeyStartCancelledAdminStart)
		}
		return i18n.Msg{}, err
	}
	parts := []i18n.Key{i18n.KeyStartServiceStarted}
	if installIt {
		parts[0] = i18n.KeyStartServiceInstalledStarted
	}
	if st.Autostart.Installed && st.Autostart.PointsHere {
		if err := install.UninstallAutostart(o); err == nil {
			parts = append(parts, i18n.KeyStartAutostartRemovedForService)
		}
	}
	// Hand over: the service waits until this process exits.
	if err := install.SpawnDetached(o.Exe, "-settings", "-config", o.Config, "-after", strconv.Itoa(os.Getpid())); err != nil {
		d.log.Warn("cannot schedule reopening the settings page", slog.String("err", err.Error()))
	}
	go func() {
		time.Sleep(time.Second) // let the HTTP response go out first
		d.log.Info("handing over to the Windows service")
		d.Quit()
	}()
	parts = append(parts, i18n.KeyStartExitingForService)
	return joinMsg(parts), nil
}

// stopService stops (and optionally uninstalls) the service. From inside the
// service this stops ourselves, so it runs after the response is sent.
func (d *Daemon) stopService(o install.Options, uninstallIt bool) (i18n.Msg, error) {
	if d.IsService() {
		go func() {
			time.Sleep(time.Second)
			var err error
			if uninstallIt {
				err = install.UninstallService()
			} else {
				err = install.StopService()
			}
			if err != nil {
				d.log.Error("service control failed", slog.String("err", err.Error()))
			}
		}()
		if uninstallIt {
			return i18n.M(i18n.KeyStartUninstalling), nil
		}
		return i18n.M(i18n.KeyStartStopping), nil
	}
	steps := "stop"
	if uninstallIt {
		steps = "uninstall"
	}
	if err := install.RunElevated(o.Exe, []string{"-service", steps, "-config", o.Config}); err != nil {
		if errors.Is(err, install.ErrCancelled) {
			return i18n.Msg{}, i18n.Errorf(i18n.KeyStartCancelledAdmin)
		}
		return i18n.Msg{}, err
	}
	if uninstallIt {
		return i18n.M(i18n.KeyStartServiceUninstalled), nil
	}
	return i18n.M(i18n.KeyStartServiceStopped), nil
}
