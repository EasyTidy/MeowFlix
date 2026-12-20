# 内置播放器与字幕体验设计（下一版本 vNext）

> 状态：已评审，按 P0 → P1 → P2 分阶段实现 · 2026-12-19 设计，2026-12-20 评审  
> 关联现状：`app/`（Flutter 桌面壳）、`pkg/player`（外置播放器抽象）、`pkg/resolver`（智能路由）、`pkg/playback`（播放控制）、`internal/app`（本地播放会话）、`pkg/skip`（片头片尾）、`internal/daemon/traktsync.go`（进度/已看/Trakt 同步）

## 0. 评审结论（2026-12-20）

1. **会话状态由 daemon 独占**：队列、当前条目、进度结算、已看阈值、Trakt scrobble / Check-in、片头片尾判定全部留在 Go daemon；Flutter 只持有 libmpv 渲染与位置上报。daemon 内抽一个与渲染端无关的本地会话核心，外置播放器路径（`app.PlayLocalWithOptions`）与内置路径复用同一套准备/结算函数，不复制业务逻辑。
2. **外置客户端不受影响**：`/api/local/play` 始终走外置播放器（Web 设置页、CLI、MCP、agent 仍可用）。内置模式只由 Flutter 在 `players.default == "builtin"` 时调用新会话 API；创建失败自动回退 `/api/local/play` 并提示。
3. **内置会话期间其它客户端的传输控制**：`/api/local/playstate` 对内置会话返回 409（由桌面播放器自己控制），`now_playing` 仍发布给所有端展示；P3 再考虑命令下发。
4. **片头片尾不在前端重写逻辑**：复用 `pkg/skip.Tracker`，Flutter 的 `progress` 上报响应里直接带 `skip: {kind, seek_to, notify}`（需要快轮询时带 `poll_ms`），不做每 3 秒额外的 skip-check 请求。
5. **路由与状态**：`/player` 是 ShellRoute 之外的顶层路由；Flutter 在 `LocalSource.play` 创建会话后设置 `playerSessionProvider`，由 AppShell 监听并 push `/player`，会话结束/出错时 pop 并清理。
6. **Schema 版本**：本设计占用 schema **v18**，只新增字幕偏好两张表（P2 使用）；后续「直接媒体来源」设计顺延为 **v19**。P0/P1 不改 schema。
7. **实现顺序**：P0（会话 API + media_kit + 基础 OSD + 进度保存）→ P1（队列/下一集/章节/音轨/片头片尾/Trakt 完整回归）→ P2（字幕全链路）。每个阶段独立可交付、独立计划。

## 1. 目标与边界

### 1.1 目标

把 MeowFlix 从「调用外部 mpv/VLC 的媒体库 + 投放桥」升级为 Infuse 风格的一体化桌面媒体播放器：

1. 内置播放：视频在 MeowFlix 窗口内播放，提供统一 OSD/快捷键/队列/下一集。
2. 完整字幕体验：内置外挂/内封字幕管理、在线字幕搜索下载、时间偏移、样式设置与按条目记忆。
3. 统一音轨与章节体验：应用内切换音轨/字幕、章节跳转、倍速。
4. 保留外置播放器作为可选回退；不破坏现有 Emby/Jellyfin 投屏、Smart Routing、片头片尾、Trakt 双向同步。
5. 第一版以 Windows 桌面为主，代码结构兼容 Linux/macOS。

### 1.2 非目标（vNext）

- 不实现自研解码器；音视频解码仍交给 libmpv。
- 不做移动端/Apple TV 客户端。
- 不在本版本实现真正的 HDR10/Dolby Vision **直通输出**（见 §6.2 说明与路线）。
- 不做 YouTube 等在线流媒体抓取；预告片仅打开本地/外部链接（见媒体来源设计）。

## 2. 现状与问题

- 播放链路：Flutter `MediaSource.play()` → daemon `LocalPlay` / `app.Play` → `player.Player`（mpv/VLC/MPC/PotPlayer/通用可执行文件）。进度通过各播放器回调/HTTP IPC 轮询回 daemon。
- 字幕现状：`config.subtitle.priority` 按关键字从服务端媒体流中挑外挂字幕，内封字幕由 mpv 自行处理；没有应用内字幕列表、在线字幕、偏移、样式编辑。
- 交互现状：OSD 属于外部播放器；Flutter 只有底部 `now_playing` 条和少量播放控制；不同外置播放器遥控能力不一致。
- 片头片尾：daemon `pkg/skip.Tracker` 在本地播放时向播放器发送 OSD/seek；内置播放器需要等价的前端逻辑或由 daemon 提供时间点与判定接口。

## 3. 播放引擎选型

### 3.1 候选方案

| 方案 | 渲染方式 | 优点 | 缺点 |
|---|---|---|---|
| **A. `media_kit`（libmpv）** | mpv render API → 共享纹理 → Flutter 合成 | 成熟 Flutter 生态；支持 MKV/ASS/PGS/多音轨；Windows D3D11VA 硬解；开发量最小 | Windows 路径当前端到端 8-bit SDR，HDR 会 tone-map；依赖上游维护 |
| **B. 原生子窗口 `--wid` + mpv 自己渲染** | 把 mpv 挂到 Flutter 窗口内子 HWND | 真正的 mpv `gpu-next` HDR 直通；解码/字幕能力 100% 原生 | 视频是独立原生 HWND，Flutter OSD 无法直接叠在上面，需要单独透明覆盖窗或自控 OSD；跨平台复杂 |
| **C. 自建 libmpv FFI 插件 + Flutter 外部纹理** | 自己做 texture / 渲染回调 | 可控制 HDR/格式/版本 | 维护成本最高，等同自研 media_kit |

### 3.2 推荐

**vNext 采用 A：Flutter 端使用 `media_kit`（`media_kit` + `media_kit_video` + `media_kit_libs_video` / Windows 视频库）封装 libmpv。**

理由：

- 直接复用 Flutter 纹理、D3D11VA 硬解、MKV/ASS/PGS/多音轨和 `sub-add` 等 libmpv 能力；
- 进度/OSD/面板/队列可以全部用现有 Lumen 设计系统实现，和其余页面一致；
- 保留 `pkg/player` 外置播放器不变，用户可在设置里切回 mpv/VLC 等。

**HDR 说明**：在本方案的常规嵌入模式下，视频经 libmpv 映射为 8-bit SDR 输出。vNext 默认提供自动 tone-map（保证画面正确），同时保留后续「HDR 直通模式」升级点（用 mpv `--wid` 子窗口 + `vo=gpu-next`，见 §6.2），不把 HDR 直通作为 vNext 的上线阻塞项。

### 3.3 进程边界

- **Flutter 应用进程**负责：libmpv 实例、视频纹理、OSD/面板、播放队列与快捷键、字幕 UI、进度上报。
- **Go daemon 进程**继续拥有：本地/远程媒体源访问、Resolver 智能路由、文件/URL 安全性、进度持久化、已看阈值、片头片尾数据、Trakt 同步与 Check-in、事件广播（`now_playing` / `library`）。

## 4. 播放会话架构

### 4.1 新抽象：Playback Session（与外部播放器解耦）

当前 `LocalPlay` 直接选择外部播放器进程。新增会话服务，使「内置播放器」和「外置播放器」是两种渲染端，共享同一套解析与进度/同步管线。

```go
type PlaybackSession struct {
    ID            string             `json:"id"`
    Source        string             `json:"source"` // local | emby | remote
    Queue         []QueueEntry       `json:"queue"`
    StartIndex    int                `json:"start_index"`
    StartPosition float64            `json:"start_position"` // 秒
    Title         string             `json:"title"`
    Item          PlaybackMediaInfo  `json:"item"`
    Stream        StreamDescriptor   `json:"stream"`
    SkipMarkers   *SkipMarkers       `json:"skip_markers,omitempty"`
    Chapters      []Chapter          `json:"chapters,omitempty"`
}

type StreamDescriptor struct {
    URL        string            `json:"url"`          // 本地文件路径或 http(s) URL
    IsLocal    bool              `json:"is_local"`
    Headers    map[string]string `json:"headers,omitempty"` // 仅必要时（如远程 token/header）
    Audio      []Track           `json:"audio"`
    Subtitles  []SubtitleTrack   `json:"subtitles"`
    Duration   float64           `json:"duration,omitempty"`
}
```

- 本地库：会话服务沿用 `pkg/resolver` 的本地路径/OpenList/直连解析结果生成 `StreamDescriptor`。
- Emby/Jellyfin：沿用现有 `PlaybackDecision` 与 `PlayURL`，将 `DirectPlay/DirectStream/Transcode` 结果填入同一个 `StreamDescriptor`，因此内置播放器同时支持本地库与媒体服务器。
- 队列：`from_here`、播放列表、整季播放继续由 daemon 构造；`PlaybackSession` 返回队列条目，下一集按需通过 `POST /api/playback/sessions/{id}/next` 解析（避免一次解析整季所有 URL）。

### 4.2 HTTP API（新增）

以下 API 沿用现有 session 鉴权；事件仍走 `/api/events` SSE。

| 方法 | 路径 | 用途 |
|---|---|---|
| `POST` | `/api/playback/sessions` | body：`{item_id, from_start, from_here, playlist_id, path, audio}`；返回 `PlaybackSession`（含 `media_url` 与恢复起点）；总是新建内置会话并停掉当前本地/内置播放 |
| `GET` | `/api/playback/sessions/{id}` | 当前会话与队列状态；会话不匹配返回 404 |
| `POST` | `/api/playback/sessions/{id}/progress` | body：`{position, duration, paused, state}`（`state=playing|paused|ended`）；返回 `{skip?, poll_ms?}`；只接受当前会话，旧会话返回 410 |
| `POST` | `/api/playback/sessions/{id}/next` | P1：切下一集/下一项，完成当前条目结算并返回下一 `PlaybackSession` |
| `POST` | `/api/playback/sessions/{id}/previous` | P1：上一集/上一项 |
| `POST` | `/api/playback/sessions/{id}/stop` | body：`{position, duration}` 可选；停止并保存最终进度（幂等） |
| `POST` | `/api/playback/sessions/{id}/skip` | P1：body `{kind: "intro"|"outro"}`，返回 `{seek_to}` 或 409 无标记 |

### 4.3 进度与现有业务复用

daemon 在收到会话 `progress` 时复用现有本地播放回调逻辑（`saveLocalProgress`）：

- 常规进度：写入本地 `play_history` 与 `trakt_outbox`（遵守 10 秒节流与 ≤10s 上报节流）；
- 到达 95%：沿用现有逻辑入队 `watched.set`、删除 pending progress、按需 `progress.clear`、触发 backfill 检测；
- 实时 Check-in：daemon 在会话首次有效进度上报时发送 `POST /checkin`，停止/95% 时取消；并继续使用 Check-in echo 抑制，避免 Trakt 侧已推进的进度产生冲突；
- 停止时：保存最终进度 → 取消 presence → 立即触发一次同步（现有 `requestTraktSyncNow`）；
- 片头片尾：会话创建时返回当前 item 的片头/片尾时间点；前端用同一套判定规则（延迟、锁定、自动跳过/按钮），或 daemon 提供 `POST /api/playback/sessions/{id}/skip-check`（推荐前端轻逻辑 + marker 数据，避免每 3 秒 RTT）；
- `now_playing` 事件：daemon 根据会话状态发布，其他窗口/托盘/网页仍能看到同一个播放状态；`LocalPlaystate` 在内置模式下的控制可由前端处理，外部控制接口可后续桥接到 Flutter。

### 4.4 与会话/外置播放器的关系

- 设置 `players.default` 增加 `builtin`：
  - `builtin`：`MediaSource.play()` 调用新会话 API 并由 Flutter 打开内置播放器路由；
  - `mpv`/`vlc`/`mpc`/`potplayer`：保持现有 `/api/local/play` 与 `/api/play` 路径不变；
- 详情页主播放按钮、卡片播放、播放列表播放都跟随默认设置；右键/菜单额外提供「用外部播放器打开」。
- 如果会话创建失败（如媒体服务器转码接口不支持/容器需要外部播放器），内置播放器给出明确错误并提示一键切换外部播放器。

## 5. 内置播放器交互设计

### 5.1 窗口与布局

- 全屏/最大化播放是主形态：视频填满内容区，保留顶部标题栏（可自动隐藏），播放控制 OSD 叠加在视频上。
- 底部控制层（hover/移动鼠标/按键显示，3 秒无操作淡出）：
  - 进度条：已播放/缓冲/总时长；章节刻度；片头/片尾标记区间；hover 显示时间；拖动预览时间；支持 `Shift+方向键` 微调。
  - 左侧：播放/暂停、上一集、下一集、后退 10 秒、前进 10 秒。
  - 右侧：音量/静音、倍速（0.5x–3x）、音轨、字幕、章节、队列/设置。
- 顶部：返回按钮、作品/剧集标题、当前 S/E、清晰度/版本标签。
- 自动跳过提示：片头/片尾跳过按钮（与现有 now_playing 条一致），提供"这次不跳/始终自动跳过"。
- 下一集提示：≥90% 或章节片尾时显示下一集倒计时/立即播放；结束时按队列自动前进。
- 播放完成：≥95% 自动标已看（沿用 daemon 逻辑），错误/失败给出可操作提示。

### 5.2 键盘/鼠标

| 输入 | 行为 |
|---|---|
| `Space` / 点击画面 | 播放/暂停 |
| `←` / `→` | 后退/前进 5s（按住加速） |
| `↑` / `↓` | 音量 ±5 |
| `Shift+←/→` | 精确 seek 1s |
| `F` / 双击画面 | 全屏切换 |
| `M` | 静音 |
| `S` / `A` | 字幕/音轨面板 |
| `Esc` / 返回键 | 退出全屏，再按退出播放器（返回详情） |
| `1–9` | 跳转 10%–90% |
| 滚轮 | 音量；`Ctrl+滚轮` 字幕延迟（±0.05s）；`Shift+滚轮` 时间轴微调 |

### 5.3 播放器路由与状态

- 新增 Flutter 路由 `/player`（或 shell 内弹出全屏路由），使用 `BuiltinPlayerController`（Riverpod）持有 media_kit `Player` 与 `VideoController`。
- 退出/切页时释放 libmpv；进程退出/窗口关闭前调用会话 `stop`；后台最小化保持播放，休眠/系统锁屏可暂停（vNext 可选）。
- 单实例：内置播放器与外部播放器互斥；开始会话前停止现有本地/Emby 播放会话。

## 6. 音视频能力与设置

### 6.1 硬件解码与渲染

- 默认 `hwdec=auto-safe`（Windows D3D11VA）：提供设置项 `播放 → 硬件解码（自动/关闭/安全性优先）`。
- 容器/编码支持随 libmpv：MP4/MKV/AVI/TS/MOV/WebM、H.264/H.265/AV1/VP9 等。
- 渲染使用 media_kit 默认 GPU 纹理；遇到驱动/截图问题提供回退「外部播放器」。

### 6.2 HDR / Dolby Vision 路线

- **vNext**：默认自动检测 HDR 源并用 libmpv tone-map 到 SDR 正确显示；在设置中明确说明当前 Windows 嵌入模式为 SDR 输出。
- **后续可选 HDR 直通模式**：新增 `playback.hdr_mode = passthrough`，切换到 mpv 原生 HWND 子窗口（`--wid`）+ `vo=gpu-next--gpu-context=d3d11 --target-colorspace-hint=auto`。此模式由独立窗口承载视频，OSD 通过受控覆盖窗/快捷键/外部窗口实现；与 Flutter 内嵌模式互斥，不阻塞 vNext。
- Dolby Vision Profile 5/7/8 依赖 libmpv/ffmpeg 解码能力，vNext 以实际播放测试矩阵记录支持情况，不宣称全量直通。

### 6.3 音频与同步

- 应用内音轨切换（libmpv `aid`）；支持声道布局、默认音轨、音频延迟微调（±100ms）；
- 设置项：音频输出设备（系统默认/WASAPI 设备枚举 vNext 可选）、音频直通（AC3/EAC3/DTS/DTS-HD/TrueHD 默认关闭，开启时提示依赖声卡/驱动）；
- 音画同步：`audio-delay` 滑块；实时状态在字幕/音频面板显示。

## 7. 字幕体验设计

### 7.1 字幕来源

1. **内封字幕**：libmpv `track-list` 提供的内部字幕轨（SRT/ASS/SSA/PGS/VobSub 等，PGS 作为图形字幕交给 mpv 原生渲染）。
2. **本地外挂字幕**：视频同目录/下级目录匹配文件：
   - 同 basename：`Movie.zh.srt`、`Movie.zh-Hans.ass`、`Movie.forced.zh.srt`、`Movie.srt`；
   - 支持 `.srt/.ass/.ssa/.vtt/.sub`；语言与 `forced` 从文件名识别；
   - 复用并扩展现有关键词优先级 `config.subtitle.priority`；识别 UTF-8/UTF-16/GBK/Big5 后转 UTF-8 缓存。
3. **在线字幕**：Go daemon 侧提供 `SubtitleProvider` 接口，vNext 先接 **OpenSubtitles.com REST API**（用户自备 API Key；可选账号登录以满足配额），并保留插件位给 Assrt/SubHD 等合法 API：
   - 搜索参数：TMDB/IMDb id、片名、年份、季/集、语言、类型；
   - 自动匹配用于"自动下载"选项：优先同 TMDB/IMDb、季集、语言优先级；显示来源/评分/听障标记；
   - 下载后由 daemon 校验编码、保存到 `<config>/cache/subtitles/<sha>/<lang>-<id>.srt`，前端通过本地路径加载；清理策略按 LRU/设置；
   - 网络/配额错误转为可读提示，不阻塞播放。

### 7.2 字幕面板与交互

- 播放器字幕按钮打开侧边面板：
  - **字幕轨**：关闭 / 内封 / 外挂 / 已下载在线字幕；显示语言、格式、是否 forced，单选项；
  - **在线搜索**：预填当前影片/季集与语言，结果列表（标题、语言、格式、下载量/评分、来源），下载并立即切换；
  - **导入本地文件**：文件选择器添加任意 `.srt/.ass/.ssa/.vtt`；
  - **时间偏移**：`-0.5s / -0.1s / 0 / +0.1s / +0.5s` 按钮 + 滑杆；实时生效；可保存/重置；
  - **样式**：字号、字体、颜色、描边、背景、位置（底部/顶部/自定义偏移）；ASS 保留原始样式开关；PGS 图形字幕只支持偏移/开关。
- 记忆策略：
  - 单集/单条：记住选中的字幕轨、外挂文件、时间偏移与样式（新表 `subtitle_preferences`）；
  - 同剧集：切换下一集时沿用上一集的字幕语言/来源偏好（内封轨索引不跨集，按语言/格式匹配）；可设置"仅本次"临时覆盖。

### 7.3 字幕持久化（SQLite schema 扩展）

```sql
CREATE TABLE item_subtitle_prefs (
  item_id    INTEGER PRIMARY KEY,
  track_kind TEXT NOT NULL,      -- inner | external | online | off
  track_key  TEXT NOT NULL,      -- libmpv track id / 文件路径 / provider:id
  delay_ms   INTEGER NOT NULL DEFAULT 0,
  style_json TEXT NOT NULL DEFAULT '{}',
  updated_at INTEGER NOT NULL
);
CREATE TABLE series_subtitle_prefs (
  series_key TEXT PRIMARY KEY,
  language   TEXT NOT NULL DEFAULT '',
  prefer_ass INTEGER NOT NULL DEFAULT 0,
  updated_at INTEGER NOT NULL
);
```

### 7.4 渲染方式

- 使用 libmpv 原生字幕渲染，保证 ASS/SSA 特效、PGS/VobSub 位图字幕和字体回退正确。
- 字幕样式通过 libmpv 属性设置并在会话内即时生效；不采用 Flutter 文本覆盖渲染（避免丢 ASS 特效/多行排版差异）。
- 在线/外挂字幕通过 `sub-add` 以本地文件路径加载（daemon 下载到缓存后传本地路径）；字幕延迟用 `sub-delay` 设置。

## 8. 设置项与配置

新增/调整（`meowflix.yaml` 或 SQLite settings，遵循现有配置体系）：

```yaml
players:
  default: builtin        # builtin | mpv | vlc | mpc | potplayer | 可执行文件
playback:
  builtin:
    hwdec: auto           # auto | none | safe
    hdr_mode: tone_map    # tone_map | passthrough(后续)
    audio_passthrough: false
    auto_next: true
subtitle:
  priority: ["中英", "双语", "简", "chi", "ass", "srt"]
  online:
    provider: opensubtitles
    api_key: ""           # 用户自备；仅保存在本地配置/DPAPI，不写入日志
    default_languages: ["zh-Hans", "zh", "en"]
    auto_download: false
    max_results: 10
```

设置页（Flutter 设置 → 播放/字幕）：

- 播放器选择（内置播放器/外部播放器）与默认外置播放器；
- 硬件解码、HDR 模式说明、音频直通、自动下一集；
- 字幕优先级、在线字幕服务商与 API Key、默认语言、自动下载开关；
- 字幕样式默认值（字号/描边/背景）。

## 9. 测试与验收

### 9.1 自动测试

- Go：会话创建/进度结算/停止/下一集；本地与 Emby 的 StreamDescriptor 解析；字幕搜索 provider mock、下载缓存、编码转换；字幕偏好表迁移与读写；Trakt/Check-in 回环抑制在会话进度路径下的回归。
- Flutter：内置播放器状态控制器（假 player 回调）；OSD 显隐、快捷键、队列、进度上报节流；字幕面板（轨切换/偏移/在线结果/样式）；错误与外部播放器回退；现有 now_playing bar 与详情页/卡片行为不回归。

### 9.2 人工验收矩阵（Windows）

- 格式：MP4/MKV/AVI/TS；H.264/H.265/AV1；4K/1080p；HEVC 10bit。
- 音频：AAC/FLAC/AC3/EAC3/DTS；音轨切换；直通开关（依赖测试声卡）。
- 字幕：内封 SRT/ASS/PGS；外挂 SRT/ASS 编码 GBK/Big5/UTF-16；在线搜索下载、offline 错误；偏移 ±5s；样式修改；跨集记忆。
- 交互：播放/暂停/seek/倍速/章节/自动下一集/上一下一集；片头片尾自动跳过与按钮；窗口失焦/全屏/最小化；崩溃或关闭时最终进度保存；Trakt 进度/已看/Check-in 无重复冲突。
- 回退：切换外部播放器 mpv/VLC 正常工作；会话失败提示可操作。

## 10. 分阶段计划

| 阶段 | 内容 | 出口标准 |
|---|---|---|
| P0 | 会话 API + media_kit 接入 + 基础 OSD（播放/暂停/seek/音量/全屏/退出） | 本地库电影可完整播放并保存进度 |
| P1 | 队列/自动下一集/章节/音轨切换/片头片尾/片尾已看/Trakt 回归 | 剧集连续播放、进度与已看正确同步 |
| P2 | 字幕轨管理（内封/外挂/样式/偏移/偏好持久化）+ 在线字幕（OpenSubtitles） | 字幕全链路可用，缓存与错误处理完善 |
| P3 | Emby/Jellyfin 内置直连播放、HDR tone-map 验证与外部回退提示 | 本地库与媒体服务器均可默认内置播放 |
| 后续 | HDR 直通窗口模式、音频设备枚举/直通高级选项 | 独立里程碑 |
| 后续（独立设计） | 独立播放器窗口（可拖到第二屏、多开、独立尺寸记忆与窗口生命周期结算） | 单独设计稿 |

## 11. 风险与对策

| 风险 | 对策 |
|---|---|
| media_kit 上游维护/Windows 编译依赖波动 | 锁定版本并 vendored 构建；保留 `pkg/player` 回退；必要时切换为直接 libmpv FFI（接口隔离在播放器适配层） |
| Windows 嵌入模式 HDR 限制 | 明确标注 SDR tone-map；规划 `hdr_mode=passthrough` 原生 HWND 路线 |
| libmpv 与前端进度不同步/重复结算 | 以 daemon 会话状态为唯一写入方；前端只上报位置，后端幂等保存；停止/结束走同一结算路径 |
| 在线字幕 API Key/配额/版权 | 用户自备官方 API Key，遵守 provider 条款；仅下载用户请求字幕；展示来源；不内置盗版站抓取 |
| 大文件/远程流卡顿 | 会话流描述与 daemon 本地桥（见媒体来源设计）统一认证和 Range 支持；播放器侧缓冲与超时提示 |
