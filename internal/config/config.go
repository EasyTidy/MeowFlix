// Package config loads and validates MeowFlix runtime configuration.
//
// Configuration is YAML-first with environment-variable overrides for a small
// set of sensitive fields, so credentials need not be committed to disk.
package config

import (
	"encoding/json"
	"fmt"
	"net"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/EasyTidy/MeowFlix/internal/i18n"
)

// ServerType identifies the media server flavour.
type ServerType string

const (
	ServerEmby     ServerType = "emby"
	ServerJellyfin ServerType = "jellyfin"
	ServerPlex     ServerType = "plex"
)

// Config is the root configuration document.
type Config struct {
	Server   ServerConfig   `yaml:"server" json:"server"`
	Playback PlaybackConfig `yaml:"playback" json:"playback"`
	Openlist OpenlistConfig `yaml:"openlist" json:"openlist"`
	Players  PlayersConfig  `yaml:"players" json:"players"`
	Subtitle SubtitleConfig `yaml:"subtitle" json:"subtitle"`
	Version  VersionConfig  `yaml:"version" json:"version"`
	Log      LogConfig      `yaml:"log" json:"log"`
	UI       UIConfig       `yaml:"ui" json:"ui"`
	Nav      NavConfig      `yaml:"nav" json:"nav"`
	Tray     TrayConfig     `yaml:"tray" json:"tray"`
	Update   UpdateConfig   `yaml:"update" json:"update"`
	Scrape   ScrapeConfig   `yaml:"scrape" json:"scrape"`
	Library  LibraryConfig  `yaml:"library" json:"library"`
	Agent    AgentConfig    `yaml:"agent" json:"agent"`
	Private  PrivateConfig  `yaml:"private" json:"private"`
}

// PrivateConfig controls the private media library and its lock. Credentials
// live in private.auth next to the config, never in this file.
type PrivateConfig struct {
	// Enabled turns the private library on. Off by default; disabling locks it.
	Enabled bool `yaml:"enabled" json:"enabled"`
	// AutoLockMinutes locks the unlocked session after this many idle minutes.
	// 0 disables the idle timeout; the maximum is 1440 (one day).
	AutoLockMinutes int `yaml:"auto_lock_minutes" json:"auto_lock_minutes"`
	// HideWhenLocked hides every private entry from the UI while locked. It is
	// fixed at true: Validate rejects false, and a missing key keeps the
	// default. Private entries are never shown while the lock is engaged.
	HideWhenLocked bool `yaml:"hide_when_locked" json:"hide_when_locked"`
}

// MaxPrivateAutoLockMinutes caps private.auto_lock_minutes at one day.
const MaxPrivateAutoLockMinutes = 1440

// Validate checks the private section on its own.
func (p PrivateConfig) Validate() error {
	if !p.HideWhenLocked {
		return fmt.Errorf("private.hide_when_locked must be true: private entries are always hidden while locked")
	}
	if p.AutoLockMinutes < 0 || p.AutoLockMinutes > MaxPrivateAutoLockMinutes {
		return fmt.Errorf("private.auto_lock_minutes must be between 0 and %d, got %d", MaxPrivateAutoLockMinutes, p.AutoLockMinutes)
	}
	return nil
}

// AgentConfig is the AI agent surface. Read-only endpoints are always on;
// playback is opt-in. LAN is off until explicitly configured.
type AgentConfig struct {
	Playback AgentPlaybackConfig `yaml:"playback" json:"playback"`
	LAN      AgentLANConfig      `yaml:"lan" json:"lan"`
	Stream   AgentStreamConfig   `yaml:"stream" json:"stream"`
	Watchlog AgentWatchlogConfig `yaml:"watchlog" json:"watchlog"`
	Skills   AgentSkillsConfig   `yaml:"skills" json:"skills"`
	// IncludeAdult lets the AI surfaces see adult items. Off by default, so
	// adult items are invisible to AI until the user opts in explicitly.
	IncludeAdult bool `yaml:"include_adult" json:"include_adult"`
}

// AgentSkillsConfig gates the Agent Skills installer. It is off by default:
// until it is on, the settings page neither lists nor writes into the
// assistants' home directories.
type AgentSkillsConfig struct {
	Enabled bool `yaml:"enabled" json:"enabled"`
}

// AgentPlaybackConfig gates the agent's playback tools.
type AgentPlaybackConfig struct {
	Enabled bool `yaml:"enabled" json:"enabled"`
}

// AgentWatchlogConfig gates AI/MCP writes to the external watch log. Read
// tools stay available; the local UI is never gated by this switch.
type AgentWatchlogConfig struct {
	Enabled bool `yaml:"enabled" json:"enabled"`
}

// AgentLANConfig configures the optional LAN listener that exposes the same
// agent handlers plus MCP over streamable HTTP. It is independent of the
// loopback settings page and uses its own token and Origin allow-list.
type AgentLANConfig struct {
	Enabled        bool     `yaml:"enabled" json:"enabled"`
	Listen         string   `yaml:"listen" json:"listen"`
	Token          string   `yaml:"token" json:"token"`
	TLSCert        string   `yaml:"tls_cert" json:"tls_cert"`
	TLSKey         string   `yaml:"tls_key" json:"tls_key"`
	AllowPlayback  bool     `yaml:"allow_playback" json:"allow_playback"`
	AllowStream    bool     `yaml:"allow_stream" json:"allow_stream"`
	AllowWatchlog  bool     `yaml:"allow_watchlog" json:"allow_watchlog"`
	AllowedOrigins []string `yaml:"allowed_origins" json:"allowed_origins"`
}

// DefaultStreamTTLMinutes and MaxStreamTTLMinutes bound agent.stream.ttl_minutes.
const (
	DefaultStreamTTLMinutes = 15
	MaxStreamTTLMinutes     = 120
)

// AgentStreamConfig configures the temporary HTTP stream links handed to AI
// playback clients. Off by default.
type AgentStreamConfig struct {
	Enabled bool `yaml:"enabled" json:"enabled"`
	// PublicBaseURL is the address clients use to reach the daemon (scheme and
	// host, no trailing slash required). Empty means derive it per request.
	PublicBaseURL string `yaml:"public_base_url" json:"public_base_url"`
	// TTLMinutes is how long a signed stream link stays valid (1–120).
	TTLMinutes int `yaml:"ttl_minutes" json:"ttl_minutes"`
	// BindClientIP ties each link to the client IP that requested it.
	BindClientIP bool `yaml:"bind_client_ip" json:"bind_client_ip"`
}

// Validate checks the stream-link section on its own.
func (s AgentStreamConfig) Validate() error {
	if s.TTLMinutes < 1 || s.TTLMinutes > MaxStreamTTLMinutes {
		return fmt.Errorf("agent.stream.ttl_minutes must be between 1 and %d, got %d", MaxStreamTTLMinutes, s.TTLMinutes)
	}
	base := strings.TrimSpace(s.PublicBaseURL)
	if base != "" && !strings.HasPrefix(base, "http://") && !strings.HasPrefix(base, "https://") {
		return fmt.Errorf("agent.stream.public_base_url must start with http:// or https://")
	}
	return nil
}

// Validate checks listen/token requirements and TLS pairing. Unlike the
// settings page, listen may bind a non-loopback address.
func (a AgentLANConfig) Validate() error {
	if !a.Enabled {
		return nil
	}
	if a.Listen == "" {
		return i18n.Errorf(i18n.KeyConfigAgentLANListen)
	}
	if a.Token == "" {
		return i18n.Errorf(i18n.KeyConfigAgentLANToken)
	}
	if (a.TLSCert == "") != (a.TLSKey == "") {
		return i18n.Errorf(i18n.KeyConfigAgentLANTLSPair)
	}
	return nil
}

// Validate checks the agent section on its own.
func (a AgentConfig) Validate() error {
	if err := a.LAN.Validate(); err != nil {
		return err
	}
	return a.Stream.Validate()
}

// LibraryConfig controls how the local library homepage is laid out.
type LibraryConfig struct {
	GenreShelves bool     `yaml:"genre_shelves" json:"genre_shelves"`
	GenreRows    []string `yaml:"genre_rows" json:"genre_rows"` // empty = pick the most common genres
	// Shelves is the ordered home-shelf list. Empty means the default order
	// (continue → recent → favorites → collections → genre → top). The old
	// genre_shelves / genre_rows keys are still read and mapped when Shelves is
	// absent.
	Shelves []ShelfConfig `yaml:"shelves" json:"shelves"`
	// Ambient selects the colour the home artwork fades into: follow (sample
	// the artwork's dominant colour) or theme (the page's own colours). The
	// older dark/light values are still accepted as theme.
	Ambient string `yaml:"ambient" json:"ambient"`
	// NavGenres lists the genre shortcuts shown in the side navigation.
	// Empty (the default) keeps that section hidden.
	NavGenres []string `yaml:"nav_genres" json:"nav_genres"`
	// TopFade fades the local-home header into the artwork. Off uses a solid
	// header instead.
	TopFade bool `yaml:"top_fade" json:"top_fade"`
}

// ShelfConfig is one home shelf: its kind, the genre for a genre shelf and an
// optional per-row item limit. Enabled is a pointer so a missing key means
// "shown": only an explicit enabled: false hides the shelf.
type ShelfConfig struct {
	Kind    string `yaml:"kind" json:"kind"` // continue|recent|favorites|collections|genre|top
	Genre   string `yaml:"genre,omitempty" json:"genre,omitempty"`
	Limit   int    `yaml:"limit,omitempty" json:"limit,omitempty"`
	Enabled *bool  `yaml:"enabled,omitempty" json:"enabled,omitempty"`
}

// IsEnabled reports whether the shelf should be rendered on the home page.
func (s ShelfConfig) IsEnabled() bool { return s.Enabled == nil || *s.Enabled }

// ShelfKinds are the shelf kinds a config may name.
var ShelfKinds = []string{"continue", "recent", "favorites", "collections", "genre", "top"}

// ResolvedShelves expands the home-shelf configuration into the ordered list
// the home page renders. An explicit shelves list is returned unchanged;
// otherwise the legacy genre_shelves / genre_rows settings produce the default
// order and pick the first two genres (most common first) when no rows are
// named. genres is only consulted for that legacy fallback.
func (l LibraryConfig) ResolvedShelves(genres []string) []ShelfConfig {
	if len(l.Shelves) > 0 {
		return append([]ShelfConfig(nil), l.Shelves...)
	}
	out := []ShelfConfig{
		{Kind: "continue"},
		{Kind: "recent"},
		{Kind: "favorites"},
		{Kind: "collections"},
	}
	if l.GenreShelves {
		chosen := l.GenreRows
		if len(chosen) == 0 {
			if len(genres) > 2 {
				chosen = genres[:2]
			} else {
				chosen = genres
			}
		}
		for _, g := range chosen {
			if strings.TrimSpace(g) == "" {
				continue
			}
			out = append(out, ShelfConfig{Kind: "genre", Genre: g})
		}
	}
	return append(out, ShelfConfig{Kind: "top"})
}

// Validate checks the library section on its own.
func (l LibraryConfig) Validate() error {
	for i, g := range l.GenreRows {
		if strings.TrimSpace(g) == "" {
			return fmt.Errorf("library.genre_rows[%d] is empty", i)
		}
	}
	for i, s := range l.Shelves {
		if !slices.Contains(ShelfKinds, s.Kind) {
			return fmt.Errorf("library.shelves[%d].kind must be one of %s, got %q", i, strings.Join(ShelfKinds, "|"), s.Kind)
		}
		if s.Kind == "genre" && strings.TrimSpace(s.Genre) == "" {
			return fmt.Errorf("library.shelves[%d] (genre) needs a genre name", i)
		}
		if s.Limit < 0 {
			return fmt.Errorf("library.shelves[%d].limit must be >= 0", i)
		}
	}
	switch l.Ambient {
	case "", "follow", "theme", "dark", "light":
	default:
		return fmt.Errorf("library.ambient must be follow or theme")
	}
	return nil
}

// ScrapeConfig configures the local media index (SQLite) and TMDB matching.
type ScrapeConfig struct {
	Enabled bool         `yaml:"enabled" json:"enabled"`
	DB      string       `yaml:"db" json:"db"` // SQLite file; relative to the config file
	TMDB    TMDBConfig   `yaml:"tmdb" json:"tmdb"`
	Roots   []ScrapeRoot `yaml:"roots" json:"roots"`
	// WriteNFO / DownloadImages write Emby/Jellyfin/Kodi sidecars next to the
	// media files after matching.
	WriteNFO       bool `yaml:"write_nfo" json:"write_nfo"`
	DownloadImages bool `yaml:"download_images" json:"download_images"`
	// ReuseNFO reads metadata from existing local .nfo files instead of asking
	// TMDB. Defaults to true.
	ReuseNFO bool `yaml:"reuse_nfo" json:"reuse_nfo"`
	// Proxy controls how scraper requests reach TMDB. Mode is system | none |
	// http | socks5. For http/socks5, URL holds host:port or a full URL.
	Proxy ProxyConfig `yaml:"proxy" json:"proxy"`
	// Adult configures scraping of items marked adult. It is off by default.
	Adult ScrapeAdultConfig `yaml:"adult" json:"adult"`
	// Watch monitors local library folders and incrementally scans new files.
	Watch ScrapeWatchConfig `yaml:"watch" json:"watch"`
}

// ScrapeWatchConfig controls the optional media-folder watcher.
type ScrapeWatchConfig struct {
	Enabled bool `yaml:"enabled" json:"enabled"`
}

// ScrapeAdultConfig configures the adult metadata providers. Only items with
// is_adult=1 are sent to them; non-adult items always use TMDB.
type ScrapeAdultConfig struct {
	// Enabled turns adult scraping on. Off by default; it must be turned on
	// explicitly after the 18+ confirmation.
	Enabled bool `yaml:"enabled" json:"enabled"`
	// Provider selects the adult metadata backend: "" (off) | tmdb | metatube | custom.
	Provider  string   `yaml:"provider" json:"provider"`
	APIBase   string   `yaml:"api_base" json:"api_base"`
	APIKey    string   `yaml:"api_key" json:"api_key"`
	Language  string   `yaml:"language" json:"language"`
	Providers []string `yaml:"providers" json:"providers"`
	// Sites optionally overrides per-site base URLs. Keys are plugin
	// identifiers; values must be http(s) URLs when set.
	Sites map[string]string `yaml:"sites" json:"sites"`
	// Template is the custom provider's JSON mapping template: either inline
	// JSON or a path to a JSON file. Empty keeps sites["template"] as fallback.
	Template       string `yaml:"template" json:"template"`
	TimeoutSeconds int    `yaml:"timeout_seconds" json:"timeout_seconds"`
	Concurrency    int    `yaml:"concurrency" json:"concurrency"`
}

// Adult scraping limits.
const (
	MaxAdultTimeoutSeconds = 60
	MaxAdultConcurrency    = 4
)

// Validate checks the adult scraping section on its own.
func (a ScrapeAdultConfig) Validate() error {
	switch a.Provider {
	case "", "tmdb", "metatube", "custom":
	default:
		return fmt.Errorf("scrape.adult.provider must be tmdb|metatube|custom, got %q", a.Provider)
	}
	if a.Enabled && a.Provider == "" {
		return fmt.Errorf("scrape.adult.provider is required when scrape.adult.enabled is true")
	}
	apiBase := strings.TrimSpace(a.APIBase)
	if a.Provider == "metatube" || a.Provider == "custom" {
		if apiBase == "" {
			return fmt.Errorf("scrape.adult.api_base is required when scrape.adult.provider is %s", a.Provider)
		}
	}
	if apiBase != "" && !strings.HasPrefix(apiBase, "http://") && !strings.HasPrefix(apiBase, "https://") {
		return fmt.Errorf("scrape.adult.api_base must start with http:// or https://")
	}
	if a.TimeoutSeconds < 1 || a.TimeoutSeconds > MaxAdultTimeoutSeconds {
		return fmt.Errorf("scrape.adult.timeout_seconds must be between 1 and %d, got %d", MaxAdultTimeoutSeconds, a.TimeoutSeconds)
	}
	if a.Concurrency < 1 || a.Concurrency > MaxAdultConcurrency {
		return fmt.Errorf("scrape.adult.concurrency must be between 1 and %d, got %d", MaxAdultConcurrency, a.Concurrency)
	}
	for site, base := range a.Sites {
		if site == "template" || base == "" {
			continue
		}
		if !strings.HasPrefix(base, "http://") && !strings.HasPrefix(base, "https://") {
			return fmt.Errorf("scrape.adult.sites[%q] must start with http:// or https://", site)
		}
	}
	if a.Enabled && a.Provider == "custom" {
		raw := strings.TrimSpace(a.Template)
		if raw == "" {
			raw = strings.TrimSpace(a.Sites["template"])
		}
		if raw == "" {
			return fmt.Errorf("scrape.adult.template is required when scrape.adult.provider is custom")
		}
		// Inline JSON is checked here so a broken mapping fails on save. A
		// value that is not JSON (or cannot be parsed as JSON) is a file path
		// and is validated when the scraper loads it.
		if err := ValidateAdultTemplateJSON(raw); err != nil {
			return err
		}
	}
	return nil
}

// ValidateAdultTemplateJSON checks the basic structure of an inline custom
// adult scraper template. Non-JSON values (template file paths) are accepted
// untouched.
func ValidateAdultTemplateJSON(raw string) error {
	trimmed := strings.TrimSpace(raw)
	if !strings.HasPrefix(trimmed, "{") && !strings.HasPrefix(trimmed, "[") {
		return nil
	}
	var doc any
	if err := json.Unmarshal([]byte(trimmed), &doc); err != nil {
		return fmt.Errorf("scrape.adult.template: invalid JSON: %w", err)
	}
	if _, ok := doc.(map[string]any); !ok {
		return fmt.Errorf("scrape.adult.template: must be a JSON object")
	}
	var tpl struct {
		Search struct {
			Path string `json:"path"`
		} `json:"search"`
		Detail struct {
			Path   string            `json:"path"`
			Fields map[string]string `json:"fields"`
		} `json:"detail"`
	}
	if err := json.Unmarshal([]byte(trimmed), &tpl); err != nil {
		return fmt.Errorf("scrape.adult.template: %w", err)
	}
	if strings.TrimSpace(tpl.Search.Path) == "" {
		return fmt.Errorf("scrape.adult.template: search.path is required")
	}
	if strings.TrimSpace(tpl.Detail.Path) == "" {
		return fmt.Errorf("scrape.adult.template: detail.path is required")
	}
	if len(tpl.Detail.Fields) == 0 {
		return fmt.Errorf("scrape.adult.template: detail.fields is required")
	}
	return nil
}

// ProxyConfig selects the outbound proxy for scraper requests.
type ProxyConfig struct {
	Mode string `yaml:"mode" json:"mode"` // system | none | http | socks5
	URL  string `yaml:"url" json:"url"`
}

// TMDBConfig points the scraper at TMDB or a compatible mirror.
type TMDBConfig struct {
	APIKey    string `yaml:"api_key" json:"api_key"`
	APIBase   string `yaml:"api_base" json:"api_base"`
	ImageBase string `yaml:"image_base" json:"image_base"`
	Language  string `yaml:"language" json:"language"` // e.g. zh-CN
}

// ScrapeRoot is one folder to index.
type ScrapeRoot struct {
	Path  string `yaml:"path" json:"path"`
	Kind  string `yaml:"kind" json:"kind"`   // auto | movies | tv
	Adult bool   `yaml:"adult" json:"adult"` // new items in this root inherit is_adult=1
}

// DefaultScrapeDB is the index file next to the config by default.
const DefaultScrapeDB = "./meowflix.db"

// DefaultTMDBAPI and DefaultTMDBImages are the public endpoints.
const (
	DefaultTMDBAPI    = "https://api.themoviedb.org/3"
	DefaultTMDBImages = "https://image.tmdb.org/t/p"
)

// Validate checks the scrape section on its own.
func (c ScrapeConfig) Validate() error {
	for i, r := range c.Roots {
		if strings.TrimSpace(r.Path) == "" {
			return fmt.Errorf("scrape.roots[%d].path is required", i)
		}
		switch r.Kind {
		case "", "auto", "movies", "tv":
		default:
			return fmt.Errorf("scrape.roots[%d].kind must be auto|movies|tv, got %q", i, r.Kind)
		}
	}
	for name, v := range map[string]string{"scrape.tmdb.api_base": c.TMDB.APIBase, "scrape.tmdb.image_base": c.TMDB.ImageBase} {
		if v != "" && !strings.HasPrefix(v, "http://") && !strings.HasPrefix(v, "https://") {
			return fmt.Errorf("%s must start with http:// or https://", name)
		}
	}
	switch strings.ToLower(strings.TrimSpace(c.Proxy.Mode)) {
	case "", "system", "none", "http", "socks5":
	default:
		return fmt.Errorf("scrape.proxy.mode must be system|none|http|socks5, got %q", c.Proxy.Mode)
	}
	if m := strings.ToLower(strings.TrimSpace(c.Proxy.Mode)); (m == "http" || m == "socks5") && strings.TrimSpace(c.Proxy.URL) == "" {
		return fmt.Errorf("scrape.proxy.url is required when scrape.proxy.mode is %s", m)
	}
	if err := c.Adult.Validate(); err != nil {
		return err
	}
	return nil
}

// UIConfig controls the built-in web settings page. It is only ever served on
// a loopback address: the page can read credentials and change player paths.
type UIConfig struct {
	Enabled bool   `yaml:"enabled" json:"enabled"`
	Listen  string `yaml:"listen" json:"listen"` // loopback host:port, e.g. 127.0.0.1:18096
	Theme   string `yaml:"theme" json:"theme"`   // auto | light | dark; empty = auto
	// Language of the settings page and tray menu: auto (system) | zh | en.
	Language string `yaml:"language" json:"language"`
	// Nav is the navigation layout: top (default) or side.
	Nav string `yaml:"nav" json:"nav"`
	// Shell selects the desktop interface: auto (use the Flutter shell when
	// it is installed) | flutter | web (always the embedded page). It is the
	// rollout switch for the UI migration; see docs/zh-CN/06-flutter-ui-migration.md.
	Shell string `yaml:"shell" json:"shell"`
	// Backdrop selects the desktop window material: off (solid paper, the
	// default) or mica (Windows 11 22H2+; ignored elsewhere).
	Backdrop string `yaml:"backdrop" json:"backdrop"`
	// Font selects the desktop shell font. Only the Windows shell honours it;
	// other platforms keep their native stack. Empty = the bundled Source Han
	// Sans (思源黑体 / Noto Sans SC); otherwise one of Fonts (a system family).
	Font string `yaml:"font" json:"font"`
	// ImageCache keeps posters and stills on disk between launches so the
	// shell does not re-download them every time. ImageCacheDays is the entry
	// lifetime in days; an entry read near its expiry is renewed silently.
	ImageCache     bool `yaml:"image_cache" json:"image_cache"`
	ImageCacheDays int  `yaml:"image_cache_days" json:"image_cache_days"`
}

// Shells are the ui.shell values.
var Shells = []string{"auto", "flutter", "web"}

// Backdrops are the ui.backdrop values.
var Backdrops = []string{"off", "mica"}

// Fonts are the ui.font values the Windows shell offers as system fonts.
// The bundled Source Han Sans is the default and is selected by leaving
// ui.font empty.
var Fonts = []string{"microsoft_yahei", "simsun", "simhei", "dengxian", "kaiti", "fangsong"}

// Image cache defaults: one month, renewed silently near expiry.
const (
	DefaultImageCacheDays = 30
	MaxImageCacheDays     = 3650
)

// languageTag accepts "auto" or a BCP-47 style tag: zh, en, ja, zh-CN, pt-BR.
// The daemon itself only ships Chinese and English copy, but the settings page
// may provide more, so the config must not reject a tag the UI already speaks.
var languageTag = regexp.MustCompile(`^[A-Za-z]{2,3}([-_][A-Za-z0-9]{2,8})*$`)

// Themes are the four fixed ui.theme colour schemes. The pre-four-scheme
// auto/light/dark values are still accepted so an existing config keeps
// working; the UIs map them to the closest scheme.
var Themes = []string{"dark_gold", "dark_warm", "light_full", "light_warm", "oled"}

var legacyThemes = []string{"auto", "light", "dark"}

// Navs are the ui.nav layouts; top is the original header bar.
var Navs = []string{"top", "side"}

// NavConfig is the navigation bar's layout and entries. It has its own section
// so the nav settings tab and the general tab never hold the same section:
// two tabs writing one section would collide on the config revision.
type NavConfig struct {
	// Position is where the navigation sits: top (default) or side. It
	// replaces ui.nav, which is still read while this is empty.
	Position string `yaml:"position" json:"position"`
	// Start is the side rail's state at launch: expanded (default) or
	// collapsed.
	Start string `yaml:"start" json:"start"`
	// Search keeps the search field at the top of the rail. When it is off
	// the search entry moves back into the item list.
	Search *bool `yaml:"search,omitempty" json:"search,omitempty"`
	// Genres are the genre shortcuts shown under the rail's type section, in
	// order. It replaces library.nav_genres.
	Genres []string `yaml:"genres" json:"genres"`
	// Items are the rail's entries in order. An entry that is not listed is
	// appended in its default position; `on: false` hides it.
	Items []NavItemConfig `yaml:"items" json:"items"`
}

// NavItemConfig is one side-rail entry. On is a pointer so a missing key means
// "shown".
type NavItemConfig struct {
	Path string `yaml:"path" json:"path"`
	On   *bool  `yaml:"on,omitempty" json:"on,omitempty"`
}

// NavStarts are the nav.start values.
var NavStarts = []string{"expanded", "collapsed"}

// NavItemPaths are the entries nav.items may hold, in their default order.
// Home is always first and Settings always last, so neither is listed; the
// search entry follows nav.search instead of the list.
var NavItemPaths = []string{"/recent", "/movies", "/tv", "/collections", "/playlists"}

// DefaultNavItems is the rail order used when nav.items is empty.
func DefaultNavItems() []NavItemConfig {
	out := make([]NavItemConfig, 0, len(NavItemPaths))
	for _, p := range NavItemPaths {
		out = append(out, NavItemConfig{Path: p})
	}
	return out
}

// NavItems returns the configured entries, or the default order when the key
// is absent (an older config, or a user who never opened the nav settings).
func (n NavConfig) NavItems() []NavItemConfig {
	if len(n.Items) == 0 {
		return DefaultNavItems()
	}
	return n.Items
}

// SearchShown reports whether the rail's search field is on (the default).
func (n NavConfig) SearchShown() bool { return n.Search == nil || *n.Search }

// Visible reports whether an entry should be rendered.
func (i NavItemConfig) Visible() bool { return i.On == nil || *i.On }

// Validate checks the nav section on its own.
func (n NavConfig) Validate() error {
	if n.Position != "" && !slices.Contains(Navs, n.Position) {
		return fmt.Errorf("nav.position must be one of %s, got %q", strings.Join(Navs, "|"), n.Position)
	}
	if n.Start != "" && !slices.Contains(NavStarts, n.Start) {
		return fmt.Errorf("nav.start must be one of %s, got %q", strings.Join(NavStarts, "|"), n.Start)
	}
	seen := map[string]bool{}
	for i, it := range n.Items {
		if !slices.Contains(NavItemPaths, it.Path) {
			return fmt.Errorf("nav.items[%d].path must be one of %s, got %q", i, strings.Join(NavItemPaths, "|"), it.Path)
		}
		if seen[it.Path] {
			return fmt.Errorf("nav.items[%d] repeats %q", i, it.Path)
		}
		seen[it.Path] = true
	}
	return nil
}

// TrayConfig controls the system tray icon (Windows, console/autostart mode
// only) and the logo style used by the tray and the settings page.
type TrayConfig struct {
	Enabled bool   `yaml:"enabled" json:"enabled"`
	Icon    string `yaml:"icon" json:"icon"` // one of IconStyles; empty = DefaultIconStyle
}

// IconStyles are the selectable logo styles (generated by tools/genlogo).
var IconStyles = []string{"classic", "screen", "line", "night", "dev"}

// DefaultIconStyle is the logo used when tray.icon is empty.
const DefaultIconStyle = "classic"

// DevIconStyle marks a local development build in the tray/taskbar and the
// settings-page logo. ApplyDevDefaults selects it unless the user chose a style.
const DevIconStyle = "dev"

// IconStyle returns the configured style, or the default when unset.
func (t TrayConfig) IconStyle() string {
	if t.Icon == "" {
		return DefaultIconStyle
	}
	return t.Icon
}

// Validate checks the tray section on its own.
func (t TrayConfig) Validate() error {
	if t.Icon == "" || slices.Contains(IconStyles, t.Icon) {
		return nil
	}
	return fmt.Errorf("tray.icon must be one of %s, got %q", strings.Join(IconStyles, "|"), t.Icon)
}

// UpdateConfig controls update checks against GitHub Releases.
type UpdateConfig struct {
	Enabled       bool   `yaml:"enabled" json:"enabled"`               // periodic background check
	AutoInstall   bool   `yaml:"auto_install" json:"auto_install"`     // install found updates without asking
	IntervalHours int    `yaml:"interval_hours" json:"interval_hours"` // hours between checks
	Prerelease    bool   `yaml:"prerelease" json:"prerelease"`         // also consider pre-releases
	Repo          string `yaml:"repo" json:"repo"`                     // owner/name
	APIBase       string `yaml:"api_base" json:"api_base"`             // GitHub API base URL
	// Mirror rewrites download URLs (assets, checksums). Either a prefix
	// ("https://ghfast.top/" -> https://ghfast.top/https://github.com/...) or a
	// template containing {url}. Empty downloads from github.com directly.
	Mirror string `yaml:"mirror" json:"mirror"`
}

// DefaultUIListen is the default loopback address of the settings page.
const DefaultUIListen = "127.0.0.1:18096"

// DevUIListen is the loopback address used by local development builds, so a
// dev instance can run beside an installed release on the default port.
const DevUIListen = "127.0.0.1:18197"

// OpenlistConfig configures the openlist (AList-compatible) direct-cloud
// strategy: when a server-side file path is not present on a local mount, its
// path is mapped into openlist and resolved to a cloud-direct raw URL via the
// openlist API. Leave Host empty to disable openlist entirely.
type OpenlistConfig struct {
	Host  string `yaml:"host" json:"host"`   // e.g. http://192.168.31.10:5255
	Token string `yaml:"token" json:"token"` // openlist API key (env: MEOWFLIX_OPENLIST_TOKEN)
	// PathMaps rewrite a server-side path prefix (Src) to the openlist path
	// prefix (Dst). e.g. Src "/volume1/video" Dst "" turns
	// /volume1/video/123Pan/电影/x.mp4 into openlist path /123Pan/电影/x.mp4.
	PathMaps []PathMap `yaml:"path_maps" json:"path_maps"`
}

// ServerConfig describes how to reach and authenticate against the media server.
type ServerConfig struct {
	// Enabled turns the Emby/Jellyfin casting plugin on. The local library
	// and local playback work regardless of this switch.
	Enabled    bool       `yaml:"enabled" json:"enabled"`
	Type       ServerType `yaml:"type" json:"type"`
	Address    string     `yaml:"address" json:"address"`
	Username   string     `yaml:"username" json:"username"`
	Password   string     `yaml:"password" json:"password"`
	APIKey     string     `yaml:"api_key" json:"api_key"`
	DeviceName string     `yaml:"device_name" json:"device_name"`
	// SkipTLSVerify disables server certificate verification (self-signed). Off by default.
	SkipTLSVerify bool `yaml:"skip_tls_verify" json:"skip_tls_verify"`
}

// PathMap maps a server-side path prefix to a local (mounted) path prefix.
type PathMap struct {
	Src string `yaml:"src" json:"src"`
	Dst string `yaml:"dst" json:"dst"`
}

// PlaybackConfig controls how a media source is turned into a playable target.
type PlaybackConfig struct {
	PathMaps          []PathMap            `yaml:"path_maps" json:"path_maps"`
	ForceDiskPrefixes []string             `yaml:"force_disk_prefixes" json:"force_disk_prefixes"`
	DirectURLHosts    []string             `yaml:"direct_url_hosts" json:"direct_url_hosts"`
	PathCheck         bool                 `yaml:"path_check" json:"path_check"`
	OneInstance       bool                 `yaml:"one_instance" json:"one_instance"`
	Skip              SkipConfig           `yaml:"skip" json:"skip"`
	Cinema            PlaybackCinemaConfig `yaml:"cinema" json:"cinema"`
	// AutoNext enables automatic next-episode playback in the built-in player.
	// Default off: the player asks at the end of an episode instead.
	AutoNext bool `yaml:"auto_next" json:"auto_next"`
}

// PlaybackCinemaConfig controls the cinema pre-roll: shuffle a few local
// trailers/featurettes before a movie that starts from the beginning.
type PlaybackCinemaConfig struct {
	Enabled        bool     `yaml:"enabled" json:"enabled"`
	PreRollMin     int      `yaml:"pre_roll_min" json:"pre_roll_min"`
	PreRollMax     int      `yaml:"pre_roll_max" json:"pre_roll_max"`
	Sources        []string `yaml:"sources" json:"sources"`
	Folder         string   `yaml:"folder" json:"folder"`
	ExcludeCurrent bool     `yaml:"exclude_current" json:"exclude_current"`
	MaxClipMinutes int      `yaml:"max_clip_minutes" json:"max_clip_minutes"`
	NoRepeatRecent int      `yaml:"no_repeat_recent" json:"no_repeat_recent"`
	IncludeAdult   bool     `yaml:"include_adult" json:"include_adult"`
}

// Validate checks the cinema section. adultEnabled is scrape.adult.enabled;
// when omitted IncludeAdult is treated as unsupported.
func (c PlaybackCinemaConfig) Validate(adultEnabled ...bool) error {
	if c.PreRollMin < 0 || c.PreRollMin > 5 {
		return fmt.Errorf("playback.cinema.pre_roll_min must be between 0 and 5, got %d", c.PreRollMin)
	}
	if c.PreRollMax < 0 || c.PreRollMax > 5 {
		return fmt.Errorf("playback.cinema.pre_roll_max must be between 0 and 5, got %d", c.PreRollMax)
	}
	if c.PreRollMin > c.PreRollMax {
		return fmt.Errorf("playback.cinema.pre_roll_min must be <= pre_roll_max (%d > %d)", c.PreRollMin, c.PreRollMax)
	}
	if c.MaxClipMinutes < 0 {
		return fmt.Errorf("playback.cinema.max_clip_minutes must be >= 0, got %d", c.MaxClipMinutes)
	}
	if c.NoRepeatRecent < 0 {
		return fmt.Errorf("playback.cinema.no_repeat_recent must be >= 0, got %d", c.NoRepeatRecent)
	}
	for _, src := range c.Sources {
		switch src {
		case "trailers", "featurettes", "extras":
		default:
			return fmt.Errorf("playback.cinema.sources contains unsupported value %q (use trailers|featurettes|extras)", src)
		}
	}
	if c.Folder != "" && strings.TrimSpace(c.Folder) == "" {
		return fmt.Errorf("playback.cinema.folder must not be blank")
	}
	if c.IncludeAdult {
		on := len(adultEnabled) > 0 && adultEnabled[0]
		if !on {
			return fmt.Errorf("playback.cinema.include_adult requires scrape.adult.enabled=true")
		}
	}
	return nil
}

func boolPtr(b bool) *bool { return &b }

// SkipConfig controls automatic intro/outro skipping. Boolean fields are
// pointers so a missing key means "on": only an explicit false disables it.
type SkipConfig struct {
	AutoIntro      *bool  `yaml:"auto_intro,omitempty" json:"auto_intro,omitempty"`
	AutoOutro      *bool  `yaml:"auto_outro,omitempty" json:"auto_outro,omitempty"`
	ExternalLookup *bool  `yaml:"external_lookup,omitempty" json:"external_lookup,omitempty"`
	ExternalURL    string `yaml:"external_url,omitempty" json:"external_url,omitempty"`
}

// AutoIntroOn reports whether the intro is skipped automatically.
func (s SkipConfig) AutoIntroOn() bool { return s.AutoIntro == nil || *s.AutoIntro }

// AutoOutroOn reports whether the outro is skipped automatically.
func (s SkipConfig) AutoOutroOn() bool { return s.AutoOutro == nil || *s.AutoOutro }

// ExternalLookupOn reports whether the external intro database is queried.
func (s SkipConfig) ExternalLookupOn() bool { return s.ExternalLookup == nil || *s.ExternalLookup }

// Validate checks playback.skip on its own.
func (s SkipConfig) Validate() error {
	if s.ExternalURL != "" && !strings.HasPrefix(s.ExternalURL, "http://") && !strings.HasPrefix(s.ExternalURL, "https://") {
		return fmt.Errorf("playback.skip.external_url must start with http:// or https://")
	}
	return nil
}

// PlayerByPath selects a specific player when the media path matches keywords.
type PlayerByPath struct {
	Player string   `yaml:"player" json:"player"`
	Match  []string `yaml:"match" json:"match"`
}

// PlayersConfig configures which player to launch and where the binaries live.
type PlayersConfig struct {
	// Cast overrides only new remote Play requests. Empty inherits the legacy registry.
	Cast       string            `yaml:"cast" json:"cast,omitempty"`
	Default    string            `yaml:"default" json:"default"`
	ByPath     []PlayerByPath    `yaml:"by_path" json:"by_path"`
	Exe        map[string]string `yaml:"exe" json:"exe"`
	Fullscreen bool              `yaml:"fullscreen" json:"fullscreen"` // launch players in fullscreen mode
}

// SubtitleConfig holds subtitle selection preferences (keyword priority).
type SubtitleConfig struct {
	Priority []string `yaml:"priority" json:"priority"`
}

// VersionConfig holds multi-version selection preferences (keyword priority).
type VersionConfig struct {
	Prefer []string `yaml:"prefer" json:"prefer"`
}

// LogConfig controls logging output.
type LogConfig struct {
	Level         string `yaml:"level" json:"level"`
	File          string `yaml:"file" json:"file"`
	MaskSensitive bool   `yaml:"mask_sensitive" json:"mask_sensitive"`
}

// Load reads, parses and validates a config file at path, then applies
// environment overrides. It returns a usable Config or a descriptive error.
func Load(path string) (*Config, error) {
	cfg, err := Parse(path, true)
	if err != nil {
		return nil, err
	}
	if err := cfg.Validate(); err != nil {
		return nil, fmt.Errorf("invalid config %q: %w", path, err)
	}
	return cfg, nil
}

// Parse reads and parses a config file on top of Default() without
// validating it. withEnv applies environment overrides; the settings UI reads
// with withEnv=false so values from the environment are never written to disk.
func Parse(path string, withEnv bool) (*Config, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config %q: %w", path, err)
	}
	return ParseBytes(raw, path, withEnv)
}

// ParseBytes is Parse for in-memory content; name is used in error messages.
func ParseBytes(raw []byte, name string, withEnv bool) (*Config, error) {
	cfg := Default()
	if err := yaml.Unmarshal(raw, cfg); err != nil {
		return nil, fmt.Errorf("parse config %q: %w", name, err)
	}
	cfg.migrateNav()
	if withEnv {
		cfg.applyEnvOverrides()
	}
	return cfg, nil
}

// migrateNav folds the pre-nav-section keys into nav while the old ones are
// still readable: ui.nav → nav.position, library.nav_genres → nav.genres.
// The old keys are only read, never written by the UIs.
// NavPosition is the effective navigation layout: nav.position, falling back
// to the older ui.nav and finally to top.
func (c Config) NavPosition() string {
	if c.Nav.Position != "" {
		return c.Nav.Position
	}
	if c.UI.Nav != "" {
		return c.UI.Nav
	}
	return "top"
}

func (c *Config) migrateNav() {
	if c.Nav.Position == "" {
		c.Nav.Position = c.UI.Nav
	}
	if c.Nav.Position == "" {
		c.Nav.Position = "top"
	}
	if len(c.Nav.Genres) == 0 && len(c.Library.NavGenres) > 0 {
		c.Nav.Genres = append([]string(nil), c.Library.NavGenres...)
	}
}

// WithEnv returns a deep copy of c with environment overrides applied.
func (c *Config) WithEnv() *Config {
	cp := c.Clone()
	cp.applyEnvOverrides()
	return cp
}

// Clone returns a deep copy of c (via a YAML round trip).
func (c *Config) Clone() *Config {
	raw, err := yaml.Marshal(c)
	if err != nil {
		panic(fmt.Sprintf("config: clone marshal: %v", err)) // only plain data types; cannot fail
	}
	cp := &Config{}
	if err := yaml.Unmarshal(raw, cp); err != nil {
		panic(fmt.Sprintf("config: clone unmarshal: %v", err))
	}
	return cp
}

// Default returns a Config populated with sensible defaults.
func Default() *Config {
	host, _ := os.Hostname()
	if host == "" {
		host = "MeowFlix"
	}
	return &Config{
		Server: ServerConfig{
			Enabled:    true,
			Type:       ServerEmby,
			DeviceName: "MeowFlix (" + host + ")",
		},
		Playback: PlaybackConfig{PathCheck: false, OneInstance: false, Skip: SkipConfig{
			AutoIntro: boolPtr(true), AutoOutro: boolPtr(true), ExternalLookup: boolPtr(true),
		}, Cinema: PlaybackCinemaConfig{
			Enabled: false, PreRollMin: 1, PreRollMax: 2,
			Sources:        []string{"trailers", "featurettes"},
			ExcludeCurrent: true, MaxClipMinutes: 5, NoRepeatRecent: 20,
		}},
		Players: PlayersConfig{Default: "builtin", Exe: map[string]string{}},
		Log:     LogConfig{Level: "info", MaskSensitive: true},
		UI:      UIConfig{Enabled: true, Listen: DefaultUIListen, Theme: "dark_gold", Language: "auto", Nav: "top", Backdrop: "off", ImageCache: true, ImageCacheDays: DefaultImageCacheDays},
		Tray:    TrayConfig{Enabled: false, Icon: DefaultIconStyle}, // off: same as before the tray existed
		Library: LibraryConfig{GenreShelves: true, Ambient: "follow", NavGenres: []string{}, TopFade: true},
		Agent:   AgentConfig{Stream: AgentStreamConfig{TTLMinutes: DefaultStreamTTLMinutes}},
		Private: PrivateConfig{Enabled: false, AutoLockMinutes: 10, HideWhenLocked: true},
		Scrape: ScrapeConfig{Enabled: true, DB: DefaultScrapeDB, WriteNFO: true, DownloadImages: true,
			ReuseNFO: true, Proxy: ProxyConfig{Mode: "system"}, TMDB: TMDBConfig{
				APIBase: DefaultTMDBAPI, ImageBase: DefaultTMDBImages, Language: "zh-CN",
			}, Adult: ScrapeAdultConfig{Language: "zh-CN", TimeoutSeconds: 15, Concurrency: 1}},
		Update: UpdateConfig{
			Enabled:       true,
			IntervalHours: 24,
			Repo:          "EasyTidy/MeowFlix",
			APIBase:       "https://api.github.com",
		},
	}
}

// ApplyDevDefaults makes a local development instance safe to run beside an
// installed release: its own settings port, the dev logo, and no auto-update.
// Explicit ui.listen and tray.icon values are kept.
func (c *Config) ApplyDevDefaults() {
	if c.UI.Listen == DefaultUIListen {
		c.UI.Listen = DevUIListen
	}
	if c.Tray.Icon == "" || c.Tray.Icon == DefaultIconStyle {
		c.Tray.Icon = DevIconStyle
	}
	c.Update.Enabled = false
}

// envOverrides maps each supported environment variable to the config key it
// overrides and a setter.
var envOverrides = []struct {
	env, key string
	set      func(*Config, string)
}{
	{"MEOWFLIX_SERVER_ADDRESS", "server.address", func(c *Config, v string) { c.Server.Address = v }},
	{"MEOWFLIX_USERNAME", "server.username", func(c *Config, v string) { c.Server.Username = v }},
	{"MEOWFLIX_PASSWORD", "server.password", func(c *Config, v string) { c.Server.Password = v }},
	{"MEOWFLIX_API_KEY", "server.api_key", func(c *Config, v string) { c.Server.APIKey = v }},
	{"MEOWFLIX_OPENLIST_TOKEN", "openlist.token", func(c *Config, v string) { c.Openlist.Token = v }},
}

// EnvOverriddenKeys lists the config keys currently overridden by
// environment variables, e.g. ["server.password"].
func EnvOverriddenKeys() []string {
	var keys []string
	for _, o := range envOverrides {
		if os.Getenv(o.env) != "" {
			keys = append(keys, o.key)
		}
	}
	return keys
}

// applyEnvOverrides lets sensitive fields be supplied via environment variables
// (MEOWFLIX_SERVER_ADDRESS, MEOWFLIX_USERNAME, MEOWFLIX_PASSWORD, MEOWFLIX_API_KEY).
func (c *Config) applyEnvOverrides() {
	for _, o := range envOverrides {
		if v := os.Getenv(o.env); v != "" {
			o.set(c, v)
		}
	}
}

// Validate checks required fields and internal consistency.
func (c *Config) Validate() error {
	if c.Server.Enabled {
		switch c.Server.Type {
		case ServerEmby, ServerJellyfin:
		default:
			// Plex is not implemented; accepting it only produced a retry
			// loop with an error every 15 seconds.
			return fmt.Errorf("server.type must be emby|jellyfin, got %q", c.Server.Type)
		}
		if strings.TrimSpace(c.Server.Address) == "" {
			return fmt.Errorf("server.address is required")
		}
		if !strings.HasPrefix(c.Server.Address, "http://") && !strings.HasPrefix(c.Server.Address, "https://") {
			return fmt.Errorf("server.address must start with http:// or https://")
		}
		// A username with an empty password is valid: Emby/Jellyfin users can
		// be configured without a password. An API key alone is also enough.
		if c.Server.APIKey == "" && strings.TrimSpace(c.Server.Username) == "" {
			return fmt.Errorf("provide server.api_key or server.username")
		}
	}
	switch c.Players.Cast {
	case "", "auto", "mpv", "vlc", "mpc-hc", "potplayer":
	default:
		return fmt.Errorf("unsupported players.cast %q", c.Players.Cast)
	}
	if c.Players.Default == "" {
		return fmt.Errorf("players.default is required")
	}
	for i, pm := range c.Playback.PathMaps {
		if pm.Src == "" || pm.Dst == "" {
			return fmt.Errorf("playback.path_maps[%d] needs both src and dst", i)
		}
	}
	if c.Openlist.Host != "" {
		if !strings.HasPrefix(c.Openlist.Host, "http://") && !strings.HasPrefix(c.Openlist.Host, "https://") {
			return fmt.Errorf("openlist.host must start with http:// or https://")
		}
		if c.Openlist.Token == "" {
			return fmt.Errorf("openlist.token is required when openlist.host is set")
		}
		// Openlist path maps only require a Src prefix; Dst may be empty (root).
		for i, pm := range c.Openlist.PathMaps {
			if pm.Src == "" {
				return fmt.Errorf("openlist.path_maps[%d] needs a src prefix", i)
			}
		}
	}
	if err := c.UI.Validate(); err != nil {
		return err
	}
	if err := c.Nav.Validate(); err != nil {
		return err
	}
	if err := c.Tray.Validate(); err != nil {
		return err
	}
	if err := c.Scrape.Validate(); err != nil {
		return err
	}
	if err := c.Library.Validate(); err != nil {
		return err
	}
	if err := c.Agent.Validate(); err != nil {
		return err
	}
	if err := c.Private.Validate(); err != nil {
		return err
	}
	if err := c.Playback.Skip.Validate(); err != nil {
		return err
	}
	if err := c.Playback.Cinema.Validate(c.Scrape.Adult.Enabled); err != nil {
		return err
	}
	return c.Update.Validate()
}

// Validate checks the settings page section on its own.
func (u UIConfig) Validate() error {
	if u.Language != "" && u.Language != "auto" && !languageTag.MatchString(u.Language) {
		return fmt.Errorf(`ui.language must be "auto" or a language tag such as zh, en or zh-CN, got %q`, u.Language)
	}
	if u.Theme != "" && !slices.Contains(Themes, u.Theme) && !slices.Contains(legacyThemes, u.Theme) {
		return fmt.Errorf("ui.theme must be one of %s, got %q", strings.Join(Themes, "|"), u.Theme)
	}
	if u.Nav != "" && !slices.Contains(Navs, u.Nav) {
		return fmt.Errorf("ui.nav must be one of %s, got %q", strings.Join(Navs, "|"), u.Nav)
	}
	if u.Shell != "" && !slices.Contains(Shells, u.Shell) {
		return fmt.Errorf("ui.shell must be one of %s, got %q", strings.Join(Shells, "|"), u.Shell)
	}
	if u.Backdrop != "" && !slices.Contains(Backdrops, u.Backdrop) {
		return fmt.Errorf("ui.backdrop must be one of %s, got %q", strings.Join(Backdrops, "|"), u.Backdrop)
	}
	if u.Font != "" && !slices.Contains(Fonts, u.Font) {
		return fmt.Errorf("ui.font must be one of %s, got %q", strings.Join(Fonts, "|"), u.Font)
	}
	if u.ImageCacheDays != 0 && (u.ImageCacheDays < 1 || u.ImageCacheDays > MaxImageCacheDays) {
		return fmt.Errorf("ui.image_cache_days must be between 1 and %d, got %d", MaxImageCacheDays, u.ImageCacheDays)
	}
	if !u.Enabled {
		return nil
	}
	if err := validateLoopback(u.Listen); err != nil {
		return fmt.Errorf("ui.listen: %w", err)
	}
	return nil
}

// validateLoopback requires host:port with a loopback host.
func validateLoopback(addr string) error {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("must be host:port, got %q", addr)
	}
	if n, perr := strconv.Atoi(port); perr != nil || n < 1 || n > 65535 {
		return fmt.Errorf("invalid port %q", port)
	}
	if host == "localhost" {
		return nil
	}
	if ip := net.ParseIP(host); ip == nil || !ip.IsLoopback() {
		return fmt.Errorf("host must be a loopback address (127.0.0.1, ::1 or localhost), got %q", host)
	}
	return nil
}

// Validate checks the update section on its own.
func (u UpdateConfig) Validate() error {
	if u.Enabled && u.IntervalHours < 1 {
		return fmt.Errorf("update.interval_hours must be >= 1")
	}
	if u.Repo != "" && strings.Count(u.Repo, "/") != 1 {
		return fmt.Errorf("update.repo must be owner/name, got %q", u.Repo)
	}
	for name, v := range map[string]string{"update.api_base": u.APIBase, "update.mirror": u.Mirror} {
		if v != "" && !strings.HasPrefix(v, "http://") && !strings.HasPrefix(v, "https://") {
			return fmt.Errorf("%s must start with http:// or https://", name)
		}
	}
	return nil
}
