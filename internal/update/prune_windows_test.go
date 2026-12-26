//go:build windows

package update

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

// A shell directory whose executable is locked (a running shell) must be
// skipped as a whole: deleting app.so/assets first would leave the running
// shell unable to spawn a player window from its own executable path.
func TestPruneShellDirsSkipsInUseShellWithoutPartialDelete(t *testing.T) {
	dir := t.TempDir()
	exe := testExePath(dir)
	oldDir := filepath.Join(dir, "ui-v1.0.0")
	bin := filepath.Join(oldDir, "meowflix_ui.exe")
	if err := os.MkdirAll(filepath.Join(oldDir, "data"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bin, []byte("ui"), 0o755); err != nil {
		t.Fatal(err)
	}
	appSO := filepath.Join(oldDir, "data", "app.so")
	if err := os.WriteFile(appSO, []byte("aot"), 0o644); err != nil {
		t.Fatal(err)
	}

	path, err := windows.UTF16PtrFromString(bin)
	if err != nil {
		t.Fatal(err)
	}
	// No sharing: mimics a running executable's lock on Windows.
	h, err := windows.CreateFile(path, windows.GENERIC_READ, 0, nil,
		windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatalf("lock shell binary: %v", err)
	}
	defer windows.CloseHandle(h)

	if n := PruneShellDirs(exe, "v2.0.0"); n != 0 {
		t.Fatalf("removed %d directories, want 0 while shell is in use", n)
	}
	if _, err := os.Stat(appSO); err != nil {
		t.Fatalf("data/app.so was partially deleted from the in-use shell dir: %v", err)
	}
	if _, err := os.Stat(bin); err != nil {
		t.Fatalf("locked shell binary disappeared: %v", err)
	}
}
