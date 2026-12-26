package scrape

import (
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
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
	reSxxEyy = regexp.MustCompile(`(?i)(?:^|[^0-9a-z])S(\d{1,2})[\s._-]*E(?:P)?(\d{1,4})(?:[\s._-]*E(?:P)?\d{1,4})*`)
	reNxM    = regexp.MustCompile(`(?i)\b(\d{1,2})x(\d{1,4})\b`)
	reCJKEp  = regexp.MustCompile(`第\s*([0-9]{1,4}|[零一二两三四五六七八九十百]{1,4})\s*[集话話]`)
	// reEP only accepts a spelled-out marker ("EP03", "Episode 3"). A bare
	// "E" glued to digits ("E05") is handled separately so that titles like
	// "WALL-E.2008" are not read as episode 2008.
	reEP        = regexp.MustCompile(`(?i)(?:^|[\s._\-\[(])(?:EP|Episode)[\s._-]?(\d{1,4})(?:[\s._\-\])]|$)`)
	reEGlued    = regexp.MustCompile(`(?i)(?:^|[\s._\-\[(])E(\d{1,4})(?:[\s._\-\])]|$)`)
	reCJKSeason = regexp.MustCompile(`第\s*([0-9]{1,2}|[零一二两三四五六七八九十]{1,3})\s*季`)
	// A season folder may carry a suffix ("Season 5 - 2160p",
	// "Season 7 粤海..."); the suffix must start with a separator so
	// "S01E01" is not mistaken for season 1.
	reSeasonDir    = regexp.MustCompile(`(?i)^(?:season|s)[\s._-]*(\d{1,2})(?:$|[\s._\-\(\[（【:：].*)`)
	reSeasonLike   = regexp.MustCompile(`(?i)^(?:season|s)[\s._-]*\d{1,2}\b`)
	reCJKSeasonDir = regexp.MustCompile(`^第\s*(?:[0-9]{1,2}|[零一二两三四五六七八九十]{1,3})\s*季(?:\s|$)`)
	reSeasonIn     = regexp.MustCompile(`(?i)(?:^|[\s._\-])(?:season|s)[\s._-]*(\d{1,2})(?:[\s._\-]*(?:-|~|–|to)[\s._\-]*(?:s|season)?[\s._-]*\d{1,2})?(?:[\s._\-]|$)`)
	reSeasonGlued  = regexp.MustCompile(`(?i)(\p{Han})(?:S|Season)[\s._-]*(\d{1,2})`)
	reNumberFile   = regexp.MustCompile(`(?i)^(?:e|ep)?[\s._-]*(\d{1,4})(?:v\d)?$`)
	reNumberTok    = regexp.MustCompile(`^\d{1,3}(?:\.\d{1,2})?$`)
	reYear         = regexp.MustCompile(`(?:^|[^\d])((?:19|20)\d{2})(?:[^\d]|$)`)
	reYearDigits   = regexp.MustCompile(`(?:19|20)\d{2}`)
	reBrackets     = regexp.MustCompile(`[\[\(【（{][^\]\)】）}]*[\]\)】）}]`)
	reSep          = regexp.MustCompile(`[._]+`)
	reSpaces       = regexp.MustCompile(`\s+`)
	// A leading index number in a file name ("04.Thunderball.1965").
	reLeadingIndex = regexp.MustCompile(`^\s*\d{1,2}[\s._-]+`)
	// A trailing sequel number ("Mission.Impossible.7.2023").
	reTrailingSequel = regexp.MustCompile(`(?i)^(.+?)[\s._-]+(\d{1,2})$`)
	reTail           = regexp.MustCompile(`(?i)[\s\-]+(?:x264|x265|h264|h265|hevc|avc|aac|ac3|eac3|ddp?|dts|flac|10bit|8bit)$`)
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
	"multi": true, "chs": true, "cht": true, "eng": true, "sub": true, "subs": true,
	"atvp": true, "atv": true, "nf": true, "amzn": true, "dsnp": true, "hmax": true, "hulu": true,
	"apple": true, "netflix": true, "hdr10+": true, "ddp5": true, "ddp2": true,
	"dd5": true, "dd2": true, "h": true, "265": true, "264": true,
	"bd": true, "dtshd": true, "dtshd&ac3": true, "英国": true, "英国双语": true,
	"内封特效中英": true, "特效": true, "全集": true, "全季": true, "完整版": true,
	"v2": true, "v3": true, "subbed": true, "dubbed": true,
	"hd4k": true, "4kh265": true, "english": true, "mandarin": true, "mp4ba": true, "chs-eng": true,
	"中字": true, "字幕": true, "国语": true, "粤语": true, "双语": true, "中英": true, "内封": true,
}

var videoExts = map[string]bool{
	".mkv": true, ".mp4": true, ".avi": true, ".ts": true, ".m2ts": true, ".mts": true,
	".iso": true, ".rmvb": true, ".rm": true, ".wmv": true, ".mov": true, ".flv": true, ".webm": true,
	".vob": true, // DVD VIDEO_TS; the disc folder becomes one movie
}

// IsVideoFile reports whether name has a video extension.
func IsVideoFile(name string) bool {
	return videoExts[strings.ToLower(filepath.Ext(name))]
}

// IsIgnoredDir reports whether a folder should not be scanned.
func IsIgnoredDir(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "sample", "samples", "@eadir", "#recycle", "$recycle.bin", "system volume information", "lost+found",
		".git", ".actors", "node_modules", ".recycle", ".trash", "boot":
		return true
	}
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(name)), ".")
}

// ParseName extracts title, year, season and episode from a file or folder name.
func ParseName(name string) Parsed {
	full := filepath.Base(name)
	ext := filepath.Ext(full)
	// Only strip a real video extension. Directory names such as
	// "Mr. Robot (2015)" must keep their last word; filepath.Ext would
	// otherwise cut them down to "Mr".
	if videoExts[strings.ToLower(ext)] {
		full = strings.TrimSuffix(full, ext)
	}
	base := full
	raw := base
	s := base
	p := Parsed{Quality: qualityRank(raw)}

	// explicitSeason marks a season taken from an SxxEyy / NxM marker. Text
	// such as "第二季前瞻" in the episode title must not override it.
	explicitSeason := false
	if m := reSxxEyy.FindStringSubmatchIndex(s); m != nil {
		p.Season, _ = strconv.Atoi(s[m[2]:m[3]])
		p.Episode, _ = strconv.Atoi(s[m[4]:m[5]])
		p.HasEpisode = true
		explicitSeason = true
		s = removeMarker(s, m)
	} else if m := reNxM.FindStringSubmatchIndex(s); m != nil {
		p.Season, _ = strconv.Atoi(s[m[2]:m[3]])
		p.Episode, _ = strconv.Atoi(s[m[4]:m[5]])
		p.HasEpisode = true
		explicitSeason = true
		s = s[:m[0]] + " " + s[m[1]:]
	} else if m := reCJKEp.FindStringSubmatchIndex(s); m != nil {
		p.Episode = cnNumber(s[m[2]:m[3]])
		p.HasEpisode = p.Episode > 0
		s = s[:m[0]] + " " + s[m[1]:]
	} else if m := reEP.FindStringSubmatchIndex(s); m != nil && episodeMarkerFits(s, m[1]) {
		p.Episode, _ = strconv.Atoi(s[m[2]:m[3]])
		p.HasEpisode = p.Episode > 0
		s = removeMarker(s, m)
	} else if m := reEGlued.FindStringSubmatchIndex(s); m != nil {
		p.Episode, _ = strconv.Atoi(s[m[2]:m[3]])
		p.HasEpisode = p.Episode > 0
		s = removeMarker(s, m)
	}
	if m := reCJKSeason.FindStringSubmatch(s); m != nil {
		if !explicitSeason {
			p.Season = cnNumber(m[1])
		}
		s = strings.Replace(s, m[0], " ", 1)
	}
	for {
		m := reSeasonIn.FindStringSubmatchIndex(s)
		if m == nil {
			break
		}
		if p.Season == 0 {
			p.Season, _ = strconv.Atoi(s[m[2]:m[3]])
		}
		s = removeMarker(s, m)
	}
	for {
		m := reSeasonGlued.FindStringSubmatchIndex(s)
		if m == nil {
			break
		}
		if p.Season == 0 {
			p.Season, _ = strconv.Atoi(s[m[4]:m[5]])
		}
		s = s[:m[2]] + s[m[1]:] // keep the Chinese character before Sxx
	}
	if p.Season == 0 && p.HasEpisode && !explicitSeason {
		if season, ok := SeasonOfDir(filepath.Base(filepath.Dir(name))); ok {
			// A "Specials"/"Season 0" folder legitimately keeps season 0.
			if season > 0 {
				p.Season = season
			}
		} else {
			// Most single-season shows have no season marker or season folder;
			// their episodes belong to season 1, not TMDB's "specials".
			p.Season = 1
		}
	}

	// Release names are "Title.Year.Release.Tags". Cut the title at the release
	// year instead of only removing the year: otherwise audio/codec/group tags
	// after it leak into the title ("Ip Man 2Audio MA 7 1") and break matching.
	// Titles that themselves contain years (1917, Blade Runner 2049, ranges
	// like 2005-2015) are handled by chooseReleaseYear.
	if ms := findYearTokens(s); len(ms) > 0 {
		m := chooseReleaseYear(s, ms)
		// Keep closing brackets: a title like "寻秦记[版本].2025..." has a
		// complete bracket group before the year that cleanTitle removes as a
		// whole. Only strip trailing separators/opening delimiters.
		prefix := strings.TrimRight(s[:m[0]], " ._-([【（{")
		if strings.TrimSpace(cleanTitle(prefix)) != "" {
			p.Year, _ = strconv.Atoi(s[m[0]:m[1]])
			s = prefix
		}
	}

	p.Title = cleanTitle(s)
	if p.Title == "" && !p.HasEpisode {
		p.Title = cleanTitle(reBrackets.ReplaceAllString(raw, " "))
	}
	return p
}

// removeMarker replaces a marker match that may have consumed one separator
// character before it, keeping that character. Go's regexp has no lookbehind,
// so patterns use "(?:^|[sep])"; dropping the whole match used to eat the last
// character of glued Chinese titles ("亡命之徒S01E05" became "亡命之").
func removeMarker(s string, m []int) string {
	start := m[0]
	if start > 0 && start < len(s) {
		_, size := utf8.DecodeRuneInString(s[start:])
		start += size
	}
	return s[:start] + " " + s[m[1]:]
}

// episodeMarkerFits reports whether the text after an "EP/Episode" marker
// looks like the end of the name or release tags. "Star Wars Episode 3
// Revenge of the Sith" is a movie title, not episode 3 of a series.
func episodeMarkerFits(s string, end int) bool {
	rest := strings.TrimLeft(s[end:], " ._-[]()【】（")
	if rest == "" {
		return true
	}
	tok := rest
	if i := strings.IndexAny(tok, " ._-[]()【】（"); i >= 0 {
		tok = tok[:i]
	}
	key := strings.ToLower(strings.Trim(tok, "[](){}"))
	if key == "" {
		return true
	}
	return releaseTags[key] || isReleaseToken(key) || reNumberTok.MatchString(tok) || qualityRank(tok) > 0
}

// chooseReleaseYear picks the token that separates the title from the release
// tags: normally the last year-looking token. A range such as "2008-2018"
// uses its first year so the range does not leak into the title.
func chooseReleaseYear(s string, ms [][]int) []int {
	if len(ms) >= 2 {
		prev, last := ms[len(ms)-2], ms[len(ms)-1]
		switch strings.ToLower(strings.TrimSpace(s[prev[1]:last[0]])) {
		case "-", "~", "–", "—", "to":
			return prev
		}
	}
	return ms[len(ms)-1]
}

// findYearTokens returns every 4-digit year in s. reYear consumes the
// character after a year, so adjacent years ("1917.2019") would hide each
// other; matching the digits and checking the boundaries keeps both.
func findYearTokens(s string) [][]int {
	var out [][]int
	for _, m := range reYearDigits.FindAllStringSubmatchIndex(s, -1) {
		if m[0] > 0 && s[m[0]-1] >= '0' && s[m[0]-1] <= '9' {
			continue
		}
		if m[1] < len(s) && s[m[1]] >= '0' && s[m[1]] <= '9' {
			continue
		}
		// Resolution strings ("1920x1080", "1080x1920") contain year-shaped
		// numbers on both sides of the x.
		if m[1] < len(s) && (s[m[1]] == 'x' || s[m[1]] == 'X') {
			continue
		}
		if m[0] > 0 && (s[m[0]-1] == 'x' || s[m[0]-1] == 'X') {
			continue
		}
		out = append(out, m)
	}
	return out
}

// BracketedTitles returns bracketed names that look like titles, such as the
// Chinese name in "[大话西游之月光宝盒].A.Chinese.Odyssey...". They are used as
// extra TMDB search queries when the release name does not match.
func BracketedTitles(name string) []string {
	base := strings.TrimSuffix(filepath.Base(name), filepath.Ext(name))
	var out []string
	seen := map[string]bool{}
	for _, m := range reBrackets.FindAllString(base, -1) {
		inner := strings.Trim(m, "[]()【】（） ")
		if utf8.RuneCountInString(inner) < 2 || isReleasePhrase(inner) || HasSeasonMarker(inner) {
			continue
		}
		han := 0
		for _, r := range inner {
			if r >= 0x4e00 && r <= 0x9fff {
				han++
			}
		}
		if han < 2 {
			continue
		}
		k := NormKey(inner)
		if k == "" || seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, inner)
	}
	return out
}

func isReleasePhrase(s string) bool {
	if releaseTags[strings.ToLower(strings.TrimSpace(s))] {
		return true
	}
	for _, bad := range []string{"字幕", "中字", "国语", "粤语", "双语", "中英", "内封", "特效",
		"简繁", "台配", "国配", "音轨", "评论", "导演", "压制", "高清", "蓝光", "重制", "加长", "完整版", "豆瓣"} {
		if strings.Contains(s, bad) {
			return true
		}
	}
	return false
}

// TitlePrefix returns the part of a name before its first episode/season
// marker, e.g. "Slow.Horses.S03E01.Strange.Games..." -> "Slow Horses".
func TitlePrefix(name string) string {
	s := strings.TrimSuffix(filepath.Base(name), filepath.Ext(name))
	// Bracketed parts that only carry a season/episode marker ("[行星.第一季.01]")
	// are tags, not the show name.
	s = reBrackets.ReplaceAllStringFunc(s, func(m string) string {
		if HasSeasonMarker(m) {
			return " "
		}
		return m
	})
	cut := -1
	for _, re := range []*regexp.Regexp{reSxxEyy, reNxM, reCJKEp, reEP, reEGlued, reSeasonIn, reSeasonGlued, reCJKSeason} {
		loc := re.FindStringIndex(s)
		if loc == nil || loc[0] == 0 {
			continue
		}
		start := loc[0]
		if re == reSeasonGlued {
			// The marker is glued to a Chinese character ("之徒S01"): keep it.
			_, size := utf8.DecodeRuneInString(s[start:])
			start += size
		}
		if cut < 0 || start < cut {
			cut = start
		}
	}
	if cut > 0 {
		s = s[:cut]
	}
	s = reBrackets.ReplaceAllString(s, " ")
	s = reYear.ReplaceAllString(s, " ")
	return cleanTitle(s)
}

// HasSeasonMarker reports whether name carries a season/episode marker.
func HasSeasonMarker(name string) bool {
	for _, re := range []*regexp.Regexp{reSxxEyy, reNxM, reCJKEp, reEP, reEGlued, reSeasonIn, reSeasonGlued, reCJKSeason} {
		if re.MatchString(name) {
			return true
		}
	}
	return false
}

// NumberOnlyFile returns the episode number of a bare file name such as
// "01.mkv" or "E03.mkv" inside a season folder.
func NumberOnlyFile(name string) (int, bool) {
	base := strings.TrimSuffix(filepath.Base(name), filepath.Ext(name))
	m := reNumberFile.FindStringSubmatch(strings.TrimSpace(base))
	if m == nil {
		return 0, false
	}
	n, _ := strconv.Atoi(m[1])
	return n, n > 0
}

// SeasonOfDir returns the season number for a "Season 01"/"S01"/"第1季"/
// "Special(s)" folder. A singular "Special" counts as season 0: a folder
// named only "Special" used to become its own series and match a random show
// with "Special" in its title.
func SeasonOfDir(name string) (int, bool) {
	name = strings.TrimSpace(name)
	lower := strings.ToLower(name)
	switch lower {
	case "specials", "special", "sp", "sp0", "season 0", "season0", "s00",
		"ova", "oad", "extras", "extra":
		return 0, true
	}
	if m := reSeasonDir.FindStringSubmatch(name); m != nil {
		n, _ := strconv.Atoi(m[1])
		return n, true
	}
	trimmed := strings.Trim(name, "[]()【】（）{} ")
	switch trimmed {
	case "番外", "番外篇", "特别篇", "特典", "花絮", "OVA", "OAD", "SP":
		return 0, true
	}
	if reCJKSeasonDir.MatchString(trimmed) {
		if m := reCJKSeason.FindStringSubmatch(trimmed); m != nil {
			return cnNumber(m[1]), true
		}
	}
	if m := reCJKSeason.FindStringSubmatch(trimmed); m != nil &&
		reCJKSeason.FindString(trimmed) == trimmed {
		return cnNumber(m[1]), true
	}
	return 0, false
}

// looksLikeSeasonDir is the lenient version used to skip a folder that is
// clearly a season/special container even when SeasonOfDir did not accept it.
func looksLikeSeasonDir(name string) bool {
	name = strings.TrimSpace(name)
	if _, ok := SeasonOfDir(name); ok {
		return true
	}
	if reSeasonLike.MatchString(name) || reCJKSeasonDir.MatchString(name) {
		return true
	}
	switch strings.ToLower(name) {
	case "special", "specials", "extra", "extras", "ova", "oad", "sp":
		return true
	}
	return false
}

// titleIsContainer reports titles that name a folder/season rather than a
// show; such a title must never be searched on TMDB ("Special", "Season 5").
func titleIsContainer(s string) bool {
	t := strings.ToLower(strings.Trim(strings.TrimSpace(s), "[](){}【】（）. _-"))
	switch t {
	case "", "special", "specials", "extra", "extras", "season", "tv", "tv shows",
		"tvshows", "series", "shows", "videos", "video", "media", "movies", "ova", "oad", "sp":
		return true
	}
	return looksLikeSeasonDir(s)
}

// reTMDBHint matches Emby/Jellyfin folder annotations such as "{tmdb-71712}"
// and "[tmdbid=71712]".
var reTMDBHint = regexp.MustCompile(`(?i)tmdb(?:id)?[\s:=_-]*(\d{1,10})`)

// TMDBHint extracts an explicit TMDB id from a folder or file name, or 0.
func TMDBHint(name string) int64 {
	m := reTMDBHint.FindStringSubmatch(name)
	if m == nil {
		return 0
	}
	id, err := strconv.ParseInt(m[1], 10, 64)
	if err != nil || id <= 0 {
		return 0
	}
	return id
}

// LooksLikeReleaseName reports whether s still looks like a raw release or
// folder name rather than a clean title. It is deliberately conservative:
// only technical release tokens (resolution/codec/audio tags) and bracketed
// release annotations trigger it, so titles such as "Blade Runner 2049",
// "1917" or "The Darjeeling Limited" stay untouched.
func LooksLikeReleaseName(s string) bool {
	s = strings.TrimSpace(s)
	if s == "" {
		return false
	}
	for _, m := range reBrackets.FindAllString(s, -1) {
		inner := strings.Trim(m, "[]()【】（）{} ")
		if inner == "" {
			continue
		}
		if releaseTags[strings.ToLower(inner)] || isReleasePhrase(inner) {
			return true
		}
	}
	fields := strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		switch r {
		case '.', '_', ' ', '-', '[', ']', '(', ')', '【', '】', '（', '）', '{', '}':
			return true
		}
		return false
	})
	for _, f := range fields {
		if strongReleaseToken(f) {
			return true
		}
	}
	return false
}

// strongReleaseToken recognises only unambiguous technical release tokens;
// words that can be part of a real title (english, extended, limited, uncut,
// uncut...) are intentionally excluded.
func strongReleaseToken(t string) bool {
	switch t {
	case "2160p", "1080p", "720p", "480p", "4k", "uhd",
		"bluray", "blu-ray", "bdrip", "brrip", "web-dl", "webdl", "webrip", "hdtv", "dvdrip", "hdrip", "remux",
		"x264", "x265", "h264", "h265", "hevc", "avc", "av1",
		"10bit", "8bit", "hdr", "hdr10", "hdr10+", "dv", "dovi", "sdr",
		"truehd", "atmos", "dts", "dtshd", "dts-hd", "eac3", "ac3", "aac", "flac", "ddp", "ddp5", "ddp2", "dd5", "dd2":
		return true
	}
	return releaseTokenRe.MatchString(t)
}

// CleanTitleForDisplay cleans a stored title only when it is still a raw
// release/folder name. Clean titles are returned unchanged.
func CleanTitleForDisplay(s string) string {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" || !LooksLikeReleaseName(trimmed) {
		return trimmed
	}
	p := ParseName(trimmed)
	if p.Title != "" {
		return p.Title
	}
	return trimmed
}

// cleanTitle removes separators, bracketed tags and the trailing release tags.
// Only a trailing run of tags is removed: "The.Darjeeling.Limited" must keep
// "The Darjeeling", and "Uncut.Gems" must keep "Uncut". Removing every tag
// token unconditionally used to erase real title words.
func cleanTitle(s string) string {
	s = reBrackets.ReplaceAllString(s, " ")
	s = reSep.ReplaceAllString(s, " ")
	// A release group usually follows the last dash.
	if i := strings.LastIndex(s, " - "); i > 0 {
		s = s[:i]
	}
	fields := strings.Fields(s)
	cut := len(fields)
	seenTag := false
	for i := len(fields) - 1; i >= 0; i-- {
		if isReleaseField(fields[i]) {
			cut, seenTag = i, true
			continue
		}
		// Channel numbers ("7.1") are tags only after an actual tag, so the
		// title "Ip Man 2" keeps its 2.
		if seenTag && reNumberTok.MatchString(fields[i]) {
			cut = i
			continue
		}
		break
	}
	fields = fields[:cut]
	s = strings.Join(fields, " ")
	s = reTail.ReplaceAllString(s, "")
	s = strings.Trim(s, " -_.·[](){}【】（）")
	return reSpaces.ReplaceAllString(s, " ")
}

// isReleaseField reports whether one field of a release name is a tag rather
// than part of the title.
func isReleaseField(f string) bool {
	key := strings.ToLower(strings.Trim(f, " -_[](){}"))
	if key == "" || releaseTags[key] {
		return true
	}
	// "x264-GROUP": a release group glued to a known tag.
	if i := strings.IndexByte(key, '-'); i > 0 && releaseTags[key[:i]] {
		return true
	}
	return isReleaseToken(key)
}

var releaseTokenRe = regexp.MustCompile(`^(?:truehd|dtshd|dts|ddp|dd|ac3|eac3|aac|flac|x264|x265|h264|h265|hevc|avc|av1|h|uhd|web|bd)[0-9.]*$`)
var gluedGroupRe = regexp.MustCompile(`^[0-9]{1,2}-[a-z0-9]+$`)

// isReleaseToken recognises codec/audio tokens with numbers glued on
// ("TrueHD7", "DDP5.1") and audio-channel-plus-group tokens ("1-WiKi").
func isReleaseToken(key string) bool {
	return releaseTokenRe.MatchString(key) || gluedGroupRe.MatchString(key)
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

// TitleVariants returns progressively simpler search queries for a parsed
// title: the cleaned title, its Latin-only and Chinese-only parts, and a short
// leading form. Search hits the first useful one instead of failing on
// release tags glued to the title.
func TitleVariants(title string) []string {
	cands := []string{strings.TrimSpace(title), cleanTitle(title)}
	// Split into runs of Latin-ish and Han characters; keep meaningful runs.
	var latin, han strings.Builder
	flush := func() {
		if latin.Len() >= 3 {
			if cleaned := cleanTitle(latin.String()); cleaned != "" {
				cands = append(cands, cleaned)
			}
		}
		if utf8.RuneCountInString(han.String()) >= 2 {
			cands = append(cands, strings.TrimSpace(han.String()))
		}
		latin.Reset()
		han.Reset()
	}
	for _, r := range title {
		switch {
		case r >= 0x4e00 && r <= 0x9fff:
			if latin.Len() > 0 {
				flush()
			}
			han.WriteRune(r)
		case isLatinTitleRune(r):
			if han.Len() > 0 {
				flush()
			}
			latin.WriteRune(r)
		default:
			if latin.Len() > 0 {
				latin.WriteRune(' ')
			}
		}
	}
	flush()
	// Numbered files ("04.Thunderball.1965") keep the index in the parsed
	// title; offer the rest as an extra query. This only adds a search
	// candidate, so a real title starting with a number still wins first.
	if m := reLeadingIndex.FindString(title); m != "" {
		if rest := strings.TrimSpace(title[len(m):]); rest != "" {
			cands = append(cands, rest)
		}
	}
	// "Licence To K i l l" -> "Licence To Kill".
	if j := joinSpacedLetters(title); j != title {
		cands = append(cands, j)
		if m := reLeadingIndex.FindString(j); m != "" {
			cands = append(cands, strings.TrimSpace(j[len(m):]))
		}
	}
	// "Mission Impossible 7" vs the TMDB title "... Dead Reckoning Part One".
	if base, ok := stripTrailingSequel(cleanTitle(title)); ok {
		cands = append(cands, base)
	}
	if f := strings.Fields(cleanTitle(title)); len(f) > 4 {
		cands = append(cands, strings.Join(f[:4], " "))
	}
	seen := map[string]bool{}
	out := cands[:0]
	for _, c := range cands {
		k := strings.ToLower(strings.TrimSpace(c))
		if k == "" || seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, strings.TrimSpace(c))
	}
	return out
}

// joinSpacedLetters merges runs of single-letter words ("K i l l" -> "Kill"),
// a common OCR/rename artifact in release names.
func joinSpacedLetters(s string) string {
	fields := strings.Fields(s)
	var out []string
	for i := 0; i < len(fields); {
		j := i
		var letters strings.Builder
		for j < len(fields) {
			r := []rune(fields[j])
			if len(r) != 1 || !unicode.IsLetter(r[0]) {
				break
			}
			letters.WriteString(fields[j])
			j++
		}
		if j-i >= 2 {
			out = append(out, letters.String())
			i = j
			continue
		}
		out = append(out, fields[i])
		i++
	}
	return strings.Join(out, " ")
}

// stripTrailingSequel removes a trailing 1–2 digit sequel number when the
// rest of the title has at least two words ("Mission Impossible 7").
func stripTrailingSequel(s string) (string, bool) {
	m := reTrailingSequel.FindStringSubmatch(s)
	if m == nil {
		return "", false
	}
	base := strings.TrimSpace(m[1])
	if len(strings.Fields(base)) < 2 {
		return "", false
	}
	return base, true
}

func isLatinTitleRune(r rune) bool {
	return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' ||
		r == ' ' || r == '-' || r == '\'' || r == ':'
}

// NormKey normalises a title for grouping ("The  Matrix!" -> "the matrix").
// Every Unicode letter or digit is kept: dropping Kana, Hangul or Cyrillic
// used to fold all such titles into the empty key, where they merged into
// one bogus multi-version item and could never match on TMDB.
func NormKey(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}
