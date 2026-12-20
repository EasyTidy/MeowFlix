package daemon

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/traditionalchinese"
	"golang.org/x/text/encoding/unicode"
	"golang.org/x/text/transform"
)

func TestSubtitleScanAndLanguageTags(t *testing.T) {
	dir := t.TempDir()
	video := filepath.Join(dir, "Movie.2024.mkv")
	for _, name := range []string{
		"Movie.2024.srt",
		"Movie.2024.zh-Hans.ass",
		"Movie.2024.forced.zh.srt",
		"Movie.2024.en.vtt",
		"Other.zh.srt",
		"Movie.2024.txt",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("1\n00:00:01,000 --> 00:00:02,000\nhi\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	subs := scanSubtitleFiles(video)
	if len(subs) != 4 {
		t.Fatalf("subs = %+v", subs)
	}
	byName := map[string]int{}
	for i, s := range subs {
		byName[filepath.Base(s.Path)] = i
	}
	if i, ok := byName["Movie.2024.zh-Hans.ass"]; !ok || subs[i].Language != "zh-Hans" {
		t.Fatalf("zh-Hans = %+v", subs)
	}
	if i, ok := byName["Movie.2024.forced.zh.srt"]; !ok || !subs[i].Forced || subs[i].Language != "zh" {
		t.Fatalf("forced = %+v", subs)
	}
	if i, ok := byName["Movie.2024.en.vtt"]; !ok || subs[i].Language != "en" {
		t.Fatalf("en = %+v", subs)
	}
}

func TestSubtitleEncodingConversionAndCache(t *testing.T) {
	d := &Daemon{}
	cfg := filepath.Join(t.TempDir(), "meowflix.yaml")
	d.opts.ConfigPath = cfg
	dir := t.TempDir()
	src := "1\n00:00:01,000 --> 00:00:02,000\n你好，世界\n"

	gb, _, err := transform.Bytes(simplifiedchinese.GB18030.NewEncoder(), []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	big5, _, err := transform.Bytes(traditionalchinese.Big5.NewEncoder(), []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	u16, _, err := transform.Bytes(unicode.UTF16(unicode.LittleEndian, unicode.IgnoreBOM).NewEncoder(), []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name string
		data []byte
	}{
		{"gbk.srt", gb},
		{"big5.srt", big5},
		{"utf16.srt", u16},
		{"bom.srt", append([]byte{0xEF, 0xBB, 0xBF}, []byte(src)...)},
	}
	for _, c := range cases {
		p := filepath.Join(dir, c.name)
		if err := os.WriteFile(p, c.data, 0o600); err != nil {
			t.Fatal(err)
		}
		out, err := d.materializeSubtitle(p)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		got, err := os.ReadFile(out)
		if err != nil {
			t.Fatal(err)
		}
		if !utf8.Valid(got) || !strings.Contains(string(got), "你好，世界") {
			t.Fatalf("%s decoded = %q", c.name, got)
		}
	}
	// Oversized subtitles are refused.
	big := filepath.Join(dir, "huge.srt")
	if err := os.WriteFile(big, make([]byte, subtitleMaxBytes+1), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := d.materializeSubtitle(big); err == nil {
		t.Fatal("oversized subtitle accepted")
	}
}
