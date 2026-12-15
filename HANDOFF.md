# MeowFlix · 开发与运行指南（HANDOFF）

> 更新于 2026-12-15 · claude-code

## 环境要求

- **Go**：`go.mod` 要求 `go 1.26.0`（README 里的 1.25+ 是下限说明，以 `go.mod` 为准）。
- **Flutter**：仅在改桌面壳 `app/` 时需要；版本由 `app/.flutter-version` 固定，CI 也读这个文件。
- **ffprobe**：非必需。daemon 在缺少 ffprobe 时会按需下载固定版本（`internal/ui/ffprobe.go`，带 SHA-256 校验）到本地数据目录。
- **C 工具链**：只有构建 FFI 共享库（`scripts/build-shared.sh`）时需要 `CGO_ENABLED=1`。

## 常用命令（在仓库根目录执行）

```bash
# 构建 / 测试（与 CI 一致）
go build ./...
go vet -unsafeptr=false ./...
go test -count=1 ./...
go test -race -count=1 ./...          # Linux 上的 CI 额外跑 race

# 只跑某个包 / 单个测试
go test -count=1 ./internal/install
go test -count=1 -run TestDevIdentityIsSeparate ./internal/install

# Flutter 界面（app/ 目录）
cd app && flutter pub get && flutter analyze && flutter test
cd app && flutter build windows --release

# 本地隔离开发部署（Windows 上通过 Git Bash）
./scripts/dev.sh --ui        # 构建 Go + Flutter（开发图标）并启动
./scripts/dev.sh --no-ui     # 只重建 Go daemon
./scripts/dev.sh --build-only

# 发布相关
scripts/build.sh             # 宿主平台 → dist/
scripts/build.sh all         # windows/linux/darwin × amd64/arm64
scripts/package.sh           # 当前平台可打的安装包 → dist/installers/
scripts/build-shared.sh      # FFI 共享库 + 头文件
```

版本号格式 `v<major>.<minor>.<patch>.<YYYYMMDD>`，用 `-ldflags -X main.version=... -X main.commit=... -X main.buildDate=...` 注入；推 `v*` tag 会触发 `.github/workflows/release.yml` 生成各平台二进制、安装包、FFI 库与 `SHA256SUMS.txt`。

## 运行方式

- 前台：`meowflix -config meowflix.yaml`（Ctrl+C 退出）。
- 后台/自启：Windows 服务（`MeowFlix`，旧名 `MeowFlixEmby` 仍被识别用于卸载迁移）、登录自启（HKCU Run + 隐藏窗口 `.vbs`）、Linux systemd、macOS launchd。
- 首次运行若没有配置文件会生成默认配置；`configs/meowflix.example.yaml` 默认 `server.enabled: false`，复制后可直接启动，填好地址/账号后再启用。
- 开发版与发布版可同时运行：开发版端口 18197、配置 `meowflix-dev.yaml`、数据目录 `MeowFlixDev`、自动更新关闭。

## CI（GitHub Actions，`.github/workflows/ci.yml`）

- `ubuntu-latest` / `windows-latest` 矩阵：`go vet -unsafeptr=false ./...` + `go test -count=1 ./...`，Linux 额外 `go test -race -count=1 ./...`。
- `Flutter (windows)`：读取 `app/.flutter-version` 安装 Flutter → `flutter pub get` → `flutter analyze` → `flutter test`。
- **注意**：CI 在 Linux 上编译测试 `internal/install` 的非 Windows 分支（`install_other.go`），本地 Windows 只会编译 `install_windows.go`。改平台相关文件后要同时看另一平台实现，最好 `GOOS=linux GOARCH=amd64 go test -c ./internal/install` 交叉编译验证。

## 仓库与协作

- 上游/当前工作区远端：`origin` = `https://github.com/EasyTidy/MeowFlix.git`，主分支 `main`。
- PR 可能来自 contributor fork（例如 `SaboZhang/MeowFlixEmby`）；上游没有对应分支时，更新那个 PR 要推送到 fork 的 head 分支，不能推到 `origin`。
- 推送仍需正常权限确认；上一条记录里曾用 `git push https://github.com/SaboZhang/MeowFlixEmby.git <local-branch>:<pr-branch>` 快进更新 PR。
- 本地曾执行 `git fetch origin '+refs/pull/*/head:refs/remotes/pull/*'` 拉取过全部 PR refs，属本地缓存，可忽略。

## 开发环境实测坑

- **本机（Windows）没有 WSL / `gh` CLI**：想跑 Linux 测试只能靠 CI 或交叉编译；看 PR 状态可用 `curl https://api.github.com/repos/EasyTidy/MeowFlix/pulls/<n>`。
- **非 Windows 与 Windows 的实现容易漂移**：`internal/install` 的 `install_windows.go` 与 `install_other.go` 必须保持同一套身份规则（`currentName()` 区分 `MeowFlix` / `MeowFlixDev`；`MigrateLegacy` 在 `Dev()` 时直接返回）。PR #31 的 Linux CI 失败就是 `install_other.go` 写死 `AppName` 导致的。
- **`go vet` 需要 `-unsafeptr=false`**：`internal/window` 的标准 Win32 消息参数用法会触发 unsafeptr 警告。
- **Git 自动换行**：提交文档可能出现 `LF will be replaced by CRLF` 警告，不影响内容。
- **跨平台数据目录**：Windows 用 `%LOCALAPPDATA%`，其他平台用 `os.UserConfigDir()`；dev 构建必须用 `currentName()` 而不是常量 `AppName`。

## 密钥与敏感信息

- 配置里可能包含 Emby/Jellyfin 密码、TMDB API key、Trakt token 等，均只写在本地未跟踪的 `meowflix.yaml` / 数据库里；文档与提交**不写密钥值**。如需提及，只写字段名（如 `server.password`、`agent.lan.token`）。

## 刮削代理与 NFO 复用（2026-12-15）

- 代理设置：SQLite `proxy.mode` / `proxy.url`（配置 `scrape.proxy.mode/url` 作首次 seed）；Web 设置页「媒体库 → 刮削设置」和 Flutter「设置 → 刮削」均可选 `跟随系统代理 / 不使用代理 / HTTP(S) 代理 / SOCKS5 代理`。CLI 可用 `-proxy-mode`、`-proxy-url` 覆盖。
- Windows 系统代理读取 `HKCU\Software\Microsoft\Windows\CurrentVersion\Internet Settings` 的 `ProxyEnable`/`ProxyServer`；不解析 PAC；macOS 读取 `scutil --proxy`；其他平台回退 `HTTP_PROXY`/`HTTPS_PROXY`。
- NFO 复用：默认 `scrape.reuse_nfo: true`，CLI 可用 `-no-nfo-reuse` 临时关闭；NFO 命中状态 `nfo`，手工匹配 `manual` 不会被覆盖；旧版 Flutter/Web 客户端 PUT `/api/library/settings` 不带新字段时后端保留原值。
- UI 静态文件在 `internal/ui/web`（需 `go build` 重新嵌入），Flutter 在 `app/`；改动后分别跑 `node --check internal/ui/web/app.js internal/ui/web/i18n.js` 与 `cd app && flutter analyze && flutter test`。
