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
		{"Friends.S09E23E24.2002.1080p-BLAH.mkv", "Friends", 2002, 9, 23, true},
		{"全職高手_S01E01.mkv", "全職高手", 0, 1, 1, true},
		// Release tags after the year must not leak into the title.
		{"Bruce.Almighty.2003.1080p.BluRay.x264.DTS.2Audio-19977.mkv", "Bruce Almighty", 2003, 0, 0, false},
		{"Ip.Man.2.2010.BluRay.1080p.2Audio.DTS-HD.MA.7.1.x264-BeiTai.mkv", "Ip Man 2", 2010, 0, 0, false},
		{"A.Chinese.Odyssey.Part.Two.1995.WEB-DL.1080P.x264.AAC.Mandarin-HQC@抠脚.mkv", "A Chinese Odyssey Part Two", 1995, 0, 0, false},
		{"F1.The.Movie.2025.USA.Repack.UHD.BluRay.2160p.x265.10bit.DoVi.HDR.TrueHD.7.1.2Audios-CMCT.mkv", "F1 The Movie", 2025, 0, 0, false},
		{"Mulan 2020 Disney+ 4K WEBRip HDR10+ x265 10bit DD+ 5.1 Atmos -LMovHD.mkv", "Mulan", 2020, 0, 0, false},
		{"Godzilla.1998.1080p.4K.Remastered.BluRay.AC3.x264-nelly45.mkv", "Godzilla", 1998, 0, 0, false},
		// Titles that contain years: use the last year as the release year.
		{"1917.2019.1080p.BluRay.x264.mkv", "1917", 2019, 0, 0, false},
		{"2012.2009.1080p.BluRay.x264.mkv", "2012", 2009, 0, 0, false},
		{"Blade.Runner.2049.2017.1080p.BluRay.x264.mkv", "Blade Runner 2049", 2017, 0, 0, false},
		// Year ranges belong to the release, not the title.
		{"Ip.Man.Anthology.2008-2018.BluRay.1080p.x264.mkv", "Ip Man Anthology", 2008, 0, 0, false},
	}
	for _, c := range cases {
		p := ParseName(c.name)
		if p.Title != c.title || p.Year != c.year || p.Season != c.season || p.Episode != c.episode || p.HasEpisode != c.hasEp {
			t.Errorf("ParseName(%q) = %+v, want title=%q year=%d s=%d e=%d ep=%v",
				c.name, p, c.title, c.year, c.season, c.episode, c.hasEp)
		}
	}
}

func TestBracketedTitles(t *testing.T) {
	got := BracketedTitles("[大话西游之月光宝盒].A.Chinese.Odyssey.Part.Two.1995.mkv")
	if len(got) != 1 || got[0] != "大话西游之月光宝盒" {
		t.Fatalf("bracketed titles = %q", got)
	}
	if got := BracketedTitles("[国英双语][特效字幕]Movie.2001.mkv"); len(got) != 0 {
		t.Fatalf("release tags became titles: %q", got)
	}
	if got := BracketedTitles("[BDMV] Demon Slayer/BDMV/STREAM/00001.m2ts"); len(got) != 0 {
		t.Fatalf("BDMV tag became a title: %q", got)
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
	if _, ok := SeasonOfDir("[行星.第一季.五集全].The.Planets"); ok {
		t.Error("a show folder containing 第一季 must not be a season folder")
	}
	if got := TitlePrefix("Slow.Horses.S03E01.Strange.Games.2160p.ATVP"); got != "Slow Horses" {
		t.Errorf("TitlePrefix(Slow Horses) = %q", got)
	}
	if got := TitlePrefix("无耻之徒S01 Shameless US"); got != "无耻之徒" {
		t.Errorf("TitlePrefix(glued season) = %q", got)
	}
	if got := TitlePrefix("[行星.第一季.五集全].The.Planets.2019.1080p"); got != "The Planets" {
		t.Errorf("TitlePrefix(bracketed) = %q", got)
	}
	if n, ok := NumberOnlyFile("03.mkv"); !ok || n != 3 {
		t.Errorf("NumberOnlyFile(03.mkv) = %d,%v", n, ok)
	}
	if _, ok := NumberOnlyFile("movie.mkv"); ok {
		t.Error("a named file is not a bare episode number")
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
