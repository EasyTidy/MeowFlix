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
  <strong>An Emby / Jellyfin casting bridge with a local media library companion.</strong>
</p>

<p align="center">
  <img src="https://img.shields.io/badge/Go-1.25+-00ADD8?logo=go&logoColor=white" alt="Go version">
  <img src="https://img.shields.io/badge/license-MIT-green" alt="License">
  <img src="https://img.shields.io/badge/platform-Windows%20%7C%20Linux%20%7C%20macOS-lightgrey" alt="Platform">
  <img src="https://img.shields.io/badge/server-Emby%20%7C%20Jellyfin-52B54B" alt="Media Server">
</p>

<p align="center">
  <sub>Cast Emby / Jellyfin web playback to a local player,<br>
  and browse the same folders in a built-in library: scan local or mounted cloud storage,
  scrape TMDB metadata, write NFO/artwork, play locally.<br>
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

MeowFlix is a local daemon with two cooperating paths:

```
① Web casting
┌─────────────────┐     WebSocket      ┌──────────────┐     IPC / CLI      ┌───────────┐
│  Emby / Jellyfin │ ◄────────────────► │   MeowFlix   │ ─────────────────► │   mpv /   │
│    (web client)  │   PlayOn + remote  │  (this PC)   │   launch + control │   VLC …   │
└─────────────────┘                    └──────┬───────┘                    └───────────┘
                                              │ ② built-in media library (SQLite)
                                              ▼
                                    scan folders → TMDB match → index/NFO/artwork
                                    browse locally → play here → keep progress
```

1. **Web casting**: registers itself as a castable session over WebSocket. Click **Play On** in the
   web client and the server pushes playback here; the local player launches, and pause/seek/next
   plus progress reports stay in sync.
2. **Local media library**: scans mounted folders (local disks, NAS, cloud-drive mounts) directly,
   matches metadata with TMDB, stores an SQLite index plus NFO/artwork, and lets you browse, search,
   resume and play on this PC without streaming through the server.

### Smart Routing

| Priority | Source | Playback |
|:---:|:---|:---|
| 1 | Cloud-drive mount (strm / direct HTTP source) | **Direct cloud URL** — bypasses the server |
| 2 | NAS disk mounted locally | **Local disk path** — direct file access |
| 3 | Everything else | **HTTP Direct Stream** — server stream |

## Features

**Casting & playback**
- **Remote cast** — "Play On" in the web client launches the local player; remote control and progress sync
- **Smart routing** — local disk → cloud direct → DirectURL → server stream
- **Players** — mpv (full control), VLC, MPC-HC, PotPlayer, any executable
- **Auto-next** — next episode at ≥90% completion

**Built-in media library**
- **Library UI** — home, movies, TV, detail, search; continue watching, optional genre shelves, poster wall
- **TMDB scraping** — recognises movies, shows, seasons and episodes (including Chinese naming); title+year matching; manual re-match when unsure
- **NFO / artwork** — Emby / Jellyfin / Kodi compatible `.nfo`, posters, fanart and episode stills
- **Local playback & progress** — click an item to play here; progress is stored in SQLite and powers "Continue watching"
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

1. **Prepare the config**. The template ships with Emby casting disabled, so it starts cleanly as-is. To enable casting, fill in the server address, username and password, then set `server.enabled` to `true`:

```bash
cp configs/meowflix.example.yaml meowflix.yaml
```

```yaml
server:
  enabled: true              # turn on after filling in the address and account
  type: emby                 # emby | jellyfin
  address: http://192.168.1.10:8096
  username: your-user
  password: "your-password"
players:
  default: mpv
  exe:
    mpv: C:\Green\mpv\mpv.exe
```

2. **Start it**: double-click `meowflix.exe` (or run `meowflix -config meowflix.yaml`). A second
   double-click only opens the settings page of the running instance.

3. **Open the settings page** (double-click or tray → Open settings):
   - **Settings**: server, players, path mapping, openlist, theme/language, tray, updates, log
   - **Libraries**: folders, TMDB key/mirror/language, NFO and artwork toggles
   - **Scraping**: scan progress, match list, manual re-match
   - **YAML editor** (advanced): raw config file

4. **Create a library**: Libraries → Add library → pick folder and kind → enter a TMDB key →
   Save → Scan.

5. **Use it**:
   - Web client: play → **Play On** → this PC
   - Or browse the built-in library and click play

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
master switch stay in the config (`scrape.db`, `scrape.enabled`).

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
