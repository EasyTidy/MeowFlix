# 影院模式实现计划

> **面向 AI 代理的工作者：** 必需子技能：使用 subagent-driven-development（推荐）或 executing-plans 逐任务实现此计划。步骤使用复选框（`- [ ]`）语法来跟踪进度。

**目标：** 按 `docs/superpowers/specs/2026-12-21-private-library-adult-mcp-stream-design.md` §8 交付影院模式：扫描时收集预告片/花絮到 `cinema_clips`，电影从片头播放前随机插入 1–2 个片段再进正片，支持跳过、防剧透、最近不重复、成人/私密过滤，片段不写播放历史。

**架构：** 扫描器（`pkg/scrape/scan.go`/`scan_source.go`）把原本丢弃的 trailers/extras/featurettes 收集为 `ScanResult.Clips` 并写入 `cinema_clips`；池选择为纯逻辑 `pkg/scrape/cinema_pool.go`；daemon 在 `CreatePlaybackSession` 为符合条件的电影构建 `[片段…, 正片]` 预播队列（`builtinSession` 新增 preroll 状态）；`PlaybackSession`/`now_playing` 暴露 `phase`/`pre_roll`；Flutter 播放器 OSD 显示计数与「跳过」，设置页新增影院模式分组。

**技术栈：** Go；复用现有 `builtinSession`、`ffprobe` 时长探测、`player` 队列推进、Flutter `app/lib/core/player/` 与 `app/lib/features/player/player_page.dart`、设置页 `playback_page.dart`。

**规格：** `docs/superpowers/specs/2026-12-21-private-library-adult-mcp-stream-design.md`（§1、§2、§3、§8、§9、§10、§11 第 15 条）

**前置：** `docs/superpowers/plans/2026-12-21-private-library.md`（schema v20 的 `cinema_clips` 表、`is_private/is_adult`、`Visibility`、`PrivateUnlocked`）。

## 全局约束

- `playback.cinema.enabled` 默认 `false`；`pre_roll_min` 默认 1、`pre_roll_max` 默认 2（0–5 且 min ≤ max）；`sources` 默认 `["trailers","featurettes"]`（取值仅 `trailers|featurettes|extras`）；`folder` 为已存在本地目录（可空）；`exclude_current` 默认 `true`；`max_clip_minutes` 默认 5（0=不限）；`no_repeat_recent` 默认 20；`include_adult` 默认 `false`，仅 `scrape.adult.enabled=true` 时可开。
- 仅电影（`KindMovie`）且从片头开始（新开始播放/`FromStart`，非续播、非 `FromHere` 续集队列、非播放列表）插播；剧集/综艺不插播；仅内置播放器（`LocalPlay` 内置播放路径/`PlaybackSession`）；外部播放器与 Emby 投屏不插播。
- 片段不写 `play_history`、不更新正片进度、不触发已看、不写 Trakt、不套用 `skip_markers`。
- 私密片段：锁定态不参与抽取（已解锁抽取的、已开始的队列在锁定后继续，符合私密计划 4.4）；成人片段默认不参与，`include_adult=true` 且 `scrape.adult.enabled=true` 才参与。
- 片段池为空/片段打开失败时直接进入正片，不报错不阻断；跳过通过本机 UI 操作，v1 不通过 MCP 控制跳过。
- 每步结束 `go build ./... && go test ./...` 通过；Conventional Commits（`feat(cinema):` 等中文说明）。

## 审查重点（Review Focus）

1. 片段被写成观看历史/标记已看或污染正片进度 —— T4 的 `TestPreRollDoesNotTouchHistory`。
2. 续播/剧集/Emby 投屏被错误插播，或片段池为空导致播放失败 —— T3 的 `TestPreRollEligibility`、T4 的 `TestPreRollEmptyPoolPlaysMain`。
3. 防剧透失效（当前电影自己的花絮出现在正片前）或当前电影预告片被误排除 —— T2 的 `TestSelectPreRollPool`。
4. 私密/成人片段泄露（锁定态/开关关闭仍被抽中） —— T2 的 `TestSelectPreRollPool`、T4 的 `TestPreRollSkipsUnplayableClip`。
5. 跳过按钮未切到正片 / 片段播完不自动推进 / 预告阶段 `now_playing` 让 AI 看到私密 upcoming —— T4 的 `TestSkipPreRollAndAdvance`、T5 的 `TestPreRollNowPlayingMasksPrivateUpcoming`。

---

## 文件结构

| 文件 | 责任 |
|---|---|
| `internal/config/config.go`（改） | `PlaybackCinemaConfig`、默认值、`Validate()` |
| `pkg/scrape/clips.go`（新） | `CinemaClip` 模型、`Store.SyncCinemaClips`/`CinemaClips`/`UpdateCinemaClipFlags`/`DeleteCinemaClip` |
| `pkg/scrape/scan.go`、`scan_source.go`、`parse.go`（改） | 扫描时收集 trailers/extras/featurettes 为 `ScanResult.Clips`（含父条目关联、clip_kind、ffprobe 时长探测）；额外片段文件夹扫描 `ScanClipFolder` |
| `pkg/scrape/cinema_pool.go`（新） | `SelectPreRollClips` 纯逻辑（过滤/随机/最近不重复/exclude_current） |
| `pkg/scrape/recent.go` 或 store settings（改） | 最近播放片段 id 列表存取（`settings` 表 `cinema_recent`） |
| `pkg/scrape/engine.go`、`internal/daemon/scrape.go`、`internal/daemon/cinema.go`（新/改） | 扫描后同步 `cinema_clips`、额外文件夹扫描、构建预播队列与最近记录更新 |
| `internal/daemon/builtin_session.go`、`internal/ui/playback.go`、`internal/ui/server.go`（改） | `builtinSession` preroll 状态、`PlaybackSession` 预播字段、跳过接口、`LocalNowPlaying` 预播状态、错误回退 |
| `internal/agent/dto.go`、`internal/ui/agent.go`（改） | `now_playing` 的 `phase`/`clip`/`upcoming` DTO 与对 AI 遮蔽私密 upcoming |
| `app/lib/core/player/*`、`app/lib/features/player/player_page.dart`（改） | OSD 预告计数与「跳过」按钮、本次播放影院模式快捷开关 |
| `app/lib/features/settings/playback_page.dart`、`sources_page.dart`（改） | 影院模式设置分组、片段池管理/独立片段成人/私密标记 |
| `internal/ui/web` 或现有设置 API（视设置实现位置） | 片段池列表/删除/标记的 HTTP 接口（本机路由） |
| `internal/i18n/`（改） | 文案键 |

---

### Task 1：配置与 `cinema_clips` 存取

**文件：** 修改 `internal/config/config.go`、`pkg/scrape/store.go`（如需要）；新建 `internal/config/cinema_test.go`、`pkg/scrape/clips.go`、`pkg/scrape/clips_test.go`。

- [ ] **步骤 1：写失败测试**

```go
// internal/config/cinema_test.go
func TestCinemaConfigDefaultsAndValidate(t *testing.T) {
	c := Default()
	cm := c.Playback.Cinema
	if cm.Enabled || cm.PreRollMin != 1 || cm.PreRollMax != 2 || !cm.ExcludeCurrent || cm.MaxClipMinutes != 5 || cm.NoRepeatRecent != 20 || cm.IncludeAdult { t.Fatal(...) }
	// min>max → error; max=6 → error; sources 含 "bogus" → error;
	// folder 校验由 UI/daemon 在保存前检查存在性（Validate 仅校验非空时非空白）
	c.Playback.Cinema.IncludeAdult = true
	c.Scrape.Adult.Enabled = false // error 或由配置校验拒绝
}

// pkg/scrape/clips_test.go
func TestSyncCinemaClips(t *testing.T) {
	// SyncCinemaClips(sourceID, root, clips)：插入新片段；UNIQUE(source_id,path) 冲突更新 duration/title/clip_kind；
	// 重扫时该 root 下缺失的旧片段被删除；其他来源/其他路径前缀不受影响。
}
func TestCinemaClipFlagsAndDelete(t *testing.T) {
	// UpdateCinemaClipFlags(id, private*, adult*)、DeleteCinemaClip、CinemaClips() 读取全部字段。
}
```

- [ ] **步骤 2：运行** `go test ./internal/config ./pkg/scrape -run 'TestCinema' -v`，预期 FAIL。

- [ ] **步骤 3：实现**
  - `config.go`：`PlaybackConfig` 增加 `Cinema PlaybackCinemaConfig \`yaml:"cinema" json:"cinema"\``；结构字段按全局约束；`Default()` 设默认值；`Validate()` 校验范围、枚举、`IncludeAdult` 依赖。
  - `pkg/scrape/clips.go`：`type CinemaClip struct{ ID, ItemID, SourceID int64; Path, ClipKind, Title string; DurationSeconds int; Private, Adult bool; CreatedAt int64 }`；`func (s *Store) SyncCinemaClips(sourceID int64, root string, clips []CinemaClip) error`（事务：先删 `source_id=? AND path LIKE root%` 中不在新集合的行，再 upsert）；`func (s *Store) CinemaClips() ([]CinemaClip, error)`；`UpdateCinemaClipFlags(id int64, private, adult *bool) error`；`DeleteCinemaClip(id int64) error`；`UpdateCinemaClipDuration` 如需要。

- [ ] **步骤 4：运行** `go test ./internal/config ./pkg/scrape ./...`，预期 PASS。

- [ ] **步骤 5：Commit**

```bash
git add internal/config pkg/scrape
git commit -m "feat(cinema): 影院模式配置与片段存取"
```

---

### Task 2：片段池选择纯逻辑

**文件：** 新建 `pkg/scrape/cinema_pool.go`、`pkg/scrape/cinema_pool_test.go`；修改 `pkg/scrape/recent.go`（或 `store.go`）：`CinemaRecentIDs()` / `SetCinemaRecentIDs(ids []int64) error`（`settings` 表 key `cinema_recent`，JSON 数组）。

- [ ] **步骤 1：写失败测试**

```go
func TestSelectPreRollPool(t *testing.T) {
	clips := []CinemaClip{
		{ID: 1, ItemID: 10, ClipKind: "trailer", DurationSeconds: 120},
		{ID: 2, ItemID: 10, ClipKind: "featurette", DurationSeconds: 300},
		{ID: 3, ItemID: 20, ClipKind: "featurette", DurationSeconds: 90, Private: true},
		{ID: 4, ItemID: 30, ClipKind: "extra", DurationSeconds: 400},
		{ID: 5, ItemID: 40, ClipKind: "trailer", DurationSeconds: 600, Adult: true},
	}
	opts := PreRollOptions{
		Sources: map[string]bool{"trailers": true, "featurettes": true},
		CurrentItemID: 10, ExcludeCurrent: true, MaxClipMinutes: 5,
		Unlocked: false, IncludeAdult: false, RecentIDs: []int64{7}, Count: 2, Rand: rand.New(rand.NewSource(1)),
	}
	got := SelectPreRollClips(clips, opts)
	// 断言：clip 2 被排除（exclude_current 排除当前影片 featurette）、clip 3 排除（private 且未解锁）、
	// clip 4 排除（extra 不在 sources 且超时长）、clip 5 排除（adult 且未开启）；剩余可用仅 clip 1 时返回 1 个；
	// 另一个用例把 Unlocked=true/IncludeAdult=true、增补更多候选，验证 Count 数量上限、不重复、RecentIDs 排除（池不足时允许最旧）
}

func TestSelectPreRollClipKindMapping(t *testing.T) {
	// sources 的 trailer→clip_kind "trailer"、featurettes→"featurette"、extras→"extra" 的映射
}
```

- [ ] **步骤 2：运行** `go test ./pkg/scrape -run 'TestSelectPreRoll' -v`，预期 FAIL。

- [ ] **步骤 3：实现**
  - `PreRollOptions{Sources map[string]bool; CurrentItemID int64; ExcludeCurrent bool; MaxClipMinutes int; Unlocked bool; IncludeAdult bool; RecentIDs []int64; Count int; Rand *rand.Rand}`；`SelectPreRollClips(clips []CinemaClip, opts PreRollOptions) []CinemaClip`：过滤源类型（处理单复数映射）、时长（0 未知放行；`> MaxClipMinutes*60` 排除）、`Private`（`!Unlocked` 排除）、`Adult`（`!IncludeAdult` 排除）、`ExcludeCurrent` 时排除 `ItemID==CurrentItemID && ClipKind!="trailer"`；过滤 `RecentIDs`（不足时按最近列表顺序从旧到新补回）；随机洗牌取前 `Count` 个。
  - `recent.go`：`Cursor` 辅助或 `Store.CinemaRecent() ([]int64, error)` / `Store.SetCinemaRecent(ids []int64) error`（读写 `settings` key，最多保留 `no_repeat_recent` 长度由调用方截断）。

- [ ] **步骤 4：运行** `go test ./pkg/scrape -run 'TestSelectPreRoll|TestCinemaRecent' -v`，预期 PASS。

- [ ] **步骤 5：Commit**

```bash
git add pkg/scrape
git commit -m "feat(cinema): 预告/花絮片段池随机与过滤逻辑"
```

---

### Task 3：扫描器收集预告片/花絮与引擎同步

**文件：** 修改 `pkg/scrape/scan.go`、`scan_source.go`、`parse.go`（`isJunkFile`/`IsIgnoredDir` 周边）、`engine.go`；新建 `pkg/scrape/clips_scan.go`、`pkg/scrape/clips_scan_test.go`；修改 `internal/daemon/scrape.go`、`internal/daemon/library.go`。

- [ ] **步骤 1：写失败测试**

```go
func TestScanCollectsClips(t *testing.T) {
	// 临时目录：Movies/Dune (2021)/Dune.2021.mkv + Dune.2021.trailer.mkv + featurette/behind.mp4 + extras/bonus.mkv；
	// Scan 后：主条目 Movies 仍只有 Dune.mkv；res.Clips 含 3 个片段：
	// trailer → clip_kind "trailer"、featurette → "featurette"、extras → "extra"；
	// ItemID 关联主条目（或按目录关联）；主条目 Paths 不包含片段。
	// 原有 junk 测试（sample 仍跳过，Trailer.Park.Boys.S01E01 仍作为剧集）保持通过。
}
func TestScanClipFolder(t *testing.T) {
	// extra folder 两个文件 → ScanClipFolder 返回 item_id=0 的片段，clip_kind 由文件名推断，默认 "extra"。
}
func TestScanSourceCollectsClips(t *testing.T) {
	// fake source 含远程来源 trailers 目录 → ScanSource 结果 Clips 含 source 相对路径。
}
```

- [ ] **步骤 2：运行** `go test ./pkg/scrape -run 'TestScanCollectsClips|TestScanClipFolder|TestScanSourceCollectsClips' -v`，预期 FAIL。

- [ ] **步骤 3：实现**
  - `ScanResult` 增加 `Clips []CinemaClip`；`videoExts`/`IsVideoFile` 判定片段；新增 `IsExtrasDir(name) bool`（`trailers/extras/extra/featurettes/behind the scenes`，大小写不敏感），`clipKindFor(name, dir string) string`（含 trailer → trailer；featurette/behind the scenes/花絮 → featurette；extras/extra → extra）。
  - 两个扫描函数（本地 `ScanWithProgressKind` 与远程 `ScanSource`）：遇到 `IsExtrasDir` 目录不再跳过，而是遍历其内视频文件登记为片段；遇到 `isJunkFile` 的 trailer/featurette 视频文件（原本被跳过）同样登记为片段而非主视频；用既有的目录解析/分组结果把片段 `ItemID` 关联到同目录（或上级目录）解析出的主条目 key（扫描结束后按 key → item id 映射回填；无法关联时 `ItemID=0`）；`Title` 用清理后的文件名；`duration_seconds` 用现有 `ffprobe` 探测函数（失败留 0，不阻塞）；不把片段加入 `videos`/主条目分组。
  - `ScanClipFolder(root string) ([]CinemaClip, error)`：递归遍历本地目录视频文件（无 `IsIgnoredDir` 跳过逻辑之外的过滤），`ItemID=0, SourceID=0`，`clip_kind` 由路径推断默认 `extra`。
  - `Engine.Run`/结果落库：`res.Scan.Clips` 写入 `Store.SyncCinemaClips(sourceID, scanRoot, clips)`；若 `cfg.Playback.Cinema.Folder` 非空且为本地扫描（非远程来源）则调用 `ScanClipFolder` 并 `SyncCinemaClips(0, folder, clips)`；库/条目重新扫描后片段同步刷新。
  - `daemon/scrape.go` / `library.go`：把 `cfg.Playback.Cinema` 的 folder 传入扫描流程；确保 `cinema_clips` 标记 `is_private/is_adult` 从父条目继承（若父条目 Adult/Private → 片段同标记；独立片段默认 false）。

- [ ] **步骤 4：运行** `go test ./pkg/scrape ./internal/daemon ./...`，预期 PASS。

- [ ] **步骤 5：Commit**

```bash
git add pkg/scrape internal/daemon
git commit -m "feat(cinema): 扫描收集预告片/花絮并同步片段库"
```

---

### Task 4：预播队列、跳过与 `now_playing`

**文件：** 修改 `internal/daemon/builtin_session.go`、`internal/daemon/daemon.go`、`internal/daemon/playback_queue_test.go` 周边、`internal/ui/playback.go`、`internal/ui/server.go`、`internal/ui/server_test.go`；新建 `internal/daemon/cinema.go`、`internal/daemon/cinema_test.go`、`internal/ui/cinema_test.go`；修改 `internal/agent/dto.go`、`internal/ui/agent.go`。

- [ ] **步骤 1：写失败测试**

```go
// internal/daemon/cinema_test.go
func TestPreRollEligibility(t *testing.T) {
	// 启用影院模式时：KindMovie 新建会话 FromStart → 会话含 preroll 片段（K 个）后正片；
	// 续播（非 FromStart 且已有进度）、剧集 Episode/Series、播放列表、FromHere、disabled 配置 → 不含 preroll。
}
func TestPreRollEmptyPoolPlaysMain(t *testing.T) {
	// 片段池为空/全被过滤 → 会话直接就是正片，无报错。
}
func TestPreRollDoesNotTouchHistory(t *testing.T) {
	// 预播阶段上报 progress：store 的 play_history 无片段/正片条目写入、watched 保持 false；
	// 片段播完自动推进到正片后，正片从 0 开始且进度写入恢复正常。
}
func TestSkipPreRollAndAdvance(t *testing.T) {
	// SkipPreRoll(sessionID) 后当前媒体切到正片（PreRoll 清空/标记完成）；
	// 片段播放结束（next/advance 或 progress state=ended）自动进入下一片段/正片。
}
func TestPreRollSkipsUnplayableClip(t *testing.T) {
	// 片段文件不存在/准备失败 → 自动跳过该片段，最终能播放正片；日志含 clip id。
}
func TestPreRollNowPlayingMasksPrivateUpcoming(t *testing.T) {
	// PrivateUnlocked=false 时构造的会话（锁后继续）now_playing 中 upcoming 私密 → agent 响应只有 private:true 占位；
	// 本机 UI PlaybackSession 仍可拿到 upcoming 给播放条显示。
}
```

- [ ] **步骤 2：运行** `go test ./internal/daemon -run 'TestPreRoll|TestSkipPreRoll' -v`，预期 FAIL。

- [ ] **步骤 3：实现**
  - `ui.PlaybackSession` 增加：`Phase string \`json:"phase,omitempty"\``（`"preroll"` 仅预播阶段出现，正片省略或 `"feature"`）、`PreRoll *PlaybackPreRoll \`json:"pre_roll,omitempty"\``（`{Index, Total int; Title, Kind string; Upcoming *PlaybackClip}`）、`PlaybackPreRoll`/`PlaybackClip` 类型；`PlaybackProgressResult` 不变。
  - `builtinSession` 增加 `preroll []scrape.CinemaClip`、`prerollIdx int`、`phase string`；`CreatePlaybackSession` 在 `localPlayQueue` 前判断资格（电影、非 playlist/from_here、`!req.FromStart` 时检查是否续播：有既有进度则不插播；无进度/FromStart 插播）并调用 `d.buildPreRoll(st, item, cfg)`（读 config + `SelectPreRollClips` + 过滤：私密片段要求 `PrivateUnlocked()`、成人片段要求 `cfg.Scrape.Adult.Enabled && cfg.Playback.Cinema.IncludeAdult`，最近列表 `Store.CinemaRecent` 传入，选中后把 id 追加写回最近列表截断到 `no_repeat_recent`）。
  - 预播阶段准备：`prepareLocalItem` 目前接收 item ID；为片段构造临时 `scrape.Item` 或 refactor 准备函数接受路径——建议新增 `prepareClip(path, title)` 返回 `target`/`title`/`paths`/`start=0`/`audio=0`，不需要 skip tracker（tracker nil）、不登记 seriesKey/Trakt/scrobble/presence；会话 `ids` 仍只保留正片队列，`index` 推进逻辑复用；进入正片前清理 preroll 状态并执行原有正片初始化（tracker、Trakt scrobble/presence、进度同步）。
  - `builtinSession` 进度/结束处理：`phase=="preroll"` 时不上报/保存进度、不写 Trakt、不标记 watched；进度 tick 中 `state=="ended"` 或推进时 `if prerollIdx < len(preroll)-1 { move to next } else { enterMain() }`；进入正片后重置 `position=0` 并按原逻辑继续。
  - `SkipPreRoll(sessionID)`（Backend + ui：`POST /api/playback/sessions/{id}/skip-preroll`）→ 直接 `enterMain()` 并返回新 `PlaybackSession`；`LocalPlaystate("SkipPreRoll")` 或播放器内部按钮走该端点（本机 UI 路由）。
  - `LocalNowPlaying()`：预播阶段返回 `playback.NowPlaying` 扩展 `Phase string`、`ClipTitle/Kind/Index/Total`、`Upcoming` 信息（私有字段供 UI 用）；`agent.NowPlaying` 在锁定/私密时遮蔽 upcoming（复用私密计划的 `now_playing` 遮蔽逻辑：如果 upcoming 条目 `is_private` 或未解锁 → `private:true` 占位、不含标题/id）。
  - 错误处理：预播准备失败 → 记录日志（clip id）并跳到下一个片段/正片。

- [ ] **步骤 4：运行** `go test ./internal/daemon ./internal/ui ./internal/agent ./...`，预期 PASS。

- [ ] **步骤 5：Commit**

```bash
git add internal/daemon internal/ui internal/agent
git commit -m "feat(cinema): 内置播放器预播队列、跳过与 now_playing 阶段"
```

---

### Task 5：Flutter 播放器 OSD 与设置页

**文件：** 修改 `app/lib/core/player/playback_api.dart`、`playback_session.dart`、`app/lib/features/player/player_page.dart`、`app/lib/features/settings/playback_page.dart`、`app/lib/core/i18n/translations/{zh,en}.dart`；新建 `app/test/cinema_player_test.dart`、`app/test/cinema_settings_test.dart`；本机 HTTP：在 `internal/ui/playback.go` 增加片段列表/删除/标记端点（`GET /api/cinema/clips`、`PATCH /api/cinema/clips/{id}`、`DELETE /api/cinema/clips/{id}`、`POST /api/cinema/clips/rescan` —— 本机路由，不被 LAN 暴露），Backend 增加对应方法与 fake。

- [ ] **步骤 1：写失败 widget 测试**
  - 播放器收到 `PlaybackSession.phase == "preroll"` 时 OSD 显示「预告/花絮 1/2」文案与「跳过」按钮；点击按钮调用 skip-preroll 接口并切到正片状态（fake API 断言调用）。
  - 播放页提供本次播放的影院模式快捷开关（临时覆盖，不写配置）。
  - 设置 → 播放页显示影院模式分组：开关（默认关）、片段数 min/max、片段类型多选、附加文件夹、防剧透开关、时长上限、最近不重复数、成人片段开关（默认关且仅在成人刮削启用时可开）；保存写入 `playback.cinema.*` draft。
  - 片段池管理列表展示片段标题/类型/所属条目/时长，可删除与标记成人/私密（调用 HTTP）。
  - 运行 `flutter test test/cinema_player_test.dart test/cinema_settings_test.dart`，预期 FAIL。

- [ ] **步骤 2：实现**
  - `playback_api.dart`/`playback_session.dart`：解析 `phase`/`pre_roll`，新增 `skipPreRoll(sessionId)` 调用。
  - `player_page.dart`：OSD 在预播阶段显示片段计数与跳过按钮；快捷键/遥控确认映射到跳过；进入正片后隐藏。
  - `playback_page.dart`：影院模式分组与片段池管理（分页或简单列表）；文件夹选择复用现有目录选择器模式。
  - i18n 文案。

- [ ] **步骤 3：运行** `flutter test test/cinema_player_test.dart test/cinema_settings_test.dart`，预期 PASS；`go build ./... && go test ./...`。

- [ ] **步骤 4：Commit**

```bash
git add app/lib app/test internal/ui
git commit -m "feat(cinema): 播放器预告计数/跳过与影院模式设置"
```

---

### Task 6：验收收尾

- [ ] 对照规格 §11 第 15 条逐项验收：默认关、随机 1–2、自动进正片、跳过、空池、续播/剧集不插播、exclude_current、时长上限、最近不重复、类型过滤、include_adult、不写历史/已看/skip、私密/成人排除、片段失败自动跳过、外部播放器与 Emby 投屏不插播。
- [ ] 本机实例放一组 trailer/featurette 文件实际播一次电影观察 OSD 与跳过；记录到 `STATE.md`。
- [ ] `go build ./... && go test ./...` 与 `flutter test` 全绿；Commit 文档更新。
