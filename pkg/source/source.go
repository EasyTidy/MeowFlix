// Package source provides a read-only VFS abstraction over local and remote
// media sources, plus a signed Stream Bridge for playback.
package source

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
)

type Entry struct {
	Path    string `json:"path"`
	Name    string `json:"name"`
	IsDir   bool   `json:"is_dir"`
	Size    int64  `json:"size"`
	ModTime int64  `json:"mod_time"`
}

type Source interface {
	Type() string
	Test(ctx context.Context) error
	Stat(ctx context.Context, path string) (Entry, error)
	ReadDir(ctx context.Context, path string) ([]Entry, error)
	OpenRange(ctx context.Context, path string, offset, length int64) (io.ReadCloser, int64, error)
	ReadFile(ctx context.Context, path string, maxBytes int64) ([]byte, error)
}

type Config struct {
	Kind          string            `json:"kind"`
	Root          string            `json:"root"`
	URL           string            `json:"url"`
	Username      string            `json:"username"`
	Password      string            `json:"password"`
	Token         string            `json:"token"`
	SkipTLSVerify bool              `json:"skip_tls_verify"`
	Headers       map[string]string `json:"headers"`
}

// CleanPath normalizes a source path and rejects traversal outside the root.
func CleanPath(p string) (string, error) {
	p = strings.ReplaceAll(strings.TrimSpace(p), "\\", "/")
	if p == "" {
		return "/", nil
	}
	if strings.ContainsRune(p, 0) {
		return "", errors.New("source: invalid path")
	}
	parts := strings.Split(p, "/")
	clean := make([]string, 0, len(parts))
	for _, part := range parts {
		if part == "" || part == "." {
			continue
		}
		if part == ".." {
			return "", errors.New("source: path escapes root")
		}
		clean = append(clean, part)
	}
	return "/" + strings.Join(clean, "/"), nil
}

func New(cfg Config) (Source, error) {
	switch strings.ToLower(cfg.Kind) {
	case "local":
		if strings.TrimSpace(cfg.Root) == "" {
			return nil, errors.New("source: local root is required")
		}
		return &Local{Root: cfg.Root}, nil
	case "webdav", "rclone":
		if strings.TrimSpace(cfg.URL) == "" {
			return nil, errors.New("source: webdav url is required")
		}
		return NewWebDAV(cfg), nil
	case "openlist":
		if strings.TrimSpace(cfg.URL) == "" {
			return nil, errors.New("source: openlist url is required")
		}
		return NewOpenList(cfg), nil
	case "smb":
		return NewSMB(cfg)
	default:
		return nil, fmt.Errorf("source: unsupported kind %q", cfg.Kind)
	}
}

func formatTime(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.Unix()
}
