package resolver

import (
	"path/filepath"
	"testing"
)

func TestPathMapMatchesAtBoundaries(t *testing.T) {
	maps := []PathMap{{Src: "/mnt/disk1", Dst: "/local"}}
	// /mnt/disk10 is not below /mnt/disk1.
	if got := TranslatePath("/mnt/disk10/movie.mkv", maps, false); got != "/mnt/disk10/movie.mkv" {
		t.Errorf("prefix leaked into another directory: %q", got)
	}
	want := filepath.FromSlash("/local/movie.mkv")
	if got := TranslatePath("/mnt/disk1/movie.mkv", maps, false); got != want {
		t.Errorf("mapped path = %q", got)
	}
	// A configured trailing slash must not change the result.
	trailing := []PathMap{{Src: "/mnt/disk1/", Dst: "/local"}}
	if got := TranslatePath("/mnt/disk1/movie.mkv", trailing, false); got != want {
		t.Errorf("trailing-slash mapping = %q", got)
	}
	// The longest matching source wins.
	longest := []PathMap{
		{Src: "/mnt", Dst: "/a"},
		{Src: "/mnt/disk1", Dst: "/b"},
	}
	if got := TranslatePath("/mnt/disk1/x.mkv", longest, false); got != filepath.FromSlash("/b/x.mkv") {
		t.Errorf("longest match = %q", got)
	}
	if got := MapPath("/mnt/disk1/x.mkv", longest); got != "/b/x.mkv" {
		t.Errorf("MapPath longest match = %q", got)
	}
	if got := MapPath("/mnt/disk10/x.mkv", maps); got != "/mnt/disk10/x.mkv" {
		t.Errorf("MapPath boundary = %q", got)
	}
}
