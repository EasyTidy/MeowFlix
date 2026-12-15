# MeowFlix · 当前状态（STATE）

- 最后更新：2026-12-15 · claude-code
- 当前分支：`main` · 最新 commit：`d48a058` docs: add project relay documents
- 这一棒想达成：把项目接力文档建齐（PROJECT / HANDOFF / STATE / DECISIONS），并推进「跳过片头片尾」从设计进入实现计划。

## 进度

- [x] PR #31 合入 `main`（`7688819`）：开发版实例隔离 + 安装名从 MeowFlixEmby 改为 MeowFlix + 首次运行默认配置 + 首次配置模板修正
- [x] 修复 PR #31 Linux CI 失败（`cf73b34`，已快进推到 fork 分支并随 PR #31 合入）：`internal/install/install_other.go` 的 `LocalDataDir()` 改用 `currentName()`，`MigrateLegacy()` 在 `Dev()` 时直接返回
  - 验证命令：`go test -count=1 ./internal/... ./cmd/... ./pkg/...`（Windows 通过）；`GOOS=linux GOARCH=amd64 go test -c -o /dev/null ./internal/install`（交叉编译通过）；上游 CI 通过后合并
- [x] 「跳过片头 / 片尾」设计文档落盘并推送：`docs/superpowers/specs/2026-12-15-skip-intro-outro-design.md`（commit `b50ad8d`，已推到 `origin/main`）
  - 方案要点：`skip_markers` 表（schema v13）+ Provider 链 `manual > chapters(ffprobe) > external(在线片头库)` 按字段合并；`pkg/skip.Tracker` 纯逻辑；投屏/队列与本地库直播两条路径共用；默认自动跳过（设置可关）+ now-playing 条手动按钮；自适应 1s 轮询精度
- [x] 项目接力文档建立并推送：`PROJECT.md`、`HANDOFF.md`、`STATE.md`、`DECISIONS.md`
- [x] PR #32 合入 `main`（`6703e1e`）：dev 配置启用本地刮削库、Windows 二进制改为 GUI 子系统

## 下一步

1. 用 `superpowers:writing-plans` 为跳过片头片尾写实施计划（依据 `docs/superpowers/specs/2026-12-15-skip-intro-outro-design.md`），按 TDD 实现。
2. 实现前先验证外部片头库（IntroDB 类）API 的真实契约与可用性，再落 `ExternalClient` 与 httptest fixture。
3. 实现顺序建议：`skip_markers` 表与 store（schema v13）→ `pkg/skip` 纯逻辑与单测 → ffprobe 章节解析（抽取共享 ffprobe 查找逻辑）→ 外部 Provider → 接入 `playback.Controller` 与 `App.PlayLocal` → HTTP API 与 now_playing 事件 → Flutter / WebView 界面与 i18n。

## 悬而未决 / 待验证

- 外部片头库（IntroDB 类）的 API URL、鉴权需求、字段格式与稳定性（实现时验证；需可关闭、可配 URL，失败回退）。
- 投屏条目缺 ProviderIds 时无法关联 TMDB 标记；v1 接受，后续可考虑按路径匹配本地库条目（设计文档风险节已记录）。
- 接力文档已随 `d48a058` 推送到 `origin/main`。

## 踩到的坑

- Linux CI 会测试非 Windows 构建标签文件；本地 Windows 开发容易漏改 `install_other.go`（PR #31 曾因此失败）。
- 上游 `origin` 只有 `main`；PR #31 来自 fork，更新 PR 需推到 fork 的 `fix/first-run-shell` 分支（`git push https://github.com/SaboZhang/MeowFlixEmby.git <branch>:fix/first-run-shell`）。
- 本机 Windows 无 `gh` CLI 与 WSL，Linux 测试依赖交叉编译检查 + CI。
- 本地残留分支 `fix/pr31-dev-data-dir`（已合入 main，可删）；本地 `remotes/pull/*` refs 是抓取缓存（可忽略）。
