# AI Agent 接口（MCP + CLI + 受控播放 + 局域网）实现计划

> **面向 AI 代理的工作者：** 必需子技能：使用 executing-plans（本计划在当前会话原生执行）或 subagent-driven-development 逐任务实现。步骤使用复选框（`- [ ]`）语法跟踪进度。

**目标：** 按 `docs/superpowers/specs/2026-12-13-agent-mcp-cli-design.md` 交付全部 v1 能力：只读 agent API、`meowflix lib` CLI、MCP stdio / streamable HTTP、默认关闭的受控播放与局域网监听，以及设置页「AI 接入」区块。

**架构：** Go daemon 的现有 `ui.Server` 上挂 `/api/agent/*`；纯规则放 `internal/agent`，薄 HTTP 层在 `internal/ui/agent.go`。CLI 与 MCP 共用 `internal/agentclient`（instance record → launch key 换 Bearer token）。播放只包装现有播放实现，不新写播放逻辑。局域网是独立的 `http.Server` + 独立 token / Origin / 限速中间件，复用同一批 handler 与 MCP core。

**技术栈：** Go 1.26（仓库 `go.mod`），标准库 `net/http` / `flag` / `encoding/json` / `crypto/subtle`；现有依赖 `modernc.org/sqlite`、`gopkg.in/yaml.v3`；不新增第三方依赖。前端为现有 `internal/ui/web/index.html` + `app.js`。

**规格：** `docs/superpowers/specs/2026-12-13-agent-mcp-cli-design.md`

**参考（阶段 1 的现成详细拆解，含完整代码草案）：** `docs/superpowers/plans/2026-12-13-agent-read-api.md`（任务 1–8；本计划 T1/T2/T3 的前半部分直接沿用，不再复制代码）。

---

## 全局约束

- `agent.playback.enabled`、`agent.lan.enabled`、`agent.lan.allow_playback` 默认 `false`；关闭时只读能力全部照常。
- 只读端点只注册 GET；响应体 ≤ 1 MiB（`agent.MaxResponseBytes`），`limit` 1–50 默认 20，`offset` ≥ 0。
- 响应不得含：文件路径、图片 URL、Emby 地址与凭据、Trakt token、配置原文、播放器可执行文件路径。
- `fields=basic` 默认，不含 `overview` / `people`；`fields=full` 时 `overview` 截断到 1000 个 rune。
- 所有 agent 错误 message 为固定英文，不走 `internal/i18n`；错误码严格用规格 §10 表。
- Trakt 读取在 daemon 侧做 5 分钟 TTL + 单飞缓存，`fresh=true` 绕过；最多拉取 2000 条已看样本。
- `internal/agent` 不依赖 `net/http` 或任何 daemon / ui 类型；每个规则可独立单测。
- LAN 只暴露 `POST/GET /mcp` 与 `/api/agent/*`；独立 token、Origin 默认全拒、无 CORS 头、`OPTIONS` 403、失败 5 次限速 30 秒。
- MCP 零第三方依赖：JSON-RPC 2.0 core + stdio 适配 + streamable HTTP 适配共用同一份工具定义；stdio stdout 只有协议消息。
- 每步结束 `go build ./... && go test ./...` 必须通过；提交用 Conventional Commits（`feat(agent):`、`test(mcp):` 等）。

## 审查重点（Review Focus）

1. 响应泄露：任意 DTO 或错误体带出路径 / 凭据 / token / 图片 URL —— T2 的 `TestItemJSONHasNoPaths`、T3 的 `TestAgentNoSecretLeak` 断言禁用键与假路径不出现。
2. 播放默认关与 busy 语义：开关关闭仍播放、有片在播未 `replace` 被拒绝 —— T6 的 `TestAgentPlaybackSwitchAndBusy` 覆盖 403 / 409 + 快照。
3. LAN 边界：错误 token、未授权 Origin、OPTIONS、5 次失败后 429、越权路径 —— T8 的 `TestLANMiddleware` 与 `TestLANRoutes` 覆盖。
4. MCP 协议：版本协商失败、通知返回 202、GET 405、stdio stdout 混入日志 —— T7/T8 的握手测试与 stdout 捕获断言覆盖。
5. 部分来源失败与体积上限：一个来源挂掉不能拖垮列表，超长中文概述必须截断 —— T3 的 `TestAgentPartialSourcesAndCap` 覆盖。

---

## 文件结构

| 文件 | 责任 |
|---|---|
| `internal/config/config.go`（改） | `AgentConfig{Playback, LAN}`、默认值与 `Validate()`；LAN listen 不走 `validateLoopback` |
| `internal/ui/server.go`（改） | `Backend` 接口扩展、`putConfig` 的 `"agent"` 分支、`routes()` 挂 agent 路由、LAN 启停钩子 |
| `internal/ui/server_test.go`（改） | fake backend 补齐全部新方法，`fakeBackend.lib` 可注入 Browser |
| `pkg/mediaserver/library.go`、`emby/browse.go`（改） | `ItemQuery` 过滤字段、`LibraryItem.ProviderIDs`、Emby `Filters` / `ProviderIds` 映射 |
| `pkg/scrape/model.go`、`store.go`（改） | `Query.RuntimeMax` 在 `queryWhere` 生效 |
| `internal/trakt/trakt.go`（改） | `History` / `Ratings` 只读分页方法 |
| `internal/daemon/agent.go`（新） | Trakt TTL 单飞缓存、播放开关、本地 now-playing 探针、LAN 配置读取 |
| `internal/agent/{params,dto,taste}.go`（新） | 参数校验、DTO / 截断 / 体积上限、口味画像统计 |
| `internal/ui/agent.go`（新） | 9 个 `/api/agent/*` handler（7 GET + 2 POST） |
| `internal/ui/lan.go`（新） | 独立监听器、路由表、token / Origin / 限速 / 可选 TLS 中间件 |
| `pkg/playback/controller.go`、`internal/app/app.go`、`internal/daemon/daemon.go`（改） | `PlaystateAt(cmd, ticks)` 贯穿；`App.LocalNowPlaying()` 转发；`nowPlaying().Paused` |
| `internal/mcp/core.go`、`stdio.go`、`http.go`、`tools.go`（新） | JSON-RPC core、两种传输、九工具定义与调用分发 |
| `internal/agentclient/client.go`（新） | 定位实例、换 token、HTTP 调用、code → CLI 退出码映射 |
| `cmd/meowflix/{lib.go,mcp.go,main.go}`（新/改） | CLI 与 MCP 入口早分发，不启动 daemon |
| `internal/ui/web/{index.html,app.js}`（改） | 设置页「AI 接入」区块与配置表单 |

---

## 全局约束的具体实现口径

- 查询参数默认：`source=all`、`kind=any`、`watched=all`（仅 candidates 默认 `unwatched`）、`sort=rating`、`dir=desc`、`limit=20`、`offset=0`、`fields=basic`、`fresh=false`。越界 → `400 bad_request`，message 含参数名与合法取值。
- 错误码 ↔ HTTP：bad_request/not_playable 400；unauthorized 401；forbidden_origin/rate_limited 429 对应 403/429（见 §10）；playback_disabled 403；playback_busy/nothing_playing 409；来源失败 503/502；其他 500。
- CLI 退出码：0 成功、1 参数非法、2 daemon 未运行、3 权限/状态、4 上游来源失败、5 其他；错误 JSON 写 stderr。

---

### Task 1：只读基线（config / 查询扩展 / Trakt / Backend / 画像纯逻辑）

**文件：** 沿用参考计划 Task 1–7 的全部文件；测试沿用其 `agent_test.go` / `agent_query_test.go` / `runtime_max_test.go` / `agent_read_test.go` / `agent_test.go`（daemon） / `session_test.go` / `params_test.go` / `dto_test.go` / `taste_test.go`。

**Interfaces（本计划后续任务依赖）：**
- `config.AgentConfig{Playback AgentPlaybackConfig{Enabled bool}, LAN AgentLANConfig}`；T1 先只做 `Playback`，LAN 字段在 T8 补。
- `ui.Backend` 新增：`TraktHistory(ctx, page, limit int, fresh bool) ([]trakt.HistoryItem, error)`、`TraktRatings(...)`、`AgentPlaybackEnabled() bool`、`LocalNowPlaying() *playback.NowPlaying`。
- `agent.Params`、`agent.Item`、`agent.List`、`agent.NowPlaying`、`agent.ParseParams(q url.Values, defaultWatched string)`、`agent.CapList`、`agent.Truncate`、`agent.BuildProfile(...)`。
- `trakt.HistoryItem{WatchedAt, Type, Title, Year, MovieTMDB, ShowTMDB, Season, Episode}`、`trakt.RatingItem{RatedAt, Rating, Type, Title, Year, MovieTMDB, ShowTMDB}`。

- [ ] **步骤 1：** 按参考计划 Task 1–7 的测试步骤写失败测试并逐个确认失败。
- [ ] **步骤 2：** 按参考计划 Task 1–7 的实现步骤落地；对真实签名做必要适配（例如 `Backend.LocalPlaystate` 已带 `position float64`，无需重复加参数）。
- [ ] **步骤 3：** 运行 `go build ./... && go test ./...`，预期 PASS；按参考计划的提交粒度分 7 次提交。
- [ ] **步骤 4（补充测试）：** 在 `internal/agent/taste_test.go` 加剧集聚合断言：两条同 `show.tmdb`、不同 `season/number` 的 Trakt history 在 UI 层聚合前仍保持两条，聚合规则由 T3 的 `history` handler 负责；`BuildProfile` 的 `traktRatings` 只接收 1–10 整数。

---

### Task 2：纯逻辑补全（Trakt 剧集聚合、画像输入映射）

**文件：** 修改 `internal/agent/taste.go`；测试 `internal/agent/taste_test.go`。

- [ ] **步骤 1：写失败测试**

```go
func TestAggregateTraktEpisodes(t *testing.T) {
	in := []trakt.HistoryItem{
		{Type: "episode", ShowTMDB: 95396, Title: "Severance", Season: 1, Episode: 1},
		{Type: "episode", ShowTMDB: 95396, Title: "Severance", Season: 1, Episode: 2},
		{Type: "movie", MovieTMDB: 27205, Title: "Inception"},
	}
	out := AggregateTraktHistory(in)
	if len(out) != 2 || out[0].TMDBID != 95396 || out[0].Kind != "series" {
		t.Fatalf("aggregated = %+v", out)
	}
}
```

- [ ] **步骤 2：** 运行 `go test ./internal/agent -run TestAggregateTraktEpisodes -v`，预期 FAIL（未定义）。
- [ ] **步骤 3：** 实现 `type TraktEntry struct{ TMDBID int64; Kind, Title string; Year, Count int; WatchedAt time.Time; Season, Episode int }` 与 `func AggregateTraktHistory([]trakt.HistoryItem) []TraktEntry`：按 `type + tmdb id` 聚合成一条（movie → `movie`，episode/show → `series`），`Count` 累加，其余字段取最新一条；`tmdb id` 为 0 的条目原样保留。
- [ ] **步骤 4：** 运行 `go test ./internal/agent -v`，预期 PASS。
- [ ] **步骤 5：** `git commit -m "feat(agent): aggregate trakt episode history by show"`

---

### Task 3：全部只读端点（含 history / taste）

**文件：** 新建/修改 `internal/ui/agent.go`、`internal/ui/agent_test.go`、`internal/ui/server.go`、`internal/ui/server_test.go`。

- [ ] **步骤 1：** 按参考计划 Task 8 的测试、fake、`agent.go`、`routes()` 挂接实现 `overview` / `search` / `candidates` / `item` / `now_playing`，运行 `go test ./internal/ui -run TestAgent -v` 到 PASS。
- [ ] **步骤 2：写 history / taste 的失败测试**

```go
func TestAgentHistoryAndTaste(t *testing.T) {
	s, b := startTest(t)
	agentFixture(b)
	// fakeBackend.TraktHistory 返回两条同 show.tmdb 的 episode + 一条 movie；
	// TraktRatings 返回 9、8。
	code, body := do(t, "GET", s.URL()+"api/agent/history?limit=50&fresh=true", "", nil)
	if code != 200 || !strings.Contains(body, `"in_library":true`) || !strings.Contains(body, `"in_library":false`) {
		t.Fatalf("history: %d %s", code, body)
	}
	code, body = do(t, "GET", s.URL()+"api/agent/taste?source=all", "", nil)
	if code != 200 || !strings.Contains(body, `"insufficient_data":true`) {
		t.Fatalf("taste: %d %s", code, body)
	}
	if code, _ = do(t, "POST", s.URL()+"api/agent/taste", "{}", nil); code != 405 {
		t.Fatalf("POST taste = %d", code)
	}
}
```

- [ ] **步骤 3：** 运行 `go test ./internal/ui -run 'TestAgentHistoryAndTaste|TestAgentPartialSourcesAndCap|TestAgentNoSecretLeak' -v`，预期 FAIL（404）。
- [ ] **步骤 4：** 注册 `GET /api/agent/history`、`GET /api/agent/taste`：
  - `history` 调 `b.TraktHistory(ctx, page, limit, p.Fresh)`（`page` 新参数 1-based，默认 1，非法 → bad_request），用 `agent.AggregateTraktHistory` 聚合；按 `tmdb` 与本地 `item.TMDBID` / Emby `ProviderIDs["tmdb"]` 对齐，能对齐的 `in_library: true` 并带 `source` / `id`，否则 `false`；响应为 `{items,total,limit,offset,sources}`。
  - `taste` 收集已看（本地 `PlayStatus=played`、Emby `Played=true`、Trakt 聚合条目）、收藏（本地 `Favorite`、Emby `Favorite`）与 ratings，各来源上限 2000；调用 `agent.BuildProfile`。`gems_unwatched` 用 `PlayStatus=unplayed` + `RatingMin=8` 的列表（上限 20）。触顶置 `sampled: true` 与 `sample_limit: 2000`。
  - 两条 handler 的响应都过 `agent.CapList`（taste 用 `json.Marshal` 后检查 ≤ 1 MiB）。
- [ ] **步骤 5：** 运行 `go test ./internal/ui -run TestAgent -v`，预期 PASS。
- [ ] **步骤 6（审查重点 1/5 的钉子）：** 补 `TestAgentNoSecretLeak`：fake 本地条目含 `Paths: []string{"/secret/path.mkv"}` 且 fake Emby 条目含 `Address: "http://secret"` / 凭据字段，断言所有 9 个端点响应不含 `secret`、`paths`、`token`、`poster`、`backdrop`、`/api/`。补 `TestAgentPartialSourcesAndCap`：fake Trakt 返回错误时 `history` 仍 200 且 `sources.trakt.ok=false`；`fields=full` 下 1200 字中文概述被截到 1000 rune；总响应 ≤ 1 MiB 且 `truncated=true`。
- [ ] **步骤 7：** `go build ./... && go test ./...`，PASS；`git commit -m "feat(agent): add history and taste endpoints"`

---

### Task 4：客户端与 `meowflix lib` 只读命令

**文件：** 新建 `internal/agentclient/client.go`、`cmd/meowflix/lib.go`；修改 `cmd/meowflix/main.go`。

- [ ] **步骤 1：写失败测试**（`internal/agentclient/client_test.go`）：用 `httptest` 验证 `New()` 从 instance record 读 URL/Key → `POST /api/session` 带 `X-MeowFlix-Launch-Key` → 后续请求带 `Authorization: Bearer <token>`；record 缺失返回 `daemon_not_running`；401 映射 `unauthorized`；500 映射 `internal`。
- [ ] **步骤 2：** 运行 `go test ./internal/agentclient -v`，预期 FAIL（包不存在）。
- [ ] **步骤 3：** 实现 `package agentclient`：`func New(configPath string) (*Client, error)`（用 `internal/instance.Read` + `instance.Running`，失败 → `daemon_not_running`）；`func NewRemote(baseURL, token string) *Client`；`func (c *Client) Get(ctx context.Context, path string, q url.Values) ([]byte, error)`、`Post(...)`；`type Error struct{ Status int; Code, Message string }`，`func CodeExit(code string) int` 按规格 §7 映射退出码。
- [ ] **步骤 4：** 实现 `cmd/meowflix/lib.go`：`runLib(args []string) int`，用 `flag.NewFlagSet("lib", flag.ContinueOnError)`；子命令 `overview|search|candidates|taste|history|item|now-playing`；公共 flag `-config`、`--remote`、`--token`、`--json`（默认）/`--table`；env `MEOWFLIX_AGENT_URL` / `MEOWFLIX_AGENT_TOKEN`；输出原始 JSON（`json.Indent`）或简单的表格视图；错误 JSON 写 stderr。
- [ ] **步骤 5：** `cmd/meowflix/main.go` 在 `scrape` 早分发旁加 `if os.Args[1] == "lib" { setupConsole(true); os.Exit(runLib(os.Args[2:])) }`，**不启动 daemon**。
- [ ] **步骤 6：** 运行 `go build ./... && go test ./...`，PASS；手工 `./meowflix lib overview`（daemon 运行时）退出码 0 且输出含 `playback_control`；`git commit -m "feat(cli): add read-only meowflix lib commands"`

---

### Task 5：播放前置能力（PlaystateAt / LocalNowPlaying / 队列复用）

**文件：** 改 `pkg/playback/controller.go`、`internal/app/app.go`、`internal/daemon/daemon.go`、`internal/ui/library.go`、`internal/ui/server.go`；测试 `pkg/playback/controller_test.go`、`internal/ui/agent_play_test.go`。

- [ ] **步骤 1：失败测试**：`PlaystateAt(remote.StateSeek, 120*10_000_000)` 后 fake player 收到的 `SeekPositionTicks == 1200000000`；`Daemon.LocalNowPlaying()` 转发 `App.LocalNowPlaying()`。
- [ ] **步骤 2：** 运行 `go test ./pkg/playback ./internal/ui ./internal/daemon -run 'TestPlaystateAt|TestLocalNowPlaying' -v`，预期 FAIL。
- [ ] **步骤 3：** 在 `Controller` 加 `PlaystateAt(cmd remote.PlaystateCommand, seekTicks int64) error`，把 `SeekPositionTicks: seekTicks` 填进 `remote.PlaystateRequest`；`Playstate(cmd)` 改为调用 `PlaystateAt(cmd, 0)`。在 `ui.Player` 接口加 `PlaystateAt(remote.PlaystateCommand, int64) error` 并同步 fake；daemon 的 `localPlayer` 与 cast 实现转发。
- [ ] **步骤 4：** `ui.Backend` 已有 `LocalPlaystate(command string, position float64)`；确认 daemon 实现走 `App.LocalPlaystate`，补 `LocalNowPlaying()` 转发（T1 已加接口，这里确保 daemon 实现）。
- [ ] **步骤 5：** 把 `POST /api/play` 中「单集按季排队 / Series / Season 从第一个未看集开始」的队列构建抽成 `func buildPlayQueue(ctx context.Context, lib mediaserver.Browser, item mediaserver.LibraryItem) ([]string, error)`，原 handler 与后续 agent play handler 共用；测试断言两条路径得到同一队列。
- [ ] **步骤 6：** `go build ./... && go test ./...`，PASS；`git commit -m "feat(playback): add positioned playstate and shared play queue"`

---

### Task 6：受控播放端点与 CLI 命令

**文件：** 改 `internal/ui/agent.go`、`internal/ui/agent_test.go`、`cmd/meowflix/lib.go`；测试 `TestAgentPlaybackSwitchAndBusy`。

- [ ] **步骤 1：失败测试**：默认 fake（`AgentPlaybackEnabled=false`）下 `POST /api/agent/play` 返回 403 `playback_disabled`；开开关后未知 id 返回 400 `not_playable`；有片在播返回 409 `playback_busy` 且带 `now_playing`；`replace=true` 成功并回快照；`control` 的六个命令里只有五个白名单通过，`seek` 缺 `position` 返回 400。
- [ ] **步骤 2：** 运行 `go test ./internal/ui -run TestAgentPlayback -v`，预期 FAIL。
- [ ] **步骤 3：** 注册 `POST /api/agent/play`（参数 `source`、`id`、`from_start`、`replace`）与 `POST /api/agent/playback`（`command`、`position`）：
  - 开关关闭 → 403 `playback_disabled`；LAN 双开关检查由 T8 的中间件注入请求上下文标记，这里只检查本开关。
  - `play`：先按 `h.agentNowPlaying` 的路由规则探测会话，非空且未 `replace` → 409 + 快照；只接受库内 id；本地 `LocalPlay(itemID, LocalPlayOptions{FromStart: p})`（绝不暴露 `Path` / `Audio`），Emby 用 `buildPlayQueue` + `Player().Play(ids, 0, ticks)`；成功后回 `now_playing` 快照。
  - `control`：`pause|resume|play_pause|stop|seek` 白名单；投屏会话优先，否则本地；投屏用 `PlaystateAt` 且 `seekTicks = int64(position*10_000_000)`，本地用 `LocalPlaystate(cmd, position)`；无会话 → 409 `nothing_playing` + 快照。
- [ ] **步骤 4：** CLI 加 `play --source --id [--from-start] [--replace]` 与 `control <command> [--position]`，复用 `agentclient.Post` 与退出码映射。
- [ ] **步骤 5：** `go build ./... && go test ./...`，PASS；`git commit -m "feat(agent): add opt-in playback endpoints and CLI"`

---

### Task 7：MCP core + stdio + `meowflix mcp`

**文件：** 新建 `internal/mcp/{core,tools,stdio}.go`、`cmd/meowflix/mcp.go`；测试 `internal/mcp/stdio_test.go`。

- [ ] **步骤 1：失败测试**：stdout 捕获下发送 `initialize`（协议 `2025-06-18`）→ 回显版本；`tools/list` 恰含规格 §5 的 9 个工具且每个有 `inputSchema`；`tools/call` 成功返回 `content[0].type=text` 且 text 是紧凑 JSON；`tools/call` 业务失败返回 `isError:true`；非法 JSON-RPC 返回 `error`；`notifications/initialized` 无输出；不支持版本返回错误；整个测试期间 stdout 无 banner / 日志。
- [ ] **步骤 2：** 运行 `go test ./internal/mcp -v`，预期 FAIL。
- [ ] **步骤 3：** 实现 `package mcp`：
  - `type Request struct{ JSONRPC, ID json.RawMessage; Method string; Params json.RawMessage }`、`type Response struct{ JSONRPC string \`json:"jsonrpc"\`; ID json.RawMessage; Result any; Error *RPCError }`；
  - `func NewCore(caller ToolCaller) *Core`，`func (c *Core) Handle(ctx context.Context, raw []byte) ([]byte, bool)`（第二个值表示是否需要写响应；通知/响应为 false）；
  - 方法：`initialize`（接受 `2024-11-05` / `2025-06-18` / `2025-11-25`，回显客户端版本）、`notifications/initialized`、`ping`、`tools/list`、`tools/call`；其他 → `-32601`；
  - `func Tools() []Tool` 返回 9 个工具定义（英文 description 与 `inputSchema`），写工具描述按规格 §5 的语义提示；`ToolCaller` 接口 `Call(ctx, name string, args map[string]any) (string, error)`，由 `internal/agentclient` 适配到 `/api/agent/*`，错误文本含稳定 code。
- [ ] **步骤 4：** 实现 stdio 适配：`func ServeStdio(ctx context.Context, in io.Reader, out io.Writer, log io.Writer, core *Core) error`，按行读取、逐行 `Handle`，只把响应写 `out`；所有诊断写 `log`（stderr）。
- [ ] **步骤 5：** `cmd/meowflix/mcp.go`：`runMCP(args []string) int`，解析 `-config`，构造 `agentclient.New` + `mcp.NewCore` + `ServeStdio(ctx, os.Stdin, os.Stdout, os.Stderr, core)`；`main.go` 早分发 `mcp`，不打印 banner。daemon 未运行时 `tools/call` 返回 `isError:true` 而不是退出。
- [ ] **步骤 6：** `go build ./... && go test ./...`，PASS；`git commit -m "feat(mcp): add JSON-RPC core and stdio server"`

---

### Task 8：streamable HTTP 适配与局域网监听器

**文件：** 新建 `internal/mcp/http.go`、`internal/ui/lan.go`；改 `internal/config/config.go`、`internal/ui/server.go`、`internal/daemon/daemon.go`；测试 `internal/mcp/http_test.go`、`internal/ui/lan_test.go`。

- [ ] **步骤 1：MCP HTTP 失败测试**：`POST /mcp` 单条请求 + `Accept: application/json, text/event-stream` → 200 JSON；通知 → 202 无 body；`GET /mcp` → 405；缺 Accept → 400；`MCP-Protocol-Version` 缺失按 `2025-03-26`、不支持 → 400；带 `Mcp-Session-Id` 被忽略（无该响应头）。
- [ ] **步骤 2：LAN 失败测试（`TestLANMiddleware`）**：无 token 401；错误 token 401；5 次错误后同 IP 429；未授权 `Origin` 403 `forbidden_origin` 且无 `Access-Control-Allow-*`；`OPTIONS` 403；正确 token + 合法 Origin 时 `GET /api/agent/overview` 200；`TestLANRoutes` 断言 `/api/status`、`/api/config`、设置页面路径均 404。
- [ ] **步骤 3：** 运行两组测试，预期 FAIL。
- [ ] **步骤 4：** 实现 `internal/mcp/http.go`：`func HTTPHandler(core *Core) http.Handler`，严格按规格 §6 的请求/响应规则，不分配 session、不返回 CORS 头。
- [ ] **步骤 5：** 配置补全：`AgentLANConfig{Enabled bool; Listen, Token, TLSCert, TLSKey string; AllowPlayback bool; AllowedOrigins []string}`，键 `agent.lan.*` 全部默认空/假；`Validate()`：`enabled` 为真时 `listen` / `token` 必填，listen **不**走 `validateLoopback`，`tls_cert` 与 `tls_key` 成对；`putConfig` 的 `"agent"` 分支延伸到 LAN 字段。
- [ ] **步骤 6：** 实现 `internal/ui/lan.go`：`func (h *handler) LANHandler() http.Handler` 只注册 `POST/GET /mcp` 与 `/api/agent/*`（读 + 写端点全套）；中间件按顺序：限速 → token（`crypto/subtle.ConstantTimeCompare`）→ Origin → 无 CORS / OPTIONS 403 → 记录 IP/方法/路径/状态（不记 token 与 body）。LAN 播放权限由中间件在请求上放一个标记，T6 的 handler 读取它与 `b.AgentPlaybackEnabled()` 做「双开关」判断；不满足 → 403 `playback_disabled` 且 message 指出 LAN 限制。
- [ ] **步骤 7：** daemon 随配置热重载启停 LAN 监听器，机制对齐 `configureUI`：配置变更时比较 `Agent.LAN`，变化时关闭旧 server 并按新配置启动；未启用或配置不全时不启动，日志给出 `WARN` 原因；未配 TLS 时日志 `WARN` 明文风险。
- [ ] **步骤 8：** `go build ./... && go test ./...`，PASS；`git commit -m "feat(lan): add gated LAN listener and MCP streamable HTTP"`

---

### Task 9：设置页「AI 接入」区块

**文件：** 改 `internal/ui/web/index.html`、`internal/ui/web/app.js`；测试沿用 T3/T8 的配置往返测试。

- [ ] **步骤 1：** 在设置 tab 增加 `ai`，新增 `#ai-card`：播放开关、LAN 开关、监听地址、token（可复制 / 重新生成）、`tls_cert` / `tls_key`、`allow_playback`、`allowed_origins`（lines 输入）、MCP URL 提示；未启用 TLS 时显示明文风险提示。
- [ ] **步骤 2：** 在 `app.js` 的 `SECTIONS` 增加 `{tab:"ai", fields:[{path:"agent.playback.enabled",type:"bool"}, ...]}`，并把 `#ai-card` 加入 `hideSettingsContent` / `showSettingsTab` 的容器清单；保存走既有 `PUT /api/config` + `revision`。
- [ ] **步骤 3：** 增加 token 重新生成按钮：用 `crypto.getRandomValues` 生成 32 字节 hex，填入字段后随表单保存；不自动展示已保存 token 以外的任何密钥。
- [ ] **步骤 4：** 运行 `go test ./internal/ui ./internal/config -v`（配置往返），PASS；`git commit -m "feat(web): add AI access settings section"`

---

### Task 10：全量验收

- [ ] **步骤 1：** `go build ./... && go test ./... && go vet ./...`，全部通过。
- [ ] **步骤 2：** 对照规格 §12 的 19 条验收标准逐条核对；把每条的验证方式（单测名 / 命令 / 需人工确认）写进提交信息或 CHANGELOG。
- [ ] **步骤 3：** 运行 `meowflix lib overview` / `taste` / `now-playing` 与 `meowflix mcp` 的初始化握手；在 `agent.playback.enabled=false` 下确认写工具返回 `playback_disabled`。
- [ ] **步骤 4：** `git commit -m "chore(agent): verify v1 acceptance criteria"`
