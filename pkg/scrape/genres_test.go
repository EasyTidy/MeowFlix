package scrape

import (
	"reflect"
	"testing"
)

func TestNormalizeGenreName(t *testing.T) {
	tests := []struct {
		name, lang, want string
	}{
		{"Action", "zh-CN", "动作"},
		{"动作", "zh-CN", "动作"},
		{" AdvenTure ", "zh-CN", "冒险"},
		{"Comedy", "en-US", "Comedy"},
		{"喜剧", "en-US", "Comedy"},
		{"Science Fiction", "zh-CN", "科幻"},
		{"Sci-Fi", "zh-CN", "科幻"},
		{"Suspense", "zh-CN", "惊悚"},
		{"Sci-Fi & Fantasy", "zh-CN", "科幻奇幻"},
		{"Action & Adventure", "zh-CN", "动作冒险"},
		{"Unknown Genre", "zh-CN", "Unknown Genre"},
		{"Action", "", "Action"},
		{"  动作  ", "", "动作"},
		{"", "zh-CN", ""},
	}
	for _, tt := range tests {
		if got := NormalizeGenreName(tt.name, tt.lang); got != tt.want {
			t.Errorf("NormalizeGenreName(%q, %q) = %q, want %q", tt.name, tt.lang, got, tt.want)
		}
	}
}

func TestNormalizeGenreNamesMergesAliases(t *testing.T) {
	got := NormalizeGenreNames([]string{"Action", "动作", "Sci-Fi", "Science Fiction", " 喜剧 ", ""}, "zh-CN")
	want := []string{"动作", "科幻", "喜剧"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("NormalizeGenreNames = %q, want %q", got, want)
	}
}
