# 库页工具栏与媒体库来源 实现计划

> **面向 AI 代理的工作者：** 必需子技能：使用 subagent-driven-development（推荐）或 executing-plans 逐任务实现此计划。步骤使用复选框（`- [ ]`）语法来跟踪进度。

**目标：** 按 `docs/superpowers/specs/2026-12-12-library-toolbar-sources-design.md` 完成来源名称/图标、排序、筛选、横竖版与随机播放。

**架构：** Go 侧扩展 SQLite schema、查询条件与本地 API；Flutter 侧扩展查询模型、来源菜单/图标与库页工具栏。分级在 TMDB 详情阶段落库并回填；随机播放由本地库服务端 `ORDER BY RANDOM()` 实现。

**技术栈：** Go（modernc sqlite）、Flutter 3.50 + material_ui、Riverpod。

**规格：** `docs/superpowers/specs/2026-12-12-library-toolbar-sources-design.md`

## 全局约束

- 不新增第三方 Go/Flutter 依赖；ICO 解码用标准库实现。
- schema 版本 `11 → 12`，迁移必须兼容已有数据库。
- 所有界面文案同时加 `en.dart` 与 `zh.dart`（i18n 测试要求键一致）。
- 验证命令：`go test ./...`、`flutter analyze --no-pub`、`flutter test --no-pub`。
- 分页/懒加载行为不变；筛选变化后网格回到顶部。

## 审查重点（Review Focus）

1. 旧库没有 `certification` 列时升级不丢数据。
2. 未播放（无 `play_history` 行）、观看中、已看三种状态的边界（position=0、≥95%）。
3. 分级为空（未分级）时不得被「任何分级」以外的筛选误伤。
4. favicon 为 BMP 编码的 ICO 或 PNG 编码的 ICO 时都能解码；损坏文件回退字母徽标。
5. 空库/筛选无结果时随机播放给出提示而不是崩溃。

---

### 任务 1：分级字段与 TMDB 解析

**文件：**
- 修改：`pkg/scrape/model.go`（Item 增加 `Certification string`，`MatchUpdate` 增加 `Certification`）
- 修改：`pkg/scrape/store.go`（schema 加列、版本 12、迁移 `ALTER TABLE items ADD COLUMN certification TEXT NOT NULL DEFAULT ''`、`itemInsertSQL`/`execItem`/`scanItem`/`ListItems` SELECT、`UpdateMatch`、新增 `SetItemCertification` 与 `ItemsMissingCertifications`）
- 修改：`pkg/scrape/tmdb.go`（`ReleaseDates`/`ContentRatings` DTO、`movieDetailQuery`/`tvDetailQuery`、`Movie`/`TV` 解析 US 分级）
- 修改：`internal/daemon/scrape.go`（`matchUpdateFromItem` 传递 Certification；回填函数 `backfillCertifications`）

**接口：**
- `func (s *Store) SetItemCertification(id int64, certification string) error`
- `func (s *Store) ItemsMissingCertifications(limit int) ([]Item, error)`（`kind IN ('movie','series') AND certification='' AND tmdb_id>0`）
- `MovieDetail.Certification string` / `TVDetail.Certification string`（json:"-"）
- `RunOptions` 不变；回填由 daemon 在扫描后与启动后调用。

**测试（先写）：**
- `pkg/scrape/tmdb_test.go`：`TestTMDBCertificationUS` —— 用 httptest 返回 `release_dates.results[US].release_dates[].certification = "PG-13"`，断言 `Movie().Certification == "PG-13"`；TV 的 `content_ratings` 同理。
- `pkg/scrape/store_test.go`：`TestStoreCertificationRoundTrip` —— ReplaceItems 后 SetItemCertification，GetItem 读回；`ItemsMissingCertifications` 只返回空分级的已匹配条目。

**步骤：**
- [ ] 写两个失败测试并运行确认失败。
- [ ] 加 schema/字段/解析/回填实现，运行测试通过。
- [ ] `go test ./pkg/scrape/...` 全通过后 commit。

### 任务 2：排序、筛选与随机（Store）

**文件：**
- 修改：`pkg/scrape/model.go`（`SortRuntime`、`SortLastPlayed`、`Query.PlayStatus`、`Query.Certification`）
- 修改：`pkg/scrape/store.go`（抽出 `queryWhere(q) (string, []any)`；`ListItems` 复用；last played 用 `LEFT JOIN play_history`；`RandomItem(q) (*Item, error)`；`Certifications(libraryID) ([]string, error)`）

**接口：**
- `PlayStatus` 取值 `unplayed | progress | played`：
  - unplayed：`NOT EXISTS(SELECT 1 FROM play_history ph WHERE ph.item_id=items.id AND ph.position > 0)`
  - progress：`EXISTS(... AND ph.position > 0 AND (ph.duration <= 0 OR ph.position < ph.duration*0.95))`
  - played：`EXISTS(... AND ph.duration > 0 AND ph.position >= ph.duration*0.95)`
- `SortRuntime`：`runtime DESC, title COLLATE NOCASE`
- `SortLastPlayed`：`LEFT JOIN play_history ph ON ph.item_id=items.id ORDER BY ph.updated_at IS NULL, ph.updated_at DESC`
- `RandomItem`：与 ListItems 相同的 WHERE + `ORDER BY RANDOM() LIMIT 1`，无结果返回 `(nil, nil)`。

**测试：**
- `TestStoreSortRuntimeAndLastPlayed`：三条影片 runtime 120/90/0 与 play_history 不同时间，断言顺序。
- `TestStorePlayStatusFilter`：无记录=unplayed、50%=progress、100%=played；unplayed 不包含 progress。
- `TestStoreCertificationFilter` 与 `TestStoreRandomItem`（筛选后随机结果属于该集合；空筛选返回 nil）。
- `TestStoreCertificationsDistinct`。

**步骤：**
- [ ] 写失败测试确认三处行为。
- [ ] 实现 where 构造与排序/随机/分级列表，测试通过。
- [ ] commit。

### 任务 3：本地 API 与持久化排序值

**文件：**
- 修改：`internal/ui/local.go`（`localItems` 解析 `play`、`certification`、`sort=runtime|lastplayed`；新增 `GET /api/local/certifications`、`GET /api/local/random`；`validBrowseSort` 接受新值）
- 修改：`internal/ui/local.go` 的 `LocalLibrary` 接口（`Certifications`、`RandomItem`）与 `internal/ui/contract_test.go` fixture
- 修改：`internal/ui/server_test.go` 若接口扩散

**接口：**
- `GET /api/local/random?kind=...&genre=...&year_from=...&rating_min=...&certification=...&favorite=1&play=...` → 200 `localItem`；无结果 404（`KeyLibraryNotFound`）。
- `GET /api/local/certifications` → `{"certifications": ["PG-13", ...]}`。
- prefs：`browse.sort ∈ {title, updated, year, rating, runtime, lastplayed}`。

**测试：**
- `internal/ui/local_test.go`：`TestLocalRandomRespectsFilters`（用内存 Store，请求带 rating_min，断言返回项满足）、`TestLocalCertificationsList`、`TestLocalItemsPlayStatusParam`。
- `contract_test.go` fixture 补齐新方法。

**步骤：**
- [ ] 写 handler 测试并确认失败。
- [ ] 实现路由/解析/接口，`go test ./internal/ui/...` 通过。
- [ ] commit。

### 任务 4：Emby 服务器名称、类型与图片链

**文件：**
- 修改：`internal/daemon/emby_servers.go`（`EmbyServerImage` 顺序改为 用户头像 → Splashscreen → favicon；新增 `fetchFavicon`/`decodeICO`；`EmbyServerName` 读取 `/System/Info/Public`；类型暴露）
- 修改：`internal/ui/emby.go`（servers 响应加 `config_name`、`config_type`；`EmbyServers` struct）
- 修改：`internal/ui/server.go`（Backend 接口新增 `EmbyServerName`/`EmbyServerType` 或合并成一个 `EmbyConfigServer() (name, typ string)`）
- 修改：`internal/daemon/emby_servers.go` 在启动/配置加载后异步缓存名称
- 测试：`internal/daemon/emby_servers_test.go`（httptest：头像优先；无头像用 splash；都没有用 favicon；ICO PNG/BMP 解码；损坏回退错误）、`internal/ui` servers 响应字段测试。

**接口：**
- `func (d *Daemon) EmbyConfigServer() (name, typ string)`，名称缓存 TTL 10 分钟。
- ICO：`func decodeICO(data []byte) ([]byte, error)` 返回 PNG；PNG 负载直接返回，BMP 负载转 RGBA→PNG；不支持返回 error。
- 图片 endpoint 的 ctype 始终返回解码后的 MIME（PNG 为 `image/png`）。

**步骤：**
- [ ] 写 ICO/顺序测试，确认失败。
- [ ] 实现并 `go test ./internal/daemon ./internal/ui` 通过。
- [ ] commit。

### 任务 5：Flutter 来源菜单名称与来源图标

**文件：**
- 修改：`app/lib/core/models/emby_server.dart`（`EmbyServers` 增加 `configName`/`configType`）
- 修改：`app/lib/core/image/image_cache.dart`（`MeowImage` 增加可选 `fallback` widget，失败/空时使用）
- 修改：`app/lib/features/shell/top_nav.dart`（菜单行显示 configName ?? address；新增 `_SourceIcon`：本地库图标 / 服务端图片 / 字母徽标 E/J/P）
- 修改：i18n 如需来源相关文案
- 测试：`app/test/top_nav_test.dart` 或新 `source_menu_test.dart`（名称回退、图标回退）。

**接口：**
- `_SourceIcon` 使用 `MeowImage(ref: ImageRef(path: '/api/emby/servers/$id/image'), width: 24, height: 24, fallback: _TypeBadge(type))`；id 为 `selected?.id ?? 0`。
- 字母徽标：`Container` 24×24，`raised` 底、`textPrimary` 字母（Emby=E、Jellyfin=J、Plex=P、未知=L）。

**步骤：**
- [ ] 写 widget 测试（菜单行标签；图标回退显示字母）。
- [ ] 实现，`flutter test` 通过。
- [ ] commit。

### 任务 6：工具栏排序/筛选/横竖版/随机

**文件：**
- 修改：`app/lib/core/models/media.dart`（`ItemQuery` 增加 `playStatus`、`certification`；toQuery/copyWith）
- 修改：`app/lib/core/source/local_source.dart`（apiQuery 传 `play`、`certification`）
- 修改：`app/lib/features/browse/grid_controller.dart`（`BrowseQuery` 增加字段与相等性）
- 修改：`app/lib/core/providers.dart`（`BrowseSortNotifier.sorts` 加 `runtime`、`lastplayed`；新增 `localCertificationsProvider`）
- 修改：`app/lib/features/browse/browse_page.dart`
  - 排序菜单补「播放时长」「播放日期」；
  - 筛选弹窗加「播放状态」「分级」；
  - 视图改为竖版/横版（`MediaCard(wide: true)`，`SliverGridDelegateWithMaxCrossAxisExtent(maxCrossAxisExtent: 380, mainAxisSpacing: 24, crossAxisSpacing: 16, childAspectRatio: 1.5)`）；
  - 工具栏加「随机播放」（shuffle 图标）；本地调 `GET api/local/random` 后 `playMedia`，无结果 SnackBar；Emby 在已加载 `GridState.items` 里随机。
- 修改：i18n（sort.runtime、sort.lastPlayed、filter.playStatus、filter.status.*、filter.certification、filter.anyCertification、filter.random、filter.randomEmpty）。

**测试：**
- `media_source_test`/`models_test`：新增查询字段映射。
- `browse_page_test`（新）：筛选弹窗渲染与排序持久化调用；随机按钮在空结果时提示。
- `i18n_test` 自动覆盖键一致性。

**步骤：**
- [ ] 先写模型/查询映射与工具栏 widget 测试，确认失败。
- [ ] 实现 UI 与 API 调用，`flutter test` 通过。
- [ ] commit。

### 任务 7：文档、构建与部署

- [ ] 更新 `docs/zh-CN/07-ui-migration-changes.md` 记录本轮改动。
- [ ] `go test ./...`、`flutter analyze --no-pub`、`flutter test --no-pub` 全绿。
- [ ] `VERSION=dev scripts/build.sh` + `flutter build windows --release --no-pub`，替换 `D:\ProgramData\meowflix`，重启守护进程与界面，截图确认：来源名称/图标、排序/筛选、横竖版、随机播放。
- [ ] commit 并汇报。
