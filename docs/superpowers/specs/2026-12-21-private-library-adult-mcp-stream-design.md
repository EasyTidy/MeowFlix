# 私密媒体库 + 成人内容刮削 + MCP 播放串流链接 + 观影记录 + 影院模式 设计

日期：2026-12-21
状态：设计稿（待评审后实施）

## 1. 目标与范围

在现有本地媒体库（`pkg/scrape` SQLite）、AI Agent 接口（`/api/agent/*` + MCP + `meowflix lib` CLI）与 M1 Stream Bridge 之上，新增五项能力：

1. **私密媒体库**：用户可把任意视频（无论放在哪个来源/目录）标记为私密；解锁需要系统生物识别（Windows Hello）或密码；自动锁定时间可配置；**锁定不影响正在播放的内容**。
2. **成人内容刮削**：仅对用户显式标记为成人的来源/条目生效；**默认关闭、需手动启用**；刮削地址可配置，公开仓不内置任何成人站点地址或示例数据；成人条目**默认不对 AI 展示**，可配置开启。
3. **MCP 播放串流链接**：向调用方 AI 暴露单条目播放串流链接，由 AI 决定「在对应设备播放（拿走链接）」还是「在服务端播放（本机内置播放器/投屏）」。
4. **观影记录（外部已看收藏）**：用户把在电影院或其他平台看过的影视记录下来并收藏，只在应用内展示；可通过 AI skill / MCP 添加，也可在界面手动增删改。
5. **影院模式**：播放电影前随机播放若干花絮或预告片，再进入正片；开关默认关闭。

安全优先级（由高到低，不可被下层开关绕过）：

1. **私密锁**：未解锁时，私密条目对除「锁定时仍在进行的播放/已签发流」之外的所有入口不可见、不可播、不可被 AI 获取。
2. **成人可见性**：`agent.include_adult` 默认 `false`，关闭时私密锁状态无关，AI 永远看不到成人条目（含观影记录中标记为成人的记录）；打开后仍受私密锁约束。
3. **AI 播放/串流/写入选开关**：`agent.playback.enabled`、`agent.stream.enabled`、`agent.watchlog.enabled` 以及 LAN 侧的 `allow_playback` / `allow_stream` / `allow_watchlog`，默认全关。

### 明确不做（v1）

- 不做磁盘静态加密：v1 只做访问控制（锁定时隐藏/拦截），**不宣称**拿到 DB/缓存/缩略图文件的人无法读取内容；威胁模型是「防止他人翻界面、防止 AI/局域网接口读到」，不是「防拿到磁盘的人」。
- 不允许局域网、MCP、远程 API 解锁；私密锁只能在本机 UI 解锁。
- 不自动识别/猜测成人内容（不按文件名、类型关键词自动打标）；由用户在来源/根目录/条目上显式标记。
- 公开仓不内置任何成人刮削站的默认地址、示例 NSFW 数据或适配器凭据。
- 不做服务端转码；MCP 串流链接只做直连播放（Range/seek 支持），目标设备需自行支持对应编码/封装。
- `source=emby` 条目不支持 `target=device`（避免泄露 Emby 地址/凭据）；只支持 `source=local`。
- 不做私密库的密码找回/云端恢复，也不提供锁定态 API 重置；忘记密码只能在系统上手动删除 `private.auth` 文件（见 4.5）。
- 观影记录只在应用内展示，不同步 Trakt、不写入 Emby/虚拟 Emby、不写 NFO、不参与本地库计数与口味画像（v1 隔离；后续可再议与本地已看合并）。
- 影院模式 v1 只使用本地/媒体来源中已有的预告片、花絮、额外片段文件及用户指定的附加文件夹；不做在线预告片下载/流播（TMDB 在线视频后续再评估）。
- 影院模式 v1 只用于「从片头开始播放的电影」；剧集/综艺不插播，续播（非从头开始）不插播。

## 2. 配置汇总与默认值

```yaml
private:
  enabled: false            # 启用私密媒体库功能（开启时引导设置密码）
  auto_lock_minutes: 10     # 无操作自动锁定；0 = 不自动锁定（设置页显著提示）
  hide_when_locked: true    # 锁定态隐藏所有入口（v1 固定 true，保留字段便于以后调整）

scrape:
  adult:
    enabled: false          # 成人刮削总开关：默认关闭，手动启用（需先确认 18+）
    provider: ""            # "" | "tmdb" | "metatube" | "custom"
    api_base: ""            # 元数据服务地址（metatube/custom 必填；http/https，可配置）
    api_key: ""             # 可选 Bearer token / 密钥（敏感，按现有密钥规则存储）
    providers: []           # metatube 限定站点列表（如 ["FANZA","MGS"]，空 = 全部）
    language: "zh-CN"
    sites: {}               # 直连站点驱动时的基址覆盖 {site_name: base_url}；公开仓不内置默认域名
    timeout_seconds: 15     # 单次刮削请求超时
    concurrency: 1          # 刮削并发（默认 1，限速）

agent:
  include_adult: false      # 成人条目是否允许对 AI 展示
  stream:
    enabled: false          # 允许 MCP 获取播放串流链接
    public_base_url: ""     # 对外可达地址，如 http://192.168.31.10:18096；空 = 仅本机/按请求 Host 推断
    ttl_minutes: 15         # AI 串流链接有效期（1–120，默认 15）
    bind_client_ip: false   # 是否把链接绑定到签发请求的来源 IP（进阶选项）
  watchlog:
    enabled: false          # 允许 AI/MCP 写入观影记录（读工具随只读能力默认可用）
  lan:
    allow_stream: false     # LAN 上的 AI 是否允许获取播放串流链接（默认 false）
    allow_watchlog: false   # LAN 上的 AI 是否允许写入观影记录（默认 false）

playback:
  cinema:
    enabled: false          # 影院模式：电影开始前随机播放花絮/预告片
    pre_roll_min: 1         # 正片前最少播放片段数（0–5）
    pre_roll_max: 2         # 正片前最多播放片段数（min ≤ max ≤ 5）
    sources: ["trailers", "featurettes"]  # 参与抽取的片段类型
    folder: ""              # 额外预告片/花絮文件夹（本地路径，可选）
    exclude_current: true   # 不播当前影片自己的花絮/额外片段（防剧透）；其预告片仍可播
    max_clip_minutes: 5     # 超过此时长的片段不参与抽取（0 = 不限制）
    no_repeat_recent: 20    # 最近播放过的片段数内不重复抽取
    include_adult: false    # 影院模式是否抽取成人片段（仅 scrape.adult.enabled=true 时可开启）
```

配置校验（`config.Validate()` + 设置页保存）：

- `private.auto_lock_minutes` 必须在 `0..1440`。
- `scrape.adult.enabled=true` 时 `provider` 必须为 `tmdb`、`metatube` 或 `custom`；`provider=metatube|custom` 时 `api_base` 必填且以 `http://`/`https://` 开头；`timeout_seconds` 1–60；`concurrency` 1–4；`sites` 的值若填写须为 `http://`/`https://` URL。
- `agent.stream.ttl_minutes` 必须在 `1..120`。
- `agent.stream.public_base_url` 若填写必须以 `http://`/`https://` 开头，保存时做可达性提示但不强制探测。
- `playback.cinema.pre_roll_min/max` 必须在 `0..5` 且 `min ≤ max`；`max_clip_minutes` 0 或正数；`sources` 取值仅限 `trailers` / `featurettes` / `extras`；`folder` 若填写须为已存在的本地目录；`playback.cinema.include_adult=true` 要求 `scrape.adult.enabled=true`（配置校验失败或自动降级为 false）。
- 公开仓代码/默认配置不出现任何成人站点域名。

## 3. 数据模型（schema v20）

在 PR #48 的 v19 基础上递增到 v20，全部为增量迁移：

```sql
ALTER TABLE items ADD COLUMN is_private INTEGER NOT NULL DEFAULT 0;
ALTER TABLE items ADD COLUMN is_adult INTEGER NOT NULL DEFAULT 0;

-- 来源/根目录级标记，扫描时继承到 items（可单条覆盖）
ALTER TABLE libraries ADD COLUMN adult INTEGER NOT NULL DEFAULT 0;
ALTER TABLE media_sources ADD COLUMN adult INTEGER NOT NULL DEFAULT 0;
-- scrape.roots 增加 per-root `adult: bool`

CREATE TABLE IF NOT EXISTS adult_meta (
  item_id INTEGER PRIMARY KEY,
  provider TEXT NOT NULL DEFAULT '',
  payload TEXT NOT NULL DEFAULT '{}',  -- 番号/演员/片商/系列等扩展字段 JSON
  updated_at INTEGER NOT NULL DEFAULT 0
);

-- 观影记录：与 items 表隔离，不参与本地库查询/计数/播放
CREATE TABLE IF NOT EXISTS external_watches (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  title TEXT NOT NULL,
  year INTEGER NOT NULL DEFAULT 0,
  kind TEXT NOT NULL DEFAULT 'movie',      -- movie | series | unknown
  tmdb_id INTEGER NOT NULL DEFAULT 0,
  watched_at TEXT NOT NULL DEFAULT '',     -- YYYY-MM-DD；空 = 未填写
  venue TEXT NOT NULL DEFAULT '',          -- 自由文本：影院名 / 平台名
  venue_kind TEXT NOT NULL DEFAULT '',     -- cinema | streaming | tv | other | ''
  rating REAL NOT NULL DEFAULT 0,          -- 个人评分 0–10，0 = 未评分
  favorite INTEGER NOT NULL DEFAULT 0,
  note TEXT NOT NULL DEFAULT '',
  poster_path TEXT NOT NULL DEFAULT '',
  backdrop_path TEXT NOT NULL DEFAULT '',
  overview TEXT NOT NULL DEFAULT '',
  is_adult INTEGER NOT NULL DEFAULT 0,
  match_state TEXT NOT NULL DEFAULT 'unmatched', -- matched | unmatched | manual
  created_at INTEGER NOT NULL DEFAULT 0,
  updated_at INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_external_watches_tmdb ON external_watches(tmdb_id);
CREATE INDEX IF NOT EXISTS idx_external_watches_watched_at ON external_watches(watched_at);

-- 影院模式片段库：扫描时不丢弃预告片/花絮，登记到这里
CREATE TABLE IF NOT EXISTS cinema_clips (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  item_id INTEGER NOT NULL DEFAULT 0,      -- 所属条目；0 = 独立片段文件夹
  source_id INTEGER NOT NULL DEFAULT 0,
  path TEXT NOT NULL DEFAULT '',
  clip_kind TEXT NOT NULL DEFAULT 'trailer', -- trailer | featurette | extra
  title TEXT NOT NULL DEFAULT '',
  duration_seconds INTEGER NOT NULL DEFAULT 0,
  is_private INTEGER NOT NULL DEFAULT 0,
  is_adult INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL DEFAULT 0,
  UNIQUE(source_id, path)
);
```

- 索引：`CREATE INDEX IF NOT EXISTS idx_items_flags ON items(is_private, is_adult)`；`CREATE INDEX IF NOT EXISTS idx_cinema_clips_kind ON cinema_clips(clip_kind, item_id)`。
- `Item` 结构体新增 `Private bool`、`Adult bool`（JSON `private` / `adult`，仅在可见上下文中出现）。
- 扫描时：来源/根目录 `adult=true` → 新条目 `is_adult=1`；已存在条目遵循「继承标记但保留手动覆盖」规则（实现上扫描只在新插入时写入来源级标记，重新扫描不覆盖已有条目的 `is_adult`/`is_private`）。
- 私密标记：用户在浏览/详情/多选中「设为私密」/「移出私密」；也可在设置中把整库/整来源标为私密（批量置位，不自动继承新增条目，v1 先只做条目级与显式批量）。
- 私密锁凭据不放在配置文件明文里：`private.auth`（与配置同目录，严格文件权限）存 `{version, algo:"argon2id", salt, params, hash, hello_enabled}`；Windows 下文件内容用 DPAPI(CurrentUser) 加密后落盘。若 DPAPI 不可用（非 Windows），退化为 0600 权限文件并文档说明。
- 本项用 `golang.org/x/crypto/argon2`（当前 go.sum 已有 x/crypto，需从 indirect 提升为直接依赖）。
- 影院片段：`cinema_clips` 不进入 `items`，不参与本地库列表/搜索/计数/口味画像/Trakt；`is_private`/`is_adult` 在登记时继承父条目，独立文件夹片段默认 0（可在 UI 标为成人/私密）。
- 观影记录与本地条目关联不做外键；展示时可按 `tmdb_id` / 标题+年份匹配本地条目给出「库内已有」提示，但不合并数据。

## 4. 私密媒体库

### 4.1 状态机

```
locked ──解锁成功(本机UI)──► unlocked ──手动上锁/超时/锁屏/daemon重启──► locked
```

- 进程启动默认 `locked`；daemon 重启、退出、崩溃后重新开始必为 `locked`。
- 解锁态只存在于本机进程内存中，不写入配置文件/DB，不通过任何网络接口传递。
- 解锁会话附带 `unlocked_at` 与空闲计时；任何对本机 UI 的受保护操作、鼠标/键盘活动刷新计时。
- 上锁触发：手动「立即上锁」、空闲超过 `auto_lock_minutes`、Windows 会话锁屏/切换用户（`WM_WTSSESSION_CHANGE` / `WTSRegisterSessionNotification`）、系统睡眠唤醒后、配置中关闭私密库、修改密码。

### 4.2 解锁方式（仅本机 UI）

- 入口唯一：设置 →「私密媒体库」（显示锁状态、解锁按钮、修改密码、自动锁定时间、立即上锁）。锁定态下媒体库/首页/搜索/导航不出现私密媒体的任何入口或卡片。
- **系统生物识别**：Windows Hello，经 `Windows.Security.Credentials.UI.UserConsentVerifier`：
  - 由有交互桌面的 UI 宿主（窗口/WebView2 宿主进程）调用，Go 侧封装 WinRT/COM 或由宿主 WebMessage 桥接返回结果；daemon 后台/服务态不直接弹窗。
  - 实现前先 `CheckAvailabilityAsync()`：`Available` 才显示「使用 Windows Hello」按钮；不可用（无 PIN/生物特征未设置、远程会话、服务态、非 Windows）只显示密码。需要用户在场的系统级验证，不能通过远程 SSH/局域网触发。
  - 设置页启用 Hello 时要求先验证一次并标记 `hello_enabled`。
- **密码**：
  - 首次启用私密库时设置密码（长度 ≥ 6，建议 8 位以上；不做复杂度强制）。Argon2id（time=1, memory=64MB, threads=4, keyLen=32），随机 16 字节盐。
  - 解锁失败限速：连续 5 次失败锁定 30 秒（内存计数，指数退避上限 5 分钟），并记录审计日志（不含密码）。
  - 接口：`GET /api/private/status`（仅返回 `{enabled, locked, hello_available, hello_enabled, auto_lock_minutes, last_activity}`）、`POST /api/private/unlock`（`{method:"password"|"hello", password?}`）、`POST /api/private/lock`、`POST /api/private/password`（修改密码需当前密码或已解锁）、`POST /api/private/hello`（启用/停用 Hello）。
  - 这些接口**只注册在本机回环 UI 路由**，不进入 `agentRoutes`，LAN 监听器 404；MCP 没有任何解锁工具。
  - 解锁成功返回的只是进程内状态（沿用现有 session cookie 鉴权），密码/生物识别结果不落盘、不进日志、不进 URL。

### 4.3 锁定态隐藏所有入口（过滤下沉到 Store）

**原则：默认排除私密条目，显式解锁态才放行。** 由 `pkg/scrape` 查询层统一执行，不留任何「handler 自己记得过滤」的路径：

- `scrape.Query` 增加 `IncludePrivate bool`（默认 false），在 `ListItems` 的 WHERE 里拼 `AND (items.is_private=0)`；同理覆盖 `Counts`、`GenreCounts`、`Continue`、`Libraries`、搜索、随机、收藏、合集、播放列表、进度/历史批量查询、`Search`、最近添加。
- 新增 Store 层辅助：`SetIncludePrivate(bool)` 只由本机 UI handler 在「已解锁」请求上下文中通过 query 参数/选项显式打开；daemon 侧其他调用方（agent、Emby 虚拟输出、Trakt、扫描导出）**一律不传 true**。
- 必须覆盖的面（实现时列成检查清单，逐项加测试）：
  - UI API：`/api/local/items`、`/api/local/search`、随机播放、首页货架（继续观看/最近/收藏/合集/类型/高分）、详情、播放列表、计数/类型统计/导航类型、搜索建议；
  - 播放历史/进度/口味画像（`/api/agent/taste`、`/api/agent/history`）；
  - 全部 AI Agent 接口 `/api/agent/*` 与 MCP：**v1 无论是否解锁都不返回、不可播私密条目**（`source=local` 的 id 命中私密条目按 `not_found` / `not_playable` 处理）；
  - 未来虚拟 Emby 输出：私密条目默认不进入任何 View；
  - Trakt 双向同步：私密条目不读取、不上报、不写 outbox；
  - NFO/海报写出：私密条目不写 NFO、不下载/不改写海报（已写出的旧侧车文件不主动删除）；
  - 日志、通知、托盘提示、错误信息：私密标题统一显示为「[私密]」或省略，不记录文件路径；
  - 串流：未解锁时私密条目不可签发新 token（`private_locked`）；对 AI/MCP 的私密条目访问仍一律按 `not_found` 处理。
  - 正在播放状态：本机 UI 播放条可按 4.4 显示正在播放的私密条目，但 **AI/MCP 的 `now_playing`/`/api/agent/now_playing` 在锁定时必须遮蔽私密条目**（不返回标题、id，只返回 `playing:true` 与 `private:true` 之类的占位信息）；影院模式预播阶段的 `upcoming` 若指向私密条目，对 AI 同样遮蔽。
  - 影院片段：私密条目的片段（`cinema_clips.is_private=1`）未解锁时不参与抽取，锁定态下也不会被加入新播放队列。
- 锁定态 UI 表现：除设置页的「私密媒体库」控制区外，无任何私密条目痕迹；已打开在详情页的私密条目在锁定时应退出该页面回到安全页面（前端监听 lock 状态事件或 403 响应）。
- 解锁态下：私密条目在库内正常展示，可带「私密」角标；成人且有私密标记时沿用成人展示规则。

### 4.4 锁定不影响正在播放的内容

锁定只改变「访问入口」，不打断已经开始的播放：

- 锁定时**不停止、不暂停、不关闭**正在播放的本地会话/投屏会话/独立播放器窗口，也不改变播放进度写入。
- 已在播放的队列（如剧集连播、播放列表、影院模式已开始的预告+正片队列）继续按原队列播放到结束；当前播放条目仍可在播放条显示标题、可暂停/继续/跳转/停止（播放控制不当作浏览入口）。
- 解锁态下已签发且正在被拉取的 Stream Bridge 链接（含 AI 串流链接）**继续有效到各自 TTL 或播放结束**，不因上锁立即切断；`private_locked` 只拦截新的签发。
- 播放结束后：`now_playing` 回到空闲；再次尝试播放/查看私密条目需要重新解锁（不能凭「刚播过」的会话绕过）。
- 若正在播放条目非私密，锁定不影响播放器对非私密内容的一切行为。

### 4.5 忘记密码

v1 不提供找回，也不提供锁定态 API 重置（`Reset()` 仅在解锁态允许；锁定态调用 `POST /api/private/reset` 返回 403 `private_locked`，避免未解锁即可清空凭据绕过锁）。

- 解锁态下设置页的「重置私密锁」清空 `private.auth` 中的密码/Hash 并停用 Windows Hello，随后重新设置密码；私密标记本身保留（重新设密码并解锁后即可看到）。
- 忘记密码时的恢复方式：在系统上手动删除配置目录下的 `private.auth` 文件，私密锁回到未启用/仅密码状态，重新设置密码即可。这是本地文件系统信任边界：能删除该文件的人也能直接读取 DB，本功能防的是界面/接口/AI 泄露，不是防拿到磁盘的人；文档与设置页需如实告知。

## 5. 成人内容刮削

### 5.1 标记方式

- 来源/根目录上可勾选「成人内容库」（`media_sources.adult`、`scrape.roots[].adult`）；扫描新条目继承 `is_adult=1`。用户也可在条目详情批量「设为成人」。不提供自动识别。
- 成人刮削只处理 `is_adult=1` 的条目；非成人条目永远不会发送给成人刮削器，成人条目在成人刮削失败/未启用时**也不回退到普通 TMDB**（避免把成人标题/路径泄漏给普通源；除非用户把该条目取消成人标记）。

### 5.2 启用流程与刮削器

- `scrape.adult.enabled` 默认 `false`；设置页打开时弹出 18+ 确认与免责声明（「刮削内容来自你配置的第三方地址，请遵守当地法律与来源条款」），确认后写入配置。关闭立即生效。

#### 5.2.1 开源实现参考（架构与规则来源）

成人站点刮削不闭门造车，番号识别、字段映射、多站点回退与 NFO 约定参考 GitHub 上成熟的开源项目（只参考协议/规则/字段映射，**不直接复制代码**；若引入第三方库/脚本先核对许可证兼容性）：

| 项目 | 语言 | 可借鉴点 |
|---|---|---|
| [metatube-community/metatube-sdk-go](https://github.com/metatube-community/metatube-sdk-go) | Go | 元数据服务 HTTP API 模式：`GET /v1/movies/search?q=`、`GET /v1/movies/{provider}/{id}`（`lazy` 控制实时抓取/缓存），多 provider（FANZA/MGS/FC2 等）、Bearer token、provider 过滤；与 MeowFlix 同为 Go，最适合作为首选集成方式 |
| [mvdctop/Movie_Data_Capture](https://github.com/mvdctop/Movie_Data_Capture)（MDC） | Python | `scrapinglib`「每站一 parser + 多站优先级回退」、`number_parser` 番号提取、Kodi `<movie>` NFO 与 poster/fanart/extrafanart/.actors 产物约定 |
| [sqzw-x/mdcx](https://github.com/sqzw-x/mdcx)（MDCx） | JS/Electron | JSON v2 配置、可插拔站点刮削脚本、字段级映射与命名模板、NFO 字段读取/锁定 |
| [Yuukiy/JavSP](https://github.com/Yuukiy/JavSP) | Python | 多站点聚合与字段归一化（title/originaltitle/outline/actors/director/studio/series/tag/rating/premiered/uniqueid）、NFO 写出规则、同名 `.nfo`/海报 sidecar |
| [JavScraper/Emby.Plugins.JavScraper](https://github.com/JavScraper/Emby.Plugins.JavScraper) | C# | Emby/Jellyfin 侧多站点 MetadataProvider 的字段映射与站点驱动组织方式 |
| [slive777/OpenAver](https://github.com/slive777/OpenAver) | 桌面应用 | Metatube 联邦/兼容服务 + REST API 的集成形态（可作 custom 服务端参考） |
| [metatube-community/jellyfin-plugin-metatube](https://github.com/metatube-community/jellyfin-plugin-metatube) | C# | 客户端如何消费 Metatube 服务（搜索/详情/Provider ID `{provider}#{id}` 存储），可参考响应字段映射 |

#### 5.2.2 刮削器接口

```go
type AdultScraper interface {
    Name() string
    // 按条目的标题/路径/番号提示搜索候选项
    Search(ctx context.Context, q AdultQuery) ([]AdultCandidate, error)
    // 取详情（标题、简介、演员、片商、系列、封面/背景图、日期、时长、番号等）
    Detail(ctx context.Context, id string) (AdultDetail, error)
}
```

`AdultDetail` 字段对齐开源项目通用集合：`num`（番号）、`title`、`original_title`、`outline`、`actors[]`、`director`、`studio/maker`、`label`、`publisher`、`series`、`tags[]`、`release_date`、`runtime`、`rating`、`cover`、`fanart`、`trailer`、`uniqueids`（`num` / `provider#id`）、`provider`、`source_url`（仅内部记录，不展示给 AI/不写日志）。

#### 5.2.3 Provider 实现（v1）

- **`provider: "metatube"`（推荐主路径）**：集成 Metatube 兼容元数据服务（用户自建 `metatube-server` 或提供兼容 REST 的服务，地址写在 `api_base`，可配 `api_key` Bearer token、`providers` 站点过滤、`language`）。
  - 流程：本地从文件名/路径解析番号 hint → `GET {api_base}/v1/movies/search?q=<番号/标题>` → 按 provider 过滤/匹配度选候选项 → `GET {api_base}/v1/movies/{provider}/{id}` 取详情（带短 TTL 缓存与并发限速，`lazy=false` 优先命中服务端缓存）→ 字段映射写入 `adult_meta.payload` 与 `items` 通用字段（Title/Overview/Poster/Backdrop/Year/Rating）。
  - 真正访问成人站点的逻辑在元数据服务侧（站点结构变更由上游维护），MeowFlix 不直接抓站、不捆绑二进制；文档提供部署指引链接。需要服务端有可访问目标站点的网络（必要时代理/海外出口）。
  - 失败/超时按 `timeout_seconds` 处理并记录失败状态，不无限重试；不把请求头/令牌写入日志。
- **`provider: "tmdb"`**：复用现有 TMDB 客户端，匹配成人内容时带 `include_adult=true`；只补齐标题/简介/图片等基础字段，不依赖硬编码站点，作为无专门服务时的基础兜底（但成人条目不会从成人 provider 回退到普通 TMDB，见 5.1）。
- **`provider: "custom"`**：通用可配置元数据服务适配器——用户填写 `api_base`（+可选 `api_key`）和字段映射模板（JSON：请求方法/路径、查询参数、响应字段路径，兼容 MDCx/OpenAver/JavSP 风格 JSON 落点），把常见开源元数据服务统一映射到 `AdultDetail`。公开仓只给占位模板与字段说明，不含真实站点域名、不含 NSFW 样例数据。
- **直连站点驱动（接口预留，v1 不默认实现）**：`SiteScraper` 按 MDC `scrapinglib` / JavSP 的「每站一 parser + 优先级回退」组织，站点名（如 javbus/javdb/jav321/fc2/dmm/fanza/mgstage）仅作插件标识，**基址全部来自 `scrape.adult.sites` 配置覆盖**，公开仓不写死默认域名；后续按需先实现 1–2 个稳定站点并保留开关。

#### 5.2.4 番号识别与 NFO 约定

- `pkg/scrape/adult_number.go`：参考 MDC `number_parser.py` / JavSP 的提取规则，从文件名/目录名解析番号 hint（`ABC-123`、`ABCD-12345`、`FC2-PPV-xxxxxx`、数字后缀变体、中文/英文修饰等）；解析结果作为搜索主键，原始文件名作辅助匹配；只内置通用格式正则，不含站点内容。
- NFO 字段参考 MDC/JavSP 的 Kodi `<movie>` 约定：`<title>/<originaltitle>/<sorttitle>`、`<plot>/<outline>`、`<runtime>`、`<actor>`、`<director>`、`<maker>`、`<label>`、`<publisher>`、`<set><name>`（系列）、`<num>`、`<uniqueid type="num">`、`<premiered>`、`<tag>/<genre>`、`<rating>`、`<trailer>`；图片命名 `poster.*` / `fanart.*` / `thumb.*` + 同名 `.nfo` sidecar（规则与现有扫描器一致）。
- NFO 写出仅在 `scrape.write_nfo=true` 且条目不是私密时执行；`adult_meta` 的扩展字段（provider id、source_url 等）不写入 NFO；读取已有 NFO 继续走 `ReuseNFO`，精确同名 NFO 优先。

#### 5.2.5 限速、容错与其他

- 限速与容错：成人刮削默认并发 1（`concurrency` 1–4）、单请求超时 `timeout_seconds`（默认 15s）、失败记录状态不无限重试；`api_key` 按现有敏感字段规则掩码返回，不进日志/错误详情。
- 图片：走现有图片代理/缓存；缓存目录与普通图片隔离（如 `cache/adult/`），锁定态下私密图片同样不返回。
- 未启用 `scrape.adult.enabled` 时，扫描跳过带 `is_adult` 条目的成人刮削（仅做文件索引与本地 NFO 读取）；设置页给出「有 N 条成人条目未刮削」提示。此时通过本机 UI 手动触发成人刮削的接口（`POST /api/local/adult-scrape`，仅本机回环 session 可用）返回 `adult_scraper_disabled`（403）。

### 5.3 对 AI 的可见性

- `agent.include_adult` 默认 `false`：所有 `/api/agent/*`、MCP 工具、`meowflix lib` 的结果/计数/口味画像/历史一律排除成人条目（与私密锁同理下沉到查询条件：`AND items.is_adult=0`）；观影记录中 `is_adult=1` 的记录同样排除（见 7.4）；AI 串流/播放对成人条目返回 `not_found`。
- 打开后：成人条目在 AI 结果中正常出现（`adult: true` 字段标注），但私密锁仍然有效（见 4.3，v1 私密条目对 AI 始终不可见）。
- 成人可见性不因解锁、不因 LAN/本机而默认放宽；只在配置显式开启时生效，热重载即时生效。

## 6. MCP 播放串流链接

### 6.1 语义

现有 `play_item` 只能在服务端播放（本机内置播放器/投屏）。新增 `target` 参数：

| `target` | 行为 |
|---|---|
| `server`（默认，保持兼容） | 现有行为：本机内置播放器或投屏路径开始播放，返回 `now_playing` |
| `device` | 不启动服务端播放；返回单条目直连播放描述（含签名串流 URL、字幕 URL、过期时间），由 AI 交给目标设备播放器 |

- 新增 MCP 工具 `list_play_targets`：返回 `server` 是否可用（`agent.playback.enabled`）、`device` 是否可用（`agent.stream.enabled`）、`public_base_url` 是否已配置、以及说明「device 返回的是给自己交给目标设备打开的直连 URL；若目标设备与 MeowFlix 不在同一可达网络，需要配置 public_base_url」。
- `play_item` 参数：`source`、`id`、`target`（`server|device`，默认 `server`）、`from_start`、`replace`（仅 `target=server` 生效）。`target=device` 时仅支持 `source=local`，否则 `bad_request` 并说明仅支持 local。
- `device` 返回示例：

```json
{
  "target": "device",
  "item": {"source": "local", "id": "1234", "title": "……", "kind": "movie"},
  "stream_url": "http://192.168.31.10:18096/api/agent/stream/<token>",
  "subtitles": [
    {"url": "http://192.168.31.10:18096/api/agent/stream/<subt-token>", "language": "zh", "label": "简体中文", "format": "srt"}
  ],
  "expires_at": "2026-12-21T10:15:00Z",
  "direct_play": true,
  "reachable_from": "lan"
}
```

- CLI：`meowflix lib play --source local --id <id> --target device` 输出同结构 JSON。
- 对应 HTTP：`POST /api/agent/stream`（与 `POST /api/agent/play` 同批挂载，LAN 监听器同样可用），请求 `{source, id}`，返回上述结构。

### 6.2 链接生成与可达性

- URL 基址解析顺序：
  1. `agent.stream.public_base_url` 非空 → 总是用它（标识 `reachable_from: "configured"`）；
  2. 请求经 LAN 监听器到达 → 用该请求的 scheme + Host（标识 `reachable_from: "lan"`）；
  3. 其余（本机回环）→ `http://127.0.0.1:<ui-port>`（标识 `reachable_from: "local_only"`）。
- 设置页在 `local_only` 时明确提示「此链接只能在本机打开；要给电视/手机等设备播放，请填写对外地址」。
- `public_base_url` 只做地址拼接，不发起请求；后台不代理、不暴露来源地址。
- Token 复用现有 `pkg/source/bridge.go` 的 HMAC-SHA256 机制并扩展 payload：`{v:2, s:source_id, p:path|item_ref, exp, purpose:"agent-stream", item:item_id, ip?(可选), subt?:bool}`；本地文件来源也走同一签发/校验与 Range 代理（统一从 `resolver` 得到的可读句柄取流，不暴露真实路径与来源凭据）。
- TTL = `agent.stream.ttl_minutes`（默认 15，最大 120）；支持 `Range`/`HEAD`/`206`（沿用现有 Stream Bridge 行为，播放器拖动进度需要）；过期返回 403 且不泄露内部信息。
- 字幕：v1 只返回已扫描到的同目录外挂字幕（与现有外挂字幕扫描结果一致），每份字幕单独签发短 TTL URL；内封字幕 v1 不提供（文档写明目标设备需自行处理内封字幕）。

### 6.3 权限门控矩阵

| 条件 | 本机 MCP/CLI | LAN MCP/CLI |
|---|---|---|
| `agent.playback.enabled` | `target=server` 必需 | 必需 |
| `agent.lan.allow_playback` | 不适用 | `target=server` 必需（现有规则） |
| `agent.stream.enabled` | `target=device` 必需 | 必需 |
| `agent.lan.allow_stream` | 不适用 | `target=device` 必需 |
| 私密条目 | 未解锁 → `private_locked`；v1 对 AI 始终不可见（即使解锁） | 同左 |
| 成人条目 | `agent.include_adult=false` → 等同不存在（`not_found`）；`true` 才可播/签发 | 同左 |

- `target=server` 时保留现有全部规则（`playback_busy`、`replace`、`nothing_playing` 等）。
- `target=device` 不创建服务端播放会话：`now_playing` 不变、不计入 `playback_busy`、`playback_control` 不可控制它；`replace` 对它无效。

### 6.4 安全与审计

- 串流 URL 是 bearer 能力：拿到链接的人可在 TTL 内读取该条目。缓解：默认 15 分钟短 TTL、单条目、可配置绑定来源 IP（`bind_client_ip=true` 时 token 绑定签发请求来源 IP，换 IP 403）、不与 launch key/session cookie 混用、设置页「吊销全部 AI 串流链接」（内存维护 token 版本号/黑名单，递增即全部失效）、daemon 重启后旧 token 失效（签名密钥不持久化或轮换）。
- 日志：记录 item_id、签发时间、来源（本机/LAN）、TTL、是否私密/成人，不记录 token 与完整 URL；不记录目标设备信息。
- 响应不含文件路径、来源地址/凭据、图片 URL。
- `target=device` 请求也受现有 `guard`（本机）或 LAN 中间件（token/Origin/限速）保护。

## 7. 观影记录（外部已看收藏）

### 7.1 定位

- 记录用户「在电影院或其他平台看过」的影视，作为个人观影档案/收藏，**只在应用内展示**：不要求有本地文件，不可播放；不写 NFO、不同步 Trakt、不进入 Emby/虚拟 Emby、不计入本地库数量/搜索/口味画像（v1 完全隔离在 `external_watches` 表）。
- 面向场景：在电影院看完一部片、在 Netflix/爱奇艺/电视上看过一部旧片，想让 MeowFlix 记住「看过 + 收藏 + 观影地点/日期/评分/备注」，并希望直接对 AI 说一句就记下来。

### 7.2 字段与规则

- 必填：`title`。可选：`year`、`kind`（movie/series/unknown，默认 movie）、`tmdb_id`、`watched_at`（YYYY-MM-DD；未填时 UI 默认写入当天、AI 添加时未给日期可留空或由 AI 询问用户，不强制当天）、`venue`（自由文本，如「万达影城」「Netflix」）、`venue_kind`（cinema / streaming / tv / other）、`rating`（0–10，0=未评分）、`favorite`、`note`、`is_adult`。
- 去重：添加时若存在相同 `tmdb_id`（非 0）或相同 `title`+`year`（year 为 0 时仅比 title）且 `watched_at` 相同（或都为空）的记录，不新建，返回已有记录并标记 `duplicate: true`；允许重复观看同一部片但需不同的 `watched_at` 或用户显式传 `force: true`。
- TMDB 元数据补齐（可选）：若填了 `tmdb_id` 或标题+年份能唯一匹配 TMDB，补齐 `poster_path`/`backdrop_path`/`overview`/`year`/`kind`，标记 `match_state=matched`；未匹配或网络失败仍保存基础记录（`unmatched`），不阻塞添加。查询走现有 `scrape.tmdb` 配置与代理，失败/未配置时不发起请求。成人记录不自动走普通 TMDB（`is_adult=true` 时不补齐，除非用户显式提供 tmdb_id）。
- 与本地库关系：只在展示层按 `tmdb_id` 或（标题+年份）匹配本地条目给出「库内已有」徽标与跳转，不合并、不互相改写。
- 隐私与锁：观影记录是用户手动录入的文本记录，不受私密媒体锁限制；但 `is_adult=1` 的记录遵守 `agent.include_adult=false` 不对 AI 展示（UI 正常展示，并带成人标识）。

### 7.3 展示与 UI

- 导航新增「观影记录」页面（本地库/媒体库之外独立入口，仅应用内）：卡片/列表展示标题、年份、海报（若有）、观看日期、地点/平台、个人评分、收藏星标；支持按标题搜索、按 `favorite`/`venue_kind`/`watched_at` 范围/年份筛选与排序（最近观看、评分、添加时间）。
- 手动操作：新增/编辑/删除记录；标收藏/取消收藏；选择日期、地点类型（可自定义文本）、评分、备注、是否成人。
- 可选统计条：今年已记录 N 部、其中影院 M 部（仅本地计算，简单展示）。
- 不提供「一键导入历史」等额外来源；不自动从本地播放历史生成观影记录（避免混淆）。

### 7.4 AI Skill / MCP 添加

- 新增 MCP 工具（本机 stdio 与 LAN streamable HTTP 共用）：

| 工具 | 读/写 | 权限 | 说明 |
|---|---|---|---|
| `add_external_watch` | 写 | `agent.watchlog.enabled`（LAN 还需 `allow_watchlog`） | 添加一条观影记录；参数：`title`（必填）、`year?`、`kind?`、`tmdb_id?`、`watched_at?`、`venue?`、`venue_kind?`、`rating?`、`favorite?`、`note?`、`is_adult?`、`force?`；返回记录（含 `duplicate` 标记） |
| `list_external_watches` | 读 | 只读默认可用 | 筛选查询（`query?`、`year?`、`venue_kind?`、`favorite?`、`from?`、`to?`、`limit`、`offset`） |
| `update_external_watch` | 写 | 同上 | 按 `id` 更新字段（收藏、评分、日期、地点、备注、标题等） |
| `remove_external_watch` | 写 | 同上 | 按 `id` 删除 |

- 对应 HTTP：`GET /api/agent/external-watches`、`POST /api/agent/external-watches`、`PATCH /api/agent/external-watches/{id}`、`DELETE /api/agent/external-watches/{id}`；本机 UI 使用独立的 `/api/external-watches*` 路由（同样支持增删改查，供设置/观影记录页使用）。
- CLI：`meowflix lib watch list|add|update|remove`（参数与 MCP 同名同义，`--json` 默认）。
- 写入开关关闭时写工具返回 `watchlog_disabled`（403），提示可在设置 →「AI 接入」开启；读工具不受影响。应用内 UI 的 `/api/external-watches*` 属于用户手动操作，不受 `agent.watchlog.enabled` 限制（该开关只约束 AI/MCP）。`agent.include_adult=false` 时：AI 读工具（列表/详情）排除成人记录；AI 写入成人记录仍允许，响应返回创建结果（含 `id`、`duplicate` 等），但后续列表/查询不再返回该记录，与媒体库可见性规则一致。
- AI Skill：更新 `internal/agentskills/SKILL.md`（中文/英文）增加「观影记录」章节：当用户说「我在电影院/某平台看了《X》」「帮我记一下看过的片子」「把 X 加到收藏」时，调用 `add_external_watch`；用户未说年份/日期/地点不要编造，可留空或先询问；删除/修改需先确认具体记录 id；当写开关关闭时告知用户开启路径（与现有 `playback_disabled` 话术一致）。
- 日志：记录添加/更新的记录 id 与来源（UI/AI），不记录整个备注正文。

## 8. 影院模式

### 8.1 行为定义

- 开启 `playback.cinema.enabled` 后，从片头开始播放一部电影（`KindMovie`）时，正片前随机播放 `pre_roll_min..pre_roll_max` 个片段（预告片/花絮/额外片段），随后自动进入正片。
- 仅限电影且 `from_start=true` / 新开始播放；续播（从进度继续）不插播；剧集、综艺、本地非电影条目不插播。
- 播放中 OSD 显示「预告/花絮 1/2」标记与「跳过」按钮（键盘快捷键/遥控确认）；点击「跳过」立即切入正片（跳到队列中正片条目）；片段自然播完自动进入下一个片段或正片。
- 片段数按 `[min, max]` 随机取整数；可用片段不足时取实际可用数量；没有任何可用片段时直接播放正片（不报错、不延迟）。
- 不打断已播放内容：影院模式只在开始时决定队列，中途打开/关闭开关不影响当前播放；锁定不影响已开始的预告+正片队列（符合 4.4）。
- v1 仅内置播放器（media_kit/独立播放窗口，`LocalPlay`/`PlaybackSession` 内置播放路径）支持；外部 mpv/VLC 与 Emby 投屏路径不支持（不会自动插播）。

### 8.2 片段来源与扫描

- 扫描器当前把 `trailers`/`extras`/`featurettes`/`behind the scenes` 目录与 `*-trailer`/`*-featurette` 文件名当作跳过项；改为**识别并登记**到 `cinema_clips`（不进入 `items`，不影响普通匹配/计数）：
  - `clip_kind` 判定：目录/文件名含 `trailer` → `trailer`；含 `featurette` / `behind the scenes` / `花絮` → `featurette`；其余 `extras/extra` → `extra`；
  - `item_id` 关联：同目录或其旁 `extras` 目录中的片段关联该条目；无法关联的（独立预告片目录、根目录散放）`item_id=0`；
  - `title` 取片段文件名清理后的名称；`duration_seconds` 扫描时尝试用 ffprobe 轻量探测（失败留 0，不阻塞扫描）；
  - 远程来源（WebDAV/SMB/OpenList）中的片段同样登记，播放走统一 Stream Bridge；`source_id` 记录来源；
  - 已有扫描的增量/重命名逻辑复用；删除源文件后的片段在重扫时移除；`cinema_clips` 不写 NFO/Trakt。
- 额外片段文件夹：`playback.cinema.folder` 非空时，扫描把该本地文件夹（递归）中的视频文件登记为 `item_id=0` 的片段；`clip_kind` 由文件名推断（默认 `extra`）。设置页提供目录选择器。
- 片段管理：设置 →「播放 → 影院模式」提供片段池列表（标题/类型/所属条目/时长），支持删除与对独立片段标记成人/私密；v1 不提供独立片段播放页。
- 片段预览池过滤：
  - 只取 `sources` 包含的 `clip_kind`；
  - 仅取时长 ≤ `max_clip_minutes`（`duration_seconds=0` 未知时允许）；
  - 私密：`is_private=1` 且当前未解锁 → 排除；当前已解锁 → 允许（锁定后已开始队列继续，见 4.4）；
  - 成人：由独立开关 `playback.cinema.include_adult` 控制（默认 `false`，仅当 `scrape.adult.enabled=true` 时可开启；不使用 `agent.include_adult`，后者只约束 AI 接口）；关闭时 `is_adult=1` 的片段不参与抽取。
  - `exclude_current=true` 时排除 `item_id=当前电影` 的 `featurette`/`extra`（防剧透），保留该电影自己的 `trailer`；`exclude_current=false` 时全部允许。
  - 最近 `no_repeat_recent` 个已播片段 id 不重复抽取（历史存 `settings` 表 `cinema_recent`，重启后保留；池子不足时允许重复最旧的）。
- 随机：使用加密随机或 math/rand 均匀抽取不重复的 K 个片段，顺序打乱。

### 8.3 与现有播放功能的交互

- 播放队列：构建合成队列 `[片段1..片段K, 正片]`，通过现有本地播放管线播放；`LocalPlay`/`PlaybackSession` 需支持队列内的「片段」标记与跳过命令。
- `now_playing`：预告/花絮阶段返回 `{playing:true, phase:"preroll", clip:{title, kind, index, total}, upcoming:{source,id,title,kind}}`；进入正片后恢复现有结构（不含 phase 或 `phase:"feature"`）。AI 的 `playback_control` 仍对当前实际在播条目生效（暂停/继续/停止/seek 只影响当前片段）；v1 不通过 MCP 控制跳过预告（跳过仅本机 UI）。
- 进度与历史：片段播放不写 `play_history`、不更新正片进度、不触发「已看」、不写 Trakt；跳过/播完后正片按现有进度逻辑开始（从 0 开始）。
- 跳过片头片尾（`playback.skip`）：只对正片生效，片段不套用 `skip_markers`。
- 字幕：片段按自身外挂/内封字幕正常加载（同现有规则），沿用现有字幕样式偏好。
- 错误处理：某片段无法打开（文件丢失/解码失败）时自动跳到下一个片段或正片，不让播放失败；日志记录 clip id。
- 设置与快捷入口：设置 →「播放」新增影院模式分组（开关、片段数量范围、片段类型、附加文件夹、防剧透、时长上限、成人片段开关）；内置播放器 OSD 提供本次播放的「影院模式」快捷开关（临时覆盖全局，不落盘）。

## 9. 错误码补充

| 场景 | code | HTTP | CLI 退出码 |
|---|---|---|---|
| 私密库锁定 / 未解锁访问私密资源 | `private_locked` | 403 | 3 |
| 解锁失败 / 失败次数过多 | `unlock_failed` / `rate_limited` | 401 / 429 | 3 |
| 成人刮削未启用 | `adult_scraper_disabled` | 403 | 3 |
| AI 串流开关关闭 | `stream_disabled` | 403 | 3 |
| `target=device` 但源为 emby | `bad_request`（说明仅支持 local） | 400 | 1 |
| 观影记录写入开关关闭（含 LAN 未开 allow_watchlog） | `watchlog_disabled` | 403 | 3 |
| 观影记录不存在 / id 非法 | `not_found` / `bad_request` | 404 / 400 | 1 |
| 观影记录参数非法（title 为空、rating 越界、日期格式错误等） | `bad_request` | 400 | 1 |

`private_locked` 仅用于本机 UI/本地接口场景（如未解锁时由 UI 触发私密条目的播放或签发流），不透露条目是否存在；对 AI/MCP 的私密条目访问一律按 `not_found` 处理。`adult_scraper_disabled` 用于本机 UI 手动触发成人刮削的接口（见 5.2.5）。

## 10. 实现落点

| 位置 | 职责 |
|---|---|
| `pkg/scrape/store.go` / `model.go` | schema v20 迁移（items 标记、external_watches、cinema_clips、adult_meta）；`Query.IncludePrivate/ExcludeAdult`；所有查询加过滤；`SetPrivate/SetAdult` 批量操作 |
| `pkg/scrape/adult.go` | `AdultScraper` 接口、`AdultDetail` 归一化字段、并发/限速、`adult_meta` 写入 |
| `pkg/scrape/adult_metatube.go`（新增） | Metatube 兼容元数据服务客户端（search/detail、Bearer token、provider 过滤、TTL 缓存、失败状态） |
| `pkg/scrape/adult_number.go`（新增） | 番号提取（参考 MDC/JavSP 通用格式规则） |
| `pkg/scrape/adult_template.go`（新增） | `custom` 自定义元数据服务模板映射（MDCx/OpenAver/JavSP 风格 JSON 落点） |
| `pkg/scrape/adult_tmdb.go`（新增） | TMDB 成人模式（`include_adult=true` 基础字段补齐） |
| `pkg/scrape/scan.go` / `parse.go` | 收集而非跳过 trailers/extras/featurettes 片段，写入 `cinema_clips`；独立片段文件夹扫描 |
| `pkg/scrape/watchlog.go`（新增） | 观影记录 CRUD、去重、筛选排序、与本地条目 tmdb 匹配辅助 |
| `internal/config/config.go` | `PrivateConfig`、`ScrapeAdultConfig`、`AgentStreamConfig`、`AgentWatchlogConfig`、`AgentConfig.IncludeAdult`、`PlaybackCinemaConfig`；默认值与 `Validate()`；`putConfig` 分支 |
| `internal/private`（新增） | 密码 Argon2id 哈希与校验、DPAPI 加密的 `private.auth` 读写、解锁会话状态机、自动锁定计时、失败限速、Hello 可用性结果接入 |
| `internal/winhello`（新增，Windows 构建标签） | 封装 `UserConsentVerifier` / WinRT 调用（非 Windows 返回不可用） |
| `internal/ui/private.go`（新增） | `/api/private/*` 本机回环路由；锁定态隐藏状态广播；设置页配置接口；`POST /api/local/adult-scrape` 手动触发成人刮削 |
| `internal/ui/agent.go` / `internal/agent` | `POST /api/agent/stream`、`play_item target=device`、`list_play_targets` 形状；观影记录 agent 端点与参数校验；私密/成人过滤；错误码 |
| `internal/ui/external_watches.go`（新增） | 本机 UI 的 `/api/external-watches*` 增删改查（不受 watchlog 开关约束） |
| `internal/mcp/tools.go` | 工具参数/描述更新（`target`、`list_play_targets`、`add/list/update/remove_external_watch`） |
| `internal/agentskills/SKILL.md` | 更新 AI Skill：新增观影记录添加/查询/修改话术与权限提示 |
| `internal/app` / `internal/daemon` | 解锁状态与当前播放会话的衔接（锁不打断播放）；流 token 签发（含 local 文件与字幕）、吊销、TTL；配置热重载触发上锁/关开关；观影记录后端；影院模式片段抽取与预播队列构建；最近播放记录 |
| `internal/player` / 内置播放器 | 支持带片段标记的预播队列与「跳过」命令；OSD 预告计数/跳过按钮；`now_playing` 的 `phase` |
| `cmd/meowflix` | `meowflix lib watch list|add|update|remove`；`play --target device` |
| `internal/ui/web` / `app/lib` | 设置页「私密媒体库」「成人刮削」「AI 接入」串流/观影记录配置、影院模式分组；导航「观影记录」页及增删改弹窗；锁定时各页面过滤与退出私密详情页 |
| `internal/i18n` | 新增文案键（中英） |

## 11. 测试与验收

1. 默认配置下 `private.enabled=false`、`scrape.adult.enabled=false`、`agent.stream.enabled=false`、`agent.watchlog.enabled=false`、`agent.include_adult=false`、`playback.cinema.enabled=false`，行为与现版本完全一致。
2. 设为私密的条目在未解锁时：不出现在首页/搜索/随机/计数/类型统计/继续观看/收藏/播放列表；`/api/agent/*` 与 MCP 查询不到、详情返回 `not_found`、播放/签发串流返回拒绝；不写 NFO、不读写 Trakt、日志中不出现标题。
3. 锁定态除设置页控制区外无任何私密入口；解锁后私密条目可正常浏览与播放；再次上锁后重新隐藏。
4. 解锁接口只在回环路由；LAN 监听器访问 `/api/private/*` 为 404；MCP 工具列表无解锁工具；连续失败解锁触发限速。
5. 自动锁定：达到 `auto_lock_minutes` 无操作后自动上锁；手动上锁立即生效；Windows 锁屏触发上锁；`auto_lock_minutes=0` 不自动锁。
6. **锁定不打断播放**：私密/普通条目播放中触发上锁，播放继续、进度继续保存、播放控制可用、已签发的串流链接在 TTL 内仍可拉取；停止后再次访问需解锁；新的私密串流签发被拒绝。非私密队列连播不受影响。锁定期间 `/api/agent/now_playing` 不返回私密条目的标题/id（仅占位信息）。
7. 成人标记来源扫描后 `is_adult=1`；`scrape.adult.enabled=false` 时不调用成人刮削器且不回退普通 TMDB；启用后只处理成人条目；`provider=metatube` 用 httptest 模拟服务验证 search/detail/lazy 参数、Bearer 头、provider 过滤、超时与缓存，映射到 `AdultDetail` 与 NFO；`provider=custom` 按配置地址/字段映射写入元数据；番号解析覆盖标准番号/FC2-PPV/变体；`api_key` 不出现在响应/日志中。
8. `agent.include_adult=false` 时 AI 接口/MCP 均不包含成人条目（含计数与口味画像）；打开后可见；私密锁始终优先。
9. `play_item target=device` 返回带签名 URL 的描述，URL 可被 HTTP 客户端 `GET`（支持 `Range`、`HEAD`），过期后 403；重新签发新链接；`list_play_targets` 正确反映各开关状态。
10. 可达性：配置 `public_base_url` 时链接使用该地址（`reachable_from=configured`）；LAN 请求无 public_base_url 时使用请求 Host；本机回环无配置时返回 127.0.0.1 并标注 `local_only`。
11. LAN 侧 `allow_stream=false` 时 `target=device` 返回 `stream_disabled`；`allow_playback`/`allow_stream` 互相独立。
12. `target=device` 不改变 `now_playing`、不阻塞其他播放；`source=emby` 的 `target=device` 返回 `bad_request`。
13. 「吊销全部 AI 串流链接」后旧链接立即失效。
14. 观影记录：UI 与 MCP/CLI 均可添加/查询/修改/删除；重复添加去重返回 `duplicate:true`，不同 `watched_at` 或 `force:true` 可重复记录；TMDB 匹配成功补齐海报/简介，失败仍保存 `unmatched`；不进入本地库列表/计数/口味画像/播放历史/Trakt/NFO；`agent.watchlog.enabled=false` 时写工具返回 `watchlog_disabled` 且读工具正常；LAN 需 `allow_watchlog`；`agent.include_adult=false` 时成人观影记录不出现在 AI 列表；AI Skill 文案覆盖添加场景。
15. 影院模式：默认关闭时不产生任何片段队列；开启后从片头播放电影随机插入 1–2 个片段后自动进入正片，OSD 显示计数与「跳过」，点击跳过直接进正片；片段池为空时直接播正片；续播/剧集不插播；`exclude_current=true` 不播当前电影的花絮；`max_clip_minutes`、`no_repeat_recent`、片段类型 `sources`、`include_adult` 开关生效；片段不写播放历史/不标记已看/不触发 skip 标记；私密/成人片段按规则排除；片段打开失败自动跳过；外部播放器与 Emby 投屏路径不插播。
16. `go build ./...`、`go test ./...` 通过；Windows 下实际验证一次 Windows Hello 解锁与密码解锁（Hello 不可用环境只测密码路径）；设置页截图/交互检查。

## 12. 风险与取舍

- **威胁模型有限**：不做静态加密，SQLite、缩略图缓存、磁盘文件仍可被能访问本机文件的用户直接读取；私密锁防的是界面/接口/AI 泄露，不是防取证。文档与设置页需如实说明。
- **Windows Hello 依赖交互桌面**：服务态/远程/无 PIN 环境不可用，密码必须始终可用；Hello 实现依赖 WinRT/COM，需要在 Windows 10 1903+ 实测，封装失败时自动降级为仅密码。
- **忘记密码**：本机重置等于本机信任，不能作为远端能力；v1 不做密保/恢复码。
- **AI 可见性过滤遗漏风险**：靠 Store 层默认排除 + 遍历所有入口的测试兜底；新增查询路径必须默认带排除条件，评审清单化。
- **成人内容合规**：功能形态是通用的「自定义刮削源」；公开仓不内置站点地址、示例数据、密钥；分发/上架（如 Microsoft Store）需单独评估政策；默认关闭且需 18+ 确认。
- **开源参考与第三方依赖**：刮削规则参考 Metatube/MDC/MDCx/JavSP/JavScraper 等开源项目，但只借鉴协议/字段映射/番号规则，不直接复制代码；若后续引入第三方客户端/脚本，先核对许可证并保持项目许可证兼容；Metatube 服务由用户自行部署/配置，MeowFlix 不捆绑其二进制。成人站点结构变动、反爬/验证码与地区访问限制主要由元数据服务侧承担；自建服务需要可访问目标站点的网络（代理/海外出口），文档应给出部署与排障指引。
- **串流链接是 bearer URL**：短 TTL（默认 15 分钟）、单条目、可选 IP 绑定、可吊销、日志脱敏；`public_base_url` 指向 LAN 时同网段可见，文档提示不建议直接暴露到公网。
- **设备侧兼容性**：仅直连播放、无转码；编码/封装不被目标设备支持时无法播放，AI 需根据返回的 `mime/direct_play` 决定是否改用 `target=server`。
- **锁定不打断播放的边界**：播放队列/已签发流在锁后仍可继续到结束/TTL，这是为「不影响正在播放」付出的取舍；UI 明确「立即上锁」只隐藏入口、不停止播放。
- **观影记录与本地历史重复**：同一部片可能既有本地播放历史又有外部观影记录，v1 明确隔离不合并；展示层做「库内已有」提示避免困惑。
- **观影记录隐私**：手动录入的内容只存本地 DB；若触发 TMDB 元数据补齐会把标题发给 TMDB（沿用现有代理设置），失败/离线只保存基础记录；成人记录默认不自动补全元数据。
- **AI 写入误记/重复**：去重规则 + AI Skill 提示「不编造年份/日期、删除修改前确认」；写开关默认关闭，用户显式开启后才允许 AI 写。
- **影院模式片段质量与剧透**：片段池完全依赖用户本地的预告片/花絮文件，质量不一；`exclude_current` 防自家花絮剧透，可随时跳过；额外文件夹由用户自行准备。
- **扫描范围变化**：原来被跳过的 trailers/extras 现在登记进 `cinema_clips`，会略增扫描时间与 DB 行数，但不进入主库列表、不参与匹配与统计；ffprobe 时长探测失败不阻塞扫描。
- **影院模式与续播/在线预告**：v1 只在从头播放电影时插播、不下载在线预告片；后续如需在线预告涉及外部站点/版权/网络可用性，再单独设计。
