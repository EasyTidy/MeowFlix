# AI Agent 接口设计：MCP 服务 + CLI（只读）

日期：2026-12-13
状态：已定稿，待实现

## 1. 目标与边界

给 AI agent 一套**只读**接口，让它能回答三类问题：

1. 我有什么片？（本地 SQLite 库 + Emby/Jellyfin 媒体库）
2. 我看过什么、什么时候看的？（本地播放进度 + Emby 已看标记 + Trakt 观看历史与个人评分）
3. 我偏好什么？（由已看/收藏集合统计出的口味画像）

推荐理由由 AI 自己推理。服务端**不**做推荐打分，**不**写任何数据，**不**触发播放。

### 明确不做（v1）

- 任何写操作（标记已看、收藏、合集、编辑元数据）
- 播放控制（Play / Playstate）
- 内置推荐算法或相似度打分
- 图片 URL、文件路径、服务器凭据、Trakt token 的返回
- 远程 / 非回环访问；MCP 的 HTTP / SSE 传输（v1 仅 stdio）
- Trakt 的除 history / ratings 之外的读取（收藏、列表、watchlist 等）

## 2. 架构

```
AI 客户端 (MCP)                        shell agent (CLI)
   │ stdio: meowflix mcp                 │ meowflix lib <cmd>
   ▼                                     ▼
internal/agentclient   共享：读 <config 目录>/.meowflix-instance.json 取 launch key
   │                  → POST /api/session 换 Bearer token（沿用现有信任边界）
   │ HTTP 回环，与设置页同一个 http.Server、同一套 guard + requireSession
   ▼
internal/ui/agent.go   GET /api/agent/*   （只注册 GET）
   ├─ internal/agent        纯逻辑：精简 DTO、参数解析与校验、口味画像统计、字段裁剪
   ├─ pkg/scrape Store      本地库：items / play_history / favorite / genres / people
   ├─ mediaserver.Browser   Emby/Jellyfin：views / items / played / favorite / provider ids
   └─ internal/trakt        新增 History + Ratings 只读方法（daemon 侧短 TTL 缓存）
```

### 新增包与文件

| 位置 | 职责 |
|---|---|
| `internal/agent` | 纯逻辑，不依赖 `net/http`：请求参数结构与校验、响应 DTO、口味画像统计、文本截断。便于单测 |
| `internal/ui/agent.go` | 薄 HTTP 层：注册 `GET /api/agent/*`，把 `Backend` + `internal/agent` 接起来 |
| `internal/agentclient` | 客户端：定位 config、读 instance record、换 token、调用、错误映射。CLI 与 MCP 共用 |
| `internal/mcp` | stdio JSON-RPC 2.0 server：`initialize` / `tools/list` / `tools/call` / `ping`，零第三方依赖 |
| `cmd/meowflix/lib.go` | CLI 子命令 `meowflix lib` |
| `cmd/meowflix/mcp.go` | MCP 入口 `meowflix mcp` |

### 入口分发

`cmd/meowflix/main.go` 目前在 `flag.Parse()` 之前特判 `scrape`。`lib` 与 `mcp` 采用同样的早分发：**绝不启动守护进程**，只连接已在运行的实例。

- `lib`：`setupConsole(true)`，正常 stdout/stderr。
- `mcp`：**stdout 只能写协议消息**，日志一律 stderr；启动时不得打印 banner。

### 依赖的现有扩展

这三处是实现前提，范围很小：

1. `mediaserver.ItemQuery` 增加 `Played *bool` 与 `Favorite *bool`，emby 客户端映射为 `Filters=IsPlayed|IsUnplayed|IsFavorite`。没有它，「未看候选」只能在客户端翻页过滤，大库下不可用。
2. `mediaserver.LibraryItem` 增加 `ProviderIDs map[string]string`（tmdb / imdb），emby `baseItem` 读取 `ProviderIds`，`listFields` 补上 `ProviderIds`。没有它，Trakt 历史无法与 Emby 条目对齐。
3. `ui.Backend` 增加两个只读方法：`TraktHistory(ctx, page, limit)` 与 `TraktRatings(ctx, page, limit)`，由 daemon 实现并带缓存。`ui` 包内现有 fake backend（`server_test.go` / `contract_test.go`）需同步补齐。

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

## 4. HTTP 端点（`GET /api/agent/*`）

所有端点只读、只接受 GET，挂在现有 `handler.routes()` 上，因此自动享有：loopback + Host 校验、`requireSession`（Bearer token 或 session cookie）、`recoverer`、统一 `errorBody{error, code}`。

| 端点 | 说明 |
|---|---|
| `GET /api/agent/overview` | 各来源概览与连接状态 |
| `GET /api/agent/search` | 跨来源搜索 |
| `GET /api/agent/candidates` | 推荐候选筛选 |
| `GET /api/agent/taste` | 口味画像 |
| `GET /api/agent/history` | 观看历史 |
| `GET /api/agent/item` | 单条详情（`source` + `id`） |

### 统一查询参数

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

## 5. MCP 工具集

`meowflix mcp`：stdio 传输（按行分隔的 JSON-RPC 2.0）。实现 `initialize`（协商 `protocolVersion`，接受 `2024-11-05` 与 `2025-06-18`，回显客户端版本）、`notifications/initialized`、`ping`、`tools/list`、`tools/call`。零第三方依赖，手写约 300 行。

工具与端点一一对应：

| 工具 | 端点 | 用途 |
|---|---|---|
| `library_overview` | `/overview` | 先摸清有哪些来源、多少片、是否连上 |
| `search_titles` | `/search` | 按片名或人物找片 |
| `list_candidates` | `/candidates` | 筛选推荐候选（默认未看） |
| `taste_profile` | `/taste` | 口味画像 + 高分未看缺口 |
| `watch_history` | `/history` | 观看时间线与个人评分 |
| `item_detail` | `/item` | 单条详情 |

- 每个工具带 `inputSchema`（JSON Schema），描述与参数说明用英文，面向模型。
- `tools/call` 结果为 `content: [{type: "text", text: <紧凑 JSON>}]`；业务失败返回 `isError: true` 且 text 说明原因，协议错误走 JSON-RPC `error`。
- 工具描述里写明「本工具只读」「`watched` 默认 `unwatched`」等语义，减少模型误用。

## 6. CLI

```
meowflix lib overview   [--json|--table]
meowflix lib search     <query> [--person] [--source ...] [--limit N]
meowflix lib candidates [--source ...] [--kind ...] [--genre ...] [--watched ...]
meowflix lib taste      [--source ...] [--fresh]
meowflix lib history    [--page N] [--limit N] [--fresh]
meowflix lib item       --source local|emby --id <id>
```

- 参数与 HTTP 查询参数同名同义；`--json` 为默认输出（AI 友好、稳定 schema），`--table` 给人看。
- `-config` 指定配置文件（默认 `meowflix.yaml`），用于定位 instance record。
- 退出码：`0` 成功；`1` 参数错误；`2` daemon 未运行；`3` 鉴权失败；`4` 上游来源失败（Emby/Trakt）；`5` 其他。错误以 JSON 写 stderr。

## 7. 口味画像（`taste_profile`）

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

## 8. 安全与隐私

- **只读**：`/api/agent/*` 只注册 GET；不新增任何写端点，不触碰播放。
- **不外泄**：响应不含文件路径、Emby 地址与凭据、Trakt token、图片 URL、配置原文。
- **鉴权**：沿用现有信任边界——能读 `.meowflix-instance.json` 的人本就能读配置文件。token 走 `Authorization: Bearer`，与桌面 shell 相同。
- **网络**：仅回环；`guard` 的 Host 校验照常生效。
- **配额**：`limit ≤ 50`、响应 ≤ 1 MiB、Trakt 缓存 TTL 5 分钟，防止 AI 循环调用打爆上游。

## 9. 错误处理

| 场景 | code | HTTP | CLI 退出码 |
|---|---|---|---|
| 参数非法 | `bad_request` | 400 | 1 |
| daemon 未运行 | `daemon_not_running`（客户端本地判定） | — | 2 |
| token 失效 / 无权限 | `unauthorized` | 401 | 3 |
| 本地库未启用 | `local_disabled` | 503 | 4 |
| Emby 未连接 | `emby_not_connected` | 503 | 4 |
| Emby 仅 API key | `emby_no_user` | 503 | 4 |
| Trakt 未连接 | `trakt_not_connected` | 503 | 4 |
| 上游超时 / 失败 | `upstream_failed` | 502 | 4 |
| 其他 | `internal` | 500 | 5 |

message 为英文、稳定、可直接给模型读；不夹带本地化文案。

## 10. 测试

- `internal/agent`：参数校验与默认值、排序/分页、截断、画像统计（空集合、小集合、跨来源对齐）、Trakt 剧集聚合。
- `internal/ui/agent.go`：httptest + fake Backend 覆盖六个端点、400/401/503 路径、`sources` 部分失败、响应上限截断。
- `internal/trakt`：history / ratings 解析与分页，沿用现有 httptest 模式。
- `pkg/mediaserver/emby`：`Played` / `Favorite` → `Filters` 映射、`ProviderIds` 解析。
- `internal/mcp`：握手、`tools/list` schema 快照、`tools/call` 成功与 `isError`、非法 JSON-RPC、stdout 无杂音。
- `internal/agentclient` + CLI：token 获取、daemon 未运行、各退出码、JSON 输出 golden。

## 11. 验收标准

1. daemon 运行时，`meowflix lib overview` 输出合法 JSON，退出码 0。
2. daemon 未运行时，CLI 退出码 2 且 stderr 给出 `daemon_not_running`；`meowflix mcp` 的 `tools/call` 返回 `isError` 而不是崩溃。
3. MCP 客户端能完成 `initialize` → `tools/list` → `tools/call`，且 stdout 只有协议消息。
4. `list_candidates` 默认只返回未看条目，`limit` 上限 50 生效，越界返回 `bad_request`。
5. `taste_profile` 在已看 < 5 时返回 `insufficient_data: true`。
6. 任意响应中不含文件路径、凭据、token、图片 URL（单测断言）。
7. `/api/agent/*` 不接受 POST / PUT / DELETE（返回 405 或落到 404），且无 session 时返回 401。
8. `go build ./...` 与 `go test ./...` 通过，`golangci-lint` 无新增问题。

## 12. 风险与取舍

- **Emby 大库**：候选筛选依赖服务端 `Filters`，避免全量拉取；但 `taste_profile` 的已看集合仍需分页拉取，上限 2000 条并在响应里标注 `sampled: true`。
- **Trakt 速率**：靠 5 分钟 TTL + 单飞缓存兜底；`fresh=true` 留给用户明确要求最新数据时使用。
- **手写 MCP 协议**：放弃官方 SDK 换取零依赖；通过握手与 schema 单测锁定行为，协议升级时再评估。
- **不返回图片**：AI 推荐不需要图片，省下 token 与鉴权复杂度。
