# 不含 Flutter 桌面的 headless 打包实现计划

> **面向 AI 代理的工作者：** 必需子技能：使用 subagent-driven-development（推荐）或 executing-plans 逐任务实现此计划。步骤使用复选框（`- [ ]`）语法来跟踪进度。

**目标：** 增加 `headless` 构建变体与 `_headless` 发布归档：保留回环 HTTP API，不包含/不下载/不更新安装 Flutter 桌面壳。

**架构：** 通过 `-tags headless` 切换少量外围行为（首启配置、跳过壳发现与自愈、无参数不打开设置），更新器按 `_headless` 资产名下载独立归档；发布流程复用标准二进制构建脚本，额外生成 6 个平台的 headless 归档。

**技术栈：** Go 1.26（build tags、yaml）、Bash、GitHub Actions、NSIS 之外的 zip/tar.gz 归档。

**规格：** [2026-12-26-headless-package-design.md](../specs/2026-12-26-headless-package-design.md)

## 全局约束

- 用户未要求提交，执行时不创建 git commit（系统约束优先）。
- Windows 构建保持 `-H=windowsgui`。
- 标准构建与现有配置行为不变；headless 构建保留 `ui.enabled: true` 的回环 API。
- 不新增第三方依赖。
- 所有测试和命令在仓库根目录执行。

## 审查重点（Review Focus）

- 用户未提供配置文件时，headless 构建首启生成的配置必须包含 `ui.shell: web`，且不得创建 `ui-*` 目录（测试：`TestEnsureHeadlessFileCreatesNoShellConfig`、`TestHeadlessBuildHasNoShell`）。
- headless 更新检查/安装必须使用 `_headless` 资产名；标准构建仍必须使用原资产名（测试：`TestAssetNameVariantForHeadless`、`TestCheckHeadlessUsesHeadlessAsset`）。
- headless 归档不得包含 `ui-<tag>/`，但必须包含二进制、headless 示例配置、README、LICENSE、平台服务模板（人工检查归档列表）。
- headless 构建无参数启动不得尝试打开设置页；`-config` 和 `-service` 正常（构建/人工启动验证）。
- `ui.enabled: true` 时 headless 二进制的回环 API 与 `meowflix lib` 可用（临时目录实测）。

---

### 任务 1：headless 首启配置与示例配置

**文件：**
- 修改：`internal/config/firstrun.go`
- 修改：`internal/config/firstrun_test.go`
- 创建：`configs/meowflix.headless.example.yaml`

- [ ] **步骤 1：编写失败测试**

在 `internal/config/firstrun_test.go` 增加：

```go
func TestEnsureHeadlessFileCreatesNoShellConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "meowflix.yaml")
	if err := EnsureHeadlessFile(path); err != nil { t.Fatal(err) }
	cfg, err := Parse(path, false)
	if err != nil { t.Fatalf("generated headless config does not parse: %v", err) }
	if err := cfg.Validate(); err != nil { t.Fatalf("generated headless config does not validate: %v", err) }
	if !cfg.UI.Enabled { t.Error("headless config must keep the loopback API enabled") }
	if cfg.UI.Shell != "web" { t.Errorf("ui.shell = %q, want web", cfg.UI.Shell) }
	if cfg.Tray.Enabled { t.Error("headless config must keep the tray off") }
	if cfg.Server.Enabled { t.Error("first run must not enable a server before it has an address") }
}

func TestShippedHeadlessExampleValidates(t *testing.T) {
	path := filepath.Join("..", "..", "configs", "meowflix.headless.example.yaml")
	cfg, err := Parse(path, false)
	if err != nil { t.Fatalf("headless example does not parse: %v", err) }
	if err := cfg.Validate(); err != nil { t.Fatalf("headless example does not validate: %v", err) }
	if !cfg.UI.Enabled { t.Error("headless example must keep the loopback API enabled") }
	if cfg.UI.Shell != "web" { t.Errorf("headless example ui.shell = %q, want web", cfg.UI.Shell) }
	if cfg.Tray.Enabled { t.Error("headless example must keep the tray off") }
	if cfg.Server.Enabled { t.Error("headless example must keep server.enabled: false until credentials are filled in") }
}
```

- [ ] **步骤 2：运行测试确认失败**

运行：`go test ./internal/config -run 'Headless' -v`
预期：编译失败 `undefined: EnsureHeadlessFile`，且示例文件不存在。

- [ ] **步骤 3：实现**

在 `internal/config/firstrun.go` 增加 `headlessFirstRunConfig`（最小配置：`server.enabled: false`、`ui.enabled: true`、`ui.listen: 127.0.0.1:18096`、`ui.shell: web`、`ui.language: auto`、`nav.position: top`、`library.top_fade: true`、`tray.enabled: false`）与 `func EnsureHeadlessFile(path string) error { return ensure(path, headlessFirstRunConfig) }`。

在 `configs/meowflix.headless.example.yaml` 放入与 `configs/meowflix.example.yaml` 同结构的完整注释示例，改为：顶部说明无 Flutter 桌面壳、保留本机回环 API、手动编辑配置；`ui.enabled: true`、`ui.shell: web`、`tray.enabled: false`；`update.enabled: true` 注释说明 headless 构建下载 `_headless` 归档；其余键保持与标准示例一致。

- [ ] **步骤 4：运行测试确认通过**

运行：`go test ./internal/config -run 'Headless' -v`
预期：两个测试 PASS。

### 任务 2：更新器 headless 资产

**文件：**
- 修改：`internal/update/update.go`
- 修改：`internal/update/update_test.go`

- [ ] **步骤 1：编写失败测试**

在 `internal/update/update_test.go` 增加：

```go
func TestAssetNameVariantForHeadless(t *testing.T) {
	if got := AssetNameVariant("v2.0.0", "windows", "amd64", false); got != "meowflix_v2.0.0_windows_amd64.zip" {
		t.Fatalf("standard asset name = %q", got)
	}
	if got := AssetNameVariant("v2.0.0", "windows", "amd64", true); got != "meowflix_v2.0.0_windows_amd64_headless.zip" {
		t.Fatalf("headless asset name = %q", got)
	}
	if got := AssetNameVariant("v2.0.0", "linux", "arm64", true); got != "meowflix_v2.0.0_linux_arm64_headless.tar.gz" {
		t.Fatalf("headless linux asset name = %q", got)
	}
}

func TestCheckHeadlessUsesHeadlessAsset(t *testing.T) {
	// 以 buildResult 直接断言，复用现有 release 结构；Headless=true 时 AssetName 带 _headless。
	opts := Options{CurrentVersion: "v1.0.0", GOOS: "windows", GOARCH: "amd64", Headless: true}
	rel := &release{TagName: "v2.0.0"}
	res := buildResult(opts, rel)
	if res.AssetName != "meowflix_v2.0.0_windows_amd64_headless.zip" {
		t.Fatalf("headless check asset = %q", res.AssetName)
	}
	opts.Headless = false
	res = buildResult(opts, rel)
	if res.AssetName != "meowflix_v2.0.0_windows_amd64.zip" {
		t.Fatalf("standard check asset = %q", res.AssetName)
	}
}
```

- [ ] **步骤 2：运行测试确认失败**

运行：`go test ./internal/update -run 'Headless|AssetNameVariant' -v`
预期：编译失败 `undefined: AssetNameVariant` / `Options` 无 `Headless` 字段。

- [ ] **步骤 3：实现**

在 `internal/update/update.go`：
- `Options` 增加 `Headless bool // headless build: download the _headless archive without the Flutter shell`。
- 新增 `AssetNameVariant(tag, goos, goarch string, headless bool) string`；`AssetName` 委托为 `AssetNameVariant(..., false)`。
- `buildResult` 使用 `AssetNameVariant(rel.TagName, opts.GOOS, opts.GOARCH, opts.Headless)`。
- `Install` 在 `opts.Headless` 为 true 时跳过 `extractShell`（headless 归档本就没有壳，跳过也更明确）。

- [ ] **步骤 4：运行测试确认通过**

运行：`go test ./internal/update -run 'Headless|AssetNameVariant' -v`
预期：PASS。

### 任务 3：headless 构建标记与守护进程行为

**文件：**
- 创建：`cmd/meowflix/headless_off.go`
- 创建：`cmd/meowflix/headless_on.go`
- 修改：`cmd/meowflix/main.go`
- 修改：`cmd/meowflix/service_windows.go`
- 修改：`internal/daemon/daemon.go`
- 修改：`internal/daemon/shell.go`
- 修改：`internal/daemon/features.go`
- 修改：`internal/daemon/shell_test.go`（或新建测试函数）

- [ ] **步骤 1：编写失败测试**

在 `internal/daemon/shell_test.go` 增加：

```go
func TestHeadlessBuildHasNoShell(t *testing.T) {
	version := "v1.7.0.20261213"
	d, _ := uiShellForTest(t, version)
	d.opts.Headless = true
	cfg := config.Default()
	cfg.UI.Shell = "auto"
	d.cfgAtomic.Store(cfg)
	if got := d.uiShellExecutable(); got != "" {
		t.Fatalf("headless build resolved shell %q", got)
	}
}
```

- [ ] **步骤 2：运行测试确认失败**

运行：`go test ./internal/daemon -run TestHeadlessBuildHasNoShell -v`
预期：编译失败（`Headless` 字段不存在）或测试失败。

- [ ] **步骤 3：实现**

- `cmd/meowflix/headless_off.go`：`//go:build !headless`，`package main`，`const headlessBuild = false`。
- `cmd/meowflix/headless_on.go`：`//go:build headless`，`const headlessBuild = true`。
- `cmd/meowflix/main.go`：无参数分支仅当 `!headlessBuild` 时设置 `*settings = true`；`runConsole` 的 `daemon.Options` 增加 `Headless: headlessBuild`。
- `cmd/meowflix/service_windows.go`：`meowflixService.Execute` 中 `daemon.Options` 增加 `Headless: headlessBuild`。
- `internal/daemon/daemon.go`：`Options` 增加 `Headless bool`；`Run` 中配置文件 `ensure` 选择：`if d.opts.Headless { ensure = config.EnsureHeadlessFile } else if install.Dev() { ensure = config.EnsureDevFile }`；`cleanupShellDirs()`/`maybeHealShell()` 仅在 `!d.opts.Headless` 时调用；`updateOptions()` 增加 `Headless: d.opts.Headless`。
- `internal/daemon/shell.go`：`uiShellExecutable()` 开头 `if d.opts.Headless { return "" }`；`maybeHealShell()` 开头 `if d.opts.Headless { return }`。
- `internal/daemon/features.go`：`publish` 中当 `d.opts.Headless` 时把 `rec.Shell` 固定为 `"web"`；`configureTray` 开头 `if d.opts.Headless { return }`。

- [ ] **步骤 4：运行测试确认通过**

运行：`go test ./internal/daemon -run 'Headless|UIShell' -v`
预期：PASS；并运行 `go build -tags headless ./cmd/meowflix` 与 `go build ./cmd/meowflix` 均成功。

### 任务 4：构建脚本、发布流程与文档

**文件：**
- 修改：`scripts/build.sh`
- 修改：`.github/workflows/release.yml`
- 创建：`packaging/headless/README.md`
- 修改：`README.md`、`README.zh-CN.md`

- [ ] **步骤 1：修改 `scripts/build.sh`**

支持 `HEADLESS=1`：加 `-tags headless`，输出 `dist/meowflix-<goos>-<goarch>-headless.<ext>`；更新顶部用法注释；其余版本/commit/buildDate/ldflags 逻辑保持不变。

- [ ] **步骤 2：修改 `.github/workflows/release.yml` 的 `binaries` job**

- Build binary 步骤：标准构建后再执行 `HEADLESS=1 bash scripts/build.sh`，并复制为 `meowflix-headless${{ matrix.ext }}`。
- Package 步骤：标准归档保持原样；额外创建 `HNAME="meowflix_${TAG}_${GOOS}_${GOARCH}_headless"`：
  - 目录 `stage/${HNAME}/` 放 `meowflix(.exe)`（headless 二进制）、`meowflix.example.yaml`（来自 `configs/meowflix.headless.example.yaml`）、`README-headless.md`（来自 `packaging/headless/README.md`）、`LICENSE`、平台服务模板（Windows `deploy/windows/install-service.ps1`；Linux `deploy/systemd/`；macOS `deploy/launchd/`）。
  - Windows 生成 `out/${HNAME}.zip`（`zip -r`，带 UTF-8 文件名处理同标准包）；其他平台 `tar -C stage -czf "out/${HNAME}.tar.gz" "$HNAME"`。
  - 不改标准归档内容；不改 installers 与 release job（release job 的 `find` 会自动收录新归档并写入 SHA256SUMS）。

- [ ] **步骤 3：编写 `packaging/headless/README.md`**

说明：无 Flutter 壳、保留回环 API、手动编辑配置；快速开始（复制 `meowflix.example.yaml` 为 `meowflix.yaml`，填写 `server` 并启用，`meowflix -config meowflix.yaml` 启动，配置热重载）；CLI/MCP 需 `ui.enabled: true`；服务安装命令（Windows `install-service.ps1`、systemd、launchd）；自动更新使用 `_headless` 归档；`ui.shell` 保持 `web`。

- [ ] **步骤 4：更新 README / README.zh-CN.md**

在下载预编译包说明中补充：面向只需要投放桥接与本地 API 的高级用户，提供不含 Flutter 桌面壳的 `meowflix_<版本>_<平台>_<arch>_headless.zip/.tar.gz`，用户手动编辑 `meowflix.yaml`。

### 任务 5：整体验证

- [ ] **步骤 1：格式化与静态检查**

运行：`gofmt -w cmd/meowflix internal/config internal/update internal/daemon && go vet ./...`
预期：无输出/退出码 0。

- [ ] **步骤 2：运行测试**

运行：`go test ./internal/config ./internal/update ./internal/daemon ./cmd/meowflix`
预期：全部 PASS。

- [ ] **步骤 3：构建两种二进制并验证**

运行：`bash scripts/build.sh` 与 `HEADLESS=1 bash scripts/build.sh`（可设 `VERSION=v1.9.9.20261226`）
预期：`dist/meowflix-windows-amd64.exe` 与 `dist/meowflix-windows-amd64-headless.exe` 均生成。

- [ ] **步骤 4：临时目录实测 headless**

用 headless 二进制 + 临时目录（不存在 `meowflix.yaml`，隔离端口如 `127.0.0.1:19998`），仅通过环境/配置测试首启配置生成、回环 API 监听、`meowflix lib overview -config ...` 可用、目录内不生成 `ui-*`、日志无壳下载；按 PID 停止进程（禁止按进程名杀）。再用 release 归档布局手动组装 `_headless` zip/tar.gz 检查不含 `ui-<tag>/`。
