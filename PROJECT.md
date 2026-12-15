# MeowFlix · 项目说明

MeowFlix 是一个 Go 编写的 Emby/Jellyfin 投放与控制工具，同时内置本地媒体库：
扫描本地/网盘挂载目录，解析片名/季集，匹配 TMDB，写入 SQLite 索引与可选 NFO/海报，
并提供设置页、资源库页面、播放器控制及 C 共享库（FFI）导出。

## 目录结构

- `cmd/meowflix`：程序入口与 `scrape` 子命令
- `internal/config`：YAML 配置加载/校验/热加载（`scrape.proxy`、`scrape.reuse_nfo` 等）
- `internal/daemon`：守护进程、设置页后端、刮削任务调度
- `internal/ui`：设置页 HTTP API 与内嵌前端（`internal/ui/web`）
- `pkg/scrape`：自包含刮削库（扫描、命名解析、NFO 解析、TMDB、代理、导出、SQLite）
- `pkg/playback` / `pkg/player` / `pkg/mediaserver`：播放与媒体服务器连接
- `api/ffi`：C 共享库导出（含刮削 API）

## 扫描链路

`Engine.Run`：`scan`（WalkDir，可取消+进度）→ `index`（本地解析 + 可选 NFO 复用，立即写 SQLite）
→ `match`（TMDB 逐条匹配，可因连续网络失败中止）→ `write`（可选 NFO/图片落盘）。
图片代理（`internal/ui/local.go`）与刮削请求共用代理设置。
