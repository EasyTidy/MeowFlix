package scrape

import "testing"

func TestParseName(t *testing.T) {
	cases := []struct {
		name                  string
		title                 string
		year, season, episode int
		hasEp                 bool
	}{
		{"Spider-Man.2002.1080p.BluRay.x264-GROUP.mkv", "Spider-Man", 2002, 0, 0, false},
		{"Inception (2010) [2160p] [HDR].mkv", "Inception", 2010, 0, 0, false},
		{"九门.S01E21.1080p.WEB-DL.mkv", "九门", 0, 1, 21, true},
		{"遮天 第21集 2160p.mkv", "遮天", 0, 0, 21, true},
		{"Show.Season.2.EP03.720p.mkv", "Show", 0, 2, 3, true},
		{"The.Bear.1x04.1080p.mkv", "The Bear", 0, 1, 4, true},
		{"第二十一集.mkv", "", 0, 0, 21, true},
	}
	for _, c := range cases {
		p := ParseName(c.name)
		if p.Title != c.title || p.Year != c.year || p.Season != c.season || p.Episode != c.episode || p.HasEpisode != c.hasEp {
			t.Errorf("ParseName(%q) = %+v, want title=%q year=%d s=%d e=%d ep=%v",
				c.name, p, c.title, c.year, c.season, c.episode, c.hasEp)
		}
	}
}

func TestSeasonOfDir(t *testing.T) {
	cases := map[string]int{"Season 01": 1, "S02": 2, "season.3": 3, "第3季": 3, "第三季": 3, "Specials": 0}
	for dir, want := range cases {
		got, ok := SeasonOfDir(dir)
		if !ok || got != want {
			t.Errorf("SeasonOfDir(%q) = %d,%v want %d", dir, got, ok, want)
		}
	}
	if _, ok := SeasonOfDir("电影"); ok {
		t.Error("a plain folder must not be a season")
	}
}

func TestQualityRankOrdersVersions(t *testing.T) {
	if qualityRank("movie.2160p.remux.mkv") <= qualityRank("movie.1080p.web.mkv") {
		t.Fatal("2160p remux should outrank 1080p web")
	}
	if qualityRank("movie.1080p.mkv") <= qualityRank("movie.720p.mkv") {
		t.Fatal("1080p should outrank 720p")
	}
}

func TestCNNumber(t *testing.T) {
	cases := map[string]int{"21": 21, "一": 1, "十": 10, "二十一": 21, "三十": 30, "九十九": 99, "一百": 100}
	for in, want := range cases {
		if got := cnNumber(in); got != want {
			t.Errorf("cnNumber(%q) = %d want %d", in, got, want)
		}
	}
}

func TestNormKey(t *testing.T) {
	if NormKey("The Matrix! (1999)") != "thematrix1999" {
		t.Errorf("NormKey = %q", NormKey("The Matrix! (1999)"))
	}
}
