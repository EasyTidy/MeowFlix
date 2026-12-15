package skip

import "testing"

func TestMatchChaptersTitles(t *testing.T) {
	chapters := []Chapter{
		{Start: 0, End: 15, Title: "Cold Open"},
		{Start: 15, End: 95, Title: "Opening Credits"},
		{Start: 95, End: 600, Title: "Main Story"},
		{Start: 600, End: 660, Title: "End Credits"},
	}
	m := MatchChapters(chapters)
	if m.IntroStart == nil || *m.IntroStart != 15 || m.IntroEnd == nil || *m.IntroEnd != 95 {
		t.Fatalf("intro = %v-%v", m.IntroStart, m.IntroEnd)
	}
	if m.OutroStart == nil || *m.OutroStart != 600 || m.OutroEnd == nil || *m.OutroEnd != 660 {
		t.Fatalf("outro = %v-%v", m.OutroStart, m.OutroEnd)
	}
	if m.SourceName(FieldIntroStart) != "chapters" || m.SourceName(FieldOutroEnd) != "chapters" {
		t.Fatalf("sources = %+v", m.Sources)
	}
}

func TestMatchChaptersChineseAndCase(t *testing.T) {
	m := MatchChapters([]Chapter{
		{Start: 1, End: 2, Title: "片头"},
		{Start: 10, End: 20, Title: "OP"},
		{Start: 500, End: 540, Title: "片尾曲"},
	})
	if m.IntroStart == nil || *m.IntroStart != 1 || m.IntroEnd == nil || *m.IntroEnd != 2 {
		t.Fatalf("片头 not matched: %+v", m)
	}
	if m.OutroStart == nil || *m.OutroStart != 500 || m.OutroEnd == nil || *m.OutroEnd != 540 {
		t.Fatalf("片尾 not matched: %+v", m)
	}

	upper := MatchChapters([]Chapter{
		{Start: 3, End: 13, Title: "INTRO"},
		{Start: 30, End: 40, Title: "OUTRO"},
	})
	if upper.IntroStart == nil || *upper.IntroStart != 3 || upper.OutroStart == nil || *upper.OutroStart != 30 {
		t.Fatalf("case-insensitive match failed: %+v", upper)
	}
}

func TestMatchChaptersIgnoresUnrelatedAndTakesFirst(t *testing.T) {
	m := MatchChapters([]Chapter{
		{Start: 0, End: 10, Title: "Chapter 1"},
		{Start: 10, End: 20, Title: "Intro"},
		{Start: 20, End: 30, Title: "Intro 2"},
		{Start: 100, End: 110, Title: "Ending"},
		{Start: 110, End: 120, Title: "Credits"},
	})
	if m.IntroStart == nil || *m.IntroStart != 10 || *m.IntroEnd != 20 {
		t.Fatalf("first intro should win: %+v", m)
	}
	if m.OutroStart == nil || *m.OutroStart != 100 || *m.OutroEnd != 110 {
		t.Fatalf("first outro should win: %+v", m)
	}
	none := MatchChapters([]Chapter{{Start: 0, End: 5, Title: "Chapter 1"}, {Title: ""}})
	if none.HasAny() {
		t.Fatalf("unrelated chapters matched: %+v", none)
	}
}
