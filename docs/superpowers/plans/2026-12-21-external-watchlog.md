# 观影记录（外部已看收藏）实现计划

> **面向 AI 代理的工作者：** 必需子技能：使用 subagent-driven-development（推荐）或 executing-plans 逐任务实现此计划。步骤使用复选框（`- [ ]`）语法来跟踪进度。

**目标：** 按 `docs/superpowers/specs/2026-12-21-private-library-adult-mcp-stream-design.md` §7 交付观影记录：独立 `external_watches` 表的增删改查、去重、TMDB 元数据补齐、应用内「观影记录」页，以及 MCP/CLI/AI Skill 的添加与查询能力（写入默认关闭开关）。

**架构：** 存储与业务规则在 `pkg/scrape/watchlog.go`（`Store` 方法，独立于 `items` 表）；daemon 提供 Backend 方法与 TMDB 补齐；HTTP 分两套路由：本机 UI `/api/external-watches*`（不受开关限制）与 agent `/api/agent/external-watches*`（写操作受 `agent.watchlog.enabled` + LAN `allow_watchlog` 控制）；`internal/mcp` 新增 4 个工具、`internal/agentclient` 映射、`cmd/meowflix lib watch` 子命令、`internal/agentskills/SKILL.md` 教 AI 何时调用；Flutter 新增独立页面与导航。

**技术栈：** Go（`modernc.org/sqlite`）；复用 `pkg/scrape.NewTMDB`（`SearchMovie`/`SearchTV`/`Movie`/`TV` 获取题材与海报字段）；Flutter `app/lib/features/`、`go_router`、Riverpod。

**规格：** `docs/superpowers/specs/2026-12-21-private-library-adult-mcp-stream-design.md`（§1、§2、§3、§7、§9、§10、§11 第 14 条）

**前置：** `docs/superpowers/plans/2026-12-21-private-library.md`（schema v20 的 `external_watches` 表、`Visibility` 过滤基础、Backend/LAN 扩展方式）；成人可见性沿用 `agent.include_adult`（成人刮削计划提供）。

## 全局约束

- 观影记录只在应用内展示：不写 Trakt、NFO、Emby/虚拟 Emby，不计入本地库数量/口味画像/播放历史；与 `items` 表无外键、不合并。
- `title` 必填；`kind` 默认 `movie`；`rating` 0–10（0=未评分）；`venue_kind` 仅 `cinema|streaming|tv|other|""`；`watched_at` 为 `YYYY-MM-DD` 或空。
- 去重：相同 `tmdb_id`（非 0）或相同 `title`+`year`（year=0 只比 title）且 `watched_at` 相同（或都为空）→ 不新建，返回已有记录并带 `duplicate:true`；`force:true` 或不同 `watched_at` 可重复记录。
- `agent.watchlog.enabled` 默认 `false`（只约束 AI/MCP 写工具；读工具默认可用）；`agent.lan.allow_watchlog` 默认 `false`；UI 手动接口不受开关限制。
- `agent.include_adult=false` 时，AI 列表/查询排除 `is_adult=1` 记录（写入允许并返回基础结果，后续列表不再返回）；私密媒体锁不影响观影记录（无文件媒体）。
- TMDB 补齐可选：未配置/未匹配/失败仍保存为 `match_state="unmatched"`；`is_adult=true` 时不自动走普通 TMDB（仅当用户显式提供 `tmdb_id` 时按 id 取）。
- 错误码：`watchlog_disabled` 403、`not_found` 404、`bad_request` 400；AI Skill 用中英文更新。
- 每步结束 `go build ./... && go test ./...` 通过；Conventional Commits（`feat(watchlog):` 等中文说明）。

## 审查重点（Review Focus）

1. 去重误判或漏判（不同年份/同名/无日期重复添加） —— T1 的 `TestWatchlogDedupe`。
2. AI 写开关关闭时仍可写、或 LAN 未开 allow_watchlog 可写 —— T3 的 `TestAgentWatchlogWriteGate`、`TestLANWatchlogGate`。
3. 观影记录泄露进本地库列表/口味画像/Trakt/NFO —— T1 的 `TestWatchlogIsolatedFromLibrary`、T4 的 `TestAgentWatchlogNotInTaste`。
4. 成人记录在 `agent.include_adult=false` 时出现在 AI 列表，或非法日期/评分导致 500 —— T1 的 `TestWatchlogValidation`、T3 的 `TestAgentWatchlogAdultVisibility`。
5. TMDB 网络失败阻塞添加 —— T2 的 `TestWatchlogCreateSurvivesTMDBFailure`。

---

## 文件结构

| 文件 | 责任 |
|---|---|
| `pkg/scrape/watchlog.go`（新） | `ExternalWatch` 模型、CRUD、去重、校验、筛选排序、过滤（adult） |
| `internal/config/config.go`（改） | `AgentWatchlogConfig{Enabled}`、`AgentLANConfig.AllowWatchlog`、默认与校验 |
| `internal/ui/external_watches.go`（新） | 本机 UI `/api/external-watches*` 路由与 handler |
| `internal/ui/external_watches_agent.go`（新） | agent `/api/agent/external-watches*` 路由与 handler（读写门控、成人过滤） |
| `internal/agent/watchlog.go`（新） | 请求/响应 DTO 与参数校验（`WatchlogInput`、`WatchlogFilter`） |
| `internal/daemon/watchlog.go`（新） | Backend 方法实现、TMDB 补齐、开关读取 |
| `internal/ui/server.go`、`server_test.go`（改） | `Backend` 接口新增方法、fake 补齐、路由注册 |
| `internal/mcp/tools.go`、`internal/agentclient/call.go`（改） | 4 个新工具与路由映射 |
| `cmd/meowflix/lib.go`（改） | `meowflix lib watch list|add|update|remove` |
| `internal/agentskills/SKILL.md`（改） | AI Skill 观影记录章节（中英文） |
| `app/lib/features/watchlog/`（新）、`app/lib/router.dart`、`app/lib/features/shell/nav_items.dart`（改） | 观影记录页、路由、侧/顶导航入口 |
| `app/lib/core/i18n/translations/{zh,en}.dart`（改） | 文案键 |

---

### Task 1：Store 层观影记录模型与 CRUD

**文件：** 新建 `pkg/scrape/watchlog.go`、`pkg/scrape/watchlog_test.go`。

- [ ] **步骤 1：写失败测试**

```go
func TestWatchlogDedupe(t *testing.T) {
	st := newTestStore(t)
	a, dup, err := st.CreateExternalWatch(ExternalWatch{Title: "Dune", Year: 2021, WatchedAt: "2026-12-01", Venue: "Cinema"})
	if err != nil || dup { t.Fatal(...) }
	_, dup, err = st.CreateExternalWatch(ExternalWatch{Title: "Dune", Year: 2021, WatchedAt: "2026-12-01"})
	if !dup { t.Fatal("same title+year+date should dedupe") }
	// 不同 watched_at → 新建；force=true → 新建；同 tmdb_id 不同标题同日期 → 去重
}
func TestWatchlogValidation(t *testing.T) {
	// title 为空、rating<0 或 >10、watched_at 非法格式、venue_kind 非法 → 返回错误
}
func TestWatchlogIsolatedFromLibrary(t *testing.T) {
	// Create 后：items 表无变化；ListItems/Counts/Continue/taste 相关查询不包含；GetItem(record.ID) 不命中
}
func TestWatchlogListFilters(t *testing.T) {
	// ListExternalWatches(WatchlogFilter{...})：query/year/venue_kind/favorite/from/to 过滤，按最近观看/评分/添加时间排序，分页
}
```

- [ ] **步骤 2：运行** `go test ./pkg/scrape -run TestWatchlog -v`，预期 FAIL（未定义）。

- [ ] **步骤 3：实现**
  - `type ExternalWatch struct { ID int64; Title string; Year int; Kind string; TMDBID int64; WatchedAt string; Venue, VenueKind string; Rating float64; Favorite bool; Note string; PosterPath, BackdropPath, Overview string; IsAdult bool; MatchState string; CreatedAt, UpdatedAt int64 }`（json 标签按规格字段名 `tmdb_id`、`watched_at`、`venue_kind`、`poster_path` 等）。
  - `func (s *Store) CreateExternalWatch(w ExternalWatch, force bool) (*ExternalWatch, bool, error)`：校验、去重（SQL：`WHERE (tmdb_id<>0 AND tmdb_id=?) OR (lower(title)=lower(?) AND year=? AND ...) AND watched_at=?` 精确按规格规则）、插入、返回记录与 `duplicate`。
  - `func (s *Store) GetExternalWatch(id int64) (*ExternalWatch, error)`、`UpdateExternalWatch(id int64, patch WatchlogPatch) (*ExternalWatch, error)`（只更新提供的字段）、`DeleteExternalWatch(id int64) error`、`ListExternalWatches(f WatchlogFilter) ([]ExternalWatch, int, error)`（`Query` 关键字 `query` 匹配 title/note；`limit` 默认 50 上限 200；排序 `watched_at|rating|added`）。
  - 所有字段用 SQLite 绑定参数；`is_adult` 过滤由 `WatchlogFilter.IncludeAdult bool` 控制（默认 false 在调用方显式设置；store 默认 `IncludeAdult=false` 时加 `AND is_adult=0`——与媒体库默认隐藏一致）。
  - 匹配本地条目辅助：`func (s *Store) MatchLocalItemsByTMDB(w []ExternalWatch) map[int64][]int64` 或在 UI 展示层现有搜索；此计划先实现 `func (s *Store) LocalItemsByTMDB(tmdbID int64) ([]int64, error)`（查 `items WHERE tmdb_id=? AND is_private=0`），供展示徽标。

- [ ] **步骤 4：运行** `go test ./pkg/scrape -run TestWatchlog -v`，预期 PASS。

- [ ] **步骤 5：Commit**

```bash
git add pkg/scrape/watchlog.go pkg/scrape/watchlog_test.go
git commit -m "feat(watchlog): 观影记录存储与去重规则"
```

---

### Task 2：配置、Backend 与 TMDB 补齐

**文件：** 修改 `internal/config/config.go`、`internal/ui/server.go`、`internal/ui/server_test.go`；新建 `internal/daemon/watchlog.go`、`internal/daemon/watchlog_test.go`、`internal/config/watchlog_test.go`。

- [ ] **步骤 1：写失败测试**

```go
// internal/config/watchlog_test.go：agent.watchlog.enabled 与 agent.lan.allow_watchlog 默认 false；往返序列化。
// internal/daemon/watchlog_test.go
func TestWatchlogCreateSurvivesTMDBFailure(t *testing.T) {
	// 注入返回错误的 metadata resolver；Create 仍成功，match_state="unmatched"、poster 为空。
}
func TestWatchlogEnrichMatched(t *testing.T) {
	// 注入 fake resolver 返回 tmdb_id=438631, poster="/p.jpg", overview=...；
	// 创建后记录 match_state="matched" 且字段补齐；is_adult=true 时不调用 resolver。
}
```

- [ ] **步骤 2：运行** `go test ./internal/config ./internal/daemon -run TestWatchlog -v`，预期 FAIL。

- [ ] **步骤 3：实现**
  - `config.go`：`AgentConfig` 增加 `Watchlog AgentWatchlogConfig \`yaml:"watchlog" json:"watchlog"\``；`AgentLANConfig` 增加 `AllowWatchlog bool \`yaml:"allow_watchlog" json:"allow_watchlog"\``；默认零值满足。
  - `ui.Backend` 增加：
    ```go
    AgentWatchlogEnabled() bool
    ExternalWatchCreate(in agent.WatchlogInput) (*agent.WatchlogRecord, bool, error)
    ExternalWatchList(f agent.WatchlogFilter) ([]agent.WatchlogRecord, int, error)
    ExternalWatchUpdate(id int64, patch agent.WatchlogPatch, includeAdult bool) (*agent.WatchlogRecord, error)
    ExternalWatchDelete(id int64) error
    ExternalWatchLocalMatches(tmdbID int64) ([]int64, error)
    ```
    （DTO 定义在 `internal/agent/watchlog.go`，字段与 `scrape.ExternalWatch` 一致；daemon 做转换与校验；`includeAdult` 用于 update 后回读的可见性/错误行为按规格）。
  - `internal/daemon/watchlog.go`：daemon 结构体增加可注入字段 `watchMetaLookup func(ctx context.Context, title string, year int, kind string, tmdbID int64, adult bool) (*watchMeta, error)`（默认实现用 `scrape.NewTMDB` + 现有 `config.Scrape.TMDB` 配置与语言；`tmdbID>0` 时直接 `Movie`/`TV`；否则 `SearchMovie`/`SearchTV` 取最佳唯一匹配，仅在匹配度/唯一性满足时补齐；`adult=true` 且未给 `tmdb_id` 时直接返回 nil 不请求）。`ExternalWatchCreate`：调用 store 去重插入，成功且非 duplicate 时尝试补齐并 `UpdateExternalWatch` 写回元数据（失败忽略），返回最新记录与 duplicate。
  - `AgentWatchlogEnabled()` 读当前配置；热重载即时生效。
  - `server_test.go` fakeBackend 补齐这些方法（内存 slice 或真实 temp Store，建议真实 temp Store 以减少重复逻辑）。

- [ ] **步骤 4：运行** `go test ./internal/config ./internal/daemon ./internal/ui ./...`，预期 PASS。

- [ ] **步骤 5：Commit**

```bash
git add internal/config internal/daemon internal/ui
git commit -m "feat(watchlog): 配置开关、Backend 方法与 TMDB 元数据补齐"
```

---

### Task 3：本机 UI 与 agent HTTP 端点

**文件：** 新建 `internal/ui/external_watches.go`、`internal/ui/external_watches_agent.go`、`internal/agent/watchlog.go`；修改 `internal/ui/server.go`、`internal/ui/lan.go`（LANOptions 已有 AllowWatchlog 占位则接通）；新建测试 `internal/ui/external_watches_test.go`、`internal/agent/watchlog_test.go`。

- [ ] **步骤 1：写失败测试**

```go
func TestLocalWatchlogCRUD(t *testing.T) {
	// 本机路由（agent.watchlog.enabled=false 也可用）：
	// POST /api/external-watches {title:"Dune",year:2021,watched_at:"2026-12-01",venue:"Cinema",venue_kind:"cinema",rating:8,favorite:true} → 200 含 id；
	// GET /api/external-watches?favorite=true&venue_kind=cinema → 含记录；PATCH /api/external-watches/{id} {favorite:false} → 更新；
	// DELETE → 204/200；重复 POST 同参数 → returns duplicate:true。
}
func TestAgentWatchlogWriteGate(t *testing.T) {
	// watchlog.enabled=false：POST/PATCH/DELETE /api/agent/external-watches → 403 watchlog_disabled；
	// GET /api/agent/external-watches → 200 正常；enabled=true 后写操作 200/操作成功；
	// LAN 请求带 lanWatchlogAllowed=false 标记时同样 403；标记 true 且 enabled=true 才放行。
}
func TestAgentWatchlogAdultVisibility(t *testing.T) {
	// include_adult=false：GET 列表不含 is_adult=true 记录；
	// POST 创建 is_adult=true 记录允许并返回结果（含 id），随后 GET 不返回；
	// include_adult=true 时列表返回。
}
func TestWatchlogValidationErrors(t *testing.T) {
	// title 缺失、rating=11、watched_at="2026/1/1"、venue_kind 非法 → 400 bad_request 且 message 稳定英文。
}
```

- [ ] **步骤 2：运行** `go test ./internal/ui -run 'TestLocalWatchlog|TestAgentWatchlog|TestWatchlogValidation' -v`，预期 FAIL。

- [ ] **步骤 3：实现**
  - `internal/agent/watchlog.go`：`WatchlogInput`（含 `title`, `year`, `kind`, `tmdb_id`, `watched_at`, `venue`, `venue_kind`, `rating`, `favorite`, `note`, `is_adult`, `force`）、`WatchlogPatch`（指针字段区分未提供）、`WatchlogFilter`、`WatchlogRecord`；`ParseWatchlogInput`（title 必填 trim、rating 0..10、日期 `time.Parse("2006-01-02")`、venue_kind 枚举、kind 枚举）返回错误 message 供 400。
  - `internal/ui/external_watches.go`：本机 `routes()` 注册 `GET/POST /api/external-watches`、`PATCH/DELETE /api/external-watches/{id}`；本机 UI 调用 `includeAdult=true` 读，不检查 `agent.watchlog.enabled`。
  - `internal/ui/external_watches_agent.go`：`agentRoutes` 注册同路径 `/api/agent/external-watches*`；GET 读（`include_adult` 来自 `h.b.AgentIncludeAdult()`）；POST/PATCH/DELETE 先校验 `h.agentWatchlogAllowed(r)`（`b.AgentWatchlogEnabled()` 且若 LAN 上下文 marker 存在必须为 true——复用 Plan 3 的 `lanWatchlogMarker`/`lanRequestMarker`，在 `lan.go` 的 `LANOptions` 加 `AllowWatchlog` 并接 `daemon/lan.go` 透传）。
  - 错误映射：`watchlog_disabled` 403、`bad_request` 400、`not_found` 404；`agentclient.CodeExit` 把 `watchlog_disabled` 归 3（权限/状态）。注意 `agentRoutes` 也会挂到 LAN，log/flags 不涉及本机文件即可。
  - 本机 UI 的 `/api/external-watches` 不走 agent 路由表，LAN 404。

- [ ] **步骤 4：运行** `go test ./internal/ui ./internal/agent ./...`，预期 PASS。

- [ ] **步骤 5：Commit**

```bash
git add internal/ui internal/agent
git commit -m "feat(watchlog): 本机与 agent 观影记录接口"
```

---

### Task 4：MCP 工具、CLI 与 AI Skill

**文件：** 修改 `internal/mcp/tools.go`、`internal/agentclient/call.go`、`internal/agentclient/client.go`（退出码）、`cmd/meowflix/lib.go`、`internal/agentskills/SKILL.md`；新建/修改测试 `internal/mcp/tools_test.go`、`internal/agentclient/call_test.go`、`cmd/meowflix/lib_test.go`。

- [ ] **步骤 1：写失败测试**
  - MCP `tools/list` 含 `add_external_watch`、`list_external_watches`、`update_external_watch`、`remove_external_watch`；`add_external_watch` required 含 `title`，schema 禁额外属性；工具总数更新。
  - `agentclient` 路由：`add_external_watch` → POST `api/agent/external-watches`；`list_external_watches` → GET `api/agent/external-watches`；`update_external_watch` → PATCH `api/agent/external-watches/{id}`；`remove_external_watch` → DELETE；`watchlog_disabled` 退出码 3。
  - CLI：`meowflix lib watch add --title "Dune" --year 2021 --venue "万达影城" --venue-kind cinema --rating 8 --favorite` 输出 JSON；`watch list --json`；`watch update --id 1 --favorite false`；`watch remove --id 1`；`watch add` 缺 `--title` 退出码 1。
  - `SKILL.md` 含「观影记录」小节及 `add_external_watch` 调用说明、写开关关闭提示路径（与 `playback_disabled` 话术一致）。

- [ ] **步骤 2：运行** `go test ./internal/mcp ./internal/agentclient ./cmd/meowflix -v`，预期 FAIL。

- [ ] **步骤 3：实现**
  - `mcp/tools.go`：4 个工具描述（读工具注明 "Read-only"；写工具注明 "Write operation" 与参数语义；`add_external_watch` 描述注明重复添加会返回 `duplicate:true`，禁止编造未知年份/日期）。`agentclient/call.go` 的 `toolRoutes` 支持带路径参数的 PATCH/DELETE（例如 route endpoint 支持 `{id}` 占位或新增 `"update_external_watch": {"PATCH", "api/agent/external-watches"}` 并在 Call 里对需要 id 的写工具拼接 `/{id}` 并从 body 移除 id——沿用 `Post` 扩展一个 `CallWithID`/在 Call 内处理 `id` 参数）。
  - `client.go` `CodeExit` 把 `watchlog_disabled` 归 3。
  - `cmd/meowflix/lib.go`：新增 `case "watch":` → `runWatch(args)`：子命令 `list|add|update|remove`，flag 与 MCP 参数同名（`--title --year --kind --tmdb-id --watched-at --venue --venue-kind --rating --favorite --note --is-adult --force`），`--remote/--token/-config/--json/--table` 沿用现有公共解析。
  - `internal/agentskills/SKILL.md`（如仓库中是中英双语或模板，同步现有风格）新增观影记录章节：何时调用 `add_external_watch`（用户说在影院/平台看了某片、要记录/收藏已看片）、不编造日期/年份、修改删除先确认 id、写开关关闭时提示开启路径（设置 → AI 接入 → 观影记录写入）。

- [ ] **步骤 4：运行** `go test ./internal/mcp ./internal/agentclient ./cmd/meowflix ./...`，预期 PASS。

- [ ] **步骤 5：Commit**

```bash
git add internal/mcp internal/agentclient cmd/meowflix internal/agentskills
git commit -m "feat(watchlog): MCP 工具、CLI watch 子命令与 AI Skill"
```

---

### Task 5：应用内「观影记录」页面

**文件：** 新建 `app/lib/features/watchlog/{watchlog_page.dart,watchlog_api.dart,watchlog_models.dart,watchlog_edit_dialog.dart}`、`app/test/watchlog_page_test.dart`；修改 `app/lib/router.dart`、`app/lib/features/shell/nav_items.dart`、`app/lib/core/i18n/translations/{zh,en}.dart`。

- [ ] **步骤 1：写失败 widget 测试**：导航出现「观影记录」入口；页面加载列表并展示标题/年份/日期/地点/评分/收藏星标；点「添加」弹出表单，填标题与日期保存调用 POST `/api/external-watches`；点收藏图标调用 PATCH；删除需确认；空列表有空态文案；搜索/筛选（收藏、地点类型）触发对应查询参数。

- [ ] **步骤 2：运行** `flutter test test/watchlog_page_test.dart`，预期 FAIL。

- [ ] **步骤 3：实现**
  - `watchlog_models.dart`：`ExternalWatch`/`WatchlogFilter` fromJson/toJson。
  - `watchlog_api.dart`：用现有 API client/provider 模式（参考 `app/lib/core/source/local_source.dart` 或 `providers.dart` 的 API 访问方式）封装 CRUD。
  - `watchlog_page.dart`：列表 + 筛选栏 + 统计条（今年记录数、影院数简单本地计算）；卡片显示「库内已有」徽标（若接口返回/按 tmdb_id 匹配本地项——可在列表项加 `local_matches` 或由前端过滤简单提示；按现有 API 能力实现，不阻塞主流程）。
  - `watchlog_edit_dialog.dart`：标题、年份、类型、观看日期（日期选择默认今天）、地点/平台文本、地点类型下拉、评分、收藏、备注、成人开关；编辑复用同一表单。
  - `router.dart` 增加 `/watchlog` 路由；`nav_items.dart` 增加导航项（放在本地库/媒体库之外的独立入口，图标自选现成 Icon）。
  - i18n 中英文键。

- [ ] **步骤 4：运行** `flutter test test/watchlog_page_test.dart` 与 `go build ./... && go test ./...`，预期 PASS。

- [ ] **步骤 5：Commit**

```bash
git add app/lib app/test
git commit -m "feat(watchlog): 应用内观影记录页面与手动管理"
```

---

### Task 6：验收收尾

- [ ] 对照规格 §11 第 14 条逐项验收：UI/MCP/CLI CRUD、去重与 `force`、TMDB 失败保存、隔离性、写开关与 LAN 开关、成人记录可见性、AI Skill 文案。
- [ ] 用 MCP/CLI 在本地实例实测：`meowflix lib watch add` 添加一条、`list` 查询、在 UI 页面看到记录；写开关关闭时返回 `watchlog_disabled`；记录到 `STATE.md`。
- [ ] `go build ./... && go test ./...` 与 `flutter test` 全绿；Commit 文档更新。
