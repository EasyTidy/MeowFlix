package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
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
	if !o.person || !o.table || o.kind != "movie" || o.limit != 5 || o.fromYear != 2000 || o.source != "local" || o.target != "server" {
		t.Fatalf("parsed = %+v", o)
	}

	p := newLibOptions()
	cmd, tail, err = p.parse([]string{"--source", "emby", "play", "--id", "42", "--target", "device"})
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if cmd != "play" || len(tail) != 0 || p.id != "42" || p.source != "emby" || p.target != "device" {
		t.Fatalf("cmd = %q, tail = %q, parsed = %+v", cmd, tail, p)
	}
}

// captureRunLib redirects os.Stdout/os.Stderr while running runLib so CLI
// tests can assert on printed JSON and error output.
func captureRunLib(t *testing.T, args []string) (code int, stdout, stderr string) {
	t.Helper()
	dir := t.TempDir()
	outF, err := os.CreateTemp(dir, "stdout")
	if err != nil {
		t.Fatal(err)
	}
	errF, err := os.CreateTemp(dir, "stderr")
	if err != nil {
		t.Fatal(err)
	}
	oldOut, oldErr := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = outF, errF
	defer func() {
		os.Stdout, os.Stderr = oldOut, oldErr
		outF.Close()
		errF.Close()
	}()
	code = runLib(args)
	os.Stdout, os.Stderr = oldOut, oldErr
	out, _ := os.ReadFile(outF.Name())
	errOut, _ := os.ReadFile(errF.Name())
	return code, string(out), string(errOut)
}

func TestLibPlayTargetDevice(t *testing.T) {
	var gotMethod, gotPath string
	var gotBody map[string]any
	link := `{"target":"device","item":{"source":"local","id":"7","title":"T","kind":"movie"},` +
		`"stream_url":"http://127.0.0.1:18096/api/agent/stream/tok","subtitles":[],` +
		`"expires_at":"2026-12-21T10:15:00Z","direct_play":true,"reachable_from":"local_only"}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath = r.Method, r.URL.Path
		json.NewDecoder(r.Body).Decode(&gotBody)
		w.Write([]byte(link))
	}))
	defer srv.Close()

	code, out, errOut := captureRunLib(t, []string{"--remote", srv.URL, "--token", "tok",
		"play", "--source", "local", "--id", "7", "--target", "device"})
	if code != 0 || errOut != "" {
		t.Fatalf("exit = %d, stderr = %s", code, errOut)
	}
	if gotMethod != http.MethodPost || gotPath != "/api/agent/play" {
		t.Fatalf("request = %s %s", gotMethod, gotPath)
	}
	if gotBody["source"] != "local" || gotBody["id"] != "7" || gotBody["target"] != "device" {
		t.Fatalf("body = %v", gotBody)
	}
	var printed struct {
		Target    string `json:"target"`
		StreamURL string `json:"stream_url"`
	}
	if err := json.Unmarshal([]byte(out), &printed); err != nil {
		t.Fatalf("stdout is not JSON: %s (%v)", out, err)
	}
	if printed.Target != "device" || printed.StreamURL == "" {
		t.Fatalf("printed = %+v", printed)
	}

	// --table still prints the StreamLink as JSON rather than a table.
	code, out, errOut = captureRunLib(t, []string{"--remote", srv.URL, "--token", "tok", "--table",
		"play", "--source", "local", "--id", "7", "--target", "device"})
	if code != 0 || errOut != "" {
		t.Fatalf("table exit = %d, stderr = %s", code, errOut)
	}
	if err := json.Unmarshal([]byte(out), &printed); err != nil || printed.Target != "device" {
		t.Fatalf("table stdout = %s err %v", out, err)
	}
}

func TestLibStreamDisabledExitCode(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusForbidden)
		w.Write([]byte(`{"error":"stream links are disabled","code":"stream_disabled"}`))
	}))
	defer srv.Close()

	code, out, errOut := captureRunLib(t, []string{"--remote", srv.URL, "--token", "tok",
		"play", "--source", "local", "--id", "7", "--target", "device"})
	if code != 3 {
		t.Fatalf("exit = %d, want 3 (stderr = %s)", code, errOut)
	}
	if out != "" || !strings.Contains(errOut, `"code":"stream_disabled"`) {
		t.Fatalf("stdout = %q stderr = %q", out, errOut)
	}
}

func TestLibPlayRejectsBadTarget(t *testing.T) {
	requests := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		w.Write([]byte(`{}`))
	}))
	defer srv.Close()

	code, out, errOut := captureRunLib(t, []string{"--remote", srv.URL, "--token", "tok",
		"play", "--source", "local", "--id", "7", "--target", "phone"})
	if code != 1 {
		t.Fatalf("exit = %d, want 1 (stderr = %s)", code, errOut)
	}
	if requests != 0 {
		t.Fatalf("server received %d requests, want 0", requests)
	}
	if out != "" || !strings.Contains(errOut, `"code":"bad_request"`) {
		t.Fatalf("stdout = %q stderr = %q", out, errOut)
	}
}

func TestLibPlayDefaultServerTarget(t *testing.T) {
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/agent/play" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		json.NewDecoder(r.Body).Decode(&gotBody)
		w.Write([]byte(`{"now_playing":{"playing":true}}`))
	}))
	defer srv.Close()

	code, out, errOut := captureRunLib(t, []string{"--remote", srv.URL, "--token", "tok",
		"play", "--source", "local", "--id", "7", "--from-start"})
	if code != 0 || errOut != "" {
		t.Fatalf("exit = %d, stderr = %s", code, errOut)
	}
	if gotBody["source"] != "local" || gotBody["id"] != "7" || gotBody["from_start"] != true {
		t.Fatalf("body = %v", gotBody)
	}
	if target, ok := gotBody["target"]; ok && target != "server" {
		t.Fatalf("default target = %v, want server", target)
	}
	if !strings.Contains(out, `"now_playing"`) {
		t.Fatalf("stdout = %s", out)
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
