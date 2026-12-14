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
  <strong>Emby / Jellyfin 本地播放桥 + 本地媒体库伴侣。</strong>
</p>

<p align="center">
  <img src="https://img.shields.io/badge/Go-1.25+-00ADD8?logo=go&logoColor=white" alt="Go version">
  <img src="https://img.shields.io/badge/license-MIT-green" alt="License">
  <img src="https://img.shields.io/badge/platform-Windows%20%7C%20Linux%20%7C%20macOS-lightgrey" alt="Platform">
  <img src="https://img.shields.io/badge/server-Emby%20%7C%20Jellyfin-52B54B" alt="Media Server">
</p>

<p align="center">
  <sub>把 Emby / Jellyfin 网页端的播放投放到本地播放器，<br>
  并提供自带的媒体库：扫描本地/网盘目录、TMDB 刮削、NFO/海报落盘、本机直接播放。<br>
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

MeowFlix 是一个常驻本机的守护进程，提供两条互相配合的使用路径：

```
① 网页投放
┌─────────────────┐     WebSocket      ┌──────────────┐     IPC / CLI      ┌───────────┐
│  Emby / Jellyfin │ ◄────────────────► │   MeowFlix   │ ─────────────────► │   mpv /   │
│    (网页端)       │   PlayOn + 遥控    │  (本机守护)   │   启动 + 遥控       │   VLC …   │
└─────────────────┘                    └──────┬───────┘                    └───────────┘
                                              │ ② 自带媒体库（SQLite）
                                              ▼
                                    扫描目录 → TMDB 匹配 → 索引/NFO/海报
                                    本地浏览 → 点击播放 → 记录进度
```

1. **网页投放**：通过 WebSocket 注册为可投放设备。网页上点 **Play On / 投放** → 选本机，服务器推送播放指令，本地播放器自动拉起；暂停、拖动进度、切集等遥控实时同步，进度回传服务器。
2. **本地媒体库**：直接扫描本机已挂载的目录（本地磁盘、NAS、网盘挂载均可），按 TMDB 匹配元数据，写入 SQLite 索引和 NFO/海报；在自带界面里浏览、搜索、继续观看，并直接在本机播放器播放，不经过服务器中转。

### 智能路由

| 优先级 | 来源 | 播放方式 |
|:---:|:---|:---|
| 1 | 网盘挂载资源（strm / 可直连 HTTP 源） | **直连网盘 URL** — 绕过服务器中转 |
| 2 | NAS 硬盘且本地已挂载为磁盘 | **本地磁盘路径** — 直接文件访问 |
| 3 | 其余资源 | **HTTP Direct Stream** — 服务器串流 |

## 核心特性

**投放与播放**
- **远程投放** — 网页端「Play On」，本地播放器自动拉起，遥控与进度回传
- **智能路由** — 本地磁盘 → 网盘直连 → DirectURL → 服务器串流
- **多播放器** — mpv（全遥控）、VLC、MPC-HC、PotPlayer、任意可执行文件
- **连播** — ≥90% 自动下一集

**自带媒体库**
- **媒体库界面** — 主页、电影、剧集、详情、搜索；继续观看、类型货架（可关闭）、海报墙
- **TMDB 刮削** — 自动识别电影/剧集/季/集与中文命名，评分+年份匹配；失败可手动搜索改匹配
- **NFO / 图片落盘** — Emby / Jellyfin / Kodi 兼容的 `.nfo`、海报、背景图、剧照
- **本地播放与进度** — 点击条目直接在本机播放器播放，进度保存在 SQLite；「继续观看」由此生成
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

1. **准备配置**：复制模板并按需修改。模板默认关闭 Emby 投放，复制后可以直接启动；要用投放，填好服务器地址、用户名、密码，再把 `server.enabled` 改成 `true`：

```bash
cp configs/meowflix.example.yaml meowflix.yaml
```

```yaml
server:
  enabled: true              # 填好地址和账号后打开
  type: emby                 # emby | jellyfin
  address: http://192.168.1.10:8096
  username: 你的用户名
  password: "你的密码"
players:
  default: mpv
  exe:
    mpv: C:\Green\mpv\mpv.exe
```

2. **启动**：双击 `meowflix.exe`（或运行 `meowflix -config meowflix.yaml`）。再次双击只会打开已在运行的实例的设置页。

3. **打开设置页**：双击 `meowflix.exe` 或使用托盘菜单「打开设置」。设置页包含：
   - **设置**：服务器、播放器、路径映射、openlist、主题/语言、托盘、更新、日志
   - **媒体库**：媒体库目录、TMDB Key/镜像/语言、NFO 与图片开关
   - **刮削**：扫描进度、匹配列表、手动改匹配
   - **YAML 编辑**（高级）：直接编辑配置文件

4. **建媒体库**：「媒体库」→ 添加媒体库 → 选择目录和类型 → 填 TMDB Key → 保存 → 点「扫描」。

5. **开始使用**：
   - 网页端：打开 Emby/Jellyfin → 播放 → **Play On / 投放** → 选本机
   - 或直接在本机媒体库界面浏览并点击播放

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

首次启动会把配置文件里的 `scrape.roots`、TMDB 设置、NFO/图片开关导入 SQLite 作为初始值；之后以 SQLite 为准。数据库路径与刮削总开关仍在配置文件（`scrape.db` / `scrape.enabled`）。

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
