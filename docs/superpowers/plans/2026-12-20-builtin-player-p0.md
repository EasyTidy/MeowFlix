# 内置播放器 P0 实现计划

> **面向 AI 代理的工作者：** 必需子技能：使用 subagent-driven-development（推荐）或 executing-plans 逐任务实现此计划。步骤使用复选框（`- [ ]`）语法来跟踪进度。

**目标：** Flutter 桌面壳能用内置播放器（media_kit/libmpv）完整播放本地库电影，进度、已看与片头片尾结算仍由 Go daemon 统一负责。

**架构：** daemon 新增 daemon 独占的内置会话（`/api/playback/sessions` 系列接口），复用现有本地曲目准备、`saveLocalProgress`、Trakt scrobble/Check-in 与 `pkg/skip.Tracker`；Flutter 新增 `core/player` 会话 API 与 `/player` 顶层路由，用 media_kit 渲染并每秒上报位置；`players.default` 增加 `builtin`，外置播放器路径保持不变。

**技术栈：** Go 1.26、Flutter 3.50.2 / Dart 3.13、media_kit（libmpv）、Riverpod 3、go_router 16。

**规格：** `docs/superpowers/specs/2026-12-19-builtin-player-subtitles-design.md`（已评审，2026-12-20）

## 全局约束

- Go 1.26.0；`go vet -unsafeptr=false ./...`、`go test -count=1 ./...`、`GOOS=linux GOARCH=amd64 go build ./...` 必须通过。
- Flutter 侧 `flutter analyze`、`flutter test` 必须通过；Web 静态资源未改动时不需要 node 校验。
- schema 版本 P0 不改（v18 留给 P2 字幕偏好表）。
- `/api/local/play` 与 `/api/local/playstate` 对外置播放器的既有语义不变；Web 设置页 / CLI / MCP 仍走外置播放器。
- 提交信息用中文；不把 API Key、token 或机器路径写进代码与文档。

## 审查重点（Review Focus）

1. **旧会话迟到的 progress/stop**：切到新会话或已结束后，旧 id 的请求不能污染当前会话、不能重复结算已看——按 410/幂等 stop 处理。
2. **libmpv 打开失败或文件缺失**：会话不应悬挂在 daemon 里，Flutter 返回页面并显示可读错误，不留下伪 now_playing 或进度。
3. **结束/停止的幂等**：`ended`、用户按 Esc/pop、窗口关闭、重复 `stop` 只结算一次；未达 95% 不误标已看。
4. **外置播放回归**：`players.default` 非 `builtin` 时 `/api/local/play` 行为完全不变；内置会话期间 `/api/local/playstate` 返回 409 而不是误控外部播放器。
5. **进度节流与片头片尾**：1 秒一次 progress 不应每次写库（沿用 3 秒节流与库事件去重）；自动跳过只触发一次并返回正确的 seek 目标。

---

### 任务 1：Go 播放会话 HTTP 契约与处理器

**文件：**
- 创建：`internal/ui/playback.go`
- 创建：`internal/ui/playback_test.go`
- 修改：`internal/ui/server.go`（`Backend` 接口约 167 行后新增 4 个方法；`localRoutes` 注册后调用 `h.playbackRoutes(mux)`）
- 修改：`internal/ui/server_test.go`（`fakeBackend` 实现新方法）

**接口与类型：**
```go
// internal/ui/playback.go
var (
    ErrPlaybackSessionNotFound = errors.New("playback session not found")
    ErrPlaybackSessionStale    = errors.New("playback session is no longer active")
    ErrBuiltinControlled       = errors.New("playback is controlled by the built-in player")
)

type PlaybackSessionRequest struct {
    ItemID     int64  `json:"item_id"`
    FromStart  bool   `json:"from_start,omitempty"`
    FromHere   bool   `json:"from_here,omitempty"`
    PlaylistID int64  `json:"playlist_id,omitempty"`
    Path       string `json:"path,omitempty"`
    Audio      int    `json:"audio,omitempty"`
}

type PlaybackSession struct {
    ID         string       `json:"id"`
    ItemID     int64        `json:"item_id"`
    Title      string       `json:"title"`
    MediaURL   string       `json:"media_url"` // 本地文件路径
    Position   float64      `json:"position"`  // 起始秒
    Duration   float64      `json:"duration,omitempty"`
    Paused     bool         `json:"paused"`
    Player     string       `json:"player"` // "builtin"
    Skip       *skip.Status `json:"skip,omitempty"`
    QueueLen   int          `json:"queue_len,omitempty"`
    QueueIndex int          `json:"queue_index,omitempty"`
}

type PlaybackProgressRequest struct {
    Position float64 `json:"position"`
    Duration float64 `json:"duration,omitempty"`
    Paused   bool    `json:"paused,omitempty"`
    State    string  `json:"state,omitempty"` // "" | playing | paused | ended
}

type PlaybackSkipAction struct {
    Kind   string  `json:"kind"`
    SeekTo float64 `json:"seek_to"`
    Notify string  `json:"notify,omitempty"`
}

type PlaybackProgressResult struct {
    Skip   *PlaybackSkipAction `json:"skip,omitempty"`
    PollMS int                 `json:"poll_ms,omitempty"`
}

// Backend additions
CreatePlaybackSession(req PlaybackSessionRequest) (*PlaybackSession, error)
PlaybackSession(id string) (*PlaybackSession, error)
ReportPlaybackProgress(id string, req PlaybackProgressRequest) (PlaybackProgressResult, error)
StopPlaybackSession(id string, position, duration float64) error
```

路由：`POST /api/playback/sessions`、`GET /api/playback/sessions/{id}`、`POST /api/playback/sessions/{id}/progress`、`POST /api/playback/sessions/{id}/stop`。

- [ ] **步骤 1：编写失败的处理器测试**（`internal/ui/playback_test.go`）

`TestPlaybackSessionCreateRoute`：fake 返回 `{ID:"s1",ItemID:7,Title:"Movie",MediaURL:"/m.mkv",Position:12,Player:"builtin",QueueLen:1,QueueIndex:0}`；POST 体 `{"item_id":7}` 返回 200 且 JSON 含 `media_url` 与 `position:12`；空/非法 `item_id` 返回 400。
`TestPlaybackSessionGetMissing`：fake 返回 `ErrPlaybackSessionNotFound` → 404。
`TestPlaybackProgressStale`：fake 返回 `ErrPlaybackSessionStale` → 410。
`TestPlaybackProgressSkipAction`：fake 返回 `PlaybackProgressResult{Skip:&PlaybackSkipAction{Kind:"intro",SeekTo:90,Notify:"..."},PollMS:1000}` → 200 且字段透传；`state:"bogus"` → 400。
`TestPlaybackStopAllowsEmptyBody`：POST stop 空 body → 200 并调用 fake（记录 position/duration=0）。

- [ ] **步骤 2：运行测试确认失败**

运行：`go test ./internal/ui -run 'TestPlayback' -v`
预期：FAIL（编译错误：类型/方法未定义）。

- [ ] **步骤 3：实现类型、处理器与路由**

`internal/ui/playback.go` 按上面契约实现 handler：错误映射用 `errors.Is`（NotFound→404、Stale→410、其它→422）；progress 校验 state；stop 允许空 body（`io.EOF` 不报错）。在 `server.go` 注册路由并扩展 `Backend`，在 `server_test.go` 的 `fakeBackend` 补方法（字段记录最近请求）。

- [ ] **步骤 4：运行测试确认通过**

运行：`go test ./internal/ui -count=1`
预期：PASS（含既有 ui 测试）。

- [ ] **步骤 5：Commit**

```bash
git add internal/ui/playback.go internal/ui/playback_test.go internal/ui/server.go internal/ui/server_test.go
git commit -m "feat(playback): 新增内置播放会话 HTTP 契约与处理器"
```

### 任务 2：daemon 内置会话核心

**文件：**
- 创建：`internal/daemon/builtin_session.go`
- 创建：`internal/daemon/builtin_session_test.go`
- 修改：`internal/daemon/daemon.go`（`Daemon` 结构体加 `builtinMu sync.Mutex`、`builtinSess *builtinSession`、`builtinSeen map[string]bool`/`builtinDone map[string]bool`；`startLocalQueueItem` 抽出 `prepareLocalItem`；`nowPlaying` 改为方法 `func (d *Daemon) nowPlaying(a *app.App)` 并优先内置会话；`LocalStop` 同时结束内置会话）
- 修改：`internal/daemon/agent.go`（`LocalNowPlaying` 优先返回内置会话）

**类型与函数：**
```go
type builtinSession struct {
    id     string
    st     *scrape.Store
    ids    []int64 // 队列 item id（P1 使用，P0 只暴露长度/下标）
    index  int
    opts   ui.LocalPlayOptions
    target *scrape.Item
    title  string
    paths  []string
    tracker *skip.Tracker
    scrobble *traktScrobble
    presence *traktPresence
    syncState *progressSyncState

    mu        sync.Mutex
    position  float64
    duration  float64
    paused    bool
    lastSave  time.Time
    published bool
    ended     bool
}

type localItemPrep struct {
    target *scrape.Item
    title  string
    paths  []string
    start  float64
    audio  int
    tracker *skip.Tracker
}

func (d *Daemon) prepareLocalItem(st *scrape.Store, itemID int64, first bool, opts ui.LocalPlayOptions) (*localItemPrep, error)
func (d *Daemon) CreatePlaybackSession(req ui.PlaybackSessionRequest) (*ui.PlaybackSession, error)
func (d *Daemon) PlaybackSession(id string) (*ui.PlaybackSession, error)
func (d *Daemon) ReportPlaybackProgress(id string, req ui.PlaybackProgressRequest) (ui.PlaybackProgressResult, error)
func (d *Daemon) StopPlaybackSession(id string, position, duration float64) error
func (d *Daemon) builtinNowPlaying() *playback.NowPlaying
```

行为：
- `CreatePlaybackSession`：停掉现有外置/内置本地播放；`localPlayQueue` + `prepareLocalItem` 解析当前条目；新 id（`crypto/rand` 16 字节 hex）；启动 `startTraktScrobble`/`startTraktPresence` 并写入 `d.setScrobble`/`d.setPresence`；发布 `now_playing`。
- `ReportPlaybackProgress`：未知 id→`ErrPlaybackSessionNotFound`；已结束或历史 id→`ErrPlaybackSessionStale`；更新位置/时长/暂停；调 scrobble/presence 的 `progress`；`tracker.Observe(pos,dur)` 有跳过决定时返回 `Skip`，`FastPoll(pos)` 时 `PollMS=1000`；满足 `time.Since(lastSave)>=3*time.Second || (dur>0 && pos>=dur-1) || state=="ended"` 时 `saveLocalProgress(..., state=="ended", now)`；首次成功写入后 `publishLibrary(target.ID)` 一次；`publishNowPlaying`；`state=="ended"` 走结算（最终保存、`scrobble.finish`、`presence.finishAndThen(d.requestTraktSyncNow)` 或 `d.requestTraktSyncNow()`、清空当前会话、发布 now_playing）。
- `StopPlaybackSession`：当前 id 结算（参数 >0 时覆盖位置/时长）并清空；已结算过的 id 再次 stop 返回 nil（幂等）；未知 id→NotFound。
- `PlaybackSession(id)`：仅当前 id 返回快照，否则 NotFound。
- `prepareLocalItem` 与 `startLocalQueueItem` 共用，外置路径行为不变。

- [ ] **步骤 1：编写失败的测试**（`internal/daemon/builtin_session_test.go`，用 `queueTestStore` + `&Daemon{log: slog.New(...), events: ui.NewEventHub()}`，`d.local.Store(st)`）：至少覆盖：
  - `TestBuiltinSessionCreateAndProgressSaves`：创建电影会话返回路径/起点/`Player=="builtin"`；progress 到 30s/100s 保存 `st.Progress` 并返回 `PollMS`；再 progress 不重复发布库事件（检查 `events` 或保存次数）。
  - `TestBuiltinSessionStaleIDRejected`：新建第二个会话后，旧 id progress 返回 `ui.ErrPlaybackSessionStale`，新 id 正常；结束后的 stop 再调仍为 nil。
  - `TestBuiltinSessionEndedFinalizesOnce`：progress `state:"ended"` 位置 96/100 后进度清空/已看为真（无 Trakt 配置时仅本地），再次 ended 返回 Stale，now_playing 为空。
  - `TestBuiltinSkipReturnedInProgress`：种子 `skip_markers`（intro 10–90s）且开启自动片头，progress 到 15s 返回 `Skip.Kind=="intro"`、`SeekTo` 90。
  - `TestLocalPlaystateRejectsBuiltin`：内置会话期间 `LocalPlaystate("PlayPause",0)` 返回 `ui.ErrBuiltinControlled`。
  - `TestPrepareLocalItemMatchesExternal`：`prepareLocalItem` 返回的 paths/title/start 与现有队列规则一致（series 取 resume episode）。

- [ ] **步骤 2：运行测试确认失败**

运行：`go test ./internal/daemon -run 'TestBuiltin|TestPrepareLocalItem|TestLocalPlaystateRejectsBuiltin' -v`
预期：FAIL（方法/类型未定义）。

- [ ] **步骤 3：实现 `builtin_session.go` 并抽取 `prepareLocalItem`、改造 `nowPlaying`/`LocalStop`/`LocalNowPlaying`**

`LocalPlaystate` 在内置会话存在时直接返回 `ui.ErrBuiltinControlled`；`LocalStop` 先结算内置会话再走原逻辑。

- [ ] **步骤 4：运行测试确认通过**

运行：`go test ./internal/daemon -count=1`
预期：PASS（含既有 daemon 测试）。

- [ ] **步骤 5：Commit**

```bash
git add internal/daemon/builtin_session.go internal/daemon/builtin_session_test.go internal/daemon/daemon.go internal/daemon/agent.go
git commit -m "feat(playback): daemon 内置播放会话核心与进度结算"
```

### 任务 3：本地 playstate 409 映射与播放器默认配置暴露

**文件：**
- 修改：`internal/ui/local.go`（`localPlaystate` 对 `errors.Is(err, ErrBuiltinControlled)` 返回 409）
- 修改：`internal/ui/server.go`（`Status` 增加 `PlayerDefault string \`json:"player_default"\``）
- 修改：`internal/daemon/daemon.go`（`Status()` 填 `PlayerDefault: cfg.Players.Default`）
- 修改：`internal/ui/server_test.go`（测试 409；fakeBackend 状态构造如需）
- 修改：`internal/daemon/daemon_test.go`（若有 status 测试则补断言 `player_default`，否则新增小测试 `TestStatusIncludesPlayerDefault`）

- [ ] **步骤 1：编写失败的测试**：`TestLocalPlaystateBuiltinConflict`（h.b 返回 `ui.ErrBuiltinControlled` → 409）；`TestStatusIncludesPlayerDefault`（配置 `players.default: builtin` → Status JSON 含 `"player_default":"builtin"`）。
- [ ] **步骤 2：运行测试确认失败**：`go test ./internal/ui ./internal/daemon -run 'TestLocalPlaystateBuiltinConflict|TestStatusIncludesPlayerDefault' -v` → FAIL。
- [ ] **步骤 3：实现映射与字段**。
- [ ] **步骤 4：运行测试确认通过**：`go test ./internal/ui ./internal/daemon -count=1` → PASS。
- [ ] **步骤 5：Commit**：`git add ... && git commit -m "feat(playback): 内置会话占用时 playstate 返回 409 并在状态中暴露默认播放器"`

### 任务 4：Flutter 依赖、会话模型与内置播放分发

**文件：**
- 修改：`app/pubspec.yaml`（`flutter pub add media_kit media_kit_video media_kit_libs_video` 解析出的版本）
- 创建：`app/lib/core/player/playback_session.dart`
- 创建：`app/lib/core/player/playback_api.dart`
- 创建：`app/lib/core/player/player_session_provider.dart`
- 修改：`app/lib/core/models/status.dart`（解析 `player_default`）
- 修改：`app/lib/core/source/local_source.dart`（`play` 在 `builtinEnabled` 时调会话 API，失败回退 `/api/local/play`）
- 修改：`app/lib/core/providers.dart`（`mediaSourceProvider` 向 LocalSource 传 `builtinEnabled: () => status.playerDefault == 'builtin'` 与 `onBuiltinSession: (s) { ref.read(playerSessionProvider.notifier).open(s); }`）
- 修改：`app/lib/features/settings/playback_page.dart`（`_players` 加 `('builtin','option.builtin')`）
- 创建：`app/test/player_session_test.dart`（模型 fromJson、LocalSource builtin 分发）
- 修改：`app/lib/core/i18n/translations/en.dart`、`zh.dart`（`option.builtin` 等新文案）

**模型/API：**
```dart
class PlaybackSession {
  final String id; final int itemId; final String title;
  final String mediaUrl; final double position; final double duration;
  final bool paused; final int queueLen; final int queueIndex;
  factory PlaybackSession.fromJson(Map<String, dynamic> json) ...
}
class PlaybackProgressResult { final PlaybackSkipAction? skip; final int pollMs; ... }

class PlaybackApi {
  PlaybackApi(this._client);
  Future<PlaybackSession> create({required int itemId, bool fromStart=false, bool fromHere=false, int? playlistId, String? path, int audio=0});
  Future<PlaybackProgressResult> progress(String id, {required double position, required double duration, required bool paused, String state='playing'});
  Future<void> stop(String id, {double position=0, double duration=0});
}
```
`LocalSource.play` 在 `builtinEnabled?.call() == true` 时：调 `PlaybackApi.create(...)` → `onBuiltinSession?.call(session)`；`on Object` 捕获后回退执行原有 `api/local/play`（回退也失败则抛出回退错误）。

- [ ] **步骤 1：编写失败的测试**：`PlaybackSession.fromJson` 解析全部字段；`LocalSource` 用假 ApiClient 断言 builtin 开启时 POST `api/playback/sessions` 且不进 `api/local/play`，builtin 关闭时只 POST `api/local/play`，builtin 创建失败时回退 `api/local/play`。（参考 `app/test/local_source_test.dart` 的 fake client 写法。）
- [ ] **步骤 2：运行测试确认失败**：`cd app && flutter test test/player_session_test.dart` → FAIL。
- [ ] **步骤 3：先加依赖**：`cd app && flutter pub add media_kit media_kit_video media_kit_libs_video`（若版本冲突，记录并选兼容 Flutter 3.50.2 的版本），再实现模型/API/provider/LocalSource/settings/i18n。
- [ ] **步骤 4：运行测试与静态检查**：`cd app && flutter analyze && flutter test test/player_session_test.dart` → PASS。
- [ ] **步骤 5：Commit**：`git add app/pubspec.yaml app/pubspec.lock app/lib/core/player app/lib/core/models/status.dart app/lib/core/source/local_source.dart app/lib/core/providers.dart app/lib/features/settings/playback_page.dart app/lib/core/i18n/translations app/test/player_session_test.dart && git commit -m "feat(ui): 接入内置播放会话 API 与 players.default=builtin 分发"`

### 任务 5：Flutter 内置播放器页面与基础 OSD

**文件：**
- 创建：`app/lib/features/player/player_engine.dart`（抽象 `PlayerEngine` + `MediaKitPlayerEngine`）
- 创建：`app/lib/features/player/builtin_player_controller.dart`（会话生命周期、1 秒 progress 上报、skip 执行、ended/stop 结算、OSD 状态）
- 创建：`app/lib/features/player/player_page.dart`（视频渲染 + 底部 OSD + 顶部标题 + 错误态）
- 修改：`app/lib/router.dart`（ShellRoute 之外顶层 `GoRoute('/player')`，`NoTransitionPage`）
- 修改：`app/lib/features/shell/app_shell.dart`（`ref.listen(playerSessionProvider, ...)` 打开 `/player`；离开时清理）
- 创建：`app/test/player_page_test.dart`（用 FakePlayerEngine 测试控制器与页面）
- 修改：`app/lib/features/shell/now_playing_bar.dart`（内置会话时不显示重复控制条或仅展示；实现最小：`player == 'builtin'` 时隐藏该条，避免与播放器 OSD 冲突）

**接口：**
```dart
abstract class PlayerEngine {
  Stream<Duration> get positionStream;
  Stream<Duration> get durationStream;
  Stream<bool> get playingStream;
  Stream<void> get completedStream;
  Widget buildVideo();
  Future<void> open(String path, {double start = 0});
  Future<void> play();
  Future<void> pause();
  Future<void> seek(Duration position);
  Future<void> setVolume(double volume); // 0..100
  Future<void> dispose();
}
```
`BuiltinPlayerController` 状态：`position/duration/paused/volume/showOsd/error/loading`；`open(session)` 调 engine.open；启动 1 秒 Timer 调 `PlaybackApi.progress`；收到 `skip` 时 `engine.seek` 并显示通知文字 2 秒；`completed`/`ended` 时调用 `progress(state:'ended')` 后 `close()`；`close()` 调 `api.stop`（幂等）并 dispose engine；`togglePlay`/`seekBy`/`seekTo`/`setVolume`/`toggleMute`。

页面：全屏黑色背景 + `engine.buildVideo()`；键盘 `Space` 播放/暂停、`←/→` ±5s、`↑/↓` 音量 ±5、`F` 切换全屏（`window_manager` 的 `setFullScreen`）、`Esc` 先退出全屏再关闭；底部 OSD hover/按键显示 3 秒后淡出：进度条（可拖）、当前/总时长、播放暂停、后退/前进 10s、音量静音、倍速（基础 1.0x 可留 P1）、退出按钮。

- [ ] **步骤 1：编写失败的控制器/页面测试**：`FakePlayerEngine` 记录 open/seek/play/pause/dispose；假 PlaybackApi 记录 progress/stop。验证：打开会话加载媒体；播放 2 秒后上报 progress 位置；收到 skip 后 engine.seek 到目标；关闭时只调用一次 stop 且 dispose；错误时页面显示错误文本并调用 stop。
- [ ] **步骤 2：运行测试确认失败**：`cd app && flutter test test/player_page_test.dart` → FAIL。
- [ ] **步骤 3：实现 engine/controller/page/router/shell/now_playing_bar**。
- [ ] **步骤 4：运行验证**：`cd app && flutter analyze && flutter test` → 全部 PASS；`go test ./internal/ui ./internal/daemon -count=1` → PASS。
- [ ] **步骤 5：Commit**：`git add app/lib/features/player app/lib/router.dart app/lib/features/shell app/test/player_page_test.dart && git commit -m "feat(ui): 内置播放器页面、基础 OSD 与会话进度上报"`

### 任务 6：全量回归、文档与交付检查

**文件：**
- 修改：`STATE.md`、`HANDOFF.md`、`CHANGELOG.md`（P0 记录与测试证据；README 功能说明暂按用户要求等计划内容更新）

- [ ] **步骤 1：运行完整校验**
```bash
go build ./...
go vet -unsafeptr=false ./...
go test -count=1 ./...
GOOS=linux GOARCH=amd64 go build ./...
cd app && flutter analyze && flutter test
```
预期全部通过。
- [ ] **步骤 2：本机冒烟（Windows）**：`./scripts/dev.sh --ui`，设置 `players.default=builtin`，播一部本地电影：确认时长/进度显示、拖动、暂停、Esc 退出、`GET /api/local/continue` 进度已保存、无外置 mpv 进程启动；`/api/local/play` 仍能启动外置播放器。
- [ ] **步骤 3：更新 STATE/HANDOFF/CHANGELOG 并 commit**：`git commit -m "docs: 记录内置播放器 P0 进度与验证"`

## 自检

- 规格覆盖：P0 要求（会话 API、media_kit 接入、基础 OSD、进度保存、外置回退、片头片尾按钮/自动跳过）均有任务承接；队列/下一集/章节/音轨完整交互与字幕归 P1/P2，不在本计划。
- 类型一致性：上面任务 1 的 DTO/Backend 方法名与任务 2/3 的 daemon 实现、任务 4/5 的 Flutter API 一一对应。
- 审查重点对应的测试已分配到任务 1（stale 410/空 stop）、任务 2（重放/ended 幂等/重复 stop/skip/playstate 409）、任务 4（外置回退）、任务 5（错误态清理、关闭只 stop 一次）。
