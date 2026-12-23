package config

import (
	"strings"
	"testing"
)

func TestCinemaConfigDefaultsAndValidate(t *testing.T) {
	c := Default()
	cm := c.Playback.Cinema
	if cm.Enabled || cm.PreRollMin != 1 || cm.PreRollMax != 2 || !cm.ExcludeCurrent ||
		cm.MaxClipMinutes != 5 || cm.NoRepeatRecent != 20 || cm.IncludeAdult ||
		cm.Folder != "" || len(cm.Sources) != 2 || cm.Sources[0] != "trailers" || cm.Sources[1] != "featurettes" {
		t.Fatalf("cinema defaults = %+v", cm)
	}

	base := func() *Config {
		cfg := Default()
		cfg.Server.Enabled = false
		return cfg
	}
	cases := []struct {
		name   string
		mutate func(*Config)
		want   string
	}{
		{"min>max", func(c *Config) { c.Playback.Cinema.PreRollMin = 3; c.Playback.Cinema.PreRollMax = 2 }, "pre_roll_min"},
		{"max>5", func(c *Config) { c.Playback.Cinema.PreRollMax = 6 }, "pre_roll_max"},
		{"min<0", func(c *Config) { c.Playback.Cinema.PreRollMin = -1 }, "pre_roll_min"},
		{"sources", func(c *Config) { c.Playback.Cinema.Sources = []string{"trailers", "bogus"} }, "sources"},
		{"max clips negative", func(c *Config) { c.Playback.Cinema.MaxClipMinutes = -1 }, "max_clip_minutes"},
		{"recent negative", func(c *Config) { c.Playback.Cinema.NoRepeatRecent = -1 }, "no_repeat_recent"},
		{"adult without scrape", func(c *Config) { c.Playback.Cinema.IncludeAdult = true }, "include_adult"},
		{"folder whitespace", func(c *Config) { c.Playback.Cinema.Folder = "   " }, "folder"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := base()
			tc.mutate(cfg)
			err := cfg.Validate()
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Validate = %v, want error containing %q", err, tc.want)
			}
		})
	}

	// IncludeAdult is allowed once adult scraping is enabled; folder exists is
	// checked by the UI/daemon, so a configured local path passes Validate.
	ok := base()
	ok.Scrape.Adult.Enabled = true
	ok.Scrape.Adult.Provider = "tmdb"
	ok.Playback.Cinema.IncludeAdult = true
	ok.Playback.Cinema.Folder = "/media/trailers"
	ok.Playback.Cinema.Sources = []string{"trailers", "featurettes", "extras"}
	if err := ok.Validate(); err != nil {
		t.Fatalf("valid cinema config: %v", err)
	}
}
