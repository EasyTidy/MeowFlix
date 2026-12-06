//go:build windows

package ui

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// downloadFFprobePlatform downloads and verifies the pinned archive, extracts
// it, and installs ffprobe.exe under %LOCALAPPDATA%\MeowFlixEmby\ffprobe.
func downloadFFprobePlatform(ctx context.Context) (string, error) {
	dst := managedFFprobePath()
	if dst == "" {
		return "", errors.New("no application data directory")
	}
	archive, err := fetchAndVerify(ctx, ffprobeURL, ffprobeSHA256)
	if err != nil {
		return "", err
	}
	defer os.Remove(archive)
	tmp, err := os.MkdirTemp("", "meowflix-ffprobe-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)
	if err := extract7z(ctx, archive, tmp); err != nil {
		return "", err
	}
	var found string
	_ = filepath.WalkDir(tmp, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if strings.EqualFold(d.Name(), "ffprobe.exe") && found == "" {
			found = p
		}
		return nil
	})
	if found == "" {
		return "", errors.New("ffprobe.exe not found in archive")
	}
	if err := copyFile(found, dst); err != nil {
		return "", err
	}
	return dst, nil
}

// extract7z uses 7z when available, else the bsdtar shipped with Windows.
func extract7z(ctx context.Context, archive, dir string) error {
	if p, err := exec.LookPath("7z"); err == nil {
		cmd := exec.CommandContext(ctx, p, "x", "-y", "-o"+dir, archive)
		hideWindow(cmd)
		if out, err := cmd.CombinedOutput(); err != nil {
			return errors.New("7z: " + strings.TrimSpace(string(out)))
		}
		return nil
	}
	tar := filepath.Join(os.Getenv("SystemRoot"), "System32", "tar.exe")
	if _, err := os.Stat(tar); err != nil {
		if p, err := exec.LookPath("tar"); err == nil {
			tar = p
		} else {
			return errors.New("no 7z or tar available to extract ffprobe")
		}
	}
	cmd := exec.CommandContext(ctx, tar, "-xf", archive, "-C", dir)
	hideWindow(cmd)
	if out, err := cmd.CombinedOutput(); err != nil {
		return errors.New("tar: " + strings.TrimSpace(string(out)))
	}
	return nil
}
