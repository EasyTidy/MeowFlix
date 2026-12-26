# 不含 Flutter 桌面的 headless 打包（设计）

日期：2026-12-26

## 意图

为只需要 Emby / Jellyfin 投放桥接与本地 API 的高级用户提供不含 Flutter 桌面壳的发布包。用户手动编辑 `meowflix.yaml`，不提供桌面界面，但保留本机回环 HTTP API（`meowflix lib`、MCP、本地库 Stream Bridge、`/api/*`）。

## 目标

- 新增 `headless` 构建（`-tags headless`）和发布归档 `meowflix_<tag>_<os>_<arch>_headless.zip/.tar.gz`，不包含 `ui-<tag>/` Flutter 桌面壳。
- 保留 `ui.enabled: true` 的回环 HTTP API 与内嵌网页资源；headless 构建不自动下载、不启动、不通过更新安装 Flutter 壳。
- headless 首次运行生成的默认配置即无壳、无需桌面界面；示例配置让用户手动编辑。
- headless 构建的自动更新使用 `_headless` 资产名，不会把标准包的 Flutter 壳装回来。
- 标准构建、现有配置和更新流程行为不变。

## 非目标

- 不剥离 `internal/ui`、嵌入式网页资源、WebView2 或托盘代码，不减少这部分二进制体积。
- 不改变桥接、本地库、播放器、Agent / MCP / CLI 的业务逻辑。
- 暂不提供无 UI 版的 deb/rpm/pkg/NSIS 安装器，只提供 zip / tar.gz 归档。
- 不重构 UI 与 HTTP API 的耦合关系。

## 实现方案

采用方案 B：轻量 `headless` 构建标记 + 打包层。

### 构建标记

- `cmd/meowflix` 通过 build tag 暴露 `headlessBuild`（`headless_on.go` / `headless_off.go`），传入 `daemon.Options.Headless`。
- `daemon`:
  - headless 构建首启使用 `config.EnsureHeadlessFile`；
  - 跳过 `cleanupShellDirs` / `maybeHealShell`，`uiShellExecutable` 返回空（不启动 Flutter 壳）；
  - 无参数双击/启动时不再强制打开设置页（仍可用 `-config`、`-service`、`-settings`）；
  - 实例记录中的 shell 记为 `web`。
- `config`:
  - 新增 `EnsureHeadlessFile`，默认内容：`server.enabled: false`、`ui.enabled: true`、`ui.shell: web`、`tray.enabled: false`、`update.enabled: true`（配合 headless 资产名）。
  - 新增 `configs/meowflix.headless.example.yaml`，基于现有示例，填写说明并设置上述无壳默认值。
- `update`:
  - `Options` 增加 `Headless bool`；headless 构建的资产名为 `meowflix_<tag>_<os>_<arch>_headless`；
  - `Check` / `Install` 使用该资产名，校验与签名流程不变；headless 归档不含 `ui-<tag>/`，自然不装壳。
- `scripts/build.sh`: 支持 `HEADLESS=1`，加 `-tags headless`，输出 `dist/meowflix-<goos>-<goarch>-headless.<ext>`。
- `.github/workflows/release.yml` 的 `binaries` job 为 6 个平台目标额外构建 headless 二进制并生成 `_headless` 归档（二进制、`meowflix.example.yaml`（headless 版）、`README-headless.md`、`LICENSE`、平台服务模板）；`release` job 的现有收集与校验和逻辑自动包含该归档。
- 文档：`packaging/headless/README.md`（随归档复制为 `README-headless.md`），并在 README / README.zh-CN 的安装说明中补充说明。

### 备选方案与取舍

- **方案 A：仅打包层 + 配置约定**（不新增构建标记）。改动最小，但首启默认配置、用户未写 `ui.shell: web` 时仍会后台下载 Flutter 壳，自动更新也会装回标准包 UI 壳，不能稳定保证“不含 UI”。
- **方案 C：编译期剥离整个 UI/HTTP 层**。不符合保留回环 API 的要求，且 `internal/ui` 与 daemon / agent 深度耦合，收益小、风险大。

## 约束与已知边界

- 内嵌设置网页资源仍随二进制发布（约 425 KB），回环 API 保持原有鉴权（instance record + launch key / session）。
- `-settings` 与托盘仍走原有回环页面路径；headless 包默认 `tray.enabled: false`，用户可自行在配置中开启。
- Windows 二进制继续使用 `-H=windowsgui`，日志写入 `log.file`。
- 现有标准构建在所有位置保持字节级构建参数不变（仅 `release.yml` 增加额外产物）。

## 验收

- `go test` 覆盖头文件配置、headless 资产名、headless 不发现/不下载壳。
- `go vet` 通过；标准与 headless 两种构建均可编译。
- 在临时目录用 headless 二进制 + 无 Flutter 壳目录启动：
  - `ui.enabled: true` 时回环 API 监听，`meowflix lib` 可用；
  - 不产生 `ui-*` 目录，日志无壳下载；
  - 首次启动自动生成的配置带 `ui.shell: web`。
- 本地按 release 归档布局组装 headless zip/tar.gz 并核对内容不含 `ui-<tag>/`。
