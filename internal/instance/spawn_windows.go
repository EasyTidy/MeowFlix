//go:build windows

package instance

import (
	"os/exec"
	"syscall"

	"golang.org/x/sys/windows"
)

// SpawnWindow starts `exe -window -config cfgPath` without a console and
// returns the child PID. The caller can put it into a kill-on-close job.
//
// HideWindow must stay false: it sets STARTUPINFO.wShowWindow = SW_HIDE,
// which Windows applies to the process's first ShowWindow call and would
// leave the settings window hidden. CREATE_NO_WINDOW already keeps the
// console from appearing.
func SpawnWindow(exe, cfgPath string) (int, error) {
	cmd := exec.Command(exe, "-window", "-config", cfgPath)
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
