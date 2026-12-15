# MeowFlix Flutter 界面（`meowflix_ui`）

这是 MeowFlix 的桌面界面，独立于 Go 守护进程运行：读配置目录里的实例记录 → 用启动密钥换 Bearer 令牌 → 订阅 `/api/events` 事件流，之后只走回环 HTTP API。设计背景见 [docs/zh-CN/06-flutter-ui-migration.md](../docs/zh-CN/06-flutter-ui-migration.md)。

## 环境要求

- **Flutter**：版本固定在 [`app/.flutter-version`](.flutter-version)（当前 `3.50.2`，含 Dart 3.14）。本地用 `flutter --version` 核对，CI 用同一文件安装，避免“本机能编、CI 编不过”。
- **Go**：仅打包 / 联调守护进程时需要，按仓库根目录的 `go.mod`。
- **Windows**：首次构建 Flutter 插件需要创建符号链接。普通用户会失败并提示类似 `Building with plugins requires symlink support`，二选一：
  - 打开“设置 → 系统 → 开发者选项”，启用开发者模式：`start ms-settings:developers`
  - 或以管理员身份运行一次构建。
- **Linux**：需要 GTK 3 开发包和 `ninja-build`（发行版包名通常为 `libgtk-3-dev`、`ninja-build`）。
- **macOS**：需要 Xcode 命令行工具；产物是 `meowflix_ui.app`。

## 常用命令

```bash
cd app

flutter pub get          # 安装依赖（pubspec.lock 已入库）
flutter analyze          # 静态检查，CI 必过
flutter test             # 单元 / 组件测试，CI 必过

# 开发运行：先启动守护进程，再让界面连上去
# 参数要用 --dart-entrypoint-args 逐个传（`-- --config` 在新版 Flutter 会被当成目标文件）
flutter run -d windows --dart-entrypoint-args=--config \
  --dart-entrypoint-args=/absolute/path/to/meowflix.yaml
```

`--` 之后的参数由 `LaunchArgs` 解析：

| 参数 | 说明 |
|---|---|
| `--config <path>` | **必填**，配置文件的绝对路径；界面从同目录的 `.meowflix-instance.json` 读取守护进程地址与启动密钥 |
| `--route <path>` | 可选的初始路由，例如 `--route /settings` |

## 构建与打包

```bash
cd app
flutter build windows --release   # build/windows/x64/runner/Release/
flutter build linux --release     # build/linux/<arch>/release/bundle/
flutter build macos --release     # build/macos/Build/Products/Release/meowflix_ui.app
```

发布产物要求把整个构建目录放进 `ui-<tag>/`，与 `meowflix(.exe)` 同级：

```
meowflix(.exe)
ui-<tag>/
  meowflix_ui(.exe)
  data/ ...
```

守护进程只启动和自己版本一致的 `ui-<tag>/`，因此目录名必须等于发布 tag（例如 `v1.2.3` → `ui-v1.2.3/`）。更新器和启动器的实现见 `internal/update/shell.go` 与 `internal/instance/uilauncher.go`；发版流程见 `.github/workflows/release.yml`。

## 目录结构

```
lib/
  bootstrap/    启动握手、命令行参数、实例记录
  core/
    api/        回环 HTTP 客户端（Bearer、语言头、错误映射）
    events/     SSE 客户端（自解析、心跳、重连）
    i18n/       多语言表与查找
    models/     接口模型
    providers/  Riverpod 状态（事件分发、主题、来源）
    source/     MediaSource 抽象与 LocalSource
    theme/      颜色、字体、PageChrome
    window/     窗口外壳（WindowShell）
  features/     页面：home / browse / detail / settings / shell / connecting
test/           单元与组件测试
```

## 与守护进程联调

1. 在仓库根目录启动守护进程（会写出实例记录并开设置服务）：
   ```bash
   go run ./cmd/meowflix -config /absolute/path/to/meowflix.yaml
   ```
2. 确认配置里 `ui.enabled: true`；默认监听 `127.0.0.1:18096`。
3. 在本目录运行 `flutter run ... --config <同一路径>`。
4. 事件流断开会自动重连；守护进程重启或 `ui.listen` 改端口后，界面会重新读实例记录。

配置里 `ui.shell` 决定双击/托盘打开哪个界面：

- `web`：始终使用内嵌网页（行为与迁移前一致）。
- `auto`（默认，含空值）：存在匹配的 `ui-<tag>/` 就用 Flutter，否则回落到网页。
- `flutter`：优先 Flutter；目录不存在时仍回落网页，并由守护进程在后台尝试补下载。

## 提交前检查

```bash
go test ./...        # 仓库根目录
cd app && flutter analyze && flutter test
```
