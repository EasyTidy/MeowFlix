package ui

import (
	"errors"
	"strings"
	"testing"
)

func TestSkipMarkersGetPut(t *testing.T) {
	s, b := startTest(t)
	b.skipView = SkipMarkers{
		IntroStart: fp(42), IntroEnd: fp(132), Available: true,
		Sources: map[string]string{"intro_start": "manual", "intro_end": "chapters"},
	}
	code, body := do(t, "GET", s.URL()+"api/skip/markers?item_id=5", "", nil)
	if code != 200 {
		t.Fatalf("GET: %d %s", code, body)
	}
	for _, want := range []string{`"intro_start":42`, `"intro_end":132`, `"available":true`, `"intro_start":"manual"`} {
		if !strings.Contains(body, want) {
			t.Errorf("GET body missing %s: %s", want, body)
		}
	}

	hdr := map[string]string{"Content-Type": "application/json"}
	code, body = do(t, "PUT", s.URL()+"api/skip/markers",
		`{"item_id":5,"intro_start":10,"intro_end":60,"outro_end":null}`, hdr)
	if code != 200 {
		t.Fatalf("PUT: %d %s", code, body)
	}
	if b.savedItemID != 5 || b.savedTarget != "" {
		t.Fatalf("saved target: item=%d target=%q", b.savedItemID, b.savedTarget)
	}
	if !b.savedSkip.IntroStart.Set || b.savedSkip.IntroStart.Value == nil || *b.savedSkip.IntroStart.Value != 10 {
		t.Fatalf("saved intro_start = %+v", b.savedSkip.IntroStart)
	}
	if !b.savedSkip.IntroEnd.Set || b.savedSkip.IntroEnd.Value == nil || *b.savedSkip.IntroEnd.Value != 60 {
		t.Fatalf("saved intro_end = %+v", b.savedSkip.IntroEnd)
	}
	if b.savedSkip.OutroStart.Set {
		t.Fatalf("omitted outro_start marked set: %+v", b.savedSkip.OutroStart)
	}
	if !b.savedSkip.OutroEnd.Set || b.savedSkip.OutroEnd.Value != nil {
		t.Fatalf("explicit null outro_end = %+v", b.savedSkip.OutroEnd)
	}
}

func TestSkipMarkersPutByTargetAndValidation(t *testing.T) {
	s, b := startTest(t)
	hdr := map[string]string{"Content-Type": "application/json"}
	code, _ := do(t, "PUT", s.URL()+"api/skip/markers", `{"target":"tmdb:1","intro_start":5}`, hdr)
	if code != 200 || b.savedTarget != "tmdb:1" {
		t.Fatalf("PUT by target: %d saved=%q", code, b.savedTarget)
	}
	if code, _ := do(t, "PUT", s.URL()+"api/skip/markers", `{"intro_start":5}`, hdr); code != 400 {
		t.Fatalf("PUT without target = %d, want 400", code)
	}
	if code, _ := do(t, "GET", s.URL()+"api/skip/markers?item_id=abc", "", nil); code != 400 {
		t.Fatalf("GET invalid item_id = %d, want 400", code)
	}
	if code, _ := do(t, "GET", s.URL()+"api/skip/markers", "", nil); code != 400 {
		t.Fatalf("GET without target = %d, want 400", code)
	}
	b.skipErr = errors.New("boom")
	if code, _ := do(t, "GET", s.URL()+"api/skip/markers?item_id=5", "", nil); code != 422 {
		t.Fatalf("GET backend error = %d, want 422", code)
	}
}

func TestLocalSkipEndpoint(t *testing.T) {
	s, b := startTest(t)
	hdr := map[string]string{"Content-Type": "application/json"}
	code, body := do(t, "POST", s.URL()+"api/local/skip", `{"kind":"intro"}`, hdr)
	if code != 200 || b.localSkipV != "intro" {
		t.Fatalf("POST skip: %d %s kind=%q", code, body, b.localSkipV)
	}
	if code, _ := do(t, "POST", s.URL()+"api/local/skip", `{"kind":"recap"}`, hdr); code != 400 {
		t.Fatalf("invalid kind = %d, want 400", code)
	}
	b.localSkipErr = errors.New("nothing is playing locally")
	if code, _ := do(t, "POST", s.URL()+"api/local/skip", `{"kind":"outro"}`, hdr); code != 422 {
		t.Fatalf("skip without playback = %d, want 422", code)
	}
}

func fp(v float64) *float64 { return &v }
