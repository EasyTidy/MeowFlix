package skip

import (
	"encoding/json"
	"testing"
)

func fp(v float64) *float64 { return &v }

func TestTargetKeys(t *testing.T) {
	cases := []struct {
		got, want string
	}{
		{TMDBMovieKey(27205), "tmdb:27205"},
		{TMDBEpisodeKey(1396, 1, 2), "tmdb:1396:s1e2"},
		{IMDBMovieKey("tt0137523"), "imdb:tt0137523"},
		{IMDBEpisodeKey("tt0903747", 3, 10), "imdb:tt0903747:s3e10"},
		{ItemKey(4, "tv:show/e1"), "item:4:tv:show/e1"},
		{TargetKey(Target{TMDBID: 1396, Season: 1, Episode: 2}), "tmdb:1396:s1e2"},
		{TargetKey(Target{TMDBID: 27205}), "tmdb:27205"},
		{TargetKey(Target{ImdbID: "tt0903747", Season: 2, Episode: 5}), "imdb:tt0903747:s2e5"},
		{TargetKey(Target{Key: "item:1:x"}), "item:1:x"},
		{TargetKey(Target{}), ""},
	}
	for _, c := range cases {
		if c.got != c.want {
			t.Errorf("key = %q, want %q", c.got, c.want)
		}
	}
}

func TestMergePriorityByField(t *testing.T) {
	results := []ProviderResult{
		{Name: "manual", Markers: Markers{IntroStart: fp(50)}},
		{Name: "chapters", Markers: Markers{IntroStart: fp(10), IntroEnd: fp(80), OutroStart: fp(1000)}},
		{Name: "external", Markers: Markers{IntroStart: fp(11), IntroEnd: fp(81), OutroStart: fp(1010), OutroEnd: fp(1100)}},
	}
	m := MergeProviderResults(results, 0)
	if m.IntroStart == nil || *m.IntroStart != 50 {
		t.Fatalf("intro_start = %v, want manual 50", m.IntroStart)
	}
	if m.IntroEnd == nil || *m.IntroEnd != 80 {
		t.Fatalf("intro_end = %v, want chapters 80", m.IntroEnd)
	}
	if m.OutroStart == nil || *m.OutroStart != 1000 {
		t.Fatalf("outro_start = %v, want chapters 1000", m.OutroStart)
	}
	if m.OutroEnd == nil || *m.OutroEnd != 1100 {
		t.Fatalf("outro_end = %v, want external 1100", m.OutroEnd)
	}
	if m.Sources[FieldIntroStart] != "manual" || m.Sources[FieldIntroEnd] != "chapters" ||
		m.Sources[FieldOutroStart] != "chapters" || m.Sources[FieldOutroEnd] != "external" {
		t.Fatalf("sources = %+v", m.Sources)
	}
}

func TestValidateDropsInvalidFields(t *testing.T) {
	// start >= end drops the intro interval; outro end beyond runtime is dropped;
	// negative value is dropped.
	m := Validate(Markers{
		IntroStart: fp(100), IntroEnd: fp(50),
		OutroStart: fp(900), OutroEnd: fp(1200),
		Sources: map[Field]string{FieldIntroStart: "manual", FieldIntroEnd: "manual", FieldOutroStart: "chapters", FieldOutroEnd: "chapters"},
	}, 1000)
	if m.IntroStart != nil || m.IntroEnd != nil {
		t.Fatalf("invalid intro kept: %v-%v", m.IntroStart, m.IntroEnd)
	}
	if m.OutroStart == nil || *m.OutroStart != 900 || m.OutroEnd != nil {
		t.Fatalf("outro = %v-%v", m.OutroStart, m.OutroEnd)
	}
	if _, ok := m.Sources[FieldIntroStart]; ok {
		t.Fatalf("dropped field kept its source: %+v", m.Sources)
	}

	neg := Validate(Markers{IntroStart: fp(-1), IntroEnd: fp(10)}, 0)
	if neg.IntroStart != nil || neg.HasAny() {
		t.Fatalf("negative start kept: %+v", neg)
	}
	// Unknown runtime (0) must not drop fields.
	ok := Validate(Markers{IntroStart: fp(1), IntroEnd: fp(30), OutroStart: fp(5000), OutroEnd: fp(5100)}, 0)
	if ok.IntroStart == nil || ok.OutroEnd == nil {
		t.Fatalf("runtime 0 dropped fields: %+v", ok)
	}
}

func TestMarkersStatusJSON(t *testing.T) {
	m := Markers{IntroStart: fp(42), IntroEnd: fp(132), OutroStart: fp(2520), OutroEnd: fp(2640)}
	st := m.Status(KindIntro)
	b, err := json.Marshal(st)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"intro_start":42,"intro_end":132,"outro_start":2520,"outro_end":2640,"active":"intro"}`
	if string(b) != want {
		t.Fatalf("status json = %s, want %s", b, want)
	}
	empty := Markers{}
	b, _ = json.Marshal(empty.Status(""))
	if string(b) != `{}` {
		t.Fatalf("empty status json = %s", b)
	}
}
