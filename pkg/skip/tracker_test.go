package skip

import "testing"

func introOnly() Markers {
	return Markers{IntroStart: fp(42), IntroEnd: fp(132)}
}

func TestObserveSkipsIntroOnce(t *testing.T) {
	tr := NewTracker(introOnly(), true, true)
	if d := tr.Observe(10, 1000); d.Kind != "" {
		t.Fatalf("before intro should not act: %+v", d)
	}
	d := tr.Observe(42, 1000)
	if d.Kind != KindIntro || d.SeekTo != 132 {
		t.Fatalf("at intro start: %+v", d)
	}
	if d.Notify == "" {
		t.Fatal("intro skip should carry a notify message")
	}
	// Latched: a second observation inside the interval does nothing, even
	// after the user seeks back.
	if again := tr.Observe(60, 1000); again.Kind != "" {
		t.Fatalf("intro skipped twice: %+v", again)
	}
	if atEnd := tr.Observe(132, 1000); atEnd.Kind != "" {
		t.Fatalf("intro_end is exclusive: %+v", atEnd)
	}
}

func TestObserveSkipsOutroToEnd(t *testing.T) {
	m := Markers{OutroStart: fp(500), OutroEnd: fp(560)}
	tr := NewTracker(m, true, true)
	if d := tr.Observe(499, 1000); d.Kind != "" {
		t.Fatalf("before outro: %+v", d)
	}
	d := tr.Observe(500, 1000)
	if d.Kind != KindOutro || d.SeekTo != 999.5 {
		t.Fatalf("outro decision = %+v, want seek 999.5", d)
	}
	if again := tr.Observe(501, 1000); again.Kind != "" {
		t.Fatalf("outro skipped twice: %+v", again)
	}
}

func TestObserveOutroWithoutDurationUsesEnd(t *testing.T) {
	tr := NewTracker(Markers{OutroStart: fp(500), OutroEnd: fp(560)}, true, true)
	d := tr.Observe(500, 0)
	if d.Kind != KindOutro || d.SeekTo != 560 {
		t.Fatalf("duration 0 decision = %+v", d)
	}
	tr2 := NewTracker(Markers{OutroStart: fp(500)}, true, true)
	if d := tr2.Observe(500, 0); d.Kind != "" {
		t.Fatalf("duration 0 without outro_end must not act: %+v", d)
	}
	if d := tr2.Observe(500, 1000); d.Kind != KindOutro || d.SeekTo != 999.5 {
		t.Fatalf("duration known decision = %+v", d)
	}
}

func TestObserveNoMarkersNoop(t *testing.T) {
	tr := NewTracker(Markers{}, true, true)
	for _, pos := range []float64{0, 30, 500, 999} {
		if d := tr.Observe(pos, 1000); d.Kind != "" {
			t.Fatalf("no markers acted at %v: %+v", pos, d)
		}
	}
}

func TestObserveRespectsAutoFlags(t *testing.T) {
	m := Markers{IntroStart: fp(10), IntroEnd: fp(60), OutroStart: fp(500), OutroEnd: fp(560)}
	tr := NewTracker(m, false, false)
	if d := tr.Observe(20, 1000); d.Kind != "" {
		t.Fatalf("auto intro off still skipped: %+v", d)
	}
	if d := tr.Observe(510, 1000); d.Kind != "" {
		t.Fatalf("auto outro off still skipped: %+v", d)
	}
	// Manual buttons still work when automatic skipping is disabled.
	if d, ok := tr.Manual(KindIntro, 1000); !ok || d.SeekTo != 60 {
		t.Fatalf("manual with auto off = %+v %v", d, ok)
	}
}

func TestManualSkip(t *testing.T) {
	tr := NewTracker(Markers{IntroStart: fp(10), IntroEnd: fp(60), OutroStart: fp(900), OutroEnd: fp(960)}, true, true)
	d, ok := tr.Manual(KindIntro, 1000)
	if !ok || d.Kind != KindIntro || d.SeekTo != 60 {
		t.Fatalf("manual intro = %+v %v", d, ok)
	}
	d, ok = tr.Manual(KindOutro, 1000)
	if !ok || d.Kind != KindOutro || d.SeekTo != 999.5 {
		t.Fatalf("manual outro = %+v %v", d, ok)
	}
	empty := NewTracker(Markers{}, true, true)
	if _, ok := empty.Manual(KindIntro, 1000); ok {
		t.Fatal("manual skip without markers should fail")
	}
}

func TestActive(t *testing.T) {
	tr := NewTracker(Markers{IntroStart: fp(10), IntroEnd: fp(60), OutroStart: fp(500), OutroEnd: fp(560)}, true, true)
	if got := tr.Active(9); got != "" {
		t.Fatalf("active(9) = %q", got)
	}
	if got := tr.Active(10); got != KindIntro {
		t.Fatalf("active(10) = %q", got)
	}
	if got := tr.Active(60); got != "" {
		t.Fatalf("active(60) = %q", got)
	}
	if got := tr.Active(499); got != "" {
		t.Fatalf("active(499) = %q", got)
	}
	if got := tr.Active(500); got != KindOutro {
		t.Fatalf("active(500) = %q", got)
	}
}

func TestFastPoll(t *testing.T) {
	tr := NewTracker(Markers{IntroStart: fp(100), IntroEnd: fp(160), OutroStart: fp(900), OutroEnd: fp(960)}, true, true)
	if tr.FastPoll(80) {
		t.Fatal("80 is more than 15s before intro")
	}
	if !tr.FastPoll(85) {
		t.Fatal("85 is within 15s before intro")
	}
	if !tr.FastPoll(159) {
		t.Fatal("159 is inside intro")
	}
	if tr.FastPoll(160) {
		t.Fatal("160 is after intro")
	}
	if !tr.FastPoll(885) {
		t.Fatal("885 is within 15s before outro")
	}
	if !tr.FastPoll(959) {
		t.Fatal("959 is inside outro")
	}
	// After the intro has been skipped the intro window no longer fast-polls.
	tr.Observe(100, 1000)
	if tr.FastPoll(120) {
		t.Fatal("skipped intro should not fast poll")
	}
}

func TestTrackerBoundaries(t *testing.T) {
	tr := NewTracker(Markers{IntroStart: fp(0), IntroEnd: fp(30)}, true, true)
	if d := tr.Observe(0, 100); d.Kind != KindIntro || d.SeekTo != 30 {
		t.Fatalf("intro at 0: %+v", d)
	}
	// Outro start as the very first position still triggers.
	tr2 := NewTracker(Markers{OutroStart: fp(0), OutroEnd: fp(10)}, true, true)
	if d := tr2.Observe(0, 100); d.Kind != KindOutro || d.SeekTo != 99.5 {
		t.Fatalf("outro at 0: %+v", d)
	}
}
