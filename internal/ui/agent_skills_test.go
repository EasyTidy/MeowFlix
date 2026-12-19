package ui

import (
	"strings"
	"testing"

	"github.com/EasyTidy/MeowFlix/internal/agentskills"
)

func TestAgentSkillsOffListsButBlocksInstall(t *testing.T) {
	s, b := startTest(t)
	b.skills = []agentskills.Status{
		{ID: "claude", Name: "Claude", Dir: "/home/u/.claude/skills", Detected: true},
	}

	// The list answers while the switch is off, so the page can expand it on
	// click; only writing a skill needs the switch.
	code, body := do(t, "GET", s.URL()+"api/agent/skills", "", nil)
	if code != 200 || !strings.Contains(body, `"enabled":false`) {
		t.Fatalf("disabled list: %d %s", code, body)
	}
	if !strings.Contains(body, `"id":"claude"`) {
		t.Fatalf("disabled list should still report the assistants: %s", body)
	}
	code, body = do(t, "POST", s.URL()+"api/agent/skills/install", `{"id":"claude"}`, jsonHdr)
	if code != 403 || !strings.Contains(body, `"code":"skills_disabled"`) {
		t.Fatalf("disabled install: %d %s", code, body)
	}
	if len(b.skillCalls) != 0 {
		t.Fatalf("install reached the backend while off: %v", b.skillCalls)
	}
}

func TestAgentSkillsListAndInstall(t *testing.T) {
	s, b := startTest(t)
	b.skillsOn = true
	b.skills = []agentskills.Status{
		{ID: "claude", Name: "Claude", Dir: "D:/Users/u/.claude/skills", Detected: true},
		{ID: "cline", Name: "Cline", Dir: "D:/Users/u/.cline/skills"},
	}

	code, body := do(t, "GET", s.URL()+"api/agent/skills", "", nil)
	if code != 200 || !strings.Contains(body, `"enabled":true`) {
		t.Fatalf("list: %d %s", code, body)
	}
	if !strings.Contains(body, `"id":"claude"`) || !strings.Contains(body, `"detected":true`) {
		t.Fatalf("list missing a detected assistant: %s", body)
	}
	if strings.Contains(body, `"dir"`) || strings.Contains(body, ".claude") {
		t.Fatalf("list leaks an install path: %s", body)
	}

	// A missing assistant is reported as such rather than created.
	if code, body = do(t, "POST", s.URL()+"api/agent/skills/install", `{"id":"cline"}`, jsonHdr); code != 200 || !strings.Contains(body, `"installed":true`) {
		t.Fatalf("install: %d %s", code, body)
	}
	if len(b.skillCalls) != 1 || b.skillCalls[0] != "cline" {
		t.Fatalf("backend saw %v", b.skillCalls)
	}
}

func TestAgentSkillsInstallErrors(t *testing.T) {
	s, b := startTest(t)
	b.skillsOn = true

	if code, body := do(t, "POST", s.URL()+"api/agent/skills/install", ``, jsonHdr); code != 400 || !strings.Contains(body, `"code":"bad_request"`) {
		t.Fatalf("empty body: %d %s", code, body)
	}
	if code, body := do(t, "POST", s.URL()+"api/agent/skills/install", `{"id":"  "}`, jsonHdr); code != 400 || !strings.Contains(body, `"code":"bad_request"`) {
		t.Fatalf("blank id: %d %s", code, body)
	}

	b.skillErr = agentskills.ErrUnknownAgent
	if code, body := do(t, "POST", s.URL()+"api/agent/skills/install", `{"id":"nope"}`, jsonHdr); code != 404 || !strings.Contains(body, `"code":"unknown_agent"`) {
		t.Fatalf("unknown agent: %d %s", code, body)
	}

	b.skillErr = agentskills.ErrNotDetected
	if code, body := do(t, "POST", s.URL()+"api/agent/skills/install", `{"id":"codex"}`, jsonHdr); code != 409 || !strings.Contains(body, `"code":"not_detected"`) {
		t.Fatalf("not detected: %d %s", code, body)
	}
}

func TestStatusReportsAgentSkillsSwitch(t *testing.T) {
	s, b := startTest(t)
	_, body := do(t, "GET", s.URL()+"api/status", "", nil)
	if !strings.Contains(body, `"agent_skills_enabled":false`) {
		t.Fatalf("disabled status: %s", body)
	}
	b.skillsOn = true
	_, body = do(t, "GET", s.URL()+"api/status", "", nil)
	if !strings.Contains(body, `"agent_skills_enabled":true`) {
		t.Fatalf("enabled status: %s", body)
	}
}
