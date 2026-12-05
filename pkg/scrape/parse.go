package scrape

import (
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// Parsed is what a file or folder name tells us.
type Parsed struct {
	Title      string
	Year       int
	Season     int
	Episode    int
	HasEpisode bool
	Quality    int // higher is better; used to pick the main file of a version set
}

var (
	reSxxEyy    = regexp.MustCompile(`(?i)\bS(\d{1,2})[\s._-]*E(\d{1,4})\b`)
	reNxM       = regexp.MustCompile(`(?i)\b(\d{1,2})x(\d{1,4})\b`)
	reCJKEp     = regexp.MustCompile(`第\s*([0-9]{1,4}|[零一二两三四五六七八九十百]{1,4})\s*[集话話]`)
	reEP        = regexp.MustCompile(`(?i)(?:^|[\s._\-\[(])(?:EP?|Episode)[\s._-]?(\d{1,4})(?:[\s._\-\])]|$)`)
	reCJKSeason = regexp.MustCompile(`第\s*([0-9]{1,2}|[零一二两三四五六七八九十]{1,3})\s*季`)
	reSeasonDir = regexp.MustCompile(`(?i)^(?:season|s)[\s._-]*(\d{1,2})$`)
	reSeasonIn  = regexp.MustCompile(`(?i)(?:^|[\s._\-])(?:season|s)[\s._-]*(\d{1,2})(?:[\s._\-]|$)`)
	reYear      = regexp.MustCompile(`(?:^|[^\d])((?:19|20)\d{2})(?:[^\d]|$)`)
	reBrackets  = regexp.MustCompile(`[\[\(【（][^\]\)】）]*[\]\)】）]`)
	reSep       = regexp.MustCompile(`[._]+`)
	reSpaces    = regexp.MustCompile(`\s+`)
	reTail      = regexp.MustCompile(`(?i)[\s\-]+(?:x264|x265|h264|h265|hevc|avc|aac|ac3|eac3|ddp?|dts|flac|10bit|8bit)$`)
)

// releaseTags are removed from titles after the structural parts are taken out.
var releaseTags = map[string]bool{
	"2160p": true, "1080p": true, "720p": true, "480p": true, "4k": true, "uhd": true,
	"bluray": true, "blu-ray": true, "bdrip": true, "brrip": true, "remux": true,
	"web-dl": true, "webdl": true, "webrip": true, "web": true, "hdtv": true, "dvdrip": true, "hdrip": true,
	"x264": true, "x265": true, "h264": true, "h265": true, "hevc": true, "avc": true, "av1": true,
	"aac": true, "ac3": true, "eac3": true, "ddp": true, "dd": true, "dts": true, "truehd": true, "atmos": true,
	"10bit": true, "8bit": true, "hdr": true, "hdr10": true, "dv": true, "sdr": true,
	"proper": true, "repack": true, "extended": true, "uncut": true, "limited": true, "internal": true,
	"multi": true, "chs": true, "cht": true, "chinese": true, "eng": true, "sub": true, "subs": true,
	"中字": true, "字幕": true, "国语": true, "粤语": true, "双语": true, "中英": true, "内封": true,
}

var videoExts = map[string]bool{
	".mkv": true, ".mp4": true, ".avi": true, ".ts": true, ".m2ts": true, ".mts": true,
	".iso": true, ".rmvb": true, ".rm": true, ".wmv": true, ".mov": true, ".flv": true, ".webm": true,
}

// IsVideoFile reports whether name has a video extension.
func IsVideoFile(name string) bool {
	return videoExts[strings.ToLower(filepath.Ext(name))]
}

// IsIgnoredDir reports whether a folder should not be scanned.
func IsIgnoredDir(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "sample", "samples", "extras", "extra", "featurettes", "behind the scenes", "trailers",
		"@eadir", "#recycle", "$recycle.bin", "system volume information", "lost+found",
		".git", ".actors", "node_modules", ".recycle", ".trash", "boot":
		return true
	}
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(name)), ".")
}

// ParseName extracts title, year, season and episode from a file or folder name.
func ParseName(name string) Parsed {
	base := strings.TrimSuffix(filepath.Base(name), filepath.Ext(name))
	raw := base
	s := base
	p := Parsed{Quality: qualityRank(raw)}

	if m := reSxxEyy.FindStringSubmatchIndex(s); m != nil {
		p.Season, _ = strconv.Atoi(s[m[2]:m[3]])
		p.Episode, _ = strconv.Atoi(s[m[4]:m[5]])
		p.HasEpisode = true
		s = s[:m[0]] + " " + s[m[1]:]
	} else if m := reNxM.FindStringSubmatchIndex(s); m != nil {
		p.Season, _ = strconv.Atoi(s[m[2]:m[3]])
		p.Episode, _ = strconv.Atoi(s[m[4]:m[5]])
		p.HasEpisode = true
		s = s[:m[0]] + " " + s[m[1]:]
	} else if m := reCJKEp.FindStringSubmatchIndex(s); m != nil {
		p.Episode = cnNumber(s[m[2]:m[3]])
		p.HasEpisode = p.Episode > 0
		s = s[:m[0]] + " " + s[m[1]:]
	} else if m := reEP.FindStringSubmatchIndex(s); m != nil {
		p.Episode, _ = strconv.Atoi(s[m[2]:m[3]])
		p.HasEpisode = p.Episode > 0
		s = s[:m[0]] + " " + s[m[1]:]
	}
	if m := reCJKSeason.FindStringSubmatch(s); m != nil {
		p.Season = cnNumber(m[1])
		s = strings.Replace(s, m[0], " ", 1)
	}
	if p.Season == 0 && p.HasEpisode {
		if m := reSeasonIn.FindStringSubmatchIndex(s); m != nil {
			p.Season, _ = strconv.Atoi(s[m[2]:m[3]])
			s = s[:m[0]] + " " + s[m[1]:]
		}
	}
	if p.Season == 0 && p.HasEpisode {
		if season, ok := SeasonOfDir(filepath.Base(filepath.Dir(name))); ok && season > 0 {
			p.Season = season
		}
	}

	if m := reYear.FindStringSubmatchIndex(s); m != nil {
		p.Year, _ = strconv.Atoi(s[m[2]:m[3]])
		s = s[:m[0]] + " " + s[m[1]:]
	}

	p.Title = cleanTitle(s)
	if p.Title == "" && !p.HasEpisode {
		p.Title = cleanTitle(reBrackets.ReplaceAllString(raw, " "))
	}
	return p
}

// SeasonOfDir returns the season number for a "Season 01"/"S01"/"第1季" folder.
func SeasonOfDir(name string) (int, bool) {
	name = strings.TrimSpace(name)
	lower := strings.ToLower(name)
	if lower == "specials" || lower == "season 0" || lower == "s00" {
		return 0, true
	}
	if m := reSeasonDir.FindStringSubmatch(name); m != nil {
		n, _ := strconv.Atoi(m[1])
		return n, true
	}
	if m := reCJKSeason.FindStringSubmatch(name); m != nil {
		return cnNumber(m[1]), true
	}
	return 0, false
}

// cleanTitle removes separators, bracketed tags and release tokens.
func cleanTitle(s string) string {
	s = reBrackets.ReplaceAllString(s, " ")
	s = reSep.ReplaceAllString(s, " ")
	// A release group usually follows the last dash.
	if i := strings.LastIndex(s, " - "); i > 0 {
		s = s[:i]
	}
	fields := strings.Fields(s)
	kept := fields[:0]
	for _, f := range fields {
		key := strings.ToLower(strings.Trim(f, " -_[](){}"))
		if key == "" || releaseTags[key] {
			continue
		}
		// "x264-GROUP": drop a release group glued to a known tag.
		if i := strings.IndexByte(key, '-'); i > 0 && releaseTags[key[:i]] {
			continue
		}
		kept = append(kept, f)
	}
	s = strings.Join(kept, " ")
	s = reTail.ReplaceAllString(s, "")
	s = strings.Trim(s, " -_.·")
	return reSpaces.ReplaceAllString(s, " ")
}

// qualityRank scores a file name so the best version becomes the main path.
func qualityRank(name string) int {
	l := strings.ToLower(name)
	rank := 0
	switch {
	case strings.Contains(l, "2160") || strings.Contains(l, "4k") || strings.Contains(l, "uhd"):
		rank = 40
	case strings.Contains(l, "1080"):
		rank = 30
	case strings.Contains(l, "720"):
		rank = 20
	case strings.Contains(l, "480"):
		rank = 10
	}
	switch {
	case strings.Contains(l, "remux"):
		rank += 3
	case strings.Contains(l, "bluray") || strings.Contains(l, "blu-ray"):
		rank += 2
	case strings.Contains(l, "web"):
		rank += 1
	}
	return rank
}

// cnNumber converts simple Chinese numerals (一 … 九十九) to int; plain
// digits are accepted too. Returns 0 when unparseable.
func cnNumber(s string) int {
	s = strings.TrimSpace(s)
	if n, err := strconv.Atoi(s); err == nil {
		return n
	}
	digits := map[rune]int{'零': 0, '一': 1, '二': 2, '两': 2, '三': 3, '四': 4, '五': 5, '六': 6, '七': 7, '八': 8, '九': 9}
	total, cur := 0, 0
	for _, r := range s {
		switch r {
		case '百':
			if cur == 0 {
				cur = 1
			}
			total += cur * 100
			cur = 0
		case '十':
			if cur == 0 {
				cur = 1
			}
			total += cur * 10
			cur = 0
		default:
			d, ok := digits[r]
			if !ok {
				return 0
			}
			cur = d
		}
	}
	return total + cur
}

// NormKey normalises a title for grouping ("The  Matrix!" -> "the matrix").
func NormKey(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r >= 0x4e00 && r <= 0x9fff:
			b.WriteRune(r)
		}
	}
	return b.String()
}
