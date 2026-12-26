# Emby 本地观看记录与 Trakt 单向推送实现计划

> **面向 AI 代理的工作者：** 必需子技能：使用 subagent-driven-development（推荐）或 executing-plans 逐任务实现此计划。步骤使用复选框（`- [ ]`）语法来跟踪进度。

**目标：** 在 MeowFlix 播放 Emby 媒体库条目时把观看进度/已看状态持久化到本地 SQLite，并通过默认关闭的开关单向推送到 Trakt。

**架构：** `playback.Controller` 增加可选观察者事件；daemon 的 recorder 把 start/progress/stop 写入 `emby_watch_history` 并把最新进度/已看操作合并进 `emby_watch_push`；单个后台 worker 仅在 `emby_watch_sync` 开启且 Trakt 已连接时消费队列。现有向 Emby 服务器的 `Sessions/Playing*` 回传保持不变。

**技术栈：** Go 1.26、`modernc.org/sqlite`、现有 `scrape.Store`/`trakt.Client`/`traktsync.Settings`、Flutter/Riverpod 设置页。

**规格：** `docs/superpowers/specs/2026-12-26-emby-local-watch-design.md`

## 全局约束

- schema 版本从 20 升到 21；表必须在新库和旧库升级时都存在。
- 95% 已看阈值：`duration > 0 && position >= duration*0.95`。
- Episode 的 Trakt `ShowTMDB` 只能取所属剧集 `SeriesProviderIDs["tmdb"]`；单集自身 `ProviderIDs["tmdb"]` 不用于推送。
- Trakt 进度推送 `Scrobble(..., "pause", pct)`，pct 钳制 1..95；已看推送 `AddHistory`。
- `emby_watch_sync` 默认 `false`；开关关闭/未连接不出网，但本地记录与入队继续。
- 断开 Trakt、凭据变更、切换账号取消当前请求并清空推送队列；切换开关不清队列。
- 现有 Emby `ReportStart/ReportProgress/ReportStopped` 回传行为不能被观察者改变或取代。
- 测试命令统一使用该仓库现有方式：Go 用 `go test` / `go vet -unsafeptr=false ./...`；Flutter 用 `dart analyze`（该环境 `flutter test` 可能挂起，不强制运行）。

## 审查重点（Review Focus）

1. Episode 有自身 TMDB 但缺少所属剧集 TMDB 时，不能把单集 TMDB 当作 ShowTMDB 推送；对应 `TestEmbyWatchEpisodeRequiresSeriesTMDB`。
2. 观察者回调不能阻塞或弄崩播放：无观察者、观察者 panic 时，开始/进度/停止回传仍完成；对应 `TestObserverPanicDoesNotBreakPlayback` 与 `TestObservePlaybackEvents`。
3. 进度 tick 不得重复入队已看，也不得在 ≥95% 后继续留下 pending progress；新播放会话重看达到阈值必须再次入队 watched；对应 `TestEmbyWatchSessionDedupeAndRewatch`、`TestEnqueueEmbyWatchWatchedRemovesProgress`。
4. 断开/换凭据/换账号时不能把旧队列推给新账号，且在途请求要能取消；对应 `TestTraktDisconnectClearsEmbyWatchQueue`、`TestEmbyWatchWorkerSkipsWhenDisabledOrDisconnected`。
5. 开关关闭/未连接期间本地仍记录并入队，之后开启/连接可推送；进度 <1% 停止会清掉 pending progress；对应 `TestEmbyWatchRecordsWhenSyncOff`、`TestEmbyWatchStoppedBelowOnePercentClearsProgress`。

---

### 任务 1：SQLite v21 表与读写方法

**文件：**
- 创建：`pkg/scrape/emby_watch.go`
- 修改：`pkg/scrape/store.go`（`schemaVersion = 21`，`schema` 常量追加两张表，Open 迁移处追加 v21 幂等建表）
- 测试：`pkg/scrape/emby_watch_test.go`

**接口：**
```go
type EmbyWatchRecord struct {
    ServerKey, ItemID, ItemType, Title, SeriesTitle string
    Season, Episode int
    TMDBID int64
    IMDbID string
    Position, Duration float64
    Watched bool
    WatchedAt, UpdatedAt int64
}

type EmbyWatchPush struct {
    ID int64
    ServerKey, ItemID, EntityKey, ItemType string
    TMDBID int64
    Season, Episode int
    Field string // "progress" | "watched"
    Value float64
    ChangedAt int64
    Attempts int
    NextRetryAt int64
}

func (s *Store) SaveEmbyWatchProgress(rec EmbyWatchRecord) error
func (s *Store) MarkEmbyWatchWatched(rec EmbyWatchRecord, watchedAt int64) error
func (s *Store) GetEmbyWatch(serverKey, itemID string) (*EmbyWatchRecord, error)
func (s *Store) EnqueueEmbyWatchProgress(p EmbyWatchPush, immediate bool) error
func (s *Store) EnqueueEmbyWatchWatched(p EmbyWatchPush) error
func (s *Store) DeleteEmbyWatchProgress(entityKey string) error
func (s *Store) DueEmbyWatchPushes(now int64, limit int) ([]EmbyWatchPush, error)
func (s *Store) DeleteEmbyWatchPush(id int64) error
func (s *Store) RetryEmbyWatchPush(id int64, attempts int, nextRetryAt int64) error
func (s *Store) ClearEmbyWatchPushes() error
func (s *Store) NextEmbyWatchPushAt() (int64, bool, error)
```

**行为要点：**
- `SaveEmbyWatchProgress` upsert 位置/时长/元数据，**不覆盖已有 watched/watched_at**；首次插入 watched=0。
- `MarkEmbyWatchWatched` upsert 设置 watched=1、watched_at=传入时间、position=0。
- `EnqueueEmbyWatchProgress` 的 `(entity_key, field='progress')` 冲突更新 value/changed_at；新行 `next_retry_at = now+30`（`immediate` 则 now）；冲突时取更早的 next_retry_at（失败退避中不提前，停止事件可提前）。
- `EnqueueEmbyWatchWatched` 事务内删除同 entity 的 progress，再 upsert watched，`next_retry_at=now`、attempts=0。
- `(entity_key, field)` 唯一约束。

- [ ] **步骤 1：写失败测试 `pkg/scrape/emby_watch_test.go`**
  测试：`TestEmbyWatchStoreRoundTrip`（progress 保存、已看不回退、Mark watched 清 position、get）；`TestEnqueueEmbyWatchProgressCoalesces`（30s 初始/立即、覆盖 value）；`TestEnqueueEmbyWatchWatchedRemovesProgress`；`TestClearEmbyWatchPushes`。
- [ ] **步骤 2：运行 `go test ./pkg/scrape -run 'TestEmbyWatch|TestEnqueue|TestClearEmbyWatch'` 确认失败（符号未定义）。**
- [ ] **步骤 3：实现 schema v21 与 `pkg/scrape/emby_watch.go`，使测试通过。**
- [ ] **步骤 4：运行 `go test ./pkg/scrape` 通过。**

### 任务 2：播放观察者与 Emby 剧集元数据

**文件：**
- 创建：`pkg/playback/observer.go`
- 修改：`pkg/playback/controller.go`（Options 加 `Observer PlaybackObserver`）
- 修改：`pkg/playback/session.go`（start/progress/stop 发事件，recover 保护）
- 修改：`pkg/mediaserver/media.go`（`SeriesID`、`SeriesProviderIDs`）
- 修改：`pkg/mediaserver/emby/server.go`（`ResolveItem` 取所属剧集 ProviderIDs）
- 修改：`internal/app/app.go`（观察者注入，传入 playback.Options）
- 测试：`pkg/playback/observer_test.go`、`pkg/mediaserver/emby/server_test.go`

**接口：**
```go
type PlaybackPhase string
const (
    PlaybackStart PlaybackPhase = "start"
    PlaybackProgress PlaybackPhase = "progress"
    PlaybackStopped PlaybackPhase = "stopped"
)
type PlaybackEvent struct {
    Phase PlaybackPhase
    Item *mediaserver.MediaItem
    Position, Duration float64
    Paused bool
}
type PlaybackObserver interface { ObservePlayback(PlaybackEvent) }
type PlaybackObserverFunc func(PlaybackEvent)
func (f PlaybackObserverFunc) ObservePlayback(e PlaybackEvent)
func (a *App) SetPlaybackObserver(o playback.PlaybackObserver)
```

- [ ] **步骤 1：写测试**
  - `observer_test.go`：`TestObservePlaybackEvents`（start/progress/stopped 都有事件且带 Item/位置/时长）；`TestObserverPanicDoesNotBreakPlayback`（observer panic 时 server 仍收到 start/progress/stop）；`TestNilObserverKeepsExistingReports`。
  - `server_test.go`：`TestResolveItemEnrichesEpisodeSeriesProviders`（Episode 的 `SeriesId=s1`，`/Items/s1` 返回 `ProviderIds.Tmdb=1399`，断言 `item.SeriesProviderIDs["tmdb"] == "1399"` 与 `SeriesID`）；`TestResolveItemSeriesLookupFailureIsBestEffort`（系列请求 500 时仍返回 item）。
- [ ] **步骤 2：运行 `go test ./pkg/playback ./pkg/mediaserver/emby` 确认失败。**
- [ ] **步骤 3：实现观察者事件、panic recover、Emby 剧集查询和 App 注入。**
- [ ] **步骤 4：运行 `go test ./pkg/playback ./pkg/mediaserver/emby ./internal/app` 通过。**

### 任务 3：Trakt 设置项 `emby_watch_sync`

**文件：**
- 修改：`internal/traktsync/types.go`、`internal/traktsync/settings.go`
- 测试：`internal/traktsync/settings_test.go`

- [ ] **步骤 1：更新测试**
  - Settings 加 `EmbyWatchSync bool` 默认 false；`FormatSettings(default)` 含 `"trakt.sync.emby_watch_sync": "false"`；partial override 设 `"true"` 回读 true；round-trip 覆盖 true/false。
- [ ] **步骤 2：运行 `go test ./internal/traktsync -run TestSettings` 确认失败。**
- [ ] **步骤 3：实现 `keySyncEmbyWatch = "trakt.sync.emby_watch_sync"`、`json:"emby_watch_sync"`、Default/Parse/Format。**
- [ ] **步骤 4：运行 `go test ./internal/traktsync` 通过。**

### 任务 4：Daemon 本地记录器与入队

**文件：**
- 创建：`internal/daemon/emby_watch.go`（recorder；worker 在任务 5 继续补在同一文件或用 `emby_watch_worker.go`）
- 修改：`internal/daemon/daemon.go`（`New` 初始化唤醒 channel；`startApp` 注入 observer，serverKey 取实际 `cfg.Server.Address`）
- 测试：`internal/daemon/emby_watch_test.go`

**接口（包内）：**
```go
func normalizeEmbyServerKey(addr string) string
func (d *Daemon) newEmbyWatchObserver(serverKey string) playback.PlaybackObserver
func (d *Daemon) handleEmbyWatchEvent(serverKey string, ev playback.PlaybackEvent)
```
recorder 内部按 itemID 维护当前播放会话是否已触发 watched（start 重置、stopped 删除）；构造 `scrape.EmbyWatchRecord`，Movie 用自身 ProviderIDs，Episode 用 `SeriesProviderIDs` 且 TMDB 缺失为 0；达到阈值首次触发 Mark + EnqueueWatched（entityKey `movie:<tmdb>` / `episode:<show>:`+season+`:`+episode），非阈值 SaveProgress；duration>0 时按百分比入队 progress（1..95，start 不入队，progress 非立即、stopped 立即）；stopped 时 <1% 或 duration<=0 调 DeleteProgress；无 TMDB 只落本地。

- [ ] **步骤 1：写失败测试**
  - `TestEmbyWatchRecorderMovieAndEpisode`（记录字段、server key 归一化、Episode series TMDB）。
  - `TestEmbyWatchEpisodeRequiresSeriesTMDB`（单集自身 tmdb=999 但无 SeriesProviderIDs → queue 为空、本地 tmdb_id=0）。
  - `TestEmbyWatchSessionDedupeAndRewatch`（同会话 ≥95% 多次只一条 watched；新 start 重看再 ≥95% 再次入队 watched 并刷新 watched_at）。
  - `TestEmbyWatchStoppedBelowOnePercentClearsProgress`（先入队 progress，再 stopped 0.5% 删除；stopped 50% 改 next_retry_at=now）。
  - `TestEmbyWatchRecordsWhenSyncOff`（设置 false 仍写 history + queue，本地已看/进度正确）。
- [ ] **步骤 2：运行 `go test ./internal/daemon -run TestEmbyWatch` 确认失败。**
- [ ] **步骤 3：实现 recorder，接入 `startApp` 的 `a.SetPlaybackObserver(...)`；仅处理 Movie/Episode，panic 保护。**
- [ ] **步骤 4：运行相关测试通过。**

### 任务 5：Trakt 单向推送 worker 与清理触发

**文件：**
- 修改：`internal/daemon/emby_watch.go`（或新增 `emby_watch_worker.go`）
- 修改：`internal/daemon/daemon.go`（worker 启动、唤醒 channel）
- 修改：`internal/daemon/traktsync.go`（`resetTraktSyncState` 清队列/取消请求；`TraktSaveSyncSettings`、`reconnectTraktSync` 唤醒）
- 测试：`internal/daemon/emby_watch_test.go`

**接口（包内）：**
```go
type embyWatchTrakt interface {
    AddHistory(context.Context, trakt.History) error
    Scrobble(context.Context, trakt.Media, string, float64) error
}
func (d *Daemon) wakeEmbyWatch()
func (d *Daemon) drainEmbyWatchPushes(ctx context.Context) error
func (d *Daemon) runEmbyWatchWorker(ctx context.Context)
func embyWatchBackoff(attempt int) time.Duration // 1m,5m,15m,30m,1h cap
```
- daemon 增加测试可注入字段 `embyWatchClient func(*scrape.Store) embyWatchTrakt`，生产用 `d.traktClient(st)`；`drain` 仅在 `syncSettings(st).EmbyWatchSync && kv[keyTraktAccess] != ""` 时处理。
- 成功删除任务；失败 `attempts+1` 与退避 `next_retry_at`；watched 用 AddHistory（Movie `Movies:[tmdb]`；Episode `Shows:[{TMDB, Seasons:[{Number, Episodes}]}]`）；progress 用 `Scrobble(ctx, media, "pause", clamp(value,1,95))`。
- `resetTraktSyncState`：`d.cancelEmbyWatchOp()` + `st.ClearEmbyWatchPushes()`；worker 用 `context.WithTimeout(d.ctx, 20s)` 并在 d 上记录 cancel 供断开取消。
- 测试：`TestEmbyWatchWorkerSendsProgressAndWatched`、`TestEmbyWatchWorkerRetriesWithBackoff`、`TestEmbyWatchWorkerSkipsWhenDisabledOrDisconnected`、`TestEmbyWatchWorkerResumesAfterEnable`、`TestTraktDisconnectClearsEmbyWatchQueue`。

- [ ] **步骤 1：写上述失败测试（fake `embyWatchTrakt` + store）。**
- [ ] **步骤 2：运行 `go test ./internal/daemon -run 'TestEmbyWatch|TestTraktDisconnectClearsEmbyWatch'` 确认失败。**
- [ ] **步骤 3：实现 worker、取消、重试、触发与清理。**
- [ ] **步骤 4：运行 `go test ./internal/daemon` 通过。**

### 任务 6：Flutter Trakt 设置页开关

**文件：**
- 修改：`app/lib/core/models/trakt.dart`（`embyWatchSync` 默认 false，JSON `emby_watch_sync`，copyWith）
- 修改：`app/lib/features/settings/trakt_page.dart`（SettingsToggle，key `traktSyncEmbyWatchSync`）
- 修改：`app/lib/core/i18n/translations/zh.dart`、`en.dart`（`settings.traktEmbyWatchSync` / `settings.traktEmbyWatchSyncHint`，中文按设计文档文案，英文对应）
- 测试：`app/test/trakt_sync_test.dart`

- [ ] **步骤 1：更新/新增测试**
  - `TraktSyncSettings round-trips its JSON keys` 增加 `emby_watch_sync`；默认 `false`。
  - widget 测试断言 `traktSyncEmbyWatchSync` 开关存在，切换并保存后 PUT body 中 `emby_watch_sync=true`。
- [ ] **步骤 2：运行 `cd app && dart analyze`（确认新字段前测试无法通过/分析报错）。**
- [ ] **步骤 3：实现模型、翻译与开关 UI。**
- [ ] **步骤 4：运行 `cd app && dart analyze` 无错误。**

### 任务 7：全量验证与设计对照

- [ ] `go test ./...`
- [ ] `go vet -unsafeptr=false ./...`
- [ ] `cd app && dart analyze`
- [ ] 对照设计文档逐条检查：schema v21、95% 幂等/重看、Episode 仅 series TMDB、开关默认 false、关闭/未连接不入网但入队、断开清队、Emby 回传未变、无 Emby UI 改动。
