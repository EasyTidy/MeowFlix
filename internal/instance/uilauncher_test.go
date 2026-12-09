package instance

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/EasyTidy/MeowFlix/internal/uidir"
)

// TestUIExecutableRespectsShell covers the ui.shell switch: web never launches
// the Flutter process (the embedded page behaviour is unchanged), auto and
// flutter use the versioned directory when it exists, and a missing or unsafe
// version falls back to the browser.
func TestUIExecutableRespectsShell(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "meowflix")
	if runtime.GOOS == "windows" {
		exe += ".exe"
	}
	version := "v1.2.3"

	uiDir := filepath.Join(dir, uidir.DirName(version))
	binary := filepath.Join(uiDir, uidir.ExecutablePaths()[0])
	if err := os.MkdirAll(filepath.Dir(binary), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(binary, []byte("shell"), 0o755); err != nil {
		t.Fatal(err)
	}

	if got := UIExecutable(exe, "web", version); got != "" {
		t.Fatalf("ui.shell=web returned %q; must keep the embedded page", got)
	}
	if got := UIExecutable(exe, "auto", version); got != binary {
		t.Fatalf("auto = %q, want %q", got, binary)
	}
	if got := UIExecutable(exe, "flutter", version); got != binary {
		t.Fatalf("flutter = %q, want %q", got, binary)
	}
	if got := UIExecutable(exe, "auto", "v9.9.9"); got != "" {
		t.Fatalf("missing version returned %q, want fallback", got)
	}
	if got := UIExecutable(exe, "auto", "../evil"); got != "" {
		t.Fatalf("unsafe version returned %q, want fallback", got)
	}
}

// TestRecordCarriesShellHints: the daemon records what a later double-click
// needs to resolve the shell without asking it again.
func TestRecordCarriesShellHints(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "meowflix.yaml")
	rec := Record{
		PID: 4242, URL: "http://127.0.0.1:1/", Key: "k", Config: cfg,
		Version: "v1.2.3", Shell: "auto", Exe: "/opt/meowflix/meowflix",
	}
	if err := Write(cfg, rec); err != nil {
		t.Fatal(err)
	}
	got, err := Read(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if got.Version != rec.Version || got.Shell != rec.Shell || got.Exe != rec.Exe {
		t.Fatalf("record lost shell hints: %+v", got)
	}
}
