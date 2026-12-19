package mpv

import (
	"strings"
	"testing"

	"github.com/EasyTidy/MeowFlix/pkg/player"
)

func hasArg(args []string, want string) bool {
	for _, a := range args {
		if a == want {
			return true
		}
	}
	return false
}

// TestStartArgsDisablesMpvResume: the app owns playback progress, so a request
// without a position must start at the beginning instead of letting mpv resume
// from its own watch-later state.
func TestStartArgsDisablesMpvResume(t *testing.T) {
	p := New(Options{ExtraArgs: []string{"--fs"}})
	args := p.startArgs(player.PlayRequest{MediaPath: "/media/movie.mkv"}, `\\.\pipe\x`)

	if !hasArg(args, "--no-resume-playback") {
		t.Fatalf("missing --no-resume-playback: %v", args)
	}
	for _, a := range args {
		if strings.HasPrefix(a, "--start=") {
			t.Fatalf("unexpected %q: %v", a, args)
		}
	}
	if !hasArg(args, `--input-ipc-server=\\.\pipe\x`) {
		t.Fatalf("ipc endpoint: %v", args)
	}
	if !hasArg(args, "--fs") {
		t.Fatalf("configured extra args missing: %v", args)
	}
	if n := len(args); n < 2 || args[n-2] != "--" || args[n-1] != "/media/movie.mkv" {
		t.Fatalf("options must precede -- and the media must follow it: %v", args)
	}
}

// TestStartArgsPassesRequestedPosition: an explicit resume reaches mpv as
// --start with millisecond precision, alongside the track and title options.
func TestStartArgsPassesRequestedPosition(t *testing.T) {
	p := New(Options{})
	args := p.startArgs(player.PlayRequest{
		MediaPath:  "/media/a.mkv",
		StartSec:   2.185,
		Title:      "罗小黑战记 2",
		SubFile:    "/media/a.ass",
		SubIndex:   2,
		AudioIndex: 3,
		Playlist:   []player.QueueItem{{MediaPath: "/media/b.mkv"}},
	}, "ipc")

	for _, want := range []string{
		"--no-resume-playback",
		"--start=2.185",
		"--force-media-title=罗小黑战记 2",
		"--sub-file=/media/a.ass",
		"--sid=2",
		"--aid=3",
	} {
		if !hasArg(args, want) {
			t.Fatalf("missing %q: %v", want, args)
		}
	}
	if n := len(args); n < 3 || args[n-3] != "--" || args[n-2] != "/media/a.mkv" || args[n-1] != "/media/b.mkv" {
		t.Fatalf("queue placement: %v", args)
	}
}

// TestStartArgsDisablesIdle: an mpv.conf with idle=yes keeps mpv running after
// the file ends, so the app would never see playback finish. The launch must
// override the user's config.
func TestStartArgsDisablesIdle(t *testing.T) {
	p := New(Options{})
	args := p.startArgs(player.PlayRequest{MediaPath: "/media/movie.mkv"}, "ipc")

	if !hasArg(args, "--idle=no") {
		t.Fatalf("missing --idle=no: %v", args)
	}
}
