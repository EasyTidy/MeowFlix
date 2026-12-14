//go:build windows

package install

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

const (
	serviceDisplay = "MeowFlix Cast Daemon"
	serviceDesc    = "Casts Emby/Jellyfin web playback to a local player and reports progress back."
)

// serviceNames lists the names this build may manage. A dev build owns only
// MeowFlixDev; a release build also recognizes the pre-rename service so it
// can be uninstalled during migration.
func serviceNames() []string {
	if Dev() {
		return []string{currentName()}
	}
	return []string{ServiceName, LegacyServiceName}
}

// InstallService registers exe as an auto-start service running with the
// absolute config path (the SCM starts services in C:\Windows\System32).
// Needs administrator rights.
func InstallService(exe, cfg string) error {
	exe, cfg = absPath(exe), absPath(cfg)
	m, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("connect service manager: %w", err)
	}
	defer m.Disconnect()

	svcName := currentName()
	if s, oerr := m.OpenService(svcName); oerr == nil {
		s.Close()
		return fmt.Errorf("service %q already installed", svcName)
	}
	// A pre-rename service would keep the old binary (and the old executable
	// path) alive. Installation runs elevated, so replace it here. A dev build
	// must not touch the release's service.
	if !Dev() {
		if s, oerr := m.OpenService(LegacyServiceName); oerr == nil {
			_ = stopAndWait(s, 15*time.Second)
			derr := s.Delete()
			s.Close()
			if derr != nil && !errors.Is(derr, windows.ERROR_SERVICE_MARKED_FOR_DELETE) {
				return fmt.Errorf("remove legacy service %q: %w", LegacyServiceName, derr)
			}
		}
	}
	// Run as the per-service virtual account, not LocalSystem. The binary and
	// config live in a user-writable folder, and the config names the player
	// executables to launch: under LocalSystem that was a one-step escalation
	// to SYSTEM for any process of the same user.
	account := `NT SERVICE\` + svcName
	s, err := m.CreateService(svcName, exe, mgr.Config{
		DisplayName:      serviceDisplay,
		Description:      serviceDesc,
		StartType:        mgr.StartAutomatic,
		ErrorControl:     mgr.ErrorNormal,
		ServiceStartName: account,
	}, "-service", "run", "-config", cfg)
	if err != nil {
		return fmt.Errorf("create service: %w", err)
	}
	defer s.Close()
	// The virtual account has a write-restricted token; grant it the two
	// directories it must touch (the binary and the config/database/log).
	for _, dir := range []string{filepath.Dir(exe), filepath.Dir(cfg)} {
		grantDir(dir, account)
	}

	// Auto-restart on failure: 5s, 5s, then every 30s; reset window 1 day.
	// The updater relies on this to come back on the new binary.
	if rerr := s.SetRecoveryActions([]mgr.RecoveryAction{
		{Type: mgr.ServiceRestart, Delay: 5 * time.Second},
		{Type: mgr.ServiceRestart, Delay: 5 * time.Second},
		{Type: mgr.ServiceRestart, Delay: 30 * time.Second},
	}, uint32((24 * time.Hour).Seconds())); rerr != nil {
		fmt.Fprintf(os.Stderr, "warning: set recovery actions: %v\n", rerr)
	}
	return nil
}

// UninstallService stops the service (waiting up to 15s) and deletes it.
// Needs administrator rights.
func UninstallService() error {
	m, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("connect service manager: %w", err)
	}
	defer m.Disconnect()
	removed := false
	for _, name := range serviceNames() {
		s, err := m.OpenService(name)
		if err != nil {
			if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
				continue
			}
			return fmt.Errorf("open service %q: %w", name, err)
		}
		// Mark for deletion first: it completes as soon as the service stops.
		derr := s.Delete()
		if st, qerr := s.Query(); qerr == nil && st.State != svc.Stopped {
			_ = stopAndWait(s, 15*time.Second)
		}
		s.Close()
		if derr != nil && !errors.Is(derr, windows.ERROR_SERVICE_MARKED_FOR_DELETE) {
			return fmt.Errorf("delete service %q: %w", name, derr)
		}
		removed = true
	}
	if !removed {
		return fmt.Errorf("service %q not installed", currentName())
	}
	return nil
}

// StartService starts the installed service.
func StartService() error {
	return withService(func(s *mgr.Service) error {
		if err := s.Start(); err != nil {
			return fmt.Errorf("start service: %w", err)
		}
		return nil
	})
}

// StopService stops the service and waits up to 15s.
func StopService() error {
	return withService(func(s *mgr.Service) error { return stopAndWait(s, 15*time.Second) })
}

// ServiceState returns the service state ("" and false when not installed).
// Needs no administrator rights.
func ServiceState() (state, command string, installed bool) {
	_ = queryService(func(s *mgr.Service) error {
		installed = true
		if st, err := s.Query(); err == nil {
			state = StateString(st.State)
		}
		if c, err := s.Config(); err == nil {
			command = c.BinaryPathName
		}
		return nil
	})
	return state, command, installed
}

func withService(fn func(*mgr.Service) error) error {
	m, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("connect service manager: %w", err)
	}
	defer m.Disconnect()
	for _, name := range serviceNames() {
		s, err := m.OpenService(name)
		if err != nil {
			if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
				continue
			}
			return fmt.Errorf("open service %q: %w", name, err)
		}
		defer s.Close()
		return fn(s)
	}
	return fmt.Errorf("service %q not installed", currentName())
}

// queryService opens the service with read-only rights, which (unlike
// mgr.Connect's full access) works without elevation. The pre-rename service
// is checked second so the UI can still uninstall it.
func queryService(fn func(*mgr.Service) error) error {
	h, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		return err
	}
	defer windows.CloseServiceHandle(h)
	var last error = windows.ERROR_SERVICE_DOES_NOT_EXIST
	for _, name := range serviceNames() {
		ptr, _ := windows.UTF16PtrFromString(name)
		sh, err := windows.OpenService(h, ptr, windows.SERVICE_QUERY_STATUS|windows.SERVICE_QUERY_CONFIG)
		if err != nil {
			last = err
			continue
		}
		s := &mgr.Service{Name: name, Handle: sh}
		err = fn(s)
		s.Close()
		return err
	}
	return last
}

// ServiceNameForRun decides which name svc.Run should register under. An
// in-place update can leave the pre-rename service pointing at the new binary;
// without this fallback SCM would start it as MeowFlixEmby and svc.Run would
// fail to match the dispatcher.
func ServiceNameForRun() string {
	h, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		return currentName()
	}
	defer windows.CloseServiceHandle(h)
	for _, name := range serviceNames() {
		ptr, _ := windows.UTF16PtrFromString(name)
		sh, err := windows.OpenService(h, ptr, windows.SERVICE_QUERY_STATUS)
		if err == nil {
			windows.CloseServiceHandle(sh)
			return name
		}
	}
	return currentName()
}

func stopAndWait(s *mgr.Service, timeout time.Duration) error {
	status, err := s.Control(svc.Stop)
	if err != nil {
		if errors.Is(err, windows.ERROR_SERVICE_NOT_ACTIVE) {
			return nil
		}
		return fmt.Errorf("stop service: %w", err)
	}
	deadline := time.Now().Add(timeout)
	for status.State != svc.Stopped {
		if time.Now().After(deadline) {
			return errors.New("timed out waiting for the service to stop")
		}
		time.Sleep(300 * time.Millisecond)
		if status, err = s.Query(); err != nil {
			return fmt.Errorf("query service: %w", err)
		}
	}
	return nil
}

// StateString names a service state.
func StateString(s svc.State) string {
	switch s {
	case svc.Stopped:
		return "stopped"
	case svc.StartPending:
		return "start-pending"
	case svc.StopPending:
		return "stop-pending"
	case svc.Running:
		return "running"
	case svc.ContinuePending:
		return "continue-pending"
	case svc.PausePending:
		return "pause-pending"
	case svc.Paused:
		return "paused"
	default:
		return fmt.Sprintf("unknown(%d)", s)
	}
}

// grantDir gives a service account modify rights on dir (recursively). icacls
// is used because building the ACL for a virtual service SID by hand is far
// more code; a failure only warns, since the service keeps the old
// permissions if the grant does not apply.
func grantDir(dir, account string) {
	if dir == "" || dir == "." {
		return
	}
	c := exec.Command("icacls", dir, "/grant", account+":(OI)(CI)M", "/T", "/C", "/Q")
	if out, err := c.CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr, "warning: cannot grant %s access to %s: %v (%s)\n", account, dir, err, out)
	}
}

func absPath(p string) string {
	if a, err := filepath.Abs(p); err == nil {
		return a
	}
	return p
}
