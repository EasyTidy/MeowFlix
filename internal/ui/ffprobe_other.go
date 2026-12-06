//go:build !windows

package ui

import (
	"context"
	"errors"
)

func downloadFFprobePlatform(context.Context) (string, error) {
	return "", errors.New("automatic ffprobe download is only supported on Windows")
}
