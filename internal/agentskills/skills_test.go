package agentskills

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCatalogCoversCommonAssistants(t *testing.T) {
	seen := map[string]bool{}
	for _, target := range Targets {
		if target.ID == "" || target.Name == "" || len(target.Dirs) == 0 {
			t.Fatalf("incomplete target: %+v", target)
		}
		if seen[target.ID] {
			t.Fatalf("duplicate id %q", target.ID)
		}
		seen[target.ID] = true
	}
	for _, id := range []string{"claude", "codex", "gemini", "cursor", "cline", "continue", "codebuddy", "opencode", "windsurf"} {
		if !seen[id] {
			t.Fatalf("catalog is missing %q", id)
		}
	}
}

func TestDetectionFollowsTheExistingHome(t *testing.T) {
	home := t.TempDir()
	// Windsurf has two possible homes; only the second one exists here.
	if err := os.MkdirAll(filepath.Join(home, ".windsurf"), 0o755); err != nil {
		t.Fatal(err)
	}
	var st Status
	for _, s := range List(home) {
		if s.ID == "windsurf" {
			st = s
		}
	}
	if !st.Detected {
		t.Fatalf("windsurf not detected: %+v", st)
	}
	if !strings.HasSuffix(st.Dir, filepath.Join(".windsurf", "skills")) {
		t.Fatalf("dir should follow the home that exists: %q", st.Dir)
	}
}

func TestListDetectsInstalledAssistants(t *testing.T) {
	home := t.TempDir()
	for _, dir := range []string{".claude", ".codex"} {
		if err := os.Mkdir(filepath.Join(home, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	got := map[string]Status{}
	for _, st := range List(home) {
		got[st.ID] = st
	}
	if !got["claude"].Detected || !got["codex"].Detected {
		t.Fatalf("expected claude and codex detected: %+v", got)
	}
	if got["cline"].Detected || got["continue"].Detected {
		t.Fatalf("unexpected detection: %+v", got)
	}
	if got["claude"].Installed {
		t.Fatalf("nothing installed yet: %+v", got["claude"])
	}
	if !strings.HasSuffix(got["claude"].Dir, filepath.Join(".claude", "skills")) {
		t.Fatalf("dir = %q", got["claude"].Dir)
	}
}

func TestInstallWritesBundledSkill(t *testing.T) {
	home := t.TempDir()
	if err := os.Mkdir(filepath.Join(home, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}

	const exe = "/opt/meowflix/meowflix"
	st, err := Install(home, "claude", exe)
	if err != nil {
		t.Fatal(err)
	}
	if !st.Installed {
		t.Fatalf("status = %+v", st)
	}
	raw, err := os.ReadFile(filepath.Join(home, ".claude", "skills", SkillName, "SKILL.md"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for _, want := range []string{"name: meowflix-cli", "lib overview", "daemon_not_running", exe} {
		if !strings.Contains(text, want) {
			t.Fatalf("skill is missing %q", want)
		}
	}
	if strings.Contains(text, "{{EXE}}") {
		t.Fatal("install must fill in the binary path")
	}

	// A second run overwrites (updates) the file instead of failing.
	if _, err := Install(home, "claude", exe); err != nil {
		t.Fatal(err)
	}
	for _, s := range List(home) {
		if s.ID == "claude" && !s.Installed {
			t.Fatalf("installed flag lost: %+v", s)
		}
	}
}

func TestInstallRejectsUnknownAndMissingAgents(t *testing.T) {
	home := t.TempDir()
	if _, err := Install(home, "nope", ""); !errors.Is(err, ErrUnknownAgent) {
		t.Fatalf("err = %v", err)
	}
	if _, err := Install(home, "codex", ""); !errors.Is(err, ErrNotDetected) {
		t.Fatalf("err = %v", err)
	}
	if _, err := os.Stat(filepath.Join(home, ".codex")); !os.IsNotExist(err) {
		t.Fatal("install must not create the assistant's home directory")
	}
}

func TestSkillRendersRecordedAndUnknownPaths(t *testing.T) {
	// A custom install directory is written verbatim.
	text := string(Skill(`D:\Apps\MeowFlix\meowflix.exe`))
	if !strings.Contains(text, `D:\Apps\MeowFlix\meowflix.exe`) {
		t.Fatal("rendered skill lost the binary path")
	}
	// Without a path the skill still names the command and keeps the
	// "ask the user" fallback.
	fallback := string(Skill(""))
	if strings.Contains(fallback, "{{EXE}}") || !strings.Contains(fallback, `"meowflix" lib overview`) {
		t.Fatalf("fallback render is broken:\n%s", fallback[:200])
	}
}

func TestBundledSkillIsShippable(t *testing.T) {
	text := string(bundled)
	if !strings.HasPrefix(strings.TrimSpace(text), "---\nname: meowflix-cli") {
		t.Fatal("SKILL.md must start with YAML frontmatter naming the skill")
	}
	if !strings.Contains(text, exePlaceholder) {
		t.Fatal("SKILL.md must carry the binary-path placeholder")
	}
	if !strings.Contains(text, "问用户") {
		t.Fatal("SKILL.md must tell the model to ask the user when the path is wrong")
	}
	if !strings.Contains(text, "skills_disabled") || !strings.Contains(text, "开启 AI 功能") {
		t.Fatal("SKILL.md must explain the skills_disabled error and how to enable AI features")
	}
}

func TestBundledSkillCoversWatchlog(t *testing.T) {
	text := string(bundled)
	for _, want := range []string{"观影记录", "add_external_watch", "list_external_watches", "watchlog_disabled", "agent.watchlog.enabled"} {
		if !strings.Contains(text, want) {
			t.Fatalf("SKILL.md is missing %q", want)
		}
	}
}
