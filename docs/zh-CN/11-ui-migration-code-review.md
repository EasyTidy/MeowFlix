# MeowFlix — Flutter UI 迁移：代码审查（`5ab8f6c..HEAD`）

> 范围：`5ab8f6c` 之后的 8 个提交（批次 A/B 收口、事件契约补齐、搜索、播放控制、合集、详情页版本/音轨/章节），工作区干净
> 上一份：[10-ui-migration-review-and-plan.md](10-ui-migration-review-and-plan.md)（进度复核与推进方案）　方案：[06-flutter-ui-migration.md](06-flutter-ui-migration.md)　改动记录：[07-ui-migration-changes.md](07-ui-migration-changes.md)
> 审查日期：2026-12-09

## 0. 结论

**编译、静态分析、测试全绿，但发布出去的东西是坏的。**

| 检查 | 结果 |
|---|---|
| `go build ./...` / `go test ./...` | 通过（全部包 ok） |
| `flutter analyze` | No issues found（SDK `D:\\ProgramData\\flutter`，`app/.flutter-version` = 3.50.2） |
| `flutter test` | 59 / 59 通过 |
| 端到端（守护进程 + 界面） | **未验证**：本轮没有运行守护进程实例 |

问题集中在三处：**发布链路**（产物丢可执行位与符号链接、macOS 非通用二进制）、**更新器自愈与清理**（残缺目录永久卡死、误删用户目录）、**两处功能回退**（搜索只搜电影、滚动中刷新失效）。另有 4 条与 06 方案的偏离和若干可维护性问题。

严重度分布：高 6、中 11、低 6。

## 1. 上一轮复核（10 文档）的处置情况

| 10 文档的建议 | 现状 |
|---|---|
| 批次 A：CI 加 flutter analyze/test、固定 SDK 版本 | 已做（`ci.yml:39-54`，`app/.flutter-version`） |
| 批次 A：`POST /api/session`、`GET /api/events` 的 Go 测试 | 已做（`internal/ui/events_test.go` 237 行） |
| 批次 A：补 `library` / `config` 发布点、快照补齐、丢事件改 `resync` | 已做（`internal/ui/events.go`、`internal/daemon/daemon.go:744-790`） |
| 批次 A：`trakt` 分支、语言硬编码、`app/README.md` | 已做（`providers.dart:161`、`main.dart` 改用 `_language`） |
| 批次 B：三平台启动器、`ui.shell`、回落浏览器 | 已做（`internal/instance/uilauncher.go`、`spawnui_*.go`、`uilauncher_test.go`） |
| 批次 B：更新器解 UI 目录、自愈、清理 | 已做，但有 H3、H4 两个缺陷 |
| 批次 B：`release.yml` 三平台构建与组装、安装包 | 已做，但有 H1、H2 两个缺陷 |
| 批次 C：阶段 0 判据实测 | 部分完成：事件流恢复、体积、Windows 输入法与窗口行为已实测（07 文档 13 节）；中文字体目视、macOS/Linux PoC、Windows ARM64 仍未做（07:606-610、635） |

## 2. 与 06 方案的偏离

| # | 方案要求 | 实际 | 后果 |
|---|---|---|---|
| 1 | 6.2：macOS 界面构建成通用二进制，两个架构共用 | `release.yml:47` 矩阵只有 `macos-latest / darwin / arm64`，`:71` 用 `flutter build macos --release`（只出宿主架构），`:163-167` 让 `darwin/amd64` 复用 arm64 产物 | Intel Mac 拿到 arm64-only 的 `.app`，界面起不来；07:543 已写「两个架构共用通用包」，与实现不符 |
| 2 | 6.1：界面与接口总是同一个版本 | 界面重连只换令牌，不校验 `api_level`（`providers.dart` 的 `_connect()`、`api_client.dart:39-62` 的 `createSession` 只返回 token） | 守护进程升级后，仍在运行的旧界面会重连成功并继续对着新 API 工作 |
| 3 | 3.3 第 6 步：连不上且 pid 已不存在 → 最多 45 秒后退出 | 只实现在启动握手（`bootstrap.dart` 的 45 s）；重连循环 `_scheduleReconnect` 每 2 秒无限重试，没有放弃路径 | macOS / Linux 没有作业对象，守护进程退出后界面窗口会一直挂着 |
| 4 | 4.6：事件携带完整状态，`library` 携带变更 id 列表 | 服务端定义了 `LibrarySnapshot{Revision, IDs}`（`events.go:36-42`），客户端 `case 'library'` 只做 `state++`（`providers.dart:165-166`） | revision 与 ids 是死负载；每次事件全量重拉，两端对「什么变了」的理解会继续分叉 |
| 5 | 4.3：界面按能力位决定入口，不判断来源名称 | `sourceCapsProvider`（`providers.dart:282`）只按 `status.local` 拼能力位，`LocalSource.caps`（`local_source.dart:15-25`）没有任何读取点 | Emby 接入时合集 / 收藏入口无法表达 |

## 3. 缺陷清单

### 3.1 高

**H1｜发布产物里的界面程序没有可执行位，macOS 符号链接也会丢**

- 位置：`.github/workflows/release.yml:88-96`（Stage → `upload-artifact@v6`）→ `:130`（`download-artifact@v7`）→ `:170`（`cp -R` 进 stage）→ `:392-400`（macOS pkg 从 tar 解出的目录再 `cp -R`）
- 触发：任何一次打 tag 发版。`upload-artifact` 不保留文件权限与符号链接（其官方 README 明写「File permissions are not maintained during zipped artifact upload」）
- 后果：Linux / macOS 的 `meowflix_ui` 与 `MeowFlix.app/Contents/MacOS/meowflix_ui` 以 0644 进 tar.gz 和 .pkg，macOS framework 符号链接丢失；`SpawnUI` 报 EACCES，守护进程按 `internal/instance/instance.go:177-181` **静默回落浏览器**——等于界面没发布。.deb / .rpm 侥幸可用，只因 nfpm 强制 0755（`packaging/linux/nfpm.yaml:37-41`）
- 修复方向：flutter 任务先 `tar` 再上传，或下载后 `chmod +x` 并重建符号链接；发一次真实 tag 验证

**H2｜macOS 界面不是通用二进制**

- 位置：见第 2 节偏离 1
- 触发：Intel Mac 安装 `darwin/amd64` 包或 universal pkg
- 后果：界面无法启动，只剩浏览器回落；`installer-macos` 的注释与产物名 `darwin_universal` 均不成立
- 修复方向：`flutter build macos --release --target-platform=darwin-arm64,darwin-x64`；或改注释与产物名，明确只支持 Apple 芯片

**H3｜部分解压的 `ui-<tag>/` 会永久阻止自愈**

- 位置：`internal/update/shell.go:29`（`ShellInstalled` 只判断目录存在）、`:91`（`EnsureShell` 因此直接返回 nil）、`internal/daemon/shell.go:44`（`maybeHealShell` 只在找不到可执行文件时才调用）
- 触发：安装中途进程被杀、磁盘满、`copyTree` 中途失败而 `RemoveAll` 也失败，留下残缺目录
- 后果：自愈永远不再触发，用户只能手工删目录；`update_test.go:270` 的「第二次调用是 no-op」把这个行为固化成了预期
- 修复方向：`ShellInstalled` 改为校验目录里确实有 shell 可执行文件；或 `installShellDir` 先写临时目录再 rename

**H4｜`PruneShellDirs` 无条件删除可执行文件旁边所有 `ui-*` 目录**

- 位置：`internal/update/shell.go:51-70`，每次守护进程启动都跑（`internal/daemon/daemon.go:267`）
- 触发：用户把 `meowflix.exe` 解压在还有 `ui-assets`、`ui-old` 之类目录的文件夹里（解压到下载目录或工具目录很常见）
- 后果：这些目录被 `os.RemoveAll` 静默递归删除，不可恢复
- 修复方向：删除前确认目录里含 shell 可执行文件或 marker 文件

**H5｜搜索只能搜到电影，剧集与分集永远搜不到**

- 位置：`app/lib/features/search/search_page.dart:17-25`（`items(ItemQuery(search: q, limit: 60))`）→ `app/lib/core/source/local_source.dart:29-38`（`apiQuery` 在 kind 为空时不带 kind 参数）→ `internal/ui/local.go:566-570`（缺省 `kind = scrape.KindMovie`）
- 触发：任何搜索。旧网页走 `/api/local/search?q=`，该 handler 同时查 movie / series / episode（`internal/ui/local.go:733-745`）
- 后果：相对旧界面是功能回退。同一根因让 `/genre/:name`（`grid_controller.dart:19`）也只剩电影
- 修复方向：给 `MediaSource` 加 `search()`，`LocalSource` 改打 `/api/local/search`；`ItemQuery.toQuery()` 里的 `q` 映射已写好但无人使用

**H6｜`library` 事件触发的网格刷新在有请求在途时完全失效**

- 位置：`app/lib/features/browse/grid_controller.dart:113-116`（`refresh()` 开头 `if (_busy) return;`）
- 触发：扫描结束或入库时用户正在滚动
- 后果：在途的 `loadMore()` 用刷新前捕获的 `current` 覆盖 state，网格永远停在旧数据，下一页 offset 也按旧长度算
- 修复方向：`refresh()` 置 pending 标志，在途请求结束后补跑一次；或给响应加序号丢弃过期结果

### 3.2 中

**M1｜`copyTree` 在 `WalkDir` 回调里 `defer in.Close()`**，句柄到函数结束才释放（`internal/update/shell.go:338-380`）。macOS bundle 有几百个文件，Linux 默认 ulimit 1024 下可能中途 "too many open files"；失败后 `installShellDir` 删掉 dst，又落回 H3 的状态。

**M2｜发版闸门不含 `flutter analyze` / `flutter test`** — 打 tag 只触发 `release.yml`（`:5-8`），其 flutter 任务只 build（`:37-100`）；`ci.yml` 只在 push 到 main 和 PR 时跑（`:5-8`）。Dart 分析错误和单测失败照样能发版。

**M3｜Linux 包未声明 GTK 依赖** — `packaging/linux/nfpm.yaml` 没有 `depends` / `overrides`，06 文档 6.4 明确要求声明。最小系统装完 .deb / .rpm 后界面缺 libgtk-3 起不来，静默回落浏览器。

**M4｜界面重连不校验 `api_level`** — 见第 2 节偏离 2。

**M5｜Unix 上守护进程退出后界面不会退出** — 见第 2 节偏离 3。

**M6｜`library` 事件的 revision / ids 两端未对齐** — 见第 2 节偏离 4。

**M7｜合集不存在时显示「加载失败」而不是「条目不存在」** — `app/lib/features/collections/collection_page.dart:96-115`：Go 对不存在的 id 返 404（`internal/ui/local.go:437-444`），dio 抛异常走 error 分支，`collection == null → detail.notFound` 永远不执行。修复方向：`LocalSource.collection` 把 404 映射成 null。

**M8｜`scrape` / `trakt` / `config` 三个事件分支没有消费者** — `providers.dart:159-171`：`scrapeStatusProvider`、`traktStatusProvider` 只写不读，`configProvider` 只有 `invalidate`、没有任何 `watch`（设置页只显示 `status.raw['config_path']`）。后果：每次 `config` / `resync` 事件都白发一次 `GET /api/config`，而 Go 端 `config` 事件本身已带完整文档（`events.go:164`），Dart 丢弃后重新拉取。

**M9｜播放条把播放控制的错误全部吞掉** — `app/lib/features/shell/now_playing_bar.dart:23-30` 的 `on Object {}`；本地无播放时守护进程返回 "nothing is playing locally"（`internal/app/app.go:169-171`），本地库未启用时 503。点暂停 / 停止无反应也无提示，与「错误按 code 分支」不符。

**M10｜本地播放的 `paused` 是本地乐观值，不与播放器对账** — `internal/app/app.go` 的 `LocalPlaystate` 直接改 `sess.paused`。用户用播放器自身快捷键暂停后，下一次 PlayPause 会发反方向的命令，`now_playing` 里的 `Paused` 也一直是错的。

**M11｜`int.tryParse(id)` 与 `fromJson` 的 id 回退自相矛盾** — `local_source.dart:110/124/139` 用 `int.tryParse`，而 `:150-152` 的 `fromJson` 在无数字 id 时回退到字符串 `series_key`；解析失败时请求体里是 `'id': null`，守护进程返 400。当前本地源 id 恒为数字，属潜伏问题，但 `MediaSource` 抽象本就是为字符串 id 的 Emby 源准备的。

### 3.3 低

- **L1** `publishLibrary` / `publishNowPlaying` / `publishConfig` 在无订阅者时直接返回，`libraryRev` 因此不递增（`internal/daemon/daemon.go:760-771`）。当前无害，但 revision 语义变成「有订阅者才推进」，客户端一旦真的用 revision 做丢弃判断就会踩坑。
- **L2** `config` 事件两种形状：快照发完整 `configDoc`（含 TMDB key、Emby 令牌），`publishConfig` 发空 map（`events.go:158` vs `daemon.go:787`）；而且每次连接 / 重同步都会读盘解析配置文件并算 revision。
- **L3** SSE handler 写阻塞没有超时（`internal/ui/events.go:171-232`）：客户端不读时 `Fprintf` 一直阻塞，Server 只设了 `ReadHeaderTimeout`（`internal/ui/server.go:251`），连接断开也收不到 `r.Context().Done()`。既有问题，但 resync 让写入更频繁，卡住的 goroutine 会一直占着订阅。修复方向：每帧前 `http.NewResponseController(w).SetWriteDeadline`。
- **L4** 切换文件版本时选项区整块闪没 — `detail_page.dart:570`：`_path` 变化 → `mediaInfoProvider` 换 key → autoDispose → `info == null` → `SizedBox.shrink()`；`_MediaOptions` 也没有 `didUpdateWidget`，`_path` 可能带到新条目上。
- **L5** 乐观更新后服务端值不一致不会自动纠正 — `detail_page.dart:96-106` 只在 `!_flagBusy` 时采纳服务端值，toggle 结束后不再触发 `didUpdateWidget`，要等下一个 library 事件。
- **L6** 打包细节：
  - `packaging/windows/meowflix.nsi:145-152` 在 `FindFirst` / `FindNext` 枚举过程中 `RMDir /r`，可能提前终止枚举导致个别 `ui-<旧版本>` 残留（建议先收集名字再删）
  - `packaging/linux/nfpm.yaml:37-41` 对整棵树强制 0755，`icudtl.dat`、`flutter_assets/*.json` 等数据文件变成世界可执行
  - `packaging/macos/README-macOS.txt:24-30` 的卸载说明只删 `/usr/local/bin` 与 `/usr/local/share`，漏掉新增的 `/usr/local/lib/meowflix`
  - `release.yml:9-10` 顶层 `permissions: contents: write` 让 flutter 构建任务也持写令牌，而它只需读；`subosito/flutter-action@v2`（`:57`、`ci.yml:47`）未锁 SHA

## 4. 可维护性

- **目录命名规则写了两份**：`ShellDirName` 与 `validShellVersion` 同时存在于 `internal/update/shell.go:26,383` 和 `internal/instance/uilauncher.go:20,26`。规则一改必须同步两处，没有类型或测试把它们绑在一起——这正是 H3、H4 的土壤。
- **`_Message` 空态组件已复制 5 份**（本次新增 `collection_page.dart:188`、`search_page.dart:221`），应提到 `core/widgets/`。
- **能力位没走 `MediaSource`**（第 2 节偏离 5）：`LocalSource.caps` 是死代码。
- **后端字段名直穿 UI**：`nowPlayingProvider` / `scrapeStatusProvider` / `traktStatusProvider` 都是 `Map<String, dynamic>?`（`providers.dart:197-211`），`now_playing_bar.dart:37-40` 直接读 `title/position/duration/paused`，字段变了不会报错，只会渲染错。
- **`detail_page.dart` 634 行单文件**：8 个私有 widget + 17 条音频语言硬编码表（`:711-729`，未进 i18n，且混入日 / 韩 / 印地 / 泰 / 阿语）+ 章节时钟格式化；`home_page.dart` 445 行同理。字面量颜色绕过 `context.tokens`（`:364`、`:470`、`:836`）。
- **注释与实现不符**：`grid_controller.dart:66-68` 称「只保留可见单元格」，实际 5000 条 `MediaItem` 全量驻留内存，且 `browseGridProvider` 非 autoDispose，离开页面不释放。
- **07 文档仍是 append 式日志**，已 600+ 行；10 文档建议的「每批次一节 + 顶部索引」尚未落实。

## 5. 建议修复顺序

**P0｜发布链路与数据安全（必须先做，否则发出去的东西是坏的）**

1. H1 产物可执行位与符号链接
2. H2 macOS 通用二进制（或改注释与产物名）
3. H3 残缺目录自愈
4. H4 `ui-*` 误删

完成标志：打一次真实 tag，在 Linux 与 macOS 上解压安装包后，守护进程能自己拉起界面（不是回落浏览器）；删掉一半 `ui-<tag>/` 内容后守护进程能自愈；可执行文件旁边放一个无关的 `ui-xxx` 目录不会被删。

**P1｜功能回退与闸门**

5. H5 搜索只搜电影（含 `/genre/:name`）
6. H6 滚动中刷新失效
7. M2 发版闸门加 `flutter analyze` / `flutter test`
8. M3 Linux 包声明 GTK 依赖

**P2｜契约对齐**

9. M4 重连校验 `api_level`；M5 Unix 孤儿界面退出
10. M6 `library` revision / ids 两端对齐；M8 `config` 事件负载与 `invalidate` 的重复拉取
11. M1 `copyTree` 句柄；M7 合集 404；M9 播放条错误；M10 `paused` 对账；M11 id 解析

**P3｜可维护性**

12. `ShellDirName` / `validShellVersion` 收敛到一处并加测试
13. `_Message` 提到 `core/widgets/`；`sourceCapsProvider` 改读 `MediaSource.caps`
14. `now_playing` / `scrape` / `trakt` 换成模型 + 解析测试
15. `detail_page.dart` 拆分；音频语言表移出 widget；`grid_controller` 注释与 autoDispose
16. 07 文档按批次分节

## 6. 未验证与需要实测的项

- **无本地守护进程实例**：事件流重连、`resync` 快照、`library` 原地刷新、播放条实时进度均未做端到端验证，相关结论是对照 Go 契约的静态推演。
- **macOS / Linux 分支未编译验证**：`WindowShell` 的两个实现、字体回退链、单窗口行为。
- **H1 的权限行为建议用一次真实 tag 验证**：本轮依据是 `upload-artifact` 的官方说明与 workflow 路径核对，没有实际发版产物可查。
- **阶段 0 剩余判据**：中文字体逐字目视、macOS / Linux PoC 构建与启动、Windows ARM64 可行性（07:606-610、635）。
