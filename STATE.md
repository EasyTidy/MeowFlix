# MeowFlix · 当前状态（STATE）

- 最后更新：2026-12-15 · claude-code
- 当前分支：`cindy/inspiring-torvalds` · 最新 commit：`22f763e`（分支已推送到 fork `forkold` 的 `feat/scrape-ux-proxy-nfo`，PR：https://github.com/EasyTidy/MeowFlix/pull/34；合并了 `upstream/main` `5a0ff15`，包含功能提交 `c55488b` 的整合）
- 这一棒想达成：完成「扫描体验优化 + 代理设置 + 本地 NFO 复用」并同步上游最新代码。

## 进度

- [x] 跳过片头片尾核心实现（分支 `feat/skip-intro-outro`，3 个提交 `1bc0ac4` / `fd54401` / `86fa439`）
  - `pkg/scrape`：schema v13 新增 `skip_markers` 表，`SkipMarkers/SaveSkipMarker/DeleteSkipMarker`；`TMDB.ExternalIMDB` 走 `/external_ids` 解析 IMDb。
  - `pkg/skip`：目标键（`tmdb:` / `imdb:` / `item:`）、按字段合并与校验（`Validate` 丢弃负值/`start>=end`/超 runtime）、`Tracker`（锁存、自适应 `FastPoll`、`Manual`、`Active`、`Status`）、章节标题匹配（`intro/opening/片头`、`outro/ending/credits/片尾`，intro 优先）、`IntroDBClient`（`GET /segments?imdb_id=...`，剧集附 `season/episode`，电影附 `is_movie=true`，5s 超时）、Provider 链（`manual > chapters > external`，chapters 缓存、external 7 天 TTL 负缓存、失败不缓存）。
  - `internal/ffprobe`：从 `internal/ui/ffprobe.go` 抽出共享 ffprobe 查找/自动下载与 `ProbeChapters`；`internal/ui` 保留薄包装。
  - 配置：`playback.skip`（`auto_intro`/`auto_outro`/`external_lookup` 缺省 true，指针经 `Config.Default()` 填成 true 以便设置页正确显示；`external_url` 校验 http(s)），示例配置已补注释。
  - 播放路径：`pkg/playback.Controller` 通过可选 `SkipResolver` 在每项开始前解析标记、`reportUntilExit` 自适应 1s/5s 轮询并自动 seek/提示；`Controller.Skip(kind)` 手动跳过；`NowPlaying.Skip` 带 `skip` 字段。`App.PlayLocalWithOptions` 同样接入，`App.LocalSkip` / `App.SkipActive` 支持本地与投屏手动跳过，`now_playing` 带 `skip`。
  - 守护进程：`internal/daemon/skip.go` 组装 Provider 链、构造本地目标（无 TMDB 退回 `item:<lib>:<key>`，series 走 item key）、`SkipMarkers/SaveSkipMarkers/LocalSkip`；`startApp` 注入 `daemonSkipResolver`。
  - HTTP API：`GET /api/skip/markers?item_id=|target=`、`PUT /api/skip/markers`（缺省保留、`null` 清除）、`POST /api/local/skip`；`Backend` 接口与 `fakeBackend` 已补齐。
  - 界面：Flutter `NowPlaying.skip` 模型 + now-playing 条「跳过片头/片尾」按钮 + 设置→播放三开关 + 详情页「编辑片头片尾」弹窗（电影按钮 + 每集剪刀图标，支持 `mm:ss`/秒）；WebView 设置加同样字段、nowbar 加跳过按钮；Go/Web/Flutter 中英文案同步。
  - 测试证据：
    - `go vet -unsafeptr=false ./...` 通过
    - `go test -count=1 ./...` 全部通过（含新增 `pkg/skip`、`pkg/scrape`、`pkg/playback`、`internal/app`、`internal/daemon`、`internal/ui`、`internal/config`、`internal/ffprobe` 用例）
    - `GOOS=linux GOARCH=amd64 go build ./...` 通过；`go test -c -o /dev/null ./internal/install`、`./internal/ffprobe` 交叉编译通过
    - `app/`：`flutter analyze` 无问题；`flutter test` 187 项全部通过；`node --check` 校验改动的 Web JS
- [x] PR #32 合入 `main`（`6703e1e`）：dev 配置启用本地刮削库、Windows 二进制改为 GUI 子系统
- [x] 项目接力文档建立并推送：`PROJECT.md`、`HANDOFF.md`、`STATE.md`、`DECISIONS.md`
- [x] PR #31 合入 `main`（`7688819`）：开发版实例隔离 + 安装名从 MeowFlixEmby 改为 MeowFlix + 首次运行默认配置 + 首次配置模板修正
- [x] 「跳过片头 / 片尾」设计文档落盘：`docs/superpowers/specs/2026-12-15-skip-intro-outro-design.md`

## 下一步

1. 在本地开发实例做一次真实回放验证（准备带章节的测试文件验证 ffprobe chapters；有 TMDB key 时验证 IntroDB 查询与负缓存；确认 mpv 下 seek/提示表现）。
2. 推送 `feat/skip-intro-outro` 到 fork 并开 PR 合入 upstream；按需更新 CHANGELOG/README 功能说明。
3. 投屏条目的 ProviderIDs 若只有单集 IMDb（非剧集 IMDb），external 查询可能查不到；可后续用本地库按路径/标题关联，或补充 series IMDb 获取。

## 悬而未决 / 待验证

- IntroDB 公开读取仅接受 `imdb_id`（OpenAPI 见 `https://api.introdb.app/openapi.json`）；本地无 IMDb 时用 TMDB `/external_ids` 现查，需用户配置 TMDB API Key，且受 TMDB 限流影响（无缓存到目标本身，随 external 7 天 TTL 缓存结果）。
- 投屏条目 ProviderIds 可能缺失或只带单集 IMDb：v1 接受，查不到则回退 manual/chapters。
- 投屏路径解析标记在播放器启动前同步执行（上限 10s 上下文；外部客户端 5s 超时），网络很差时首个画面可能延迟；如体验不好可改为后台解析动态挂载 Tracker。
- Flutter 设置页的 `playback.skip` 缺省值依赖 `Config.Default()` 把指针填为 true；若未来改回 nil 需同步改 Web `!!val` 与 Flutter `_skipOpt` 的默认处理。
- 本机 `go test ./internal/daemon` 的 `coreEqual` 已显式比较 SkipConfig 的布尔有效值与 URL（指针不能进 `%+v` 比较）。

## 踩到的坑

- Linux CI 会测试非 Windows 构建标签文件；本地 Windows 开发容易漏改 `install_other.go`（PR #31 曾因此失败）。新增 `internal/ffprobe` 的 `ffprobe_windows.go`/`ffprobe_other.go` 也要保持同签名。
- 上游 `origin` 只有 `main`；PR 来自 fork，更新 PR 需推到 fork 的分支（`git push forkold <branch>`）。
- 仓库里 `pkg/mediaserver/emby/browse.go`、`pkg/mediaserver/library.go`、`pkg/scrape/engine_test.go`、`pkg/scrape/store_test.go` 在当前 gofmt 下本就有格式差异，提交前只格式化自己改的文件，避免无关 churn。
- WebView 设置页 bool 字段用 `!!val`，所以新增 `*bool` 配置必须在 `Config.Default()` 里填成 true 指针，否则首次保存会被写成 false。
- 接力文档 `STATE.md` 里的「本机无 gh CLI / WSL」已过时：本机现在有 `gh` CLI（SaboZhang 账号）与可用 Flutter 3.50.2 / Node。

## 2026-12-15 本轮：扫描体验 / 代理 / NFO 复用（已合并 upstream/main 5a0ff15）

- [x] 扫描本地先行：沿用上游 `UpsertItems` 立即发布本地解析结果；匹配阶段保持上游 4 worker 并发与批写入
- [x] 无代理快速失败：TMDB 网络错误最多 2 次尝试、12s 超时；连续 2 个条目错误中止后续匹配并保留本地索引；命中完美分提前结束标题变体搜索；中止时跳过导出与远程回填
- [x] 代理设置：新增 `pkg/scrape/proxy.go` 与平台系统代理实现（Windows 注册表 / macOS scutil / 其他回退环境变量）；模式 `system|none|http|socks5`；接入 TMDB、导出、UI 图片代理、CLI `-proxy-mode/-proxy-url`、FFI、Web 设置页、Flutter 设置页（`ScrapeSettings.proxy_mode/proxy_url`）
- [x] 本地 NFO 复用：新增 `pkg/scrape/nfo.go`、`MatchNFO="nfo"` 状态、`scrape.reuse_nfo` 默认 true；NFO 命中跳过 TMDB/导出覆写，手工匹配优先；Web/Flutter 增加筛选与开关；旧客户端 PUT 省略新字段时 UI 层保留原值
- [x] 合并 upstream/main 并解决冲突（engine/model/scan/tmdb/config/daemon/i18n/ffi/cli/app.js 及上游新增 relay 文档），保留上游的跳过片头片尾、并发扫描匹配、重复合并、upsert 等全部能力
- 测试证据：
  - `go build ./...` 通过
  - `go test -count=1 ./...` 全部通过（含 `pkg/scrape` 新增 NFO/代理/快速失败用例）
  - `cd app && flutter analyze`：`No issues found!`
  - `cd app && flutter test`：189 项全部通过
  - `node --check internal/ui/web/app.js internal/ui/web/i18n.js` 通过
