package daemon

import (
	"os"
	"testing"
	"time"
)

type fakeFileInfo struct{ dir bool }

func (f fakeFileInfo) Name() string       { return "fake" }
func (f fakeFileInfo) Size() int64        { return 1 }
func (f fakeFileInfo) Mode() os.FileMode  { return 0 }
func (f fakeFileInfo) ModTime() time.Time { return time.Time{} }
func (f fakeFileInfo) IsDir() bool        { return f.dir }
func (f fakeFileInfo) Sys() any           { return nil }

func TestDetectPlayerPathsWindows(t *testing.T) {
	files := map[string]bool{
		`C:\Program Files\VideoLAN\VLC\vlc.exe`:               true,
		`C:\Program Files\DAUM\PotPlayer\PotPlayerMini64.exe`: true,
		`D:\tools\mpv.exe`: true,
	}
	env := playerDetectEnv{
		goos: "windows",
		getenv: func(k string) string {
			switch k {
			case "ProgramFiles":
				return `C:\Program Files`
			case "ProgramFiles(x86)":
				return `C:\Program Files (x86)`
			case "LOCALAPPDATA":
				return `C:\Users\me\AppData\Local`
			}
			return ""
		},
		lookPath: func(name string) (string, error) {
			if name == "mpv" {
				return `D:\tools\mpv.exe`, nil
			}
			return "", os.ErrNotExist
		},
		stat: func(p string) (os.FileInfo, error) {
			if files[p] {
				return fakeFileInfo{}, nil
			}
			return nil, os.ErrNotExist
		},
	}
	got := detectPlayerPaths(env)
	if got["mpv"] != `D:\tools\mpv.exe` {
		t.Fatalf("mpv = %q", got["mpv"])
	}
	if got["vlc"] != `C:\Program Files\VideoLAN\VLC\vlc.exe` {
		t.Fatalf("vlc = %q", got["vlc"])
	}
	if got["potplayer"] != `C:\Program Files\DAUM\PotPlayer\PotPlayerMini64.exe` {
		t.Fatalf("potplayer = %q", got["potplayer"])
	}
	if _, ok := got["mpc-hc"]; ok {
		t.Fatalf("unexpected mpc-hc = %q", got["mpc-hc"])
	}
}

func TestDetectPlayerPathsLinux(t *testing.T) {
	env := playerDetectEnv{
		goos:   "linux",
		getenv: func(string) string { return "/usr/bin:/bin" },
		lookPath: func(name string) (string, error) {
			if name == "mpv" {
				return "/usr/bin/mpv", nil
			}
			return "", os.ErrNotExist
		},
		stat: func(p string) (os.FileInfo, error) {
			if p == "/usr/bin/mpv" {
				return fakeFileInfo{}, nil
			}
			return nil, os.ErrNotExist
		},
	}
	got := detectPlayerPaths(env)
	if len(got) != 1 || got["mpv"] != "/usr/bin/mpv" {
		t.Fatalf("detected = %v, want only mpv", got)
	}
}

func TestJoinPathUsesTargetOS(t *testing.T) {
	if got := joinPath("windows", `C:\Program Files`, "VideoLAN", "VLC", "vlc.exe"); got != `C:\Program Files\VideoLAN\VLC\vlc.exe` {
		t.Fatalf("windows join = %q", got)
	}
	if got := joinPath("linux", "/usr", "bin", "mpv"); got != "/usr/bin/mpv" {
		t.Fatalf("linux join = %q", got)
	}
}
