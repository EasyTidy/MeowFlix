package main

import (
	"bytes"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/EasyTidy/MeowFlix/internal/agentclient"
)

func TestLibErrorJSONOnStderr(t *testing.T) {
	var buf bytes.Buffer
	err := &agentclient.Error{Code: "playback_busy", Message: "something is playing", Status: 409}
	code := writeLibError(&buf, err)
	if code != 3 {
		t.Fatalf("exit = %d, want 3", code)
	}
	if !strings.Contains(buf.String(), `"code":"playback_busy"`) || !strings.Contains(buf.String(), "something is playing") {
		t.Fatalf("stderr = %s", buf.String())
	}
}

// TestLibArgsParse guards the whole flag set and the argument order: a
// duplicated flag name panics inside newLibOptions (that is how
// "lib flag redefined: person" used to crash every invocation), and flags must
// work both before and after the subcommand and its query words.
func TestLibArgsParse(t *testing.T) {
	o := newLibOptions()
	cmd, tail, err := o.parse([]string{"search", "Tom Hanks", "--person", "--kind", "movie",
		"--limit", "5", "--year-from", "2000", "--table", "--source", "local"})
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if cmd != "search" || strings.Join(tail, " ") != "Tom Hanks" {
		t.Fatalf("cmd = %q, tail = %q", cmd, tail)
	}
	if !o.person || !o.table || o.kind != "movie" || o.limit != 5 || o.fromYear != 2000 || o.source != "local" {
		t.Fatalf("parsed = %+v", o)
	}

	p := newLibOptions()
	cmd, tail, err = p.parse([]string{"--source", "emby", "play", "--id", "42"})
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if cmd != "play" || len(tail) != 0 || p.id != "42" || p.source != "emby" {
		t.Fatalf("cmd = %q, tail = %q, parsed = %+v", cmd, tail, p)
	}
}

func TestGateLocalCLIRefusesWhenAIOff(t *testing.T) {
	cases := []struct {
		name string
		body string
		want string
	}{
		{"off", `{"agent_skills_enabled":false}`, "skills_disabled"},
		{"on", `{"agent_skills_enabled":true}`, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/api/status" {
					http.NotFound(w, r)
					return
				}
				w.Write([]byte(c.body))
			}))
			defer srv.Close()
			err := gateLocalCLI(agentclient.NewRemote(srv.URL, "tok"))
			if c.want == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			var e *agentclient.Error
			if !errors.As(err, &e) || e.Code != c.want {
				t.Fatalf("err = %v, want code %s", err, c.want)
			}
			if agentclient.CodeExit(e.Code) != 3 {
				t.Fatalf("exit = %d, want 3", agentclient.CodeExit(e.Code))
			}
			if !strings.Contains(e.Message, "AI") || !strings.Contains(e.Message, "开启") && !strings.Contains(e.Message, "Enable") {
				t.Fatalf("message should tell the AI how to enable: %q", e.Message)
			}
			if !strings.Contains(e.Message, srv.URL+"/open-settings/agent") {
				t.Fatalf("message should carry the direct settings link: %q", e.Message)
			}
		})
	}
}
