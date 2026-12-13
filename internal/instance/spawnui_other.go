//go:build !windows

package instance

import "os/exec"

// SpawnUI starts the Flutter shell and returns its PID. On Unix the shell
// exits on its own once the daemon's instance record disappears; there is no
// kill-on-close job to attach it to.
func SpawnUI(exe, cfgPath, route string, dev bool) (int, error) {
	args := []string{"--config", cfgPath}
	if route != "" {
		args = append(args, "--route", route)
	}
	if dev {
		args = append(args, "--dev")
	}
	cmd := exec.Command(exe, args...)
	if err := cmd.Start(); err != nil {
		return 0, err
	}
	pid := cmd.Process.Pid
	if err := cmd.Process.Release(); err != nil {
		return 0, err
	}
	return pid, nil
}
