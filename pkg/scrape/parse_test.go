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
		{"遮天 第21集 2160p.mkv", "遮天", 0, 1, 21, true},
		{"Show.Season.2.EP03.720p.mkv", "Show", 0, 2, 3, true},
		{"The.Bear.1x04.1080p.mkv", "The Bear", 0, 1, 4, true},
		{"第二十一集.mkv", "", 0, 1, 21, true},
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
		// Folder names with dots must keep their tail.
		{"Mr. Robot (2015)", "Mr Robot", 2015, 0, 0, false},
		{"Guardians of the Galaxy Vol. 2 (2017)", "Guardians of the Galaxy Vol 2", 2017, 0, 0, false},
		{"Heat.1995", "Heat", 1995, 0, 0, false},
		// "E" glued to a word is not an episode marker.
		{"WALL-E.2008.1080p.BluRay.x264.mkv", "WALL-E", 2008, 0, 0, false},
		// "Episode N" followed by title words is a movie title.
		{"Star.Wars.Episode.3.Revenge.of.the.Sith.2005", "Star Wars Episode 3 Revenge of the Sith", 2005, 0, 0, false},
		// Release-tag words inside the title are kept.
		{"Uncut.Gems.2019.1080p.WEB-DL.mkv", "Uncut Gems", 2019, 0, 0, false},
		{"The.Darjeeling.Limited.2007.1080p.BluRay.mkv", "The Darjeeling", 2007, 0, 0, false},
		// The season marker is glued to the last character.
		{"亡命之徒S01E05.mkv", "亡命之徒", 0, 1, 5, true},
		// "第二季前瞻" is part of the episode title, not its season.
		{"灵笼.INCARNATION.2025.第二季前瞻：长夜将至PV.S00E01.WEB-DL.H265.AAC.mp4", "灵笼 INCARNATION", 2025, 0, 1, true},
		// Resolution numbers are not the release year.
		{"Movie.Name.2019.1920x1080.x264.mkv", "Movie Name", 2019, 0, 0, false},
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
	cases := map[string]int{
		"Season 01": 1, "S02": 2, "season.3": 3, "第3季": 3, "第三季": 3, "Specials": 0,
		"Special": 0, "Season 5 - 2160p": 5, "Season 7 粤海音轨": 7, "OVA": 0, "番外": 0,
	}
	for dir, want := range cases {
		got, ok := SeasonOfDir(dir)
		if !ok || got != want {
			t.Errorf("SeasonOfDir(%q) = %d,%v want %d", dir, got, ok, want)
		}
	}
	if _, ok := SeasonOfDir("电影"); ok {
		t.Error("a plain folder must not be a season")
	}
	if _, ok := SeasonOfDir("S01E01"); ok {
		t.Error("an episode name must not be a season folder")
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

func TestTMDBHint(t *testing.T) {
	cases := map[string]int64{
		"医者 (2017) {tmdb-71712}": 71712,
		"[tmdbid=589712] 中国机长":   589712,
		"{tmdb:123}":             123,
		"Movie.2019.1080p":       0,
	}
	for in, want := range cases {
		if got := TMDBHint(in); got != want {
			t.Errorf("TMDBHint(%q) = %d want %d", in, got, want)
		}
	}
	// The annotation must not leak into the parsed title.
	if p := ParseName("医者 (2017) {tmdb-71712}"); p.Title != "医者" || p.Year != 2017 {
		t.Errorf("ParseName with tmdb hint = %+v", p)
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
	// Non-Latin scripts must not collapse to the empty key.
	for _, s := range []string{"진격의거인", "Начало", "進撃の巨人"} {
		if NormKey(s) == "" {
			t.Errorf("NormKey(%q) is empty", s)
		}
	}
}

func TestCleanTitleForDisplayOnlyCleansRawReleaseNames(t *testing.T) {
	raw := "寻秦记[60帧率版本][杜比视界版本][高码版][国粤多音轨+中文字幕].2025.2160p.HQ.WEB-DL.H265.DV.60fps.DTS5.1"
	if got := CleanTitleForDisplay(raw); got != "寻秦记" {
		t.Errorf("CleanTitleForDisplay(raw) = %q, want 寻秦记", got)
	}
	for _, keep := range []string{
		"Blade Runner 2049",
		"1917",
		"The Darjeeling Limited",
		"The English Patient",
		"Uncut Gems",
		"九门",
		"MeowFlix",
	} {
		if got := CleanTitleForDisplay(keep); got != keep {
			t.Errorf("CleanTitleForDisplay(%q) = %q, want unchanged", keep, got)
		}
	}
}
