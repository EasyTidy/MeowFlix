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
