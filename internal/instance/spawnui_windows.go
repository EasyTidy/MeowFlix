//go:build windows

package instance

import (
	"os/exec"
	"syscall"

	"golang.org/x/sys/windows"
)

// SpawnUI starts the Flutter shell and returns its PID. The child joins the
// per-config kill-on-close job, so quitting the daemon closes every window.
//
// CREATE_NO_WINDOW keeps a console from flashing; the shell is a GUI process
// and draws its own window. HideWindow must stay false for the same reason as
// SpawnWindow: SW_HIDE would suppress the first ShowWindow.
func SpawnUI(exe, cfgPath, route string, dev bool) (int, error) {
	args := []string{"--config", cfgPath}
	if route != "" {
		args = append(args, "--route", route)
	}
	if dev {
		args = append(args, "--dev")
	}
	cmd := exec.Command(exe, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW | windows.CREATE_NEW_PROCESS_GROUP}
	if err := cmd.Start(); err != nil {
		return 0, err
	}
	pid := cmd.Process.Pid
	if err := cmd.Process.Release(); err != nil {
		return 0, err
	}
	assignToWindowJob(pid, WindowJobName(cfgPath))
	return pid, nil
}
