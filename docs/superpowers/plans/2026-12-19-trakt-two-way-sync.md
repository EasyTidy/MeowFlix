# Trakt 双向同步实现计划

> **面向 AI 代理的工作者：** 必需子技能：使用 subagent-driven-development（推荐）或 executing-plans 逐任务实现此计划。步骤使用复选框（`- [ ]`）语法来跟踪进度。

**目标：** 在本地媒体库与 Trakt 之间实现可配置冲突策略的双向同步（已看状态、播放进度、个人评分），支持多设备/第三方客户端并发写入的确定性合并，并提供可选的剧集历史集补齐。

**架构：** Trakt 作为汇聚点，每台 MeowFlix 设备本地维护 baseline（上次同步基线）、outbox（待推送变更）、游标与远端快照；每轮同步拉取远端变化 → 用纯函数 `Merge` 按策略合并 → 应用本地 → 推送结果 → 更新基线。开启双向同步后由同步引擎独占 Trakt 写入（停用旧实时 scrobble），关闭时恢复旧行为。

**技术栈：** Go 1.26、SQLite（`pkg/scrape` 内置 `database/sql`）、Flutter 3.50.2（Riverpod/GoRouter）、内置 Web 设置页（原生 JS）、`internal/trakt` 手写 HTTP 客户端。

**规格：** `docs/superpowers/specs/2026-12-19-trakt-two-way-sync-design.md`

---

## 全局约束

- Go 版本以 `go.mod`（go 1.26.0）为准；`go vet -unsafeptr=false ./...`（`internal/window` 需要）。
- 只 `gofmt` 自己改动的 Go 文件，避免触碰既有格式差异文件。
- Flutter 改动需 `cd app && flutter analyze && flutter test`；Web JS 改动需 `node --check internal/ui/web/app.js internal/ui/web/i18n.js`。
- SQLite schema 从 v16 前进迁移到 v17，`Open()` 对旧库幂等（`ALTER TABLE ... duplicate column` 忽略）；不得丢用户已有播放数据。
- 已看阈值保持 `position >= duration * 0.95`（`WatchInfo.Played()` 语义改为独立 `watched` 标志，达到 95% 时写入 `watched=1`）。
- 进度比较统一用 0–100 完成度百分比（`position/duration*100`），不比较秒数。
- 策略默认值固定：`progress=farthest`、`watched=watched_wins`、`rating=latest`、`interval_minutes=15`、`allow_reset=true`、`series_backfill=ask`。
- 同步范围仅本地库的已看/进度/个人评分；Emby 投屏、watchlist/collection/lists 不做；未匹配 TMDB 条目跳过并计数。
- 开启双向同步后停用旧 `start/stop` 实时 scrobble；关闭（`trakt.sync.enabled=false`）恢复旧行为。
- 策略键前缀 `trakt.sync.*`，存放在 SQLite `settings` 表（与 Trakt 凭证一致），不新增 YAML 配置段。
- OAuth 端点（authorize/token/refresh/device）使用 `https://auth.trakt.tv`；业务 API 仍用 `https://api.trakt.tv`；测试通过 `SetBase`/`SetAuthBase` 指向 httptest。
- Trakt 登录两条腿：内置 Production Client ID 通过 ldflags `-X github.com/EasyTidy/MeowFlix/internal/trakt.DefaultClientID=<id>` 注入（GitHub 变量 `TRAKT_CLIENT_ID`）；用户可在设置页填自定义 Client ID（空 = 用内置）；不内置、不强制 Client Secret。
- 固定 Redirect URI：`https://auth.meowflix.easytidy.net/oauth/trakt/callback`（Cloudflare Worker 处理，Worker 只允许 302 到 loopback）；PKCE 强制 S256，`code_verifier` 仅存 daemon 内存，state 单次使用 10 分钟过期。
- 部署资产：`deploy/cloudflare/trakt-oauth-worker.js`（路由自定义域 `auth.meowflix.easytidy.net`）+ `deploy/cloudflare/README.md`；`release.yml` 注入 `TRAKT_CLIENT_ID`，`scripts/build.sh` 读取同名环境变量。

## 审查重点（Review Focus）

1. **已看条目重看**：已看电影/剧集重看产生新进度时，旧实现会用 `position/duration` 覆盖已看语义；期望已看标志保留、进度照常双向同步、两者可并存。对应测试：Task 2 的 `TestSetProgressMarksWatchedAtThreshold` / `TestRewatchKeepsWatchedAndProgress`，Task 4 的 `TestMergeKeepsWatchedAndNewerRewatchProgress`。
2. **旧设备离线后补同步的低进度**：A 设备 5 分钟、C 设备 10 分钟，无论同步顺序，默认 `farthest` 都不能把 10 分钟回退到 5 分钟。对应测试：Task 4 的 `TestMergeProgressFarthestBothOrders`，Task 6 的 `TestEngineProgressConflictNoRegression`。
3. **远端应用回环**：应用 Trakt 返回值后不得产生 outbox，下一轮同步不得再推回 Trakt。对应测试：Task 6 的 `TestEngineRemoteApplyDoesNotEcho`。
4. **换绑/断开 Trakt 账号的旧状态**：切换账号后旧 baseline/outbox 不得用于和新账号比较或推送，必须清元数据重新走首次预览。对应测试：Task 7 的 `TestAccountSwitchResetsSyncState`、`TestDisconnectClearsSyncMetadata`。
5. **同一 TMDB 对应多个本地副本**：同一部电影/同一集在多个库/多版本出现时，远端应用要更新全部副本，进度按各副本 duration 换算；副本本地变更合并到同一实体。对应测试：Task 3 的 `TestStoreSyncMappingMultipleCopies`，Task 6 的 `TestEngineAppliesRemoteToAllLocalCopies`。

---

## 文件结构

**新建**
- `deploy/cloudflare/trakt-oauth-worker.js`、`worker.test.mjs`、`README.md`：Cloudflare Worker 回调跳转与部署说明
- `internal/trakt/auth_pkce.go`：PKCE 工具、授权 URL、授权码/刷新 token 交换、`DefaultClientID`/`ResolveClientID`
- `internal/daemon/trakt_auth.go`：pending state 管理、`TraktStartAuth`、`TraktAuthCallback`
- `internal/trakt/api_ext.go`：Trakt 同步所需 API（last_activities、history 分页/时间过滤、playback、ratings 写入/移除、账号信息）
- `internal/traktsync/types.go`：Entity、策略、Settings、基线/远端/outbox/Decision 类型与默认值
- `internal/traktsync/settings.go`：`trakt.sync.*` 键解析、校验与序列化
- `internal/traktsync/merge.go`：纯函数冲突合并（无 IO）
- `internal/traktsync/engine.go`：拉取/合并/应用/推送/基线/游标/退避/单飞
- `internal/traktsync/backfill.go`：剧集历史集补齐检测与执行
- `internal/traktsync/remote.go`：`Remote` 接口及 `*trakt.Client` 适配
- `internal/traktsync/*_test.go`、`pkg/scrape/sync_store_test.go`、`app/test/trakt_sync_test.go`
- `internal/daemon/traktsync.go`：引擎生命周期、触发、Backend 方法实现

**修改**
- `pkg/scrape/store.go` / `model.go`：schema v17（watched 列、`item_user_ratings`、`trakt_sync_*` 表）、store 方法、现有查询适配
- `internal/daemon/daemon.go`、`internal/daemon/trakt.go`、`internal/daemon/scrape.go`：本地变更捕获、停用/恢复旧 scrobble、评分/已看/进度 hooks、同步器启动与触发
- `internal/trakt/trakt.go`：authBase 拆分、device flow 省略空 secret、刷新 token 使用固定 Redirect URI
- `internal/ui/trakt.go`、`internal/ui/server.go`（Backend 接口与 `/oauth/trakt/callback` 公共路径）、`internal/ui/agent.go`（WatchInfo 适配）
- `scripts/build.sh`、`.github/workflows/release.yml`、`scripts/dev.sh`（`TRAKT_CLIENT_ID` 注入）
- `app/lib/core/models/trakt.dart`、`app/lib/features/settings/trakt_page.dart`、`app/lib/core/i18n/translations/{zh,en}.dart`（认证区 UI）
- `internal/ui/web/app.js`、`index.html`、`i18n.js`（Trakt 认证区）
- `app/lib/core/models/trakt.dart`、`app/lib/features/settings/trakt_page.dart`、`app/lib/features/local/edit_metadata_dialog.dart`、`app/lib/features/detail/detail_page.dart`、`app/lib/core/i18n/translations/{zh,en}.dart`
- `internal/ui/web/app.js`、`internal/ui/web/index.html`、`internal/ui/web/i18n.js`
- `CHANGELOG.md`、`STATE.md`、`HANDOFF.md`、规格文档 §14（记录实测 API 结论）

---

### 任务 0：Trakt 登录改造（PKCE + 内置 Client ID + Cloudflare 回调）

**文件：**
- 创建：`deploy/cloudflare/trakt-oauth-worker.js`、`deploy/cloudflare/worker.test.mjs`、`deploy/cloudflare/README.md`
- 创建：`internal/trakt/auth_pkce.go`、`internal/trakt/auth_pkce_test.go`
- 创建：`internal/daemon/trakt_auth.go`、`internal/daemon/trakt_auth_test.go`
- 修改：`internal/trakt/trakt.go`、`internal/daemon/trakt.go`、`internal/ui/trakt.go`、`internal/ui/server.go`、`scripts/build.sh`、`.github/workflows/release.yml`、`scripts/dev.sh`
- 修改：`app/lib/core/models/trakt.dart`、`app/lib/features/settings/trakt_page.dart`、`app/lib/core/i18n/translations/{zh,en}.dart`、`app/test/trakt_page_test.dart`、`internal/ui/web/{app.js,index.html,i18n.js}`
- 测试：`deploy/cloudflare/worker.test.mjs`、`internal/trakt/auth_pkce_test.go`、`internal/daemon/trakt_auth_test.go`、`internal/ui/trakt_auth_test.go`

**交付物：** 普通用户使用内置 Production Client ID 点「连接 Trakt」即可通过浏览器 PKCE 授权；自定义 Client ID 可用；Cloudflare Worker 静态回调安全跳回本机；无 Client Secret。

- [ ] **步骤 1：编写并运行 Worker 测试**

`deploy/cloudflare/worker.test.mjs`（`node --test deploy/cloudflare/worker.test.mjs`，Node 18+ 提供 Request/Response；Worker 默认导出 `{ fetch(request) }` 且导出可测的 `callbackRedirect(url)` 纯函数）：
- `test valid state redirects to loopback`：state = base64url(`{"n":"n1","h":"127.0.0.1","p":18096}`)，请求 `https://auth.meowflix.easytidy.net/oauth/trakt/callback?code=CODE&state=<state>` → 302，`Location` 精确等于 `http://127.0.0.1:18096/oauth/trakt/callback?code=CODE&state=<原 state>`。
- `test rejects non-loopback host`：`h:"evil.example"` → 400/403，无 `Location`（防 open redirect）。
- `test rejects bad state/port/code`：非法 base64、`p:70000`、缺 `code`、缺 `state` → 400，响应 HTML 转义 `<script>` 输入。
- `test default port when p missing`：state `{"n":"n1"}` 回退 18096（或按实现拒绝——二选一写进测试并保持 Worker 与文档一致；推荐拒绝，避免隐式端口）。
运行确认测试失败（Worker 不存在）。

- [ ] **步骤 2：实现 Worker 与部署说明**

`deploy/cloudflare/trakt-oauth-worker.js`：在 `/oauth/trakt/callback` 读取 query `code/state`；base64url 解码 state（URL-safe、无 padding）；要求 `h ∈ {"127.0.0.1","localhost","::1"}`（IPv6 用 `[::1]` 拼 URL）、`p ∈ [1,65535]`、`n` 非空；无 `code` 或非法 → 400 纯文本/转义 HTML，不输出任何跳转；合法 → `Response.redirect("http://<h>:<p>/oauth/trakt/callback?code=...&state=...", 302)`。Worker 不记录/不存储/不向其它 origin 转发 code。

`deploy/cloudflare/README.md`：说明 Cloudflare Worker 路由 `auth.meowflix.easytidy.net/oauth/trakt/callback`、自定义域绑定 `auth.meowflix.easytidy.net`、无需 KV/密钥、部署命令（`wrangler deploy` 或 Dashboard 粘贴）与 Trakt Production 应用的 Redirect URI 一致性要求。运行 `node --test deploy/cloudflare/worker.test.mjs` 与 `node --check deploy/cloudflare/trakt-oauth-worker.js` → PASS。

- [ ] **步骤 3：编写 PKCE / token 客户端测试**

`internal/trakt/auth_pkce_test.go`：
- `TestPKCEChallengeRFCVector`：verifier `"dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"` → `S256Challenge` 等于 `"E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM"`；`NewPKCE()` 的 verifier 长度 43–128 且字符集合法。
- `TestAuthURL`：`AuthorizationURL(baseAuth, clientID, redirectURI, state, challenge)` 含 `response_type=code`、`client_id`、`redirect_uri=https://auth.meowflix.easytidy.net/oauth/trakt/callback`、`state`、`code_challenge`、`code_challenge_method=S256`。
- `TestExchangeCodePKCE`：httptest 断言请求打到 `/oauth/token`（authBase），body 含 `code/code_verifier/redirect_uri/grant_type=authorization_code/client_id`，**不含 `client_secret` 键**（secret 为空）；secret 非空时保留兼容字段；返回 token 存到 Client。
- `TestRefreshTokenUsesAuthBaseAndRedirectURI`：刷新请求打到 authBase `/oauth/token`，body 含 `refresh_token/grant_type=refresh_token/client_id/redirect_uri=https://auth.meowflix.easytidy.net/oauth/trakt/callback`，不含空 secret；保存轮换后的 refresh_token。
- `TestAuthBaseSeparateFromAPIBase`：OAuth 请求使用 `SetAuthBase` 指定地址，API 请求（如 `/sync/history`）使用 `SetBase` 地址；`SetBase` 同时设置两者（保持旧测试兼容）。
- `TestDeviceFlowOptionalSecret`：`client_secret` 为空时 device token body 不含该键，非空时包含。
- `TestResolveClientID`：自定义非空优先；为空时返回 `DefaultClientID`；两者都空时 `Configured()==false`。

运行确认失败。

- [ ] **步骤 4：实现 auth 客户端与构建注入**

- `internal/trakt/auth_pkce.go`：
  ```go
  const DefaultRedirectURI = "https://auth.meowflix.easytidy.net/oauth/trakt/callback"
  const AuthBase = "https://auth.trakt.tv"
  var DefaultClientID = "" // ldflags 注入
  func ResolveClientID(custom string) string // custom 非空则 custom，否则 DefaultClientID
  func NewPKCE() (verifier, challenge string, err error)
  func S256Challenge(verifier string) string
  func AuthorizationURL(redirectURI, state, challenge string) string // 使用 c.id (当前选中 client_id)
  func (c *Client) StartAuth(ctx context.Context, redirectURI string) (*AuthStart, error) // 生成 verifier/challenge/state? state 由 daemon 生成；签名按实现拆分：NewPKCE/AuthURL/ExchangeCode/Refresh
  func (c *Client) ExchangeCode(ctx context.Context, code, verifier, redirectURI string) error
  ```
  `trakt.go`：`Client` 增加 `authBase` 字段（默认 `AuthBase`）；`SetAuthBase`；`send` 增加参数或单独 `sendAuth` 使用 authBase；`refresh` 改为 authBase `/oauth/token` + 固定 `redirect_uri`、省略空 secret；`PollDevice` body 省略空 secret；`Configured()` 改为 `ResolveClientID(c.id) != ""`（id 可来自内置）。
- `scripts/build.sh`：`if [ -n "${TRAKT_CLIENT_ID:-}" ]; then LDFLAGS="$LDFLAGS -X github.com/EasyTidy/MeowFlix/internal/trakt.DefaultClientID=${TRAKT_CLIENT_ID}"; fi`；`scripts/dev.sh` 同样支持；`.github/workflows/release.yml` binary 构建步骤 env 增加 `TRAKT_CLIENT_ID: ${{ vars.TRAKT_CLIENT_ID }}`（并在注释说明为空时仍可用自定义 Client ID）。

- [ ] **步骤 5：编写 daemon 授权流程与回调测试**

`internal/daemon/trakt_auth_test.go` / `internal/ui/trakt_auth_test.go`：
- `TestStartAuthUsesPendingState`：`TraktStartAuth()` 返回 `{url, redirect_uri}`，URL 指向 auth.trakt.tv authorize 且含 S256 challenge/固定 redirect/state；再次 start 覆盖旧 pending；10 分钟后过期。
- `TestAuthCallbackExchangesCode`：使用 httptest 假 auth 服务（SetAuthBase）返回 token；`TraktAuthCallback(ctx, "code", validState)` 成功后 tokens 写入 SQLite、pending 清除、发布 `trakt` 事件、拉取 account id 保存 meta（可 stub）；无效/过期/重放 state 返回错误且不调 token 接口。
- `TestTraktSaveSettingsAllowsBuiltinAndNoSecret`：`DefaultClientID="builtin-id"` 时保存 `("", "")` 成功且 `using_builtin=true`、`Configured()==true`；保存自定义 `("custom-id","")` 成功；无内置且两者皆空返回 422。
- `TestTraktStatusAuthFields`：`TraktStatus` JSON 含 `builtin_available`、`using_builtin`、`redirect_uri`。
- `TestOAuthCallbackRouteIsPublicAndValidatesState`：`GET /oauth/trakt/callback?code=&state=` 不带 session cookie 可到达（错误 state 返回 400 页面）；`POST /api/trakt/auth/start` 无 session 仍 401；成功 state 返回 200 成功 HTML。

运行确认失败。

- [ ] **步骤 6：实现 daemon pending/state、回调路由与设置 API**

- `internal/daemon/trakt_auth.go`：`pendingAuth{verifier, state, clientID, expires}` 受 mutex 保护；`TraktStartAuth() (*ui.TraktAuthStart, error)` 生成 PKCE + `state=base64url(JSON{"n":nonce,"h":"127.0.0.1","p":<port>})`（端口从配置 ui.listen 解析，默认 18096；非 loopback 报错）；`TraktAuthCallback(ctx, code, state) error` 校验 state、取 pending、调用 `ExchangeCode`、写 token、清 pending、获取账号 ID（可先留空/失败不阻塞已连接，后续引擎校验时补）；`TraktSaveSettings` 允许空 secret、空 clientID（有内置时），改变 ID 时继续丢弃旧 token 并清同步状态；`TraktStatus` 增加字段；`TraktDisconnect` 保持清 token + 同步元数据。
- `internal/ui/trakt.go`：新增 `POST /api/trakt/auth/start`（返回 `{url}`）；`internal/ui/server.go`：`public(p)` 放行 `/oauth/trakt/callback`，注册 `GET /oauth/trakt/callback` 到 handler，调用 Backend 新方法 `TraktCompleteAuth(ctx, code, state) error`，成功/失败返回简单 HTML（带转义），不需要 session；保留旧 device 路由。
- `internal/ui/server.go` Backend 接口增加 `TraktStartAuth() (*traktsync-free DTO, error)` 与 `TraktCompleteAuth(ctx, code, state) error`；fakeBackend 补齐；测试通过。
- 注意 `RedirectURI` 常量在 UI/daemon/worker 文案中保持一致 `https://auth.meowflix.easytidy.net/oauth/trakt/callback`。

- [ ] **步骤 7：实现 Flutter 与 Web 认证 UI**

- Flutter `trakt.dart`：`TraktStatus` 加 `builtinAvailable/usingBuiltin/redirectUri`；`TraktAuthStart{url}`。
- `trakt_page.dart`：认证区（见规格 §8.1）：默认内置应用（若 `builtinAvailable`）；切自定义 Client ID 显示输入与可选 Client Secret；显示 Redirect URI + 复制；「连接 Trakt」POST `api/trakt/auth/start` 后用 `url_launcher` 打开 url，显示等待授权；`trakt` 事件/状态刷新后显示已连接；旧设备码 UI 改为隐藏兼容（或保留旧接口但不展示）。
- i18n zh/en 新增认证区文案；更新 `app/test/trakt_page_test.dart` 对应旧设备码测试为新授权 UI 测试（内置连接按钮打开 URL、自定义 ID 保存、Redirect URI 展示）。
- Web 设置页 Trakt 区：按旧版结构同步最小改动（隐藏 Client Secret 必填、显示内置/自定义/Redirect URI、连接按钮调用 `api/trakt/auth/start` 并 `window.open`/`location.href`），`node --check`。

- [ ] **步骤 8：运行验证并提交**

```bash
node --test deploy/cloudflare/worker.test.mjs
node --check deploy/cloudflare/trakt-oauth-worker.js internal/ui/web/app.js internal/ui/web/i18n.js
go test ./internal/trakt ./internal/daemon ./internal/ui -count=1
go build ./...
cd app && flutter analyze && flutter test
git add deploy/cloudflare internal/trakt/auth_pkce.go internal/trakt/auth_pkce_test.go internal/trakt/trakt.go internal/daemon/trakt_auth.go internal/daemon/trakt_auth_test.go internal/daemon/trakt.go internal/ui/trakt.go internal/ui/trakt_auth_test.go internal/ui/server.go internal/ui/server_test.go scripts/build.sh scripts/dev.sh .github/workflows/release.yml app/lib/core/models/trakt.dart app/lib/features/settings/trakt_page.dart app/lib/core/i18n/translations app/test/trakt_page_test.dart internal/ui/web
git commit -m "feat(trakt): PKCE 登录、内置应用与 Cloudflare 回调"
```

---

### 任务 1：Trakt API 客户端扩展与 API 实测

**文件：**
- 创建：`internal/trakt/api_ext.go`
- 测试：`internal/trakt/api_ext_test.go`、`internal/trakt/live_probe_test.go`（`//go:build traktlive`）
- 修改：`docs/superpowers/specs/2026-12-19-trakt-two-way-sync-design.md` §14

**交付物：** 同步所需 Trakt API 方法及 httptest 单测；真实账号探针确认 §14 未决项并写回规格。

- [ ] **步骤 1：写 live 探针（build tag `traktlive`）**

在 `internal/trakt/runLiveProbe`（测试辅助）中用环境变量 `TRAKT_CLIENT_ID/TRAKT_CLIENT_SECRET/TRAKT_ACCESS_TOKEN` 构造客户端，依次 GET `/sync/last_activities`、`/sync/playback?limit=5`、`/sync/history?limit=5`、`/sync/ratings?limit=5`、`/users/settings`，并打印 JSON 字段名；POST 探针使用一个已看/未看可控的测试媒体（只读为主，写操作只在 `TRAKT_LIVE_WRITE=1` 时跑）。命令：`go test ./internal/trakt -tags traktlive -run TestLiveProbe -v`。

- [ ] **步骤 2：运行探针并把结果写回规格 §14**

确认并记录：`/sync/playback` 是否可直接写、`/scrobble/pause` 能否保存任意进度且不触发已看、`DELETE /sync/playback/{id}` 可用性、history `start_at` 分页与删除事件在 `last_activities` 的表现、`/users/settings` 账号标识字段。若与规格假设不符，先更新规格 §7/§14 再继续。

- [ ] **步骤 3：编写失败的客户端测试**

`internal/trakt/api_ext_test.go`（httptest + `SetBase`）覆盖：
- `TestLastActivitiesParsesTimestamps`：返回 `{"all":"2026-12-19T00:00:00.000Z","movies":{"watched_at":"...","playback_at":"...","rated_at":"..."},"episodes":{...},"shows":{...}}`，断言解析为 `time.Time` 字段。
- `TestHistoryPagedWithStartAt`：请求断言 query `page=1&limit=100&start_at=2026-12-19T00:00:00Z`，响应解析出 `HistoryEvent{Type,PlayedAt,Action,MovieTMDB,ShowTMDB,Season,Episode}`、`X-Pagination-Page-Count` 头 → `totalPages`。
- `TestPlaybackPaged`：断言解析 `PlaybackEntry{ID,Type,Progress,PausedAt,MovieTMDB,ShowTMDB,Season,Episode}`。
- `TestDeletePlayback`：断言 `DELETE /sync/playback/42` 返回 204 不报错。
- `TestRatingsSetAndRemove`：断言 `POST /sync/ratings` body `{"movies":[{"ids":{"tmdb":1},"rating":8}],"episodes":[{"show":{"ids":{"tmdb":2}},"episode":{"season":1,"number":2},"rating":7}]}`；remove 发相同目标到 `/sync/ratings/remove`。
- `TestAccountID`：`GET /users/settings` 返回 `{"user":{"username":"rick","ids":{"slug":"rick"}}}` → `AccountID` 返回 `"rick"`。

- [ ] **步骤 4：运行确认失败**

`go test ./internal/trakt -run 'Test(LastActivities|HistoryPaged|PlaybackPaged|DeletePlayback|RatingsSet|AccountID)' -v` → 编译失败（方法未定义）。

- [ ] **步骤 5：实现 `internal/trakt/api_ext.go`**

锁定接口：

```go
type HistoryEvent struct {
    Type string // movie | episode
    PlayedAt time.Time
    Action string
    MovieTMDB int64
    ShowTMDB int64
    Season, Episode int
}
type PlaybackEntry struct {
    ID int64
    Type string
    Progress float64
    PausedAt time.Time
    MovieTMDB int64
    ShowTMDB int64
    Season, Episode int
}
type RatingUpdate struct {
    MovieTMDB int64
    ShowTMDB int64
    Season, Episode int
    Rating int // 1..10
}
func (c *Client) LastActivities(ctx context.Context) (*LastActivities, error)
func (c *Client) History(ctx context.Context, page, limit int, startAt time.Time) (events []HistoryEvent, totalPages int, err error)
func (c *Client) Playback(ctx context.Context, page, limit int) (entries []PlaybackEntry, totalPages int, err error)
func (c *Client) DeletePlayback(ctx context.Context, id int64) error
func (c *Client) SetRatings(ctx context.Context, updates []RatingUpdate) error
func (c *Client) RemoveRatings(ctx context.Context, targets []RatingUpdate) error
func (c *Client) AccountID(ctx context.Context) (string, error)
```

复用 `send`/`syncPage` 与既有 `HistoryItem`/`RatingItem` 类型（可在同文件扩展字段，不改现有方法签名）。不要删除现有 `History`/`Ratings`（Agent 口味分析仍用）。

- [ ] **步骤 6：运行测试通过**

`go test ./internal/trakt -count=1` → PASS；`go test ./internal/trakt -run TestLiveProbe -tags traktlive` 在配置真实凭证时手工跑一次记录结论。

- [ ] **步骤 7：Commit**

```bash
git add internal/trakt/api_ext.go internal/trakt/api_ext_test.go internal/trakt/live_probe_test.go docs/superpowers/specs/2026-12-19-trakt-two-way-sync-design.md
git commit -m "feat(trakt): 扩展双向同步所需 API 客户端"
```

---

### 任务 2：本地已看与播放进度分离（schema v17）

**文件：**
- 修改：`pkg/scrape/store.go`、`pkg/scrape/model.go`
- 适配调用点：`internal/ui/agent.go:342-347`、`internal/ui/local.go`（`Played` 读取）、`internal/daemon/daemon.go:1269-1316`
- 测试：`pkg/scrape/store_test.go`

**交付物：** `play_history` 新增独立 `watched / watched_at`，迁移旧 95% 数据；重看保留已看并可同时有进度。

- [ ] **步骤 1：编写失败测试**

在 `pkg/scrape/store_test.go` 新增：
- `TestSchemaV16ToV17MigratesWatched`：用旧 schema 创建 DB（或先建 v16 行），插入 movie A `position=100,duration=100` 与 movie B `position=40,duration=100`，`Open` 后：A `WatchInfo{Watched:true}` 且 `position==0`、B `Watched:false` 且 `position==40`。
- `TestSetProgressMarksWatchedAtThreshold`：`SetProgress(id, 95, 100)` 后 `ProgressBatch` 返回 `Watched=true`、`position==0`；`SetProgress(id, 94, 100)` 后 `Watched=false`、`position==94`。
- `TestRewatchKeepsWatchedAndProgress`：已看电影再 `SetProgress(id, 30, 100)` → `Watched==true`、`position==30`、`ContinuePage` 包含该条目；`SetItemWatched(id, false)` 后 `Watched==false` 且进度清空。
- `TestSetItemWatchedDoesNotUseFullPosition`：`SetItemWatched(id, true)` 后 `Watched=true`、`position==0`，不进入继续观看；`SetSeriesWatched` 对每集同样生效；`ClearProgress` 只清进度保留 `Watched`。

- [ ] **步骤 2：运行确认失败**

`go test ./pkg/scrape -run 'TestSchemaV16ToV17MigratesWatched|TestSetProgressMarksWatchedAtThreshold|TestRewatchKeepsWatchedAndProgress|TestSetItemWatchedDoesNotUseFullPosition' -v` → FAIL（字段/行为不存在）。

- [ ] **步骤 3：实现 schema v17 与模型**

- `schemaVersion = 17`；`Open()` 迁移：
  - `ALTER TABLE play_history ADD COLUMN watched INTEGER NOT NULL DEFAULT 0`
  - `ALTER TABLE play_history ADD COLUMN watched_at INTEGER NOT NULL DEFAULT 0`
  - `UPDATE play_history SET watched=1, watched_at=updated_at, position=0 WHERE duration > 0 AND position >= duration * 0.95`
- `WatchInfo` 增加 `Watched bool`、`WatchedAt int64`（`json:"watched,omitempty"`、`json:"watched_at,omitempty"`）；`Played()` 返回 `w.Watched`。
- `ProgressBatch` 扫描 `h.watched, h.watched_at` 填充；`Progress(itemID)` 保持返回当前位置/时长（不改变签名）。
- `SetProgress` 在 `duration > 0 && position >= duration*0.95` 时写 `watched=1, watched_at=now, position=0`，仍保留 `duration`；否则仅更新 position/duration/updated_at，不改 `watched`。
- `SetItemWatched(true)`：`watched=1, watched_at=now, position=0`（保留或按 runtime 设 duration）；`SetItemWatched(false)`：`watched=0, watched_at=0, position=0, duration=0`。
- `SetSeriesWatched` 对每集执行同等语义（去掉时清 watched 与进度）。
- `ClearProgress(itemID)`：`UPDATE play_history SET position=0, duration=0 WHERE item_id=?`，若 `watched=0` 可删除行；不得清除 `watched=1`。
- 适配 `internal/ui/agent.go` 等处 `WatchInfo{...}` 构造：用 `Watched` 标志或阈值判定填充；保证 `go build ./...`。

- [ ] **步骤 4：运行测试通过并全量回归**

`go test ./pkg/scrape ./internal/ui ./internal/daemon -count=1` 与 `go build ./...` → PASS。

- [ ] **步骤 5：Commit**

```bash
git add pkg/scrape/store.go pkg/scrape/model.go pkg/scrape/store_test.go internal/ui/agent.go internal/ui/local.go internal/daemon/daemon.go
git commit -m "feat(scrape): 分离已看状态与播放进度以支持重看"
```

---

### 任务 3：用户评分与 Trakt 同步元数据存储

**文件：**
- 创建：`pkg/scrape/sync_store.go`
- 修改：`pkg/scrape/store.go`（schema 增加表）
- 测试：`pkg/scrape/sync_store_test.go`

**交付物：** `item_user_ratings` 与 `trakt_sync_meta/items/outbox/conflicts/series_backfill` 表及 store API，以及按 TMDB 定位全部本地副本的查询。

- [ ] **步骤 1：编写失败测试**

`pkg/scrape/sync_store_test.go`：
- `TestUserRatingRoundTrip`：`SetUserRating(id, 9)` → `UserRating(id)==9`；`SetUserRating(id, 0)` 清除；越界（0/11）返回错误。
- `TestOutboxCoalescesByEntityField`：同一 `(entity, field)` 连续 `EnqueueOutbox` 两次值 5→10，`Outbox()` 只有一条且 `value=10, changed_at` 为第二次时间；`DeleteOutbox` 可删除。
- `TestSyncStateResetClearsOnlyTraktTables`：写入 meta/sync item/outbox/conflict/backfill 后 `ResetTraktSyncState()` 全部清空，但 `play_history`/`items`/`item_user_ratings` 保留。
- `TestStoreSyncMappingMultipleCopies`：两个 library 各有一个同 TMDB 电影、同剧同集的两个 episode 副本；`LocalItemsForEntity("movie:123")` 返回两个 id；`LocalItemsForEntity("episode:456:1:2")` 返回两个 id（按 show TMDB + 季集匹配）。
- `TestBackfillStateRoundTrip`：按 `(library_id, series_key)` upsert pending → done/dismissed 读取一致。

- [ ] **步骤 2：运行确认失败**

`go test ./pkg/scrape -run 'TestUserRating|TestOutbox|TestSyncState|TestStoreSyncMapping|TestBackfillState' -v` → FAIL（未定义）。

- [ ] **步骤 3：实现表与 store API**

在 `Open()` 的 schema 执行中创建设计文档 §4.1 的 5 张 `trakt_sync_*` 表及 `item_user_ratings`（使用 `CREATE TABLE IF NOT EXISTS`，含 `trakt_sync_items` 唯一主键 `entity`、`trakt_outbox UNIQUE(entity, field)`、`trakt_series_backfill PRIMARY KEY(library_id, series_key)`）。模型类型放 `pkg/scrape/sync_store.go`：

```go
type SyncItem struct { Entity string; LocalItemID int64; Kind string; TMDBID int64; Season, Episode int; TraktID int64
    BaseWatched bool; BaseProgress float64; BaseRating int; BaseSyncedAt int64
    RemoteWatched bool; RemoteWatchedAt int64; RemoteProgress float64; RemoteProgressAt int64
    RemoteRating int; RemoteRatedAt int64; LocalOnlyWatched bool; UpdatedAt int64 }
type OutboxEntry struct { ID int64; Entity, Field, Op string; Value float64; ChangedAt int64; LocalItemID int64 }
type ConflictRecord struct { ID int64; Entity, Field, LocalValue, RemoteValue string; LocalAt, RemoteAt int64; Resolution, ResolvedValue string; CreatedAt, ResolvedAt int64 }
type BackfillRecord struct { LibraryID int64; SeriesKey string; SeriesTMDB int64; WatermarkSeason, WatermarkEpisode int; State string; UpdatedAt int64 }
```

方法（签名锁定）：

```go
func (s *Store) UserRating(itemID int64) (int, error)
func (s *Store) SetUserRating(itemID int64, rating int) error // 0 clears, 1..10 stores; else error
func (s *Store) UserRatings(itemIDs []int64) (map[int64]int, error)
func (s *Store) SyncMeta(key string) (string, error)
func (s *Store) SetSyncMeta(key, value string) error
func (s *Store) DeleteSyncMeta(key string) error
func (s *Store) GetSyncItem(entity string) (*SyncItem, error) // nil,nil when missing
func (s *Store) UpsertSyncItem(it SyncItem) error
func (s *Store) DeleteSyncItem(entity string) error
func (s *Store) ListSyncItems() ([]SyncItem, error)
func (s *Store) Outbox() ([]OutboxEntry, error)
func (s *Store) EnqueueOutbox(entity, field, op string, value float64, at int64, localItemID int64) error
func (s *Store) DeleteOutbox(entity, field string) error
func (s *Store) ClearOutbox() error
func (s *Store) AddConflict(c ConflictRecord) (int64, error)
func (s *Store) PendingConflicts() ([]ConflictRecord, error)
func (s *Store) ResolveConflict(id int64, resolution, resolvedValue string, at int64) error
func (s *Store) ListConflicts(limit int) ([]ConflictRecord, error)
func (s *Store) LocalItemsForEntity(entity string) ([]int64, error)
func (s *Store) UpsertBackfill(b BackfillRecord) error
func (s *Store) ListBackfill() ([]BackfillRecord, error)
func (s *Store) ResetTraktSyncState() error
```

`LocalItemsForEntity` 解析 `movie:<tmdb>` → `items.kind='movie' AND tmdb_id=?`；`episode:<show>:<s>:<e>` → join series (`items.kind='series' AND tmdb_id=show`) 的 episodes 匹配 season/episode（series key）。每个方法使用参数化 SQL，`ON CONFLICT` upsert。

- [ ] **步骤 4：运行测试通过**

`go test ./pkg/scrape -count=1` → PASS。

- [ ] **步骤 5：Commit**

```bash
git add pkg/scrape/store.go pkg/scrape/sync_store.go pkg/scrape/sync_store_test.go
git commit -m "feat(scrape): 新增用户评分与 Trakt 同步元数据存储"
```

---

### 任务 4：纯合并函数与策略配置

**文件：**
- 创建：`internal/traktsync/types.go`、`internal/traktsync/settings.go`、`internal/traktsync/merge.go`
- 测试：`internal/traktsync/merge_test.go`、`internal/traktsync/settings_test.go`

**交付物：** 不依赖 IO 的冲突决策核心；全部策略与默认值的表驱动测试。

- [ ] **步骤 1：编写失败的合并测试**

`merge_test.go` 表驱动（给定 `Baseline`、`RemoteState`、`[]OutboxEntry`、`Settings`，断言 `Decision.Local` / `Decision.Push` / `Decision.Conflict`）：

- `TestMergeOnlyOneSideChanges`：仅本地 outbox → 产生推送、不冲突；仅远端相对 baseline 变化 → 产生本地应用、不推送。
- `TestMergeProgressFarthestBothOrders`：基准 0%。场景 A：本地 outbox progress=5 at T1，远端 progress=10 at T2 → 本地应用 10，无推送；场景 B：本地 5 at T2，远端 10 at T1 → 仍应用 10（最远），无推送。`latest` 策略下场景 B 推送 5；等百分比时取时间新者；`local`/`remote`/`ask` 分别断言（ask 返回 Conflict pending 且 Local/Push 为空）。
- `TestMergeProgressResetAllowed`：`Op="reset_progress", value=5`、远端 60、`AllowReset=true` → 推送 5 覆盖；`AllowReset=false` → 远端 60 获胜并记录冲突。
- `TestMergeProgressClear`：本地 `Op="clear"` `field="progress"`、`AllowReset=true` → 本地清进度并推送清除；`AllowReset=false` 只清本地并记录冲突。
- `TestMergeWatchedPolicies`：双方变化（本地 clear，远端 watched）在 `watched_wins` 下保留已看并推历史（或不推送远端已存在）；在 `latest` 下比较时间；单边本地 clear（远端未变）会推送 remove；`ask` 挂起。
- `TestMergeKeepsWatchedAndNewerRewatchProgress`：基线已看；本地新 progress=10（时间晚于远端 watched）与远端 watched 不冲突 → 本地保留已看且推送进度；本地新 watched 事件（时间 ≥ 进度时间）→ 清除进度；已看标志与进度可同时为真。
- `TestMergeRatingPolicies`：`latest` 取新时间、`local`/`remote`/`ask`；取消评分（0）按同一策略。
- `TestSettingsDefaultsAndRoundTrip`：`DefaultSettings()` 值精确等于规格默认；`ParseSettings(map)` 缺键取默认、非法策略值报错、`FormatSettings` 可往返。

- [ ] **步骤 2：运行确认失败**

`go test ./internal/traktsync -run 'TestMerge|TestSettings' -v` → 包/类型不存在失败。

- [ ] **步骤 3：实现 types / settings / merge**

锁定接口与常量：

```go
type ProgressPolicy string // "farthest" | "latest" | "local" | "remote" | "ask"
type WatchedPolicy string  // "watched_wins" | "latest" | "local" | "remote" | "ask"
type RatingPolicy string   // "latest" | "local" | "remote" | "ask"
type BackfillPolicy string // "ask" | "off" | "local" | "sync"

type Settings struct {
    Enabled bool
    IntervalMinutes int
    Progress ProgressPolicy
    Watched WatchedPolicy
    Rating RatingPolicy
    AllowReset bool
    SeriesBackfill BackfillPolicy
}
func DefaultSettings() Settings // Enabled=true, Interval=15, Progress=farthest, Watched=watched_wins, Rating=latest, AllowReset=true, SeriesBackfill=ask

func MovieEntity(tmdb int64) string              // "movie:<tmdb>"
func EpisodeEntity(show int64, s, e int) string  // "episode:<show>:<s>:<e>"

type Baseline struct { Watched bool; WatchedAt int64; Progress float64; Rating int }
type RemoteState struct { Watched bool; WatchedAt int64; Progress float64; ProgressAt int64; Rating int; RatedAt int64 }
type LocalApply struct { Watched *bool; WatchedAt int64; ClearProgress bool; ProgressPercent *float64; ProgressAt int64; Rating *int; RatingAt int64; LocalOnlyWatched *bool }
type PushOp struct { Field, Op string; Value float64 } // field: watched|progress|rating; op: set|clear|reset_progress
type Conflict struct { Entity, Field, LocalValue, RemoteValue string; LocalAt, RemoteAt int64; Resolution string }
type Decision struct { Local LocalApply; Push []PushOp; Conflict *Conflict; Baseline Baseline }
func Merge(entity string, base Baseline, remote RemoteState, outbox []scrape.OutboxEntry, s Settings) Decision
```

`internal/traktsync` 导入 `pkg/scrape` 复用 `scrape.OutboxEntry`（不重复定义类型）。合并规则按规格 §6.1–6.4；百分比 `Progress` 为 0–100；无冲突则 `Resolution=""`，自动裁决可写 `auto:<policy>`（供引擎落冲突记录）。`settings.go` 键名与规格 §4.4 一致，`ParseSettings(kv map[string]string) (Settings, error)` / `FormatSettings(Settings) map[string]string`。

- [ ] **步骤 4：运行测试通过**

`go test ./internal/traktsync -count=1` → PASS。

- [ ] **步骤 5：Commit**

```bash
git add internal/traktsync/types.go internal/traktsync/settings.go internal/traktsync/merge.go internal/traktsync/merge_test.go internal/traktsync/settings_test.go
git commit -m "feat(traktsync): 冲突合并纯函数与同步策略配置"
```

---

### 任务 5：本地变更捕获、旧 scrobble 所有权与同步设置读写

**文件：**
- 修改：`internal/daemon/daemon.go`、`internal/daemon/trakt.go`、`internal/daemon/scrape.go`
- 创建：`internal/daemon/traktsync.go`（本任务只放设置读写/触发辅助）
- 测试：`internal/daemon/traktsync_test.go`

**交付物：** 本地播放进度/已看/评分变更写入 outbox；双向同步开启时停用旧实时 scrobble，关闭时恢复。

- [ ] **步骤 1：编写失败测试**

`internal/daemon/traktsync_test.go`（参考现有 daemon 测试搭 `scrape.Open` 临时库 + fake App/Player，或把 hook 抽成可单测函数）：
- `TestSyncSettingsDefaultsAndSave`：`TraktSyncSettings()` 返回默认值；`TraktSaveSyncSettings` 写 SQLite settings 并可回读；非法策略返回错误。
- `TestLocalWatchedEnqueuesOutbox`：开同步后 `LocalWatched(id, true)` 入队 `entity="movie:<tmdb>", field="watched", op="set", value=1`；`false` 入队 `op="clear"`；剧集标记展开为每集 outbox；未匹配 TMDB 不入队。
- `TestLocalProgressEnqueuesOutbox`：模拟播放进度 `position=30,duration=100` 保存后入队 `progress,set,value=30`；达到 95% 时入队 `watched,set` 且清 progress outbox；`fromStart` 开始播放后再保存进度时 `op="reset_progress"`。
- `TestLocalUserRatingEnqueuesOutbox`：`EditLocalItem` 修改个人评分 → `rating,set,value=8`；清除 → `rating,clear`。
- `TestSyncOwnsScrobble`：同步开时 `startTraktScrobble` 返回 nil/不启动 scrobble；关闭后恢复旧行为（mock 客户端断言调用）。

- [ ] **步骤 2：运行确认失败**

`go test ./internal/daemon -run 'TestSyncSettings|TestLocalWatchedEnqueues|TestLocalProgressEnqueues|TestLocalUserRatingEnqueues|TestSyncOwnsScrobble' -v` → FAIL。

- [ ] **步骤 3：实现 hooks 与设置**

- 在 `internal/daemon/traktsync.go` 实现 `TraktSyncSettings() traktsync.Settings`、`TraktSaveSyncSettings(traktsync.Settings) error`，读写 SQLite settings `trakt.sync.*`（复用 `traktClient` 的 store 获取方式；无本地库时返回错误）。
- 新增 daemon 辅助 `syncSettings(st)` 与 `enqueueTraktChange(st, it, field, op, value, at)`：把本地 item 映射为 entity（movie TMDB / 剧集按 series TMDB+season+episode；未匹配返回并计数）；调用 `st.EnqueueOutbox`。
- 在 `daemon.go` 播放进度回调（`SetProgress` 调用处）：进度保存后按百分比入队 `progress.set`（若本次播放 `fromStart` 且尚未发过重置，则用 `reset_progress`）；达到阈值时清 progress outbox 并入队 watched.set（`SetProgress` 已写 watched=1）。播放中节流每 10 秒一次。
- `LocalWatched`（含 `SetSeriesWatched`）：已看/取消已看入队 watched.set/clear；剧集展开为每集。
- `EditLocalItem`（`internal/daemon/scrape.go:389`）：读取旧个人评分与新值，变化时入队 rating.set/clear。
- `startTraktScrobble`：当 `TraktSyncSettings().Enabled` 为真时返回 nil（或调用处判断），旧实时 scrobble 停用；关闭时保持原逻辑。`traktPushWatched` 在同步开启时也停止直接推送（改由引擎）。
- 引擎应用远端值时直接调用 store 方法，不经过这些 hooks（天然不回环）。

- [ ] **步骤 4：运行测试通过**

`go test ./internal/daemon -count=1` 与 `go build ./...` → PASS。

- [ ] **步骤 5：Commit**

```bash
git add internal/daemon/traktsync.go internal/daemon/traktsync_test.go internal/daemon/daemon.go internal/daemon/trakt.go internal/daemon/scrape.go
git commit -m "feat(daemon): 捕获本地同步变更并移交 Trakt 写入所有权"
```

---

### 任务 6：同步引擎增量循环（拉取→合并→应用→推送→基线）

**文件：**
- 创建：`internal/traktsync/engine.go`、`internal/traktsync/remote.go`
- 测试：`internal/traktsync/engine_test.go`

**交付物：** `Engine.RunOnce(ctx)` 完整增量同步；单飞、退避、回环保护、按 TMDB 更新所有本地副本、进度活动条目暂缓。

- [ ] **步骤 1：编写失败测试**（`Engine` 依赖 `*scrape.Store` + `Remote` 接口 + `Now func() time.Time`；用临时 SQLite + `fakeRemote` 驱动）

`engine_test.go` 必须覆盖：
- `TestEngineRemoteApplyDoesNotEcho`：远端有已看电影 → `RunOnce` 后本地 watched=true、`Outbox()` 为空；再跑一次 `RunOnce` 零推送零本地写。
- `TestEngineProgressConflictNoRegression`：先本地 outbox 5% → 远端已有 10% → `RunOnce` 默认 `farthest`：远端不被写成 5%，本地应用到 10%；反向（本地 10%，远端 5%）→ 推送 10%。
- `TestEnginePushAndBaselineUpdate`：本地 watched/rating/进度 outbox 批量推送（断言 fakeRemote 收到的请求）；成功后 outbox 清空、baseline 等于推送值。
- `TestEngineRemoteRemovals`：远端 history/playback/ratings 快照中消失 → 本地取消已看/清进度/清评分（无本地 outbox 时）。
- `TestEngineAppliesRemoteToAllLocalCopies`：同 TMDB 两个副本电影（时长 100 与 200）远端进度 40% → 两个副本分别 position 40 / 80；已看与评分同时更新两个副本。
- `TestEngineDefersActivePlayback`：`Options.ActiveEntity` 为当前播放实体时，远端进度不覆盖本地；结束后下一轮应用。
- `TestEngineRetainsOutboxOnError`：fakeRemote 返回 429/500 → outbox 保留、`last_error` 记录、下次成功补推。
- `TestEngineAccountMismatchResets`：meta 中账号 A、远端 `AccountID()` 为 B → 清空同步元数据、不推送旧 outbox、状态要求首次同步。

- [ ] **步骤 2：运行确认失败**

`go test ./internal/traktsync -run TestEngine -v` → FAIL。

- [ ] **步骤 3：实现 `Remote` 接口与 `Engine`**

`remote.go` 锁定接口（由 `*trakt.Client` 薄适配器实现，测试用 fake）：

```go
type Remote interface {
    AccountID(ctx context.Context) (string, error)
    LastActivities(ctx context.Context) (*trakt.LastActivities, error)
    History(ctx context.Context, page, limit int, startAt time.Time) ([]trakt.HistoryEvent, int, error)
    Playback(ctx context.Context, page, limit int) ([]trakt.PlaybackEntry, int, error)
    DeletePlayback(ctx context.Context, id int64) error
    Ratings(ctx context.Context, page, limit int) ([]trakt.RatingItem, int, error)
    AddHistory(ctx context.Context, h trakt.History) error
    RemoveHistory(ctx context.Context, h trakt.History) error
    SetRatings(ctx context.Context, updates []trakt.RatingUpdate) error
    RemoveRatings(ctx context.Context, targets []trakt.RatingUpdate) error
    Scrobble(ctx context.Context, m trakt.Media, action string, progress float64) error // action="pause" 用于推送未看完进度
}
```

`Engine`：

```go
type Options struct { Store *scrape.Store; Remote Remote; Now func() time.Time; Log *slog.Logger; ActiveEntity func() string }
type Summary struct { Pulled, Applied, Pushed, Conflicts, Skipped int }
func New(opts Options) *Engine
func (e *Engine) RunOnce(ctx context.Context, s Settings) (Summary, error)
func (e *Engine) Status() SyncStatus // last_sync_at, last_error, pending, pending_conflicts, syncing
```

`RunOnce` 流程按规格 §5.2：单飞（已有运行中直接返回）；AccountID 校验（不符调 `ResetTraktSyncState` 并返回需首次同步错误）；读 outbox + sync items；用 `LastActivities` 对比 meta `last_activities` 决定拉取 history（全量分页 diff 远端历史存在集以发现删除；无具体季集的整剧级已看事件展开为本地该剧已知集，排除 S00）/playback（全量快照 diff）/ratings；更新 `trakt_sync_items` 远端字段与 baseline 快照；按 `LocalItemsForEntity` 构建每实体合并；调用 `Merge`；本地应用（`SetItemWatched`/`SetProgress`/`SetUserRating` 直接 store 写，不走 daemon hooks；`local_only_watched` 写入 sync item；进度 0–100 换算各副本 duration）；推送（history add/remove 批量分块，progress 用 `Scrobble(...,"pause",pct)`，清除用 `DeletePlayback`（需要 Trakt playback ID：从该实体最新 playback snapshot 取；缺失时回退为仅本地清除并记录）；ratings 批量）；成功后更新 baseline/删除对应 outbox/冲突记录写入；更新 meta `last_activities`/`last_sync_at`；失败保留 outbox 并设置 last_error。推完后再比对一次 last_activities，最多收敛一轮。

- [ ] **步骤 4：运行测试通过**

`go test ./internal/traktsync -count=1` → PASS。

- [ ] **步骤 5：Commit**

```bash
git add internal/traktsync/remote.go internal/traktsync/engine.go internal/traktsync/engine_test.go
git commit -m "feat(traktsync): 实现双向同步增量引擎"
```

---

### 任务 7：首次同步预览、冲突挂起/裁决、账号断开清理

**文件：**
- 修改：`internal/traktsync/engine.go`
- 测试：`internal/traktsync/engine_test.go`（或新增 `initial_test.go`）

**交付物：** 首次启用前预览与确认流程；`ask` 冲突待确认列表与 `ResolveConflict`；断开/换绑清理。

- [ ] **步骤 1：编写失败测试**

- `TestInitialPreviewDoesNotMutate`：`first_sync_done=false` 时 `Preview(ctx, s)` 返回 `{WatchedRemote, WatchedLocal, ProgressConflicts, RatingConflicts, Unmatched, BackfillSeries, BackfillEpisodes}` 计数且本地 DB/sync 表无任何写入；`RunOnce` 返回 `ErrInitialSyncPending`。
- `TestConfirmInitialMergesUnionAndPushesLocalOnly`：本地已看 A、Trakt 已看 B → 确认后 A、B 都本地已看，只有 A 推 Trakt；进度按 `farthest`、评分按 `latest`；写 baseline、`first_sync_done=true`。
- `TestAskConflictBlocksOnlyThatField`：`progress=ask` 双端变化 → 冲突 pending 记录，该字段不本地应用/不推送，其它实体正常同步；`ResolveConflict(id,"remote")` 或 `("local")` 后下一轮收敛并清 pending。
- `TestConflictLogRecordsAutomaticResolution`：`farthest` 自动裁决写一条 `resolution=auto:farthest`、`resolved_value=10` 的冲突记录（`ListConflicts` 可读）。
- `TestAccountSwitchResetsSyncState` / `TestDisconnectClearsSyncMetadata`：见审查重点 4；断开调用 `ResetTraktSyncState`、停同步但保留本地媒体库/评分。

- [ ] **步骤 2：运行确认失败**

`go test ./internal/traktsync -run 'TestInitial|TestConfirm|TestAskConflict|TestConflictLog|TestAccountSwitch|TestDisconnect' -v` → FAIL。

- [ ] **步骤 3：实现**

- 扩展 `Engine`（锁定签名）：
  ```go
  type Preview struct {
      WatchedRemote, WatchedLocal, ProgressConflicts, RatingConflicts int
      Unmatched, BackfillSeries, BackfillEpisodes int
      Examples []string // 冲突/补齐示例，供预览弹出展示
  }
  var ErrInitialSyncPending = errors.New("trakt: initial sync confirmation required")
  func (e *Engine) Preview(ctx context.Context, s Settings) (*Preview, error)
  func (e *Engine) ConfirmInitial(ctx context.Context, s Settings) error
  func (e *Engine) ResolveConflict(ctx context.Context, id int64, choice string) error // local|remote|farthest|latest
  ```
  `Preview` 只读远端 + 本地构造计数与样例；`ConfirmInitial` 写初始 baseline 并按首次规则 merge/push，置 `first_sync_done=true`；`RunOnce` 检查 `first_sync_done`，未完成返回 `ErrInitialSyncPending`。
- 冲突：Merge 返回 `Resolution=pending` 时写 `trakt_conflicts` 且跳过该字段应用/推送；`ResolveConflict` 将选择写回 outbox/本地并标记 resolved；自动裁决也写 conflict 记录（`resolution=auto:<policy>`、resolved_value）。
- 账号：`Engine.RunOnce/Preview` 校验 `AccountID` 与 meta `trakt_account_id`；不一致调用 `ResetTraktSyncState` 并返回 `ErrInitialSyncPending`；`ResetAll()` 供断开时调用；meta 键 `device_id`、`trakt_account_id`、`first_sync_done`、`last_activities`、`last_sync_at`。
- `Status()` 汇总 pending outbox、pending conflicts、last sync/error、first_sync_done。

- [ ] **步骤 4：运行测试通过**

`go test ./internal/traktsync -count=1` → PASS。

- [ ] **步骤 5：Commit**

```bash
git add internal/traktsync/engine.go internal/traktsync/initial_test.go internal/traktsync/engine_test.go
git commit -m "feat(traktsync): 首次同步预览确认与冲突裁决流程"
```

---

### 任务 8：剧集历史集补齐

**文件：**
- 创建：`internal/traktsync/backfill.go`
- 测试：`internal/traktsync/backfill_test.go`

**交付物：** 候选检测、三种处理（仅本地/标记并同步/忽略）、策略 `ask|off|local|sync`，并接入引擎 watched 应用与首次确认之后。

- [ ] **步骤 1：编写失败测试**

- `TestBackfillDetectsEarlierUnwatchedEpisodes`：剧集本地有 S01E01–E05（另加 S00E01 特别篇），E05 变成已看 → 候选为 E01–E04（不含 S00E01）；E01 已看时只包含 E02–E04。
- `TestBackfillAskOnlyRegistersPending`：`series_backfill=ask` → 写 `trakt_series_backfill(state=pending)`，不修改 `play_history`、不产生 outbox；`off` 什么都不写。
- `TestBackfillLocalMarksWithoutPush`：resolve `local` → E01–E04 `watched=1`、`local_only_watched=1`、无 outbox；随后远端拉取（这些集不在 Trakt history）不会把它们清除；本地 `LocalWatched(false)` 后可清除。
- `TestBackfillSyncMarksAndPushes`：resolve `sync` → 本地已看 + watched.set outbox；引擎推送批量 history 后基线一致。
- `TestBackfillDismissAndWatermark`：resolve `dismiss` → `state=dismissed`；相同水位不重复提示；出现 S01E08 已看时（E06/E07 未看）重新登记 pending。
- `TestBackfillPolicyAuto`：`local`/`sync` 策略在事件发生时直接自动执行；未匹配 TMDB 的集只本地标记并计入 Skip，不推送。
- `TestBackfillOnFirstSyncConfirm`：首次预览含候选计数；确认后（ask 策略）登记 pending，不自动改。

- [ ] **步骤 2：运行确认失败**

`go test ./internal/traktsync -run TestBackfill -v` → FAIL。

- [ ] **步骤 3：实现 `backfill.go` 并接入引擎**

- 新增 Store 查询（在 `pkg/scrape/sync_store.go` 或 `store.go`）：`SeriesEpisodesByKey(libraryID, seriesKey) ([]Item, error)`（按 season, episode 排序；排除 season<=0）与 `WatchedState(itemID) (bool, error)`（如已有则复用 `ProgressBatch`）。
- `backfill.go` 接口：

```go
type BackfillCandidate struct { LibraryID int64; SeriesKey string; SeriesTMDB int64; WatermarkSeason, WatermarkEpisode int; Earlier []int64 }
func DetectBackfill(st *scrape.Store, itemID int64, s Settings) (*BackfillCandidate, error) // 已看事件调用
func ApplyBackfill(ctx context.Context, e *Engine, candidate BackfillCandidate, choice string) error // local|sync|dismiss
func (e *Engine) BackfillCandidates() ([]BackfillCandidate, error)
func (e *Engine) ResolveBackfill(ctx context.Context, libraryID int64, seriesKey, choice string) error // local|sync|dismiss
```

- 检测：用已看单集所属 series（`series_key`/`library_id`）查 `< (season,episode)` 的本地集，排除 `season<=0`，过滤未看（`Played()==false`）；过滤掉 `local_only_watched=1` 或已看；空候选不登记；按 `(library_id, series_key)` upsert pending watermark，相同或更低水位且已 dismissed 不重复提示；水位升高重新 pending。
- 执行：`local` → 对每集 `SetItemWatched(true)` + `SetSyncItem(local_only_watched=true, base_watched=true)`；`sync` → 同上但不设 `local_only_watched`，并 `EnqueueOutbox(entity,"watched","set",1,now,id)`；`dismiss` → state=dismissed。
- 引擎接入：`Merge` 得出 watched 变 true 并本地应用后（增量与首次确认后），调用检测并按策略处理（ask 登记 / off 跳过 / local|sync 自动 Apply）；在 `Preview` 中统计候选供首次预览。

- [ ] **步骤 4：运行测试通过**

`go test ./internal/traktsync -count=1` → PASS。

- [ ] **步骤 5：Commit**

```bash
git add internal/traktsync/backfill.go internal/traktsync/backfill_test.go internal/traktsync/engine.go pkg/scrape/sync_store.go
git commit -m "feat(traktsync): 剧集历史集补齐"
```

---

### 任务 9：Daemon 生命周期与 HTTP API

**文件：**
- 修改：`internal/daemon/traktsync.go`、`internal/daemon/trakt.go`、`internal/ui/trakt.go`、`internal/ui/server.go`
- 测试：`internal/ui/trakt_test.go`（或新增 `trakt_sync_test.go`）、`internal/daemon/traktsync_test.go`

**交付物：** 同步器随 daemon 启动/配置变更启停，事件触发（防抖/定时/手动）；Backend 与 HTTP API 完整；断开 Trakt 清理同步状态。

- [ ] **步骤 1：编写失败测试**

`internal/ui/trakt_sync_test.go`（fakeBackend 增加对应字段/方法）：
- `TestTraktSyncSettingsAPI`：`GET /api/trakt/sync` 返回默认策略 JSON；`PUT /api/trakt/sync` 保存并返回更新后状态；非法策略 400。
- `TestTraktSyncRunEndpoint`：`POST /api/trakt/sync/run` 调 Backend 并返回同步状态；冲突中/未首次确认时返回对应 code。
- `TestTraktSyncConflictsAPI`：`GET /api/trakt/sync/conflicts` 列出 pending/历史；`POST /api/trakt/sync/conflicts/{id}/resolve` 校验 body `{"choice":"local|remote|farthest|latest"}`。
- `TestTraktSyncBackfillAPI`：`GET /api/trakt/sync/backfill` 返回候选；`POST /api/trakt/sync/backfill/{library}/{series}/resolve` 校验 `{"choice":"local|sync|dismiss"}`。
- `TestTraktStatusIncludesSync`：`GET /api/trakt/status` 包含 `sync` 摘要。
- 断言 `TraktDisconnect` 后 fakeBackend 记录到 `ResetTraktSyncState` 调用。

`internal/daemon/traktsync_test.go` 补充：
- `TestSyncTriggerDebounceAndInterval`：本地变更后 3–5 秒防抖最多触发一次；定时器按 `IntervalMinutes` 触发（用可注入 ticker/clock）；`IntervalMinutes=0` 仅手动/事件触发。
- `TestTraktDisconnectClearsSync`。

- [ ] **步骤 2：运行确认失败**

`go test ./internal/ui -run 'TestTraktSync|TestTraktStatusIncludesSync' -v` → FAIL。

- [ ] **步骤 3：实现 daemon 生命周期与 API**

- `internal/daemon/traktsync.go`：`startTraktSync()` / `configureTraktSync(cfg)`（连接状态、启用开关、间隔变化时重建 timer）；`traktSyncEngine()` 构造 `traktsync.Engine{Store: d.local.Load(), Remote: traktRemote{d.traktClient(st)}, ...}`；`ActiveEntity()` 返回当前本地播放条目的 entity；订阅本地 hooks 触发 `RequestSync()`（带防抖）；`TraktDisconnect` 成功后 `st.ResetTraktSyncState()` 并停同步器；`TraktSaveSettings` 改凭证/换账号时清空同步状态（由引擎账号校验或此处直接 Reset）。
- Backend 接口（`internal/ui/server.go`）新增（`internal/ui` 直接导入 `internal/traktsync` 的共享类型；`fakeBackend` 同步补齐）：
  ```go
  TraktSyncSettings() traktsync.Settings
  SaveTraktSyncSettings(traktsync.Settings) error
  TraktSyncRun() error
  TraktSyncPreview(ctx context.Context) (*traktsync.Preview, error)
  TraktConfirmInitialSync(ctx context.Context) error
  TraktSyncConflicts() ([]traktsync.Conflict, error)
  ResolveTraktSyncConflict(id int64, choice string) error
  TraktBackfillCandidates() ([]traktsync.BackfillCandidate, error)
  ResolveTraktBackfill(libraryID int64, seriesKey, choice string) error
  ```
- `TraktStatus` 增加 `Sync *SyncSummary`（`json:"sync,omitempty"`）：enabled、syncing、last_sync_at、last_error、pending、pending_conflicts、backfill_candidates、needs_initial_sync。
- `internal/ui/trakt.go` 注册路由：`GET/PUT /api/trakt/sync`、`POST /api/trakt/sync/run`、`GET /api/trakt/sync/preview`、`POST /api/trakt/sync/confirm`、`GET /api/trakt/sync/conflicts`、`POST /api/trakt/sync/conflicts/{id}/resolve`、`GET /api/trakt/sync/backfill`、`POST /api/trakt/sync/backfill/{library}/{series}/resolve`（路径参数解析与校验）。
- 事件：同步完成/冲突变化发布 `trakt` 事件（`d.publishTrakt()`），让 Flutter 状态刷新。

- [ ] **步骤 4：运行测试通过**

`go test ./internal/ui ./internal/daemon -count=1` 与 `go build ./...` → PASS。

- [ ] **步骤 5：Commit**

```bash
git add internal/daemon/traktsync.go internal/daemon/traktsync_test.go internal/daemon/trakt.go internal/ui/trakt.go internal/ui/trakt_sync_test.go internal/ui/server.go internal/ui/server_test.go
git commit -m "feat(trakt): 同步器生命周期与设置/冲突/补齐 API"
```

---

### 任务 10：Flutter 设置页（Trakt 双向同步 UI）

**文件：**
- 修改：`app/lib/core/models/trakt.dart`、`app/lib/features/settings/trakt_page.dart`、`app/lib/core/i18n/translations/zh.dart`、`en.dart`
- 测试：`app/test/trakt_sync_test.dart`

**交付物：** Trakt 设置页新增双向同步区：开关、间隔、三个策略、allow_reset、series_backfill、立即同步、状态/错误、首次预览确认弹窗、待确认冲突列表、冲突记录、剧集补齐候选列表。

- [ ] **步骤 1：编写失败 widget 测试**

`app/test/trakt_sync_test.dart`（参考 `trakt_page_test.dart` 的 ProviderScope + fake API 模式）：
- `TestSyncSectionDefaults`：连接状态 + 同步状态存在时渲染「双向同步」开关、间隔 15、进度策略「最远进度优先」、已看策略「已看优先」、评分策略「最新评价优先」、「从头播放允许重置进度」开启、「剧集历史集补齐」=「询问」。
- `TestSyncPolicyChangeSaves`：切换进度策略为「最近播放优先」并保存 → 断言 PUT `/api/trakt/sync` body 对应 `progress_policy="latest"`。
- `TestInitialPreviewDialog`：`needs_initial_sync=true` 时显示预览摘要（X/Y/Z 计数）与确认/取消按钮；点击「确认」POST `/api/trakt/sync/confirm`，取消不发请求。
- `TestConflictResolveButtons`：pending 冲突显示本机 5:00 / Trakt 10:00，点击「采用 Trakt」POST `.../conflicts/{id}/resolve` body `{"choice":"remote"}`。
- `TestBackfillActions`：补齐候选行显示「仅本地标记 / 标记并同步 / 忽略」并调用 resolve 接口对应 choice。
- `TestSyncStatusError_zh`：`sync.last_error` 以错误样式显示；立即同步按钮 loading/禁用状态正确。

- [ ] **步骤 2：运行确认失败**

`cd app && flutter test test/trakt_sync_test.dart` → FAIL（控件不存在）。

- [ ] **步骤 3：实现模型与 UI**

- `trakt.dart`：扩展 `TraktStatus`（`sync` 摘要）、新增 `TraktSyncSettings`、`TraktSyncPreview`、`TraktConflict`、`TraktBackfillCandidate` 及 `fromJson/toJson`。
- `trakt_page.dart`：在连接状态下方增加「双向同步」区（`SettingsSection`）：
  - 开关（首次打开时先 GET preview 并弹确认框展示计数，确认后 PUT enabled=true + POST confirm；取消不发）
  - 间隔下拉（5/15/30/60/仅手动）、三个策略下拉（文案与 §8.1 一致）、allow_reset 开关、series_backfill 下拉
  - 立即同步按钮（调用 `api/trakt/sync/run`，完成后刷新 status/providers）、状态行（上次同步、待推送、待确认冲突、错误）
  - 待确认冲突列表（逐条选择本地/Trakt/最远/最新 → resolve）；冲突记录列表（显示「本机 05:00 vs Trakt 10:00 → 采用 Trakt 10:00」）
  - 剧集补齐候选列表（每剧显示，三个按钮）
- i18n：zh/en 新增全部文案键（`settings.traktSync*`、`settings.traktPolicy*` 等），确保不存在缺失键（对照现有 i18n 完整性测试/ `Translations` 检查）。

- [ ] **步骤 4：运行测试通过与静态检查**

`cd app && flutter analyze && flutter test test/trakt_sync_test.dart` → PASS。

- [ ] **步骤 5：Commit**

```bash
git add app/lib/core/models/trakt.dart app/lib/features/settings/trakt_page.dart app/lib/core/i18n/translations/zh.dart app/lib/core/i18n/translations/en.dart app/test/trakt_sync_test.dart
git commit -m "feat(ui): Trakt 双向同步设置与冲突/补齐界面"
```

---

### 任务 11：个人评分界面与内置网页设置页补齐

**文件：**
- 修改：`app/lib/features/local/edit_metadata_dialog.dart`、`app/lib/features/detail/detail_page.dart`、`app/lib/core/models/media.dart`（本地 item 模型 `userRating`）、`internal/ui/local.go`（item JSON/编辑接口）、`internal/ui/web/app.js`、`index.html`、`i18n.js`、`internal/daemon/scrape.go`
- 测试：`app/test/edit_metadata_test.dart`（或已有测试文件）、`internal/ui/local_test.go`

**交付物：** 「我的评分」独立于 TMDB 评分可编辑并驱动 Trakt 评分同步；网页设置页可查看/修改双向同步策略与状态。

- [ ] **步骤 1：编写失败测试**

- Go `internal/ui/local_test.go`：`TestLocalItemJSONIncludesUserRating`（`user_rating` 字段返回 0/空或 1–10）、`TestEditMetadataUserRatingOnly`（请求只改 `user_rating` 不覆盖 TMDB `rating`）。
- Flutter `edit_metadata_dialog` 测试：显示「TMDB 评分」与「我的评分」两个输入/字段；输入 8 提交后请求 body 包含 `user_rating: 8`，不把 `rating` 改为 8。
- 详情页测试：已有个人评分时显示个人评分（与 TMDB 评分分开渲染）。
- Web：`node --check` + 手动 smoke 检查 AI 同步设置控件保存 body 含 `trakt.sync.*`。

- [ ] **步骤 2：运行确认失败**

`go test ./internal/ui -run 'TestLocalItemJSONIncludesUserRating|TestEditMetadataUserRatingOnly' -v`；`cd app && flutter test ...` → FAIL。

- [ ] **步骤 3：实现**

- `pkg/scrape/model.go` / `store.go`：本地 item JSON `user_rating`（`UserRating(itemID)`）；编辑接口接受 `meta.UserRating *int`（nil = 不改，0 = 清除，1–10 设置），`SetItemMetadata` 不再把 TMDB `rating` 当个人评分；`EditLocalItem` 同时走任务 5 的 rating outbox hook（`UserRating` 变化时入队）。
- Flutter：`MediaItem` 增加 `userRating`；元数据弹窗把现有「评分」改为「TMDB 评分」，新增「我的评分」（0/空=未评分，1–10 校验）；详情页单独显示个人评分；i18n zh/en。
- Web 设置页：Trakt 页新增双向同步状态与基础设置（开关、间隔、三个策略、立即同步、首次确认按钮）；`app.js` 的 Trakt 加载/保存逻辑调用 `/api/trakt/sync`；i18n.js 英文映射补齐；`node --check` 通过。完整冲突/补齐列表在 Flutter，Web 至少显示数量与错误。

- [ ] **步骤 4：运行测试通过**

`go test ./internal/ui ./internal/daemon -count=1`、`cd app && flutter analyze && flutter test`、`node --check internal/ui/web/app.js internal/ui/web/i18n.js` → PASS。

- [ ] **步骤 5：Commit**

```bash
git add pkg/scrape/model.go pkg/scrape/store.go internal/ui/local.go internal/daemon/scrape.go app/lib/features/local/edit_metadata_dialog.dart app/lib/features/detail/detail_page.dart app/lib/core/models/media.dart app/lib/core/i18n/translations internal/ui/web
git commit -m "feat: 个人评分独立编辑与网页设置同步入口"
```

---

### 任务 12：文档、回归验证与真实环境冒烟

**文件：**
- 修改：`CHANGELOG.md`、`STATE.md`、`HANDOFF.md`、`docs/superpowers/specs/2026-12-19-trakt-two-way-sync-design.md`（记录实现结论与 API 实测）

**交付物：** 全量测试绿；真实 Trakt 账号冒烟记录；文档同步。

- [ ] **步骤 1：全量验证**

```bash
go build ./...
GOOS=linux GOARCH=amd64 go build ./...
go vet -unsafeptr=false ./...
go test -count=1 ./...
cd app && flutter analyze && flutter test
node --check internal/ui/web/app.js internal/ui/web/i18n.js
```

预期：全部 PASS。

- [ ] **步骤 2：真实 Trakt 冒烟（需用户已连接 Trakt 账号或提供测试 token）**

手工核对：
0. 内置应用连接：点「连接 Trakt」→ 浏览器授权 → 经 `https://auth.meowflix.easytidy.net/oauth/trakt/callback` 跳回本机成功页 → 状态已连接；再测自定义 Client ID（自己在 Trakt Development 应用里登记同一 Redirect URI）。
1. 首次开启双向同步 → 预览计数 → 确认；本地与 Trakt 已看并集合并；已有本地已看被推送；Trakt 旧历史被拉回。
2. 双设备/模拟双设备：A 停在 5 分钟、C 停在 10 分钟（先 C 后 A 与先 A 后 C 两种顺序）→ 两端最终 10 分钟。
3. 重看：已看条目看到 10% → 两端保留已看且进度同步；看完后进度清空。
4. 剧集补齐：Trakt 仅有 S01E05 → 设置页出现候选 → 分别验证「仅本地标记」「标记并同步」「忽略」。
5. 断开 Trakt → 同步元数据清空；重连重新预览。
6. 关闭双向同步 → 旧实时 scrobble 恢复。
把结果与偏差记录到规格/STATE。

- [ ] **步骤 3：更新 CHANGELOG / STATE / HANDOFF**

- `CHANGELOG.md` `[Unreleased]` 增加 Added/Changed/Fixed 条目（双向同步、冲突策略、重看进度并存、剧集补齐、个人评分分离）。
- `STATE.md` 更新进度、schema v17、已知限制（API 实测结论、未做项）。
- `HANDOFF.md` 记录 `trakt.sync.*` 键、API 路由、数据表、排障（rate limit、token refresh、首次预览）、Trakt Production 应用/Cloudflare Worker 部署（`auth.meowflix.easytidy.net`、`TRAKT_CLIENT_ID`）与手动验证命令。

- [ ] **步骤 4：Commit**

```bash
git add CHANGELOG.md STATE.md HANDOFF.md docs/superpowers/specs/2026-12-19-trakt-two-way-sync-design.md
git commit -m "docs: 记录 Trakt 双向同步实现与验证"
```

---

## 依赖顺序与并行说明

- 任务 0（PKCE 登录/内置 Client ID/Cloudflare 回调）是所有真实 Trakt 连接的前置；任务 1 可与任务 2/3 并行（无代码依赖，仅规格 §14 结论影响推送细节）。
- 任务 2 → 任务 3 → 任务 4 可顺序/并行（3 独立于 2 的表；4 仅依赖类型）。
- 任务 5 依赖 2/3/4；任务 6 依赖 3/4/5（Remote 接口来自任务 1）；任务 7/8 依赖 6；任务 9 依赖 5/6/7/8；任务 10/11 依赖 9；任务 12 最后。
- 每个任务结束都保持 `go build ./...` 与受影响包测试通过。
