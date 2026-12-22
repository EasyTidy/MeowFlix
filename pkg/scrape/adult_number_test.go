package scrape

import "testing"

func TestParseAdultNumber(t *testing.T) {
	cases := map[string]string{
		"ABC-123.mkv":                  "ABC-123",
		"abc123.mp4":                   "ABC-123",
		"ABCD-12345 1080p.mkv":         "ABCD-12345",
		"FC2-PPV-1234567.mp4":          "FC2-PPV-1234567",
		"fc2ppv1234567.mkv":            "FC2-PPV-1234567",
		"Trailer.Park.Boys.S01E01.mkv": "",
		"Movie.2020.1080p.mkv":         "",

		// Common release decorations must neither hide nor fake a number.
		"[2020] abc-123 1080p.mkv":         "ABC-123",
		"/media/ABC-123/ABC-123.mkv":       "ABC-123",
		"Movie.2020.1080p.HDR10.x264.mkv":  "",
		"Show.S01E01.720p.WEB-DL.mkv":      "",
		"Movie.Part01.1080p.mkv":           "",
		"Movie.Vol.02.mkv":                 "",
		"Movie.1920x1080.mkv":              "",
		"FC2-PPV 1234567.mp4":              "FC2-PPV-1234567",
		"fc2-ppv-1234567.mp4":              "FC2-PPV-1234567",
		"FC2PPV-1234567.mkv":               "FC2-PPV-1234567",
		"Movie.2020.2160p.HEVC10.mkv":      "",
		"Movie.2020.1080p.AAC20.mkv":       "",
		"Movie.2020.1080p.DVDrip.mkv":      "",
		"Movie.2020.1080p.DDP5.1.mkv":      "",
		"Movie.2020.1080p.x265.mkv":        "",
		"Movie.2020.1080p.BluRay.mkv":      "",
		"Movie.2020.1080p.10bit.mkv":       "",
		"ABC-123":                          "ABC-123",
		"ABC-123.2020.1080p":               "ABC-123",
		"Some.File.With.ABC-123.In.It.mkv": "ABC-123",
		"ABC_123.mkv":                      "ABC-123",
		"abc-1234-extra.mkv":               "ABC-1234",
		"ABCD12345.mkv":                    "ABCD-12345",

		// Dots/spaces separate ordinary title words; they must not create
		// release numbers ("The 39 Steps", "Code 46", "The 100").
		"The.39.Steps.1935.mkv":      "",
		"The.400.Blows.1959.mkv":     "",
		"Code.46.2003.mkv":           "",
		"The.100.S01E01.mkv":         "",
		"Movie.2020.1080p.HDR10.mkv": "",
		// Too few digits for FC2 must not fall back to a generic PPV number.
		"FC2-PPV-1234.mkv": "",
		"fc2ppv1234.mkv":   "",
	}
	for in, want := range cases {
		if got := ParseAdultNumber(in); got != want {
			t.Errorf("ParseAdultNumber(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestAdultSearchHint(t *testing.T) {
	cases := []struct {
		name string
		it   *Item
		want string
	}{
		{"nil", nil, ""},
		{"number from file name", &Item{Title: "Some Title", Paths: []string{"/media/abc-123.mkv"}}, "ABC-123"},
		{"number from parent dir", &Item{Title: "Some Title", Paths: []string{"/media/ABC-123/movie.mkv"}}, "ABC-123"},
		{"number from title", &Item{Title: "ABCD-12345 Original Title", Paths: []string{"/media/unknown.mkv"}}, "ABCD-12345"},
		{"title fallback", &Item{Title: "Some Title", Paths: []string{"/media/unknown-name.mkv"}}, "Some Title"},
		{"file name fallback", &Item{Paths: []string{"/media/Some.File.Name.mkv"}}, "Some.File.Name"},
	}
	for _, tc := range cases {
		if got := adultSearchHint(tc.it); got != tc.want {
			t.Errorf("%s: adultSearchHint(%+v) = %q, want %q", tc.name, tc.it, got, tc.want)
		}
	}
}
