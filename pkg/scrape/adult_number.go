package scrape

import (
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// Parsing the release number (番号) out of an adult release name.
//
// Only generic formats are recognised here; no site-specific rules or site
// names are embedded. The result is used as the primary search hint for adult
// metadata providers, while the original file name stays available as a
// fallback query.

// adultFC2RE matches FC2-PPV releases with or without separators:
// "FC2-PPV-1234567", "FC2-PPV 1234567", "fc2-ppv-1234567", "fc2ppv1234567".
var adultFC2RE = regexp.MustCompile(`(?i)fc2[-_. ]?ppv[-_. ]?(\d{5,9})`)

// adultNumberRE matches the generic "3-4 letters + optional separator + 2-5
// digits" code. Only "-" and "_" (or no separator) count as separators: dots
// and spaces separate words in ordinary film titles, so allowing them would
// turn "The.39.Steps.1935" or "Code.46.2003" into false release numbers.
// Boundaries are checked by hand after matching so that matches embedded in
// longer alphanumeric tokens ("S01E01", "Movie2020") are rejected.
var adultNumberRE = regexp.MustCompile(`(?i)[a-z]{3,4}[-_]?\d{2,5}`)

// adultNumberSkipPrefixes are technical/container tokens that must never be
// mistaken for a release prefix (e.g. "HDR10", "HEVC10", "PART01", "VOL02"),
// plus FC2 tokens too short to be a complete FC2-PPV number.
var adultNumberSkipPrefixes = map[string]bool{
	"AAC": true, "DISC": true, "DISK": true, "DTS": true, "DVD": true,
	"FC2": true, "FHD": true, "HDR": true, "HEVC": true, "PART": true,
	"PPV": true, "SDR": true, "UHD": true, "VOL": true,
}

// adultNumberSkipValues are 4-digit tokens that are resolution or quality
// labels rather than release numbers (years 1900-2099 are skipped as well).
var adultNumberSkipValues = map[int]bool{1080: true, 1440: true, 2160: true, 4320: true}

// ParseAdultNumber extracts a release number from a file name, directory name
// or path and normalises it to upper-case "ABC-123" (FC2 releases become
// "FC2-PPV-1234567"). It returns "" when the name carries no recognised code.
func ParseAdultNumber(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return ""
	}
	// Treat both slash styles as separators so Windows paths parse the same
	// way on every platform.
	base := filepath.Base(strings.ReplaceAll(name, `\`, "/"))
	base = stripMediaExt(base)
	if base == "" || base == "." || base == "/" {
		return ""
	}

	for _, loc := range adultFC2RE.FindAllStringSubmatchIndex(base, -1) {
		if !adultBoundary(base, loc[0], loc[1]) {
			continue
		}
		digits := base[loc[2]:loc[3]]
		return "FC2-PPV-" + digits
	}

	for _, loc := range adultNumberRE.FindAllStringIndex(base, -1) {
		if !adultBoundary(base, loc[0], loc[1]) {
			continue
		}
		token := base[loc[0]:loc[1]]
		i := 0
		for i < len(token) && isASCIIAlpha(token[i]) {
			i++
		}
		prefix := strings.ToUpper(token[:i])
		digits := strings.TrimLeft(token[i:], "-_")
		if adultNumberSkipPrefixes[prefix] || digits == "" {
			continue
		}
		if len(digits) == 4 {
			if n, err := strconv.Atoi(digits); err == nil {
				if (n >= 1900 && n <= 2099) || adultNumberSkipValues[n] {
					continue
				}
			}
		}
		return prefix + "-" + digits
	}
	return ""
}

// adultBoundary reports whether the matched token is delimited on both sides
// by a non-alphanumeric character (the string ends are boundaries too).
func adultBoundary(s string, start, end int) bool {
	if start > 0 && isASCIIAlnum(s[start-1]) {
		return false
	}
	if end < len(s) && isASCIIAlnum(s[end]) {
		return false
	}
	return true
}

func isASCIIAlpha(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

func isASCIIAlnum(b byte) bool {
	return isASCIIAlpha(b) || (b >= '0' && b <= '9')
}

// mediaExtensions are the container/sidecar extensions stripped before
// parsing. Only known media suffixes are removed: a folder or file named
// "ABC.123" keeps its ".123" (a dot-separated release number), while
// "ABC-123.mkv" loses ".mkv".
var mediaExtensions = map[string]bool{
	".3gp": true, ".ass": true, ".avi": true, ".divx": true, ".flv": true,
	".iso": true, ".jpeg": true, ".jpg": true, ".m2ts": true, ".m4v": true,
	".mk3d": true, ".mkv": true, ".mov": true, ".mp4": true, ".mpeg": true,
	".mpg": true, ".nfo": true, ".ogm": true, ".png": true, ".rm": true,
	".rmvb": true, ".srt": true, ".ssa": true, ".ts": true, ".vob": true,
	".webm": true, ".webp": true, ".wmv": true,
}

func stripMediaExt(base string) string {
	if ext := strings.ToLower(filepath.Ext(base)); mediaExtensions[ext] {
		return base[:len(base)-len(ext)]
	}
	return base
}

// adultSearchHint picks the query used to search adult metadata providers for
// an item: the release number first (from the file name, folder name or
// title), then the title, then the file name.
func adultSearchHint(it *Item) string {
	if it == nil {
		return ""
	}
	for _, p := range it.Paths {
		if p == "" {
			continue
		}
		if n := ParseAdultNumber(p); n != "" {
			return n
		}
		if dir := filepath.Dir(strings.ReplaceAll(p, `\`, "/")); dir != "" && dir != "." && dir != "/" {
			if n := ParseAdultNumber(dir); n != "" {
				return n
			}
		}
	}
	if title := strings.TrimSpace(it.Title); title != "" {
		if n := ParseAdultNumber(title); n != "" {
			return n
		}
		return title
	}
	if len(it.Paths) > 0 && it.Paths[0] != "" {
		base := stripMediaExt(filepath.Base(strings.ReplaceAll(it.Paths[0], `\`, "/")))
		if base != "" && base != "." && base != "/" {
			return base
		}
	}
	return ""
}
