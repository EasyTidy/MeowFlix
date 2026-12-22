# 成人内容刮削实现计划

> **面向 AI 代理的工作者：** 必需子技能：使用 subagent-driven-development（推荐）或 executing-plans 逐任务实现此计划。步骤使用复选框（`- [ ]`）语法来跟踪进度。

**目标：** 按 `docs/superpowers/specs/2026-12-21-private-library-adult-mcp-stream-design.md` §5 交付成人内容刮削：来源/条目成人标记、默认关闭的手动启用开关、可配置的 Metatube/TMDB/custom 三种刮削器、番号解析、NFO 字段与 AI 默认不可见。

**架构：** 成人标记存储在 `items.is_adult` / `libraries.adult` / `media_sources.adult`（schema v20 由私密媒体库计划创建）；`pkg/scrape` 新增 `AdultScraper` 接口与 `adult_*.go` 实现；引擎对成人条目只走成人 provider，失败不回退普通 TMDB；`scrape.Visibility.IncludeAdult` 控制 AI 可见性（默认 false），UI 恒为 true；设置页与来源页提供手动启用/地址配置。

**技术栈：** Go 标准库 `net/http`、`encoding/json`；复用 `pkg/scrape` 现有 TMDB 客户端；Flutter `app/lib/features/settings/scrape_page.dart`、`sources_page.dart`。

**规格：** `docs/superpowers/specs/2026-12-21-private-library-adult-mcp-stream-design.md`（§1、§2、§3、§5、§9、§10、§11 第 7、8 条）

**前置：** `docs/superpowers/plans/2026-12-21-private-library.md`（schema v20 列/表、`scrape.Visibility` 与 `Query.Visibility`、`Item.Adult`、`SetAdult`）。

## 全局约束

- `scrape.adult.enabled` 默认 `false`，需手动启用；打开时设置页要求 18+ 确认与免责声明。
- `provider` 仅 `"" | "tmdb" | "metatube" | "custom"`；`metatube`/`custom` 必填 `api_base`（http/https）；`timeout_seconds` 1–60；`concurrency` 1–4 默认 1；`sites` 值为 http/https。
- 公开仓代码/默认配置/测试数据不得出现真实成人站点域名、真实 NSFW 示例数据或密钥。
- 只有 `is_adult=1` 条目进入成人刮削；成人条目失败/未启用时不调用普通 TMDB；非成人条目不进成人 provider。
- `agent.include_adult` 默认 `false`：所有 `/api/agent/*`、MCP、CLI 的结果/计数/画像/历史/详情/播放对成人条目等同不存在（`not_found`）；`true` 才可见，但私密锁仍优先（私密条目对 AI 永远不可见）。
- `api_key` 掩码返回，不进日志/错误详情；图片缓存与普通缓存隔离（`cache/adult/`）。
- 每步结束 `go build ./... && go test ./...` 通过；Conventional Commits（`feat(adult):`、`test(adult):` 等中文说明）。

## 审查重点（Review Focus）

1. 成人条目在开关关闭或刮削失败时被发送到普通 TMDB —— T4 的 `TestEngineAdultNoFallback`。
2. 成人内容在 `agent.include_adult=false` 时通过搜索/详情/口味画像/计数泄露给 AI —— T5 的 `TestAgentHidesAdultByDefault`、`TestAgentIncludeAdultToggle`。
3. 非成人条目进入成人刮削器 —— T4 的 `TestEngineAdultOnlyFlagged`。
4. `api_key` 出现在响应或日志，或超长/非法响应导致刮削卡死 —— T3 的 `TestMetatubeClientTokenAndErrors`、T4 的 `TestManualAdultScrapeDisabled`。
5. 番号解析误伤普通影片标题（如 "Trailer Park Boys"）或无法识别 FC2-PPV 变体 —— T2 的 `TestParseAdultNumber`。

---

## 文件结构

| 文件 | 责任 |
|---|---|
| `internal/config/config.go`（改） | `ScrapeAdultConfig`、`ScrapeRoot.Adult`、`AgentConfig.IncludeAdult`、默认值、`Validate()` |
| `pkg/scrape/media_sources.go`、`model.go`、`store.go`（改） | `MediaSourceRow.Adult`、`Library.Adult` 读写；`SetAdult`（Plan 1 已建）；扫描时新条目继承 adult |
| `pkg/scrape/adult_number.go`（新） | `ParseAdultNumber(name string) string` 番号提取 |
| `pkg/scrape/adult.go`（新） | `AdultScraper` 接口、`AdultDetail`/`AdultCandidate`/`AdultQuery`、`MatchAdultItem` 调度 |
| `pkg/scrape/adult_tmdb.go`（新） | TMDB `include_adult=true` provider |
| `pkg/scrape/adult_metatube.go`（新） | Metatube 兼容元数据服务客户端 |
| `pkg/scrape/adult_template.go`（新） | `custom` JSON 模板映射 provider |
| `pkg/scrape/engine.go`（改） | 引擎匹配分支：成人条目只走成人 provider |
| `pkg/scrape/nfo.go`（改） | 成人 NFO 字段与 sidecar 命名 |
| `internal/ui/scrape.go`、`internal/ui/local.go`（改） | `POST /api/local/adult-scrape` 手动触发；条目批量设为成人 |
| `internal/ui/agent.go`（改） | `agent.include_adult` 应用到所有 agent 查询/详情/播放 |
| `internal/daemon/scrape.go`、`internal/daemon/agent.go`、`internal/agent/*`（改） | 读取配置；`AgentIncludeAdult() bool`；Backend 方法 |
| `app/lib/features/settings/scrape_page.dart`、`sources_page.dart`（改）、`app/lib/core/i18n/translations/{zh,en}.dart`（改） | 成人刮削设置区块、来源成人勾选、18+ 确认弹窗 |

---

### Task 1：配置与来源/条目成人标记

**文件：** 修改 `internal/config/config.go`、`pkg/scrape/model.go`、`pkg/scrape/media_sources.go`、`pkg/scrape/engine.go`（扫描入库）、`pkg/scrape/scan.go`、`pkg/scrape/scan_source.go`；测试 `internal/config/adult_test.go`、`pkg/scrape/adult_mark_test.go`。

- [ ] **步骤 1：写失败测试**

```go
// internal/config/adult_test.go
func TestAdultConfigDefaultsAndValidate(t *testing.T) {
	c := Default()
	if c.Scrape.Adult.Enabled || c.Scrape.Adult.Provider != "" || c.Scrape.Adult.TimeoutSeconds != 15 || c.Scrape.Adult.Concurrency != 1 { t.Fatal(...) }
	if c.Agent.IncludeAdult { t.Fatal("agent.include_adult default must be false") }
	c.Scrape.Adult.Enabled = true
	c.Scrape.Adult.Provider = "metatube" // api_base 为空 → error
	if err := c.Validate(); err == nil { t.Fatal(...) }
	c.Scrape.Adult.APIBase = "http://127.0.0.1:8080"
	if err := c.Validate(); err != nil { t.Fatal(err) }
	c.Scrape.Adult.Sites = map[string]string{"example-site": "ftp://bad"}
	if err := c.Validate(); err == nil { t.Fatal(...) }
	c.Scrape.Adult.Sites = nil
	c.Scrape.Adult.TimeoutSeconds = 0 // error; Concurrency = 5 // error
}

// pkg/scrape/adult_mark_test.go
func TestScanInheritsAdultFlag(t *testing.T) {
	// 来源/根目录 adult=true 首次扫描新条目 is_adult=1；
	// 已存在条目手动 SetAdult(id,false) 后重新扫描不被覆盖；
	// SetAdult / SetPrivate 互不影响。
}
```

- [ ] **步骤 2：运行** `go test ./internal/config ./pkg/scrape -run 'TestAdultConfig|TestScanInheritsAdultFlag' -v`，预期 FAIL。

- [ ] **步骤 3：实现**
  - `config.go`：`ScrapeConfig` 增加 `Adult ScrapeAdultConfig \`yaml:"adult" json:"adult"\``；`ScrapeAdultConfig{Enabled bool; Provider, APIBase, APIKey, Language string; Providers []string; Sites map[string]string; TimeoutSeconds, Concurrency int}`；`ScrapeRoot` 增加 `Adult bool`；`AgentConfig` 增加 `IncludeAdult bool \`yaml:"include_adult" json:"include_adult"\``；`Default()` 设 `Language:"zh-CN", TimeoutSeconds:15, Concurrency:1`；`Validate()` 按全局约束校验；`ScrapeConfig.Validate` 遍历 roots 时保持 kind 规则。
  - `pkg/scrape/media_sources.go`：`MediaSourceRow` 增 `Adult bool`，`MediaSources/MediaSource/SaveMediaSource` SQL 读写 `adult` 列；`Library` 增 `Adult bool`，`libraries` 查询/更新（新增 `AddLibraryFullSource` 或 `SetLibraryAdult(libraryID, adult)`）读写 `adult`。
  - `engine.go` / `scan.go` / `scan_source.go`：扫描结果入库时，新插入条目按来源/根目录 adult 设置 `it.Adult`；Upsert 冲突更新保留已有 `is_adult`（Plan 1 已保证不覆盖）；`MediaSourceRow.Adult` 或 `Library.Adult` 传递到 `Engine.RunOptions`（增加 `Adult bool` 字段）。
  - 新增 `Store.SetAdult(ids []int64, adult bool) error` 已有（Plan 1）；此处补 `Store.SetLibraryAdult` 如需。

- [ ] **步骤 4：运行** `go test ./internal/config ./pkg/scrape ./...`，预期 PASS。

- [ ] **步骤 5：Commit**

```bash
git add internal/config pkg/scrape
git commit -m "feat(adult): 成人刮削配置与来源/条目标记继承"
```

---

### Task 2：番号解析与成人 NFO 字段

**文件：** 新建 `pkg/scrape/adult_number.go`、`adult_number_test.go`；修改 `pkg/scrape/nfo.go`、新增 `pkg/scrape/adult_nfo_test.go`。

- [ ] **步骤 1：写失败测试**

```go
func TestParseAdultNumber(t *testing.T) {
	cases := map[string]string{
		"ABC-123.mkv":                  "ABC-123",
		"abc123.mp4":                   "ABC-123",
		"ABCD-12345 1080p.mkv":         "ABCD-12345",
		"FC2-PPV-1234567.mp4":          "FC2-PPV-1234567",
		"fc2ppv1234567.mkv":            "FC2-PPV-1234567",
		"Trailer.Park.Boys.S01E01.mkv": "",
		"Movie.2020.1080p.mkv":         "",
	}
	for in, want := range cases { if got := ParseAdultNumber(in); got != want { t.Errorf(...) } }
}
```

- [ ] **步骤 2：运行** `go test ./pkg/scrape -run TestParseAdultNumber -v`，预期 FAIL。

- [ ] **步骤 3：实现**
  - `adult_number.go`：`func ParseAdultNumber(name string) string`，从文件名/目录名（去扩展名）提取番号：通用规则（3–4 位字母 + 可选分隔符 + 2–5 位数字，标准化为大写 `ABC-123`；`FC2` 系列识别 `FC2-PPV-xxxxxxx`/`fc2ppv` 变体；不含年份/季集/分辨率词；仅通用格式，不内置站点信息）。提供 `func adultSearchHint(it *Item) string`（优先番号，其次标题/文件名）。
  - `nfo.go`：`nfoXML` 增加成人字段 `Num string \`xml:"num,omitempty"\``、`OriginalTitle string \`xml:"originaltitle,omitempty"\``、`SortTitle string \`xml:"sorttitle,omitempty"\``、`Maker string \`xml:"maker,omitempty"\``、`Label string \`xml:"label,omitempty"\``、`Publisher string \`xml:"publisher,omitempty"\``、`Set *nfoSet \`xml:"set,omitempty"\``、`UniqueID` 列表支持 `type="num"`、`Premiered string \`xml:"premiered,omitempty"\``、`Trailer string \`xml:"trailer,omitempty"\``；仅当条目 `Adult` 且 `adult_meta` 有值且 `!it.Private` 且 `WriteNFO` 时写入；`source_url`/provider id 不写入。
  - 测试 `adult_nfo_test.go`：构造含 adult_meta 的条目，校验输出包含 `<num>`、`<maker>`、`<uniqueid type="num">`、`<premiered>`、`<set><name>`；普通条目输出不含这些标签（或空）。

- [ ] **步骤 4：运行** `go test ./pkg/scrape -run 'TestParseAdultNumber|NFO' -v`，预期 PASS。

- [ ] **步骤 5：Commit**

```bash
git add pkg/scrape/adult_number.go pkg/scrape/adult_number_test.go pkg/scrape/nfo.go pkg/scrape/adult_nfo_test.go
git commit -m "feat(adult): 番号解析与成人 NFO 字段"
```

---

### Task 3：AdultScraper 接口与三种 provider

**文件：** 新建 `pkg/scrape/adult.go`、`adult_tmdb.go`、`adult_metatube.go`、`adult_template.go` 及对应 `_test.go`；修改 `pkg/scrape/tmdb.go`（仅按需暴露 include_adult 选项）。

- [ ] **步骤 1：写失败测试**

```go
// adult_metatube_test.go
func TestMetatubeClientSearchDetail(t *testing.T) {
	// httptest 服务器：GET /v1/movies/search?q=ABC-123 → {"data":[{"provider":"FANZA","id":"abc123",...}]}
	// GET /v1/movies/FANZA/abc123?lazy=false → 详情 JSON。
	// 断言：请求带 Authorization: Bearer tok；providers 过滤生效；映射到 AdultDetail（num/title/actors/studio/release_date/cover...）；
	// 非 200/超时 → 返回错误且错误文本不含 token；Detail 结果被 TTL 缓存（第二次不请求服务端）。
}
func TestMetatubeTokenNotLeaked(t *testing.T) { /* 错误字符串与日志断言不含 "secret-token" */ }

// adult_template_test.go
func TestCustomTemplateMapping(t *testing.T) {
	// 模板配置请求路径 /search?q={{.Query}}、字段路径 title/.data[0].name 等，httptest 验证映射。
}

// adult_tmdb_test.go
func TestTMDBAdultProviderUsesIncludeAdult(t *testing.T) {
	// fake http server 断言查询参数带 include_adult=true / 响应映射 AdultDetail。
}
```

- [ ] **步骤 2：运行** `go test ./pkg/scrape -run 'TestMetatube|TestCustomTemplate|TestTMDBAdult' -v`，预期 FAIL。

- [ ] **步骤 3：实现**
  - `adult.go`：
    ```go
    type AdultScraper interface {
        Name() string
        Search(ctx context.Context, q AdultQuery) ([]AdultCandidate, error)
        Detail(ctx context.Context, id string) (AdultDetail, error)
    }
    ```
    `AdultQuery{Number, Title string}`；`AdultCandidate{Provider, ID, Title, Number string}`；`AdultDetail{Num, Title, OriginalTitle, Outline string; Actors, Tags []string; Director, Studio, Label, Publisher, Series string; ReleaseDate string; Runtime, Rating float64; Cover, Fanart, Trailer string; Provider, SourceURL string; UniqueIDs map[string]string}`。`NewAdultScraper(cfg config.ScrapeAdultConfig) (AdultScraper, error)` 根据 provider 构造（避免 pkg/scrape 依赖 internal/config：改用 `AdultOptions` 结构体，由 daemon 转换；`AdultOptions{Provider, APIBase, APIKey, Providers []string, Language, Sites map[string]string, Timeout time.Duration, HTTPClient *http.Client}`）。
  - `adult_metatube.go`：`GET {apiBase}/v1/movies/search?q=`、`GET {apiBase}/v1/movies/{provider}/{id}?lazy=false`，Bearer header（`api_key` 非空），`providers` 过滤候选，响应字段归一化（若上游字段不明确，用宽松结构解析已知键并保底）；`timeout_seconds` 超时；TTL 缓存（内存 5 分钟，按 provider+id）；日志用 `slog` 不打印 token/header。
  - `adult_tmdb.go`：复用 `NewTMDB`，增加 `SearchMovieAdult(ctx, query, year, includeAdult bool)`/`Movie` 或独立 `TMDBOptions.IncludeAdult`；映射到 AdultDetail。
  - `adult_template.go`：`CustomConfig` JSON：`search {method, path, query_params, items_path, id_path, title_path}`、`detail {method, path, ...}`、字段路径映射（用内置极简 dot/bracket 取值器，不引入新依赖）；`{{.Query}}` 占位替换为 url.QueryEscape。
  - `MatchAdultItem(ctx, scraper AdultScraper, it *Item) (*AdultDetail, error)`：hint=番号优先；Search → 选候选项（番号精确匹配优先，否则首项）→ Detail。

- [ ] **步骤 4：运行** `go test ./pkg/scrape -run 'TestMetatube|TestCustomTemplate|TestTMDBAdult' -v`，预期 PASS。

- [ ] **步骤 5：Commit**

```bash
git add pkg/scrape/adult*.go pkg/scrape/tmdb.go
git commit -m "feat(adult): Metatube/TMDB/custom 刮削器实现"
```

---

### Task 4：引擎接入与手动触发接口

**文件：** 修改 `pkg/scrape/engine.go`、`internal/daemon/scrape.go`、`internal/daemon/library.go`、`internal/ui/scrape.go`、`internal/ui/local.go`、`internal/ui/server.go`、`internal/ui/server_test.go`；新建 `pkg/scrape/adult_engine_test.go`、`internal/ui/adult_test.go`。

- [ ] **步骤 1：写失败测试**

```go
// pkg/scrape/adult_engine_test.go
func TestEngineAdultOnlyFlagged(t *testing.T) { /* 只有 Adult=true 且配置启用时调用 AdultScraper；普通条目只走 Matcher */ }
func TestEngineAdultNoFallback(t *testing.T) { /* Adult 条目 + scraper 返回错误：Matcher 调用次数为 0，条目保持未匹配/旧值 */ }

// internal/ui/adult_test.go
func TestManualAdultScrapeDisabled(t *testing.T) {
	// scrape.adult.enabled=false 时 POST /api/local/adult-scrape → 403 {"code":"adult_scraper_disabled"}；
	// 开启后返回 200 与处理计数；lan handler 中该路由 404（本机路由）。
}
```

- [ ] **步骤 2：运行** `go test ./pkg/scrape ./internal/ui -run 'TestEngineAdult|TestManualAdultScrape' -v`，预期 FAIL。

- [ ] **步骤 3：实现**
  - `engine.go`：`RunOptions` 增 `Adult *AdultOptions`（nil 或 disabled 时视为跳过成人条目）；`matchAll`/`matchMovie` 前的调度：若 `it.Adult`：当 `opts.Adult == nil || !opts.Adult.Enabled` → 跳过刮削（保留本地 NFO 读取与 SQLite 索引）；启用 → 调 `MatchAdultItem`，结果写 `items` 通用字段（Title/Overview/Poster/Backdrop/Year/Rating）与 `adult_meta`（`Store.SaveAdultMeta(itemID, provider, payload)` 新方法），失败记录状态并继续，不调用普通 Matcher。
  - `Store`：`SaveAdultMeta(itemID int64, provider, payload string) error`、`AdultMeta(itemID int64) (provider, payload string, err error)`（`adult_meta` 表）。
  - daemon：构造 `AdultOptions`（读取 `cfg.Scrape.Adult` 与 `cfg.Scrape.TMDB`；启用且 provider 非空时构造 scraper）；`ScrapeStart` 传入 Engine；新增 Backend `ManualAdultScrape(ctx context.Context, ids []int64) (int, error)` 实现（遍历 `is_adult=1` 条目调用匹配；未启用返回 `ui.ErrAdultScraperDisabled`）；`Config()` 读取需要的方法若已有则复用。
  - `ui`：`POST /api/local/adult-scrape`（本机 routes 中，session 保护），请求 `{item_ids?: [..]}`；未启用返回 403 `adult_scraper_disabled`；成功后返回 `{processed, failed}`。不进入 `agentRoutes`/LAN。
  - 条目批量设为成人：`POST /api/local/items/flags` 或复用现有 endpoint？新增 `POST /api/local/item/flags` `{ids:[], private?:bool, adult?:bool}` 调用 `SetPrivate`/`SetAdult`（本机路由；UI 用）。

- [ ] **步骤 4：运行** `go test ./pkg/scrape ./internal/ui ./internal/daemon ./...`，预期 PASS。

- [ ] **步骤 5：Commit**

```bash
git add pkg/scrape internal/daemon internal/ui
git commit -m "feat(adult): 引擎成人分支与手动刮削接口"
```

---

### Task 5：AI 可见性开关 `agent.include_adult`

**文件：** 修改 `internal/ui/agent.go`、`internal/agent/*`、`internal/daemon/agent.go`、`internal/ui/server.go`（`Backend` 增加 `AgentIncludeAdult() bool`）、`internal/ui/server_test.go`；测试 `internal/ui/agent_adult_test.go`。

- [ ] **步骤 1：写失败测试**

```go
func TestAgentHidesAdultByDefault(t *testing.T) {
	// fakeBackend.AgentIncludeAdult()=false；库中 1 普通 + 1 成人；
	// /api/agent/search、candidates、overview counts/genres、history、taste、item?id=adult 均不含成人条目，item 返回 404；
	// POST /api/agent/play?source=local&id=adult → not_playable/not_found（不启动播放）；
	// 即使 PrivateUnlocked()=true 也不放宽。
}
func TestAgentIncludeAdultToggle(t *testing.T) {
	// AgentIncludeAdult()=true 后：列表/详情可见并带 "adult": true；成人私密条目仍不可见。
}
```

- [ ] **步骤 2：运行** `go test ./internal/ui -run TestAgentHidesAdultByDefault -v`，预期 FAIL。

- [ ] **步骤 3：实现**
  - `ui.Backend` 增加 `AgentIncludeAdult() bool`（daemon 读 `cfg.Agent.IncludeAdult`，fakeBackend 加字段 `includeAdult bool`）。
  - agent 侧所有 `scrape.Query` 构造使用 `Visibility{IncludePrivate:false, IncludeAdult: h.b.AgentIncludeAdult()}`；`agentLocal` 的 `Counts`/`GenreCounts` 调用与 `agentTaste` 的列表调用同样传入；`agentItem` 取到条目后若 `it.Adult && !h.b.AgentIncludeAdult()` 返回 404 `not_found`；`agentPlay` 同规则；`agent.Item` DTO 增加 `Adult bool \`json:"adult,omitempty"\``，在可见时设置（`localToAgent`）。
  - 设置页 `agent` 区域保存 `include_adult`（见 Task 6）。

- [ ] **步骤 4：运行** `go test ./internal/ui ./internal/agent ./...`，预期 PASS。

- [ ] **步骤 5：Commit**

```bash
git add internal/ui internal/agent internal/daemon
git commit -m "feat(adult): agent.include_adult 可见性开关与过滤"
```

---

### Task 6：设置页成人刮削区块与来源成人勾选

**文件：** 修改 `app/lib/features/settings/scrape_page.dart`、`app/lib/features/settings/sources_page.dart`、`app/lib/features/settings/agent_page.dart`、`app/lib/core/i18n/translations/{zh,en}.dart`、`app/lib/core/models/media_source.dart`；测试 `app/test/adult_settings_test.dart`（新）。

- [ ] **步骤 1：写失败 widget 测试**：scrape 设置页默认成人刮削开关关闭；点击开启时弹出 18+ 确认弹窗，取消不改变 draft；确认后 provider/api_base/api_key/providers/sites/timeout/concurrency 控件可见并写入 `scrape.adult.*` draft；`agent_page` 有 `include_adult` 开关默认关闭并写入 `agent.include_adult`；`sources_page` 的来源编辑含「成人内容库」勾选写入 `adult`。

- [ ] **步骤 2：运行** `flutter test test/adult_settings_test.dart`（在 `app/` 下），预期 FAIL。

- [ ] **步骤 3：实现**
  - `scrape_page.dart`：`_AdultSection` 使用 `SettingsDraft.section('scrape')['adult']` 读写（嵌套 Map 合并方式参考 sources/agent 页的 `_group` 写法）；18+ 确认弹窗含免责声明文案；provider 下拉（tmdb/metatube/custom）；`api_key` 密码输入；`providers`/`sites` 以可编辑文本/键值列表输入（JSON 解析失败提示）。
  - `sources_page.dart` / `media_source.dart`：模型增加 `adult` 字段，编辑弹窗增加勾选；保存走现有 `/api/local/sources`。
  - `agent_page.dart`：AI 接入区块增加 `include_adult` 开关（说明「成人内容默认不对 AI 展示」）。
  - i18n 中英文键。

- [ ] **步骤 4：运行** `flutter test test/adult_settings_test.dart`，预期 PASS；`go build ./... && go test ./...`。

- [ ] **步骤 5：Commit**

```bash
git add app/lib app/test
git commit -m "feat(adult): 设置页成人刮削配置与来源成人标记"
```

---

### Task 7：验收收尾

- [ ] `go build ./... && go test ./...` 与 `flutter test` 通过；对照规格 §11 第 7、8 条核对；确认 `grep -rniE "javbus|javdb|dmm|fanza|fc2" --include='*.go' --include='*.json' pkg internal | grep -v _test` 不出现默认地址（仅枚举名/注释允许，域名一律配置）。
- [ ] 记录未实测项（如真实 Metatube 服务联调）到 `STATE.md`。
- [ ] Commit 文档更新。
