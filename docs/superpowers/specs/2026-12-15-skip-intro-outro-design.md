# 跳过片头 / 片尾设计

日期：2026-12-15
状态：设计确认，待实现

## 意图

本地媒体库和 Emby/Jellyfin 投屏两条播放路径都支持自动跳过片头、片尾，同时在 now-playing 条保留手动跳过入口。片头片尾时间点由「手动标记 + ffprobe 章节 + 外部片头库」三路来源按字段合并得到，用户可随时修正。

播放跑在外部播放器（mpv / VLC / MPC-HC / PotPlayer）自己的窗口里，无法可靠叠加按钮，因此默认行为放在守护进程层自动 seek，跨播放器、跨两条播放路径统一生效。

## 目标

1. 新增 `skip_markers` 表与三路 Provider：`manual`、`chapters`、`external`，按字段合并，优先级 `manual > chapters > external`。
2. 本地库播放（`App.PlayLocal`）与投屏/队列播放（`playback.Controller`）共用一套跳过判定逻辑。
3. 默认自动跳过片头与片尾，可在设置中分别关闭；自动跳过关闭时手动按钮仍可用。
4. now-playing 条在进入片头/片尾区间时显示「跳过片头 / 跳过片尾」按钮；详情页可按集手动编辑时间点。
5. 外部片头库查询为可开关的 Provider，失败静默回退，不阻塞播放。

## 非目标

- v1 不做音频指纹自动检测（Jellyfin/Plex 式相邻集音频比对）；Provider 接口预留扩展位。
- 不做视频画面上方的悬浮按钮 / overlay 窗口，也不写 mpv 专属 Lua 脚本。
- 不修改媒体文件本身（如写章节、改 NFO 章节）。

## 实现方案

### 1. 数据模型（SQLite，`pkg/scrape/store.go`，schema v13）

新增 `skip_markers` 表，按「目标 + 来源」分行存储：

```sql
CREATE TABLE IF NOT EXISTS skip_markers (
	id          INTEGER PRIMARY KEY AUTOINCREMENT,
	target_key  TEXT NOT NULL,
	source      TEXT NOT NULL, -- manual | chapters | external
	intro_start REAL,
	intro_end   REAL,
	outro_start REAL,
	outro_end   REAL,
	confidence  REAL NOT NULL DEFAULT 0,
	fetched_at  INTEGER NOT NULL,
	UNIQUE (target_key, source)
);
```

- 四个时间字段可空，只存识别到的部分；解析时按字段合并。
- `manual` 行只写用户编辑过的字段，自动来源永不覆盖它。
- 每行 `fetched_at` 兼作缓存时间；外部查询未命中时写入四个字段全空的 `external` 行作为负缓存，TTL 7 天内不再请求同一目标；`chapters` 结果写一次后长期有效。
- `target_key` 规范化（`pkg/skip` 提供构造函数）：
  - 有 TMDB id：`tmdb:<id>`（电影）或 `tmdb:<id>:s<季>e<集>`（剧集单集）；
  - 无 TMDB id：本地条目用 `item:<library_id>:<item key>`；
  - 投屏会话从 Emby/Jellyfin 条目返回的 ProviderIds（`Tmdb` / `Imdb`）+ 季集构造同一键；`Imdb` 回退为 `imdb:<id>[:s..e..]`，使本地库和投屏尽量命中同一批标记。
- 迁移：`schemaVersion` 从 12 升到 13，`Open` 按现有 `CREATE TABLE IF NOT EXISTS` 路径建表。

### 2. 标记来源 Provider 链（新包 `pkg/skip`）

```go
type Field int // IntroStart, IntroEnd, OutroStart, OutroEnd

type Markers struct {
	IntroStart, IntroEnd, OutroStart, OutroEnd *float64
	Sources map[Field]string // 每个字段最终来源
}

type Target struct {
	Key            string
	TMDBID         int64
	Season, Episode int
	LocalPaths     []string // 仅本地条目提供，用于章节探测
	Runtime        float64  // 秒，0 表示未知
}

type Provider interface {
	Name() string
	Lookup(ctx context.Context, t Target) (Markers, error)
}
```

按字段合并：从最高优先级开始，哪个字段为 nil 就用下一个来源补齐。合并后统一校验：`0 <= start < end`，有 runtime 时 `end <= runtime`，否则丢弃该字段。

Provider 细节：

- **manual**：读取 DB `manual` 行。
- **chapters**（仅本地路径非空时）：
  - 复用 `internal/ui/ffprobe.go` 的 ffprobe 查找 / 自动下载逻辑（抽到共享包，如 `internal/ffprobe`，`internal/ui` 改为调用它）。
  - 执行 `ffprobe -v error -show_chapters -of json <path>`，按章节标题匹配：
    - 片头：`(?i)intro|opening|片头|opening credits`
    - 片尾：`(?i)outro|ending|credits|片尾|ending credits`
  - 命中章节的 `start_time` / `end_time` 作为区间；多个命中取第一个。只做标题匹配，不做模糊时长猜测，避免误跳。
  - 结果写入 `chapters` 行（无论命中与否，避免每次播放重复探测）；多版本文件只探测首选路径。
- **external**（可开关）：
  - 抽象为 `ExternalClient`：按 TMDB id + 季 + 集（电影只按 TMDB id）查询片头/片尾起止秒。
  - 默认实现对接公开片头数据库（IntroDB 类 API），base URL 可配置；HTTP 超时 5 秒，失败、超时、非 2xx 均静默回退到其他来源。
  - 结果写入 `external` 行；字段全空时作为负缓存。
  - 具体 API 契约在实现时以真实响应为准，并写 httptest 单测与 JSON fixture。

### 3. 跳过判定引擎（`pkg/skip`）

纯逻辑，不依赖播放器：

```go
type Kind string // intro | outro

type Decision struct {
	Kind   Kind    // 空表示不动作
	SeekTo float64 // 绝对秒
	Notify string  // 非空时提示（如 "已跳过片头"）
}

type Tracker struct {
	markers Markers
	skipped map[Kind]bool // 本次播放会话的锁存
}

func (t *Tracker) Observe(pos, dur float64) Decision
func (t *Tracker) Manual(kind Kind, dur float64) (Decision, bool)
func (t *Tracker) Active(pos float64) Kind // 供 now_playing 报告当前处于哪个区间
```

规则：

- **片头**：`pos >= intro_start && pos < intro_end` 且 `intro` 未锁存 → 返回 `SeekTo = intro_end`，置锁存，提示「已跳过片头」。
- **片尾**：`pos >= outro_start` 且 `outro` 未锁存 → 置锁存，返回 `SeekTo = max(outro_start, dur - 0.5)`（单集播放走到结尾自然结束；队列播放下由已有的 ≥90% 自然退出触发 auto-next）。若 `dur <= 0` 则改用 `outro_end` 或直接不动作。
- 锁存防止重复跳：同一会话不重复触发；用户手动拖回片头区间也不会被再次跳走。
- `Manual(kind, dur)` 不检查锁存，直接返回跳到该区间末尾的 Decision；无标记时返回 false。
- 用户主动 seek 后保持锁存；只有新的播放会话创建新的 `Tracker`。
- `generic` 等不报告进度的播放器，`Progress()` 返回 `ok=false`，Tracker 自然不生效。

### 4. 两条播放路径接入

- **投屏 / 队列路径**（`pkg/playback/session.go`）：
  - `Controller` 增加可选依赖 `MarkerResolver`（接口由 daemon 注入，nil 时功能关闭）。
  - 每个条目播放前解析标记并构建 `Tracker`；`reportUntilExit` 每次 tick 读取 `h.Progress()` 后调用 `Observe`，非空则 `h.Control(CtrlSeekAbsolute)`；`Notify` 非空时 `h.Control(CtrlDisplayMsg{Text, TimeoutMs: 2000})`，忽略不支持的错误。
- **本地库直播路径**（`internal/app/app.go` `PlayLocal`）：
  - 新增可选参数 / `PlayOptions`（可传入 `Tracker` 或 `Observe` 回调），progress 循环每 tick 调用；daemon 在 `LocalPlay` 中解析标记后传入。
  - 直接播放接口 `POST /api/local/play` 与队列接口 `POST /api/play` 都生效。
- **轮询精度**：
  - 默认 5 秒轮询在接近标记边界时自适应降到 1 秒：若存在未锁存且 `pos >= start - 15s && pos < end` 的区间，tick 间隔改为 1 秒；离开区间恢复 5 秒。跳过误差约 1 秒。
- **状态共享**：当前会话的 `Tracker`（标记 + active 区间）挂在会话对象上，供 `now_playing` 与手动跳过端点使用。

### 5. 配置

`internal/config/config.go` 新增 `SkipConfig`（挂在 `PlaybackConfig` 下）：

```yaml
playback:
  skip:
    auto_intro: true        # 指针或默认 true，nil 视为开
    auto_outro: true        # nil 视为开
    external_lookup: true   # nil 视为开
    external_url: ""        # 空 = 内置默认地址
```

布尔字段用 `*bool`（与 `ShelfConfig.Enabled` 一致），缺省视为开启。校验并持久化到现有配置读写路径。

### 6. HTTP API

- `GET /api/skip/markers?target=...`（本地条目用 `item_id=<id>`）：返回合并后的四个时间点及每字段来源、`available` 标记。
- `PUT /api/skip/markers`：写入/清空指定目标的 manual 字段（空值清除该字段）。请求体：`{item_id | target, intro_start?, intro_end?, outro_start?, outro_end?}`，`null` 清除。
- `POST /api/local/skip`：`{kind: "intro"|"outro"}`，对当前播放会话执行一次手动跳过；无播放或区间不存在时返回 4xx/错误信息。
- `POST /api/local/playstate` 不变。
- `now_playing` 事件在本地播放与投屏播放时增加可选 `skip` 字段：

```json
"skip": {
  "intro_start": 42, "intro_end": 132,
  "outro_start": 2520, "outro_end": 2640,
  "active": "intro"
}
```

  无标记时省略该字段，兼容现有客户端。

### 7. 界面

- **now-playing 条**（Flutter `app/lib` 与 WebView `internal/ui/web`）：`skip.active` 为 `intro`/`outro` 时显示「跳过片头」/「跳过片尾」按钮，点击调用 `POST /api/local/skip`。
- **详情页**：每集提供手动编辑片头/片尾起止时间点（秒或 `mm:ss`），显示当前来源（手动/章节/在线）；支持清空恢复自动来源。
- **设置页**（Flutter `playback_page.dart` 与 WebView 设置）：三个开关：自动跳过片头、自动跳过片尾、使用在线片头库。
- i18n：中英文文案同步补到 `internal/i18n`、`internal/ui/web/i18n.js` 与 Flutter `core/i18n`。

### 8. 测试

- `pkg/skip` 单元测试：
  - 字段合并优先级（manual 覆盖 chapters 覆盖 external，缺失字段补齐）；
  - 章节标题匹配（中英文、大小写、非匹配标题忽略）；
  - `Tracker` 判定：片头跳一次后锁存、用户拖回不重复跳、片尾 SeekTo 计算、Manual 跳过、无标记不动作、边界值；
  - 校验：start >= end、超出 runtime 丢弃。
- Store 测试：schema v12→v13 迁移、`skip_markers` 读写与 negative cache TTL。
- Provider 测试：ffprobe JSON fixture；外部 client 用 `httptest` 测命中、超时、非 2xx、负缓存。
- 集成测试：fake `player.Handle` 下 `playback.Controller` 自动跳片头/片尾；`App.PlayLocal` 路径自动跳过；`now_playing` 带 `skip` 字段；手动跳过端点。
- 现有测试保持通过。

## 风险与说明

- 外部片头库 API 的可用性与字段格式可能变化，因此实现为可关闭、可配置 URL 的 Provider，失败不影响本地章节与手动标记。
- 章节匹配依赖压制组的章节命名，未匹配时不会猜测，回退到外部库或手动。
- 投屏条目没有本地文件路径时不会触发 ffprobe 章节探测，只走 manual + external。
- 投屏条目的 ProviderIds 可能缺失，此时无法关联 TMDB 标记；v1 接受该限制，必要时可通过路径匹配本地库条目作为后续增强。
