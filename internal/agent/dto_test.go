package agent

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestTruncateCountsRunes(t *testing.T) {
	if got := Truncate("一二三四五", 3); got != "一二三" {
		t.Fatalf("truncate = %q", got)
	}
	if got := Truncate("短", 10); got != "短" {
		t.Fatalf("short string changed: %q", got)
	}
}

func TestCapListTruncates(t *testing.T) {
	l := &List{Items: make([]Item, 0, 200), Limit: 50}
	for i := 0; i < 200; i++ {
		l.Items = append(l.Items, Item{Source: "local", ID: "1", Title: strings.Repeat("片", 200)})
	}
	CapList(l, 4096)
	if !l.Truncated || len(l.Items) == 0 {
		t.Fatalf("truncated=%v items=%d", l.Truncated, len(l.Items))
	}
	raw, err := json.Marshal(l)
	if err != nil || len(raw) > 4096 {
		t.Fatalf("encoded size = %d (%v)", len(raw), err)
	}
}

func TestItemJSONHasNoPaths(t *testing.T) {
	raw, _ := json.Marshal(Item{Source: "local", ID: "7", Title: "T"})
	for _, banned := range []string{"paths", "poster", "backdrop", "url"} {
		if strings.Contains(string(raw), banned) {
			t.Fatalf("item JSON leaks %q: %s", banned, raw)
		}
	}
}

func TestNowPlayingPrivateJSONShape(t *testing.T) {
	// Masked session: exactly the placeholder, no id/title/source fields.
	raw, err := json.Marshal(NowPlaying{Playing: true, Private: true})
	if err != nil || string(raw) != `{"playing":true,"private":true}` {
		t.Fatalf("masked now_playing = %s (%v)", raw, err)
	}
	// Idle session: private is omitted, playing is always present.
	raw, _ = json.Marshal(NowPlaying{})
	if string(raw) != `{"playing":false}` {
		t.Fatalf("idle now_playing = %s", raw)
	}
	// Public session: private stays omitted (omitempty).
	raw, _ = json.Marshal(NowPlaying{Playing: true, Source: "local", ID: "1", Title: "T"})
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil || m["playing"] != true || m["id"] != "1" || m["title"] != "T" {
		t.Fatalf("public now_playing = %s (%v)", raw, err)
	}
	if _, ok := m["private"]; ok {
		t.Fatalf("public now_playing must omit private: %s", raw)
	}
}
