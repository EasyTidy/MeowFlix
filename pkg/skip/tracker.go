package skip

import (
	"math"
	"sync"
)

// Notify messages shown in the player when a segment is skipped.
const (
	NotifyIntroSkipped = "已跳过片头"
	NotifyOutroSkipped = "已跳过片尾"
)

const (
	// fastPollWindow is how many seconds before a marker the poll interval
	// drops to the fast value so the jump lands within about a second.
	fastPollWindow = 15.0
	// outroTail seconds from the end to seek to when skipping outro.
	outroTail = 0.5
)

// Decision is the action the playback loop should take. Kind "" means no-op.
type Decision struct {
	Kind   Kind
	SeekTo float64
	Notify string
}

// Tracker applies marker rules to one playback session. It is safe for
// concurrent use: the playback loop calls Observe and the now-playing /
// manual-skip paths read Active and call Manual.
type Tracker struct {
	markers   Markers
	autoIntro bool
	autoOutro bool

	mu      sync.Mutex
	skipped map[Kind]bool
}

// NewTracker builds a tracker. autoIntro/autoOutro gate Observe; Manual
// ignores them.
func NewTracker(m Markers, autoIntro, autoOutro bool) *Tracker {
	return &Tracker{
		markers:   m,
		autoIntro: autoIntro,
		autoOutro: autoOutro,
		skipped:   map[Kind]bool{},
	}
}

// Markers returns the tracker's merged markers.
func (t *Tracker) Markers() Markers { return t.markers }

// Observe checks the current position and returns a skip decision at most
// once per interval. duration is used for the outro target and may be 0.
func (t *Tracker) Observe(pos, dur float64) Decision {
	t.mu.Lock()
	defer t.mu.Unlock()
	m := t.markers
	if t.autoIntro && m.IntroStart != nil && m.IntroEnd != nil &&
		pos >= *m.IntroStart && pos < *m.IntroEnd && !t.skipped[KindIntro] {
		t.skipped[KindIntro] = true
		return Decision{Kind: KindIntro, SeekTo: *m.IntroEnd, Notify: NotifyIntroSkipped}
	}
	if t.autoOutro && m.OutroStart != nil && pos >= *m.OutroStart && !t.skipped[KindOutro] {
		to, ok := outroSeek(*m.OutroStart, m.OutroEnd, dur)
		if !ok {
			return Decision{}
		}
		t.skipped[KindOutro] = true
		return Decision{Kind: KindOutro, SeekTo: to, Notify: NotifyOutroSkipped}
	}
	return Decision{}
}

// outroSeek computes where skipping the outro lands: near the end when the
// duration is known (so playback finishes naturally / auto-next fires), else
// at the recorded outro end.
func outroSeek(start float64, end *float64, dur float64) (float64, bool) {
	if dur > 0 {
		to := math.Max(start, dur-outroTail)
		if to > dur {
			to = dur
		}
		return to, true
	}
	if end != nil {
		return *end, true
	}
	return 0, false
}

// Manual applies the skip button: it does not check the latch.
func (t *Tracker) Manual(kind Kind, dur float64) (Decision, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	m := t.markers
	switch kind {
	case KindIntro:
		if m.IntroStart == nil || m.IntroEnd == nil {
			return Decision{}, false
		}
		t.skipped[KindIntro] = true
		return Decision{Kind: KindIntro, SeekTo: *m.IntroEnd, Notify: NotifyIntroSkipped}, true
	case KindOutro:
		if m.OutroStart == nil {
			return Decision{}, false
		}
		to, ok := outroSeek(*m.OutroStart, m.OutroEnd, dur)
		if !ok {
			return Decision{}, false
		}
		t.skipped[KindOutro] = true
		return Decision{Kind: KindOutro, SeekTo: to, Notify: NotifyOutroSkipped}, true
	default:
		return Decision{}, false
	}
}

// Active reports which interval pos is in (for the now-playing bar's button).
func (t *Tracker) Active(pos float64) Kind {
	m := t.markers
	if m.IntroStart != nil && m.IntroEnd != nil && pos >= *m.IntroStart && pos < *m.IntroEnd {
		return KindIntro
	}
	if m.OutroStart != nil && pos >= *m.OutroStart {
		return KindOutro
	}
	return ""
}

// FastPoll reports whether the next poll should use the 1s interval: an
// unlatched interval is within fastPollWindow before its start or inside it.
func (t *Tracker) FastPoll(pos float64) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	m := t.markers
	if !t.skipped[KindIntro] && m.IntroStart != nil && m.IntroEnd != nil &&
		pos >= *m.IntroStart-fastPollWindow && pos < *m.IntroEnd {
		return true
	}
	if !t.skipped[KindOutro] && m.OutroStart != nil &&
		pos >= *m.OutroStart-fastPollWindow && (m.OutroEnd == nil || pos < *m.OutroEnd) {
		return true
	}
	return false
}
