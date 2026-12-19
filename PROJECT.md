# MeowFlix · 项目说明

> 更新于 2026-12-19 · MiniMax Code

## 这是什么

MeowFlix（喵影，原名 MeowFlixEmby）是一个跨平台的本地守护进程 + 桌面界面，解决两件事：

1. **Emby / Jellyfin 网页投放**：在媒体服务器网页端点击 Play On，把播放投放到本机的本地播放器（mpv / VLC / MPC-HC / PotPlayer / 任意可执行程序），并双向同步暂停、进度、下一集等控制。
2. **本地媒体库伴侣**：扫描本地磁盘 / NAS / 云盘挂载目录，用 TMDB 刮削元数据，生成 Emby / Jellyfin / Kodi 兼容的 NFO 与海报，存进 SQLite，支持浏览、搜索、续播、本地直接播放。

支持的平台：Windows、Linux、macOS；支持 Emby 与 Jellyfin。

## 整体架构

```
┌──────────────┐   WebSocket    ┌─────────────────────┐  IPC / HTTP / CLI  ┌────────────┐
│ Emby/Jellyfin│ ◄────────────► │  Go daemon           │ ─────────────────► │ mpv/VLC/…  │
│   (web)      │  PlayOn/remote │  cmd/meowflix        │  launch + control  │ (external) │
└──────────────┘                └──────────┬──────────┘                     └────────────┘
                                           │
                        ┌──────────────────┴──────────────────┐
                        │                                     │
               本地媒体库（SQLite）                  本地 HTTP API（127.0.0.1）
               扫描 → TMDB 匹配 → NFO/海报           设置页 WebView + Flutter 桌面壳
               浏览 → 播放 → 记录进度                 /api/* 与 now_playing 事件
```

- **守护进程**（Go 1.26，单二进制 `meowflix`）：配置加载、Emby WebSocket 会话、投放控制队列（`pkg/playback`）、本地库刮削索引（`pkg/scrape`）、设置页 HTTP API（`internal/ui` + 内置 WebView 资源 `internal/ui/web`）、托盘、开机自启/Windows 服务、自动更新。
- **播放器抽象**（`pkg/player`）：统一 `Player` / `Handle` 接口，`Progress()` 轮询位置与时长，`Control()` 发送暂停/seek/音量/字幕/显示消息；各播放器实现（mpv 走 IPC，VLC / MPC / PotPlayer 走 HTTP 控制）位于 `pkg/player/<name>`。
- **Flutter 桌面壳**（`app/`）：通过回环 HTTP API 与 daemon 通信，功能包括首页、电影/剧集浏览、详情、搜索、设置、刮削管理、MCP/Agent 页面等；使用 riverpod、go_router、dio 等。
- **FFI 共享库**（`api/ffi`）：用 `-buildmode=c-shared` 导出投放生命周期与刮削 API 供外部嵌入（可选，`scripts/build-shared.sh`）。
- **Agent 接口**（`internal/agent`、`internal/mcp`）：为 AI agent 提供只读查询与受控播放（MCP + CLI + 局域网模式）。

## 目录结构

| 路径 | 说明 |
|---|---|
| `cmd/meowflix/` | 守护进程入口、CLI 子命令（`scrape`、`-service` 等）、Windows 服务 |
| `internal/` | 仅本模块可用的包：`config`、`daemon`、`ui`、`app`、`install`、`update`、`tray`、`i18n`、`window`、`webview2`、`ffprobe`、`agent`、`mcp`、`trakt`、`uidir` 等 |
| `pkg/` | 可复用的库包：`mediaserver`（emby/jellyfin 协议）、`playback`、`player`、`resolver`、`scrape`（含 `playlists.go`）、`skip`、`openlist`、`remote` |
| `app/` | Flutter 桌面界面（Dart，`lib/core` + `lib/features`） |
| `configs/` | `meowflix.example.yaml` 与开发版 `meowflix.dev.yaml` |
| `deploy/`、`packaging/` | systemd / launchd / Windows 脚本，NSIS / deb / rpm / macOS pkg |
| `docs/` | 用户文档；`docs/superpowers/specs` 与 `plans` 保存设计与实施文档 |
| `scripts/` | `build.sh`、`package.sh`、`build-shared.sh`、`dev.sh` |

## 关键数据与配置

- **配置文件** `meowflix.yaml`（发布版）/ `meowflix-dev.yaml`（开发版，端口 18197）：服务器、播放器、路径映射、字幕/版本偏好、日志、界面、托盘、更新等。
- **SQLite 库**（默认与配置同目录 `meowflix.db`）：`libraries`、`items`、`settings`、`play_history`、`emby_servers`、`manual_collections`、`path_overrides`、`scrape_runs` 等表；schema 通过 `schemaVersion` 向前迁移（当前 v16，含 `skip_markers`、`playlists`、`playlist_items`、`hidden_items`）。
- **本地数据目录**：Windows `%LOCALAPPDATA%\MeowFlix`（开发版 `MeowFlixDev`），其他平台 `os.UserConfigDir()/MeowFlix`。存 WebView2 配置、开机自启脚本、下载的 ffprobe 等。
- **开发版身份隔离**：没有发布 tag 的构建（或版本带 `-dev`/`-local`、或 `MEOWFLIX_DEV=1`）使用 `MeowFlixDev` 身份，不与已安装的发布版争用配置/数据/服务/快捷方式。

## 相关文档

- `README.md` / `README.zh-CN.md`：用户向总览、安装、构建、运行模式
- `docs/Configuration.md`：配置项完整说明
- `docs/superpowers/specs/2026-12-15-skip-intro-outro-design.md` 与 `docs/superpowers/plans/2026-12-15-skip-intro-outro.md`：跳过片头/片尾设计与实施计划（PR #33 已实现）
- `CHANGELOG.md`：版本变更

## 刮削补充（2026-12-15）

- 本地扫描解析后先写入 SQLite（`UpsertItems`），再并发匹配 TMDB（`matchWorkers=4`）；连续网络失败会提前中止匹配并保留本地索引。
- 出站代理支持 `scrape.proxy.mode`: `system`（Windows 系统代理 / macOS 系统代理 / 环境变量回退）、`none`、`http`、`socks5`；作用于 TMDB、图片导出、设置页图片代理。
- 本地已有 NFO 默认复用（`scrape.reuse_nfo: true`），识别电影 `movie.nfo`/`<file>.nfo`、剧集 `tvshow.nfo`、单集 `<episode>.nfo`，状态标记为 `nfo`，跳过 TMDB 匹配且不覆写 NFO。

## 播放列表与 Emby 对齐（2026-12-16 ~ 12-17）

- 命名播放列表：`pkg/scrape/playlists.go`（`playlists` / `playlist_items` 表）与 `internal/ui/playlists.go`（`/api/local/playlists*`），Flutter 侧 `app/lib/features/playlists/`；支持按播放列表顺序本地连播。
- 元数据编辑扩展到单集剧照、类型、演职员、评分与外部 ID；卡片与详情新增播放、从这里开始连播、标记已看、从继续观看移除、从媒体库移除。
- Emby 来源对齐本地库浏览能力：`pkg/mediaserver/emby/browse.go` 与 `internal/ui/library.go` 增加 genres、分页继续观看、可恢复筛选（年份/评分/收藏/播放状态）、首页 billboard 与可配置货架/类型货架/高分榜；切换来源或连接变化时自动刷新网格；自动命名的已保存服务器在拿到友好名称后更新显示名（`emby_servers.name_auto`）。