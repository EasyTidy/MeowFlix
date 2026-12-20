# 内置播放器 P1 实现计划（队列 / 章节 / 音轨 / 手动跳过）

> **面向 AI 代理的工作者：** 必需子技能：使用 subagent-driven-development（推荐）或 executing-plans 逐任务实现此计划。步骤使用复选框（`- [ ]`）语法来跟踪进度。

**目标：** 内置播放器支持队列上一集/下一集与自动连播、章节跳转、音轨切换、片头片尾手动跳过按钮，并保持进度/已看/Trakt 与 P0 一致。

**架构：** daemon 继续独占会话：`/next` `/previous` 在同一个会话 id 内切换队列条目并结算旧条目，`/skip` 复用 `pkg/skip.Tracker.Manual`；`PlaybackSession` 增加 `chapters` 与 `audio_track`；Flutter 控制器在完成时调用 `/next` 自动连播，并在 OSD 中增加章节/音轨/手动跳过入口。

**技术栈：** 沿用 P0（Go 1.26、Flutter 3.50.2、media_kit 1.2.6、Riverpod、go_router），不新增依赖。

**规格：** `docs/superpowers/specs/2026-12-19-builtin-player-subtitles-design.md` §0/§4.2/§5/§6.3/§7.1–7.2；P0 计划 `docs/superpowers/plans/2026-12-20-builtin-player-p0.md`。

## 全局约束

- 沿用 P0 的会话归属/409/410 语义；`/api/local/playstate` 对内置会话 409，外置路径不变。
- `/next` `/previous` 返回同一会话 id（避免 Flutter 侧重建会话），旧条目的最终进度只结算一次；队列耗尽时返回 `{"done":true}` 并结束会话。
- 章节来自 daemon 的 `ffprobe.ProbeChapters`，获取失败不影响播放（空列表）。
- 音轨由 media_kit 暴露并切换；`session.audio_track` 为详情页传入的 1-based 序号（0=默认）。
- schema 仍不变（P1 不写库表；P2 字幕才升 v18）。
- 提交信息中文；每任务跑 `go test ./...` 或 `cd app && flutter analyze && flutter test`。

## 审查重点（Review Focus）

1. **切换条目时的结算竞态**：`/next` 与在途 `progress` 并发时，旧条目最终进度不被旧 tick 覆盖，新条目不能写入旧条目 id 的进度；重复 `/next` 不重复结算。
2. **自动连播失败**：下一集准备失败（无文件/无权限）时跳到再下一集；全部失败则结束会话并让播放器回到页面，不悬挂。
3. **队列边界**：第一项 `/previous`、最后一项 `/next` 的行为明确（409 / done），OSD 上一集/下一集按钮在边界禁用。
4. **手动跳过**：无标记或不在区间时 `/skip` 返回 409；按钮只在当前时间位于 intro/outro 区间时显示；重复点击不重复 seek。
5. **音轨/章节**：无章节（空列表）或音轨列表为空时 UI 不崩溃；切换音轨不打断进度上报；章节跳转 clamp 到 0..duration。

---

### 任务 1：Go 会话 API 扩展（next / previous / skip + chapters/audio 字段）

**文件：**
- 修改：`internal/ui/playback.go`、`internal/ui/server.go`、`internal/ui/server_test.go`、`internal/ui/playback_test.go`
- 修改：`internal/daemon/builtin_session.go`、`internal/daemon/daemon.go`、`internal/daemon/builtin_session_test.go`
- 修改：`internal/app/app.go` 或 `internal/ffprobe` 调用处（复用 `ffprobe.ProbeChapters`）

**契约：**
```go
type PlaybackChapter struct {
    Start float64 `json:"start"`
    End   float64 `json:"end"`
    Title string  `json:"title,omitempty"`
}
// PlaybackSession 增加：
Chapters   []PlaybackChapter `json:"chapters,omitempty"`
AudioTrack int               `json:"audio_track,omitempty"`

var ErrPlaybackSessionNoSkip = errors.New("playback: no skip marker at this position")
var ErrPlaybackSessionNoSibling = errors.New("playback: no next/previous item")

// Backend 增加：
AdvancePlaybackSession(id string, delta int, position, duration float64) (*PlaybackSession, error) // nil 表示队列结束
SkipPlaybackSession(id, kind string) (PlaybackSkipAction, error)
```
路由：`POST /api/playback/sessions/{id}/next`、`POST /api/playback/sessions/{id}/previous`（body 可空 `{position,duration}`，200 返回 `PlaybackSession` 或 `{"done":true}`）、`POST /api/playback/sessions/{id}/skip`（body `{"kind":"intro"|"outro"}`，200 `PlaybackSkipAction`，无标记 409，未知 kind 400）。

行为：
- `prepareLocalItem` 额外用 `ffprobe.ProbeChapters(ctx, paths[0])` 取章节（失败忽略）；`CreatePlaybackSession` 返回 `audio_track = prep.audio`（`ui.LocalPlayOptions.Audio` 1-based）。
- `AdvancePlaybackSession(delta != 0)`：校验当前 id（stale/notfound 同 P0）；先按 `sess.saveMu` + `sess.finished` 结算旧条目最终进度（`saveLocalProgress(..., final=true)`、scrobble/presence 收尾、`requestTraktSyncNow`），清空旧条目的 tracker/scrobble/presence；按 `index+delta` 逐项尝试 `prepareLocalItem` 直到成功；找不到合法条目时调用 `finishBuiltinSession` 返回 `(nil,nil)`；找到时在同一 `builtinSession`（同一 id）上重置 position/duration/paused/lastSave/published/received/finished 并安装新 target/paths/tracker/scrobble/presence/syncState，发布 `now_playing`，返回新 DTO。重复 `/next` 仅在当前 index 基础上继续。
- `SkipPlaybackSession(id, kind)`：当前会话 + `tracker.Manual(kind, duration)`；无 tracker 或无标记返回 `ErrPlaybackSessionNoSkip`；返回 `{kind, seek_to, notify}`。
- 新条目 `syncState.resetPending = opts.FromStart`（对后续条目不重置历史）。

测试：`TestPlaybackSessionNextDoneRoute`、`TestPlaybackSessionSkipRoute`（409/400/200）、`TestBuiltinSessionAdvanceSettlesPreviousItem`（旧条目 96% 已看、新条目 position=0/queue_index=1、同 id）、`TestBuiltinSessionAdvanceSkipsBrokenItem`、`TestBuiltinSessionAdvanceLastReturnsDone`、`TestBuiltinSessionPreviousAtFirst`（NoSibling）、`TestBuiltinSessionManualSkip`（区间内返回 seek，不在区间 NoSkip）、`TestBuiltinSessionChaptersAndAudioTrack`。
- [ ] 步骤 1：写上述失败测试 → 运行 `go test ./internal/ui ./internal/daemon -run 'TestPlaybackSessionNext|TestBuiltinSessionAdvance|TestBuiltinSessionPrevious|TestBuiltinSessionManualSkip|TestBuiltinSessionChapters' -v` 确认 FAIL
- [ ] 步骤 2：实现 DTO/接口/daemon 方法/ffprobe 章节 → 运行 `go test ./internal/ui ./internal/daemon -count=1` 全绿 → Commit

### 任务 2：Flutter 会话模型/API 扩展

**文件：** 修改 `app/lib/core/player/playback_session.dart`、`app/lib/core/player/playback_api.dart`、`app/test/player_session_test.dart`、`app/test/player_page_test.dart`（Fake client）。

**契约：**
```dart
class PlaybackChapter { final double start, end; final String title; ... }
// PlaybackSession 增加 List<PlaybackChapter> chapters、int audioTrack（解析 chapters / audio_track）
abstract class PlaybackSessionClient {
  Future<PlaybackSession?> advance(String id, {required int delta, required double position, required double duration});
  Future<PlaybackSkipAction?> skip(String id, String kind);
}
```
`PlaybackApi.advance` POST `/next` 或 `/previous`，响应含 `done:true` 返回 null；`skip` POST `/skip`，409 返回 null 或抛 ApiException（UI 忽略并保底）——实现选 `try/catch ApiException → null`。

测试：fromJson 解析 chapters/audio_track；advance 成功/`done` 两条分支；skip 200/409。
- [ ] 步骤 1：写失败测试并跑 `cd app && flutter test test/player_session_test.dart` 确认 FAIL → 实现 → 全绿 → Commit

### 任务 3：Flutter 控制器队列/自动连播/手动跳过/音轨/章节状态

**文件：** 修改 `app/lib/features/player/player_engine.dart`、`builtin_player_controller.dart`、`app/test/player_page_test.dart`。

**接口扩展：**
```dart
class PlaybackAudioTrack { final int id; final String title, language; final bool selected; }
abstract class PlayerEngine {
  Stream<List<PlaybackAudioTrack>> get audioTracksStream;
  Future<void> selectAudioTrack(int id);
}
// Controller 新增：
bool get hasNext => session.queueLen > 0 && session.queueIndex + 1 < session.queueLen;
bool get hasPrevious => session.queueIndex > 0;
Future<void> next(); Future<void> previous();
Future<void> skip(String kind); // 调 api.skip → engine.seek + notice
int get currentChapter; // 按 position 计算
Future<void> jumpToChapter(int index);
List<PlaybackAudioTrack> get audioTracks;
Future<void> selectAudioTrack(int id);
```
- `_onCompleted` 先调 `api.advance(id, delta:1, position: durationSeconds, duration: durationSeconds)`：返回 null → `ended=true; _finish()`；返回新 session → `_switchTo(next)`（更新 session，清空 position/duration/notice/error，`loading=true`，重新 `engine.open(next.mediaUrl, start: next.position)`、恢复 loading=false + OSD；ticker 保持运行）。`next()/previous()` 用当前 position/duration 调 `advance(delta:±1)` 并同样切换；`advance` 失败保留当前播放并显示 notice/error。
- `MediaKitPlayerEngine`：`audioTracksStream` 由 `player.stream.tracks` 映射 `Tracks.audio`（id/title/language 与 `player.state.track.audio.id` 选中态）；`selectAudioTrack` 调 `player.setAudioTrack(AudioTrack(id: id))`；open 后若 `session.audioTrack > 0` 且音轨列表非空，选择第 `audioTrack-1` 项（仅首次加载）。
- `FakePlayerEngine` 增加音频流与 `selectAudioTrack` 记录。

测试：完成时调用 advance 并切换到下一集（更新 path/title、重置 position）；advance 返回 null 时结束；next/previous 边界/失败；manual skip 调 engine.seek；chapter/currentChapter/jump；音轨选择；自动跳过仍回归。
- [ ] 步骤 1：写失败测试 → `flutter test test/player_page_test.dart` 确认 FAIL → 实现 → 全绿 → Commit

### 任务 4：播放器页面 UI（上下集、跳过、章节、音轨）

**文件：** 修改 `app/lib/features/player/player_page.dart`、`app/lib/core/i18n/translations/en.dart`、`zh.dart`、`app/test/player_page_test.dart`。

- 底部 OSD 增加：上一集/下一集按钮（`hasPrevious/hasNext` 控制 enabled）；当 `session.skip` 的 intro/outro 区间覆盖当前 `position` 时显示「跳过片头/跳过片尾」按钮，点击 `controller.skip(kind)`；章节按钮打开底部/侧边章节列表（`chapters` + 当前高亮，点击 `jumpToChapter`）；音轨按钮打开音轨列表（`audioTracks`，点击 `selectAudioTrack`），面板用 `showModalBottomSheet` 或 OSD 内浮层，风格与现有暗色 OSD 一致。
- 进度条上按 duration 比例画章节刻度（简单 `Stack` + Positioned 小竖线）。
- 键盘：`S` 下一步? 按规格 §5.2：`S` 字幕面板（P2）、`A` 音轨面板（P1 先接音轨）；`Shift+←/→` 精确 ±1s（已有基础 seekBy 可加）；`1–9` 跳转到 10%–90%。
- 新文案 en/zh 成对：`player.previous`、`player.next`、`player.skipIntro`、`player.skipOutro`、`player.chapters`、`player.audio`、`player.noChapters`、`player.noAudio`。

测试：widget 测试验证上下集按钮 enabled/disabled、章节按钮与跳转、音轨列表与选择、跳过按钮显隐与调用。
- [ ] 步骤 1：写失败 widget 测试 → `flutter test test/player_page_test.dart` FAIL → 实现 → `flutter analyze && flutter test` 全绿 → Commit

### 任务 5：回归与文档

- [ ] 运行 `go build ./... && go vet -unsafeptr=false ./... && go test -count=1 ./... && GOOS=linux GOARCH=amd64 go build ./... && cd app && flutter analyze && flutter test`；补跑 `go test -race ./internal/daemon -run 'TestBuiltin'`。
- [ ] 更新 `STATE.md`/`HANDOFF.md`/`CHANGELOG.md` 记录 P1；本机人工冒烟（剧集连播、上一集、章节、音轨、手动跳过、Trakt 进度）若无法执行明确标注未验证。

## 自检

- 规格覆盖：P1 要求的队列/自动下一集/章节/音轨/手动跳过/片尾已看/Trakt 回归均有任务承接；字幕与 HDR 直通仍归 P2/后续。
- 类型一致性：`AdvancePlaybackSession`/`SkipPlaybackSession` 的 DTO 与 Flutter `advance`/`skip` 一一对应；`PlaybackChapter` 字段与 ffprobe 输出匹配。
- 审查重点的测试已分配到任务 1（结算/竞态/边界/跳过/章节音轨）、任务 2（done/409）、任务 3（自动连播/失败/边界/跳过/章节/音轨）、任务 4（按钮边界与显隐）。
