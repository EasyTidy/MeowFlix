package ui

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/EasyTidy/MeowFlix/internal/agent"
)

func watchlogID(t *testing.T, body string) int64 {
	t.Helper()
	var rec struct {
		ID        int64 `json:"id"`
		Duplicate bool  `json:"duplicate"`
	}
	if err := json.Unmarshal([]byte(body), &rec); err != nil {
		t.Fatalf("watchlog JSON: %v (%s)", err, body)
	}
	if rec.ID == 0 {
		t.Fatalf("response has no id: %s", body)
	}
	return rec.ID
}

func TestLocalWatchlogCRUD(t *testing.T) {
	s, b := startTest(t)
	b.watchlogOn = false // local UI must not be gated by the AI write switch
	api := s.URL() + "api/external-watches"

	code, body := do(t, "POST", api,
		`{"title":"Dune","year":2021,"watched_at":"2026-12-01","venue":"Cinema","venue_kind":"cinema","rating":8,"favorite":true}`,
		jsonHdr)
	if code != 200 {
		t.Fatalf("create: %d %s", code, body)
	}
	id := watchlogID(t, body)
	if !strings.Contains(body, `"title":"Dune"`) || !strings.Contains(body, `"favorite":true`) {
		t.Fatalf("create body = %s", body)
	}

	code, body = do(t, "GET", api+"?favorite=true&venue_kind=cinema", "", nil)
	if code != 200 || !strings.Contains(body, "Dune") || !strings.Contains(body, `"total":1`) {
		t.Fatalf("filtered list: %d %s", code, body)
	}

	code, body = do(t, "PATCH", fmt.Sprintf("%s/%d", api, id), `{"favorite":false,"rating":9}`, jsonHdr)
	if code != 200 || !strings.Contains(body, `"favorite":false`) && strings.Contains(body, `"favorite":true`) {
		t.Fatalf("patch: %d %s", code, body)
	}
	code, body = do(t, "PATCH", fmt.Sprintf("%s/%d", api, id), `{"favorite":false}`, jsonHdr)
	if code != 200 || !strings.Contains(body, `"rating":9`) {
		t.Fatalf("patch body = %d %s", code, body)
	}
	var rec struct {
		Favorite bool `json:"favorite"`
	}
	if err := json.Unmarshal([]byte(body), &rec); err != nil || rec.Favorite {
		t.Fatalf("patched favorite = %v (%s)", rec.Favorite, body)
	}

	// Duplicate POST returns duplicate:true and the existing id.
	code, body = do(t, "POST", api,
		`{"title":"Dune","year":2021,"watched_at":"2026-12-01","venue":"Cinema","venue_kind":"cinema"}`,
		jsonHdr)
	if code != 200 || !strings.Contains(body, `"duplicate":true`) || watchlogID(t, body) != id {
		t.Fatalf("duplicate: %d %s", code, body)
	}

	code, body = do(t, "DELETE", fmt.Sprintf("%s/%d", api, id), "", nil)
	if code != 200 && code != 204 {
		t.Fatalf("delete: %d %s", code, body)
	}
	code, body = do(t, "GET", api, "", nil)
	if code != 200 || strings.Contains(body, "Dune") {
		t.Fatalf("after delete: %d %s", code, body)
	}
	code, body = do(t, "DELETE", fmt.Sprintf("%s/%d", api, id), "", nil)
	if code != 404 || !strings.Contains(body, `"code":"not_found"`) {
		t.Fatalf("delete missing: %d %s", code, body)
	}
}

func TestAgentWatchlogWriteGate(t *testing.T) {
	s, b := startTest(t)
	agentFixture(b)
	api := s.URL() + "api/agent/external-watches"
	b.watchlogOn = false

	code, body := do(t, "POST", api, `{"title":"Dune"}`, jsonHdr)
	if code != 403 || !strings.Contains(body, `"code":"watchlog_disabled"`) {
		t.Fatalf("disabled create: %d %s", code, body)
	}
	code, body = do(t, "PATCH", api+"/1", `{"favorite":true}`, jsonHdr)
	if code != 403 || !strings.Contains(body, `"code":"watchlog_disabled"`) {
		t.Fatalf("disabled patch: %d %s", code, body)
	}
	code, body = do(t, "DELETE", api+"/1", "", nil)
	if code != 403 || !strings.Contains(body, `"code":"watchlog_disabled"`) {
		t.Fatalf("disabled delete: %d %s", code, body)
	}
	code, body = do(t, "GET", api, "", nil)
	if code != 200 || !strings.Contains(body, `"items"`) {
		t.Fatalf("read must stay available when writes are off: %d %s", code, body)
	}

	b.watchlogOn = true
	code, body = do(t, "POST", api, `{"title":"Dune"}`, jsonHdr)
	if code != 200 {
		t.Fatalf("enabled create: %d %s", code, body)
	}
	id := watchlogID(t, body)
	code, body = do(t, "PATCH", fmt.Sprintf("%s/%d", api, id), `{"favorite":true}`, jsonHdr)
	if code != 200 {
		t.Fatalf("enabled patch: %d %s", code, body)
	}
	code, body = do(t, "DELETE", fmt.Sprintf("%s/%d", api, id), "", nil)
	if code != 200 && code != 204 {
		t.Fatalf("enabled delete: %d %s", code, body)
	}
}

func TestLANWatchlogGate(t *testing.T) {
	b := &fakeBackend{path: t.TempDir() + "/meowflix.yaml", watchlogOn: true}
	agentFixture(b)
	h, tok := loopbackAgentHandler(t, b, nil)

	no := agent.LANContext{ClientIP: "192.168.31.50", Host: "192.168.31.10:18097", AllowWatchlog: false}
	rec := loopbackRequest(t, h, tok, http.MethodPost, "api/agent/external-watches", `{"title":"Dune"}`, "127.0.0.1:55555", &no)
	if rec.Code != 403 || !strings.Contains(rec.Body.String(), `"code":"watchlog_disabled"`) {
		t.Fatalf("LAN allow_watchlog=false: %d %s", rec.Code, rec.Body.String())
	}
	rec = loopbackRequest(t, h, tok, http.MethodGet, "api/agent/external-watches", "", "127.0.0.1:55555", &no)
	if rec.Code != 200 {
		t.Fatalf("LAN read with allow_watchlog=false: %d %s", rec.Code, rec.Body.String())
	}
	yes := no
	yes.AllowWatchlog = true
	rec = loopbackRequest(t, h, tok, http.MethodPost, "api/agent/external-watches", `{"title":"Dune"}`, "127.0.0.1:55555", &yes)
	if rec.Code != 200 {
		t.Fatalf("LAN allow_watchlog=true: %d %s", rec.Code, rec.Body.String())
	}

	// Direct LAN listener: allow_watchlog defaults false and gates writes.
	lan, _ := newStreamLANServer(t, LANOptions{Token: "secret"}, func(b *fakeBackend) {
		b.watchlogOn = true
	})
	code, body, _ := lanStreamRequest(t, lan.URL+"/api/agent/external-watches", "POST", "secret", `{"title":"Heat"}`, "")
	if code != 403 || !strings.Contains(body, `"code":"watchlog_disabled"`) {
		t.Fatalf("direct LAN default: %d %s", code, body)
	}
	code, body, _ = lanStreamRequest(t, lan.URL+"/api/external-watches", "GET", "secret", "", "")
	if code != 404 {
		t.Fatalf("local watchlog route exposed on LAN: %d %s", code, body)
	}
}

func TestAgentWatchlogAdultVisibility(t *testing.T) {
	s, b := startTest(t)
	agentFixture(b)
	api := s.URL() + "api/agent/external-watches"
	b.watchlogOn = true
	b.includeAdult = false

	// Creating an adult record is allowed and returns the id.
	code, body := do(t, "POST", api, `{"title":"Adult Record","is_adult":true}`, jsonHdr)
	if code != 200 {
		t.Fatalf("create adult: %d %s", code, body)
	}
	adultID := watchlogID(t, body)

	// Subsequent AI list hides it while include_adult=false.
	code, body = do(t, "GET", api, "", nil)
	if code != 200 || strings.Contains(body, "Adult Record") {
		t.Fatalf("list with include_adult=false: %d %s", code, body)
	}
	// The local UI list always shows adult records.
	code, body = do(t, "GET", s.URL()+"api/external-watches", "", nil)
	if code != 200 || !strings.Contains(body, "Adult Record") {
		t.Fatalf("local list should show adult: %d %s", code, body)
	}
	// With include_adult=true the agent list returns it again.
	b.includeAdult = true
	code, body = do(t, "GET", api, "", nil)
	if code != 200 || !strings.Contains(body, "Adult Record") {
		t.Fatalf("list with include_adult=true: %d %s", code, body)
	}
	// Hidden adult records cannot be edited by the AI while include_adult=false.
	b.includeAdult = false
	code, body = do(t, "PATCH", fmt.Sprintf("%s/%d", api, adultID), `{"favorite":true}`, jsonHdr)
	if code != 404 || !strings.Contains(body, `"code":"not_found"`) {
		t.Fatalf("agent patch hidden adult: %d %s", code, body)
	}
}

func TestWatchlogValidationErrors(t *testing.T) {
	s, b := startTest(t)
	agentFixture(b)
	b.watchlogOn = true
	for _, path := range []string{"api/external-watches", "api/agent/external-watches"} {
		for _, tc := range []struct {
			body string
			want string
		}{
			{`{"title":"   "}`, "title is required"},
			{`{"title":"X","rating":11}`, "rating"},
			{`{"title":"X","watched_at":"2026/1/1"}`, "watched_at"},
			{`{"title":"X","venue_kind":"theater"}`, "venue_kind"},
		} {
			code, body := do(t, "POST", s.URL()+path, tc.body, jsonHdr)
			if code != 400 || !strings.Contains(body, `"code":"bad_request"`) || !strings.Contains(body, tc.want) {
				t.Fatalf("%s %s: %d %s, want 400 bad_request containing %q", path, tc.body, code, body, tc.want)
			}
		}
	}
	// Invalid patch values are 400 as well.
	code, body := do(t, "POST", s.URL()+"api/external-watches", `{"title":"X"}`, jsonHdr)
	if code != 200 {
		t.Fatalf("create: %d %s", code, body)
	}
	id := watchlogID(t, body)
	code, body = do(t, "PATCH", fmt.Sprintf("%sapi/external-watches/%d", s.URL(), id), `{"rating":99}`, jsonHdr)
	if code != 400 || !strings.Contains(body, `"code":"bad_request"`) {
		t.Fatalf("bad patch: %d %s", code, body)
	}
}
