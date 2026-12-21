# MCP 播放串流链接实现计划

> **面向 AI 代理的工作者：** 必需子技能：使用 subagent-driven-development（推荐）或 executing-plans 逐任务实现此计划。步骤使用复选框（`- [ ]`）语法来跟踪进度。

**目标：** 按 `docs/superpowers/specs/2026-12-21-private-library-adult-mcp-stream-design.md` §6 交付 MCP 播放串流链接：`play_item` 新增 `target: server|device`、`list_play_targets`、`POST /api/agent/stream`、带可达基址的短 TTL 签名 URL、字幕 URL、吊销与 LAN 双开关。

**架构：** `pkg/source/bridge.go` 扩展 v2 agent token（HMAC、gen、purpose、ip 可选），复用现有 Range 服务逻辑；daemon 新增 `agent_stream.go` 负责签发/校验/吊销与本地/远程来源解析；`internal/ui/agent.go` 暴露 `/api/agent/stream` 并扩展 `play_item`；`internal/agentclient` + `internal/mcp/tools.go` + CLI 同步新工具；设置页新增串流配置。

**技术栈：** Go 标准库（`crypto/hmac`、`net/http`、`mime`）；复用 `pkg/source`、`internal/mcp`（零依赖）；Flutter 设置页 `app/lib/features/settings/agent_page.dart`。

**规格：** `docs/superpowers/specs/2026-12-21-private-library-adult-mcp-stream-design.md`（§2、§6、§9、§10、§11 第 9–13 条）

**前置：** `docs/superpowers/plans/2026-12-21-private-library.md`（`PrivateUnlocked`、`Backend` 扩展、私密遮蔽与 `is_private` 列）与 `2026-12-21-adult-scraping.md`（`AgentIncludeAdult`、`is_adult` 列）。本计划独立于观影记录/影院模式。

## 全局约束

- `agent.stream.enabled` 默认 `false`；`ttl_minutes` 默认 `15`（1–120）；`public_base_url` 可空、若非空须 http/https；`bind_client_ip` 默认 `false`；`agent.lan.allow_stream` 默认 `false`。
- `target=device` 仅支持 `source=local`；仅直连播放（无转码）；不改变 `now_playing`、不计入 `playback_busy`、不受 `playback_control` 控制。
- URL 基址顺序：`public_base_url`（configured）> LAN 请求 scheme+Host（lan）> `http://127.0.0.1:<ui-port>`（local_only）。
- 私密条目未解锁不可签发且对 AI 永远 `not_found`；成人条目在 `agent.include_adult=false` 时等同不存在；私密/成人过滤在签发时执行。
- 响应不含文件路径、来源地址/凭据、图片 URL；日志不记录 token 与完整 URL；token 不落盘；daemon 重启后旧 token 失效（内存 gen 初始化即失效）。
- 支持 `GET`/`HEAD` 与单段 `Range`（206）；过期或非法 token 返回 403/401 且不泄露内部信息。
- 每步结束 `go build ./... && go test ./...` 通过；Conventional Commits（`feat(stream):` 等中文说明）。

## 审查重点（Review Focus）

1. 设备不可达地址：本机 AI 拿到的 `127.0.0.1` 链接被直接交给另一台设备 / `public_base_url` 未配置时无提示 —— T3 的 `TestStreamBaseURLResolution`、T4 的 `TestStreamHandlerReachability`。
2. 私密/成人条目被签发或通过 URL 读取 —— T4 的 `TestStreamRejectsPrivateAndAdult`、T3 的 `TestStreamTokenGenerationRevoke`。
3. URL 过期后仍可拉取、或吊销后旧链接继续有效 —— T2 的 `TestBridgeAgentTokenExpiryAndRevoke`、T4 的 `TestStreamRevokeAll`。
4. LAN 侧未开 `allow_stream` 仍可 `target=device`，或 `allow_playback`/`allow_stream` 混淆 —— T4 的 `TestLANStreamDoubleGate`。
5. `target=device` 误触发服务端播放 / 改变 now_playing / 阻塞 playback_busy —— T4 的 `TestDeviceTargetDoesNotStartServerPlayback`。

---

## 文件结构

| 文件 | 责任 |
|---|---|
| `internal/config/config.go`（改） | `AgentStreamConfig`、`AgentLANConfig.AllowStream`、默认与 `Validate()` |
| `pkg/source/bridge.go`（改）、`bridge_test.go` | v2 agent payload（`SignAgent`/`VerifyAgent`），抽公共 `serveRange` 供原 `Serve` 与 agent 流复用 |
| `internal/daemon/agent_stream.go`（新） | 签发、吊销 gen、IP 绑定、基址解析、字幕 URL、本地/远程来源解析与 Range 服务 |
| `internal/agent/stream.go`（新） | `StreamLink`/`StreamSubtitle` DTO 定义 |
| `internal/daemon/sources.go`、`daemon.go`（改） | 接管 `daemonSourceBridge` 用于 agent 流；LANOptions 传 `AllowStream` |
| `internal/ui/agent.go`、`lan.go`、`server.go`（改） | `/api/agent/stream`、`/api/agent/stream/revoke`、`play_item target`、`list_play_targets`、LAN 标记与限速；Backend 方法 |
| `internal/mcp/tools.go`（改）、`internal/agentclient/call.go`（改） | 工具 schema 与路由；新增 `list_play_targets` |
| `cmd/meowflix/lib.go`（改） | `play ... --target device` |
| `internal/daemon/lan.go`（改） | `ui.LANOptions` 加 `AllowStream` |
| `app/lib/features/settings/agent_page.dart`（改） | 串流开关/TTL/对外地址/绑 IP/吊销按钮 |
| `internal/i18n/`（改） | 错误与设置文案 |

---

### Task 1：配置与 Backend 读取方法

**文件：** 修改 `internal/config/config.go`、`internal/daemon/agent.go`、`internal/ui/server.go`、`internal/ui/server_test.go`、`internal/ui/playback.go`（错误码）；测试 `internal/config/stream_test.go`。

- [ ] **步骤 1：写失败测试**

```go
func TestAgentStreamConfigDefaultsAndValidate(t *testing.T) {
	c := Default()
	if c.Agent.Stream.Enabled || c.Agent.Stream.TTLMinutes != 15 || c.Agent.Stream.PublicBaseURL != "" || c.Agent.Stream.BindClientIP || c.Agent.LAN.AllowStream { t.Fatal(...) }
	c.Agent.Stream.TTLMinutes = 0 // error; 121 // error; 120 ok; 1 ok
	c.Agent.Stream.PublicBaseURL = "ftp://x" // error; "http://192.168.1.2:18096" ok
}
```

- [ ] **步骤 2：运行** `go test ./internal/config -run TestAgentStreamConfig -v`，预期 FAIL。

- [ ] **步骤 3：实现**
  - `config.go`：`AgentConfig` 增加 `Stream AgentStreamConfig \`yaml:"stream" json:"stream"\``；`AgentStreamConfig{Enabled bool; PublicBaseURL string; TTLMinutes int; BindClientIP bool}`；`AgentLANConfig` 增加 `AllowStream bool \`yaml:"allow_stream" json:"allow_stream"\``；`Default()` 给 `TTLMinutes:15`；`Validate()` 校验范围与 URL 前缀。
  - `Backend` 增加：`AgentStreamEnabled() bool`、`AgentStreamConfig() StreamConfig`（`type StreamConfig struct{ Enabled bool; PublicBaseURL string; TTLMinutes int; BindClientIP bool }` 放在 `ui` 包，避免 ui 依赖 config 内部细节或直接用 config 类型——按现有 `LocalSettings() config.LibraryConfig` 惯例可直接返回 `config.AgentStreamConfig`）。
  - daemon 实现 `AgentStreamEnabled()` 与 `AgentStreamConfig()`；fakeBackend 增加 `streamOn bool`、`streamCfg config.AgentStreamConfig`。

- [ ] **步骤 4：运行** `go test ./internal/config ./internal/ui ./...`，预期 PASS。

- [ ] **步骤 5：Commit**

```bash
git add internal/config internal/ui internal/daemon
git commit -m "feat(stream): 串流链接配置项与开关读取"
```

---

### Task 2：Bridge v2 agent token

**文件：** 修改 `pkg/source/bridge.go`；测试 `pkg/source/bridge_agent_test.go`。

- [ ] **步骤 1：写失败测试**

```go
func TestBridgeAgentTokenRoundTrip(t *testing.T) {
	b := NewBridge(nil)
	spec := AgentStreamSpec{Purpose: "agent-stream", ItemID: 42, SourceID: -1, Path: "/movies/a.mkv", Gen: 7, IP: "192.168.31.50"}
	tok, exp, err := b.SignAgent(spec, 15*time.Minute)
	if err != nil || time.Until(exp) <= 0 { t.Fatal(...) }
	got, err := b.VerifyAgent(tok)
	// 断言字段一致
	// ttl>120m 或 <=0 时按调用方传入值签名（由 handler 校验范围），这里只验证时间字段
}
func TestBridgeAgentTokenRejects(t *testing.T) {
	// 篡改 payload / 篡改签名 / 过期（注入小 TTL 或伪造 exp 通过内部构造）/ 普通 v1 token 传给 VerifyAgent → 错误
}
func TestBridgeServeRangeUnchanged(t *testing.T) {
	// 原有 Serve 行为回归：206/Range/HEAD 不变
}
```

- [ ] **步骤 2：运行** `go test ./pkg/source -run TestBridgeAgent -v`，预期 FAIL。

- [ ] **步骤 3：实现**
  - `bridgePayload` 保持 v1 兼容；新增：
    ```go
    type AgentStreamSpec struct {
        Purpose  string `json:"purpose"` // "agent-stream"
        SourceID int64  `json:"s"`
        Path     string `json:"p"`
        ItemID   int64  `json:"i"`
        Gen      int64  `json:"g"`
        IP       string `json:"ip,omitempty"`
        Subtitle bool   `json:"sub,omitempty"`
        Exp      int64  `json:"e"`
    }
    func (b *Bridge) SignAgent(spec AgentStreamSpec, ttl time.Duration) (string, time.Time, error)
    func (b *Bridge) VerifyAgent(token string) (AgentStreamSpec, error) // 校验签名、Purpose=="agent-stream"、未过期
    ```
  - 保持旧 `Sign`/`Verify` 行为与响应不变；把 `Serve` 中 Range/HEAD/Content-Type/io.Copy 段抽成 `serveRange(w, r, src source.Source?, stat Size, openRange func(ctx, offset, length) (io.ReadCloser, error))` 之类内部辅助，供 daemon 的 agent 流（本地文件与远程来源）复用。

- [ ] **步骤 4：运行** `go test ./pkg/source ./...`，预期 PASS。

- [ ] **步骤 5：Commit**

```bash
git add pkg/source/bridge.go pkg/source/bridge_agent_test.go
git commit -m "feat(stream): Bridge v2 agent 串流 token"
```

---

### Task 3：daemon 签发、吊销、可达基址与字幕

**文件：** 新建 `internal/daemon/agent_stream.go`、`internal/daemon/agent_stream_test.go`；修改 `internal/daemon/sources.go`、`internal/daemon/daemon.go`。

- [ ] **步骤 1：写失败测试**

```go
func TestStreamTokenGenerationRevoke(t *testing.T) {
	// d := testDaemon(t)（复用现有测试辅助）插入本地 movie 条目与临时文件。
	// IssueAgentStream(itemID, base, ip) → URL 含 token；Serve 用 httptest：GET 206 Range 正确、HEAD 200；
	// RevokeAgentStreams() 后同样 URL → 403/401；Issue 新链接恢复可用。
}
func TestStreamBaseURLResolution(t *testing.T) {
	// 三种输入：public_base_url="http://192.168.31.10:18096" → configured；
	// LAN 请求（模拟 r.Host="192.168.31.10:18097", TLS=false）→ http://192.168.31.10:18097；
	// 本机无配置 → http://127.0.0.1:<port> 且 reachable_from="local_only"。
}
func TestStreamRejectsPrivateAndAdult(t *testing.T) {
	// 私密条目（任何解锁态对 AI）→ not_found；成人条目在 include_adult=false → not_found，true 且 stream.enabled → 签发成功。
}
func TestStreamSubtitles(t *testing.T) {
	// 临时目录放 video.mkv + video.zh.srt：返回 subtitles 数组含签名 URL，GET 返回 srt 内容；无字幕返回空数组。
}
```

- [ ] **步骤 2：运行** `go test ./internal/daemon -run TestStream -v`，预期 FAIL。

- [ ] **步骤 3：实现**
  - `agent_stream.go`：
    - daemon 字段（`daemon.go`）：`streamGen atomic.Int64`（启动时随机/初始化为当前 UnixNano，每次吊销与重启变化）、`streamTokens sync.Map` 可选审计。
    - `type StreamLink struct { Target string \`json:"target"\`; Item agent.Item \`json:"item"\`; StreamURL string \`json:"stream_url"\`; Subtitles []StreamSubtitle \`json:"subtitles,omitempty"\`; ExpiresAt time.Time \`json:"expires_at"\`; DirectPlay bool \`json:"direct_play"\`; ReachableFrom string \`json:"reachable_from"\` }`、`StreamSubtitle{URL, Language, Label, Format string}`（DTO 可放 `internal/agent/stream.go` 由 ui/daemon 共用）。
    - `IssueAgentStream(itemID int64, base string, ip string, ttl time.Duration) (*StreamLink, error)`：校验条目存在、非私密（私密一律 `ErrNotFound` 伪装不存在）、成人过滤、路径存在；为视频路径与每个外挂字幕生成 token（字幕 `Subtitle:true`、path 为字幕绝对路径，同样带 gen）；基址由调用方传入（T6 测试直接用）。
    - `ServeAgentStream(w, r, token string)`：`VerifyAgent` → 检查 `spec.Gen == streamGen` → `bind_client_ip` 校验（若 token 有 IP 且与 `clientIP(r)` 不同 → 403）→ 解析文件路径（本地条目：spec.SourceID==0 时用 `source.Local{Root:"/"}` 或直接 os.Open；远程来源：spec.SourceID>0 用 `sourceFromRow`），复用 Task 2 的 Range 服务；不记录 token/完整 URL，只记 item_id、字节数、状态码。
    - `RevokeAgentStreams()`：`streamGen.Add(1)`。
    - 解析基址 helper：`ResolveStreamBase(cfg, isLAN bool, reqHost, scheme, uiPort string) (base, reachableFrom string)`。
  - 字幕：复用现有外挂字幕扫描函数（`internal/daemon/subtitlescan.go` 的查找逻辑，按条目路径找同目录 `*.srt/ass/ssa/vtt`）；只返回文件名/语言标签，不暴露完整路径。

- [ ] **步骤 4：运行** `go test ./internal/daemon -run TestStream -v`，预期 PASS。

- [ ] **步骤 5：Commit**

```bash
git add internal/daemon internal/agent
git commit -m "feat(stream): daemon 串流链接签发、吊销与 Range 服务"
```

---

### Task 4：HTTP/MCP 端点与 LAN 权限

**文件：** 修改 `internal/ui/agent.go`、`internal/ui/lan.go`、`internal/ui/server.go`、`internal/ui/server_test.go`、`internal/ui/lan_test.go`、`internal/agent/dto.go`、`internal/daemon/lan.go`；测试 `internal/ui/stream_test.go`。

- [ ] **步骤 1：写失败测试**

```go
func TestStreamHandlerReachability(t *testing.T) {
	// POST /api/agent/stream {source:"local", id}：
	// stream cfg enabled 时 200 返回 StreamLink；禁流 → 403 stream_disabled；
	// source=emby → 400 bad_request；
	// public_base_url 配置时 URL 以其为前缀；否则回环请求为 127.0.0.1 且 reachable_from=local_only。
}
func TestDeviceTargetDoesNotStartServerPlayback(t *testing.T) {
	// POST /api/agent/play {source:"local", id, target:"device"} 返回 StreamLink 结构；
	// fake backend 记录 LocalPlay 调用次数为 0；now_playing 仍为空；不触发 playback_busy。
	// target 缺省或 "server" 走原行为。
}
func TestLANStreamDoubleGate(t *testing.T) {
	// LAN handler 的 /api/agent/stream 与 play_item target=device：
	// global stream.enabled=false → stream_disabled；enabled=true 且 allow_stream=false → stream_disabled；
	// 两者 true → 200；allow_playback=true 不影响 stream 权限（独立）。
}
func TestStreamRevokeAll(t *testing.T) {
	// POST /api/agent/stream/revoke（仅本机路由）→ 200；LAN 访问该路径 404。
}
func TestListPlayTargets(t *testing.T) {
	// GET /api/agent/targets 返回 {server:{enabled}, device:{enabled, public_base_url_set}, hints:[...]}，随开关变化。
}
```

- [ ] **步骤 2：运行** `go test ./internal/ui -run 'TestStream|TestDeviceTarget|TestLANStream|TestListPlayTargets' -v`，预期 FAIL。

- [ ] **步骤 3：实现**
  - `ui.Backend` 增加：`AgentStreamEnabled() bool`（Plan T1）、`AgentStreamConfig() config.AgentStreamConfig`、`IssueAgentStreamLink(itemID int64, base, ip string) (*agent.StreamLink, error)`、`ServeAgentStream(w, r, token string)`、`RevokeAgentStreams() error`（fakeBackend 记录调用）。
  - `agentRoutes` 注册：`POST /api/agent/stream`、`GET /api/agent/targets`（不注册 revoke，revoke 仅在 `routes()` 本机：`POST /api/agent/stream/revoke`）。注意：`/api/agent/stream/revoke` 与 `/api/agent/stream/{token}` 的路径冲突——服务端点用 `GET /api/agent/stream/{token}`（不需要 session，像 `/api/stream/{token}` 一样特判放行，检查 `server.go:508` 的免 session 前缀列表加入 `/api/agent/stream/`，并确保该路径在 LAN 可用但只认签名 token）；revoke 放在 `POST /api/agent/stream-revoke` 以避免冲突。
  - 播放目标解析：`agentPlay` 读取 `target` 字段；`target=="" || "server"` → 原逻辑；`"device"` → 校验 `agentStreamAllowed(r)`（`b.AgentStreamEnabled()` 且 LAN 上下文标记 `lanStreamAllowedKey`），只允许 `source=local`，解析基址（`r` 是否经 LAN：新 context key `lanRequestKey`）→ 调 `IssueAgentStreamLink` → 返回 `agent.StreamLink`；不调用 `LocalPlay`。
  - `lan.go`：`LANOptions` 增加 `AllowStream bool`、`AllowWatchlog bool`（后者 Plan 4 用，这里先透传/占位）；中间件增加 `lanStreamMarker` 与 `lanRequestMarker`（把 LAN 上下文标记传入 handler），`daemon/lan.go` 组装 `AllowStream: cfg.AllowStream`。
  - `targets` handler 按配置返回 server/device 可用状态与提示文案（英文稳定 JSON）。
  - 免 session 的 `GET /api/agent/stream/{token}` 在 `routes()` 注册为特殊路径（`sourceStream` 类似逻辑）；LAN 路由表的 `agentRoutes` 也需注册同一个 serve handler（`mux.HandleFunc("GET /api/agent/stream/{token}", ...)`），因为 LAN 上设备直接拉流。

- [ ] **步骤 4：运行** `go test ./internal/ui ./internal/daemon ./...`，预期 PASS。

- [ ] **步骤 5：Commit**

```bash
git add internal/ui internal/agent internal/daemon
git commit -m "feat(stream): /api/agent/stream、play_item target=device 与 LAN 权限"
```

---

### Task 5：MCP 工具、agentclient 与 CLI

**文件：** 修改 `internal/mcp/tools.go`、`internal/agentclient/call.go`、`cmd/meowflix/lib.go`、`internal/ui/agent.go`（路由 `GET /api/agent/targets` 已建）；测试 `internal/mcp/tools_test.go`（若现有测试断言工具数，需更新为 10 个）、`internal/agentclient/call_test.go`、`cmd/meowflix/lib_test.go`。

- [ ] **步骤 1：写失败测试**
  - MCP `tools/list` 含 `list_play_targets`，`play_item` schema 含 `target` enum `["server","device"]`，`additionalProperties:false`；工具总数更新。
  - `agentclient` `Call("list_play_targets", {})` → GET `api/agent/targets`；`Call("play_item", {...,"target":"device"})` → POST `api/agent/play` 透传。
  - CLI `meowflix lib play --source local --id 7 --target device` 调用 POST 并打印 StreamLink JSON；`--target` 非法值退出码 1。

- [ ] **步骤 2：运行** `go test ./internal/mcp ./internal/agentclient ./cmd/meowflix -v`，预期 FAIL。

- [ ] **步骤 3：实现**
  - `mcp/tools.go`：更新 `play_item` 描述与 schema（注明 `target=device` 返回可交给目标设备的直连 URL、不启动服务端播放、仅 local、不改变 now_playing）；新增 `list_play_targets` 工具定义（只读）。
  - `agentclient/call.go`：`"list_play_targets": {"GET", "api/agent/targets"}`；`play_item` 走 POST 自动透传 `target`。
  - `cmd/meowflix/lib.go`：`play` 子命令增加 `--target` flag（`server|device`，默认 `server`），device 时请求体带 `"target":"device"`，校验非法值报 `bad_request` 退出码 1。

- [ ] **步骤 4：运行** `go test ./internal/mcp ./internal/agentclient ./cmd/meowflix ./...`，预期 PASS。

- [ ] **步骤 5：Commit**

```bash
git add internal/mcp internal/agentclient cmd/meowflix
git commit -m "feat(stream): MCP list_play_targets 与 play_item device 目标"
```

---

### Task 6：设置页串流区块

**文件：** 修改 `app/lib/features/settings/agent_page.dart`、`app/lib/core/i18n/translations/{zh,en}.dart`；测试 `app/test/agent_stream_settings_test.dart`（新）。

- [ ] **步骤 1：写失败 widget 测试**：AI 接入页显示「播放串流链接」开关（默认关）、TTL（默认 15）、对外地址（默认空）、绑定来源 IP 开关；保存写入 `agent.stream.*`；`allow_stream` 在 LAN 区块默认关；已启用且 `public_base_url` 为空时显示 `local_only` 提示；点击「吊销全部链接」调用 revoke 接口。

- [ ] **步骤 2：运行** `flutter test test/agent_stream_settings_test.dart`，预期 FAIL。

- [ ] **步骤 3：实现** 在 `agent_page.dart` 增加 `_StreamGroup`（使用现有 `_group/_read/_put` 助手读写 `stream` 嵌套 map），与现有 LAN 区块并列；调用 revoke 接口用现有 API client 方式（参照 `agent_export.dart` / providers）。i18n 中英文键。

- [ ] **步骤 4：运行** `flutter test test/agent_stream_settings_test.dart` 与 `go build ./... && go test ./...`，预期 PASS。

- [ ] **步骤 5：Commit**

```bash
git add app/lib app/test
git commit -m "feat(stream): 设置页 MCP 串流配置与吊销入口"
```

---

### Task 7：验收收尾

- [ ] Go/Flutter 测试全绿；对照规格 §11 第 9–13 条逐项核对：过期 403、Range/HEAD、可达基址三分支、LAN 双开关、`source=emby` 400、吊销立即生效、device 不改 now_playing。
- [ ] 用 `meowflix lib play --source local --id <id> --target device` 跑一次本机实例冒烟（不启动服务端播放）；记录到 `STATE.md`。
- [ ] Commit 文档更新。
