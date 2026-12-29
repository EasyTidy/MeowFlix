// Package ui serves the local settings page: a small embedded web app that
// edits the config file, shows daemon status and drives updates.
//
// The page can read credentials and point the daemon at arbitrary player
// executables, so the server binds to loopback only and rejects requests that
// could come from another site: the Host header must name the loopback
// listener (blocks DNS rebinding), and state-changing requests must be
// same-origin JSON (blocks CSRF from other local web pages).
package ui

import (
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/EasyTidy/MeowFlix/internal/agent"
	"github.com/EasyTidy/MeowFlix/internal/agentskills"
	"github.com/EasyTidy/MeowFlix/internal/app"
	"github.com/EasyTidy/MeowFlix/internal/config"
	"github.com/EasyTidy/MeowFlix/internal/i18n"
	"github.com/EasyTidy/MeowFlix/internal/install"
	"github.com/EasyTidy/MeowFlix/internal/trakt"
	"github.com/EasyTidy/MeowFlix/internal/traktsync"
	"github.com/EasyTidy/MeowFlix/internal/update"
	"github.com/EasyTidy/MeowFlix/pkg/mediaserver"
	"github.com/EasyTidy/MeowFlix/pkg/mediaserver/emby"
	"github.com/EasyTidy/MeowFlix/pkg/playback"
	"github.com/EasyTidy/MeowFlix/pkg/scrape"
	"github.com/EasyTidy/MeowFlix/pkg/source"
)

//go:embed web
var webFS embed.FS

// APIVersion is the interface contract level. The desktop shell refuses to
// start against a daemon that reports a different value, so the two are always
// shipped together (see docs/zh-CN/06-flutter-ui-migration.md, 6.1).
const APIVersion = 1

// Status is the daemon state shown on the page.
type Status struct {
	APIVersion     int      `json:"api_level"`
	Version        string   `json:"version"`
	Commit         string   `json:"commit"`
	BuildDate      string   `json:"build_date"`
	ConfigPath     string   `json:"config_path"`
	Exe            string   `json:"exe,omitempty"` // running binary, for MCP client configs
	State          string   `json:"state"`         // starting | running | retrying | config_error | stopped
	Error          string   `json:"error,omitempty"`
	Playing        bool     `json:"playing"`
	PendingReload  bool     `json:"pending_reload"`
	PendingRestart bool     `json:"pending_restart"`
	Notes          []string `json:"notes,omitempty"`
	EnvOverrides   []string `json:"env_overrides,omitempty"`
	Icon           string   `json:"icon"`     // logo style in use
	Theme          string   `json:"theme"`    // ui.theme: auto | light | dark
	Language       string   `json:"language"` // ui.language: auto | zh | en
	Nav            string   `json:"nav"`      // nav.position: top | side
	// The side rail's own settings: start state, search field, genre
	// shortcuts and entry order. nav_search is a pointer so an older daemon
	// that does not send it keeps the field visible.
	NavStart  string          `json:"nav_start,omitempty"` // expanded | collapsed
	NavSearch *bool           `json:"nav_search,omitempty"`
	NavGenres []string        `json:"nav_genres,omitempty"`
	NavItems  []NavItemStatus `json:"nav_items,omitempty"`
	// TopFade / Ambient mirror library.top_fade and library.ambient so the
	// shell can style the top bar and the page fades.
	TopFade        bool                 `json:"top_fade"`
	Ambient        string               `json:"ambient,omitempty"`
	Backdrop       string               `json:"backdrop,omitempty"`         // ui.backdrop: off | mica
	Font           string               `json:"font,omitempty"`             // ui.font: "" (bundled) | system family
	ImageCache     bool                 `json:"image_cache"`                // ui.image_cache
	ImageCacheDays int                  `json:"image_cache_days,omitempty"` // ui.image_cache_days
	Emby           *EmbyStatus          `json:"emby,omitempty"`
	Connected      bool                 `json:"connected"` // authenticated with the media server
	Local          bool                 `json:"local"`     // scraped local library available
	LocalItems     int                  `json:"local_items,omitempty"`
	NowPlaying     *playback.NowPlaying `json:"now_playing,omitempty"`
	Cast           *app.CastStatus      `json:"cast,omitempty"`
	PlayerDefault  string               `json:"player_default,omitempty"`
	Update         *update.Result       `json:"update,omitempty"`
	UpdateError    string               `json:"update_error,omitempty"`
	// AgentSkillsEnabled mirrors agent.skills.enabled: the local CLI refuses
	// to run while it is off; nil on an older daemon that does not report it.
	AgentSkillsEnabled *bool `json:"agent_skills_enabled,omitempty"`
	Updating           bool  `json:"updating"`
}

// NavItemStatus is one side-rail entry as the shell renders it: a path and
// whether it is on. The default order and the "on" default are applied by the
// daemon, so the shell never has to guess from a partial list.
type NavItemStatus struct {
	Path string `json:"path"`
	On   bool   `json:"on"`
}

// EmbyStatus is the state of the optional Emby casting plugin, shown in the
// Emby settings tab. Local library playback does not depend on it.
type EmbyStatus struct {
	Enabled bool   `json:"enabled"`
	State   string `json:"state"` // starting | disabled | connecting | connected | error
	Error   string `json:"error,omitempty"`
}

// EmbyServerInfo is one saved media server as the settings page sees it.
// Secrets are reported as "set" flags, never sent to the page.
type EmbyServerInfo struct {
	ID            int64  `json:"id"`
	Name          string `json:"name"`
	Type          string `json:"type"`
	Address       string `json:"address"`
	Username      string `json:"username"`
	PasswordSet   bool   `json:"password_set"`
	APIKeySet     bool   `json:"api_key_set"`
	DeviceName    string `json:"device_name"`
	SkipTLSVerify bool   `json:"skip_tls_verify"`
}

// EmbyServerInput is an add/edit form for a saved media server. Empty
// password/api_key on update keeps the stored value.
type EmbyServerInput struct {
	Name          string `json:"name"`
	Type          string `json:"type"`
	Address       string `json:"address"`
	Username      string `json:"username"`
	Password      string `json:"password"`
	APIKey        string `json:"api_key"`
	DeviceName    string `json:"device_name"`
	SkipTLSVerify bool   `json:"skip_tls_verify"`
	// KeepSecrets copies the config-file server's password/api key when adding
	// the first saved server with those fields left blank. Used when a server
	// that so far only lived in the config file is edited in the UI.
	KeepSecrets bool `json:"keep_secrets,omitempty"`
	// FirstOnly makes a concurrent quick-setup request a no-op if a server
	// already exists. Ordinary additions from the settings page are unaffected.
	FirstOnly bool `json:"first_only,omitempty"`
}

// EmbyServerTestResult is what a successful connection test reports back:
// the server's friendly name and the resolved sign-in (for password-free
// servers the username is picked from /Users/Public).
type EmbyServerTestResult struct {
	OK       bool   `json:"ok"`
	Name     string `json:"name,omitempty"`
	Type     string `json:"type,omitempty"`
	Username string `json:"username,omitempty"`
}

// EmbyServersStatus is the saved-server list plus the active selection.
type EmbyServersStatus struct {
	Servers   []EmbyServerInfo `json:"servers"`
	ActiveID  int64            `json:"active_id"`  // config default (settings page)
	CurrentID int64            `json:"current_id"` // runtime switch (side nav), 0 = config
	// ConfigAddress lets the page mark the saved server that the config file
	// currently mirrors when CurrentID is 0.
	ConfigAddress string `json:"config_address,omitempty"`
	// ConfigName / ConfigType describe the config-file server, so the source
	// menu can show a readable name and a type badge before it is saved.
	ConfigName string `json:"config_name,omitempty"`
	ConfigType string `json:"config_type,omitempty"`
	// The rest of the config-file server's fields let the settings page edit
	// it with the same dialog as a saved server (secrets only as flags).
	ConfigUsername      string `json:"config_username,omitempty"`
	ConfigPasswordSet   bool   `json:"config_password_set,omitempty"`
	ConfigAPIKeySet     bool   `json:"config_api_key_set,omitempty"`
	ConfigDeviceName    string `json:"config_device_name,omitempty"`
	ConfigSkipTLSVerify bool   `json:"config_skip_tls_verify,omitempty"`
}

// PrivateStatus reports the private-library lock state. It never carries
// credentials or unlock material.
type PrivateStatus struct {
	Enabled         bool  `json:"enabled"`
	Locked          bool  `json:"locked"`
	HelloAvailable  bool  `json:"hello_available"`
	HelloEnabled    bool  `json:"hello_enabled"`
	AutoLockMinutes int   `json:"auto_lock_minutes"`
	LastActivity    int64 `json:"last_activity"`
}

// LocalPlayOptions selects where and how local playback starts.
type LocalPlayOptions struct {
	FromStart  bool   // ignore saved progress
	FromHere   bool   // play this item and queue the following episodes
	PlaylistID int64  // play from this playlist starting at the item
	Path       string // chosen file version (must belong to the item)
	Audio      int    // 1-based audio track ordinal, 0 = player default
}

// Backend is what the page controls; the daemon implements it.
type Backend interface {
	// Status reports the daemon state with messages in lang (zh | en).
	Status(lang string) Status
	ConfigPath() string
	// Reload re-reads the config file and applies it.
	Reload()
	// CheckUpdate queries for a newer release.
	CheckUpdate(ctx context.Context) (*update.Result, error)
	// InstallUpdate installs the last checked release and schedules a restart.
	InstallUpdate(ctx context.Context) error
	// Library is the media server's library, or nil while not connected.
	Library() mediaserver.Browser
	// UserState writes favorites / played flags to the media server, or nil
	// while not connected.
	UserState() mediaserver.UserState
	// Player drives local playback.
	Player() Player
	// InstallStatus reports the start methods (autostart, service, shortcut).
	InstallStatus() install.Status
	// IsService reports whether this process is the Windows service.
	IsService() bool
	// InstallAction changes a start method and returns a message for the user.
	InstallAction(ctx context.Context, action, lang string) (string, error)
	// LocalLibrary is the scraped SQLite library, or nil when disabled.
	LocalLibrary() LocalLibrary
	// LocalImageBase is the TMDB image base used by the image proxy.
	LocalImageBase() string
	// LocalSettings controls the local library homepage layout.
	LocalSettings() config.LibraryConfig
	// NavSettings is the navigation section, which decides the side rail's
	// genre shortcuts and entry order (and fills nav_genres for the web UI).
	NavSettings() config.NavConfig
	// LocalPlay plays a local-library item; LocalStop stops it.
	LocalPlay(itemID int64, opts LocalPlayOptions) error
	LocalStop() error
	// Private-library lock. Unlock happens only through the local UI; the
	// unlocked state lives in daemon memory and is never persisted.
	PrivateUnlocked() bool
	PrivateStatus() PrivateStatus
	PrivateUnlock(method, password string) error
	PrivateLock() error
	PrivateSetPassword(oldPassword, newPassword string) error
	PrivateSetHello(enabled bool) error
	PrivateReset() error
	// LocalPlaystate applies a transport command to local playback:
	// PlayPause | Pause | Resume | Stop | Seek (position in seconds).
	LocalPlaystate(command string, position float64) error
	// Built-in playback sessions (see internal/daemon/builtin_session.go).
	CreatePlaybackSession(req PlaybackSessionRequest) (*PlaybackSession, error)
	PlaybackSession(id string) (*PlaybackSession, error)
	ReportPlaybackProgress(id string, req PlaybackProgressRequest) (PlaybackProgressResult, error)
	StopPlaybackSession(id string, position, duration float64) error
	// AdvancePlaybackSession moves within the built-in queue; nil means the
	// queue is exhausted and the session ended.
	AdvancePlaybackSession(id string, delta int, position, duration float64) (*PlaybackSession, error)
	SkipPlaybackSession(id, kind string) (PlaybackSkipAction, error)
	// HandoffPlaybackSession settles the built-in session and continues the
	// current item in external mpv with HDR passthrough enabled.
	HandoffPlaybackSession(id string, position, duration float64) error
	// SkipPreRoll jumps from cinema-mode pre-roll clips straight to the feature.
	SkipPreRoll(id string) (*PlaybackSession, error)
	// Cinema-mode clip pool management (local settings routes only).
	CinemaClips() ([]scrape.CinemaClip, error)
	UpdateCinemaClipFlags(id int64, private, adult *bool) error
	DeleteCinemaClip(id int64) error
	RescanCinemaClips() error
	// Subtitle preferences (schema v18).
	LocalSubtitlePref(itemID int64) (*scrape.SubtitlePref, error)
	SaveLocalSubtitlePref(pref scrape.SubtitlePref) error
	LocalSeriesSubtitlePref(key string) (*scrape.SeriesSubtitlePref, error)
	SaveLocalSeriesSubtitlePref(pref scrape.SeriesSubtitlePref) error
	// MountSubtitle converts an arbitrary local subtitle file for playback.
	MountSubtitle(ctx context.Context, path string) (ExternalSubtitle, error)
	// Media sources (schema v19) and Stream Bridge.
	MediaSources() ([]scrape.MediaSourceRow, error)
	SaveMediaSource(row scrape.MediaSourceRow) (int64, error)
	DeleteMediaSource(id int64) error
	TestMediaSource(ctx context.Context, row scrape.MediaSourceRow) error
	ImportExistingSources() (int, error)
	TestMediaSourceByID(ctx context.Context, id int64) error
	BrowseMediaSource(ctx context.Context, id int64, path string) ([]source.Entry, error)
	SourceStreamToken(id int64, path string, ttlSeconds int) (string, error)
	ServeSourceStream(w http.ResponseWriter, r *http.Request, token string)
	// LogTail returns the last lines of the daemon log file. It fails when
	// logging goes to the console (no log.file configured).
	LogTail(lines int) (string, error)
	// LocalWatched marks a local item (series = all episodes) played or
	// unplayed.
	LocalWatched(itemID int64, watched bool) error
	// LocalClearProgress forgets local playback progress without changing the
	// watched flag or history.
	LocalClearProgress(itemID int64) error
	// LocalFavorite sets the favorite flag of a local item.
	LocalFavorite(itemID int64, favorite bool) error
	// DeleteLocalItem removes an item from the local index without deleting
	// its files.
	DeleteLocalItem(itemID int64) error
	// LocalItemImages lists the TMDB poster/backdrop paths for a matched item.
	LocalItemImages(ctx context.Context, itemID int64) (posters, backdrops []string, err error)
	// EditLocalItem saves user-edited metadata for a local item.
	EditLocalItem(itemID int64, meta scrape.ItemMetadata) error
	// SetLocalItemImages writes the chosen poster/backdrop TMDB paths.
	SetLocalItemImages(itemID int64, poster, backdrop string) error
	// Trakt integration (local library -> Trakt, one way).
	TraktStatus() TraktStatus
	TraktSaveSettings(clientID, clientSecret string) error
	TraktStartDevice() (*TraktDevice, error)
	TraktPollDevice(deviceCode string) (TraktPoll, error)
	TraktStartAuth() (*TraktAuthStart, error)
	TraktCompleteAuth(ctx context.Context, code, state string) error
	TraktDisconnect() error
	// Two-way Trakt sync settings, status and conflict/backfill actions.
	TraktSyncSettings() traktsync.Settings
	SaveTraktSyncSettings(traktsync.Settings) error
	TraktSyncRun() error
	TraktSyncPreview(ctx context.Context) (*traktsync.Preview, error)
	TraktConfirmInitialSync(ctx context.Context) error
	TraktSyncConflicts() ([]traktsync.Conflict, error)
	ResolveTraktSyncConflict(id int64, choice string) error
	TraktBackfillCandidates() ([]traktsync.BackfillCandidate, error)
	ResolveTraktBackfill(libraryID int64, seriesKey, choice string) error
	// Agent read side (see internal/ui/agent.go).
	TraktHistory(ctx context.Context, page, limit int, fresh bool) ([]trakt.HistoryItem, error)
	TraktRatings(ctx context.Context, page, limit int, fresh bool) ([]trakt.RatingItem, error)
	AgentPlaybackEnabled() bool
	// AgentIncludeAdult mirrors agent.include_adult: adult library items are
	// visible to the AI agent only when true. Private items stay hidden.
	AgentIncludeAdult() bool
	// AgentStreamEnabled mirrors agent.stream.enabled: temporary stream links
	// are only handed out while it is true.
	AgentStreamEnabled() bool
	// AgentWatchlogEnabled mirrors agent.watchlog.enabled: AI/MCP watchlog
	// writes are only allowed while it is true. Reads and the local UI are
	// not gated by it.
	AgentWatchlogEnabled() bool
	// External watch records (see internal/daemon/watchlog.go).
	ExternalWatchCreate(in agent.WatchlogInput) (*agent.WatchlogRecord, bool, error)
	ExternalWatchList(f agent.WatchlogFilter) ([]agent.WatchlogRecord, int, error)
	ExternalWatchUpdate(id int64, patch agent.WatchlogPatch, includeAdult bool) (*agent.WatchlogRecord, error)
	ExternalWatchDelete(id int64) error
	ExternalWatchLocalMatches(tmdbID int64, title string, year int, kind string) ([]int64, error)
	// AgentStreamConfig returns the live agent.stream section (public base URL,
	// link TTL, client-IP binding) so a config reload takes effect immediately.
	AgentStreamConfig() config.AgentStreamConfig
	// IssueAgentStreamLink mints a signed direct-play link for one local item.
	IssueAgentStreamLink(itemID int64, base, ip string) (*agent.StreamLink, error)
	// ServeAgentStream serves GET/HEAD requests for a signed agent stream token.
	ServeAgentStream(w http.ResponseWriter, r *http.Request, token string)
	// RevokeAgentStreams invalidates every previously issued agent stream link.
	RevokeAgentStreams() error
	LocalNowPlaying() *playback.NowPlaying
	// Agent skills installer (see internal/agentskills).
	AgentSkillsEnabled() bool
	AgentSkills() []agentskills.Status
	InstallAgentSkill(id string) (agentskills.Status, error)
	// OpenSettingsRoute shows the desktop settings shell on a route such as
	// "/settings/agent"; it fails when no desktop shell is installed so the
	// caller can fall back to the embedded page.
	OpenSettingsRoute(route string) error
	// Scraping management.
	ScrapeStatus() ScrapeStatus
	ScrapeStart(root string) error
	ScrapeCancel()
	ScrapeSearch(ctx context.Context, query, kind string) ([]ScrapeHit, error)
	// ScrapeRepair refetches missing metadata and retries failed matches in
	// the background.
	ScrapeRepair() error
	// ScrapeArtwork fills missing artwork without rescanning the media library.
	ScrapeArtwork() error
	ScrapeMatch(ctx context.Context, itemID, tmdbID int64) error
	ScrapeRefresh(ctx context.Context, itemID int64) error
	// ManualAdultScrape runs the adult scraper for the given item ids (all
	// adult items when ids is empty) and reports how many succeeded and failed.
	// It returns ErrAdultScraperDisabled while adult scraping is off.
	ManualAdultScrape(ctx context.Context, ids []int64) (processed, failed int, err error)
	// SetLocalItemFlags marks items private and/or adult; nil leaves a flag
	// unchanged.
	SetLocalItemFlags(ids []int64, private, adult *bool) error
	// Library management (stored in SQLite).
	Libraries() ([]scrape.Library, error)
	AddLibrary(name, path, kind string) (*scrape.Library, error)
	AddLibraryWithSource(name, path, kind string, sourceID int64) (*scrape.Library, error)
	UpdateLibrary(id int64, name, path, kind string, enabled bool) error
	DeleteLibrary(id int64) error
	ScrapeSettings() ScrapeSettings
	ScrapeSettingsKeySet() bool
	SaveScrapeSettings(s ScrapeSettings) error
	BrowseDirs(path string) ([]DirEntry, error)
	// Saved Emby/Jellyfin servers (SQLite). ActiveID 0 = config default.
	EmbyServers() (EmbyServersStatus, error)
	SaveEmbyServer(id int64, in EmbyServerInput) (int64, error)
	DeleteEmbyServer(id int64) error
	ActivateEmbyServer(id int64) error
	SetCurrentEmbyServer(id int64) error
	EmbyServerImage(id int64) ([]byte, string, error)
	// DiscoverEmbyServers finds Emby/Jellyfin servers on the local network.
	DiscoverEmbyServers(ctx context.Context) ([]emby.DiscoveredServer, error)
	// TestEmbyServer checks that a server can be reached and signed in to
	// without saving it. id reuses a saved server's secrets for blank fields;
	// KeepSecrets reuses the config-file server's secrets instead.
	TestEmbyServer(ctx context.Context, id int64, in EmbyServerInput) (EmbyServerTestResult, error)
	// ClearConfigEmbyServer removes the config-file server's connection fields
	// (used when deleting the only configured server).
	ClearConfigEmbyServer() error
	// Skip markers (intro/outro) and manual skip for the active playback.
	SkipMarkers(ctx context.Context, itemID int64, target string) (SkipMarkers, error)
	SaveSkipMarkers(ctx context.Context, itemID int64, target string, in SkipMarkerInput) error
	LocalSkip(kind string) error
}

// EventPublisher is implemented by backends that push state changes to the
// desktop shell. Backends that do not implement it still serve the snapshot;
// they just never push updates.
type EventPublisher interface {
	// SubscribeEvents registers a listener for daemon events. The returned
	// cancel function must be called when the listener goes away.
	SubscribeEvents(fn func(Event)) (cancel func())
}

// Server is a running settings page.
type Server struct {
	srv         *http.Server
	url         string
	auth        *Auth
	unsubscribe func()
}

// LoginURL mints a one-time link that opens the page (tray, double-click).
func (s *Server) LoginURL() string {
	return s.url + "login?t=" + s.auth.newTicket()
}

// URL is the page address, e.g. http://127.0.0.1:18096/.
func (s *Server) URL() string { return s.url }

// Close stops the server immediately. Graceful shutdown would wait for the
// very request that changed ui.listen/ui.enabled (it triggered this close from
// inside its own handler), blocking the settings page for the full timeout.
func (s *Server) Close() {
	if s.unsubscribe != nil {
		s.unsubscribe()
	}
	_ = s.srv.Close()
}

// Start listens on listen (a loopback host:port) and serves the page. Access
// requires a session obtained through auth (see Auth).
func Start(listen string, b Backend, auth *Auth, log *slog.Logger) (*Server, error) {
	ln, err := net.Listen("tcp", listen)
	if err != nil {
		return nil, fmt.Errorf("ui: listen %s: %w", listen, err)
	}
	addr := ln.Addr().(*net.TCPAddr)
	if !addr.IP.IsLoopback() {
		ln.Close()
		return nil, fmt.Errorf("ui: refusing non-loopback address %s", addr)
	}
	h := &handler{b: b, log: log, auth: auth, hosts: allowedHosts(listen, addr.Port),
		cookie: fmt.Sprintf("%s_%d", sessionCookie, addr.Port), eventsHub: NewEventHub(),
		uiHost: addr.IP.String(), uiPort: fmt.Sprint(addr.Port)}
	if pub, ok := b.(EventPublisher); ok {
		h.unsubscribe = pub.SubscribeEvents(func(ev Event) { h.eventsHub.Publish(ev.Name, ev.Data) })
	}
	s := &Server{
		srv: &http.Server{
			Handler:           h.routes(),
			ReadHeaderTimeout: 10 * time.Second,
		},
		// Use the address the listener actually bound to: with ui.listen on
		// [::1] the link must not point at 127.0.0.1 (nothing listens there).
		url:         "http://" + net.JoinHostPort(addr.IP.String(), fmt.Sprint(addr.Port)) + "/",
		auth:        auth,
		unsubscribe: h.unsubscribe,
	}
	h.server = s
	go func() {
		if err := s.srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("settings page stopped", slog.String("err", err.Error()))
		}
	}()
	return s, nil
}

func allowedHosts(listen string, port int) map[string]bool {
	p := fmt.Sprint(port)
	hosts := map[string]bool{
		net.JoinHostPort("127.0.0.1", p): true,
		net.JoinHostPort("localhost", p): true,
		net.JoinHostPort("::1", p):       true,
	}
	if port == 80 {
		// Browsers omit the default port from the Host header.
		hosts["127.0.0.1"], hosts["localhost"], hosts["[::1]"] = true, true, true
	}
	if host, _, err := net.SplitHostPort(listen); err == nil && host != "" {
		hosts[net.JoinHostPort(host, p)] = true
		if port == 80 {
			hosts["["+host+"]"] = true
		}
	}
	return hosts
}

// cleanPath unescapes and normalises a request path so that access checks see
// the same path the file server will use ("/icons/%2e%2e/app.js").
func cleanPath(p string) string {
	if u, err := url.PathUnescape(p); err == nil {
		p = u
	}
	return path.Clean("/" + p)
}

type handler struct {
	b      Backend
	log    *slog.Logger
	auth   *Auth
	hosts  map[string]bool
	cookie string // per-port name; changing ui.listen requires a fresh login
	server *Server
	uiHost string // loopback settings host actually bound, used to build local stream URLs
	uiPort string // loopback settings port actually bound, used to build local stream URLs

	eventsHub   *EventHub
	unsubscribe func() // detaches the backend's event source; may be nil

	// Home billboard: drawn once per daemon run so it stays stable across
	// navigation and reshuffles on restart.
	featuredMu      sync.Mutex
	featuredRaw     []scrape.Item
	featuredDone    bool
	featuredCount   int
	featuredUpdated int64
}

// noCachePage makes the WebView revalidate the app shell and assets so a new
// build is not hidden behind a cached app.js / library.css.
func noCachePage(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ext := path.Ext(r.URL.Path)
		if r.URL.Path == "/" || ext == ".html" || ext == ".js" || ext == ".css" || ext == ".webmanifest" {
			// no-store, not just no-cache: WebView2 otherwise kept serving an
			// old index.html/JS pair after an in-place upgrade.
			w.Header().Set("Cache-Control", "no-store, must-revalidate")
		}
		next.ServeHTTP(w, r)
	})
}

func (h *handler) routes() http.Handler {
	mux := http.NewServeMux()
	static, _ := fs.Sub(webFS, "web")
	mux.Handle("GET /", noCachePage(http.FileServerFS(static)))
	mux.HandleFunc("GET /api/status", h.status)
	mux.HandleFunc("GET /api/onboarding", h.onboarding)
	mux.HandleFunc("PUT /api/onboarding", h.onboarding)
	mux.HandleFunc("GET /api/players/detect", h.playersDetect)
	h.embyRoutes(mux)
	mux.HandleFunc("GET /api/config", h.getConfig)
	mux.HandleFunc("PUT /api/config", h.putConfig)
	mux.HandleFunc("GET /api/config/raw", h.getRaw)
	mux.HandleFunc("PUT /api/config/raw", h.putRaw)
	mux.HandleFunc("POST /api/reload", h.reload)
	mux.HandleFunc("GET /api/log", h.logTail)
	mux.HandleFunc("POST /api/update/check", h.checkUpdate)
	mux.HandleFunc("POST /api/update/install", h.installUpdate)
	h.libraryRoutes(mux)
	h.localRoutes(mux)
	h.playbackRoutes(mux)
	h.subtitleRoutes(mux)
	h.sourceRoutes(mux)
	h.scrapeRoutes(mux)
	h.skipRoutes(mux)
	h.traktRoutes(mux)
	h.agentRoutes(mux)
	h.externalWatchRoutes(mux)
	h.cinemaRoutes(mux)
	// Revoking stream links is a local settings action, so like the private
	// API and the skills installer it stays off the LAN listener.
	mux.HandleFunc("POST /api/agent/stream-revoke", h.agentStreamRevoke)
	// The private-library API unlocks the private library, so it is served on
	// the loopback settings page only and never on the LAN listener.
	h.privateRoutes(mux)
	// The agent-skills installer writes into the user's home directories, so
	// it is served here (loopback settings page only), not on the LAN mux.
	mux.HandleFunc("GET /api/agent/skills", h.agentSkills)
	mux.HandleFunc("POST /api/agent/skills/install", h.agentSkillsInstall)
	mux.HandleFunc("GET /api/events", h.events)
	mux.HandleFunc("GET /login", h.login)
	mux.HandleFunc("GET /open-settings/{tab}", h.openSettingsLink)
	mux.HandleFunc("POST /api/launch", h.launch)
	mux.HandleFunc("POST /api/session", h.session)
	return h.recoverer(h.guard(h.requireSession(h.forwardedLAN(mux))))
}

// recoverer turns a handler panic into a 500 instead of dropping the
// connection (a nil config used to panic the server listing servers).
func (h *handler) recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				h.log.Error("settings page panic", slog.Any("panic", rec), slog.String("path", r.URL.Path))
				defer func() { _ = recover() }() // headers may already be written
				writeErr(w, r, http.StatusInternalServerError, errors.New("internal error"))
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// public paths work without a session: the login exchange and what the
// "locked" page needs to render. The path is normalised first, so
// "/icons/%2e%2e/app.js" is not treated as a public icon.
func public(p string) bool {
	p = cleanPath(p)
	return p == "/login" || p == "/api/launch" || p == "/api/session" || p == "/oauth/trakt/callback" || p == "/style.css" || p == "/theme.js" || p == "/i18n.js" || p == "/manifest.webmanifest" || strings.HasPrefix(p, "/icons/") ||
		strings.HasPrefix(p, "/open-settings/") || strings.HasPrefix(p, "/api/stream/") ||
		strings.HasPrefix(p, "/api/agent/stream/")
}

// touchPrivate feeds authenticated local UI activity into the private lock's
// idle timer. Passive polls (status/events/scrape progress) and agent routes
// do not count as user activity, so leaving a window open still auto-locks.
// Only the loopback settings server runs this middleware; the LAN listener
// never touches the local unlocked session.
func (h *handler) touchPrivate(r *http.Request) {
	p := r.URL.Path
	if p == "/api/status" || p == "/api/events" || p == "/api/private/status" ||
		p == "/api/scrape/status" || strings.HasPrefix(p, "/api/agent/") {
		return
	}
	// The built-in player reports a progress heartbeat every second — even
	// while paused — so these ticks are playback keepalive, not user activity.
	// Explicit controls (playstate, session create/next/previous/skip/stop)
	// still count as activity.
	if r.Method == http.MethodPost && strings.HasPrefix(p, "/api/playback/sessions/") &&
		strings.HasSuffix(p, "/progress") {
		return
	}
	// Optional backend capability: minimal test backends that only embed the
	// interface keep working without implementing the touch hook.
	if t, ok := h.b.(interface{ PrivateTouch() }); ok {
		t.PrivateTouch()
	}
}

// requireSession lets requests through with a session cookie (browser page)
// or a Bearer token (desktop shell).
func (h *handler) requireSession(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if tok, ok := bearerToken(r); ok && h.auth.validSession(tok) {
			h.touchPrivate(r)
			next.ServeHTTP(w, r)
			return
		}
		if c, err := r.Cookie(h.cookie); err == nil && h.auth.validSession(c.Value) {
			// Slide the session forward: a settings window left open for
			// more than 12 hours should not force a re-login on every call.
			if strings.HasPrefix(r.URL.Path, "/api/") {
				h.setSessionCookie(w, c.Value)
			}
			h.touchPrivate(r)
			next.ServeHTTP(w, r)
			return
		}
		if public(r.URL.Path) {
			next.ServeHTTP(w, r)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/") {
			writeErr(w, r, http.StatusUnauthorized, errors.New("session required: open settings by double-clicking meowflix.exe or from the tray menu"))
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, lockedPage)
	})
}

func (h *handler) validSession(r *http.Request) bool {
	c, err := r.Cookie(h.cookie)
	return err == nil && h.auth.validSession(c.Value)
}

func (h *handler) setSessionCookie(w http.ResponseWriter, value string) {
	http.SetCookie(w, &http.Cookie{
		Name:     h.cookie,
		Value:    value,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
		MaxAge:   int(sessionTTL.Seconds()),
	})
}

const lockedPage = `<!doctype html>
<html lang="zh-CN"><head><meta charset="utf-8"><title>MeowFlix 设置</title>
<link rel="icon" type="image/png" href="icons/classic.png"><script src="i18n.js"></script><script src="theme.js"></script><link rel="stylesheet" href="style.css"></head>
<body data-locked><main class="locked"><img src="icons/classic.png" alt="" width="72" height="72">
<h2>请从程序打开设置页</h2>
<p>双击 meowflix.exe，或在托盘图标菜单中选择「打开设置」。</p>
<p class="muted small">为了安全，设置页不能通过直接输入地址访问。打开的链接只能使用一次。</p>
</main></body></html>`

// login redeems a one-time ticket for a session cookie, then drops the
// ticket from the address bar.
func (h *handler) login(w http.ResponseWriter, r *http.Request) {
	session, ok := h.auth.redeem(r.URL.Query().Get("t"))
	if !ok {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, lockedPage)
		return
	}
	h.setSessionCookie(w, session)
	http.Redirect(w, r, "/"+safeFragment(r.URL.Query().Get("next")), http.StatusSeeOther)
}

// safeFragment returns next as a "#/route" fragment when it is one, so a
// login link can land on a page (e.g. the tray's "open settings"); anything
// else (other paths, schemes, hosts) is dropped.
func safeFragment(next string) string {
	if !strings.HasPrefix(next, "#/") || strings.ContainsAny(next, "\r\n") {
		return ""
	}
	return next
}

// settingsLinkTargets maps a public deep-link tab to the desktop shell route
// and the embedded page hash it opens. Links come from read-only CLI errors
// (see cmd/meowflix/lib.go): clicking one jumps straight to the setting.
var settingsLinkTargets = map[string]struct {
	Route string
	Web   string
}{
	"agent": {Route: "/settings/agent", Web: "#/settings/ai"},
}

const settingsOpenedPage = `<!doctype html>
<html lang="zh-CN"><head><meta charset="utf-8"><title>MeowFlix 设置</title>
<link rel="icon" type="image/png" href="icons/classic.png"><link rel="stylesheet" href="style.css"></head>
<body><main class="locked"><img src="icons/classic.png" alt="" width="72" height="72">
<h2>已打开 MeowFlix 设置</h2>
<p>请切换到 MeowFlix 设置窗口完成操作，此页面可以关闭。</p>
</main></body></html>`

// openSettingsLink opens the desktop settings shell on a whitelisted tab and
// falls back to a one-time login link for the embedded page on the matching
// tab when no desktop shell is installed.
func (h *handler) openSettingsLink(w http.ResponseWriter, r *http.Request) {
	// Only a top-level navigation (a clicked link) may open a window; an
	// <img>/fetch from another page sends a different Sec-Fetch-Dest.
	if dest := r.Header.Get("Sec-Fetch-Dest"); dest != "" && dest != "document" {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	target, ok := settingsLinkTargets[r.PathValue("tab")]
	if !ok {
		http.NotFound(w, r)
		return
	}
	if err := h.b.OpenSettingsRoute(target.Route); err == nil {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, settingsOpenedPage)
		return
	}
	link := h.server.LoginURL() + "&next=" + url.QueryEscape(target.Web)
	http.Redirect(w, r, link, http.StatusSeeOther)
}

// launch hands a login link to another local process that proves it can read
// the launch key (the double-clicked meowflix.exe).
func (h *handler) launch(w http.ResponseWriter, r *http.Request) {
	if !h.auth.checkKey(r.Header.Get(LaunchKeyHeader)) {
		writeErr(w, r, http.StatusForbidden, errors.New("invalid launch key"))
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"url": h.server.LoginURL()})
}

// LaunchKeyHeader carries Auth.Key in /api/launch requests.
const LaunchKeyHeader = "X-MeowFlix-Launch-Key"

// sessionResponse is what POST /api/session hands to the desktop shell.
type sessionResponse struct {
	Token      string `json:"token"`
	APIVersion int    `json:"api_level"`
}

// session exchanges the launch key for a Bearer token. The shell reads the key
// from the instance record next to the config, so the trust boundary is the
// same as /api/launch: whoever can read that file can read the config anyway.
func (h *handler) session(w http.ResponseWriter, r *http.Request) {
	if !h.auth.checkKey(r.Header.Get(LaunchKeyHeader)) {
		writeErr(w, r, http.StatusForbidden, errors.New("invalid launch key"))
		return
	}
	writeJSON(w, http.StatusOK, sessionResponse{Token: h.auth.NewSession(), APIVersion: APIVersion})
}

// bearerToken returns the session id from an Authorization: Bearer header.
func bearerToken(r *http.Request) (string, bool) {
	const prefix = "bearer "
	v := r.Header.Get("Authorization")
	if len(v) <= len(prefix) || !strings.EqualFold(v[:len(prefix)], prefix) {
		return "", false
	}
	return strings.TrimSpace(v[len(prefix):]), true
}

// guard enforces the loopback/same-origin rules described in the package doc.
func (h *handler) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; frame-ancestors 'none'")
		if !strings.HasPrefix(r.URL.Path, "/api/library/image/") {
			w.Header().Set("Cache-Control", "no-store")
		}
		if !h.hosts[strings.ToLower(r.Host)] {
			http.Error(w, "forbidden host", http.StatusForbidden)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+r.Host {
				http.Error(w, "cross-origin request rejected", http.StatusForbidden)
				return
			}
			if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" && site != "none" {
				http.Error(w, "cross-site request rejected", http.StatusForbidden)
				return
			}
			// Requiring JSON (where a body is expected) forces a CORS preflight
			// for any cross-origin fetch, which this server never answers.
			// DELETE carries no body, so it is exempt.
			switch r.Method {
			case http.MethodDelete:
			default:
				if mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); mt != "application/json" {
					http.Error(w, "content type must be application/json", http.StatusUnsupportedMediaType)
					return
				}
				r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
			}
		}
		next.ServeHTTP(w, r)
	})
}

// LangHeader carries the page language on API requests.
const LangHeader = "X-MeowFlix-Lang"

// reqLang is the language a request wants its messages in.
func reqLang(r *http.Request) string {
	if l := r.Header.Get(LangHeader); l != "" {
		return i18n.Normalize(l)
	}
	return i18n.Default()
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

// nonNil turns a nil slice into an empty one, so it encodes as [] and not null.
// Every list in the contract is an array: both clients call .length / .map on
// them, and a null makes the page throw and keep showing stale rows (M25).
func nonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

// errorBody is the single error shape of /api/*: "error" is shown to the user
// in the request language, "code" is stable and meant for branching.
type errorBody struct {
	Error string `json:"error"`
	Code  string `json:"code"`
}

func writeErr(w http.ResponseWriter, r *http.Request, code int, err error) {
	writeJSON(w, code, errorBody{Error: i18n.ErrorIn(err, reqLang(r)), Code: errorCode(code)})
}

// writeErrCode is writeErr with a finer machine-readable code for handlers
// whose condition the shell must distinguish from other errors of the same
// HTTP status.
func writeErrCode(w http.ResponseWriter, r *http.Request, code int, errCode string, err error) {
	writeJSON(w, code, errorBody{Error: i18n.ErrorIn(err, reqLang(r)), Code: errCode})
}

// errorCode maps an HTTP status to the machine-readable code the shell
// branches on. Handlers that need a finer code set it explicitly.
func errorCode(status int) string {
	switch status {
	case http.StatusBadRequest:
		return "bad_request"
	case http.StatusUnauthorized:
		return "unauthorized"
	case http.StatusForbidden:
		return "forbidden"
	case http.StatusNotFound:
		return "not_found"
	case http.StatusConflict:
		return "config_conflict"
	case http.StatusUnsupportedMediaType:
		return "unsupported_media_type"
	case http.StatusUnprocessableEntity:
		return "invalid"
	default:
		return "internal"
	}
}

func (h *handler) status(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, h.b.Status(reqLang(r)))
}

// logTail returns the last lines of the daemon's log file for the About page.
// The file is already on this machine; the handler only saves the page from
// opening it through the OS.
func (h *handler) logTail(w http.ResponseWriter, r *http.Request) {
	lines, _ := strconv.Atoi(r.URL.Query().Get("lines"))
	if lines <= 0 {
		lines = 200
	}
	if lines > 2000 {
		lines = 2000
	}
	text, err := h.b.LogTail(lines)
	if err != nil {
		writeErr(w, r, http.StatusServiceUnavailable, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"text": text})
}

type configDoc struct {
	Config     *config.Config `json:"config"`
	Exists     bool           `json:"exists"`
	ParseError string         `json:"parse_error,omitempty"`
	// Revision is a hash of the file the page loaded. A save that carries an
	// outdated revision is rejected instead of silently overwriting changes
	// made in another window / by the nav toggle.
	Revision string `json:"revision,omitempty"`
}

func configRevision(path string) string {
	raw, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// configDoc returns the file's own values (no environment overrides, so
// saving never copies secrets from the environment into the file).
func (h *handler) configDoc() configDoc {
	doc := configDoc{Config: config.Default()}
	cfg, err := config.Parse(h.b.ConfigPath(), false)
	switch {
	case err == nil:
		doc.Config, doc.Exists = cfg, true
		// Show the resolved home-shelf list (including auto-picked legacy
		// genre rows) so the settings page edits exactly what the home page
		// renders. The file is untouched until the user saves the form.
		copied := *cfg
		var genres []string
		if st := h.b.LocalLibrary(); st != nil {
			genres, _ = st.Genres(0, h.vis(nil))
		}
		copied.Library.Shelves = cfg.Library.ResolvedShelves(genres)
		h.normalizeConfigGenres(&copied)
		doc.Config = &copied
	case errors.Is(err, os.ErrNotExist):
		copied := *doc.Config
		var genres []string
		if st := h.b.LocalLibrary(); st != nil {
			genres, _ = st.Genres(0, h.vis(nil))
		}
		copied.Library.Shelves = copied.Library.ResolvedShelves(genres)
		h.normalizeConfigGenres(&copied)
		doc.Config = &copied
	default:
		doc.Exists = true
		doc.ParseError = err.Error()
	}
	doc.Revision = configRevision(h.b.ConfigPath())
	return doc
}

// normalizeConfigGenres canonicalizes shelf/nav genre names in a config
// snapshot to the configured metadata language so the settings page shows
// the same names as the home shelves and filters.
func (h *handler) normalizeConfigGenres(cfg *config.Config) {
	if cfg == nil {
		return
	}
	lang := ""
	if p, ok := h.b.(interface{ GenreLanguage() string }); ok {
		lang = p.GenreLanguage()
	}
	if lang == "" {
		return
	}
	cfg.Library.GenreRows = scrape.NormalizeGenreNames(cfg.Library.GenreRows, lang)
	cfg.Library.NavGenres = scrape.NormalizeGenreNames(cfg.Library.NavGenres, lang)
	cfg.Nav.Genres = scrape.NormalizeGenreNames(cfg.Nav.Genres, lang)
	for i := range cfg.Library.Shelves {
		if cfg.Library.Shelves[i].Genre != "" {
			cfg.Library.Shelves[i].Genre = scrape.NormalizeGenreName(cfg.Library.Shelves[i].Genre, lang)
		}
	}
}

func (h *handler) getConfig(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, h.configDoc())
}

func (h *handler) putConfig(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		writeErr(w, r, http.StatusBadRequest, fmt.Errorf("invalid request: %w", err))
		return
	}
	sections := map[string]json.RawMessage{}
	if err := json.Unmarshal(raw, &sections); err != nil {
		writeErr(w, r, http.StatusBadRequest, fmt.Errorf("invalid request: %w", err))
		return
	}
	// The page may echo the revision it loaded. If the file changed since
	// then, saving would overwrite those changes (for example the nav toggle
	// writing ui.nav while the form still held the old copy).
	var revision string
	if v, ok := sections["revision"]; ok {
		_ = json.Unmarshal(v, &revision)
		delete(sections, "revision")
	}
	if revision != "" {
		if cur := configRevision(h.b.ConfigPath()); cur != "" && cur != revision {
			writeErr(w, r, http.StatusConflict, errors.New("配置文件已被其他窗口修改，请刷新页面后再保存"))
			return
		}
	}
	// Merge into the file's current config, section by section: a request
	// that omits a section must keep it, not zero it (a missing ui section
	// used to disable the settings page itself).
	base := config.Default()
	if cfg, perr := config.Parse(h.b.ConfigPath(), false); perr == nil {
		base = cfg
	}
	for key, val := range sections {
		var derr error
		switch key {
		case "server":
			derr = json.Unmarshal(val, &base.Server)
		case "playback":
			derr = json.Unmarshal(val, &base.Playback)
		case "openlist":
			derr = json.Unmarshal(val, &base.Openlist)
		case "players":
			derr = json.Unmarshal(val, &base.Players)
		case "subtitle":
			derr = json.Unmarshal(val, &base.Subtitle)
		case "version":
			derr = json.Unmarshal(val, &base.Version)
		case "log":
			derr = json.Unmarshal(val, &base.Log)
		case "ui":
			derr = json.Unmarshal(val, &base.UI)
		case "nav":
			derr = json.Unmarshal(val, &base.Nav)
		case "tray":
			derr = json.Unmarshal(val, &base.Tray)
		case "update":
			derr = json.Unmarshal(val, &base.Update)
		case "scrape":
			derr = json.Unmarshal(val, &base.Scrape)
		case "library":
			derr = json.Unmarshal(val, &base.Library)
		case "agent":
			derr = json.Unmarshal(val, &base.Agent)
		case "private":
			derr = json.Unmarshal(val, &base.Private)
		default:
			writeErr(w, r, http.StatusBadRequest, fmt.Errorf("unknown config section %q", key))
			return
		}
		if derr != nil {
			writeErr(w, r, http.StatusBadRequest, fmt.Errorf("invalid section %s: %w", key, derr))
			return
		}
	}
	if err := base.WithEnv().Validate(); err != nil {
		writeErr(w, r, http.StatusUnprocessableEntity, err)
		return
	}
	if err := config.Save(h.b.ConfigPath(), base); err != nil {
		writeErr(w, r, http.StatusInternalServerError, err)
		return
	}
	h.log.Info("config saved from settings page")
	// A save that changes ui.listen/ui.enabled closes this very server while
	// the request is still open. Send the response first and reload after, so
	// the page gets its confirmation instead of a network error (and does not
	// stall 3 seconds on the closed connection).
	old, _ := config.Parse(h.b.ConfigPath(), false)
	uiRestart := old == nil || old.UI.Enabled != base.UI.Enabled || old.UI.Listen != base.UI.Listen
	if uiRestart {
		writeJSON(w, http.StatusOK, h.b.Status(reqLang(r)))
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		go h.b.Reload()
		return
	}
	h.b.Reload()
	writeJSON(w, http.StatusOK, h.b.Status(reqLang(r)))
}

type rawDoc struct {
	YAML string `json:"yaml"`
}

func (h *handler) getRaw(w http.ResponseWriter, r *http.Request) {
	raw, err := os.ReadFile(h.b.ConfigPath())
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		writeErr(w, r, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, rawDoc{YAML: string(raw)})
}

func (h *handler) putRaw(w http.ResponseWriter, r *http.Request) {
	var doc rawDoc
	if err := json.NewDecoder(r.Body).Decode(&doc); err != nil {
		writeErr(w, r, http.StatusBadRequest, fmt.Errorf("invalid request: %w", err))
		return
	}
	cfg, err := config.ParseBytes([]byte(doc.YAML), "meowflix.yaml", true)
	if err == nil {
		err = cfg.Validate()
	}
	if err != nil {
		writeErr(w, r, http.StatusUnprocessableEntity, err)
		return
	}
	if err := config.WriteRaw(h.b.ConfigPath(), []byte(doc.YAML)); err != nil {
		writeErr(w, r, http.StatusInternalServerError, err)
		return
	}
	h.log.Info("config saved from settings page (YAML editor)")
	old, _ := config.Parse(h.b.ConfigPath(), false)
	uiRestart := old == nil || old.UI.Enabled != cfg.UI.Enabled || old.UI.Listen != cfg.UI.Listen
	if uiRestart {
		writeJSON(w, http.StatusOK, h.b.Status(reqLang(r)))
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		go h.b.Reload()
		return
	}
	h.b.Reload()
	writeJSON(w, http.StatusOK, h.b.Status(reqLang(r)))
}

func (h *handler) reload(w http.ResponseWriter, r *http.Request) {
	_, _ = io.Copy(io.Discard, r.Body)
	h.b.Reload()
	writeJSON(w, http.StatusOK, h.b.Status(reqLang(r)))
}

func (h *handler) checkUpdate(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), time.Minute)
	defer cancel()
	if _, err := h.b.CheckUpdate(ctx); err != nil {
		writeErr(w, r, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, http.StatusOK, h.b.Status(reqLang(r)))
}

func (h *handler) installUpdate(w http.ResponseWriter, r *http.Request) {
	// The download outlives a closed browser tab, so it is not tied to r.Context().
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	if err := h.b.InstallUpdate(ctx); err != nil {
		writeErr(w, r, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, http.StatusOK, h.b.Status(reqLang(r)))
}

func init() {
	// Not in Go's built-in table; the Windows registry may not know it either.
	_ = mime.AddExtensionType(".webmanifest", "application/manifest+json")
}
