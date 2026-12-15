package ui

import (
	"log/slog"

	"github.com/EasyTidy/MeowFlix/internal/ffprobe"
)

// thin wrappers keep the existing media-info call sites unchanged while the
// shared ffprobe lookup/download lives in internal/ffprobe.
func findFFprobe() (string, error) { return ffprobe.Find() }

func EnsureFFprobe(log *slog.Logger) { ffprobe.Ensure(log) }
