//go:build !windows

package ffprobe

import (
	"context"
	"errors"
	"os/exec"
)

func hideWindow(*exec.Cmd) {}

func downloadFFprobePlatform(context.Context) (string, error) {
	return "", errors.New("automatic ffprobe download is only supported on Windows")
}
