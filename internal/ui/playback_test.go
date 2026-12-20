package ui

import (
	"errors"
	"strings"
	"testing"
)

func TestPlaybackSessionCreateRoute(t *testing.T) {
	s, b := startTest(t)
	hdr := map[string]string{"Content-Type": "application/json"}
	b.playSessionRes = &PlaybackSession{
		ID: "s1", ItemID: 7, Title: "Movie", MediaURL: "/m.mkv",
		Position: 12, Player: "builtin", QueueLen: 1, QueueIndex: 0,
	}
	code, body := do(t, "POST", s.URL()+"api/playback/sessions", `{"item_id":7}`, hdr)
	if code != 200 {
		t.Fatalf("create session: %d %s", code, body)
	}
	for _, want := range []string{`"id":"s1"`, `"media_url":"/m.mkv"`, `"position":12`, `"player":"builtin"`} {
		if !strings.Contains(body, want) {
			t.Fatalf("create response missing %s: %s", want, body)
		}
	}
	if b.playSessionReq.ItemID != 7 {
		t.Fatalf("backend got item_id %d, want 7", b.playSessionReq.ItemID)
	}
	for _, bad := range []string{`{"item_id":0}`, `not json`} {
		if code, resp := do(t, "POST", s.URL()+"api/playback/sessions", bad, hdr); code != 400 {
			t.Fatalf("bad create %q: %d %s, want 400", bad, code, resp)
		}
	}
}

func TestPlaybackSessionGetMissing(t *testing.T) {
	s, b := startTest(t)
	b.playSessionErr = ErrPlaybackSessionNotFound
	if code, body := do(t, "GET", s.URL()+"api/playback/sessions/nope", "", nil); code != 404 {
		t.Fatalf("missing session: %d %s, want 404", code, body)
	}
}

func TestPlaybackProgressStale(t *testing.T) {
	s, b := startTest(t)
	hdr := map[string]string{"Content-Type": "application/json"}
	b.playProgressErr = ErrPlaybackSessionStale
	code, body := do(t, "POST", s.URL()+"api/playback/sessions/s1/progress",
		`{"position":10,"duration":100,"state":"playing"}`, hdr)
	if code != 410 {
		t.Fatalf("stale progress: %d %s, want 410", code, body)
	}
}

func TestPlaybackProgressSkipAction(t *testing.T) {
	s, b := startTest(t)
	hdr := map[string]string{"Content-Type": "application/json"}
	b.playProgressRes = PlaybackProgressResult{
		Skip:   &PlaybackSkipAction{Kind: "intro", SeekTo: 90, Notify: "skipped intro"},
		PollMS: 1000,
	}
	code, body := do(t, "POST", s.URL()+"api/playback/sessions/s1/progress",
		`{"position":15,"duration":100,"state":"playing"}`, hdr)
	if code != 200 {
		t.Fatalf("progress: %d %s", code, body)
	}
	for _, want := range []string{`"kind":"intro"`, `"seek_to":90`, `"poll_ms":1000`} {
		if !strings.Contains(body, want) {
			t.Fatalf("progress response missing %s: %s", want, body)
		}
	}
	if b.playProgressReq.Position != 15 || b.playProgressReq.Duration != 100 {
		t.Fatalf("backend progress = %+v", b.playProgressReq)
	}
	if code, resp := do(t, "POST", s.URL()+"api/playback/sessions/s1/progress",
		`{"position":1,"state":"bogus"}`, hdr); code != 400 {
		t.Fatalf("bogus state: %d %s, want 400", code, resp)
	}
}

func TestPlaybackStopAllowsEmptyBody(t *testing.T) {
	s, b := startTest(t)
	hdr := map[string]string{"Content-Type": "application/json"}
	code, body := do(t, "POST", s.URL()+"api/playback/sessions/s1/stop", "", hdr)
	if code != 200 {
		t.Fatalf("stop: %d %s", code, body)
	}
	if b.playStopID != "s1" || b.playStopPos != 0 || b.playStopDur != 0 {
		t.Fatalf("stop recorded id=%q pos=%v dur=%v", b.playStopID, b.playStopPos, b.playStopDur)
	}
	b.playStopErr = errors.New("boom")
	if code, _ := do(t, "POST", s.URL()+"api/playback/sessions/s2/stop", `{"position":5}`, hdr); code != 422 {
		t.Fatalf("stop error: %d, want 422", code)
	}
}

func TestLocalPlaystateBuiltinConflict(t *testing.T) {
	s, b := startTest(t)
	hdr := map[string]string{"Content-Type": "application/json"}
	b.localPlaystateErr = ErrBuiltinControlled
	code, body := do(t, "POST", s.URL()+"api/local/playstate", `{"command":"PlayPause"}`, hdr)
	if code != 409 {
		t.Fatalf("playstate during builtin: %d %s, want 409", code, body)
	}
}

func TestPlaybackSessionNextDoneRoute(t *testing.T) {
	s, b := startTest(t)
	hdr := map[string]string{"Content-Type": "application/json"}
	b.playAdvanceRes = &PlaybackSession{ID: "s1", ItemID: 9, Title: "Next", MediaURL: "/n.mkv", Player: "builtin", QueueLen: 2, QueueIndex: 1}
	code, body := do(t, "POST", s.URL()+"api/playback/sessions/s1/next", `{"position":96,"duration":100}`, hdr)
	if code != 200 || !strings.Contains(body, `"media_url":"/n.mkv"`) || b.playAdvanceReq.delta != 1 || b.playAdvanceReq.pos != 96 {
		t.Fatalf("next: %d %s req=%+v", code, body, b.playAdvanceReq)
	}
	b.playAdvanceRes = nil
	code, body = do(t, "POST", s.URL()+"api/playback/sessions/s1/next", "", hdr)
	if code != 200 || !strings.Contains(body, `"done":true`) {
		t.Fatalf("next done: %d %s", code, body)
	}
	b.playAdvanceErr = ErrPlaybackSessionNoSibling
	if code, _ := do(t, "POST", s.URL()+"api/playback/sessions/s1/previous", "", hdr); code != 409 {
		t.Fatalf("previous at first: %d, want 409", code)
	}
}

func TestPlaybackSessionSkipRoute(t *testing.T) {
	s, b := startTest(t)
	hdr := map[string]string{"Content-Type": "application/json"}
	b.playSkipRes = PlaybackSkipAction{Kind: "intro", SeekTo: 90, Notify: "skipped"}
	code, body := do(t, "POST", s.URL()+"api/playback/sessions/s1/skip", `{"kind":"intro"}`, hdr)
	if code != 200 || !strings.Contains(body, `"seek_to":90`) || b.playSkipKind != "intro" {
		t.Fatalf("skip: %d %s", code, body)
	}
	b.playSkipErr = ErrPlaybackSessionNoSkip
	if code, _ := do(t, "POST", s.URL()+"api/playback/sessions/s1/skip", `{"kind":"outro"}`, hdr); code != 409 {
		t.Fatalf("no skip: %d, want 409", code)
	}
	if code, _ := do(t, "POST", s.URL()+"api/playback/sessions/s1/skip", `{"kind":"bogus"}`, hdr); code != 400 {
		t.Fatalf("bad kind: %d, want 400", code)
	}
}
