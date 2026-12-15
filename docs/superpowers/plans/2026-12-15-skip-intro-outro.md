# 跳过片头 / 片尾 实现计划

> **面向 AI 代理的工作者：** 必需子技能：使用 subagent-driven-development（推荐）或 executing-plans 逐任务实现此计划。步骤使用复选框（`- [ ]`）语法来跟踪进度。

**目标：** 本地库播放与投屏/队列播放共用一套片头/片尾标记（手动 + ffprobe 章节 + IntroDB 外部库）与自动跳过逻辑，now-playing 条提供手动跳过按钮，设置页可开关。

**架构：** SQLite schema v13 新增 `skip_markers` 表；新包 `pkg/skip` 提供目标键、按字段合并、Tracker 判定、章节匹配、IntroDB 客户端与 Provider 链；daemon 组装解析链并注入 `playback.Controller` 与 `App.PlayLocal`；HTTP API 暴露标记读写与手动跳过。

**技术栈：** Go 1.26（纯标准库 HTTP、modernc.org/sqlite）、Flutter（Riverpod）、原生 JS（WebView）、httptest fixture。

**规格：** `docs/superpowers/specs/2026-12-15-skip-intro-outro-design.md`

## 全局约束

- 来源优先级固定 `manual > chapters > external`，按字段合并。
- 默认自动跳过片头与片尾，设置项为 `*bool`（nil 视为 true）。
- `pkg/skip` 不依赖 `internal/`；`pkg/scrape` 不依赖 `pkg/skip`（避免循环）。
- 外部 IntroDB 读取需 `imdb_id`；`external_url` 留空用 `https://api.introdb.app`，HTTP 超时 5 秒。
- 章节匹配只看标题（`(?i)intro|opening|片头|opening credits`、`(?i)outro|ending|credits|片尾|ending credits`），不做时长猜测。
- 负缓存 TTL 7 天；外部失败不写负缓存。
- 所有新文案同步中英文（Go i18n、Web `i18n.js`、Flutter `translations/zh.dart` + `en.dart`）。
- 改动平台相关 Go 文件后做 Linux 交叉编译检查。

## 审查重点（Review Focus）

- 播放位置刚好等于 `intro_start` / `intro_end` / `outro_start` 时是否按规格只跳一次且不越界（边界值测试）。
- `runtime` 未知或 `0` 时片尾 Decision 不得 seek 到负数或 0 之前（测试 `Observe` 与 `Manual`）。
- 标记的 `start >= end` 或超过 `runtime` 时该字段被丢弃、其余字段仍生效（校验测试）。
- 外部库超时/非 2xx/坏 JSON 时播放不得被阻塞或报错（httptest 失败测试）。
- 手动字段为 `null` 清除后 `Resolve` 必须回落到 chapters/external，而不是保留旧 manual 值（store + chain 测试）。

---

### 任务 1：`skip_markers` 表与 Store 读写（schema v13）

**文件：**
- 修改：`pkg/scrape/store.go`（`schemaVersion` 12 → 13，`schema` 追加表）
- 创建：`pkg/scrape/skip_store.go`
- 测试：`pkg/scrape/skip_store_test.go`

签名：
```go
type SkipMarkerRow struct {
    TargetKey  string
    Source     string // manual | chapters | external
    IntroStart, IntroEnd, OutroStart, OutroEnd *float64
    Confidence float64
    FetchedAt  time.Time
}
func (s *Store) SkipMarkers(targetKey string) ([]SkipMarkerRow, error)
func (s *Store) SaveSkipMarker(row SkipMarkerRow) error // upsert (target_key, source)
func (s *Store) DeleteSkipMarker(targetKey, source string) error
```

测试：`TestSkipMarkersRoundTrip`、`TestSkipMarkerUpsertReplaces`（保存两次同 source 只剩一行）、`TestSkipMarkersSchemaVersion13`（Open 后 `PRAGMA user_version` = 13 且表存在）。

---

### 任务 2：`pkg/skip` 目标键、Markers 合并与校验

**文件：**
- 创建：`pkg/skip/target.go`、`pkg/skip/markers.go`
- 测试：`pkg/skip/markers_test.go`

签名：
```go
type Field int
const (FieldIntroStart Field = iota; FieldIntroEnd; FieldOutroStart; FieldOutroEnd)
type Kind string
const (KindIntro Kind = "intro"; KindOutro Kind = "outro")
type Markers struct {
    IntroStart, IntroEnd, OutroStart, OutroEnd *float64
    Sources map[Field]string
}
type Target struct {
    Key string
    Kind string // movie | episode ("" 表示未知，按剧集/无季集处理)
    TMDBID int64
    ImdbID string
    Season, Episode int
    LocalPaths []string
    Runtime float64 // 秒，0 未知
}
func Ptr(v float64) *float64
func TMDBMovieKey(tmdbID int64) string
func TMDBEpisodeKey(tmdbID int64, season, episode int) string
func IMDBMovieKey(imdbID string) string
func IMDBEpisodeKey(imdbID string, season, episode int) string
func ItemKey(libraryID int64, itemKey string) string
func Merge(providers []ProviderResult, runtime float64) Markers // 按传入优先级
func Validate(m Markers, runtime float64) Markers // 丢弃非法字段
func (m Markers) Status(active Kind) Status // JSON: intro_start... active
func (m Markers) HasAny() bool
type Provider interface { Name() string; Lookup(ctx context.Context, t Target) (Markers, error) }
type ProviderResult struct { Name string; Markers Markers }
```

测试：`TestTargetKeys`；`TestMergePriorityByField`（manual 覆盖 chapters 覆盖 external，缺失字段用低优先级补齐，Sources 记录来源）；`TestValidateDropsInvalidFields`（start>=end、end>runtime、负数、runtime 为 0 时不按 runtime 丢弃）。

---

### 任务 3：`pkg/skip.Tracker`

**文件：**
- 创建：`pkg/skip/tracker.go`
- 测试：`pkg/skip/tracker_test.go`

签名：
```go
type Decision struct { Kind Kind; SeekTo float64; Notify string }
type Tracker struct { ...; mu sync.Mutex }
func NewTracker(m Markers, autoIntro, autoOutro bool) *Tracker
func (t *Tracker) Markers() Markers
func (t *Tracker) Observe(pos, dur float64) Decision
func (t *Tracker) Manual(kind Kind, dur float64) (Decision, bool)
func (t *Tracker) Active(pos float64) Kind
func (t *Tracker) FastPoll(pos float64) bool
```
规则：片头 `pos >= start && pos < end` 未锁存 → SeekTo=end、锁存、Notify=`"已跳过片头"`；片尾 `pos >= outro_start` 未锁存 → SeekTo=`max(outro_start, dur-0.5)`（dur<=0 时用 outro_end，否则不动作）、Notify=`"已跳过片尾"`；`Manual` 不检查锁存但会设置锁存；自动开关关闭时 `Observe` 不动作（`Manual` 仍可用）；`FastPoll` 在未锁存区间 `start-15 <= pos < end` 返回 true。测试 `TestObserveSkipsIntroOnce`、`TestObserveSkipsOutroToEnd`、`TestObserveNoMarkersNoop`、`TestObserveRespectsAutoFlags`、`TestManualSkip`、`TestActive`、`TestFastPoll`、`TestTrackerBoundaries`。

---

### 任务 4：共享 ffprobe 包与章节匹配

**文件：**
- 创建：`internal/ffprobe/ffprobe.go`（自 `internal/ui/ffprobe.go` 迁移 `Find/Ensure/download/管理目录`）、`internal/ffprobe/ffprobe_windows.go`、`internal/ffprobe/ffprobe_other.go`、`internal/ffprobe/chapters.go`
- 修改：`internal/ui/ffprobe.go`、`ffprobe_windows.go`、`ffprobe_other.go` 改为薄包装调用 `internal/ffprobe`
- 创建：`pkg/skip/chapters.go`；测试：`pkg/skip/chapters_test.go`、`internal/ffprobe/chapters_test.go`

签名：
```go
// internal/ffprobe
func Find() (string, error)
func Ensure(log *slog.Logger)
type Chapter struct { Start, End float64; Title string }
func ProbeChapters(ctx context.Context, path string) ([]Chapter, error)
// pkg/skip
type Chapter struct { Start, End float64; Title string }
func MatchChapters(chapters []Chapter) Markers
```
`MatchChapters` 大小写不敏感匹配片头/片尾标题，多命中取第一个，命中标题的 `Start`/`End` 写入对应字段；非匹配标题忽略。`ProbeChapters` 执行 `ffprobe -v error -show_chapters -of json <path>` 并解析 `start_time`/`end_time`。测试 `TestMatchChaptersTitles`（中英文、大小写、忽略无关标题、多命中取第一个）、`TestProbeChaptersParsesJSON`（用临时假 ffprobe 脚本或 HTTP fixture，Windows 用 helper 脚本；解析 `chapters` JSON fixture）。

---

### 任务 5：IntroDB 外部客户端与 TMDB→IMDb 解析

**文件：**
- 修改：`pkg/scrape/tmdb.go`（新增 `ExternalIMDB(ctx, kind string, tmdbID int64) (string, error)`，调用 `/movie/{id}/external_ids` 或 `/tv/{id}/external_ids`）
- 创建：`pkg/skip/introdb.go`；测试：`pkg/skip/introdb_test.go`、`pkg/scrape/tmdb_test.go` 追加用例

签名：
```go
type ExternalClient interface { Lookup(ctx context.Context, t Target) (Markers, error) }
type IntroDBClient struct {
    BaseURL string        // 空 = https://api.introdb.app
    HTTPClient *http.Client // 默认 5s 超时
    ResolveIMDB func(ctx context.Context, t Target) (string, error)
}
func (c *IntroDBClient) Lookup(ctx context.Context, t Target) (Markers, error)
```
契约：`GET {base}/segments?imdb_id=<id>`；剧集加 `&season=&episode=`；电影加 `&is_movie=true`。解析 `intro`/`outro` 的 `start_sec`/`end_sec`（缺失时 `start_ms`/`end_ms` ÷1000）；非 2xx / 超时 / 坏 JSON 返回 error；`intro` 映射片头、`outro` 映射片尾。只有 `TMDBID` 时先通过 `ResolveIMDB`（若提供）解析；无任何 ID 返回空 Markers, nil。测试 `TestIntroDBTVEpisodeLookup`、`TestIntroDBMovieLookup`、`TestIntroDBNon2xx`、`TestIntroDBTimeout`、`TestIntroDBBadJSON`、`TestIntroDBResolvesIMDBFromTMDB`。

---

### 任务 6：Provider 链（manual / chapters / external）与缓存

**文件：**
- 创建：`pkg/skip/chain.go`；测试：`pkg/skip/chain_test.go`

签名：
```go
type MarkerStore interface {
    SkipMarkers(targetKey string) ([]scrape.SkipMarkerRow, error)
    SaveSkipMarker(row scrape.SkipMarkerRow) error
    DeleteSkipMarker(targetKey, source string) error
}
type ManualProvider struct { Store MarkerStore }
type ChapterProvider struct { Store MarkerStore; Probe func(ctx context.Context, path string) ([]Chapter, error) }
type ExternalProvider struct { Store MarkerStore; Client ExternalClient; TTL time.Duration; Now func() time.Time }
type Resolver struct { Providers []Provider; Now func() time.Time } // 按优先级
func (r *Resolver) Resolve(ctx context.Context, t Target) (Markers, error)
func BuildTarget(...)? // 由 daemon 构造
```
行为：Manual 读取 manual 行；ChapterProvider 仅当 `len(t.LocalPaths)>0`，无 chapters 行时探测首选路径并写入（含空结果），已有行直接读；ExternalProvider 无行或 `fetched_at` 超过 TTL（默认 7d）时调用 Client，成功写行（空也写负缓存），失败不写；`Resolver.Resolve` 依次调用所有 Provider，单个 Provider 出错忽略，合并后 `Validate(m, t.Runtime)`。测试：`TestChainManualOverridesChaptersOverridesExternal`、`TestChainChapterCached`（Probe 只调用一次）、`TestChainChapterProbeFailureIsIgnored`、`TestChainExternalNegativeCacheTTL`（TTL 内不重复请求、过期后重查）、`TestChainExternalFailureNotCached`、`TestChainClearedManualFallsBack`。

---

### 任务 7：配置 `playback.skip`

**文件：**
- 修改：`internal/config/config.go`；测试：`internal/config/config_test.go`（追加）
- 模板：`configs/meowflix.example.yaml`（追加注释示例）

```go
type SkipConfig struct {
    AutoIntro      *bool  `yaml:"auto_intro" json:"auto_intro,omitempty"`
    AutoOutro      *bool  `yaml:"auto_outro" json:"auto_outro,omitempty"`
    ExternalLookup *bool  `yaml:"external_lookup" json:"external_lookup,omitempty"`
    ExternalURL    string `yaml:"external_url" json:"external_url,omitempty"`
}
func (s SkipConfig) AutoIntroOn() bool // nil => true
func (s SkipConfig) AutoOutroOn() bool
func (s SkipConfig) ExternalLookupOn() bool
```
挂在 `PlaybackConfig.Skip SkipConfig`。Validate 校验 `external_url` 非空时必须以 `http://` 或 `https://` 开头。测试 `TestSkipConfigDefaultsOn`、`TestSkipConfigExplicitOff`、`TestSkipConfigInvalidExternalURL`。

---

### 任务 8：投屏/队列路径接入 `playback.Controller`

**文件：**
- 修改：`pkg/mediaserver/media.go`、`pkg/mediaserver/emby/server.go`（MediaItem 增加 `ProviderIDs map[string]string`、`SeasonNumber/EpisodeNumber int`，从 `Item(ctx,itemID)` 填充）
- 修改：`pkg/playback/controller.go`、`pkg/playback/session.go`
- 测试：`pkg/playback/skip_test.go`

签名：
```go
// playback.Options 增加
SkipResolver skip.Resolver // optional; 接口可用 pkg/skip.Resolver
SkipEnabled  func() (autoIntro, autoOutro bool)
// Controller
func (c *Controller) Skip(kind skip.Kind) error // 手动跳过当前会话
// NowPlaying 增加
Skip *skip.Status `json:"skip,omitempty"`
```
Target 构造：MediaItem.Type=="Movie" → movie；Episode 用 `ProviderIDs["tmdb"]`/`["imdb"]` + SeasonNumber/EpisodeNumber；否则无 TMDB 时 Target 仅带 ImdbID。
`session` 每个条目解析前构建 Tracker（Resolver 出错则 nil，不阻塞）；`reportUntilExit` 用可变间隔 ticker：每 tick 调 `tracker.Observe(pos,dur)`，非空则 `h.Control(CtrlSeekAbsolute, SeekSec=SeekTo)` 并（Notify 非空）`h.Control(CtrlDisplayMsg{Text: Notify, TimeoutMs: 2000})`；`FastPoll` 为真用 1s 间隔，否则 `ProgressEvery`。`session.nowPlaying()` 填 `Skip` 状态（`tracker.Markers().Status(tracker.Active(pos))`，无标记时 nil）。测试：`TestControllerAutoSkipsIntro`、`TestControllerAutoSkipsOutro`、`TestControllerManualSkip`、`TestControllerSkipMarkerFieldsInNowPlaying`、`TestControllerNoResolverNoSkip`（fake player handle 记录 Control 命令）。

---

### 任务 9：本地库播放路径接入 `App.PlayLocal`

**文件：**
- 修改：`internal/app/app.go`
- 测试：`internal/app/skip_test.go`（用 fake player 注入 registry 或直接调用内部 helper）

签名：
```go
type PlayOptions struct {
    Tracker *skip.Tracker // optional
    SkipEnabled func() (autoIntro, autoOutro bool) // 或由 tracker 已配置
}
// 新增
func (a *App) PlayLocalWithOptions(itemID string, paths []string, title string, startSec float64, audioTrack int, opts PlayOptions, onProgress func(pos, dur float64), onDone func(pos, dur float64)) error
func (a *App) LocalSkip(kind skip.Kind) error
```
保留现有 `PlayLocal` 签名转发到新方法（opts 零值）。progress 循环按 tracker 自适应间隔（1s/5s），每 tick Observe → `sess.handle.Control(CtrlSeekAbsolute)` / `CtrlDisplayMsg`；`localSession` 保存 tracker，`LocalNowPlaying` 填 `Skip`；`LocalSkip` 用 `tracker.Manual(kind, dur)` 并立即 seek。测试：`TestPlayLocalAutoSkipsIntro`、`TestLocalSkipManual`、`TestLocalNowPlayingSkipStatus`。

---

### 任务 10：daemon 解析链与本地目标构造

**文件：**
- 创建：`internal/daemon/skip.go`；测试：`internal/daemon/skip_test.go`

实现：
- `func (d *Daemon) skipResolver() *skip.Resolver`：从 `d.local.Load()` 写 `skip_markers`；章节 provider 用 `ffprobe.ProbeChapters`；external provider 用 `skip.IntroDBClient{BaseURL: cfg.Playback.Skip.ExternalURL, ResolveIMDB: ...}`，仅在 `ExternalLookupOn()` 时加入链；`Now` 默认 time.Now。
- `func localSkipTarget(st *scrape.Store, it *scrape.Item) skip.Target`：movie → `TMDBMovieKey`（或 `IMDB*` 或 `ItemKey`）；episode → `TMDBEpisodeKey` + `Season/Episode`；本地路径用 `scrape.SortedPaths(it.Paths)[0]`；Runtime 用 `it.Runtime*60` 秒（0 保留）；TMDB→IMDB 解析用 `d.newMatcher()` 的 `ExternalIMDB`（失败为空）。
- LocalPlay 中先 `Resolve(ctx, target)` 构造 Tracker（`skip.NewTracker(markers, cfg.Playback.Skip.AutoIntroOn(), AutoOutroOn())`），传入 `PlayLocalWithOptions`；resolve 错误只记日志不阻断播放。
- 注册 `/api/local/skip`、`GET/PUT /api/skip/markers` 所需 Backend 方法。
- 测试：`TestLocalSkipTargetEpisodeKey`、`TestLocalSkipTargetMovieKey`、`TestLocalSkipTargetNoTMDBFallsBackItemKey`、`TestSkipSettingsResolve`（httptest IntroDB）。

---

### 任务 11：HTTP API 与 `Backend` 接口

**文件：**
- 创建：`internal/ui/skip.go`；测试：`internal/ui/skip_test.go`
- 修改：`internal/ui/server.go`（Backend 接口 + 路由注册）、`internal/ui/server_test.go`（`fakeBackend` 补方法）

接口：
```go
type SkipMarkers struct {
    IntroStart, IntroEnd, OutroStart, OutroEnd *float64 `json:"intro_start/..."`
    Sources map[string]string `json:"sources"`
    Available bool `json:"available"`
}
// Backend
SkipMarkers(ctx context.Context, itemID int64, target string) (SkipMarkers, error)
SaveSkipMarkers(ctx context.Context, itemID int64, target string, in SkipMarkerInput) error
LocalSkip(kind string) error
```
请求体 `{item_id | target, intro_start?, intro_end?, outro_start?, outro_end?}`，显式 `null` 清除字段、缺省字段保持不变（用 `*float64` 无法区分缺省与 null → 用 `map[string]json.RawMessage` 或自定义 `OptionalFloat` 类型）；`POST /api/local/skip` `{kind:"intro"|"outro"}`，无播放或区间不存在返回 4xx。测试（fakeBackend）：`TestSkipMarkersGetPut`、`TestSkipMarkersPutNullClears`、`TestLocalSkipEndpoint`、`TestLocalSkipInvalidKind`。

---

### 任务 12：i18n 文案（Go + Web + Flutter）

**文件：**
- 修改：`internal/i18n/keys.go`、`zh.go`、`en.go`；`internal/ui/web/i18n.js`；`app/lib/core/i18n/translations/zh.dart`、`en.dart`

新增键：`skip.intro`, `skip.outro`, `skip.skippedIntro`, `skip.skippedOutro`, `skip.autoIntro`, `skip.autoOutro`, `skip.externalLookup`, `skip.markers`, `skip.editMarkers`, `skip.introStart`, `skip.introEnd`, `skip.outroStart`, `skip.outroEnd`, `skip.sourceManual`, `skip.sourceChapters`, `skip.sourceExternal`, `skip.noMarkers`, `skip.noActivePlayback` 等；中英文同步。测试：`go test ./internal/i18n ./internal/config` 或现有 i18n 全键覆盖测试。

---

### 任务 13：Flutter 界面

**文件：**
- 修改：`app/lib/core/models/media.dart`（`NowPlaying.skip` 解析：`SkipStatus` 模型 `introStart/introEnd/outroStart/outroEnd/active`）
- 修改：`app/lib/features/shell/now_playing_bar.dart`（`active=="intro"` 显示「跳过片头」按钮、`"outro"` 显示「跳过片尾」按钮，调用 `apiClient.post('api/local/skip', body:{'kind':...})`）
- 修改：`app/lib/features/settings/playback_page.dart`（新增三个开关：`playback.skip.auto_intro`、`auto_outro`、`external_lookup`；注意 `*bool` 缺省为 true，`draft.get(..., 'playback.skip', 'auto_intro', true)` 需确认 draft API）
- 修改：`app/lib/features/detail/detail_page.dart`（每集提供编辑入口：弹窗输入 4 个时间点，保存 `PUT /api/skip/markers`，显示来源）
- 测试：`app/test/now_playing_bar_test.dart`（或现有 widget test 模式）、`app/test/skip_settings_test.dart`、`app/test/skip_markers_dialog_test.dart`

---

### 任务 14：WebView 界面

**文件：**
- 修改：`internal/ui/web/index.html`（nowbar 增加跳过按钮占位）、`library-router.js`（`renderNow` 按 `np.skip.active` 显隐按钮，点击 `POST api/local/skip`）、`app.js`（`SECTIONS` 播放策略加三个 `playback.skip.*` bool/spath 字段）、`i18n.js`（中英对照）

测试：JS 无既有测试框架则至少 `node --check` 所有改动 JS 文件；Go 侧 `TestWebUIServesSkipStrings`（可选）验证嵌入资源包含新按钮。

---

### 任务 15：整体验证与接力文档

- 运行 `go build ./...`、`go vet -unsafeptr=false ./...`、`go test -count=1 ./...`、`GOOS=linux GOARCH=amd64 go test -c -o /dev/null ./internal/install`（及新改平台文件包）。
- `cd app && flutter analyze && flutter test`（若环境可用）。
- 更新 `STATE.md`（分支、commit、测试输出、下一步）、必要时 `HANDOFF.md` 坑。
- Commit 拆分：store+skip 包 → 配置 → playback/app → daemon+API → UI → docs。
