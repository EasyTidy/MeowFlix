package daemon

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/EasyTidy/MeowFlix/internal/ui"
)

// describeSubtitlePath extracts language/forced hints from a subtitle file name.
func describeSubtitlePath(path string) ui.ExternalSubtitle {
	name := filepath.Base(path)
	stem := strings.TrimSuffix(name, filepath.Ext(name))
	sub := ui.ExternalSubtitle{Path: path, Title: stem}
	parts := strings.Split(stem, ".")
	if len(parts) > 1 {
		for _, tag := range parts[1:] {
			lower := strings.ToLower(strings.TrimSpace(tag))
			if lower == "" {
				continue
			}
			if lower == "forced" {
				sub.Forced = true
				continue
			}
			if lang, ok := subtitleLangTags[lower]; ok && sub.Language == "" {
				sub.Language = lang
			}
		}
	}
	return sub
}

// MountSubtitle validates an arbitrary local subtitle file, converts it to
// UTF-8 cache and returns its descriptor for the player's subtitle list.
func (d *Daemon) MountSubtitle(ctx context.Context, path string) (ui.ExternalSubtitle, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return ui.ExternalSubtitle{}, errors.New("subtitle path is required")
	}
	info, err := os.Stat(path)
	if err != nil {
		return ui.ExternalSubtitle{}, fmt.Errorf("subtitle file: %w", err)
	}
	if info.IsDir() {
		return ui.ExternalSubtitle{}, errors.New("subtitle path is a directory")
	}
	ext := strings.ToLower(filepath.Ext(path))
	if !subtitleExts[ext] {
		return ui.ExternalSubtitle{}, fmt.Errorf("unsupported subtitle format %q", ext)
	}
	cache, err := d.materializeSubtitle(path)
	if err != nil {
		return ui.ExternalSubtitle{}, err
	}
	sub := describeSubtitlePath(path)
	sub.CachePath = cache
	return sub, nil
}
