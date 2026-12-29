<p align="center">
  <img src="assets/logo.png" width="120" alt="MeowFlix logo">
</p>

<h1 align="center">
  MeowFlix 🎬
</h1>

<p align="center"><sub>Formerly <b>MeowFlixEmby</b>. The executable (<code>meowflix.exe</code>), config file
(<code>meowflix.yaml</code>) and release assets keep their names. The Windows install folder, shortcuts,
autostart entry and service are now <b>MeowFlix</b>: the installer moves an existing per-user install
(config and database included), and a pre-rename Windows service is uninstalled/reinstalled from the
settings page (needs administrator rights).</sub></p>

<p align="center">
  <strong>Cast-first local playback for Emby / Jellyfin<br>
  Chinese-friendly media library companion · built-in player · AI access layer</strong>
</p>

<p align="center">
  <img src="https://img.shields.io/badge/Go-1.25+-00ADD8?logo=go&logoColor=white" alt="Go version">
  <img src="https://img.shields.io/badge/license-MIT-green" alt="License">
  <img src="https://img.shields.io/badge/platform-Windows%20%7C%20Linux%20%7C%20macOS-lightgrey" alt="Platform">
  <img src="https://img.shields.io/badge/server-Emby%20%7C%20Jellyfin-52B54B" alt="Media Server">
</p>

<p align="center">
  <sub>Click Play On in the web client and the local player starts right away;<br>
  also manage your own library: local / WebDAV / OpenList / SMB sources, TMDB scraping,
  subtitles and a built-in player, private library and cinema mode;<br>
  and connect AI assistants via MCP / CLI / signed stream links.<br>
  Smart routing · no userscript · no server changes · mpv / VLC / MPC-HC / PotPlayer</sub>
</p>

<p align="center">
  <a href="README.zh-CN.md">🇨🇳 简体中文</a> &nbsp;·&nbsp;
  <a href="docs/Getting-Started-Windows.md">📖 Getting Started (Windows)</a> &nbsp;·&nbsp;
  <a href="docs/Configuration.md">⚙️ Configuration Guide</a>
</p>

---

## Contents

- [How It Works](#how-it-works)
- [Features](#features)
- [Screenshots](#screenshots)
- [Installation](#installation)
- [Quick Start](#quick-start)
- [Media Library & Scraping](#media-library--scraping)
- [Where Configuration Lives](#where-configuration-lives)
- [Building from Source](#building-from-source)
- [Running Modes](#running-modes)
- [Advanced](#advanced)
- [Design Docs](#design-docs)
- [License](#license)

## Screenshots

<p align="center">
  <img src="docs/images/home.jpg" alt="Home: featured billboard with resume, genre chips and continue watching" width="100%">
</p>
<p align="center">
  <img src="docs/images/tv.jpg" alt="TV library poster grid" width="49%">
  <img src="docs/images/detail.jpg" alt="Series detail page with seasons and episodes" width="49%">
</p>
<p align="center">
  <img src="docs/images/search.jpg" alt="Search page with type filters" width="49%">
  <img src="docs/images/settings.jpg" alt="WinUI-style settings hub" width="49%">
</p>

## How It Works

MeowFlix is a local daemon built around three cooperating paths: **web casting (cast-first)**, a **built-in media library and player**, and **AI access**.

```
① Web casting (cast-first)
┌─────────────────┐     WebSocket      ┌──────────────┐     IPC / CLI      ┌───────────┐
│  Emby / Jellyfin │ ◄────────────────► │   MeowFlix   │ ─────────────────► │   mpv /   │
│    (web client)  │   PlayOn + remote  │  (this PC)   │   launch + control │   VLC …   │
└─────────────────┘                    └──────┬───────┘                    └───────────┘
                                              │ ② built-in library + player (SQLite)
                                              ▼
                          local / WebDAV / OpenList / SMB → scan → scrape → browse → play
                                              ▲
                                              │ ③ AI access (MCP / CLI / stream links / watch log)
                                     AI assistant → search / recommend / play → signed direct links
```

1. **Web casting (primary path)**: registers itself as a castable session over WebSocket. Click **Play On** in the
   web client and the server pushes playback here; the local player launches, and pause/seek/next
   plus progress reports stay in sync. The first-run goal is under 3 minutes from install to picture.
2. **Built-in library & player**: scans local folders or WebDAV / OpenList / SMB media sources,
   matches metadata with TMDB, stores an SQLite index plus NFO/artwork, and lets you browse, search,
   resume and play here without streaming through the server. Supports multi-audio tracks, embedded /
   external / manually mounted subtitles, chapters, intro/outro skipping and cinema mode.
3. **AI access**: an MCP server, `meowflix lib` CLI, local `/api/agent/*` endpoints and short-lived signed
   stream links let AI assistants search, recommend and play library items; the external watch log
   records titles watched elsewhere. **Private items are never visible to AI; adult items stay hidden
   from AI by default** (opt in with `agent.include_adult`).

### Smart Routing

| Priority | Source | Playback |
|:---:|:---|:---|
| 1 | Cloud-drive mount (strm / direct HTTP source) | **Direct cloud URL** — bypasses the server |
| 2 | NAS disk mounted locally | **Local disk path** — direct file access |
| 3 | Everything else | **HTTP Direct Stream** — server stream |

## Features

**AI access**
- **MCP server & CLI** — `meowflix mcp` / `meowflix lib` let AI assistants search, recommend and play library items
- **Stream links** (off by default) — short-lived signed URLs issued by AI for phones, TVs or local players; revocable, optional client-IP binding, with sidecar subtitle tracks
- **Watch log** — record titles watched in cinemas or on other platforms; managed in-app, writable via AI/MCP/CLI, optional TMDB metadata fill-in
- **Visibility controls** — private items are never visible to AI; adult items are hidden from AI unless `agent.include_adult=true`; AI watch-log writes are off by default

**Casting & playback**
- **Remote cast (cast-first)** — "Play On" in the web client launches the local player; remote control and progress sync
- **Smart routing** — local disk → cloud direct → DirectURL → server stream
- **Players** — mpv (full control), VLC, MPC-HC, PotPlayer, any executable; built-in player (standalone window, subtitles, audio tracks, chapters, TrueHD)
- **Auto-next** — next episode at ≥90% completion
- **Cinema mode** (off by default) — inserts 1–2 random trailers/featurettes before the feature, skippable, spoiler-safe, with duration limit and recent-repeat avoidance

**Built-in media library**
- **Media sources** — local / WebDAV / OpenList / SMB; remote sources support direct scan, playback and Range seeking, plus LAN discovery and managed OpenList
- **Library UI** — home, movies, TV, detail, search; continue watching, optional genre shelves, poster wall
- **TMDB scraping** — recognises movies, shows, seasons and episodes (including Chinese naming); title+year matching; manual re-match when unsure
- **NFO / artwork** — Emby / Jellyfin / Kodi compatible `.nfo`, posters, fanart and episode stills
- **Subtitles & built-in player** — embedded/external subtitle discovery and transcoding (UTF-8 / UTF-16 / GB18030 / Big5), ASS styling, manually mounted local subtitles, delay/font preferences, audio track switching, chapters and intro/outro skipping
- **Private library** (off by default) — password / Windows Hello unlock, auto-lock (screen lock / user switch / resume; never interrupts playback); while locked, private items are invisible to both UI and AI APIs
- **Adult scraping** (off by default, 18+ confirmation) — configurable Metatube / TMDB / custom-template providers, generic release-number parsing and adult NFO; hidden from AI by default
- **Local playback & progress** — click an item to play in the built-in or external player; progress is stored in SQLite and powers "Continue watching"
- **Trakt two-way sync** — PKCE login, watched status / progress / personal ratings, conflict resolution and series history backfill
- **Library management** — add/edit/delete folders, folder picker, per-library scan, live progress

**Experience**
- **Settings page** — double-click `meowflix.exe` or use the tray menu; changes apply without a restart
- **Light / dark theme and Chinese / English UI**
- **Tray icon** (optional, Windows): settings / check updates / reload / quit, four icon styles
- **Auto-update** — GitHub Releases → SHA256 verification → replace and restart; configurable download mirror
- **Cross-platform start-up** — Windows service / login autostart (no admin), Linux systemd, macOS launchd
- **FFI embedding** — C shared library with the cast lifecycle and the full scraper API

## Installation

### Download Prebuilt (Recommended)

From the [Releases](https://github.com/EasyTidy/MeowFlix/releases) page. Every platform has an
installer and a plain archive:

| Platform | Installer | Archive |
|:---|:---|:---|
| Windows x64 / ARM64 | `meowflix_<version>_windows_<arch>_setup.exe` | `meowflix_<version>_windows_<arch>.zip` |
| Linux x64 / ARM64 | `meowflix_<version>_linux_<arch>.deb` / `.rpm` | `meowflix_<version>_linux_<arch>.tar.gz` |
| macOS (Intel + Apple silicon) | `meowflix_<version>_darwin_universal.pkg` | `meowflix_<version>_darwin_<arch>.tar.gz` |

- **Windows installer**: per-user install under `%LOCALAPPDATA%\Programs\MeowFlix`, no admin,
  optional desktop shortcut; uninstalling keeps the config. Upgrading from a MeowFlixEmby install
  moves the old folder and its config/database automatically.
- **Linux / macOS installers** are system-wide (`/usr/bin`, `/usr/local/bin`); the in-app updater
  cannot replace them, so upgrade by installing the new package.
- **Headless package (advanced users):** every platform also publishes
  `meowflix_<version>_<platform>_<arch>_headless.zip/.tar.gz`. It has no Flutter desktop shell but
  keeps the loopback HTTP API (`meowflix lib`, MCP, local-library Stream Bridge); configure everything
  by editing `meowflix.yaml` by hand. A first run generates a shell-free default config, and
  auto-update downloads only the `_headless` archive. See `README-headless.md` inside the archive.
- Installers are unsigned: Windows shows SmartScreen ("More info → Run anyway"); on macOS
  right-click → Open.
- Archives can be extracted anywhere.

> **Windows users:** see the [Getting Started Guide](docs/Getting-Started-Windows.md).

### From Source

Requires [Go 1.25+](https://go.dev/dl/).

```bash
git clone https://github.com/EasyTidy/MeowFlix.git
cd MeowFlix
go build ./cmd/meowflix
```

### Local development deployment

A development build (a version that is not a release tag, or contains `-local` / `-dev`) uses the
separate `MeowFlixDev` identity: default config `meowflix-dev.yaml`, settings port
`127.0.0.1:18197`, data folder `%LOCALAPPDATA%\MeowFlixDev`, service/autostart/shortcut names,
auto-update off, and a green dev icon. Running it does not replace, stop or modify any file,
registry entry or data of the installed release.

```bash
./scripts/dev.sh --ui        # build Go + Flutter shell (dev icon) and run
./scripts/dev.sh --no-ui     # rebuild only the Go daemon
./scripts/dev.sh --build-only
```

## Quick Start

### 1. Install and connect Emby / Jellyfin (primary path, about 3 minutes)

1. Install an external player (mpv recommended) and launch MeowFlix Desktop. **Quick casting** opens on a fresh install; reopen it from Settings at any time.
2. Click **Discover servers** and pick Emby / Jellyfin, or enter the address, username and password. Click **Enable casting**. Fresh installations select a player automatically. If none is available, choose a driver and its executable.
3. Once the connection is ready, open the web client with the same account, click **Play On**, select the exact device shown in the guide and start a video.

> No library or TMDB setup required. Use a server account (passwordless users supported), not just an API key. Casting still needs an external player; PotPlayer supports launch/stop only, without progress reporting. You can also choose **Set up later** or **Use local library only**.

### 2. Optional: local library & built-in player

- Settings → Libraries / Media Sources: add local folders or configure WebDAV / OpenList / SMB sources and LAN discovery.
- Settings → Scraping: enter your TMDB key if this build has no built-in proxy, toggle NFO and artwork output, then scan.
- Settings → Players: choose the **built-in player**, mpv, VLC, MPC-HC or PotPlayer; the built-in player supports subtitle switching, audio tracks, chapters, intro/outro skipping and cinema mode.

### 3. Optional: AI access

- Settings → AI Access: enable Agent Skills or the LAN listener and follow the on-screen instructions for **MCP**, the `meowflix lib` CLI and remote MCP.
- To let AI return directly playable URLs, enable "Stream links" (off by default; configurable TTL, optional client-IP binding, revoke anytime).
- The Watch Log page is managed manually and can also be written by AI (write switch off by default).

## Advanced configuration and privacy defaults

The generated first-run config only needs the values you want to change, for example casting and the default player:

```yaml
server:
  enabled: true              # turn on after filling in the address and account
  type: emby                 # emby | jellyfin
  address: http://192.168.1.10:8096
  username: your-user
  password: "your-password"
players:
  default: builtin           # builtin | mpv | vlc | mpc-hc | potplayer
  cast: auto                 # auto | mpv | vlc | mpc-hc | potplayer
```

You can also copy the full template `configs/meowflix.example.yaml` as `meowflix.yaml` and edit it by hand. New features stay off by default:

| Feature | Default | Where to enable |
|---|---|---|
| Private library | off | Settings → Private Library |
| Adult scraping | off (18+ confirmation) | Settings → Scraping → Adult scraping |
| Adult items visible to AI | off | Settings → AI Access |
| MCP stream links | off | Settings → AI Access → Stream links |
| Cinema mode | off | Settings → Playback → Cinema mode |
| AI watch-log writes | off | Settings → AI Access |

> For Emby to pick up the generated NFO/artwork, enable "prefer NFO / local images" in the
> library settings and refresh metadata.

## Media Library & Scraping

### Storage

All library data lives in an **SQLite** database next to the config (default `meowflix.db`):

| Table / setting | Contents |
|:---|:---|
| `libraries` | folder name, path, kind (auto/movies/tv), enabled |
| `settings` | TMDB key/API/image base/language, NFO and artwork toggles |
| `items` | movies/shows/episodes: title, year, overview, rating, genres, TMDB id, images, match state |
| `scrape_runs` | scan history |
| `play_history` | local playback position (feeds "Continue watching", separate from Emby progress) |

On first start, `scrape.roots`, TMDB settings and NFO/artwork toggles from the config file are
imported as initial values; afterwards SQLite is authoritative. The database path and the scraper
master switch stay in the config (`scrape.db`, `scrape.enabled`). Newer versions also use
`media_sources` (media sources), `adult_meta` (adult metadata), `cinema_clips` (cinema clips) and
`external_watches` (watch log), plus per-item private / adult flags.

### Scraper flow

1. Scan folders: movies, show/season folders and episode files (Chinese names, years, `S01E02`,
   `第01集`, `1x02`, multi-episode, multi-version merging).
2. Match with TMDB (title variants, retry without year, localized and original names); low
   confidence is never written silently.
3. Write the SQLite index and, if enabled, NFO files and artwork.
4. Re-match failures by hand from the Scraping tab.

Sidecar naming:

| Kind | Files |
|:---|:---|
| Movie | `<movie>.nfo` (or `movie.nfo` for generic names) + `-poster.jpg` / `-fanart.jpg` |
| Show | `tvshow.nfo` + `poster.jpg` / `fanart.jpg` |
| Episode | `<episode>.nfo` + `-thumb.jpg` |

### Command Line

```bash
# every enabled library in SQLite
meowflix scrape -config meowflix.yaml

# folders as arguments (registered as libraries automatically)
meowflix scrape -config meowflix.yaml "Z:\Movies" "Z:\TV"

# one library by id (see the Libraries tab)
meowflix scrape -config meowflix.yaml -library 2

# index only
meowflix scrape -config meowflix.yaml -no-match

# override TMDB for this run only (not stored; handy for integrations)
meowflix scrape -config meowflix.yaml "Z:\Movies" \
  -tmdb-key KEY -tmdb-api https://api.themoviedb.org/3 \
  -tmdb-image https://image.tmdb.org/t/p -tmdb-lang en-US
```

`-list N` prints indexed items, `-json` prints a machine-readable summary, `-db` selects another
database.

## Where Configuration Lives

| What | Where |
|:---|:---|
| Server, players, path maps, openlist, subtitle/version preference, log, UI/language, tray, updates | `meowflix.yaml` (Settings tab) |
| Library folders, TMDB key/mirror/language, NFO/artwork toggles | SQLite (Libraries tab) |
| Index, matches, scan history, local playback progress | SQLite (`meowflix.db`) |

Full reference: **[Configuration Guide](docs/Configuration.md)**.

> **Note:** username + password are required to be a cast target; an API key alone cannot cast or
> browse the library.

## Building from Source

```bash
go build ./...
go test -race ./...

scripts/build.sh          # host → dist/
scripts/build.sh all      # windows/linux/darwin × amd64/arm64
scripts/package.sh        # installers this host can build → dist/installers/
scripts/build-shared.sh   # C shared library + header
```

Version info is injected with `-ldflags`; `meowflix -version` prints it.
Release tags use `v<major>.<minor>.<patch>.<YYYYMMDD>`: the first three
parts are the version, the fourth is the build date.

### GitHub Actions Release

Pushing a `v*` tag runs [release.yml](.github/workflows/release.yml):

| Artifact | Notes |
|:---|:---|
| **Binaries** | windows/linux/darwin × amd64/arm64 (`.zip` on Windows, `.tar.gz` elsewhere) |
| **Installers** | Windows NSIS `_setup.exe`, Linux `.deb`/`.rpm`, universal macOS `.pkg` (`packaging/`) |
| **FFI library** | `.dll` / `.so` / `.dylib` + header |
| **Checksums** | `SHA256SUMS.txt`, verified by the in-app updater |

## Running Modes

Use a login autostart or the Windows service, not both. Foreground always works.

### 1. Foreground (default)

```bash
meowflix -config meowflix.yaml   # Ctrl+C to stop
```

On Windows, double-click `2-启动.bat`.

### 2. Windows Login Autostart (no admin)

```powershell
deploy\windows\setup-autostart.ps1 -Action install -Exe C:\meowflix\meowflix.exe -Config C:\meowflix\meowflix.yaml
```

Or use the "Start methods" card on the settings page.

### 3. Windows Service (admin)

```powershell
meowflix.exe -service install,start -config C:\meowflix\meowflix.yaml
meowflix.exe -service stop
meowflix.exe -service uninstall
```

The settings page can install/start/stop/uninstall it with one UAC prompt.

### Windows Double-Click Entry Points

| File | Purpose |
|:---|:---|
| `1-首次设置.bat` | create the config and open it in Notepad |
| `2-启动.bat` | run in the foreground, keep errors visible |
| `3-开机自启-安装.bat` / `-卸载.bat` | login autostart on/off |
| double-click `meowflix.exe` | open the settings page (starts the daemon first if needed) |

### Linux (systemd user) / macOS (launchd)

See [deploy/systemd/meowflix.service](deploy/systemd/meowflix.service) and
[deploy/launchd/com.easytidy.meowflix.plist](deploy/launchd/com.easytidy.meowflix.plist).

## Advanced

### HTTP API

The settings page is a loopback HTTP service (default `127.0.0.1:18096`, `ui.listen`) that only
accepts local sessions. Main endpoints: `/api/status`, `/api/local/*` (browse/play the local
library), `/api/scrape/*` (scan/match), `/api/libraries` (library management).

### AI Access (MCP / CLI / Agent HTTP)

- **MCP server**: `meowflix mcp` serves MCP over stdio; Settings → AI Access can enable LAN MCP/HTTP.
- **CLI**: `meowflix lib search|play|watch ...` for scripts and AI assistants (returns `skills_disabled`, exit 3, while "AI features" is off).
- **Agent HTTP**: `/api/agent/*` provides read-only queries, playback, `/api/agent/stream` short-TTL stream issuing and watch-log CRUD.
- **Privacy defaults**: private items are never visible to AI; adult items are visible only when `agent.include_adult=true`; adult scraping and stream links are off by default.

### FFI Embedding

```bash
scripts/build-shared.sh   # dist/{meowflix.dll,libmeowflix.so,libmeowflix.dylib} + meowflix.h
```

- Lifecycle: `MeowflixStart/Stop/IsRunning/Version/LastError/SetEventCallback`; event schema in
  [api/ffi/EVENTS.md](api/ffi/EVENTS.md)
- Scraper: `MeowflixScrapeStart/Cancel/Status/List/Search/Match`, plus
  `MeowflixScrapeStartEx` (per-run TMDB overrides) and `MeowflixScrapeSetTMDB` (persist to SQLite)
- Scan progress arrives as `type: "scrape"` events

## Design Docs

| # | English | 中文 |
|:---:|:---|:---|
| 0 | [Getting Started (Windows)](docs/Getting-Started-Windows.md) | [新手入门指南](docs/zh-CN/Getting-Started-Windows.md) |
| 1 | [Requirements & Background](docs/01-requirements-and-background.md) | [需求与背景分析](docs/zh-CN/01-requirements-and-background.md) |
| 2 | [Architecture Decision & Language Rationale](docs/02-architecture-and-language-choice.md) | [方案选型与语言论证](docs/zh-CN/02-architecture-and-language-choice.md) |
| 3 | [Architecture Design](docs/03-architecture-design.md) | [架构设计](docs/zh-CN/03-architecture-design.md) |
| 4 | [Go Project Layering & Conventions](docs/04-go-project-structure.md) | [Go 工程分层与规范](docs/zh-CN/04-go-project-structure.md) |
| 5 | [Implementation Plan](docs/05-implementation-plan.md) | [实施计划](docs/zh-CN/05-implementation-plan.md) |
|     | [Configuration Guide](docs/Configuration.md) | [配置指南](docs/zh-CN/Configuration.md) |

## Translations

Interface copy lives in `app/lib/core/i18n/translations/`, one plain Dart map
per language. Adding a language is a new file plus one line in the registry;
untranslated keys fall back to English per key, so a work-in-progress table can
be merged safely. Key rules and the lookup order are in
[09-i18n.md](docs/zh-CN/09-i18n.md).

## Trakt

MeowFlix uses Trakt but is not endorsed or certified by Trakt.
Connecting Trakt uses OAuth 2.0 PKCE; tokens are stored locally on your device.
See the [Privacy Policy](PRIVACY.md).

## License

[MIT](LICENSE)
