# 内置播放器 P2 实现计划（字幕全链路）

> **面向 AI 代理的工作者：** 必需子技能：使用 subagent-driven-development（推荐）或 executing-plans 逐任务实现此计划。步骤使用复选框（`- [ ]`）语法来跟踪进度。

**目标：** 内置播放器具备完整字幕体验：内封轨切换、本地外挂字幕自动发现与编码转换、字幕时间偏移/样式设置与按条目/按剧集记忆；在线字幕（OpenSubtitles）作为 P2b 独立里程碑。

**架构：** daemon 负责扫描本地外挂字幕、编码转 UTF-8 缓存、持久化字幕偏好（schema v18 两张表）并提供 API；Flutter 通过 media_kit 的 track/subtitle API 在 libmpv 原生渲染下应用轨道、延迟与样式（`sub-delay`、字号/描边/位置等 mpv 属性），面板复用 P1 的 bottom sheet；在线字幕由 daemon 的 `SubtitleProvider` 接口承接。

**技术栈：** 沿用 P0/P1；Go 侧编码转换用 `golang.org/x/text`（确认 go.mod 是否已有，否则添加）；Flutter 不新增依赖（文件选择可用现有文件对话框封装或暂用路径输入，若已有 file_selector 则复用）。

**规格：** `docs/superpowers/specs/2026-12-19-builtin-player-subtitles-design.md` §7、§8、§10；P1 计划 `docs/superpowers/plans/2026-12-20-builtin-player-p1.md`。

## 全局约束

- schema 从 v17 升到 **v18**：只新增 `item_subtitle_prefs`、`series_subtitle_prefs`（字段按规格 §7.3）；迁移必须幂等且保留旧数据。
- 字幕渲染始终交给 libmpv（ASS/SSA 特效、PGS/VobSub 位图字幕不做 Flutter 覆盖渲染）；样式通过 mpv 属性设置，字幕延迟用 `sub-delay`。
- 外挂字幕只读源文件，转换后的 UTF-8 缓存写到 `<config>/cache/subtitles/<sha>/`，不改进源目录。
- 不内置任何字幕站抓取或 API Key；OpenSubtitles 仅用户自备 Key，保存在本地配置/密钥存储，不写日志。
- 每个任务结束跑 `go test ./...` 或 `cd app && flutter analyze && flutter test`。

## 审查重点（Review Focus）

1. **编码与路径安全**：GBK/Big5/UTF-16/UTF-8 BOM 外挂字幕正确转 UTF-8；缓存路径不能路径穿越；损坏/超大（>10MB）字幕文件不崩溃。
2. **字幕偏好记忆**：同一集重播恢复字幕轨/偏移/样式；切换下一集按语言/格式匹配（内封轨索引不跨集）；偏好指向的在线/外挂文件被删除时回退默认不报错。
3. **延迟/样式即时生效与清理**：切换字幕/条目时 `sub-delay` 与样式重置/恢复正确；ASS 原始样式开关与覆盖样式互斥；不污染下一集。
4. **外挂文件发现**：同 basename 的 `.zh.srt`/`.forced.ass` 等识别语言/forced；非视频目录忽略；与视频多版本路径匹配。
5. **无字幕/无内封轨**：面板显示空态；关闭字幕后重启仍保持关闭偏好；PGS 位图字幕只允许偏移/开关不崩溃。

---

### 任务 1：schema v18 与字幕偏好存储

**文件：**
- 修改：`pkg/scrape/store.go`（`schemaVersion=18`，迁移新增 `item_subtitle_prefs`、`series_subtitle_prefs`）
- 创建：`pkg/scrape/subtitle_store.go`
- 创建：`pkg/scrape/subtitle_store_test.go`
- 创建：`internal/ui/subtitles.go`（DTO/API 路由）

**数据模型（规格 §7.3）：**
```sql
CREATE TABLE item_subtitle_prefs (
  item_id INTEGER PRIMARY KEY,
  track_kind TEXT NOT NULL,   -- inner | external | online | off
  track_key TEXT NOT NULL,    -- libmpv track id / 文件路径 / provider:id
  delay_ms INTEGER NOT NULL DEFAULT 0,
  style_json TEXT NOT NULL DEFAULT '{}',
  updated_at INTEGER NOT NULL
);
CREATE TABLE series_subtitle_prefs (
  series_key TEXT PRIMARY KEY,
  language TEXT NOT NULL DEFAULT '',
  prefer_ass INTEGER NOT NULL DEFAULT 0,
  updated_at INTEGER NOT NULL
);
```
Store 方法：`SubtitlePref(itemID) (*SubtitlePref, error)`、`SaveSubtitlePref(SubtitlePref) error`、`SeriesSubtitlePref(seriesKey)`、`SaveSeriesSubtitlePref(...)`；`track_kind=off` 也要持久化。

API：`GET /api/local/item/{id}/subtitle-pref`、`PUT /api/local/item/{id}/subtitle-pref`（body `{track_kind, track_key, delay_ms, style}`），以及系列级 `GET/PUT /api/local/series/{key}/subtitle-pref`。

测试：v17→v18 迁移保留原数据且重复 Open 幂等；item/series pref 读写；off 偏好读回；非法 kind 校验。
- [ ] 写失败测试 → `go test ./pkg/scrape ./internal/ui -run 'TestSubtitle' -v` FAIL → 实现 → 全绿 → Commit

### 任务 2：本地外挂字幕发现与编码转换

**文件：**
- 创建：`internal/daemon/subtitlescan.go`
- 创建：`internal/daemon/subtitlescan_test.go`
- 修改：`internal/daemon/builtin_session.go`（会话创建时附带 `external_subtitles` 列表）
- 修改：`internal/ui/playback.go`（`PlaybackSession` 增加 `ExternalSubtitles []ExternalSubtitle{path,language,title,forced}`）

发现规则：
- 同目录同 basename（大小写不敏感）扩展名 `.srt/.ass/.ssa/.vtt/.sub`；
- 语言从 `.zh`/`.zh-Hans`/`.en` 等后缀识别；`.forced` 标记 forced；无后缀按未知；
- 只读、排除视频自身；文件大小 >10MB 跳过并记录 debug 日志；
- 读取时编码识别（UTF-8 BOM / UTF-16LE/BE / 合法 UTF-8 / GB18030 回退），统一转 UTF-8 写入 `<config>/cache/subtitles/<sha256-of-path>/<basename>.utf8.srt`（ASS 保留原扩展名，仅转码文本），返回缓存路径给 Flutter；缓存按 mtime 失效。

测试：basename/语言/forced 解析；临时目录放 GBK、UTF-16LE、UTF-8 BOM 样例子幕断言转换后 UTF-8 正文一致；路径穿越/超大跳过；缓存复用与源文件 mtime 变化后重建。
- [ ] 写失败测试 → `go test ./internal/daemon -run 'TestSubtitleScan|TestSubtitleEncoding' -v` FAIL → 实现 → 全绿 → Commit

### 任务 3：Flutter 字幕轨/延迟/样式模型与引擎能力

**文件：**
- 修改：`app/lib/core/player/playback_session.dart`（解析 `external_subtitles`）
- 修改：`app/lib/features/player/player_engine.dart`（新增字幕轨抽象：`SubtitleTrackOption{id,title,language,codec,selected,external,forced}`, `subtitleTracksStream`, `selectSubtitleTrack(int? id)` / `addSubtitleFile(path)`, `setSubtitleDelay(double)`, `setSubtitleStyle(SubtitleStyle)`）
- 修改：`app/lib/features/player/builtin_player_controller.dart`（读取/恢复偏好、延迟/样式状态、切条目时按 series 偏好匹配语言、保存偏好 API）
- 修改：`app/lib/core/player/playback_api.dart`（item/series subtitle-pref GET/PUT）
- 修改：`app/test/player_page_test.dart`（FakeEngine 扩展）、`app/test/player_session_test.dart`

样式模型：`SubtitleStyle{fontSize, outline, color, background, position}`（默认值对齐 mpv 默认：font-size 55、outline 2.5、白色、底部）。`MediaKitPlayerEngine` 通过 libmpv 属性实现：
- 轨道：`player.setSubtitleTrack(SubtitleTrack.uri(path, title:, language:))` / `SubtitleTrack.no()` / 内封轨；
- 延迟：`sub-delay`（秒）；
- 样式：`sub-font-size`、`sub-border-size`、`sub-color`、`sub-background-color`、`sub-background-alpha`、`sub-margin-y`、`sub-ass-override=no|force`（ASS 原始样式开关）；
- 打开后若偏好指向内封轨按语言/codec 重新匹配（不跨集复用索引）；偏好文件不存在时回退默认。
- 读取/保存偏好：`PlaybackApi.subtitlePref(itemId)` / `saveSubtitlePref(...)`；控制器 `_switchTo` 更新 itemId 后加载偏好。

测试：解析 external_subtitles；选轨/关字幕/延迟/样式调用引擎记录；跨集按语言匹配；偏好缺失回退；保存 debounce。
- [ ] 写失败测试 → `flutter test test/player_session_test.dart test/player_page_test.dart` FAIL → 实现 → 全绿 → Commit

### 任务 4：字幕面板与样式 UI

**文件：**
- 修改：`app/lib/features/player/player_page.dart`、`app/lib/core/i18n/translations/en.dart`、`zh.dart`
- 修改：`app/test/player_page_test.dart`（widget 测试）

行为：
- OSD 增加字幕按钮（`S` 快捷键同效）：bottom sheet 分组列出关闭 / 内封 / 外挂（会话 `external_subtitles`）/ 已加载在线字幕，显示语言、格式、forced 标记，点击切换并保存 item 偏好；
- 时间偏移控件：`-0.5s / -0.1s / 0 / +0.1s / +0.5s` 按钮 + 滑杆，即时 `sub-delay`，保存到偏好；
- 样式区：字号、描边、颜色（基础色板）、背景、位置（底/顶），ASS 保留原始样式开关；PGS 图形字幕禁用样式控件并提示；
- 记忆：单集偏好保存/重置；切下一集沿用 series 语言偏好（语言/格式匹配）；
- 空态：无任何字幕轨时显示“暂无字幕”不崩溃；
- 中英文 i18n 成对补齐；`now_playing`/进度/Trakt 回归不受影响。

测试：widget 测试验证字幕面板列表/选择/关闭、偏移按钮调用引擎、样式修改、空态、ASS/PGS 禁用样式；快捷键 S。
- [ ] 写失败 widget 测试 → 实现 → `flutter analyze && flutter test` 全绿 → Commit

### 任务 5：在线字幕（OpenSubtitles，P2b 独立里程碑）

**文件：**
- 创建：`internal/subtitles/provider.go`（`SubtitleProvider` 接口）
- 创建：`internal/subtitles/opensubtitles.go`
- 创建：`internal/daemon/subtitles_online.go` 与测试
- 修改：`internal/config`/设置页保存 `subtitle.online.api_key`（密钥掩码）
- 修改：Flutter 字幕面板在线搜索区调用 daemon 搜索/下载接口

行为：用户自备 API Key；`GET /api/local/subtitles/search?item_id=&language=` 与 `POST /api/local/subtitles/download`（返回缓存路径）；daemon 校验 Key、限制结果数（默认 10）、失败转可读错误不阻塞播放；遵守 provider 条款，不接盗版站抓取。

测试：provider 接口 mock 搜索/下载/配额错误；API key 不回显；下载文件走任务 2 的转码缓存与 libmpv 加载。
- [ ] 写失败测试 → 实现 → 全绿 → Commit

### 任务 6：回归与文档

- [ ] 运行 `go build ./... && go vet -unsafeptr=false ./... && go test -count=1 ./... && GOOS=linux GOARCH=amd64 go build ./... && cd app && flutter analyze && flutter test`
- [ ] 本机 GUI 冒烟：内封 ASS/PGS、外挂 GBK/Big5/UTF-16 字幕、偏移、样式、关闭后重播保持、切下一集沿用语言偏好、Trakt/进度回归；更新 STATE/HANDOFF/CHANGELOG（P2）。

## 自检

- 规格覆盖：§7 内封/外挂/在线/偏移/样式/偏好记忆、§8 设置、§10 P2 均有任务；在线字幕独立任务 5。
- 类型一致性：`SubtitlePref` DTO 与 Flutter `PlaybackApi.subtitlePref`、引擎字幕选项与页面面板字段一一对应；schema v18 表名与规格一致。
- 审查重点测试已分配到任务 1（pref）、任务 2（编码/安全/发现）、任务 3（记忆/回退/ASS 匹配）、任务 4（空态/PGS/延迟样式）、任务 5（在线错误）。
