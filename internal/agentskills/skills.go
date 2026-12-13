// Package agentskills installs the bundled AI-agent skill into the skill
// directories of the assistants found on this machine.
//
// Detection is deliberately shallow: it only checks whether one of the
// assistant's home directories exists. Nothing is read from inside those
// directories.
package agentskills

import (
	"bytes"
	_ "embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
)

//go:embed SKILL.md
var bundled []byte

// exePlaceholder is replaced with the running binary's path when the skill is
// written, so the AI knows where this copy of MeowFlix lives instead of
// assuming a default install directory.
const exePlaceholder = "{{EXE}}"

// SkillName is the directory (and frontmatter name) written for every agent.
const SkillName = "meowflix-cli"

var (
	// ErrUnknownAgent means the id is not in the catalog.
	ErrUnknownAgent = errors.New("unknown agent")
	// ErrNotDetected means the assistant is not installed on this machine.
	ErrNotDetected = errors.New("agent is not installed")
)

// Target is one supported assistant. Dirs lists the assistant's home
// directory relative to the user's home, most likely first; the assistant
// counts as installed when any of them exists. Its skills live in
// <home>/skills, the shared Agent Skills layout.
type Target struct {
	ID   string
	Name string
	Dirs []string
}

// configDirs lists where a tool that follows the XDG layout keeps its home:
// ~/.config/<name> on Linux, %APPDATA%\<name> (or the local variant) on
// Windows, ~/Library/Application Support/<name> on macOS.
func configDirs(name string) []string {
	dirs := []string{filepath.Join(".config", name)}
	switch runtime.GOOS {
	case "windows":
		dirs = append(dirs,
			filepath.Join("AppData", "Roaming", name),
			filepath.Join("AppData", "Local", name))
	case "darwin":
		dirs = append(dirs, filepath.Join("Library", "Application Support", name))
	}
	return dirs
}

// Targets is the catalog shown in the settings page, in display order. Only
// the entries actually found on this machine are offered for configuration.
var Targets = []Target{
	{ID: "claude", Name: "Claude Code", Dirs: []string{".claude"}},
	{ID: "codex", Name: "Codex", Dirs: []string{".codex"}},
	{ID: "gemini", Name: "Gemini CLI", Dirs: []string{".gemini"}},
	{ID: "qwen", Name: "Qwen Code", Dirs: []string{".qwen"}},
	{ID: "copilot", Name: "GitHub Copilot", Dirs: []string{".copilot"}},
	{ID: "cursor", Name: "Cursor", Dirs: []string{".cursor"}},
	{ID: "windsurf", Name: "Windsurf", Dirs: []string{
		filepath.Join(".codeium", "windsurf"), ".windsurf",
	}},
	{ID: "cline", Name: "Cline", Dirs: []string{".cline"}},
	{ID: "roo", Name: "Roo Code", Dirs: []string{".roo"}},
	{ID: "kilo", Name: "Kilo Code", Dirs: []string{".kilocode", ".kilo"}},
	{ID: "continue", Name: "Continue", Dirs: []string{".continue"}},
	{ID: "codebuddy", Name: "CodeBuddy", Dirs: []string{".codebuddy"}},
	{ID: "opencode", Name: "OpenCode", Dirs: configDirs("opencode")},
	{ID: "amp", Name: "Amp", Dirs: configDirs("amp")},
	{ID: "droid", Name: "Droid", Dirs: []string{".factory"}},
	{ID: "trae", Name: "Trae", Dirs: []string{".trae"}},
	// The cross-tool location some assistants also read.
	{ID: "agents", Name: "AGENTS (cross-tool)", Dirs: []string{".agents"}},
}

// Status is one catalog entry as seen on this machine.
type Status struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Dir       string `json:"dir"`
	Detected  bool   `json:"detected"`
	Installed bool   `json:"installed"`
}

// Home returns the user's home directory, or "" when it cannot be resolved.
func Home() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return home
}

// Executable returns the path of the running binary — the same file the CLI
// lives in, whatever directory it was installed to. Empty when unknown, which
// only costs the skill its recorded path.
func Executable() string {
	path, err := os.Executable()
	if err != nil {
		return ""
	}
	return path
}

// HomeDir returns the assistant's home directory under home, or "" when the
// assistant was not found.
func HomeDir(home string, t Target) string {
	for _, dir := range t.Dirs {
		path := filepath.Join(home, dir)
		if isDir(path) {
			return path
		}
	}
	return ""
}

// SkillDir returns where t keeps its skills under home, following the
// detected home directory. An undetected assistant resolves to its first
// candidate so the status still points somewhere sensible.
func SkillDir(home string, t Target) string {
	if dir := HomeDir(home, t); dir != "" {
		return filepath.Join(dir, "skills")
	}
	if len(t.Dirs) == 0 {
		return ""
	}
	return filepath.Join(home, t.Dirs[0], "skills")
}

// List reports every catalog entry for home.
func List(home string) []Status {
	out := make([]Status, 0, len(Targets))
	for _, t := range Targets {
		detected := HomeDir(home, t) != ""
		dir := SkillDir(home, t)
		out = append(out, Status{
			ID:        t.ID,
			Name:      t.Name,
			Dir:       dir,
			Detected:  detected,
			Installed: detected && isFile(filepath.Join(dir, SkillName, "SKILL.md")),
		})
	}
	return out
}

// Skill renders the bundled skill for one binary path. An unknown path falls
// back to the bare command name; the skill still tells the model to ask the
// user where MeowFlix is installed.
func Skill(exe string) []byte {
	if exe == "" {
		exe = "meowflix"
	}
	return bytes.ReplaceAll(bundled, []byte(exePlaceholder), []byte(exe))
}

// Install writes the bundled SKILL.md for the agent with this id, pointing at
// exe — the running binary — so the agent never has to guess the install
// directory. It refuses agents that are not installed, so a typo can never
// create a stray directory.
func Install(home, id, exe string) (Status, error) {
	if home == "" {
		return Status{}, fmt.Errorf("home directory is unknown")
	}
	rendered := Skill(exe)
	for _, t := range Targets {
		if t.ID != id {
			continue
		}
		detected := HomeDir(home, t) != ""
		dir := SkillDir(home, t)
		st := Status{
			ID:        t.ID,
			Name:      t.Name,
			Dir:       dir,
			Detected:  detected,
			Installed: detected && isFile(filepath.Join(dir, SkillName, "SKILL.md")),
		}
		if !detected {
			return st, ErrNotDetected
		}
		target := filepath.Join(dir, SkillName)
		if err := os.MkdirAll(target, 0o755); err != nil {
			return st, err
		}
		if err := os.WriteFile(filepath.Join(target, "SKILL.md"), rendered, 0o644); err != nil {
			return st, err
		}
		st.Installed = true
		return st, nil
	}
	return Status{}, ErrUnknownAgent
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}
