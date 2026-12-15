package player

import (
	"errors"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestWrapLaunchErrorMissingExecutable(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "definitely-not-a-player.exe")
	err := exec.Command(missing).Start()
	if err == nil {
		t.Fatal("expected the launch to fail")
	}
	wrapped := WrapLaunchError("mpv", err)
	pnf, ok := IsPlayerNotFound(wrapped)
	if !ok {
		t.Fatalf("missing executable not detected: %v", wrapped)
	}
	if pnf.Player != "mpv" {
		t.Fatalf("player = %q", pnf.Player)
	}
	if !strings.Contains(wrapped.Error(), "launch mpv") {
		t.Fatalf("message = %q", wrapped.Error())
	}
}

func TestWrapLaunchErrorOtherError(t *testing.T) {
	base := errors.New("permission denied")
	wrapped := WrapLaunchError("vlc", base)
	if _, ok := IsPlayerNotFound(wrapped); ok {
		t.Fatalf("other error misclassified: %v", wrapped)
	}
	if !errors.Is(wrapped, base) {
		t.Fatalf("underlying error lost: %v", wrapped)
	}
}

func TestMissingExecutable(t *testing.T) {
	pnf, ok := IsPlayerNotFound(MissingExecutable("generic"))
	if !ok || pnf.Player != "generic" {
		t.Fatalf("MissingExecutable: %+v ok=%v", pnf, ok)
	}
}
