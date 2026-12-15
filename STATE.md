# MeowFlix · 当前状态

- 最后更新：2026-12-15 · claude-code
- 当前分支：`cindy/inspiring-torvalds` · 基于 `f93e13f` docs: 重写 README
- 这一棒想达成：扫描体验优化 + 代理设置 + 本地 NFO 复用（改动尚未 commit）

## 进度

- [x] 扫描拆阶段：`scan`（目录遍历，可取消+进度）→ `index`（本地解析先入库）→ `match`（TMDB 匹配）→ `write`
  - 证据：`pkg/scrape/engine.go`、`pkg/scrape/scan.go`、`pkg/scrape/nfo_test.go` 的 `TestEngineIndexesLocallyBeforeMatching`
- [x] 匹配提速与失败收敛：高置信度命中提前结束变体搜索、网络错误 2 次尝试/12s 超时、连续 2 条失败停止匹配并保留本地索引
  - 证据：`pkg/scrape/tmdb.go`、`pkg/scrape/engine.go`、`TestEngineStopsMatchingAfterConsecutiveNetworkErrors`
- [x] 代理设置：system / none / http / socks5，作用于 TMDB、图片下载、UI 图片代理、CLI/FFI
  - 证据：`pkg/scrape/proxy.go`、`system_proxy_{windows,darwin,other}.go`、`proxy_test.go`
- [x] 本地 NFO 复用：默认开启，识别电影/剧集/单集 NFO，新状态 `nfo`，不覆写已有 NFO
  - 证据：`pkg/scrape/nfo.go`、`nfo_test.go`、`internal/config/scrape_proxy_test.go`
- [x] 设置页 UI：代理模式/地址、复用已有 NFO、NFO 筛选、分阶段进度文案与不确定进度条
- [x] 全量测试：`go test -count=1 ./...` 通过（2026-12-15）

## 下一步

1. 由用户确认后提交当前工作区改动（当前全部未 commit）。
2. 实机验证设置页：切换代理模式保存/重读、扫描页各阶段进度显示、已有 NFO 目录扫描结果。
3. 如需继续优化无代理体验：可考虑 TMDB 连通性预检、更细的匹配并发控制。

## 悬而未决 / 待验证

- Windows 系统代理（注册表 ProxyEnable/ProxyServer）仅在单元测试验证了解析函数，尚未在真实 Clash/系统代理环境端到端验证。
- 跟随系统代理暂不解析 PAC（AutoConfigURL）。
- 已有 NFO 复用后 UI 图片仍依赖 TMDB 图片代理；本地 NFO 里的封面文件名（`<thumb>`/`<fanart>`）尚未映射为本地图片。

## 踩到的坑

- Go 默认代理只认环境变量，不读 Windows 系统代理；需要显式读注册表。
- 之前扫描阶段 `Scan()` 不可取消、不报进度，界面一直显示 `scan 0/0`；且 `searchBest` 对每个标题变体都请求 TMDB。
- `go test ./...` 在 Windows 下可全量跑通；`gofmt -w` 整个目录会重写 CRLF 导致 git status 出现噪声文件（未修改内容）。
