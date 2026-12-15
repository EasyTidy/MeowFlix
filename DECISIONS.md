# 决策记录

> 一决定就写，先于动手。新的放最上面。

## 2026-12-15 · 扫描本地先行 + 快速失败 + 代理设置 + 默认复用本地 NFO

- 决定：扫描流程在本地目录遍历后立即把解析条目写入 SQLite（上游已有 `UpsertItems` 先发布，保留并沿用），随后再并发匹配 TMDB；TMDB 连续 2 个条目请求失败则中止后续匹配并保留本地索引，网络错误最多 2 次尝试、单次 12s 超时；标题完美命中（score >= 0.999）提前结束其余变体搜索。
- 决定：新增 `scrape.proxy.mode`：`system`（Windows 注册表 `Internet Settings` 系统代理 / macOS `scutil --proxy` / 环境变量回退）、`none`（直连，忽略环境变量）、`http`、`socks5`（手动地址支持 `host:port`）；设置存 SQLite（`proxy.mode`、`proxy.url`），作用于 TMDB API、NFO/图片导出、设置页图片代理和 CLI/FFI；旧客户端未提交这三个字段时保留原值。
- 决定：新增 `scrape.reuse_nfo`，默认 `true`；识别电影 `<file>.nfo`/`movie.nfo`、剧集 `tvshow.nfo`、单集 `<episode>.nfo`，解析 title/year/plot/rating/runtime/genre/tmdb 信息并标记为新匹配状态 `nfo`，跳过 TMDB 匹配且导出时不覆写已有 NFO；手工匹配 `manual` 优先级更高，不被 NFO 覆盖。
- 为什么：无代理直连 TMDB 常连续超时，旧逻辑界面像卡死；用户要求本地解析先入库、提供跟随系统代理等常见代理方式，并默认复用本地 NFO。合并 upstream/main 后保留上游的并发匹配、批写入和重复合并机制，把上述能力接入新架构。
- 否决：只加 UI 提示不改善实际等待；只支持环境变量代理（设置页/Flutter 无法配置且 Go 不读 Windows 系统代理）；把 NFO 复用标为 `manual`（会被导出器覆写且界面无法区分来源）；缺省关闭复用（不符合“默认是使用”）。
- 谁定的：用户 + claude-code

## 2026-12-15 · 外部片头库落地为 IntroDB（按 IMDb ID 查询）

- 决定：`external` Provider v1 对接 IntroDB（`https://api.introdb.app`，公开只读无需 key，OpenAPI 在 `/openapi.json`）：`GET /segments?imdb_id=...`，剧集附 `season`/`episode`，电影附 `is_movie=true`；读取 `intro`/`outro` 的 `start_sec`/`end_sec`。外部库只支持 `imdb_id`（传 `tmdb_id` 返回 400）。
- 决定：`skip.Target` 增加 `ImdbID` 与 `Kind`（movie/episode）。本地条目没有 IMDb ID 时由 `Target.ImdbResolver` 通过 TMDB `/movie/{id}/external_ids`、`/tv/{id}/external_ids` 现查并缓存进目标（投屏条目直接用 Emby ProviderIds 的 `imdb`）；查不到就跳过 external，不影响 manual/chapters。
- 决定：`ExternalClient` 接口保留，失败（超时/非 2xx/解析失败）不写负缓存并静默回退；成功但字段全空写 `external` 负缓存行，TTL 7 天。`external_url` 留空用内置默认，可配置镜像；`external_lookup: false` 关闭该来源。
- 为什么：避免为 `items` 表加列和大规模改 scanners；IntroDB 是实际可用的公开库；TMDB 客户端已在 `pkg/scrape` 内。
- 否决：给 `items` 表加 `imdb_id` 列（改动面大，v1 用按需解析更省）；仅支持投屏来源（本地库也需要外部补充）。
- 谁定的：claude-code（实现阶段验证 API 后确定）

## 2026-12-15 · 跳过片头片尾方案

- 决定：新增 `skip_markers` 表（schema v13），按「目标 + 来源」存储、按字段合并；来源采用 **手动 + ffprobe 章节 + 外部片头库** 三者结合，优先级 `manual > chapters > external`，v1 不做音频指纹。
- 决定：默认自动跳过片头/片尾（设置中可分别关闭），now-playing 条同时保留手动「跳过片头/片尾」按钮；本地库直播与投屏/队列两条播放路径都支持。
- 决定：跳过逻辑放在守护进程层（共享 `pkg/skip.Tracker` 纯逻辑），不依赖播放器画面叠加 UI；默认 5s 轮询在接近标记区间时自适应降到 1s。
- 为什么：播放跑在外部播放器窗口，无法可靠覆盖按钮，且项目已有 `player.Handle.Progress/Control` 跨播放器抽象与两条播放路径；`ffprobe` 已在项目内可自动下载，章节匹配离线零误判；外部库补充覆盖率，失败可静默回退；手动标记保证可控与可校正。
- 否决：
  - 仅手动标记（录入成本高、体验一般）；
  - 仅自动/音频指纹（开发与性能开销大、误判风险，v1 先不做）；
  - mpv 专属 Lua 脚本或置顶悬浮窗按钮（只有 mpv 支持或跨播放器很脆，覆盖成本远高于 daemon 自动跳过）。
- 设计文档：`docs/superpowers/specs/2026-12-15-skip-intro-outro-design.md`
- 谁定的：用户 + claude-code

## 2026-12-15 · 修复 PR #31 非 Windows 数据目录身份

- 决定：`internal/install/install_other.go` 的 `LocalDataDir()` 使用 `currentName()`，`MigrateLegacy()` 在 `Dev()` 时直接返回，与 `install_windows.go` 保持一致。
- 为什么：PR #31 引入 dev 身份 `MeowFlixDev`，但非 Windows 分支写死 `AppName`，导致 Linux CI `TestDevIdentityIsSeparate` 失败（dev 数据目录基名为 `MeowFlix`）；dev 构建也不应触碰 release 数据文件夹。
- 否决：只改测试期望去适配 `AppName`（错误，dev 隔离是功能要求，Windows 已是 `MeowFlixDev`）。
- 谁定的：claude-code
