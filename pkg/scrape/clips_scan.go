package scrape

import (
	"context"
	"io/fs"
	"os"
	spath "path"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type scanDirJob struct {
	path   string
	extras bool
}

// ClipDurationProbe probes a local clip's duration in seconds. The daemon
// wires it to ffprobe; nil (or failures) leaves durations at 0 without
// blocking the scan.
var ClipDurationProbe func(ctx context.Context, path string) int

func probeClipDuration(path string) int {
	if ClipDurationProbe == nil || path == "" {
		return 0
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	return ClipDurationProbe(ctx, path)
}

// IsExtrasDir reports whether name is one of the extras directory names whose
// videos are collected as cinema clips rather than ignored.
func IsExtrasDir(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "trailers", "trailer", "extras", "extra", "featurettes", "featurette", "behind the scenes":
		return true
	}
	return false
}

func clipTokens(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r >= 0x4e00 && r <= 0x9fff)
	})
}

func containsToken(tokens []string, vals ...string) bool {
	for _, t := range tokens {
		for _, v := range vals {
			if t == v {
				return true
			}
		}
	}
	return false
}

// clipKindFor classifies a clip from its file name and immediate directory
// name: trailer wins, then featurette/behind the scenes/花絮, then extra.
func clipKindFor(name, dir string) string {
	base := name
	if ext := filepath.Ext(base); ext != "" {
		base = strings.TrimSuffix(base, ext)
	}
	dirNorm := strings.ReplaceAll(dir, "\\", "/")
	dirBase := spath.Base(dirNorm)
	if dirBase == "." || dirBase == "/" {
		dirBase = ""
	}
	nameTokens := clipTokens(strings.ToLower(base))
	dirTokens := clipTokens(strings.ToLower(dirBase))
	all := append(append([]string{}, dirTokens...), nameTokens...)
	if containsToken(all, "trailer", "trailers") {
		return "trailer"
	}
	joined := " " + strings.Join(all, " ") + " "
	if containsToken(all, "featurette", "featurettes") ||
		strings.Contains(joined, " behind the scenes ") || strings.Contains(joined, "花絮") {
		return "featurette"
	}
	if containsToken(all, "extra", "extras") {
		return "extra"
	}
	return ""
}

func clipTitle(p string) string {
	base := filepath.Base(strings.ReplaceAll(p, "\\", "/"))
	parsed := ParseName(base)
	if title := strings.TrimSpace(parsed.Title); title != "" {
		return title
	}
	if ext := filepath.Ext(base); ext != "" {
		base = strings.TrimSuffix(base, ext)
	}
	return strings.TrimSpace(base)
}

// ScanClipFolder walks an extra clips folder recursively and returns its
// videos as standalone clips (item_id=0, source_id=0). The clip kind is
// inferred from the name/directory, defaulting to extra.
func ScanClipFolder(root string) ([]CinemaClip, error) {
	info, err := os.Stat(root)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, &os.PathError{Op: "scan clips", Path: root, Err: os.ErrInvalid}
	}
	var out []CinemaClip
	err = filepath.WalkDir(root, func(p string, d fs.DirEntry, werr error) error {
		if werr != nil {
			return werr
		}
		if d.IsDir() {
			if p != root && IsIgnoredDir(d.Name()) && !IsExtrasDir(d.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if !IsVideoFile(d.Name()) {
			return nil
		}
		kind := clipKindFor(d.Name(), filepath.Base(filepath.Dir(p)))
		if kind == "" {
			kind = "extra"
		}
		out = append(out, CinemaClip{
			Path: p, ClipKind: kind, Title: clipTitle(p),
			DurationSeconds: probeClipDuration(p),
		})
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out, nil
}

func assignLocalClipKeys(clips []CinemaClip, items []*Item, root string) {
	dirKey := map[string]string{}
	for _, it := range items {
		for _, p := range it.Paths {
			d := filepath.Dir(p)
			if _, ok := dirKey[d]; !ok {
				dirKey[d] = it.Key
			}
		}
	}
	root = filepath.Clean(root)
	for i := range clips {
		d := filepath.Dir(clips[i].Path)
		for {
			if key, ok := dirKey[d]; ok {
				clips[i].itemKey = key
				break
			}
			if d == root {
				break
			}
			parent := filepath.Dir(d)
			if parent == d {
				break
			}
			d = parent
		}
	}
}

func assignSourceClipKeys(clips []CinemaClip, items []*Item, root string) {
	dirKey := map[string]string{}
	for _, it := range items {
		for _, p := range it.Paths {
			d := spath.Dir(p)
			if _, ok := dirKey[d]; !ok {
				dirKey[d] = it.Key
			}
		}
	}
	root = spath.Clean(root)
	for i := range clips {
		d := spath.Dir(clips[i].Path)
		for {
			if key, ok := dirKey[d]; ok {
				clips[i].itemKey = key
				break
			}
			if d == root {
				break
			}
			parent := spath.Dir(d)
			if parent == d {
				break
			}
			d = parent
		}
	}
}
