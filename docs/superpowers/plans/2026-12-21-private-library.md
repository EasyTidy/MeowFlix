# 私密媒体库（含 schema v20 基础）实现计划

> **面向 AI 代理的工作者：** 必需子技能：使用 subagent-driven-development（推荐）或 executing-plans 逐任务实现此计划。步骤使用复选框（`- [ ]`）语法来跟踪进度。

**目标：** 按 `docs/superpowers/specs/2026-12-21-private-library-adult-mcp-stream-design.md` 交付私密媒体库：schema v20 全量迁移、条目私密标记、本机 UI 解锁（Windows Hello/密码）、可配置自动锁定且不打断播放、锁定态隐藏所有入口，以及 `private.*` 配置与 `/api/private/*` 接口。

**架构：** 持久化在 `pkg/scrape`（`items.is_private`、`libraries/media_sources.adult` 与 v20 新表）；锁状态与凭据在 `internal/private`（内存状态机 + DPAPI 加密的 `private.auth`）；Windows Hello 在 `internal/winhello`（构建标签隔离）；HTTP 只在 `internal/ui/private.go` 注册到本机回环路由，过滤下沉到 `scrape.Visibility`；daemon 实现 Backend 方法并在 `now_playing` 遮蔽锁定的私密条目。

**技术栈：** Go（`go.mod`）、`modernc.org/sqlite`、`golang.org/x/crypto/argon2`（go.sum 已有，改为直接依赖）、Windows `CryptProtectData` syscall（不新增第三方依赖）、Flutter 设置页（`app/lib/features/settings`）。

**规格：** `docs/superpowers/specs/2026-12-21-private-library-adult-mcp-stream-design.md`（§2 配置、§3 数据模型、§4 私密媒体库、§9 错误码、§10 实现落点、§11 验收 1–6）

**前置：** 无（本计划是其余四份计划的前置：schema v20 全部表/列在这里一次性建好）。

## 全局约束

- `private.enabled` 默认 `false`；`private.auto_lock_minutes` 默认 `10`，允许 `0..1440`（0 = 不自动锁）；`private.hide_when_locked` 固定 `true`。
- 不做磁盘静态加密；v1 仅访问控制，文档与设置页如实说明威胁模型。
- 解锁只允许本机回环 UI；`/api/private/*` 不进入 `agentRoutes`，LAN 监听器一律 404；MCP 无解锁工具。
- 密码长度 ≥ 6；Argon2id（time=1, memory=64MB, threads=4, keyLen=32）+ 16 字节随机盐；连续 5 次失败锁定 30 秒（指数退避上限 5 分钟）。
- 私密条目对 AI/MCP **v1 永远不可见**（无论是否解锁）；对普通查询默认排除，显式解锁的 UI 请求才放行。
- 锁定不打断正在播放：不停止/不暂停/不关播放器；已开始队列继续；已签发流继续到 TTL/结束；`now_playing` 对 AI 遮蔽私密条目标题与 id。
- 私密条目：不写 NFO/海报、不读写 Trakt、日志/通知标题显示 `[私密]` 或省略。
- 每步结束 `go build ./... && go test ./...` 通过；提交用 Conventional Commits（`feat(private):`、`feat(scrape):`、`test(private):` 等中文说明）。

## 审查重点（Review Focus）

1. 锁定态泄露：未解锁时私密条目仍出现在列表/计数/随机/继续观看/搜索建议/详情/播放历史/口味画像 —— T2 的 `TestPrivateVisibilityFilters`、T5 的 `TestLockedHidesPrivateEverywhere`。
2. AI 绕过：解锁后或带 `source=local&id=` 直接访问时，`/api/agent/*` 与 MCP 仍能读到/播放私密条目 —— T6 的 `TestAgentNeverSeesPrivate`、`TestAgentNowPlayingMasksPrivateWhenLocked`。
3. 锁定接口暴露到局域网或未做限速 —— T4 的 `TestPrivateRoutesLoopbackOnly`、`TestPrivateUnlockRateLimit`。
4. 锁定打断播放或误清进度 —— T7 的 `TestLockDoesNotInterruptPlayback`。
5. 解锁弹性：重启/锁屏/关闭开关后仍保持解锁，或密码以明文/可逆形式落盘 —— T3 的 `TestPrivateManagerStartupLocked`、`TestPrivateAuthFileNoPlaintext`、T7 的 `TestLockTriggers`。

---

## 文件结构

| 文件 | 责任 |
|---|---|
| `pkg/scrape/store.go`、`model.go`（改） | schemaVersion 19→20；建 `items.is_private/is_adult`、`libraries.adult`、`media_sources.adult`、`adult_meta`、`external_watches`、`cinema_clips`；`Visibility` 与查询过滤 |
| `pkg/scrape/privacy.go`（新） | `SetPrivate`、`PrivateByID` 等条目标记读写 |
| `pkg/scrape/model.go`（改） | `Visibility{IncludePrivate, IncludeAdult}`；`Query.Visibility`；`Item.Private/Adult` 字段与扫描 |
| `internal/config/config.go`（改） | `PrivateConfig{Enabled, AutoLockMinutes, HideWhenLocked}`、默认值、`Validate()` |
| `internal/private/`（新） | `manager.go`（锁状态机/空闲计时/限速）、`password.go`（Argon2id）、`authfile.go` + `authfile_windows.go`/`authfile_other.go`（DPAPI/0600） |
| `internal/winhello/`（新） | `hello_windows.go`（`UserConsentVerifier`）、`hello_other.go`（不可用）；可注入 `VerifyFunc` 供测试 |
| `internal/ui/private.go`（新） | `/api/private/*` 本机路由与 handler |
| `internal/ui/server.go`、`server_test.go`（改） | `Backend` 接口新增私密方法；`putConfig` 增加 `private` 分支；fake 补齐；`routes()` 注册 `privateRoutes` |
| `internal/daemon/private.go`（新）、`daemon.go`、`library.go`、`local.go`、`playback_queue.go` 等（改） | 初始化 Manager；实现 Backend 私密方法；本地查询传入 UI Visibility；未解锁拒绝私密条目播放/创建会话 |
| `internal/ui/agent.go`（改） | agent 查询强制不含私密；`now_playing` 锁定遮蔽；详情返回 `not_found` |
| `internal/daemon/sources.go`（改） | Stream Bridge 签发前拒绝锁定私密条目（`private_locked`）；已签发流不因上锁失效 |
| `app/lib/features/settings/`（改/新） | 设置页「私密媒体库」区块（解锁/上锁/密码/Hello/自动锁定/立即上锁） |
| `internal/i18n/`（改） | 中英文案键 |

---

### Task 1：schema v20 迁移与 Visibility 基础

**文件：**
- 修改：`pkg/scrape/store.go:22`（`schemaVersion`）、`Open()` 迁移段、`model.go`
- 新建：`pkg/scrape/migrate_v20_test.go`、`pkg/scrape/visibility_test.go`
- 新建：`pkg/scrape/privacy.go`

- [ ] **步骤 1：写失败的迁移测试**

```go
// pkg/scrape/migrate_v20_test.go
func TestMigrateV19ToV20(t *testing.T) {
	// 先用旧 schema 建一个 v19 库（const 旧 schema + PRAGMA user_version=19），插一条 items。
	// Open 后断言：
	// - user_version == 20
	// - items 有 is_private / is_adult 列且旧条目为 0
	// - libraries / media_sources 有 adult 列
	// - 新表 adult_meta / external_watches / cinema_clips 存在
	// - 再次 Open 幂等不报错
}

func TestVisibilityFilters(t *testing.T) {
	st := newTestStore(t) // 复用 store_test.go 的辅助
	mustInsert(t, st, Item{Key: "a", Kind: KindMovie, Title: "Normal"})
	mustInsert(t, st, Item{Key: "b", Kind: KindMovie, Title: "Secret", Private: true})
	mustInsert(t, st, Item{Key: "c", Kind: KindMovie, Title: "Adult", Adult: true})
	items, total, err := st.ListItems(Query{})
	if err != nil || total != 1 || items[0].Title != "Normal" { /* 默认两者都隐藏 */ }
	items, total, _ = st.ListItems(Query{Visibility: Visibility{IncludePrivate: true, IncludeAdult: true}})
	if total != 3 { /* 显式放行 */ }
	items, total, _ = st.ListItems(Query{Visibility: Visibility{IncludePrivate: true}})
	if total != 2 { /* 仅放行私密，成人仍隐藏 */ }
	// 同样断言 RandomItem、Counts(libraryID, vis)、GenreCounts(libraryID, vis)、ContinuePage(libraryID, start, limit, vis)
}
```

- [ ] **步骤 2：运行** `go test ./pkg/scrape -run 'TestMigrateV19ToV20|TestVisibilityFilters' -v`，预期 FAIL（schema 仍为 19 / 列不存在）。

- [ ] **步骤 3：实现**
  - `model.go`：新增 `type Visibility struct{ IncludePrivate bool; IncludeAdult bool }`；`Query` 增加 `Visibility Visibility` 字段；`Item` 增加 `Private bool \`json:"private,omitempty"\``、`Adult bool \`json:"adult,omitempty"\``；`Library`、`MediaSourceRow` 增加 `Adult bool`（JSON/YAML `adult`）。
  - `store.go`：`schemaVersion = 20`；在 `Open()` 所有现有 ALTER 之后追加幂等迁移：
    - `items`: `is_private INTEGER NOT NULL DEFAULT 0`、`is_adult INTEGER NOT NULL DEFAULT 0`；
    - `libraries`、`media_sources`: `adult INTEGER NOT NULL DEFAULT 0`；
    - `CREATE TABLE IF NOT EXISTS adult_meta (...)`、`external_watches (...)`、`cinema_clips (...)`（严格照规格 §3 的列定义与索引 `idx_items_flags`、`idx_cinema_clips_kind`、`idx_external_watches_*`）。
  - `queryWhere`：`if !q.Visibility.IncludePrivate { where = append(where, "items.is_private = 0") }`；`if !q.Visibility.IncludeAdult { where = append(where, "items.is_adult = 0") }`（注意所有引用处列名带表别名或统一用 `items.`，现有 SQL 为单表无别名，保持 `items.` 前缀）。
    - 计数/聚合查询（`Counts(libraryID, vis ...Visibility)`、`GenreCounts(libraryID, vis ...Visibility)`、`Continue(libraryID, limit, vis ...Visibility)`、`ContinuePage(libraryID, start, limit, vis ...Visibility)`）加同款条件；variadic 默认隐藏两个标记；`RandomItem(q Query)` 继续用 `queryWhere`。
  - 更新 `itemInsertSQL` / `execItem` / `scanItem` / `itemColumns`：读写 `is_private`、`is_adult`；Upsert 冲突时不覆盖已有 `is_private`/`is_adult`（`ON CONFLICT ... DO UPDATE` 的 SET 列表里不含这两列）。
  - `privacy.go`：`func (s *Store) SetPrivate(ids []int64, private bool) error`（事务批量 UPDATE）、`func (s *Store) SetAdult(ids []int64, adult bool) error`、`func (s *Store) ItemFlags(id int64) (private, adult bool, err error)`（`sql.ErrNoRows` → `ErrItemNotFound`）。
  - 更新所有调用 `Counts`/`GenreCounts`/`Continue` 的现有测试与 fake，保持默认行为不变（存量条目两个标记为 0）。

- [ ] **步骤 4：运行** `go build ./... && go test ./pkg/scrape -run 'TestMigrateV19ToV20|TestVisibilityFilters' -v` 与 `go test ./...`，预期 PASS。

- [ ] **步骤 5：Commit**

```bash
git add pkg/scrape
git commit -m "feat(scrape): schema v20 基础表与条目可见性过滤"
```

---

### Task 2：可见性贯穿 UI 与 agent 接口

**文件：**
- 修改：`internal/ui/local.go`、`internal/ui/library.go`、`internal/ui/agent.go`、`internal/ui/playlists.go`、`internal/daemon/library.go`（以及所有构造 `scrape.Query` 的地方）
- 测试：`internal/ui/private_visibility_test.go`（新）、`internal/ui/agent_test.go`

- [ ] **步骤 1：写失败测试**

```go
// internal/ui/private_visibility_test.go
func TestLockedHidesPrivateEverywhere(t *testing.T) {
	// fakeBackend 的 LocalLibrary 使用真实临时 Store，含 1 条普通 + 1 条私密条目。
	// 1) h.b.PrivateUnlocked() 返回 false 时：
	//    GET /api/local/items?source=local 不含私密标题；
	//    GET /api/local/search?q=Secret 返回空；
	//    GET /api/local/random 不会返回私密条目（循环多次）；
	//    GET /api/local/item/{privateID} → 404；
	//    POST /api/local/item/{privateID}/play（或现有播放端点）→ 403 private_locked；
	// 2) PrivateUnlocked()=true 后同样的请求能返回私密条目。
}

func TestAgentNeverSeesPrivate(t *testing.T) {
	// 无论 PrivateUnlocked() 为 true 还是 false：
	// GET /api/agent/search?search=Secret、/candidates、/item?source=local&id=privateID
	// 以及 /api/agent/taste、/api/agent/history 都不含私密条目；
	// POST /api/agent/play 对私密 id 返回 400/404（不启动播放，不返回 private_locked 细节）。
}

func TestAgentNowPlayingMasksPrivateWhenLocked(t *testing.T) {
	// fakeBackend LocalNowPlaying 返回 ItemID=privateID, Title="Secret"。
	// PrivateUnlocked=false → GET /api/agent/now_playing 返回 200、playing=true，JSON 不含 "Secret" 与私密 id，含 "private":true；
	// PrivateUnlocked=true → 仍遮蔽（v1 私密对 AI 永远不可见）。
}
```

- [ ] **步骤 2：运行** `go test ./internal/ui -run 'TestLockedHidesPrivateEverywhere|TestAgentNeverSeesPrivate|TestAgentNowPlayingMasksPrivateWhenLocked' -v`，预期 FAIL。

- [ ] **步骤 3：实现**
  - `ui.Backend` 新增 `PrivateUnlocked() bool`、`PrivateStatus() PrivateStatus`、`PrivateUnlock(method, password string) error`、`PrivateLock() error`、`PrivateSetPassword(oldPassword, newPassword string) error`、`PrivateSetHello(enabled bool) error`、`PrivateReset() error`（接口一次定义齐，daemon 与 fakeBackend 都补齐；后续任务实现细化）。定义 `type PrivateStatus struct{ Enabled, Locked, HelloAvailable, HelloEnabled bool; AutoLockMinutes int; LastActivity int64 }`。
  - 本机 UI 所有 `scrape.Query` 构造处统一经 helper `h.vis(r)`：`scrape.Visibility{IncludePrivate: h.b.PrivateUnlocked(), IncludeAdult: true}`；所有 `Counts/GenreCounts/Continue/ContinuePage` 调用传同样 Visibility。
  - 详情 handler 取到条目后，若 `it.Private && !h.b.PrivateUnlocked()` 返回 404；播放/创建播放会话/删除等写操作返回 403 `private_locked`（错误码 `writeAgentErr`/`writeErr` 现有样式）。
  - agent 侧（`agent.go` 与 `internal/agent` 查询构造）固定 `Visibility{}`（两项都 false）且不因解锁放宽；`agentItem` 对 local 私密条目返回 404 `not_found`；`agentPlay` 对私密 id 返回 `not_playable`/`not_found`（不泄露存在性）；`agentNowPlayingSnapshot` 在 `PrivateUnlocked()==false` 或条目 `Private` 时遮蔽（新增 `agent.NowPlaying.Private bool \`json:"private,omitempty"\``，清空 `ID/Title`，保留 `Playing/Private`）。
  - 日志/通知：本地条目日志输出经 `displayTitle(it)` helper，私密返回 `[私密]`。

- [ ] **步骤 4：运行** `go test ./internal/ui ./internal/daemon ./internal/agent ./...`，预期 PASS。

- [ ] **步骤 5：Commit**

```bash
git add internal/ui internal/daemon internal/agent
git commit -m "feat(ui): 私密条目默认隐藏并阻止 agent 访问"
```

---

### Task 3：配置与 `internal/private` 状态机

**文件：**
- 修改：`internal/config/config.go`
- 新建：`internal/config/private_test.go`、`internal/private/{manager.go,password.go,authfile.go,authfile_windows.go,authfile_other.go,manager_test.go}`

- [ ] **步骤 1：写失败测试**

```go
// internal/config/private_test.go
func TestPrivateConfigDefaultsAndValidate(t *testing.T) {
	c := Default()
	if c.Private.Enabled || c.Private.AutoLockMinutes != 10 || !c.Private.HideWhenLocked { t.Fatal(...) }
	for _, bad := range []int{-1, 1441} {
		c.Private.AutoLockMinutes = bad
		if err := c.Validate(); err == nil { t.Fatalf("auto_lock_minutes=%d should fail", bad) }
	}
	c.Private.AutoLockMinutes = 0
	if err := c.Validate(); err != nil { t.Fatal(err) }
}

// internal/private/manager_test.go
func TestPrivateManagerStartupLocked(t *testing.T) { /* New(dir) → Status().Locked==true */ }
func TestPrivatePasswordRoundTrip(t *testing.T) {
	// SetPassword("secret") 后再 New(dir) 加载：VerifyPassword 正确/错误；auth 文件不含明文 "secret"
}
func TestPrivateUnlockRateLimit(t *testing.T) {
	// 连续 5 次错误密码后第 6 次返回 ErrRateLimited；时钟前推 31s 后可再试
}
func TestPrivateAutoLock(t *testing.T) {
	// 注入时钟：auto_lock_minutes=10，Unlock 后 9 分钟仍 unlocked，10 分钟后 Locked()==true；0 表示不自动锁
}
```

- [ ] **步骤 2：运行** `go test ./internal/config ./internal/private -v`，预期 FAIL。

- [ ] **步骤 3：实现**
  - `config.go`：`Config` 增加 `Private PrivateConfig \`yaml:"private" json:"private"\``；`type PrivateConfig struct{ Enabled bool \`yaml:"enabled" json:"enabled"\`; AutoLockMinutes int \`yaml:"auto_lock_minutes" json:"auto_lock_minutes"\`; HideWhenLocked bool \`yaml:"hide_when_locked" json:"hide_when_locked"\` }`；`Default()` 给 `{Enabled:false, AutoLockMinutes:10, HideWhenLocked:true}`；`Validate()` 加 0..1440；`Clone()` 自动覆盖。
  - `internal/private/password.go`：`HashPassword(pw string) (string, error)` 生成 `{"algo":"argon2id","salt":"...","time":1,"memory":65536,"threads":4,"keyLen":32,"hash":"..."}`；`VerifyPassword(pw, encoded string) (bool, error)`。
  - `authfile.go`：`type authRecord struct{ Version int; Password string; HelloEnabled bool }`；`loadAuth(dir) (*authRecord, error)` / `saveAuth(dir, *authRecord) error` 读写 `<configDir>/private.auth`；`authfile_windows.go` 用 `crypt32.dll` `CryptProtectData`/`CryptUnprotectData`（DPAPI CurrentUser）加解密文件内容；`authfile_other.go` 直接写并以 0600 权限。
  - `manager.go`：`type Manager` 字段 `mu, enabled bool, cfg AutoLock config, rec *authRecord, unlocked bool, lastActivity time.Time, fails int, lockedUntil time.Time, now func() time.Time, authDir string`。
    - `New(authDir string) (*Manager, error)` 加载 auth 记录，默认 `locked`。
    - `SetConfig(enabled bool, autoLockMinutes int)`（热重载调用；关闭私密库时上锁）。
    - `Status(helloAvailable bool) Status`、`Unlocked() bool`（内部先检查自动锁定超时并上锁）、`Touch()`、`Lock()`、`UnlockPassword(pw string) error`（限速+错误计数）、`UnlockHello() error`（若 `hello_enabled`）、`SetHelloEnabled(bool)`、`SetPassword(old, new string) error`、`Reset() error`（清空密码与 Hello，保留条目标记）、`HelloEnabled() bool`。
    - 错误哨兵：`ErrLocked`, `ErrInvalidPassword`, `ErrRateLimited`, `ErrNoPassword`, `ErrWeakPassword`, `ErrHelloUnavailable`。
  - 成功解锁时 `lastActivity=now()`；任何 `Touch()` 刷新计时。

- [ ] **步骤 4：运行** `go test ./internal/config ./internal/private ./...`，预期 PASS。

- [ ] **步骤 5：Commit**

```bash
git add internal/config internal/private
git commit -m "feat(private): 私密锁配置、Argon2id 凭据与自动锁定状态机"
```

---

### Task 4：`/api/private/*` 本机路由与 Windows Hello 封装

**文件：**
- 新建：`internal/winhello/{hello.go,hello_windows.go,hello_other.go,hello_test.go}`
- 新建：`internal/ui/private.go`、`internal/ui/private_test.go`
- 修改：`internal/ui/server.go`（`routes()` 注册、`putConfig` 加 `private` 分支）、`internal/daemon/private.go`

- [ ] **步骤 1：写失败测试**

```go
// internal/ui/private_test.go
func TestPrivateRoutes(t *testing.T) {
	// 1) 本机路由：GET /api/private/status → 200 JSON 含 enabled/locked/hello_available/hello_enabled/auto_lock_minutes/last_activity；
	//    POST /api/private/unlock {method:"password",password:"secret"} → 200 且 Status.locked=false；
	//    POST /api/private/lock → locked=true；
	//    POST /api/private/password 修改密码；POST /api/private/hello 开关 Hello。
	// 2) 错误密码 → 401 unlock_failed；连续 5 次后 → 429 rate_limited。
	// 3) LAN：用 NewLANHandler(...) 请求 /api/private/status、/api/private/unlock → 404。
	// 4) PUT /api/config 提交 private 段往返成功（GET 配置含 private）。
}

// internal/winhello/hello_test.go
func TestHelloUnavailableOnNonWindows(t *testing.T) {
	// !windows 构建：Available()==false，Verify() 返回 ErrUnavailable
}
```

- [ ] **步骤 2：运行** `go test ./internal/ui -run TestPrivateRoutes -v`，预期 FAIL（路由不存在）。

- [ ] **步骤 3：实现**
  - `internal/winhello`：Windows 构建文件用 syscall 调 `ole32`/`runtime` 或最小 COM 封装调用 `Windows.Security.Credentials.UI.UserConsentVerifier`（若实现成本高，先用 `powershell`/WinRT 桥接库不可引入第三方；实现 `Available()`、`Verify() error`，并暴露 `var VerifyFunc = Verify` 便于测试注入）；非 Windows 返回不可用。所有失败返回错误由上层降级为仅密码。
  - `internal/ui/private.go`：`type privateRoutes struct` 或 handler 方法：
    - `GET /api/private/status` | `POST /api/private/unlock`（method `password` 调 `b.PrivateUnlock("password", pw)`，method `hello` 先调 `winhello.Verify()`，成功后 `b.PrivateUnlock("hello", "")`）| `POST /api/private/lock` | `POST /api/private/password` | `POST /api/private/hello` | `POST /api/private/reset`。
    - 错误码映射：`ErrInvalidPassword` → 401 `unlock_failed`；`ErrRateLimited` → 429 `rate_limited`；`ErrWeakPassword`/`ErrNoPassword` → 400 `bad_request`；`ErrHelloUnavailable` → 409 `hello_unavailable`；成功返回最新 `status`。
    - 仅注册在 `routes()`（本机），**不要**放进 `agentRoutes`；LAN 路由表只调用 `agentRoutes` 所以自然 404。
    - 解锁成功后 `h.eventsHub` 广播 `{"type":"private","locked":false}`（若现有 EventHub 有通用广播方法；否则用 `Broadcast` 现有方法名，保持兼容）。
  - `server.go`：`putConfig` 的 section switch 增加 `case "private":`；保存后 `h.b.Reload()` 热重载让 daemon 的 Manager 读取新配置（关闭 enabled 时上锁）。
  - `daemon/private.go`：daemon 字段 `privateMgr *private.Manager`（在 daemon 初始化/Reload 时 `private.New(configDir)` 并 `SetConfig`）；实现 Backend 的 `Private*` 方法。config 目录取 `filepath.Dir(d.configPath)`。

- [ ] **步骤 4：运行** `go test ./internal/winhello ./internal/ui ./internal/daemon ./...`，预期 PASS。

- [ ] **步骤 5：Commit**

```bash
git add internal/winhello internal/ui internal/daemon
git commit -m "feat(private): 本机解锁接口与 Windows Hello 封装"
```

---

### Task 5：锁定态隐藏入口的 Store 层兜底、锁屏触发与串流拒绝

**文件：**
- 修改：`internal/daemon/private.go`、`internal/daemon/daemon.go`、`internal/daemon/sources.go`、`internal/ui/local.go`
- 新建：`internal/daemon/private_test.go`

- [ ] **步骤 1：写失败测试**

```go
// internal/daemon/private_test.go
func TestLockTriggers(t *testing.T) {
	// 1) 关闭 private.enabled → 立即上锁；2) 修改密码 → 上锁；3) Reload 不改解锁态但重启/新建 Manager → locked。
	// 注入时钟验证 auto_lock_minutes 到期自动上锁，Touch 刷新。
}
func TestSourceStreamTokenRejectsLockedPrivate(t *testing.T) {
	// 未解锁时对私密条目对应的来源路径签发 token → 返回 private_locked；
	// 解锁后签发成功；再次上锁后已签发的 token 调用 ServeSourceStream 仍可服务（不立即失效）。
}
```

- [ ] **步骤 2：运行** `go test ./internal/daemon -run 'TestLockTriggers|TestSourceStreamTokenRejectsLockedPrivate' -v`，预期 FAIL。

- [ ] **步骤 3：实现**
  - `daemon/daemon.go`：Windows 会话锁屏事件接入——在现有窗口/托盘消息处理处（`internal/window` 或 daemon 启动的 Windows 消息循环）注册 `WTSRegisterSessionNotification`，收到 `WTS_SESSION_LOCK` / 切换用户时调用 `privateMgr.Lock()`（无窗口消息循环时在 daemon 定时检查 `WTSQuerySessionInformation` 的会话状态，或在 `internal/window` 增加 `OnSessionLock(func())` 回调由 Flutter/宿主触发；计划内若现有 window 包无消息循环，使用轮询 `WTSRegisterSessionNotification` 不可行时改为 30s 轮询 session state 并在测试中注入 `lockTrigger func()`）。
  - `SourceStreamToken(id, path, ttl)`: 若 `privateMgr.Locked()` 且目标路径所属条目 `is_private=1`（按 source_id + path 查 `items` 的 paths JSON 或通过条目查询），返回 `private_locked` 错误；已签发的 Bridge token 不做锁检查（保持 4.4）。
  - `ui/local.go`：播放、创建会话、来源流 token 等写路径统一在锁定态拒绝私密条目（403 `private_locked`）。
  - 确保 `localHome`/`localShelves`/`localGenres`/`localCollections`/播放列表/进度统计全部带 Visibility（Task 2 已做查询层，这里补漏并加测试断言）。
  - 日志脱敏 `displayTitle` 覆盖 daemon 日志与事件广播。

- [ ] **步骤 4：运行** `go test ./internal/daemon ./internal/ui ./...`，预期 PASS。

- [ ] **步骤 5：Commit**

```bash
git add internal/daemon internal/ui
git commit -m "fix(private): 锁屏上锁与锁定态串流/播放入口拦截"
```

---

### Task 6：Agent/MCP 私密遮蔽收尾（含影院/播放状态占位）

**文件：**
- 修改：`internal/ui/agent.go`、`internal/agent/dto.go`、`internal/agent/dto_test.go`
- 测试：`internal/ui/agent_test.go`

- [ ] **步骤 1：写失败测试**（扩展已存在的 `TestAgentNowPlayingMasksPrivateWhenLocked`）：断言 JSON 形状 `{"playing":true,"private":true}` 且无 `id`/`title`；解锁后仍遮蔽；`item_detail` 对私密条目 404；`/api/agent/overview` 的本地 counts/genres 已排除私密；`/api/agent/history`、`/taste` 排除私密条目。

- [ ] **步骤 2：运行** `go test ./internal/ui -run TestAgent -v`，预期 FAIL。

- [ ] **步骤 3：实现** 按测试补齐 `agent.NowPlaying` DTO 的 `Private` 字段与遮蔽逻辑；overview 的 `Counts`/`GenreCounts` 调用传默认 Visibility（不含私密）；history 构建 `byTMDB` 的本地列表用默认 Visibility。

- [ ] **步骤 4：运行** `go test ./internal/ui ./internal/agent ./...`，预期 PASS。

- [ ] **步骤 5：Commit**

```bash
git add internal/ui/agent.go internal/agent
git commit -m "fix(agent): 私密条目从 overview/history/taste 中彻底排除"
```

---

### Task 7：Daemon 播放不被打断验证与设置页 UI

**文件：**
- 修改：`internal/app/app.go`（如需）、`internal/daemon/builtin_session.go`（如需：锁定时只读私有状态但会话照常推进；确保进度写入不因锁定被跳过）
- 新建：`internal/daemon/lock_playback_test.go`
- 修改：`app/lib/features/settings/settings_page.dart`、`app/lib/features/settings/private_page.dart`（新）、`app/lib/core/i18n/translations/{zh,en}.dart`、`app/test/private_settings_test.dart`（新）

- [ ] **步骤 1：写 Go 失败测试**

```go
// internal/daemon/lock_playback_test.go
func TestLockDoesNotInterruptPlayback(t *testing.T) {
	// 用现有 builtin session 测试辅助创建播放会话（条目可为私密且先解锁），
	// 调用 privateMgr.Lock() 后：
	// - 会话仍存在、now_playing 仍是该条目（LocalNowPlaying 非空）；
	// - 上报进度仍写入 play_history / 进度正常；
	// - 停止后再次创建该私密条目的会话被拒绝（private_locked）。
}
```

- [ ] **步骤 2：运行** `go test ./internal/daemon -run TestLockDoesNotInterruptPlayback -v`，预期 FAIL（或确认现有逻辑需要调整后失败）。

- [ ] **步骤 3：实现** 调整会话创建/推进逻辑：解锁时已创建的会话在锁定后不检查解锁态；仅「新建会话/播放私密条目」入口检查 `Unlocked()`。进度保存与停止不依赖解锁状态。

- [ ] **步骤 4：设置页 Flutter UI**
  - 新增 `app/lib/features/settings/private_page.dart`：`PrivateSettingsPage extends SettingsTab`，`sectionNames => const ['private']`；显示锁状态（请求 `GET /api/private/status`）、解锁（密码输入框 + Windows Hello 按钮，`hello_available` 才显示）、立即上锁、修改密码、重置、启用开关、自动锁定分钟数（0–1440）。
  - `settings_page.dart` 注册分类 `id: 'private'` 指向 `PrivateSettingsPage`。
  - 设置页与媒体库页监听私密状态变化：锁定后退出私密详情页（在路由/页面处理 403 `private_locked` 或 SSE `private` 事件时返回安全页）。
  - 新增 `app/test/private_settings_test.dart`：用 fake API 验证锁定时显示解锁按钮、隐藏私密入口、自动锁定输入写入 draft。
  - 运行 `flutter test test/private_settings_test.dart`（在 `app/` 目录，按项目现有 Flutter 测试命令）。

- [ ] **步骤 5：Commit**

```bash
git add internal/daemon app/lib app/test
git commit -m "feat(private): 锁定不打断播放与设置页私密媒体库面板"
```

---

### Task 8：验收收尾

- [ ] `go build ./... && go test ./...` 全绿；`grep -rn "is_private" pkg/scrape internal` 确认每个查询入口都经过 Visibility 或显式放行。
- [ ] 对照规格 §11 第 1–6 条逐项勾验；Windows 下实测一次 Windows Hello 解锁与密码解锁（Hello 不可用环境只测密码路径）；书面记录（如 `STATE.md`）未验证项。
- [ ] Commit 文档进度更新。
