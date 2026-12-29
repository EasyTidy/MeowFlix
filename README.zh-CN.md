<p align="center">
  <img src="assets/logo.png" width="120" alt="MeowFlix logo">
</p>

<h1 align="center">
  MeowFlix 🎬（喵影）
</h1>

<p align="center"><sub>原名 <b>MeowFlixEmby</b>。可执行文件（<code>meowflix.exe</code>）、配置文件名
（<code>meowflix.yaml</code>）和发布资源名保持不变。Windows 安装目录、快捷方式、开机自启项和服务名现在统一为
<b>MeowFlix</b>：安装包会移动已有的按用户安装（连同配置和数据库）；旧版 Windows 服务需要在设置页卸载后重新安装（需要管理员权限）。</sub></p>

<p align="center">
  <strong>Emby / Jellyfin 网页投放本地播放（cast-first）<br>
  中文媒体库管家 · 内置播放器 · AI 接入工作台</strong>
</p>

<p align="center">
  <img src="https://img.shields.io/badge/Go-1.25+-00ADD8?logo=go&logoColor=white" alt="Go version">
  <img src="https://img.shields.io/badge/license-MIT-green" alt="License">
  <img src="https://img.shields.io/badge/platform-Windows%20%7C%20Linux%20%7C%20macOS-lightgrey" alt="Platform">
  <img src="https://img.shields.io/badge/server-Emby%20%7C%20Jellyfin-52B54B" alt="Media Server">
</p>

<p align="center">
  <sub>网页端一点 Play On，本机播放器立即出画；<br>
  也能直接管理自己的片库：本地 / WebDAV / OpenList / SMB 来源、TMDB 刮削、字幕与内置播放器、私密库与影院模式；<br>
  并通过 MCP / CLI / 签名串流链接让 AI 助手接入你的媒体库。<br>
  智能路由 · 无需油猴脚本 · 无需改动服务器 · mpv / VLC / MPC-HC / PotPlayer</sub>
</p>

<p align="center">
  <a href="README.md">🇬🇧 English</a> &nbsp;·&nbsp;
  <a href="docs/zh-CN/Getting-Started-Windows.md">📖 新手入门指南（Windows）</a> &nbsp;·&nbsp;
  <a href="docs/zh-CN/Configuration.md">⚙️ 配置指南</a>
</p>

---

## 目录

- [它如何工作](#它如何工作)
- [核心特性](#核心特性)
- [界面截图](#界面截图)
- [安装](#安装)
- [快速开始](#快速开始)
- [媒体库与刮削](#媒体库与刮削)
- [配置放在哪里](#配置放在哪里)
- [从源码构建](#从源码构建)
- [运行方式](#运行方式)
- [高级用法](#高级用法)
- [设计文档](#设计文档)
- [许可](#许可)

## 界面截图

<p align="center">
  <img src="docs/images/home.jpg" alt="首页：随机推荐大图、继续播放、类型货架与继续观看" width="100%">
</p>
<p align="center">
  <img src="docs/images/tv.jpg" alt="剧集海报墙" width="49%">
  <img src="docs/images/detail.jpg" alt="剧集详情页：季与剧集列表" width="49%">
</p>
<p align="center">
  <img src="docs/images/search.jpg" alt="搜索页与类型筛选" width="49%">
  <img src="docs/images/settings.jpg" alt="WinUI 风格设置页" width="49%">
</p>

## 它如何工作

MeowFlix 是一个常驻本机的守护进程，围绕三条互相配合的路径工作：**网页投放（cast-first）**、**自带媒体库与内置播放器**，以及 **AI 接入**。

```
① 网页投放（cast-first）
┌─────────────────┐     WebSocket      ┌──────────────┐     IPC / CLI      ┌───────────┐
│  Emby / Jellyfin │ ◄────────────────► │   MeowFlix   │ ─────────────────► │   mpv /   │
│    (网页端)       │   PlayOn + 遥控    │  (本机守护)   │   启动 + 遥控       │   VLC …   │
└─────────────────┘                    └──────┬───────┘                    └───────────┘
                                              │ ② 自带媒体库 + 内置播放器（SQLite）
                                              ▼
                          本地 / WebDAV / OpenList / SMB → 扫描 → 刮削 → 浏览 → 播放
                                              ▲
                                              │ ③ AI 接入（MCP / CLI / 串流链接 / 观影记录）
                                       AI 助手 → 查询 / 推荐 / 播放 → 签名短链直接拉流
```

1. **网页投放（主路径）**：通过 WebSocket 注册为可投放设备。网页上点 **Play On / 投放** → 选本机，服务器推送播放指令，本地播放器自动拉起；暂停、拖动进度、切集等遥控实时同步，进度回传服务器。新用户从安装到出画的目标是 3 分钟内完成。
2. **自带媒体库与内置播放器**：扫描本地目录或 WebDAV / OpenList / SMB 等媒体来源，按 TMDB 匹配元数据，写入 SQLite 索引和 NFO/海报；在自带界面里浏览、搜索、继续观看，并用内置播放器或本机外置播放器播放，不经过服务器中转。支持多音轨、内封/外挂/手动挂载字幕、章节、跳过片头片尾与影院模式。
3. **AI 接入**：提供 MCP 服务器、`meowflix lib` CLI、本机 `/api/agent/*` 接口与短 TTL 签名串流链接，让 AI 助手检索、推荐并直接播放媒体库内容；观影记录可记录外部已看电影。**私密条目对 AI 恒不可见；成人条目默认对 AI 不可见**（需显式开启 `agent.include_adult`）。

### 智能路由

| 优先级 | 来源 | 播放方式 |
|:---:|:---|:---|
| 1 | 网盘挂载资源（strm / 可直连 HTTP 源） | **直连网盘 URL** — 绕过服务器中转 |
| 2 | NAS 硬盘且本地已挂载为磁盘 | **本地磁盘路径** — 直接文件访问 |
| 3 | 其余资源 | **HTTP Direct Stream** — 服务器串流 |

## 核心特性

**AI 接入**
- **MCP 服务器与 CLI** — `meowflix mcp` / `meowflix lib`，让 AI 助手检索、推荐、播放本地库内容
- **播放串流链接**（默认关闭）— AI 生成短 TTL 签名链接，手机 / 电视 / 本地播放器直接拉流；可吊销、可绑定客户端 IP、附带外挂字幕轨
- **观影记录** — 记录在影院或其他平台看过的影视，支持应用内管理与 AI/MCP/CLI 写入，可补齐 TMDB 元数据
- **可见性控制** — 私密条目对 AI 恒不可见；成人条目默认对 AI 不可见，需显式开启 `agent.include_adult`；观影记录 AI 写入默认关闭

**投放与播放**
- **远程投放（cast-first）** — 网页端「Play On」，本地播放器自动拉起，遥控与进度回传
- **智能路由** — 本地磁盘 → 网盘直连 → DirectURL → 服务器串流
- **多播放器** — mpv（全遥控）、VLC、MPC-HC、PotPlayer、任意可执行文件；内置播放器（独立窗口、字幕、音轨、章节、TrueHD）
- **连播** — ≥90% 自动下一集
- **影院模式**（默认关闭）— 正片前随机插入 1–2 个预告 / 花絮，可跳过、防剧透、可限制时长与最近不重复

**自带媒体库**
- **媒体来源** — 本地 / WebDAV / OpenList / SMB；远程来源可直接扫描、播放与 Range 拖动，支持局域网发现与托管 OpenList
- **媒体库界面** — 主页、电影、剧集、详情、搜索；继续观看、类型货架（可关闭）、海报墙
- **TMDB 刮削** — 自动识别电影/剧集/季/集与中文命名，评分+年份匹配；失败可手动搜索改匹配
- **NFO / 图片落盘** — Emby / Jellyfin / Kodi 兼容的 `.nfo`、海报、背景图、剧照
- **字幕与内置播放器** — 内封 / 外挂字幕自动发现与转码（UTF-8 / UTF-16 / GB18030 / Big5）、ASS 样式、手动挂载本地字幕、字幕延迟与字号偏好、音轨切换、章节与跳过片头片尾
- **私密媒体库**（默认关闭）— 密码 / Windows Hello 解锁、自动锁定（锁屏 / 切用户 / 休眠不打断正在播放）；锁定时私密条目在界面与 AI 接口中均不可见
- **成人内容刮削**（默认关闭，需 18+ 确认）— 可配置 Metatube / TMDB / custom 模板 provider，通用番号识别与成人 NFO；成人条目默认对 AI 隐藏
- **本地播放与进度** — 点击条目直接在内置或本机播放器播放，进度保存在 SQLite；「继续观看」由此生成
- **Trakt 双向同步** — PKCE 登录，已看状态 / 播放进度 / 个人评分双向同步，冲突裁决与剧集历史补齐
- **媒体库管理** — 设置页添加/编辑/删除目录、目录浏览器、单库扫描、实时进度

**使用体验**
- **设置页** — 双击 `meowflix.exe` 或托盘菜单打开；配置修改自动生效，无需重启
- **明亮 / 暗色主题、中英文界面**
- **系统托盘**（可选，Windows）：打开设置 / 检查更新 / 重新加载 / 退出，四种图标样式
- **自动更新** — GitHub Release → SHA256 校验 → 替换重启，可自定义下载镜像
- **跨平台自启** — Windows 服务 / 登录自启（免管理员）、Linux systemd、macOS launchd
- **FFI 嵌入** — C 共享库，包含投放生命周期与完整刮削 API

## 安装

### 下载预编译包（推荐）

从 [Releases](https://github.com/EasyTidy/MeowFlix/releases) 页面下载。每个平台都有安装包和压缩包两种：

| 平台 | 安装包 | 压缩包（解压即用） |
|:---|:---|:---|
| Windows x64 / ARM64 | `meowflix_<版本>_windows_<arch>_setup.exe` | `meowflix_<版本>_windows_<arch>.zip` |
| Linux x64 / ARM64 | `meowflix_<版本>_linux_<arch>.deb` / `.rpm` | `meowflix_<版本>_linux_<arch>.tar.gz` |
| macOS（Intel + Apple 芯片） | `meowflix_<版本>_darwin_universal.pkg` | `meowflix_<版本>_darwin_<arch>.tar.gz` |

- **Windows 安装包**：安装到 `%LOCALAPPDATA%\Programs\MeowFlix`，免管理员，可选桌面快捷方式；卸载时保留配置。从 MeowFlixEmby 升级时，安装包会自动移动旧目录及配置/数据库。
- **Linux / macOS 安装包**：系统级安装到 `/usr/bin` 或 `/usr/local/bin`，程序内自动更新无法替换，请用新版安装包升级。
- **无桌面壳版（高级用户）**：每个平台还提供 `meowflix_<版本>_<平台>_<arch>_headless.zip/.tar.gz`。不含 Flutter 桌面壳，保留本机回环 HTTP API（`meowflix lib`、MCP、本地库 Stream Bridge），配置全部通过手动编辑 `meowflix.yaml` 完成；首次启动会自动生成无壳默认配置，自动更新只下载 `_headless` 归档。详见包内 `README-headless.md`。
- 安装包未签名：Windows 会有 SmartScreen 提示（更多信息 → 仍要运行）；macOS 需右键「打开」。
- 压缩包解压到固定目录即可。

> **Windows 用户：** 看 👉 [新手入门指南（Windows）](docs/zh-CN/Getting-Started-Windows.md)，全程双击。

### 从源码安装

需要 [Go 1.25+](https://go.dev/dl/)。

```bash
git clone https://github.com/EasyTidy/MeowFlix.git
cd MeowFlix
go build ./cmd/meowflix
```

### 本地开发部署

开发版（版本号不是发布 tag，或带 `-local` / `-dev`）使用独立的 `MeowFlixDev` 身份：默认配置
`meowflix-dev.yaml`、设置页端口 `127.0.0.1:18197`、数据目录 `%LOCALAPPDATA%\MeowFlixDev`，
服务/开机自启/快捷方式都以 `MeowFlixDev` 命名，关闭自动更新，并使用绿色开发图标。启动它不会
替换、停止或改动正式安装的任何文件、注册表项和数据。

```bash
./scripts/dev.sh --ui        # 构建 Go + Flutter 界面（开发图标）并启动
./scripts/dev.sh --no-ui     # 只重建 Go，沿用已有界面
./scripts/dev.sh --build-only
```

## 快速开始

### 1. 装好并连上 Emby / Jellyfin（主路径，约 3 分钟）

1. 安装一个外置播放器（推荐 mpv），启动 MeowFlix 桌面版。新安装会打开**快速投放**，也可从「设置 → 快速投放」进入。
2. 点击「自动发现服务器」选择 Emby / Jellyfin，或填写地址、用户名和密码，点击「连接并开启投放」。新安装自动选择播放器；未检测到时，选择播放器类型并指定程序文件。
3. 等待投放连接就绪，打开服务器网页，用同一账号登录。点 **Play On / 播放到**，选择引导中显示的设备，再播放影片。

> 无需先建库或配置 TMDB。使用服务器账号（支持免密用户），不能仅用 API Key。内置播放器用于本地库，网页投放仍需外置播放器；PotPlayer 仅支持启动和停止，不回传进度。可选「稍后设置」或「仅使用本地媒体库」。

### 2. 可选：本地媒体库与内置播放器

- 设置 → 媒体库 / 媒体来源：添加本地目录，或配置 WebDAV / OpenList / SMB 来源与局域网发现。
- 设置 → 刮削：若当前构建未启用内置代理，请填入自己的 TMDB Key，按需开启 NFO 与图片落盘，然后扫描媒体库。
- 设置 → 播放器：默认播放器可选**内置播放器**、mpv、VLC、MPC-HC、PotPlayer；内置播放器支持字幕切换、音轨、章节、跳过片头片尾与影院模式。

### 3. 可选：AI 接入

- 设置 → AI 接入：开启「连接 AI 助手（Agent Skills）」或局域网监听，按页面说明配置 **MCP**、`meowflix lib` CLI 与远程 MCP。
- 需要让 AI 返回可直接播放的链接时，开启「播放串流链接」（默认关闭，可设置 TTL、绑定客户端 IP、随时吊销）。
- 观影记录页面可手动管理，也可由 AI 写入（默认关闭写入开关）。

## 高级配置与隐私默认值

首次运行自动生成的最小配置只需按需修改，例如启用投放与指定播放器：

```yaml
server:
  enabled: true              # 填好地址和账号后打开
  type: emby                 # emby | jellyfin
  address: http://192.168.1.10:8096
  username: 你的用户名
  password: "你的密码"
players:
  default: builtin           # builtin | mpv | vlc | mpc-hc | potplayer
  cast: auto                 # auto | mpv | vlc | mpc-hc | potplayer
```

也可以复制完整模板 `configs/meowflix.example.yaml` 作为 `meowflix.yaml` 手工编辑。新功能默认保持关闭：

| 功能 | 默认 | 开启位置 |
|---|---|---|
| 私密媒体库 | 关 | 设置 → 私密媒体库 |
| 成人刮削 | 关（需 18+ 确认） | 设置 → 刮削 → 成人刮削 |
| 成人对 AI 可见 | 关 | 设置 → AI 接入 |
| MCP 播放串流链接 | 关 | 设置 → AI 接入 → 播放串流链接 |
| 影院模式 | 关 | 设置 → 播放 → 影院模式 |
| 观影记录 AI 写入 | 关 | 设置 → AI 接入 |

> Emby 要采用生成的 NFO/海报，请在媒体库设置中开启「优先读取 NFO / 本地图片」，并刷新元数据。

## 媒体库与刮削

### 数据存储

媒体库相关数据全部保存在配置同目录的 **SQLite** 数据库（默认 `meowflix.db`）：

| 表 / 设置 | 内容 |
|:---|:---|
| `libraries` | 媒体库名称、路径、类型（自动/电影/剧集）、启用状态 |
| `settings` | TMDB Key/API/图片地址/语言、NFO 与图片开关 |
| `items` | 电影、剧集、单集索引：标题、年份、简介、评分、类型、TMDB ID、图片路径、匹配状态 |
| `scrape_runs` | 扫描历史 |
| `play_history` | 本机播放进度（「继续观看」的数据来源，与 Emby 进度分开） |

首次启动会把配置文件里的 `scrape.roots`、TMDB 设置、NFO/图片开关导入 SQLite 作为初始值；之后以 SQLite 为准。数据库路径与刮削总开关仍在配置文件（`scrape.db` / `scrape.enabled`）。较新版本还使用 `media_sources`（媒体来源）、`adult_meta`（成人元数据）、`cinema_clips`（影院片段）、`external_watches`（观影记录）等表，以及条目的私密 / 成人标记。

### 刮削流程

1. 扫描目录，识别电影、剧集/季目录、单集文件（中文片名、年份、`S01E02`、`第01集`、`1x02`、多集、多版本合并）
2. 用 TMDB 搜索匹配（标题变体、无年份重试、本地化名/原名双比对），低置信度不写入
3. 写 SQLite 索引，同时按配置写 NFO 与下载图片
4. 失败项可在「刮削」页搜索 TMDB 手动指定

NFO / 图片命名：

| 类型 | 文件 |
|:---|:---|
| 电影 | `<影片>.nfo`（通用文件名时 `movie.nfo`） + `-poster.jpg` / `-fanart.jpg` |
| 剧集 | `tvshow.nfo` + `poster.jpg` / `fanart.jpg` |
| 单集 | `<集>.nfo` + `-thumb.jpg` |

### 命令行

```bash
# 扫描 SQLite 中所有启用的媒体库
meowflix scrape -config meowflix.yaml

# 直接传入目录（会自动登记为媒体库）
meowflix scrape -config meowflix.yaml "Z:\电影" "Z:\剧集"

# 按媒体库 ID 扫描（ID 见设置页「媒体库」）
meowflix scrape -config meowflix.yaml -library 2

# 只建索引，不访问 TMDB
meowflix scrape -config meowflix.yaml -no-match

# 本次运行临时覆盖 TMDB 参数（不写库，便于集成）
meowflix scrape -config meowflix.yaml "Z:\电影" \
  -tmdb-key KEY -tmdb-api https://api.themoviedb.org/3 \
  -tmdb-image https://image.tmdb.org/t/p -tmdb-lang zh-CN
```

`-list N` 打印索引结果，`-json` 输出机器可读摘要，`-db` 指定其他数据库。

## 配置放在哪里

| 内容 | 位置 |
|:---|:---|
| 服务器、播放器、路径映射、openlist、字幕/版本偏好、日志、界面/语言、托盘、更新 | `meowflix.yaml`（设置页「设置」可视化编辑） |
| 媒体库目录、TMDB Key/镜像/语言、NFO/图片开关 | SQLite（设置页「媒体库」） |
| 媒体库索引、匹配结果、扫描历史、本机播放进度 | SQLite（`meowflix.db`） |

完整配置项见 **[配置指南](docs/zh-CN/Configuration.md)**。

> **注意：** 必须填**用户名 + 密码**才能作为投放目标，纯 API Key 不行（只填 Key 无法浏览媒体库，也无法投放）。

## 从源码构建

```bash
go build ./...
go test -race ./...

scripts/build.sh          # 当前平台 → dist/
scripts/build.sh all      # windows/linux/darwin × amd64/arm64
scripts/package.sh        # 本地能构建的安装包 → dist/installers/
scripts/build-shared.sh   # C 共享库 + 头文件
```

版本通过 `-ldflags` 注入，`meowflix -version` 查看。发布标签使用
`v<major>.<minor>.<patch>.<YYYYMMDD>`：前三段是版本号，第四段是构建日期。

### GitHub Actions 自动发版

推送 `v*` 标签触发 [release.yml](.github/workflows/release.yml)：

| 产物 | 说明 |
|:---|:---|
| **可执行文件** | windows/linux/darwin × amd64/arm64（Windows `.zip`，其余 `.tar.gz`） |
| **安装包** | Windows NSIS `_setup.exe`、Linux `.deb`/`.rpm`、macOS 通用 `.pkg`（`packaging/`） |
| **FFI 共享库** | `.dll` / `.so` / `.dylib` + 头文件 |
| **校验和** | `SHA256SUMS.txt`（程序内自动更新会校验） |

## 运行方式

开机自启与 Windows 服务**二选一**，前台运行始终可用。

### 1. 前台运行（默认）

```bash
meowflix -config meowflix.yaml   # Ctrl+C 退出
```

Windows 双击 `2-启动.bat` 即可。

### 2. Windows 登录自启（免管理员）

```powershell
deploy\windows\setup-autostart.ps1 -Action install -Exe C:\meowflix\meowflix.exe -Config C:\meowflix\meowflix.yaml
```

或在设置页「运行方式」里一键开启。

### 3. Windows 服务（需管理员）

```powershell
meowflix.exe -service install,start -config C:\meowflix\meowflix.yaml
meowflix.exe -service stop
meowflix.exe -service uninstall
```

设置页「运行方式」也可安装/启停/卸载，只需一次 UAC 确认。

### Windows 双击入口

| 文件 | 作用 |
|:---|:---|
| `1-首次设置.bat` | 生成配置并打开记事本 |
| `2-启动.bat` | 前台运行，出错窗口不关闭 |
| `3-开机自启-安装.bat` / `-卸载.bat` | 登录自启开关 |
| 双击 `meowflix.exe` | 打开设置页；未运行则先启动 |

### Linux（systemd 用户级）/ macOS（launchd）

见 [deploy/systemd/meowflix.service](deploy/systemd/meowflix.service) 与
[deploy/launchd/com.easytidy.meowflix.plist](deploy/launchd/com.easytidy.meowflix.plist)。

## 高级用法

### HTTP API

设置页本身就是一个本机 HTTP 服务（默认 `127.0.0.1:18096`，可用 `ui.listen` 修改），
仅接受来自本机的登录会话。主要接口：`/api/status`、`/api/local/*`（本地库浏览/播放）、
`/api/scrape/*`（扫描/匹配）、`/api/libraries`（媒体库管理）。

### AI 接入（MCP / CLI / Agent HTTP）

- **MCP 服务器**：`meowflix mcp` 通过 stdio 提供给 MCP 客户端；设置 → AI 接入 可开启局域网 MCP/HTTP。
- **CLI**：`meowflix lib search|play|watch ...` 供脚本与 AI 助手调用（关闭「开启 AI 功能」时返回 `skills_disabled`，退出码 3）。
- **Agent HTTP**：`/api/agent/*` 提供只读查询、播放、`/api/agent/stream` 短 TTL 串流签发与观影记录 CRUD。
- **默认隐私**：私密条目对 AI 恒不可见；成人条目仅在 `agent.include_adult=true` 时可见；成人刮削与串流链接默认关闭。

### FFI 嵌入

编译为 C 共享库供原生宿主嵌入：

```bash
scripts/build-shared.sh   # dist/{meowflix.dll,libmeowflix.so,libmeowflix.dylib} + meowflix.h
```

- 生命周期：`MeowflixStart/Stop/IsRunning/Version/LastError/SetEventCallback`，事件 JSON 见 [api/ffi/EVENTS.md](api/ffi/EVENTS.md)
- 刮削：`MeowflixScrapeStart/Cancel/Status/List/Search/Match`，以及
  `MeowflixScrapeStartEx`（本次运行覆盖 TMDB 参数）与 `MeowflixScrapeSetTMDB`（写入 SQLite）
- 扫描进度通过 `type: "scrape"` 事件回调推送

## 设计文档

| 序号 | 中文文档 | English |
|:---:|:---|:---|
| 0 | [新手入门指南（Windows）](docs/zh-CN/Getting-Started-Windows.md) | [Getting Started](docs/Getting-Started-Windows.md) |
| 1 | [需求与背景分析](docs/zh-CN/01-requirements-and-background.md) | [Requirements & Background](docs/01-requirements-and-background.md) |
| 2 | [方案选型与语言论证](docs/zh-CN/02-architecture-and-language-choice.md) | [Architecture Decision & Language Rationale](docs/02-architecture-and-language-choice.md) |
| 3 | [架构设计](docs/zh-CN/03-architecture-design.md) | [Architecture Design](docs/03-architecture-design.md) |
| 4 | [Go 工程分层与规范](docs/zh-CN/04-go-project-structure.md) | [Go Project Layering & Conventions](docs/04-go-project-structure.md) |
| 5 | [实施计划](docs/zh-CN/05-implementation-plan.md) | [Implementation Plan](docs/05-implementation-plan.md) |
|     | [配置指南](docs/zh-CN/Configuration.md) | [Configuration Guide](docs/Configuration.md) |

## 多语言

界面文案在 `app/lib/core/i18n/translations/`，每种语言一个 Dart map。新增语言 = 新建一个文件 + 在注册表加一行；未翻译的条目逐 key 回退英文，半成品也能安全合并。key 规范与查找顺序见 [09-i18n.md](docs/zh-CN/09-i18n.md)。

## 许可

[MIT](LICENSE)
