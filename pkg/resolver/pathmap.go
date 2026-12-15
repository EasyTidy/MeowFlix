package resolver

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"golang.org/x/text/unicode/norm"
)

// matchPrefix reports whether serverPath is src itself or lies below it, and
// returns the remainder (without the separating slash). Prefixes are compared
// at a path boundary, so "/mnt/disk1" does not match "/mnt/disk10/...", and
// trailing slashes on the configured source do not change the result. On
// Windows the comparison is case-insensitive, matching how the mapped local
// path is resolved.
func matchPrefix(serverPath, src string) (rest string, ok bool) {
	sp := strings.ReplaceAll(serverPath, "\\", "/")
	s := strings.ReplaceAll(src, "\\", "/")
	s = strings.TrimRight(s, "/")
	if s == "" {
		if strings.HasPrefix(sp, "/") {
			return sp, true
		}
		return "", false
	}
	cmp, cs := sp, s
	if runtime.GOOS == "windows" {
		cmp, cs = strings.ToLower(sp), strings.ToLower(s)
	}
	switch {
	case cmp == cs:
		return "", true
	case strings.HasPrefix(cmp, cs+"/") && len(sp) > len(s):
		return sp[len(s)+1:], true
	}
	return "", false
}

// bestMap returns the longest matching mapping. Longest wins so a mapping for
// "/mnt/disk10" takes precedence over a shorter "/mnt/disk1" style prefix.
func bestMap(serverPath string, maps []PathMap) (PathMap, string, bool) {
	var best PathMap
	var bestRest string
	bestLen := -1
	for _, m := range maps {
		if m.Src == "" {
			continue
		}
		rest, ok := matchPrefix(serverPath, m.Src)
		if !ok {
			continue
		}
		if n := len(strings.TrimRight(m.Src, "/\\")); n > bestLen {
			best, bestRest, bestLen = m, rest, n
		}
	}
	return best, bestRest, bestLen >= 0
}

// TranslatePath converts a server-side path to a local path using the longest
// matching prefix in maps. Separators are normalised to the local OS. When
// pathCheck is true it verifies the file exists (trying NFC/NFD forms) and
// falls back to the raw translation if none is found.
//
// If no prefix matches, the original path is returned unchanged.
func TranslatePath(serverPath string, maps []PathMap, pathCheck bool) string {
	if strings.HasPrefix(serverPath, "http://") || strings.HasPrefix(serverPath, "https://") {
		return serverPath
	}
	m, rest, ok := bestMap(serverPath, maps)
	if !ok {
		return serverPath
	}
	local := normalizeSeparators(joinMapped(m.Dst, rest))
	if !pathCheck {
		return local
	}
	if resolved, ok := existingForm(local); ok {
		return resolved
	}
	// Not found; return the raw translation so caller can decide/fallback.
	return local
}

// normalizeSeparators rewrites path separators to match the local OS and
// cleans redundant separators.
func normalizeSeparators(p string) string {
	if filepath.Separator == '\\' {
		p = strings.ReplaceAll(p, "/", "\\")
	} else {
		p = strings.ReplaceAll(p, "\\", "/")
	}
	return filepath.Clean(p)
}

// existingForm returns the first of the NFC/NFD normalised forms of p that
// exists on disk.
func existingForm(p string) (string, bool) {
	forms := []string{norm.NFC.String(p), norm.NFD.String(p)}
	seen := map[string]bool{}
	for _, f := range forms {
		if seen[f] {
			continue
		}
		seen[f] = true
		if _, err := os.Stat(f); err == nil {
			return f, true
		}
	}
	return "", false
}

// MapPath rewrites serverPath using the first matching prefix in maps by
// stripping Src and prepending Dst, keeping forward slashes (openlist paths use
// "/"). Unlike TranslatePath it does no OS-separator normalisation or filesystem
// check. If no prefix matches, serverPath is returned unchanged.
func MapPath(serverPath string, maps []PathMap) string {
	m, rest, ok := bestMap(serverPath, maps)
	if !ok {
		return serverPath
	}
	joined := strings.TrimRight(m.Dst, "/")
	if rest != "" {
		joined += "/" + rest
	}
	if !strings.HasPrefix(joined, "/") {
		joined = "/" + joined
	}
	return strings.ReplaceAll(joined, "\\", "/")
}

// translatableExisting reports whether serverPath maps to a local file that
// actually exists on disk (trying NFC/NFD forms), used to prefer a verified
// local mount over cloud strategies.
func translatableExisting(serverPath string, maps []PathMap) bool {
	if !translatable(serverPath, maps) {
		return false
	}
	local := normalizeSeparators(translateRaw(serverPath, maps))
	_, ok := existingForm(local)
	return ok
}

// joinMapped joins a mapped destination and the remaining path with exactly
// one separator, regardless of whether the configured destination ends in one.
func joinMapped(dst, rest string) string {
	if dst == "" {
		return rest
	}
	if rest == "" {
		return dst
	}
	if strings.HasSuffix(dst, "/") || strings.HasSuffix(dst, "\\") {
		return dst + rest
	}
	return dst + "/" + rest
}

// translateRaw applies the longest matching prefix map without a filesystem
// check.
func translateRaw(serverPath string, maps []PathMap) string {
	m, rest, ok := bestMap(serverPath, maps)
	if !ok {
		return serverPath
	}
	return joinMapped(m.Dst, rest)
}

// hasAnyPrefix reports whether s starts with any of the given path prefixes at
// a path boundary (empty prefixes are ignored).
func hasAnyPrefix(s string, prefixes []string) bool {
	for _, p := range prefixes {
		if p == "" {
			continue
		}
		if _, ok := matchPrefix(s, p); ok {
			return true
		}
	}
	return false
}
