package config

import (
	"strings"
	"testing"
)

func TestLibraryAmbientValidate(t *testing.T) {
	for _, v := range []string{"", "follow", "dark", "light"} {
		if err := (LibraryConfig{Ambient: v}).Validate(); err != nil {
			t.Errorf("ambient %q: %v", v, err)
		}
	}
	if err := (LibraryConfig{Ambient: "sepia"}).Validate(); err == nil {
		t.Fatal("unknown ambient value accepted")
	}
}

func TestUIConfigLanguageValidate(t *testing.T) {
	valid := []string{"", "auto", "zh", "en", "ja", "zh-CN", "pt_BR", "ZH-hans"}
	for _, v := range valid {
		if err := (UIConfig{Language: v}).Validate(); err != nil {
			t.Errorf("language %q: %v", v, err)
		}
	}
	invalid := []string{"english", "z", "zh-", "zh--CN", "日本語"}
	for _, v := range invalid {
		if err := (UIConfig{Language: v}).Validate(); err == nil {
			t.Errorf("language %q accepted", v)
		}
	}
}

func TestUIConfigTheme(t *testing.T) {
	for _, v := range Themes {
		if err := (UIConfig{Theme: v}).Validate(); err != nil {
			t.Errorf("theme %q: %v", v, err)
		}
	}
	// Legacy files keep working; the UIs map the value to a scheme.
	for _, v := range legacyThemes {
		if err := (UIConfig{Theme: v}).Validate(); err != nil {
			t.Errorf("legacy theme %q: %v", v, err)
		}
	}
	if err := (UIConfig{Theme: "sepia"}).Validate(); err == nil {
		t.Fatal("unknown theme accepted")
	}
	if got := Default().UI.Theme; got != "dark_gold" {
		t.Fatalf("default theme = %q, want dark_gold", got)
	}
}

func TestUIConfigImageCache(t *testing.T) {
	// Missing key: Default() fills in one month, and an explicit 0 also means
	// "unspecified" so old configs keep working.
	if got := Default().UI; !got.ImageCache || got.ImageCacheDays != DefaultImageCacheDays {
		t.Fatalf("defaults = %+v, want image cache on and %d days", got, DefaultImageCacheDays)
	}
	for _, days := range []int{0, 1, 30, MaxImageCacheDays} {
		if err := (UIConfig{ImageCacheDays: days}).Validate(); err != nil {
			t.Errorf("days %d: %v", days, err)
		}
	}
	for _, days := range []int{-1, MaxImageCacheDays + 1} {
		if err := (UIConfig{ImageCacheDays: days}).Validate(); err == nil {
			t.Errorf("days %d accepted", days)
		}
	}
}

func TestNavMigration(t *testing.T) {
	cfg, err := ParseBytes([]byte("ui:\n  nav: side\nlibrary:\n  nav_genres: [动作, 剧情]\n"), "test.yaml", false)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Nav.Position != "side" || cfg.NavPosition() != "side" {
		t.Fatalf("nav.position = %q, want side", cfg.Nav.Position)
	}
	if len(cfg.Nav.Genres) != 2 || cfg.Nav.Genres[0] != "动作" {
		t.Fatalf("nav.genres = %v, want the old nav_genres list", cfg.Nav.Genres)
	}

	// The new keys win; the old ones are only read while they have no match.
	cfg, err = ParseBytes([]byte("ui: {nav: top}\nlibrary: {nav_genres: [动作]}\nnav: {position: side, genres: [动画]}\n"), "test.yaml", false)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.NavPosition() != "side" || len(cfg.Nav.Genres) != 1 || cfg.Nav.Genres[0] != "动画" {
		t.Fatalf("nav = %+v, want the nav section to win", cfg.Nav)
	}
}

func TestNavValidate(t *testing.T) {
	for _, v := range []string{"", "top", "side"} {
		if err := (NavConfig{Position: v}).Validate(); err != nil {
			t.Errorf("position %q: %v", v, err)
		}
	}
	for _, v := range []string{"", "expanded", "collapsed"} {
		if err := (NavConfig{Start: v}).Validate(); err != nil {
			t.Errorf("start %q: %v", v, err)
		}
	}
	bad := []NavConfig{
		{Position: "bottom"},
		{Start: "open"},
		{Items: []NavItemConfig{{Path: "/home"}}},
		{Items: []NavItemConfig{{Path: "/movies"}, {Path: "/movies"}}},
	}
	for _, c := range bad {
		if err := c.Validate(); err == nil {
			t.Errorf("accepted %+v", c)
		}
	}
}

func TestNavDefaults(t *testing.T) {
	var nav NavConfig
	if !nav.SearchShown() || !(NavItemConfig{}).Visible() {
		t.Fatal("missing keys should mean shown")
	}
	off := false
	if (NavConfig{Search: &off}).SearchShown() {
		t.Fatal("search: false still shown")
	}
	if (NavItemConfig{On: &off}).Visible() {
		t.Fatal("on: false still visible")
	}
	items := NavConfig{}.NavItems()
	if len(items) != len(NavItemPaths) || items[0].Path != "/recent" {
		t.Fatalf("default items = %+v", items)
	}
	// The default slice is rebuilt per call, so a caller cannot mutate it for
	// everyone else.
	items[0].Path = "/tv"
	if (NavConfig{}).NavItems()[0].Path != "/recent" {
		t.Fatal("default items shared")
	}
}

func TestAgentLANValidationIsReadable(t *testing.T) {
	// The settings page shows these strings verbatim, so they must read like a
	// sentence rather than name the config fields.
	cases := []AgentLANConfig{
		{Enabled: true},
		{Enabled: true, Listen: "0.0.0.0:18097"},
		{Enabled: true, Listen: "0.0.0.0:18097", Token: "MF_x", TLSCert: "cert.pem"},
	}
	for _, c := range cases {
		err := c.Validate()
		if err == nil {
			t.Fatalf("config %+v accepted", c)
		}
		if strings.Contains(err.Error(), "agent.lan.") {
			t.Fatalf("message leaks field names: %v", err)
		}
	}
	if err := (AgentLANConfig{Enabled: true, Listen: "0.0.0.0:18097", Token: "MF_x"}).Validate(); err != nil {
		t.Fatalf("complete config rejected: %v", err)
	}
}

func TestSkipConfigDefaultsOn(t *testing.T) {
	var s SkipConfig
	if !s.AutoIntroOn() || !s.AutoOutroOn() || !s.ExternalLookupOn() {
		t.Fatalf("nil fields must default to true: %+v", s)
	}
	if !Default().Playback.Skip.AutoIntroOn() || !Default().Playback.Skip.AutoOutroOn() || !Default().Playback.Skip.ExternalLookupOn() {
		t.Fatal("Default() skip config must default to true")
	}
}

func TestSkipConfigExplicitOff(t *testing.T) {
	off := false
	s := SkipConfig{AutoIntro: &off, AutoOutro: &off, ExternalLookup: &off}
	if s.AutoIntroOn() || s.AutoOutroOn() || s.ExternalLookupOn() {
		t.Fatalf("explicit false ignored: %+v", s)
	}
	on := true
	s = SkipConfig{AutoIntro: &on, AutoOutro: &on, ExternalLookup: &on}
	if !s.AutoIntroOn() || !s.AutoOutroOn() || !s.ExternalLookupOn() {
		t.Fatalf("explicit true ignored: %+v", s)
	}
}

func TestSkipConfigInvalidExternalURL(t *testing.T) {
	if err := (SkipConfig{}).Validate(); err != nil {
		t.Fatalf("empty url should validate: %v", err)
	}
	if err := (SkipConfig{ExternalURL: "https://api.introdb.app"}).Validate(); err != nil {
		t.Fatalf("https url should validate: %v", err)
	}
	if err := (SkipConfig{ExternalURL: "ftp://example.com"}).Validate(); err == nil {
		t.Fatal("invalid external url accepted")
	}
	c := Default()
	c.Playback.Skip.ExternalURL = "not-a-url"
	if err := c.Validate(); err == nil {
		t.Fatal("Config.Validate must validate playback.skip.external_url")
	}
}

func TestLibraryConfigResolvedShelves(t *testing.T) {
	t.Run("explicit shelves are kept in order", func(t *testing.T) {
		off := false
		in := LibraryConfig{Shelves: []ShelfConfig{
			{Kind: "recent", Limit: 6, Enabled: &off},
			{Kind: "genre", Genre: "动作"},
		}}
		got := in.ResolvedShelves([]string{"Action", "喜剧"})
		if len(got) != 2 || got[0].Kind != "recent" || got[0].Limit != 6 || got[0].IsEnabled() ||
			got[1].Kind != "genre" || got[1].Genre != "动作" {
			t.Fatalf("resolved = %+v", got)
		}
	})

	t.Run("legacy genre_shelves picks the first two genres", func(t *testing.T) {
		got := LibraryConfig{GenreShelves: true}.ResolvedShelves([]string{"Action", "动作", "剧情"})
		kinds := make([]string, 0, len(got))
		for _, s := range got {
			kinds = append(kinds, s.Kind)
		}
		if strings.Join(kinds, ",") != "continue,recent,favorites,collections,genre,genre,top" {
			t.Fatalf("kinds = %v", kinds)
		}
		if got[4].Genre != "Action" || got[5].Genre != "动作" {
			t.Fatalf("genres = %q, %q", got[4].Genre, got[5].Genre)
		}
	})

	t.Run("legacy genre_shelves off omits genre rows", func(t *testing.T) {
		got := LibraryConfig{GenreShelves: false}.ResolvedShelves([]string{"Action"})
		for _, s := range got {
			if s.Kind == "genre" {
				t.Fatalf("unexpected genre row: %+v", got)
			}
		}
	})
}
