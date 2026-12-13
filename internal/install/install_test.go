package install

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDevIdentityIsSeparate(t *testing.T) {
	t.Cleanup(func() { SetDev(false) })

	SetDev(true)
	if got := currentName(); got != DevAppName {
		t.Fatalf("dev currentName = %q, want %q", got, DevAppName)
	}
	if got := ServiceNameForBuild(); got != DevAppName {
		t.Fatalf("dev service = %q, want %q", got, DevAppName)
	}
	dir, err := LocalDataDir()
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(dir) != DevAppName {
		t.Fatalf("dev data dir = %q, want base %q", dir, DevAppName)
	}

	SetDev(false)
	if got := currentName(); got != AppName {
		t.Fatalf("release currentName = %q, want %q", got, AppName)
	}
	if got := ServiceNameForBuild(); got != AppName {
		t.Fatalf("release service = %q, want %q", got, AppName)
	}
}

func TestMigrateDirMovesWhenNewMissing(t *testing.T) {
	root := t.TempDir()
	old := filepath.Join(root, LegacyAppName)
	current := filepath.Join(root, AppName)
	if err := os.MkdirAll(filepath.Join(old, "ffprobe"), 0o755); err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(old, "ffprobe", "ffprobe.exe")
	if err := os.WriteFile(want, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := migrateDir(old, current); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(current, "ffprobe", "ffprobe.exe")); err != nil {
		t.Fatalf("migrated file missing: %v", err)
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Fatalf("old folder still exists: %v", err)
	}
}

func TestMigrateDirLeavesOldWhenNewExists(t *testing.T) {
	root := t.TempDir()
	old := filepath.Join(root, LegacyAppName)
	current := filepath.Join(root, AppName)
	for _, dir := range []string{old, current} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(old, "old.txt"), []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(current, "new.txt"), []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := migrateDir(old, current); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(old, "old.txt")); err != nil {
		t.Fatalf("old folder was touched: %v", err)
	}
	if _, err := os.Stat(filepath.Join(current, "new.txt")); err != nil {
		t.Fatalf("new folder changed: %v", err)
	}
}
