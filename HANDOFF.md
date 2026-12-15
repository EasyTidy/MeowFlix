# MeowFlix · 开发与运行说明

## 环境

- Go 1.26+（当前验证：go1.26.4 windows/amd64）
- 依赖全部走 `go.mod`，SQLite 使用纯 Go 驱动 `modernc.org/sqlite`（无需 CGO 运行库；FFI 需 CGO 编译共享库）
- 配置文件示例：`configs/meowflix.example.yaml`

## 构建与测试

```bash
go build ./...
go test -count=1 ./...
go test -count=1 ./pkg/scrape ./internal/config ./internal/daemon ./internal/ui ./internal/i18n
```

前端为 `internal/ui/web` 下的静态文件（`node --check internal/ui/web/app.js` 可做语法检查），通过 `go:embed` 打包，改后需重新构建。

## 运行

- 守护进程/设置页入口见 `cmd/meowflix`；设置页默认监听 `127.0.0.1:18096`（`ui.listen`）
- 命令行刮削：`meowflix scrape -config meowflix.yaml`
  - `-no-match` 只建本地索引；`-no-nfo-reuse` 关闭 NFO 复用
  - `-proxy-mode system|none|http|socks5`、`-proxy-url host:port` 覆盖本次代理
- 刮削设置（TMDB、代理、复用 NFO、是否写 NFO/下载图片）优先读 SQLite，配置 YAML 作首次 seed/回退

## 常见坑

- Go 的 `http.ProxyFromEnvironment` 不读 Windows 系统代理（注册表 `Internet Settings`），`system` 模式在 Windows 读取 `ProxyEnable`/`ProxyServer`；macOS 用 `scutil --proxy`；其他平台回退环境变量。
- 系统代理模式暂不支持 PAC（`AutoConfigURL`）。
- `pkg/scrape/store.go` 设置了 `db.SetMaxOpenConns(1)`，后台全量 `ReplaceItems` 事务期间设置页的计数查询会短暂等待。
- 扫描根目录若为 NAS/离线映射盘或整盘根目录，目录遍历本身可能很久；现在 `scan` 阶段会显示已发现视频数并可取消。
- 不要对整个目录跑 `gofmt -w`，会在 Windows 工作区引入 CRLF 行尾噪声；只格式化改动的文件。
