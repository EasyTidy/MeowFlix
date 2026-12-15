package uidir

import (
	"os"
	"path/filepath"
	"testing"
)

func TestValidVersion(t *testing.T) {
	for _, v := range []string{"v1.2.3", "v1.2.3-rc.1"} {
		if !ValidVersion(v) {
			t.Errorf("%q should be valid", v)
		}
	}
	for _, v := range []string{"", ".", "..", "../evil", `..\evil`, "ui/x"} {
		if ValidVersion(v) {
			t.Errorf("%q should be rejected", v)
		}
	}
}

func TestExecutableInDirUsesPlatformLayout(t *testing.T) {
	dir := t.TempDir()
	if _, ok := ExecutableInDir(dir); ok {
		t.Fatal("empty directory must not report a shell")
	}
	binary := filepath.Join(dir, ExecutablePaths()[0])
	if err := os.MkdirAll(filepath.Dir(binary), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(binary, []byte("ui"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got, ok := ExecutableInDir(dir); !ok || got != binary {
		t.Fatalf("ExecutableInDir = %q,%v want %q", got, ok, binary)
	}
}

func TestExecutableRejectsInvalidVersion(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "meowflix")
	if _, ok := Executable(exe, "../evil"); ok {
		t.Fatal("an unsafe version must not resolve")
	}
}
