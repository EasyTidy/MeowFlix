# MeowFlix 代码审查报告

- 审查日期：2026-12-08
- 审查版本：`main` @ `6521955`
- 结论：发现 1 个严重、11 个高、30 个中、34 个低级别问题。最需要先处理的是**扫描会删库**（C1）和**重扫会丢手动识别**（H1）；"改完 A，B 又坏"的主因是**没有任何自动化把关**加上**前端全局状态耦合**（见第 2 节）。

## 1. 审查方法与可信度

做了什么：

- 通读了除 `internal/webview2/`（第三方 fork）之外的全部 Go 源码和 `internal/ui/web/` 下的全部 JS。
- 跑了 `go build ./...`、`go vet ./...`、`go test ./...`。
- 对可疑点在系统临时目录的仓库副本里写一次性测试复现（副本已删除，仓库未改动）。

基线结果：

| 检查 | 结果 |
|---|---|
| `go build ./...` | 通过 |
| `go vet ./...` | 4 条 `unsafe.Pointer` 警告（见 L34） |
| `go test ./...` | `pkg/playback` 的 `TestNoAutoNextWhenStoppedEarly` 偶发失败，其余通过 |
| 测试覆盖 | 28 个包里 12 个没有测试文件；前端没有任何测试 |

每条缺陷标了可信度：

- **已复现**：用一次性测试跑出了错误结果。
- **已走查**：逐行读通了触发路径，但没有实际运行。
- **待验证**：依赖外部软件的行为（真实的 Jellyfin、MPC-HC 等），需要你在真实环境确认。

没有做的事：

- 没跑竞态检测器（本机没有 C 编译器，`-race` 无法启用）。
- 没有在浏览器或 WebView2 里实际操作界面，前端结论全部是"已走查"。
- 没有连接真实的 Emby/Jellyfin 服务器和播放器。
- 没有在 Linux/macOS 上运行。
- 没审 CSS 的视觉正确性、安装脚本、文档。

## 2. 为什么"改完 A，B 又坏"

这不是某一个 bug，而是六个结构性原因叠加。

### 2.1 没有任何自动化把关

- 仓库只有 [release.yml](.github/workflows/release.yml)，只在打 tag 时触发，且**不跑测试、不跑 vet、不跑 lint**。
- [.golangci.yml](.golangci.yml) 存在，但没有任何脚本或工作流调用它。
- 217 个提交里有 76 个是 `fix`，其中只有 5 个同时改了测试文件。也就是说绝大多数修复没有留下回归测试，同一个问题可以再坏一次。
- 测试套件本身不稳定（见 T1），偶发失败会让人习惯性忽略红灯。

### 2.2 前端靠全局状态拼起来

- 217 个提交里 142 个动了 `internal/ui/web/`，54 个是 `fix(ui)`。`library.css` 被改了 97 次。
- 页面外观由 `<body>` 上的 11 个状态类组合决定（`nav-side`、`app-window`、`local-home`、`detail-art`、`no-top-fade` 等）。`nav-side` 在 CSS 选择器里出现 135 次，最长的选择器是 `body.app-window.nav-side:not(.local-home):not(.detail-art):not(.detail-light)`。改任何一条规则都要人工回归多种组合，[web/README.md](internal/ui/web/README.md) 自己也写了"同时检查四种组合"。
- 这些状态类由 4 个 JS 文件在异步流程的不同时刻各自增删，没有统一的入口。
- 明暗主题有 5 个状态来源（见 M28）。
- 路由没有竞态保护（见 H11）。

### 2.3 同一段逻辑有多份拷贝

改了一份、漏了另一份，就是"B 又坏"。已经确认发生过漂移的：

| 逻辑 | 份数 | 已造成的问题 |
|---|---|---|
| "把 TMDB 匹配结果写进条目" | 4（引擎、守护进程、FFI、回填） | FFI 那份漏字段（M6） |
| 构建参数 | 2（`build.sh`、`release.yml`） | 发布包没带 `-H=windowsgui`（M15） |
| 图片代理"先读完再写" | 2 | 修了本地图片，没修 Emby 图片（L1） |
| "哪些配置变更需要重启会话" | 3（`coreEqual`、`applyShell`、`sanitizeShell`） | 改外观设置会杀掉播放（M13） |
| 路径前缀匹配 | 5（`pkg/resolver` 内） | 全部不在路径边界上匹配（M20） |
| 刮削设置解析 | 3（守护进程、CLI、FFI） | 布尔值解析规则不一致 |
| 条目列清单 | 4 条 SQL + 2 个 Scan | `Continue` 查询已经漏了 `people` |
| 续播判定 `pos < dur*0.95` | 6 处 | — |
| 播放器 handle/Wait 样板 | 5 个播放器 | Stop 的语义各不相同（M21） |
| 详情页渲染 | 2（`viewLocalItem`、`viewItem`） | 复制粘贴留下恒为假的条件（L33） |

### 2.4 同一份数据有两个来源

- Emby 服务器：YAML 的 `server` 节，和 SQLite 的 `emby_servers` 表 + "默认 ID" + 运行时"当前 ID"。
- 刮削设置与媒体库：YAML 的 `scrape.*`，和 SQLite 的 settings/libraries 表。
- 配置文件有三个写入方（表单整份 PUT、YAML 原文 PUT、激活服务器时由内存配置回写），没有版本校验，后写的覆盖先写的（M16、M30）。

### 2.5 数据行的身份就是文件名解析结果

条目的唯一键是 `m:<规范化标题>:<年份>` / `s:<规范化目录名>`。**任何解析修复都会改变键**，下一次扫描就把旧行删掉重建，收藏、观看进度、手动识别一起丢。所以解析类问题（H2、H3、M1、M2、M11）不能直接修，必须先解决 C1/H1/M3。

### 2.6 契约只存在于作者脑子里

- 播放器接口没写明"Stop 之后进程必须退出"，而切集逻辑依赖它。
- 列表接口返回 `null` 还是 `[]` 取决于每个 handler 用 `var out` 还是 `make`，JS 只防了一部分（M25）。
- `ui.Backend` 的测试替身返回全零值，handler 几乎没有被测到。

## 3. 缺陷清单

### 3.1 严重

#### C1 取消扫描或媒体目录离线，会清空整个媒体库（已复现）

- 位置：[scan.go:73-79](pkg/scrape/scan.go#L73-L79)、[engine.go:77-100](pkg/scrape/engine.go#L77-L100)、[store.go:502-534](pkg/scrape/store.go#L502-L534)
- 现象：`ScanWithProgress` 从不返回错误。根目录打不开时返回空结果；被取消时返回不完整结果。`Engine.Run` 随后直接调用 `ReplaceItems`，把"不在本次结果里"的行全部删除，`play_history` 随外键级联删除。
- 触发方式：扫描阶段点"取消"；扫描中退出程序；NAS 或移动硬盘离线时扫描。
- 复现结果：3 部电影的库，取消后条目 0、观看记录 0；根目录改名后条目 0，且运行状态显示"done"。
- 修复：
  1. 根目录不可读、任一子目录读取失败、或 `ctx` 已取消时，让扫描返回"未完成"标记。
  2. 未完成时只做 upsert，绝不执行删除。
  3. 结果为空而库里原本有数据时，拒绝删除并报错。

### 3.2 高

#### H1 每次重新扫描都重置元数据，手动识别全部丢失（已复现）

- 位置：[engine.go:98](pkg/scrape/engine.go#L98)、[store.go:455-463](pkg/scrape/store.go#L455-L463)
- 现象：扫描生成全新的条目（未匹配、无海报），upsert 无条件覆盖所有列，没有任何地方先读旧行。
- 后果：手动识别的条目重扫后变回自动匹配结果或"匹配失败"；TMDB 不通时原本已匹配的条目全部清空；匹配进行中整个库的海报消失。
- 修复：首次发布前按 key 读出旧行，带上匹配字段；`manual` 状态的条目跳过自动匹配；只有新匹配成功才覆盖元数据。

#### H2 目录名里有点号会被截断（已复现）

- 位置：[parse.go:83](pkg/scrape/parse.go#L83)
- 现象：`ParseName` 对目录名也调用 `filepath.Ext`。`Mr. Robot (2015)` 得到标题 `Mr`；`Guardians of the Galaxy Vol. 2 (2017)` 丢掉年份；`Heat.1995` 丢掉年份。
- 修复：只在后缀是已知视频扩展名时才去除。注意 2.5 节：先修 C1/H1 再修这条。

#### H3 同一目录下散放的剧集被合并成一部剧，冲突的集被丢弃（已复现）

- 位置：[scan.go:361-395](pkg/scrape/scan.go#L361-L395)
- 现象：剧名永远取目录名。`Downloads/Show.A.S01E01.mkv` 和 `Downloads/Show.B.S01E01.mkv` 变成一部叫"Downloads"的剧，其中一个 S01E01 消失。
- 修复：文件名能解析出标题且与目录名不同时，用文件名的标题。

#### H4 FFI 动态库启动必定死锁（已走查，本机无法编译 cgo）

- 位置：[meowflix.go:132-157](api/ffi/meowflix.go#L132-L157)、[meowflix.go:87-88](api/ffi/meowflix.go#L87-L88)
- 现象：`MeowflixStart` 持有 `mu` 时调用 `emit`，`emit` → `emitRaw` 再次对同一把锁加锁。Go 的互斥锁不可重入，调用永不返回。
- 修复：释放 `mu` 之后再 `emit`。给 FFI 的 CI 任务加一个 cgo 冒烟测试。

#### H5 自动更新的完整性完全取决于镜像（已走查）

- 位置：[install.go:50-60](internal/update/install.go#L50-L60)、[update.go:6-8](internal/update/update.go#L6-L8)
- 现象：`SHA256SUMS.txt` 和安装包走同一个镜像，没有签名。镜像被攻破，或 `update.mirror` / `update.api_base` 配成 `http://` 时被中间人攻击，都能同时替换两者。包注释里"镜像无法替换二进制"不成立。开启 `auto_install` 且以服务运行时，等于无人值守地以 SYSTEM 执行。
- 修复：CI 里对校验和文件签名（ed25519/minisign），程序内嵌公钥验证；校验时拒绝 `http://` 的镜像和 API 地址。

#### H6 Windows 服务以 LocalSystem 运行，但程序和配置都在用户可写目录（已走查）

- 位置：[service_windows.go:37-42](internal/install/service_windows.go#L37-L42)、[meowflix.nsi:18,51](packaging/windows/meowflix.nsi#L18)
- 现象：安装器装到 `%LOCALAPPDATA%`，配置文件在 exe 旁边；"安装服务"把这个 exe 注册为 SYSTEM 自启服务。该用户下任何未提权进程都可以通过替换 exe 或修改 `players.exe.*` 拿到 SYSTEM 权限。
- 修复：服务改用低权限账户或安装者本人的账户运行；或者改成"登录时计划任务"，同样能做到无托盘后台运行。

#### H7 WebSocket 连接不遵守"跳过证书校验"，并把访问令牌写进日志（已复现）

- 位置：[websocket.go:110-112](pkg/mediaserver/emby/websocket.go#L110-L112)、[websocket.go:90](pkg/mediaserver/emby/websocket.go#L90)
- 现象：`websocket.Dial` 没传 HTTP 客户端，用的是默认客户端。三个后果：
  1. 自签名证书 + `skip_tls_verify: true` 时登录成功，但 WebSocket 永远连不上，设备无法作为投放目标。
  2. 拨号失败时，带 `api_key=<令牌>` 的完整 URL 以 WARN 级别写进日志，每次重连写一次。
  3. 没有超时，服务器接受连接但不应答时永久挂起。
- 修复：`DialOptions` 里传 `HTTPClient: s.client.http`；记录日志前去掉 `api_key=`。[session.go:68](pkg/playback/session.go#L68) 记录的流地址同样带令牌。

#### H8 并发的两次播放请求会留下两个播放器，其中一个失控（已复现）

- 位置：[controller.go:100-127](pkg/playback/controller.go#L100-L127)
- 现象：`startPlay` 先 `stopCurrent()`，后设置 `c.current`，中间没有持锁。页面的播放请求和投屏命令来自不同 goroutine。复现中两次重叠的 Play 产生 2 个播放器，Stop 之后仍有 1 个在运行，并持续向 Emby 上报进度。
- 修复：用一把专用互斥锁包住"停旧 + 装新"整段。

#### H9 停止播放时向 Emby 上报的位置是 0（上报为 0 已复现；Emby 是否因此重置续播点待验证）

- 位置：[session.go:144-149](pkg/playback/session.go#L144-L149)、[potplayer.go:78-98](pkg/player/potplayer/potplayer.go#L78-L98)
- 现象：
  1. 遥控停止或被新播放替换时，上报的是上一次定时器记录的位置；开播 5 秒内停止就是 0，即使是从 30:00 续播的。
  2. PotPlayer、通用播放器、没开 Web 界面的 MPC 拿不到进度，每次结束都上报 0，队列也永远不会自动播下一集。
- 修复：用起播位置初始化 `lastPos`；`ctx.Done` 分支里补取一次最终进度；从未取到位置时上报起播位置。

#### H10 首次运行时 Emby 服务器接口直接 panic，添加第一个服务器会半失败（已复现）

- 位置：[emby_servers.go:42](internal/daemon/emby_servers.go#L42)、[emby_servers.go:243](internal/daemon/emby_servers.go#L243)
- 现象：没有配置文件或配置校验失败时（默认配置就是 `server.enabled: true` 且无地址），`d.cfg` 为 nil 但设置页已可用。
  - `GET /api/emby/servers` 解引用空指针，连接被直接断开，页面显示空列表。
  - 添加第一个服务器：数据库已插入，随后返回"配置尚未加载"。重试会插入重复行，且都不会成为默认服务器。
- 修复：对 `d.cfg` 判空，并改用 `atomic.Pointer` 发布（HTTP goroutine 目前在无同步地读它）；首个服务器的路径先写配置再插入；给 UI 加一个 recover 中间件，把 panic 变成 500 JSON。

#### H11 前端路由没有竞态保护，慢的页面会覆盖后打开的页面（已走查）

- 位置：[library-router.js:51-115](internal/ui/web/library-router.js#L51-L115)
- 现象：`route()` 是异步的，各视图在 `await` 之后直接 `lib.replaceChildren(...)` 并修改 `<body>` 状态类，不检查自己是否还是当前路由。
  - 首页加载慢时（见 M27）点"电影"：电影页先渲染出来，随后被迟到的首页内容整页覆盖，地址栏仍是 `#/movies`。
  - 详情页预加载图片（最长 700ms）期间点返回：列表页被加上 `detail-art` 类，样式错乱。
- 修复：给每次路由一个序号，视图在每个 `await` 之后检查是否过期（代码见 4.3）。

### 3.3 中

**刮削与本地库**

| # | 问题 | 位置 | 可信度 | 修复 |
|---|---|---|---|---|
| M1 | 假名、韩文、西里尔字母的标题规范化后为空串：同年份的片子互相合并成"多版本"，且永远无法自动匹配 | [parse.go:476-485](pkg/scrape/parse.go#L476-L485) | 已复现 | `NormKey` 保留所有 Unicode 字母和数字 |
| M2 | 没有季号的剧集（`第05集`、`EP05`）存为第 0 季，并被套上 TMDB"特别篇"的标题。这是国产单季剧的常见命名 | [parse.go:98-106](pkg/scrape/parse.go#L98-L106) | 已复现 | 有集号无季号时默认第 1 季 |
| M3 | 被 TMDB 去重合并的条目每次重扫都换行 ID，收藏和观看进度丢失 | [engine.go:155-173](pkg/scrape/engine.go#L155-L173) | 已复现 | 匹配前的那次发布不删旧行，去重后只删一次 |
| M4 | TMDB API Key 泄露：网络错误信息带完整 URL（含 `api_key=`），被原样显示在识别弹窗、写进数据库的运行记录、经 FFI 返回 | [tmdb.go:357-363](pkg/scrape/tmdb.go#L357-L363) | 已复现 | 在 `TMDB.get` 里去掉错误中的查询串 |
| M5 | 名字带 `&` 的类型（`Sci-Fi & Fantasy` 等）筛选结果为空：存储时 `&` 被 `json.Marshal` 转义成 `\u0026`（6 个字符），查询用 LIKE 匹配原文 | [store.go:588-591](pkg/scrape/store.go#L588-L591) | 已复现 | 编码时 `SetEscapeHTML(false)`，或用 `json_each` 查询 |
| M6 | 通过 FFI 手动匹配会把年份、Logo、演职员、合集清空，并标记"合集已检查"导致回填永不修复 | [ffi/scrape.go:484-505](api/ffi/scrape.go#L484-L505) | 已走查 | 把"应用 TMDB 详情"收敛成 `pkg/scrape` 里的一个函数 |
| M7 | 删除最后一个启用的媒体库后，它立即被重新创建（新 ID、同路径、无条目） | [library.go:119-130](internal/daemon/library.go#L119-L130) | 已复现 | 只从配置导入一次，在 settings 表里记"已导入"标志 |
| M8 | `mergeScrapeSettings` 原地改写配置切片：YAML 里的 roots 与数据库不完全一致时，每次保存设置都会关闭并重开 SQLite（正在跑的扫描拿到已关闭的句柄），并重启投屏会话 | [library.go:108-113](internal/daemon/library.go#L108-L113) | 已复现 | 新建切片；仅当数据库路径或开关变化时才重开 |
| M9 | 在页面上清空 TMDB API 地址、图片地址或语言不生效，旧的镜像地址继续使用 | [library.go:69-77](internal/daemon/library.go#L69-L77) | 已复现 | 以 YAML 为基底重新合并，空值表示恢复默认 |
| M10 | 剧集的归属查询不带 `library_id`：同一部剧在两个库里时，"继续观看"出现重复行，剧集列表混入另一个库的集 | [store.go:887-891](pkg/scrape/store.go#L887-L891) | 已复现 | 查询和 JOIN 加上 `library_id` |
| M11 | 文件名解析误判，见下方列表 | [parse.go:22-57](pkg/scrape/parse.go#L22-L57) | 已复现 | 见下 |
| M12 | 导出：手工编辑过的 NFO 每次扫描被覆盖；手动重新识别后海报文件不更新；蓝光原盘的 NFO 和海报被写进 `BDMV/STREAM/` 里 | [export.go:172-193](pkg/scrape/export.go#L172-L193) | 已复现 | 只覆盖带 MeowFlix 标记的 NFO；手动匹配时传 `Overwrite: true`；原盘导出到影片目录 |

M11 的具体误判（全部已复现）：

- `WALL-E.2008.1080p.BluRay.x264.mkv` 被识别为剧集"WALL"的第 2008 集。
- `Star.Wars.Episode.3.Revenge.of.the.Sith.2005` 被识别为剧集第 3 集。
- `Trailer.Park.Boys.S01E01.mkv` 因为文件名含"trailer"被整部跳过。
- 标题里恰好是发布标签的词被删除：`Uncut.Gems.2019` → "Gems"，`The.Darjeeling.Limited.2007` → "The Darjeeling"。
- `亡命之徒S01E05.mkv` 标题变成"亡命之"，少了最后一个字。
- `Movie.Name.2019.1920x1080.x264` 年份被识别为 1920。
- `Blade.Runner.2049.2160p`（文件名里没有上映年份）年份被识别为 2049。

**守护进程、配置、更新**

| # | 问题 | 位置 | 可信度 | 修复 |
|---|---|---|---|---|
| M13 | 本地库播放不算"播放中"：`App.Playing()` 只看投屏控制器，而 `coreEqual` 把 `scrape`/`library` 算作核心配置。结果是播放本地影片时在设置页改一个外观选项，播放器被杀掉；待安装的更新也会直接重启 | [app.go:183-186](internal/app/app.go#L183-L186)、[daemon.go:414-421](internal/daemon/daemon.go#L414-L421) | 已复现 | `Playing()` 把本地会话算进去；`coreEqual` 剔除 Scrape 和 Library |
| M14 | 单实例检查是"先查后写"且无锁：开机自启和快捷方式同时启动时两个进程都通过检查，后者绑定端口失败但继续运行，变成两个守护进程共用一个设备 ID | [daemon.go:255-275](internal/daemon/daemon.go#L255-L275) | 已走查 | 进程启动第一步就持有操作系统级的锁（Windows 命名互斥量，其他平台 flock） |
| M15 | 发布工作流构建的是控制台程序：`-H=windowsgui` 只加在了 `build.sh` 里，`release.yml` 没有，"双击不弹控制台"的修复实际没有随发布包生效 | [release.yml:48-50](.github/workflows/release.yml#L48-L50)、[build.sh:35](scripts/build.sh#L35) | 已走查 | `release.yml` 直接调用 `build.sh` |
| M16 | 激活已保存的服务器时，把仅存在于环境变量里的密钥写进了 YAML 文件；同时会用内存里的配置覆盖文件中尚未生效的修改 | [emby_servers.go:195-210](internal/daemon/emby_servers.go#L195-L210) | 已复现 | 重新读文件（不套用环境变量），只改 `server` 节再保存 |
| M17 | 更新后自动重启只在 Windows 上正确：Linux 上替换后 `os.Executable()` 指向已删除的 `.old` 文件，重启失败退出，只是碰巧被 systemd 的 `Restart=on-failure` 救回；从 `.deb` 安装到 `/usr/bin` 时目录不可写，开启自动安装会每个周期下载一次再失败 | [main.go:236-251](cmd/meowflix/main.go#L236-L251) | 已走查 | 启动时解析一次 exe 路径并复用；exe 目录不可写时标记为不可安装 |

**播放链路**

| # | 问题 | 位置 | 可信度 | 修复 |
|---|---|---|---|---|
| M18 | 没有播放器在运行时按"下一集/上一集"，这次操作不会生效但会被记住，等下一个条目因任何原因结束时才触发（例如看到 10% 关掉播放器，却自动跳到了下一集） | [session.go:268-276](pkg/playback/session.go#L268-L276) | 已复现 | 条目开始时清掉 `stepDelta`；没有活动播放器时忽略 |
| M19 | 令牌失效（设备被移除、改了密码）后每 30 秒重试一次、永不重新登录，而状态一直显示"已连接" | [websocket.go:74-101](pkg/mediaserver/emby/websocket.go#L74-L101) | 已走查 | 遇到 401/403 让 `Run` 返回错误，触发重新认证 |
| M20 | 路径映射不在路径边界上匹配：映射 `/mnt/disk1` 会吃掉 `/mnt/disk10/...`，并且仍按"本地直读"处理、不回退到 HTTP；源前缀带不带结尾斜杠结果不同；大小写不一致时静默退回 HTTP 串流 | [pathmap.go:22](pkg/resolver/pathmap.go#L22) | 已复现 | 写一个共用的 `matchPrefix`：统一分隔符，要求前缀之后是分隔符或结尾，优先最长匹配 |
| M21 | MPC-HC 的下一集/上一集和自动连播会卡住：Stop 只停止播放不退出进程，而切集逻辑依赖进程退出 | [mpc.go:77](pkg/player/mpc/mpc.go#L77) | 待验证 | 启动参数加 `/close`，Stop 改为让进程退出 |
| M22 | Jellyfin 下 KeepAlive 可能形成乒乓循环：客户端对收到的每个 KeepAlive 都回一个 | [websocket.go:145-148](pkg/mediaserver/emby/websocket.go#L145-L148) | 待验证 | 收到 ForceKeepAlive 后改为定时发送，忽略收到的 KeepAlive |

**设置页与资源库服务端**

| # | 问题 | 位置 | 可信度 | 修复 |
|---|---|---|---|---|
| M23 | 首页轮播每个进程只抽取一次，抽到空也会缓存：全新安装后添加并扫描媒体库，首页有货架但没有轮播，直到重启 | [local.go:183-192](internal/ui/local.go#L183-L192) | 已复现 | 只缓存非空结果；扫描结束、删库、手动识别时失效 |
| M24 | "最近添加"和"我的收藏"实际按名称排序：合并电影和剧集后的排序函数没有处理"按更新时间"，退回到按名称，再截取前 18 个 | [local.go:347-362](internal/ui/local.go#L347-L362) | 已复现 | 转换前按 `UpdatedAt` 归并排序 |
| M25 | `GET /api/scrape/items` 无结果时返回 `"items": null`，页面对它取 `.length` 抛异常，列表停留在上一次的内容而不是显示"没有符合条件的条目" | [scrape.go:135-146](internal/ui/scrape.go#L135-L146)、[app.js:974](internal/ui/web/app.js#L974) | 已复现（Go 侧） | 所有列表接口都返回非 nil 切片 |
| M26 | `ui.listen` 设为 `[::1]:端口` 后设置页无法打开：校验允许 `::1`，但生成链接时被改写成 `127.0.0.1`，而那个地址没有监听，于是也无法进设置页改回来 | [server.go:227-233](internal/ui/server.go#L227-L233) | 已复现 | 用实际监听地址生成 URL |

**前端**

| # | 问题 | 位置 | 可信度 | 修复 |
|---|---|---|---|---|
| M27 | 默认外观（跟随）下，首页要等全部 10 张轮播背景图加载完才开始渲染，没有超时；图片源慢时首页长时间停在"正在加载"。这也让 `8eb746f`"只预热当前和下一张"的优化失效 | [library-home.js:246-248](internal/ui/web/library-home.js#L246-L248) | 已走查 | 先渲染，取色异步完成后再更新；只为当前和下一张取色 |
| M28 | 明暗主题有 5 个状态来源，互相覆盖，见下方说明 | [library-core.js:27-44](internal/ui/web/library-core.js#L27-L44) | 已走查 | 见 4.3 |
| M29 | 从卡片菜单"识别"或"刷新元数据"成功后没有任何反馈：成功提示写到了隐藏的设置页里；页面只在"电影/剧集 + 最新添加排序"下才会刷新，首页、类型页、搜索页、合集页都保持旧内容 | [app.js:1066-1071](internal/ui/web/app.js#L1066-L1071) | 已走查 | 成功后 toast，并对当前页重新 `route()` |
| M30 | 配置保存是"整份覆盖"且用的是页面缓存的旧副本：停在设置页时点导航位置切换按钮，再保存表单，导航位置被改回去。服务端同样没有版本校验，请求体缺少某一节时该节被清零（缺 `ui` 节会关闭设置页） | [app.js:437-449](internal/ui/web/app.js#L437-L449)、[app.js:252-257](internal/ui/web/app.js#L252-L257) | 已走查 | 改成按节 PATCH，或在 PUT 时带上文件版本号校验 |

M28 说明。五个来源是：配置 `ui.theme`、配置 `library.ambient`、localStorage 的 `meowflix-theme`、sessionStorage 的 `meowflix-home-scheme`、内存变量 `localAppearance` / `appliedLocalAppearance`。两个具体后果：

1. `library.ambient` 设为固定的明或暗时，进入任意资源库页面都会把它写成 localStorage 里的全局覆盖，设置页也跟着变，`ui.theme` 实际被忽略。
2. 设 `ambient: dark`、`ui.theme: light`：打开首页 → 全局变暗；保存设置表单 → 覆盖被清除，变亮；回到首页 → 因为 `appliedLocalAppearance` 缓存仍是 "dark"，`applyLocalAppearance` 直接返回，首页按深色模式渲染却套用浅色主题的变量。

### 3.4 低

| # | 问题 | 位置 | 可信度 |
|---|---|---|---|
| L1 | Emby 图片代理在上游中途断开时返回 200 和残缺图片，并标记缓存一周 | [library.go:240-251](internal/ui/library.go#L240-L251) | 已复现 |
| L2 | 媒体库的类型（自动/电影/剧集）只存不用，分类完全靠文件名；从页面扫描一个已停用的库会把它的类型重置为"自动" | [engine.go:56](pkg/scrape/engine.go#L56) | 已复现 |
| L3 | 超过 500 集的剧在详情页被静默截断 | [local.go:588](internal/ui/local.go#L588) | 已走查 |
| L4 | 未登录时可以用 `/icons/%2e%2e/app.js` 取到静态文件（取不到任何 API） | [server.go:300-307](internal/ui/server.go#L300-L307) | 已复现 |
| L5 | ffprobe 自动下载每个进程只尝试一次，失败后音轨选择一直不可用直到重启 | [ffprobe.go:80-101](internal/ui/ffprobe.go#L80-L101) | 已走查 |
| L6 | `ui.listen` 用 80 端口时所有请求被 Host 白名单拒绝 | [server.go:235-246](internal/ui/server.go#L235-L246) | 已复现 |
| L7 | 会话 Cookie 固定 12 小时不续期，窗口开得更久会被强制重新登录；Cookie 名带端口，改 `ui.listen` 会登出，与注释相反 | [server.go:345-352](internal/ui/server.go#L345-L352) | 已复现 |
| L8 | 从页面修改 `ui.listen` 或 `ui.enabled` 会卡住 3 秒（关闭旧服务器时等待的正是发起修改的这个请求） | [server.go:190-194](internal/ui/server.go#L190-L194) | 已走查 |
| L9 | 重扫后所有行的 `updated_at` 相同，"最近添加"的顺序没有意义（没有 `created_at` 列） | [store.go:463-467](pkg/scrape/store.go#L463-L467) | 已走查 |
| L10 | 演职员回填永不重试（空切片存成 `null`，查询找的是 `[]`）；Logo 和年份没有"已检查"标志，TMDB 上没有的每次启动都重查 | [store.go:977](pkg/scrape/store.go#L977) | 已复现 |
| L11 | TMDB 限速器不生效：8 个并发请求在 300ms 间隔下同时发出；第三次 429 之后仍然睡眠；`Retry-After` 没有上限 | [tmdb.go:397-412](pkg/scrape/tmdb.go#L397-L412) | 已复现 |
| L12 | 同一集的多个版本只保留一个，保留哪个取决于 8 个扫描协程的调度顺序，两次扫描结果可能不同 | [scan.go:384-395](pkg/scrape/scan.go#L384-L395) | 已复现 |
| L13 | 编辑默认或当前服务器只更新数据库，运行中的会话继续用旧凭据；激活服务器会连续重启两次 | [emby_servers.go:110-124](internal/daemon/emby_servers.go#L110-L124) | 已复现 |
| L14 | `log.mask_sensitive` 配置项没有任何代码读取，示例配置却说它会脱敏 | [config.go:266](internal/config/config.go#L266) | 已走查 |
| L15 | 日志文件只追加、不轮转 | [log.go:31-54](internal/daemon/log.go#L31-L54) | 已走查 |
| L16 | `ui.enabled: false` 时实例存活判断只看 PID，异常退出后 PID 被复用会报"已在运行"；同目录下两个配置文件互相阻塞 | [instance.go:91-108](internal/instance/instance.go#L91-L108) | 已走查 |
| L17 | 保存配置会丢掉列表项里的注释，行内列表被展开成多行 | [save.go:78-103](internal/config/save.go#L78-L103) | 已复现 |
| L18 | 从桌面快捷方式启动的守护进程，后台自动更新重启后会弹出设置窗口 | [main.go:241-244](cmd/meowflix/main.go#L241-L244) | 已走查 |
| L19 | 后台 goroutine 没有任何 `recover`，投屏会话、扫描、回填、托盘回调里的 panic 会带走整个进程 | [daemon.go:493](internal/daemon/daemon.go#L493) | 已走查 |
| L20 | 版本比较：第四段是 MMDD，跨年的同版本重建永远不会被提示；纯数字的短提交哈希被当成正式版本 | [version.go:22-49](internal/update/version.go#L22-L49) | 已复现 |
| L21 | `server.type: plex` 能通过校验但无法运行，每 15 秒报一次错 | [config.go:394](internal/config/config.go#L394) | 已走查 |
| L22 | Linux/macOS 上存有密码和密钥的数据库文件没有收紧权限 | [store.go:225](pkg/scrape/store.go#L225) | 待验证 |
| L23 | 服务器头像缓存在编辑、激活、删除时不失效；失败不缓存，每次请求都完整登录一次 | [emby_servers.go:259-265](internal/daemon/emby_servers.go#L259-L265) | 已走查 |
| L24 | 在队列第一项按"上一集"会结束整个播放 | [session.go:41-50](pkg/playback/session.go#L41-L50) | 已复现 |
| L25 | "加入队列"（PlayNext/PlayLast）会直接替换当前播放 | [controller.go:84-87](pkg/playback/controller.go#L84-L87) | 已复现 |
| L26 | 上报给 Emby 的字幕轨序号是 mpv 的序号而不是 Emby 的流索引，音轨恒为 0，暂停状态从不上报 | [session.go:197-208](pkg/playback/session.go#L197-L208) | 已走查 |
| L27 | 播放器窗口标题和"正在播放"显示的是第一个媒体源的名字，不是影片标题 | [server.go:68-71](pkg/mediaserver/emby/server.go#L68-L71) | 已走查 |
| L28 | 播放器启动失败时只 Kill 不 Wait，留下僵尸进程；mpv 已退出时仍然等满 10 秒 | [mpv.go:94-99](pkg/player/mpv/mpv.go#L94-L99) | 已走查 |
| L29 | 收藏标记用 `data-id` 找卡片，而合集卡片的 ID 是 TMDB 合集号，与条目行号不在同一空间；首页上号码相同时收藏电影会给合集卡片也加上 ♥ | [library-core.js:379](internal/ui/web/library-core.js#L379) | 已走查 |
| L30 | "刷新元数据"调用的是手动匹配接口，会把自动匹配的条目悄悄改成"手动匹配" | [library-core.js:394](internal/ui/web/library-core.js#L394) | 已走查 |
| L31 | 本地播放没有防连点，双击会发两次播放请求（与 H8 叠加） | [library-core.js:231-244](internal/ui/web/library-core.js#L231-L244) | 已走查 |
| L32 | 设置页当前打开的分类不在 URL 里：切换媒体来源或 Emby 服务器会触发 `route()`，把页面踢回设置首页 | [library-router.js:91-98](internal/ui/web/library-router.js#L91-L98) | 已走查 |
| L33 | 其他前端小问题：类型页每类最多 200 条且总数按截断后计算；每次打开媒体库设置都给类型多选框多挂一个监听器；状态请求超过 4 秒时首屏按 Emby 来源渲染且之后不纠正；`viewItem` 里有恒为假的 `source === "local"` 条件 | [library-home.js:379-395](internal/ui/web/library-home.js#L379-L395) | 已走查 |
| L34 | `go vet` 的 4 条 `unsafe.Pointer` 警告：3 条是 Win32 消息参数的常规用法，无害；`webview.go:405` 把窗口句柄当指针返回，技术上违规但不会出问题，改成返回 `uintptr` 即可消除 | [webview.go:405](internal/webview2/webview.go#L405) | 已走查 |

### 3.5 不稳定的测试

#### T1 `TestNoAutoNextWhenStoppedEarly` 偶发失败（已复现并定位）

- 位置：[controller_test.go:131-148](pkg/playback/controller_test.go#L131-L148)
- 结论：纯粹是测试的时序问题，不是控制器的逻辑错误。
- 原因：测试固定睡眠 200ms 后断言。播放器启动和上报之间隔着一行日志输出，进程里第一次写日志会触发 Go 的时区懒加载，在非英文 Windows 上要枚举注册表。空闲时约 30ms，整套测试并行跑时偶尔超过 200ms（实测最长约 1 秒）。
- 数据：空闲机器 150 次全过；与全量测试同时跑时 63 次失败 6 次。同包另外 4 个用 2 秒超时的测试也有约 1% 的概率失败。
- 修复：把固定睡眠换成"轮询到 `!c.Active()` 再断言"，超时放宽到 10 秒；测试用的控制器换成丢弃输出的 logger。

### 3.6 检查过、没有发现问题的部分

- 设置页的访问控制：回环绑定、Host 白名单、Origin / `Sec-Fetch-Site` / JSON 校验、一次性登录票据都按设计生效。没有发现认证绕过、CSRF、DNS 重绑定、路径穿越、命令注入、SSRF。
- 更新包解压没有路径穿越，有大小上限；替换可执行文件有回滚。
- 配置文件和实例记录是原子写入。
- 服务路径和自启注册表项的引号处理正确。
- 外部链接只允许打开 `https://github.com/` 开头的地址。
- 页面渲染全部走 `textContent` / 节点拼接，没有发现 XSS。

## 4. 修复建议

### 4.1 修复顺序

**第一步：止血（数据丢失和功能完全不可用）**

1. C1、H1、M3：扫描不再删库、不再丢手动识别。这三条必须先于任何解析修复。
2. H8、H9、M13：播放器失控、续播位置丢失、保存设置杀掉播放。
3. H4、H10：FFI 死锁、首次运行 panic。
4. H7、M4：令牌和 API Key 不再进日志和错误信息。

**第二步：建立安全网（这一步直接针对"改 A 坏 B"）**

1. 加 CI（见 4.2），让每次 push 和 PR 都跑测试。
2. 修 T1，保证测试全绿是常态。
3. 立一条规矩：每个 `fix` 提交必须带一个"修之前会失败"的测试。
4. 补上目前完全没有的回归测试，优先这几组：
   - 扫描：取消、根目录不存在、在已有数据上重扫、手动识别是否保留、去重后 ID 是否稳定。
   - 播放控制：停止、上下集、被替换、并发 Play。
   - UI handler：把 `fakeBackend` 换成带内存数据的假 store，覆盖 local / scrape / emby 三组接口。
   - 守护进程：配置重载与"播放中延迟生效"。

**第三步：消除结构性耦合**

1. 前端：路由序号、主题单一来源、页面状态单一入口（见 4.3）。
2. 把 2.3 表里的重复逻辑各自收敛为一个函数，优先"应用 TMDB 匹配"和路径前缀匹配。
3. 配置写入改为按节更新并带版本校验；`d.cfg` 用 `atomic.Pointer` 发布。
4. "哪些配置节需要重启会话"只定义一次，`coreEqual`、`applyShell`、`sanitizeShell` 都从它派生。
5. 条目的键与解析结果解耦（例如改为基于路径），或者在修解析前写好键迁移。完成之后再修 H2、H3、M1、M2、M11。

**第四步：安全加固**

1. H5：更新包签名。
2. H6：服务不再以 SYSTEM 运行。
3. L14：实现或删除 `log.mask_sensitive`。

### 4.2 CI 工作流

新增 `.github/workflows/ci.yml`：

```yaml
name: CI
on:
  push:
    branches: [main]
  pull_request:

jobs:
  test:
    strategy:
      fail-fast: false
      matrix:
        os: [ubuntu-latest, windows-latest]
    runs-on: ${{ matrix.os }}
    steps:
      - uses: actions/checkout@v6
      - uses: actions/setup-go@v6
        with:
          go-version-file: go.mod
      - run: go vet ./...
      - run: go test -count=1 ./...
      - if: runner.os == 'Linux'
        run: go test -race -count=1 ./...
```

配套事项：

- Windows 上 `go vet` 目前会因为 L34 的 4 条警告失败，需要先修掉 `webview.go:405`，其余 3 条用 `-unsafeptr=false` 关闭该项检查。
- Linux 那一步的 `-race` 能补上本次审查没做的竞态检测，预计会直接报出 H8、H10、M8 里的数据竞争。
- `release.yml` 的各个构建任务加上 `needs: test`，测试不过就不发布。
- lint 另起一个任务。现有的 [.golangci.yml](.golangci.yml) 是旧版格式，本机没装 golangci-lint，我没能验证它在当前版本下是否还能用，接入时需要确认。
- `.gitattributes` 加一行 `*.go text eol=lf`。现在 Windows 检出是 CRLF，`gofmt -l` 会把所有文件都报出来，等于在 Windows 上没法用格式检查。

### 4.3 前端的三处改造

**路由竞态（H11）。** 给每次路由一个序号，视图在每个 `await` 之后检查：

```js
let routeSeq = 0;

async function route() {
  const seq = ++routeSeq;
  const stale = () => seq !== routeSeq;
  // ……原有逻辑，把 stale 传给视图
  viewDone = viewLocalItem(id, stale);
}

async function viewLocalItem(id, stale) {
  const doc = await api("GET", "api/local/item/" + encodeURIComponent(id));
  if (stale()) return;
  await Promise.all([preloadImage(backdrop), preloadImage(poster)]);
  if (stale()) return;
  // 之后才允许改 body 的类和 lib 的内容
}
```

更彻底的做法是让视图只负责"构建节点并返回"，由 `route()` 在确认未过期后统一提交 DOM 和 `<body>` 状态。这样新增视图时不会漏检查。

**页面状态单一入口。** 现在 `local-home`、`detail-art`、`no-top-fade`、`local-home-light`、`detail-light` 分散在 4 个文件里增删。改成 `route()` 末尾调用一个 `applyPageState({ page, light, topFade })`，一次性算出全部类；CSS 也可以随之从多个类的组合改为一个 `data-page` 属性，选择器会短很多。

**主题单一来源（M28）。** 只保留一个"当前生效的明暗"计算函数，输入是配置的 `ui.theme`、`library.ambient` 和用户的临时切换，输出一个值；去掉 `appliedLocalAppearance` 缓存和 sessionStorage 的那份副本。资源库页面要用不同的明暗时，应该只作用于资源库页面，而不是去改全局的 localStorage 覆盖。

### 4.4 C1 和 H1 的修复要点

```go
// pkg/scrape/scan.go：让调用方知道扫描是否完整
type ScanResult struct {
    // ……
    Incomplete bool // 根目录不可读、有子目录读取失败、或被取消
}

// pkg/scrape/engine.go
scanRes, err := ScanWithProgress(ctx, opts.Root, onProgress)
if err != nil {
    return failRun(err)
}
all := scanRes.All()
if scanRes.Incomplete || ctx.Err() != nil {
    err = e.Store.UpsertItems(lib.ID, all) // 需要新增的方法：只新增和更新，不删除
} else {
    err = e.Store.ReplaceItems(lib.ID, all)
}
```

H1 需要在发布前合并旧行的匹配信息：按 key 读出已有条目，把 `tmdb_id`、海报、匹配状态等带到新条目上；`manual` 状态的条目不进入自动匹配；自动匹配失败时保留旧的匹配结果而不是清空。

## 5. 附：建议补充的人工验证

以下几条我只能确认代码路径，实际影响需要在真实环境看一眼：

- H9：从中途续播后 5 秒内停止，Emby 上的续播位置是否被重置为 0。
- M21：MPC-HC 开着 Web 界面时，从 Emby 遥控"下一集"是否卡住。
- M22：连接 Jellyfin 时观察 WebSocket 帧数是否异常增长。
- H11、M27、M28：在窗口里快速切换页面、切换明暗和外观设置，对照上面描述的步骤。
