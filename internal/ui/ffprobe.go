package ui

// ffprobe is an optional helper used to list audio tracks on the detail page.
// When it is not on PATH, the daemon downloads a pinned third-party build on
// first use (the installer shows the third-party licence page). The download
// is verified against the SHA-256 published by the build provider.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

// Pinned FFmpeg/ffprobe build (gyan.dev, essentials, GPLv3). The SHA-256 is
// the value published next to the archive by the provider.
const (
	ffprobeURL    = "https://www.gyan.dev/ffmpeg/builds/packages/ffmpeg-2026-11-30-git-b26a28e9f1-essentials_build.7z"
	ffprobeSHA256 = "6c703ae83d8283ac7a29f31a2f1904787e0a885db7e6acf789523becb4f9c333"
	ffprobeBuild  = "FFmpeg 2026-11-30 git-b26a28e9f1 (gyan.dev essentials, GPLv3)"
)

var (
	ffprobeMu       sync.Mutex
	ffprobeBusy     bool
	ffprobeLastTry  time.Time
	ffprobeCooldown = 10 * time.Minute
)

// managedFFprobeDir is where a downloaded ffprobe lives; kept out of the
// install directory so an update or uninstall never touches it unexpectedly.
func managedFFprobeDir() string {
	base := os.Getenv("LOCALAPPDATA")
	if base == "" {
		base, _ = os.UserConfigDir()
	}
	if base == "" {
		return ""
	}
	return filepath.Join(base, "MeowFlixEmby", "ffprobe")
}

func managedFFprobePath() string {
	dir := managedFFprobeDir()
	if dir == "" {
		return ""
	}
	name := "ffprobe"
	if runtime.GOOS == "windows" {
		name = "ffprobe.exe"
	}
	return filepath.Join(dir, name)
}

// findFFprobe resolves, in order: an explicit override, a downloaded copy,
// then PATH. MEOWFLIX_FFPROBE lets a user point at their own build.
func findFFprobe() (string, error) {
	if p := strings.TrimSpace(os.Getenv("MEOWFLIX_FFPROBE")); p != "" {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p, nil
		}
	}
	if p := managedFFprobePath(); p != "" {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p, nil
		}
	}
	return exec.LookPath("ffprobe")
}

// EnsureFFprobe downloads the pinned build once when ffprobe is missing. It is
// safe to call from a background goroutine; a failure only hides the audio
// selector.
func EnsureFFprobe(log *slog.Logger) {
	ffprobeMu.Lock()
	if ffprobeBusy {
		ffprobeMu.Unlock()
		return
	}
	if _, err := findFFprobe(); err == nil {
		ffprobeMu.Unlock()
		return
	}
	if runtime.GOOS != "windows" {
		ffprobeMu.Unlock()
		return // the pinned archive is a Windows build
	}
	// A failed download used to be final for the whole process run; retry
	// after a cooldown instead of disabling the audio selector until restart.
	if time.Since(ffprobeLastTry) < ffprobeCooldown {
		ffprobeMu.Unlock()
		return
	}
	ffprobeBusy = true
	ffprobeLastTry = time.Now()
	ffprobeMu.Unlock()
	defer func() {
		ffprobeMu.Lock()
		ffprobeBusy = false
		ffprobeMu.Unlock()
	}()

	if log == nil {
		log = slog.Default()
	}
	log.Info("ffprobe not found; downloading pinned build", slog.String("build", ffprobeBuild))
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	path, err := downloadFFprobe(ctx)
	if err != nil {
		log.Warn("ffprobe download failed", slog.String("err", err.Error()))
		return
	}
	log.Info("ffprobe ready", slog.String("path", path), slog.String("build", ffprobeBuild))
}

// downloadFFprobe is implemented per OS; the pinned archive is Windows-only.
func downloadFFprobe(ctx context.Context) (string, error) {
	return downloadFFprobePlatform(ctx)
}

// fetchAndVerify downloads url, checks its SHA-256 and returns the temp path.
func fetchAndVerify(ctx context.Context, url, want string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "MeowFlix")
	resp, err := (&http.Client{}).Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("download: HTTP %d", resp.StatusCode)
	}
	f, err := os.CreateTemp("", "meowflix-ffprobe-*.7z")
	if err != nil {
		return "", err
	}
	name := f.Name()
	h := sha256.New()
	_, copyErr := io.Copy(io.MultiWriter(f, h), resp.Body)
	closeErr := f.Close()
	if copyErr != nil || closeErr != nil {
		os.Remove(name)
		return "", errors.Join(copyErr, closeErr)
	}
	sum := hex.EncodeToString(h.Sum(nil))
	if !strings.EqualFold(sum, want) {
		os.Remove(name)
		return "", fmt.Errorf("download: sha256 mismatch (got %s)", sum)
	}
	return name, nil
}

// copyFile writes src to dst atomically.
func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	tmp := dst + ".tmp"
	out, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, dst)
}
