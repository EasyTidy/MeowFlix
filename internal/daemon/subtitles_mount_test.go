package daemon

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/transform"
)

func TestMountSubtitleConvertsAndDescribes(t *testing.T) {
	d := &Daemon{}
	d.opts.ConfigPath = filepath.Join(t.TempDir(), "meowflix.yaml")
	dir := t.TempDir()
	raw, _, _ := transform.Bytes(simplifiedchinese.GB18030.NewEncoder(), []byte("1\n00:00:01,000 --> 00:00:02,000\n你好\n"))
	path := filepath.Join(dir, "Movie.zh.forced.srt")
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	sub, err := d.MountSubtitle(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	if sub.Path != path || sub.CachePath == "" || sub.Language != "zh" || !sub.Forced {
		t.Fatalf("sub = %+v", sub)
	}
	got, err := os.ReadFile(sub.CachePath)
	if err != nil || !strings.Contains(string(got), "你好") {
		t.Fatalf("cache = %q err=%v", got, err)
	}
	if _, err := d.MountSubtitle(context.Background(), filepath.Join(dir, "missing.srt")); err == nil {
		t.Fatal("missing file accepted")
	}
	if _, err := d.MountSubtitle(context.Background(), filepath.Join(dir, "Movie.txt")); err == nil {
		_ = os.WriteFile(filepath.Join(dir, "Movie.txt"), []byte("x"), 0o600)
		if _, err := d.MountSubtitle(context.Background(), filepath.Join(dir, "Movie.txt")); err == nil {
			t.Fatal("unsupported extension accepted")
		}
	}
}
