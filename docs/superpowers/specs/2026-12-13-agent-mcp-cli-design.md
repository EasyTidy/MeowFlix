# AI Agent 接口设计：MCP 服务 + CLI（读 + 受控播放 + 局域网）

日期：2026-12-13
状态：已定稿（含播放控制与局域网模式），待实现

## 1. 目标与边界

给 AI agent 一套接口，让它能回答三类问题，并在用户授权下驱动播放：

1. 我有什么片？（本地 SQLite 库 + Emby/Jellyfin 媒体库）
2. 我看过什么、什么时候看的？（本地播放进度 + Emby 已看标记 + Trakt 观看历史与个人评分）
3. 我偏好什么？（由已看/收藏集合统计出的口味画像）

推荐理由由 AI 自己推理。服务端**不**做推荐打分，**不**修改任何媒体库数据。

播放能力（开始播放 + 基础控制）**默认关闭**，由配置开关 `agent.playback.enabled` 显式开启；关闭时全部只读能力照常工作。

局域网模式同样**默认关闭**：`agent.lan.enabled` 打开后，daemon 在独立监听器上提供 MCP streamable HTTP 与同一批 agent 端点，用独立 token 鉴权。局域网客户端默认**不能**触发播放。

### 明确不做（v1）

- 修改媒体库数据（标记已看、收藏、合集、编辑元数据）
- 下一集 / 上一集、快进快退、音轨与字幕选择、指定播放器
- 内置推荐算法或相似度打分
- 图片 URL、文件路径、服务器凭据、Trakt token 的返回
- 让 AI 播放任意路径或指定可执行文件（只接受库内条目 id）
- SSE 推送、流式响应与会话恢复；旧的 HTTP+SSE 传输（2024-11-05）
- mTLS、自动生成自签证书、公网暴露
- Trakt 的除 history / ratings 之外的读取（收藏、列表、watchlist 等）

## 2. 架构

```
本机 AI 客户端 (MCP)                     本机 shell agent (CLI)
   │ stdio: meowflix mcp                 │ meowflix lib <cmd>
   ▼                                     ▼
internal/agentclient   共享：读 <config 目录>/.meowflix-instance.json 取 launch key
   │                  → POST /api/session 换 Bearer token（沿用现有信任边界）
   │ HTTP 回环，与设置页同一个 http.Server、同一套 guard + requireSession
   ▼
internal/ui/agent.go   GET  /api/agent/*        只读
                       POST /api/agent/play     受 agent.playback.enabled 保护
                       POST /api/agent/playback 受 agent.playback.enabled 保护
   ├─ internal/agent        纯逻辑：精简 DTO、参数解析与校验、口味画像统计、字段裁剪
   ├─ pkg/scrape Store      本地库：items / play_history / favorite / genres / people
   ├─ mediaserver.Browser   Emby/Jellyfin：views / items / played / favorite / provider ids
   ├─ internal/trakt        新增 History + Ratings 只读方法（daemon 侧短 TTL 缓存）
   └─ 现有播放实现          LocalPlay / LocalPlaystate（本地）、Player().Play / Playstate（Emby）
   ▲
   │ 同一批 handler，另一套中间件（token / Origin / 限速 / 可选 TLS）
internal/ui/lan.go     POST /mcp                MCP streamable HTTP（无状态）
                       /api/agent/*             远端 CLI
   ▲
   │ HTTP(S)，agent.lan.listen
局域网设备上的 AI 客户端 / CLI（--remote）
```

播放不新写任何播放逻辑，只把现有 `ui.Backend` 能力包一层。

### 新增包与文件

| 位置 | 职责 |
|---|---|
| `internal/agent` | 纯逻辑，不依赖 `net/http`：请求参数结构与校验、响应 DTO、口味画像统计、文本截断。便于单测 |
| `internal/ui/agent.go` | 薄 HTTP 层：注册 `/api/agent/*`，把 `Backend` + `internal/agent` 接起来 |
| `internal/agentclient` | 客户端：定位 config、读 instance record、换 token、调用、错误映射。CLI 与 MCP 共用 |
| `internal/mcp` | 与传输无关的 JSON-RPC 2.0 core（`initialize` / `tools/list` / `tools/call` / `ping`）+ stdio 适配 + streamable HTTP 适配，零第三方依赖 |
| `internal/ui/lan.go` | 局域网监听器：独立 `http.Server`、独立路由表、token / Origin / 限速中间件、可选 TLS |
| `cmd/meowflix/lib.go` | CLI 子命令 `meowflix lib` |
| `cmd/meowflix/mcp.go` | MCP 入口 `meowflix mcp` |
| `internal/ui/web`（设置页） | 新增「AI 接入」区块：播放开关 + MCP / CLI 用法说明 |

### 入口分发

`cmd/meowflix/main.go` 目前在 `flag.Parse()` 之前特判 `scrape`。`lib` 与 `mcp` 采用同样的早分发：**绝不启动守护进程**，只连接已在运行的实例。

- `lib`：`setupConsole(true)`，正常 stdout/stderr。
- `mcp`：**stdout 只能写协议消息**，日志一律 stderr；启动时不得打印 banner。

### 依赖的现有扩展

这十处是实现前提，范围都很小：

1. `mediaserver.ItemQuery` 增加 `Played *bool` 与 `Favorite *bool`，emby 客户端映射为 `Filters=IsPlayed|IsUnplayed|IsFavorite`。没有它，「未看候选」只能在客户端翻页过滤，大库下不可用。
2. `mediaserver.LibraryItem` 增加 `ProviderIDs map[string]string`（tmdb / imdb），emby `baseItem` 读取 `ProviderIds`，`listFields` 补上 `ProviderIds`。没有它，Trakt 历史无法与 Emby 条目对齐。
3. `ui.Backend` 增加三个只读方法：`TraktHistory(ctx, page, limit)`、`TraktRatings(ctx, page, limit)`（daemon 实现并带缓存）、`AgentPlaybackEnabled() bool`（daemon 读当前生效配置）。`ui` 包内现有 fake backend（`server_test.go` / `contract_test.go`）需同步补齐。
4. `config` 新增 `agent` 段：`AgentConfig{Playback, LAN}`，键 `agent.playback.enabled` 与 `agent.lan.*`，全部默认关闭或为空。`Validate()` 加分支：`agent.lan.listen` **不**走 `validateLoopback`；`lan.enabled` 为真时 `listen` 与 `token` 必填；`tls_cert` 与 `tls_key` 必须成对。`putConfig` 的 section switch 加 `"agent"` 分支；`config.Default()` 给默认值。
5. 设置页新增「AI 接入」区块，承载播放开关与 LAN 配置（写 `agent` 段，走既有 `PUT /api/config`）。
6. `ui.Backend` 增加 `LocalNowPlaying() *playback.NowPlaying`（daemon 转发 `App.LocalNowPlaying()`）。播放控制要在「投屏会话」与「本地会话」之间路由，`playback_busy` 与 `now_playing.source` 也依赖它。
7. 跳转需要位置，而现有 `ui.Player.Playstate(cmd)` 丢掉位置：`Controller.Playstate` 只构造 `&remote.PlaystateRequest{Command: cmd}`，没有 `SeekPositionTicks`。增加带位置的变体 `PlaystateAt(cmd remote.PlaystateCommand, seekTicks int64) error`，贯穿 `pkg/playback.Controller` → `internal/app.App` → daemon `localPlayer` → `ui.Player` 接口，并同步 `internal/ui` 里的 fake player。
8. `pkg/playback` 的 `session.nowPlaying()` 目前不填 `Paused`（投屏路径因此报不出暂停状态），补一行 `Paused: s.isPaused()`，让 `now_playing.paused` 在两条路径上都可靠。
9. `internal/mcp` 拆成与传输无关的 core + stdio 适配 + streamable HTTP 适配，三者共用同一份工具定义与 schema（局域网需要）。
10. daemon 增加 LAN 监听器的启动与停止，随配置热重载（与 `ui.listen` 变更同一机制）；`internal/ui` 新增 LAN 路由表与 token / Origin / 限速中间件。

## 3. 数据来源与读取方式

### 本地库（`pkg/scrape.Store`）

- 候选筛选走 `ListItems(scrape.Query{...})`：`Kind`、`Genre`、`Person`、`YearFrom/YearTo`、`RatingMin`、`PlayStatus`、`Certification`、`Sort`、`Dir`、`Start`、`Limit`、`Search`、`Favorite`。
- 概览走 `Libraries()`、`Counts()`、`GenreCounts()`。
- 进度走 `ProgressBatch()`、`Continue()`、`SeriesPlayed()`。
- 条目自带 `TMDBID`、`Genres`、`People`（含 role）、`Rating`、`Runtime`、`Certification`、`CollectionName`、`Favorite`。

### Emby / Jellyfin（`mediaserver.Browser`）

- `Views()` 取库列表；`Items(ItemQuery)` 取候选（类型、genre、人物、搜索、排序、分页 + 新增的已看/收藏过滤）；`Item(id)` 取详情。
- 已看时间线**不**从 Emby 取（`LibraryItem` 没有 last-played），以 Trakt 历史为准；Emby 只提供 `Played` / `Favorite` 布尔标记与 `PlayedPercentage`。
- 浏览需要用户名+密码登录；仅 API key 时 `emby.ErrNoUser` → 错误码 `emby_no_user`。

### Trakt（`internal/trakt`，新增只读）

- `Client.History(ctx, page, limit)` → `GET /sync/history?page=&limit=`：返回 `watched_at`、`type`（movie / episode / show）、`movie.ids.tmdb` / `show.ids.tmdb`、`episode.season/number`、标题与年份。
- `Client.Ratings(ctx, page, limit)` → `GET /sync/ratings?page=&limit=`：返回 `rating`（1–10）与 `rated_at`。
- 沿用现有 `send()`（自动刷新 token、401 重试）；不新增写方法。
- **缓存**：daemon 侧对 history / ratings 各做一份内存缓存，TTL 5 分钟，单飞（并发请求合并）。理由：AI 会连续多次调用，Trakt 有速率限制。请求带 `fresh=true` 时绕过缓存。
- 剧集按 `show.ids.tmdb` 聚合为剧集级条目，避免一集一条淹没画像。

### 跨来源对齐

统一条目主键：`source` + `id`（本地为 `scrape.Item.ID`，Emby 为 `LibraryItem.ID`）。Trakt 条目通过 `tmdb id` 与本地 `TMDBID`、Emby `ProviderIDs["tmdb"]` 对齐；对齐不上的 Trakt 条目仍会出现在 `watch_history` 中，但标注 `in_library: false`。

### 播放能力

| 动作 | 本地库 | Emby / Jellyfin（投屏路径） |
|---|---|---|
| 开始播放 | `LocalPlay(itemID, LocalPlayOptions{FromStart})` | `Player().Play(ids, start, ticks)` |
| 暂停 / 继续 / 切换 | `LocalPlaystate("Pause" / "Resume" / "PlayPause")` | `Playstate(StatePause / StateUnpause / StatePlayPause)` |
| 停止 | `LocalPlaystate("Stop")` | `Playstate(StateStop)` |
| 跳转 | `LocalPlaystate("Seek", position)` | `PlaystateAt(StateSeek, seekTicks)`（新增，见扩展 7） |
| 状态 | `LocalNowPlaying()`（新增，见扩展 6） | `Player().NowPlaying()` |

**路由规则**：`playback_control` 先看投屏会话（`Player().NowPlaying() != nil`）→ 走投屏路径；否则看本地会话（`LocalNowPlaying() != nil`）→ 走本地路径；两者皆空 → `nothing_playing`。两条会话理论上互斥，投屏优先。

**剧集可播，规则与设置页一致**：

- 本地：`LocalPlay` 收到 Series 时已会解析到续播集或第一集，直接复用。
- Emby：复用现有 `POST /api/play` 的队列构建逻辑（单集按季排队、Series / Season 从第一个未看集开始）。该逻辑抽成 `buildPlayQueue(ctx, lib, item)` 供两处共用，不复制。

**`not_playable` 的判定**（其余情况都可播）：未知 id；Emby 条目类型不是 `Movie` / `Series` / `Season` / `Episode`；本地条目没有可播放文件；Emby 剧集没有集。

**续播**：`from_start=false`（默认）时续播——本地用 SQLite 已存进度，Emby 用 `PositionTicks`。

**不暴露的参数**：`LocalPlayOptions` 的 `Path` 与 `Audio` 不传给 AI，避免借此播放任意文件或改变音轨。

## 4. HTTP 端点（`/api/agent/*`）

挂在现有 `handler.routes()` 上，因此自动享有：loopback + Host 校验、`requireSession`（Bearer token 或 session cookie）、`recoverer`、统一 `errorBody{error, code}`。

### 只读端点（GET）

| 端点 | 说明 |
|---|---|
| `GET /api/agent/overview` | 各来源概览、连接状态、`playback_control` 开关状态 |
| `GET /api/agent/search` | 跨来源搜索 |
| `GET /api/agent/candidates` | 推荐候选筛选 |
| `GET /api/agent/taste` | 口味画像 |
| `GET /api/agent/history` | 观看历史 |
| `GET /api/agent/item` | 单条详情（`source` + `id`） |
| `GET /api/agent/now_playing` | 当前播放状态 |

### 播放端点（POST，受开关保护）

| 端点 | 参数 | 说明 |
|---|---|---|
| `POST /api/agent/play` | `source`、`id`、`from_start`、`replace` | 发起播放，成功后回 `now_playing` 快照 |
| `POST /api/agent/playback` | `command`、`position` | `pause` / `resume` / `play_pause` / `stop` / `seek`（`position` 秒，`seek` 必填） |

现有 `guard` 对非 GET 要求 `Content-Type: application/json` 且同源。CLI / MCP 不是浏览器，不带 `Origin` 与 `Sec-Fetch-Site`，走 Bearer token——这条路径已经存在，**不放宽任何校验**。

局域网监听器复用同一批 handler，但走自己的中间件（见第 6 节），不套用 `guard` 的 Host 白名单。

### 统一查询参数（GET 端点）

| 参数 | 取值 | 默认 |
|---|---|---|
| `source` | `local` / `emby` / `all` | `all` |
| `kind` | `movie` / `series` / `any` | `any` |
| `genre` | 类型名（精确） | — |
| `person` | 演职员姓名 | — |
| `year_from` / `year_to` | 年份边界 | — |
| `rating_min` | 最低评分 | — |
| `runtime_max` | 最长时长（分钟） | — |
| `watched` | `unwatched` / `watched` / `all` | `unwatched`（仅 candidates） |
| `sort` | `title` / `year` / `rating` / `added` / `runtime` | `rating` |
| `dir` | `asc` / `desc` | `desc` |
| `limit` | 1–50 | 20 |
| `offset` | ≥ 0 | 0 |
| `fields` | `basic` / `full` | `basic` |
| `fresh` | `true` 绕过 Trakt 缓存 | `false` |

越界或未知取值 → `400 bad_request`，message 指出参数名与合法取值。

`/search` 的片名搜索走本地 `Query.Search` 与 Emby `SearchTerm`；带 `person` 时改走人物检索（Emby 先用 `Persons()` 把姓名解析为 `PersonID`，本地用 `Query.Person`），二者互斥。

### 响应形状（精简，面向 token 预算）

```json
{
  "items": [
    {
      "source": "local",
      "id": 1234,
      "kind": "movie",
      "title": "盗梦空间",
      "year": 2010,
      "rating": 8.4,
      "runtime": 148,
      "genres": ["科幻", "冒险"],
      "certification": "PG-13",
      "watched": false,
      "progress": 0,
      "favorite": false,
      "tmdb_id": 27205,
      "overview": "……"
    }
  ],
  "total": 512,
  "limit": 20,
  "offset": 0,
  "sources": {"local": {"ok": true}, "emby": {"ok": false, "code": "emby_not_connected"}}
}
```

- `fields=basic`：不含 `overview`、不含 `people`；`fields=full` 才带，且 `overview` 截断到 1000 字符。
- 响应体上限 1 MiB，超出时截断 `items` 并置 `truncated: true`。
- `sources` 字段让部分来源失败不拖垮整体：能读的来源照常返回，失败的来源给出 code。

`now_playing` 响应：

```json
{
  "playing": true,
  "source": "local",
  "id": 1234,
  "title": "盗梦空间",
  "position": 1832.5,
  "duration": 8880,
  "paused": false,
  "player": "mpv"
}
```

`source` 为 `local`（本地库会话）或 `emby`（投屏会话），由路由规则判定；空闲时返回 `{"playing": false}`。`paused` 依赖扩展 8，否则投屏路径拿不到暂停状态。

## 5. MCP 工具集

两种传输共用同一个 core：

- **stdio**：`meowflix mcp`，按行分隔的 JSON-RPC 2.0，服务本机客户端。
- **streamable HTTP**：`POST /mcp`，由局域网监听器提供（见第 6 节）。

两者都实现 `initialize`（协商 `protocolVersion`，接受 `2024-11-05` / `2025-06-18` / `2025-11-25`，回显客户端版本，不支持的版本返回错误）、`notifications/initialized`、`ping`、`tools/list`、`tools/call`。零第三方依赖，手写约 400 行。实现前需复核当时生效的规范修订版，本设计按 2025-06-18 / 2025-11-25 写。

| 工具 | 端点 | 用途 |
|---|---|---|
| `library_overview` | `GET /overview` | 先摸清有哪些来源、多少片、是否连上、播放开关状态 |
| `search_titles` | `GET /search` | 按片名或人物找片 |
| `list_candidates` | `GET /candidates` | 筛选推荐候选（默认未看） |
| `taste_profile` | `GET /taste` | 口味画像 + 高分未看缺口 |
| `watch_history` | `GET /history` | 观看时间线与个人评分 |
| `item_detail` | `GET /item` | 单条详情 |
| `now_playing` | `GET /now_playing` | 当前在播什么、播到哪 |
| `play_item` | `POST /play` | 发起播放（写操作） |
| `playback_control` | `POST /playback` | 暂停 / 继续 / 停止 / 跳转（写操作） |

- 每个工具带 `inputSchema`（JSON Schema），描述与参数说明用英文，面向模型。
- `tools/call` 结果为 `content: [{type: "text", text: <紧凑 JSON>}]`；业务失败返回 `isError: true` 且 text 说明原因，协议错误走 JSON-RPC `error`。
- 工具描述里写明语义，减少模型误用：
  - 只读工具注明「read-only」。
  - `list_candidates` 注明 `watched` 默认 `unwatched`。
  - `play_item` 注明「会启动本机播放器；`replace` 默认 false，有片在播时会被拒绝并返回 `playback_busy`」。
  - `playback_control` 注明「无片在播时返回 `nothing_playing`」。
  - 开关关闭时，两个写工具返回 `playback_disabled`，并在 text 里提示可在设置页「AI 接入」开启。

## 6. 局域网模式

### 启用条件

`agent.lan.enabled = true` 且 `agent.lan.listen` 与 `agent.lan.token` 均非空，任一不满足则**不启动**监听器，并在日志与设置页说明原因。`agent.lan.listen` 不走现有的 `validateLoopback`。

### 独立监听器

`internal/ui/lan.go` 起一个独立的 `http.Server` 与独立路由表，只注册：

| 路径 | 说明 |
|---|---|
| `POST /mcp` | MCP streamable HTTP |
| `/api/agent/*` | 与本机同一批 handler，供远端 CLI 使用 |

其余路径一律 `404`。设置页、配置读写、Emby / Trakt 管理、媒体库写操作都**不暴露**到局域网。

### MCP streamable HTTP 要求

依据 [MCP Transports 规范](https://modelcontextprotocol.io/specification/2025-11-25/basic/transports)（2025-06-18 / 2025-11-25 修订）：

- 单一端点 `/mcp`，同时支持 POST 与 GET。
- POST 请求体是**单条** JSON-RPC 消息；客户端 `Accept` 需同时列出 `application/json` 与 `text/event-stream`。
- 输入是请求（request）→ 响应 `Content-Type: application/json` 的单个 JSON 对象。我们不做 SSE。
- 输入是通知或响应 → `202 Accepted`，无 body。
- `GET /mcp` → `405 Method Not Allowed`（不提供 SSE 流）。
- 不分配 `Mcp-Session-Id`（无状态）；客户端若带该头则忽略。
- `MCP-Protocol-Version` 头：缺失按 `2025-03-26` 处理；不支持的版本返回 `400`。
- 生命周期不变：仍要求 `initialize` 先行。

### 鉴权与防护

1. **独立 token**：`Authorization: Bearer <agent.lan.token>`，常量时间比较；缺失或不匹配 → `401 unauthorized`。不复用 launch key 与 instance record，也不接受本机的 session cookie——LAN 监听器只认这一个 token。
2. **可选 TLS**：`tls_cert` 与 `tls_key` 必须同时给或同时不给，只给一个 → 配置校验失败。未配置则走明文 HTTP，启动日志 `WARN` 且设置页显著提示。v1 不自动生成自签证书。
3. **Origin 校验**（规范要求 MUST）：请求带 `Origin` 头时必须命中 `agent.lan.allowed_origins`（默认空列表 = 一律拒绝），否则 `403 forbidden_origin`。非浏览器客户端通常不带 `Origin`，不受影响。
4. **永不返回 CORS 头**：`Access-Control-Allow-*` 一律不设置；`OPTIONS` 预检返回 `403`。
5. **失败限速**：同一来源 IP 连续 5 次鉴权失败后，30 秒内一律 `429 rate_limited`（内存计数，进程重启清零）。
6. **Host 头不做白名单**：与本机监听器有意不同——`0.0.0.0` 无法预知 Host，边界由 token + Origin + 无 CORS 共同构成。
7. **日志**：记录来源 IP、方法、路径与结果码；**不记录 token**，不记录请求体。

### 播放权限（双开关）

局域网请求要 `play_item` / `playback_control`，必须 `agent.playback.enabled` **且** `agent.lan.allow_playback`（默认 `false`）同时为真，否则 `playback_disabled`，message 明确指出是 LAN 限制。`playback_busy`、`replace`、不接受路径等规则与本机完全一致。

### 配置

```yaml
agent:
  playback:
    enabled: false
  lan:
    enabled: false
    listen: ""            # 例如 0.0.0.0:18097
    token: ""             # enabled 为真时必填
    tls_cert: ""
    tls_key: ""
    allow_playback: false
    allowed_origins: []
```

监听器随配置热重载启停，机制与 `ui.listen` 变更一致。

### 设置页

「AI 接入」区块增加：LAN 开关、监听地址、token（可复制 / 重新生成）、证书路径、`allow_playback`、`allowed_origins`，以及可直接粘贴给客户端的 MCP URL（`http(s)://<局域网 IP>:<端口>/mcp`）。未启用 TLS 时在区块内显著提示明文风险。

## 7. CLI

```
meowflix lib overview     [--json|--table]
meowflix lib search       <query> [--person] [--source ...] [--limit N]
meowflix lib candidates   [--source ...] [--kind ...] [--genre ...] [--watched ...]
meowflix lib taste        [--source ...] [--fresh]
meowflix lib history      [--page N] [--limit N] [--fresh]
meowflix lib item         --source local|emby --id <id>
meowflix lib now-playing
meowflix lib play         --source local|emby --id <id> [--from-start] [--replace]
meowflix lib control      <pause|resume|play-pause|stop|seek> [--position <秒>]
```

- 参数与 HTTP 参数同名同义；`--json` 为默认输出（AI 友好、稳定 schema），`--table` 给人看。
- `-config` 指定配置文件（默认 `meowflix.yaml`），用于定位 instance record。
- 远端模式：`--remote <url> --token <token>`，或环境变量 `MEOWFLIX_AGENT_URL` / `MEOWFLIX_AGENT_TOKEN`。给了 `--remote` 就不读 instance record，直接打远端 `/api/agent/*`。`meowflix mcp` 仍只服务本机。
- 退出码：

| 退出码 | 含义 |
|---|---|
| 0 | 成功 |
| 1 | 参数非法（`bad_request`、`not_playable`、`unsupported_protocol_version`） |
| 2 | daemon 未运行 |
| 3 | 权限或状态（`unauthorized`、`forbidden_origin`、`rate_limited`、`playback_disabled`、`playback_busy`、`nothing_playing`） |
| 4 | 上游来源失败（本地库未启用、Emby / Trakt 未连接或失败） |
| 5 | 其他 |

错误以 JSON 写 stderr。

## 8. 口味画像（`taste_profile`）

输入集合（按 `source` 可选）：

- **已看**：本地 `play_history` 中 `Played()` 的条目；Emby `Played == true` 的条目；Trakt history（按 tmdb 对齐到库内条目取 genre / people，对齐不上的只计入计数）。
- **收藏**：本地 `Favorite`、Emby `Favorite`。
- **评分**：Trakt ratings（1–10）。

输出：

```json
{
  "watched_count": 412,
  "favorite_count": 37,
  "genres": [{"name": "科幻", "count": 88, "share": 0.21}],
  "decades": [{"decade": 2010, "count": 120, "share": 0.29}],
  "people": [{"name": "克里斯托弗·诺兰", "role": "Director", "count": 9}],
  "rating": {"avg": 7.6, "trakt_avg": 8.1, "rated_count": 96},
  "runtime": {"avg_minutes": 118},
  "gems_unwatched": [{"source": "local", "id": 88, "title": "……", "rating": 8.7}]
}
```

- 各维度 Top N（genre 10、people 10、decades 全部），按 count 降序。
- `gems_unwatched`：库内未看且 `rating ≥ 8.0`，最多 20 条，按评分降序。这是「缺口」信号，不是推荐结果。
- 集合太小时（已看 < 5）返回 `insufficient_data: true` 与实际计数，避免 AI 过度解读。
- 已看集合的拉取上限为 2000 条（本地 + Emby 各自计数）；触顶时返回 `sampled: true` 与 `sample_limit`，表示画像基于抽样。

## 9. 安全与隐私

### 读取

- 只读端点只注册 GET；响应不含文件路径、Emby 地址与凭据、Trakt token、图片 URL、配置原文。
- 鉴权沿用现有信任边界——能读 `.meowflix-instance.json` 的人本就能读配置文件。token 走 `Authorization: Bearer`，与桌面 shell 相同。
- 网络：本机路径仅回环，`guard` 的 Host 校验照常生效；局域网路径见下文「局域网」。
- 配额：`limit ≤ 50`、响应 ≤ 1 MiB、Trakt 缓存 TTL 5 分钟，防止 AI 循环调用打爆上游。

### 播放

- **默认关闭**：`agent.playback.enabled` 默认 `false`。关闭时 `play_item` 与 `playback_control` 返回 `playback_disabled`（403），只读工具与 `now_playing` 不受影响。开关读当前生效配置，热重载即时生效，无需重启。
- **不打断**：有片在播时 `play_item` 默认拒绝（`playback_busy`，409），响应带当前播放信息；只有显式 `replace: true` 才覆盖。`playback_control` 不受此限。
- **不接受路径**：只接受库内条目 id。不暴露文件路径、播放器选择、音轨 / 字幕参数，AI 无法播放任意文件或指定可执行文件。
- **控制命令白名单**：`playback_control` 只接受 `pause` / `resume` / `play_pause` / `stop` / `seek` 五个值，其他一律 `bad_request`；`seek` 的 `position` 必须 ≥ 0。
- **可关闭**：设置页「AI 接入」区块可随时关掉开关，无需重启。
- **状态可见**：`overview` 回报 `playback_control: enabled|disabled`，`play_item` 成功后回 `now_playing` 快照。

### 局域网

- 默认关闭；`agent.lan.enabled` 为真且 `listen` / `token` 齐备才启动监听器。
- 只暴露 `/mcp` 与 `/api/agent/*`，其余路径一律 404。
- 独立 token 鉴权，不复用 launch key；token 不写日志、不进响应。
- Origin 默认全拒；永不返回 CORS 头；`OPTIONS` 预检返回 403。
- 失败限速：同一 IP 连续 5 次失败后 30 秒内返回 429。
- 未配 TLS 时明文传输，设置页与启动日志显著告警。
- 播放需双开关，默认 LAN 不可播。

## 10. 错误处理

| 场景 | code | HTTP | CLI 退出码 |
|---|---|---|---|
| 参数非法 | `bad_request` | 400 | 1 |
| 条目不可播放（未知 id、非视频类型、无文件、剧集无集） | `not_playable` | 400 | 1 |
| daemon 未运行 | `daemon_not_running`（客户端本地判定） | — | 2 |
| token 失效 / 无权限 | `unauthorized` | 401 | 3 |
| Origin 不在白名单（LAN） | `forbidden_origin` | 403 | 3 |
| 鉴权失败限速（LAN） | `rate_limited` | 429 | 3 |
| MCP 协议版本不支持（LAN `/mcp`） | `unsupported_protocol_version` | 400 | 1 |
| 播放开关关闭 | `playback_disabled` | 403 | 3 |
| 有片在播且未指定 replace | `playback_busy` | 409 | 3 |
| 无片在播 | `nothing_playing` | 409 | 3 |
| 本地库未启用 | `local_disabled` | 503 | 4 |
| Emby 未连接 | `emby_not_connected` | 503 | 4 |
| Emby 仅 API key | `emby_no_user` | 503 | 4 |
| Trakt 未连接 | `trakt_not_connected` | 503 | 4 |
| 上游超时 / 失败 | `upstream_failed` | 502 | 4 |
| 其他 | `internal` | 500 | 5 |

message 为英文、稳定、可直接给模型读；不夹带本地化文案。`playback_busy` 与 `nothing_playing` 的响应体附带 `now_playing` 快照，便于模型向用户解释。

## 11. 测试

- `internal/agent`：参数校验与默认值、排序/分页、截断、画像统计（空集合、小集合、跨来源对齐）、Trakt 剧集聚合。
- `internal/ui/agent.go`：httptest + fake Backend 覆盖全部端点；400/401/403/409/503 路径；`sources` 部分失败；响应上限截断；开关关闭时写端点 403；`playback_busy` 与 `replace`；两条播放路径的路由；`seek` 边界与 ticks 换算；剧集解析；命令白名单；POST 缺 JSON Content-Type 被 `guard` 拒绝。
- `pkg/playback`：新增的带位置 `PlaystateAt` 把 `SeekPositionTicks` 传到播放器；`session.nowPlaying()` 回报 `Paused`。
- `internal/trakt`：history / ratings 解析与分页，沿用现有 httptest 模式。
- `pkg/mediaserver/emby`：`Played` / `Favorite` → `Filters` 映射、`ProviderIds` 解析。
- `internal/config`：`agent` 段默认值、校验、`putConfig` 往返。
- `internal/mcp`：握手、`tools/list` schema 快照、`tools/call` 成功与 `isError`、非法 JSON-RPC、stdout 无杂音。
- `internal/mcp`（streamable HTTP 适配）：单条 JSON-RPC 的 POST、通知返回 202、`GET /mcp` 返回 405、`Accept` 校验、协议版本头（缺失按 2025-03-26 / 不支持返回 400）、忽略 `Mcp-Session-Id`。
- `internal/ui/lan.go`：token 校验与常量时间比较、Origin 白名单（默认全拒）、响应无 CORS 头、`OPTIONS` 403、失败限速 429、只暴露 `/mcp` 与 `/api/agent/*`、双开关播放权限、TLS 成对校验与明文告警。
- `internal/agentclient` + CLI：token 获取、daemon 未运行、各退出码、JSON 输出 golden。

## 12. 验收标准

1. daemon 运行时，`meowflix lib overview` 输出合法 JSON，退出码 0，且含 `playback_control` 字段。
2. daemon 未运行时，CLI 退出码 2 且 stderr 给出 `daemon_not_running`；`meowflix mcp` 的 `tools/call` 返回 `isError` 而不是崩溃。
3. MCP 客户端能完成 `initialize` → `tools/list` → `tools/call`，且 stdout 只有协议消息。
4. `list_candidates` 默认只返回未看条目，`limit` 上限 50 生效，越界返回 `bad_request`。
5. `taste_profile` 在已看 < 5 时返回 `insufficient_data: true`。
6. 任意响应中不含文件路径、凭据、token、图片 URL、播放器可执行文件路径（单测断言）。
7. 只读端点不接受 POST / PUT / DELETE（405 或 404），且无 session 时返回 401。
8. `agent.playback.enabled` 默认 `false`，此时 `play_item` / `playback_control` 返回 `playback_disabled`，只读工具正常。
9. 在设置页打开开关后无需重启，`meowflix lib play` 能在本机播放器开始播放并回 `now_playing`；有片在播时默认 `playback_busy`，加 `--replace` 才覆盖。
10. `meowflix lib control seek --position 120` 生效；无片在播时返回 `nothing_playing`。
11. `play_item` 传入未知 id、非视频类型或无可播放文件的条目返回 `not_playable`，不启动任何播放器；传入剧集 id 则按设置页一致的规则解析到具体集。
12. `playback_control` 的 `seek` 在本地与投屏两条路径上都能跳到指定位置。
13. `go build ./...` 与 `go test ./...` 通过，`golangci-lint` 无新增问题。
14. `agent.lan.enabled` 默认 `false`，此时不启动 LAN 监听器；`enabled` 为真但缺 `listen` 或 `token` 时同样不启动并说明原因。
15. LAN 监听器只响应 `/mcp` 与 `/api/agent/*`，其余路径 404；设置页与配置读写在局域网不可达。
16. 无 token 或 token 错误返回 401；连续 5 次失败后同一 IP 返回 429；带未授权 `Origin` 返回 403，且响应不含任何 CORS 头。
17. 局域网客户端在 `agent.lan.allow_playback` 为假时，`play_item` / `playback_control` 返回 `playback_disabled`，只读工具正常。
18. MCP 客户端用 streamable HTTP 能完成 `initialize` → `tools/list` → `tools/call`；`GET /mcp` 返回 405，通知返回 202。
19. `meowflix lib overview --remote <url> --token <token>` 在另一台设备上返回与本机一致的 JSON。

## 13. 风险与取舍

- **误触发播放**：AI 可能在用户没准备时开始播放。缓解：开关默认关、`replace` 默认 false、开关状态在 `overview` 可见、设置页可随时关闭。
- **Emby 大库**：候选筛选依赖服务端 `Filters`，避免全量拉取；但 `taste_profile` 的已看集合仍需分页拉取，上限 2000 条并在响应里标注 `sampled: true`。
- **Trakt 速率**：靠 5 分钟 TTL + 单飞缓存兜底；`fresh=true` 留给用户明确要求最新数据时使用。
- **手写 MCP 协议**：放弃官方 SDK 换取零依赖；通过握手与 schema 单测锁定行为，协议升级时再评估。
- **不返回图片**：AI 推荐不需要图片，省下 token 与鉴权复杂度。
- **播放能力复用现有实现**：不新增播放逻辑，行为与设置页 / 桌面 shell 完全一致；代价是 AI 的控制粒度受限于现有 `LocalPlaystate` 与 `Playstate` 支持的命令。
- **路由依赖两个探针**：`playback_control` 靠 `Player().NowPlaying()` 与 `LocalNowPlaying()` 判断当前会话；若将来允许两条会话并存，需要显式指定目标会话。
- **明文 HTTP 的嗅探风险**：未配 TLS 时，同网段抓包能看到 token 与媒体库内容。缓解：设置页与启动日志显著告警；token 可随时重新生成。
- **token 泄露等于开放媒体库**：拿到 token 的设备可读全部片库与观看历史，双开关打开时还能触发播放。缓解：独立 token（非 launch key）、失败限速、可随时关闭 LAN。
- **Origin 默认全拒**：浏览器端 MCP 客户端会被挡，需要显式填 `allowed_origins`；这是规范 MUST 与防 DNS rebinding 的代价。
- **MCP 规范会演进**：streamable HTTP 的细节（会话、版本头）随修订版变化；实现前复核，握手与传输行为用单测锁定。

## 14. 2026-12-19 变更：AI 功能开关控制本地 CLI

- 设置 → AI 接入 →「开启 AI 功能」（`agent.skills.enabled`）关闭时，本地 `meowflix lib` 命令返回 `skills_disabled`（退出码 3），错误信息提示 AI 先向用户确认是否开启，并告知开启路径：MeowFlix → 设置 → AI 接入 → 连接 AI 助手（Agent Skills）→ 打开「开启 AI 功能」→ 确认开启 → 保存。
- `/api/status` 增加 `agent_skills_enabled`（旧 daemon 无此字段时 CLI 按可用处理）。
- 远程访问（局域网 MCP 与 `--remote`）不受此开关影响，仍由 `agent.lan.enabled` 控制。
