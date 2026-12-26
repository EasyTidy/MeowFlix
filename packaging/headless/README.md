# MeowFlix 无桌面壳版（headless）

这是给只需要**投放桥接**与**本机回环 API** 的高级用户准备的压缩包：

- **不含 Flutter 桌面壳**：没有 `ui-<版本>/` 目录，不会自动下载或启动桌面界面。
- **保留本机回环 HTTP API**：`meowflix lib`、MCP、本地库 Stream Bridge、`/api/*` 与设置 API 照常可用（`ui.enabled: true`，只监听 `127.0.0.1` / `::1` / `localhost`）。
- **手动编辑配置**：没有图形化首次引导，直接编辑 `meowflix.yaml`；保存后自动热重载（播放中影响播放的改动会等本次播放结束）。

## 快速开始

1. 复制示例配置：

   ```bash
   cp meowflix.example.yaml meowflix.yaml
   ```

2. 编辑 `meowflix.yaml`，至少填写 `server` 并开启投放：

   ```yaml
   server:
     enabled: true
     type: emby                 # emby | jellyfin
     address: http://192.168.1.10:8096
     username: 你的用户名
     password: "你的密码"
   ```

   按需填写 `players.exe`（mpv / VLC / MPC-HC / PotPlayer）、`playback.path_maps`、`openlist` 等。

   保持：

   ```yaml
   ui:
     enabled: true
     listen: 127.0.0.1:18096
     shell: web                 # 不要改回 auto：发布版会尝试下载 Flutter 界面
   tray:
     enabled: false
   ```

   > 如果关闭 `ui.enabled`，`meowflix lib`、MCP、本地库 Stream Bridge 也会一起不可用；纯投放桥接不受影响。

3. 启动（前台运行、日志写入配置里的 `log.file`）：

   ```bash
   ./meowflix -config meowflix.yaml
   ```

   Windows：`meowflix.exe -config meowflix.yaml`。也可以不传参数直接运行，默认查找同级目录的 `meowflix.yaml`（headless 版不会弹设置页）。

4. 需要开机自启时：

   - **Windows** 服务（管理员 PowerShell）：使用包内 `deploy\windows\install-service.ps1 -Action install -Exe .\meowflix.exe -Config .\meowflix.yaml`，或执行 `meowflix.exe -service install -config meowflix.yaml`；随后 `-service start` / `-service status`。
   - **Linux**：参考 `deploy/systemd/meowflix.service`（systemd user 服务）。
   - **macOS**：参考 `deploy/launchd/com.easytidy.meowflix.plist`（LaunchAgent）。

## 更新

默认 `update.enabled: true` 时，headless 构建会下载同版本的 `meowflix_<版本>_<平台>_<架构>_headless.zip/.tar.gz` 并只替换可执行文件，不会安装 Flutter 桌面壳。也可关闭自动更新后手动替换二进制。

## 说明

- 本包与标准包使用相同的核心代码；只通过构建标记关闭 Flutter 桌面壳的发现、自愈下载与托盘的启动。
- 配置文件首次启动不存在时，会自动生成一份无壳默认配置（`ui.shell: web`、`ui.enabled: true`、`tray.enabled: false`）。
- 完整配置项说明见仓库 `docs/Configuration.md` / `docs/zh-CN/Configuration.md`。
