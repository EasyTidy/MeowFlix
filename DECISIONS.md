# 决策记录

> 一决定就写，先于动手。新的放最上面。

## 2026-12-29 · 首次使用与快速投放 P0

- 决定：按 `docs/superpowers/plans/2026-12-29-first-run-casting.md` 实施 P0。新桌面配置和新库同时创建才自动引导，复用已有发现、登录、外置播放器探测；`players.cast` 仅影响网页远程新会话。区分已登录、WS 就绪和播放器启动结果。
- 为什么：首次投放不需要先建库；老配置、纯本地用户与应用内点播必须保持原行为。
- 否决：用空库推断新用户，用全局正在播放判定投放成功，或把内置接收与跨库同步并入首期。
- 谁定的：用户（按方案实施）+ Codex

## 2026-12-19 · 播放结束判定改为 mpv end-file 事件

- 决定：mpv 启动参数加 `--idle=no`；把 mpv 的 `end-file` 事件当作播放结束（`Wait()` 等「进程退出」或「最后一条结束」），只对最后一条（`playlist_entry_id >= lastEntry`）判定结束；判定结束后主动发 `quit`。
- 为什么：本机 mpv 便携配置 `idle=yes` 让 mpv 片尾不退出，daemon 只等进程退出，导致播放列表连播不推进、播放条不消失；即使加了 `--idle=no`，IPC 客户端保持连接时 mpv 仍可能不退出，留下孤儿窗口。
- 否决：只在启动参数加 `--idle=no`（压不住所有配置，IPC 连接下仍可能留孤儿窗口）；无条件把任何 `end-file` 都当作结束（会打断 mpv 原生播放列表）。
- 谁定的：用户（决定修）+ MiniMax Code
## 2026-12-19 · 发版前先同步文档，再做真实环境冒烟

- 决定：发版前先把 `STATE.md` / `HANDOFF.md` / `PROJECT.md` / `DECISIONS.md` 同步到 PR #33–#36 之后的 HEAD，再在本机做真实环境冒烟——沙箱临时媒体库扫描 + NFO 复用 + 代理设置、mpv 实播验证跳过片头片尾、播放列表与元数据编辑接口、连测试 Emby 只读验证媒体库对齐——通过后才按 `v<major>.<minor>.<patch>.<YYYYMMDD>` 发 Release。
- 为什么：四份文档停在 2026-12-15，与 HEAD 脱节；PR #33–#36 此前只跑过单测与 CI，真实播放器与真实服务器下的表现未验证。
- 否决：直接发版（播放列表连播、Emby 分页/筛选、跳过片头在真实环境的表现未知）；用真实媒体库做扫描验收（会往真实目录写 NFO 与海报）。
- 谁定的：用户 + MiniMax Code

## 2026-12-17 · Emby 媒体库与本地功能对齐（PR #36）

- 决定：Emby 来源补齐本地库已有的浏览能力——类型（genres）接口与类型页、分页继续观看、可恢复的条目筛选（年份/评分/收藏/播放状态）、首页 billboard 与可配置货架/类型货架/高分榜；切换来源或连接变化时自动刷新网格；自动命名的已保存服务器在拿到友好名称后自动更新显示名。
- 为什么（依据 CHANGELOG 推断）：让 Emby 来源与本地库体验一致，避免两套浏览逻辑。
- 否决：原始决策记录未落盘，无从考证。
- 谁定的：依据提交 `b5baaf7` / `75b8f1b` 与 CHANGELOG 还原

## 2026-12-16 · 命名播放列表、元数据编辑扩展与卡片操作（PR #35）

- 决定：新增命名播放列表（SQLite `playlists` / `playlist_items`，独立播放列表页，卡片与详情页加入播放列表菜单，按播放列表顺序本地连播）；元数据编辑扩展到单集剧照、类型、演职员、评分与外部 ID；卡片与详情新增播放、从这里开始连播、标记已看、从继续观看移除、从媒体库移除，卡片菜单改为海报头部与分组操作；播放后立即刷新首页继续观看，已从媒体库移除的条目重新扫描后保持隐藏。
- 为什么（依据 CHANGELOG 推断）：补齐本地库的整理与连播能力，减少手动逐集播放。
- 否决：原始决策记录未落盘，无从考证。
- 谁定的：依据提交 `a3a0159` 与 CHANGELOG 还原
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
