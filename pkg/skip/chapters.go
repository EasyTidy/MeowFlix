package skip

import (
	"regexp"
	"strings"
)

// Chapter is one ffprobe chapter entry of a media file.
type Chapter struct {
	Start float64
	End   float64
	Title string
}

var (
	introTitleRe = regexp.MustCompile(`(?i)intro|opening|片头`)
	outroTitleRe = regexp.MustCompile(`(?i)outro|ending|credits|片尾`)
)

// MatchChapters turns ffprobe chapters into markers by title. Only explicit
// title matches are used (no duration guessing); the first matching chapter
// wins. "Opening Credits" matches intro because intro is checked first.
func MatchChapters(chapters []Chapter) Markers {
	m := Markers{Sources: map[Field]string{}}
	var introDone, outroDone bool
	for _, c := range chapters {
		title := strings.TrimSpace(c.Title)
		if title == "" {
			continue
		}
		if !introDone && introTitleRe.MatchString(title) {
			introDone = true
			m.IntroStart = Ptr(c.Start)
			m.IntroEnd = Ptr(c.End)
			m.Sources[FieldIntroStart] = "chapters"
			m.Sources[FieldIntroEnd] = "chapters"
			continue
		}
		if !outroDone && outroTitleRe.MatchString(title) {
			outroDone = true
			m.OutroStart = Ptr(c.Start)
			m.OutroEnd = Ptr(c.End)
			m.Sources[FieldOutroStart] = "chapters"
			m.Sources[FieldOutroEnd] = "chapters"
		}
	}
	return m
}
