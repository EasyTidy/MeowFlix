# MeowFlix — Flutter UI 迁移：进度复核与推进方案

> 依据：[06-flutter-ui-migration.md](06-flutter-ui-migration.md)（方案）、[07-ui-migration-changes.md](07-ui-migration-changes.md)（改动记录）、[08-ui-migration-todo.md](08-ui-migration-todo.md)（待办）
> 复核日期：2026-12-09　范围：提交 `5ab8f6c` 之后的工作区（干净，无未提交改动）
> 复核方式：读代码 + 跑 `go build ./...`、`go test ./...`。**本机没有 Flutter SDK**（`flutter` 不在 PATH，常见安装路径也没有），所以 `flutter analyze` / `flutter test` / `flutter build` 这次没有复跑，07/08 文档里的 Flutter 结果按"未复核"对待。

> **2026-12-09 更新**：批次 A + B 已落地，明细见 [07 文档](07-ui-migration-changes.md)第 12 节。本文第 1 节保留为落地前的复核快照；第 2 节 A/B 两张表的完成标志已满足。批次 C 已完成 Windows 部分（见 07 文档第 13 节）：`ui.listen` 改端口的事件流恢复已修复，体积实测 28.0 MB / zip 11.6 MB，微软拼音与窗口拖拽/缩放/最大化/Snap/双显示器缩放均通过；剩余中文字形细节、macOS/Linux PoC 与 ARM64。批次 D 已开始：关键词搜索页（`/search?q=`）已落地；本地播放控制（暂停/继续/停止/拖动）与正在播放条的实时进度已实现并经用户实测；详情页已加「已看/未看」「收藏/取消收藏」按钮（乐观更新），并完成版本选择、音轨选择与章节展示；合集网格与合集页已完成，合集编辑仍待做。批次 E 已开始：设置页的常规、播放、媒体服务器、媒体库、更新、关于六个分类已可编辑保存（带 revision 冲突提示）；刮削分类（TMDB、媒体库目录、扫描/取消/修复、进度）已完成；Trakt 设备授权也已下沉到守护进程并由界面消费事件，日志查看（尾读 + 关于页日志卡）与未匹配/手动匹配已完成，批次 E 的界面部分收口。`config` 事件的完整文档也已作为快照消费，M8 的三个事件消费者（scrape / trakt / config）全部收口。Flutter SDK 现已在开发机可用（3.50.2），`flutter analyze` 与 `flutter test`（53/53）已复跑通过。

## 0. 结论

进度本身是健康的：后端契约、Flutter 基座、本地库网格、详情页、首页、国际化都真的落地了，Go 侧全绿，审查报告里"扫描删库 / 重扫丢手动识别"（C1、H1）这两个前置条件也已经修好。

但有四类问题需要处理，按严重程度排：

1. **Flutter 侧完全没有 CI**，4,362 行 Dart 没有任何自动化把关，而审查报告把"没有自动化把关"列为"改完 A 又坏 B"的第一原因。
2. **新界面目前无法被程序启动**：Go 侧、`packaging/`、`scripts/` 里搜不到 `meowflix_ui`；`ui.shell` 只解析不消费；更新器仍只解单个二进制。方案里最大的风险（老版本升级拿不到 UI 目录）还没开始缓解。
3. **文档状态与代码不一致**（下面 1.2 列了 4 条），其中"事件流 6 种事件已完成"这条会误导后续开发：`library` / `config` 事件根本没有发布点，界面里的刷新分支是死代码。
4. **阶段 0 的验收判据 7 项全未实测**，方案把它当作"不过不往下走"的闸门，实际已经在做阶段 3。

## 1. 进度复核

### 1.1 实际状态（已核实）

| 项 | 核实结果 |
|---|---|
| Go 构建与测试 | `go build ./...` 通过；`go test ./...` 全部包 ok（含 `internal/ui` 契约测试、`pkg/scrape` 重扫测试） |
| C1 / H1 前置条件 | 已修：`pkg/scrape/engine.go` 有 `complete := !scanRes.Incomplete && ctx.Err() == nil`、`applyPreviousMatches`、空结果拒绝删除；测试 `TestRescanCancelledKeepsLibrary`、`TestRescanKeepsManualMatch`、`TestRescanFailedLookupKeepsMetadata` 都在 |
| Flutter 工程 | `app/` 已入库（107 个文件），`lib/` 4,362 行、`test/` 850 行，8 个测试文件 |
| 契约落地 | `POST /api/session`、`GET /api/events`、`api_level`、`{error, code}`、`ui.shell` 解析校验、9 个 `testdata/api/*.json` 契约样例都在 |
| 事件发布点 | 只有 4 种：`status`、`now_playing`、`scrape`、`trakt`（`internal/daemon/daemon.go`、`scrape.go`、`trakt.go`） |
| CI | `.github/workflows/ci.yml` 只有 `go vet` + `go test`；`release.yml` 只打包 Go 二进制、FFI 和安装包，**没有任何 flutter 任务** |
| 启动器 / 更新器 / 打包 | 未动。`internal/instance/spawn_windows.go` 仍然只 `exe -window`；`internal/update/install.go` 的 `extractZip` / `extractTarGz` 仍然只取 `binName` |

### 1.2 文档与代码不一致（需要改文档或改代码）

| # | 文档写的 | 代码实际 | 影响 |
|---|---|---|---|
| 1 | 08 标"事件流 6 种事件 `[x]`" | `EventLibrary`、`EventConfig` 只有常量，没有发布点 | `app/lib/core/providers.dart` 的 `case 'library'` / `case 'config'` 永不触发；"扫描中原地刷新"不会发生 |
| 2 | 08 阶段 4 写"Trakt 消费 `trakt` 事件" | `_dispatch` 没有 `trakt` 分支 | 守护进程发的 trakt 事件被界面静默丢弃 |
| 3 | 08 标"阶段 0 基本完成" | 阶段 0 判据 7 项（字体、输入法、窗口行为、事件流恢复、体积、macOS/Linux PoC、ARM64）全未做 | 方案自己的 go/no-go 闸门没过，风险项（无边框窗口、中文输入、跨平台）都还没验证 |
| 4 | 07 §8.3 称语言 bug 已修 | `app/lib/main.dart` 仍在三处硬编码 `'zh'`（`Bootstrapper(language: 'zh')`、`I18n('zh')`、`ConnectingPage(language: 'zh')`） | 握手等待页、版本不匹配页、超时页永远中文，英文用户看到中文提示 |

### 1.3 结构性风险

- **事件流丢事件没有补偿。** `internal/ui/events.go` 的注释写"订阅者丢事件后总能拿到新快照"，但 `Publish` 的 `default:` 分支只是丢弃，没有任何重发或标记。扫描进度高频时队列（32）可能溢出，界面无法区分"没有新事件"和"丢了事件"。另外连接建立时的快照只发 status / now_playing / scrape，漏了 trakt / library / config，且 `h.b.Status(lang)` 被调用两次，两次之间状态可能变化。
- **Riverpod 的 `dependencies` 规则只写在文档里。** 07 §3.7 和 §8.4 各踩一次（整屏变红、网格 `UnimplementedError`），现在靠"记得写"维持，没有 lint 或测试兜底。
- **全部改动压在一个提交里**（`5ab8f6c`），没有可回滚的粒度；07 文档是单一 append 式日志，已经 483 行，越往后越难查。
- **`app/README.md` 还是 Flutter 模板默认内容**，没有构建、联调、首次构建需要管理员权限建插件符号链接的说明，也没有固定 Flutter 版本。
- **没有 golden / 截图测试**，方案阶段 2 要求的"明 / 暗 × 顶栏 / 侧栏四种组合截图对比"没有基础设施。

## 2. 任务推进方案

原则：**先把闸门和安全网补上，再继续铺页面**；每个批次都能独立发版、独立回滚；每批有明确的完成标志。

### 批次 A：安全网与契约收口（约 1 周）— ✅ 已完成（2026-12-09）

| 任务 | 位置 | 完成标志 |
|---|---|---|
| CI 加 `flutter analyze` + `flutter test`（先 Windows） | `.github/workflows/ci.yml` | PR 上 Flutter 侧变红能拦住合并 |
| 固定 Flutter SDK 版本（fvm 或 `.flutter-version`），CI 与本地一致 | `app/` | 换机器不再出现"本机能编、CI 编不过" |
| `POST /api/session`、`GET /api/events`、事件桥接、`ui.shell: web` 行为不变的 Go 测试 | `internal/ui/*_test.go` | 08 阶段 1 最后一项可勾 |
| 补 `library` / `config` 事件发布点；快照补齐 trakt / library / config；`Status` 只取一次 | `internal/daemon`、`internal/ui/events.go` | 扫描中界面能原地刷新 |
| 队列溢出改为发 `resync`（或带 `seq` 让客户端重拉快照），不再静默丢 | `internal/ui/events.go` | 有测试：溢出后客户端状态仍收敛 |
| `_dispatch` 补 `trakt` 分支；`main.dart` 三处语言硬编码改为跟随握手结果 | `app/lib/core/providers.dart`、`app/lib/main.dart` | 英文界面在等待页 / 错误页也是英文 |
| `app/README.md` 写清构建、联调、首次构建的权限要求 | `app/README.md` | 新人照着能跑起来 |

### 批次 B：可交付闭环（约 1.5 周）— ✅ 已完成（2026-12-09，发版产物待首个 tag 实测）

| 任务 | 位置 | 完成标志 |
|---|---|---|
| 三平台界面启动器：查 `ui-<tag>/`、读 `ui.shell`、找不到回落浏览器 | `internal/instance/spawn_*.go`、`internal/daemon/features.go`、`cmd/meowflix/main.go` | 守护进程能自己拉起新界面；`ui.shell: web` 行为与现在完全一致 |
| 更新器解出 `ui-<tag>/`、启动时自愈下载、清理旧 `ui-*/` | `internal/update/install.go` | 三条升级路径实测：旧版→新版（自愈）、新版→新版、安装包覆盖 |
| `release.yml` 加三平台 Flutter 构建与组装任务，安装包带上 UI 目录 | `.github/workflows/release.yml`、`packaging/` | 打 tag 产出带界面的压缩包和安装包 |

批次 B 之后，"新界面随包分发、默认关闭、手动开启"这条灰度路径才真正成立。在 B 完成之前，新界面只能手工启动，任何发版都不包含它。

### 批次 C：阶段 0 剩余判据实测（约 0.5 周，可与 B 并行）— 🚧 进行中（Windows 的事件流、体积、输入法、窗口行为已完成；字体细节与 macOS/Linux/ARM64 待实测）

中文字体（无日文字形、粗细一致）、中文输入法、窗口行为（拖拽 / 缩放 / 最大化到工作区 / Snap / 多显示器不同缩放）、事件流恢复（守护进程重启、`ui.listen` 改端口）、压缩包体积增量、macOS 与 Linux 的 PoC 构建与启动、Windows ARM64 可行性。

任何一项不过，先解决或调整方案，并把结论写回 06 文档。**这是目前唯一还开着的技术风险闸门，不建议继续押后。**

### 批次 D：阶段 3 剩余（约 2 周，依赖批次 A 的 `library` 事件）— 🚧 进行中（关键词搜索、本地播放控制与播放条进度已完成）

搜索（关键词 + 演职员，`q` 入地址）、播放与播放控制、正在播放条接真实进度、收藏 / 已看标记、合集编辑与合集专用视图、扫描中原地刷新、详情页的版本 / 音轨 / 章节。

完成标志：日常"浏览 → 播放"全流程不回旧界面。

### 批次 E：阶段 4 设置与管理（约 2.5 周，依赖批次 A 的 `trakt` 分支）

表单渲染器与字段校验、常规 / 播放 / 媒体服务器 / 刮削 / 媒体库 / 更新 / 关于各分类、刮削进度、Trakt 设备授权（去掉界面轮询）、日志查看、配置热重载冲突提示。

### 批次 F：阶段 6–8

其他平台验证、`ui.shell` 灰度（N `web` → N+1 `auto` → N+2 去掉开关）、旧网页缩成救援页、删除 `internal/webview2` 与 `internal/window`。

### 提交与文档纪律

- 每个批次一个 PR；批次内按功能拆提交，不要再出现"一个提交装下全部改动"。
- 07 文档改为"每批次一节 + 顶部索引"，不再无限追加；08 只保留状态与下一步，判据类内容移回 06。
- 每个 `fix` 提交带一个"修之前会失败"的测试（审查报告 4.1 的规矩）。

## 3. 高可维护、高扩展的改进方案

趁迁移一起做，按"改动成本 / 收益"排序。前四条建议在批次 A–B 内落地。

### 3.1 契约层：让后端结构体成为唯一来源

现状：Go 侧有 `testdata/api/*.json` 契约样例，Dart 侧手写 `fromJson`（`core/models/media.dart` 220 行）。两边靠人记住字段名。

做法：用 `json_serializable` + `build_runner` 从一份 schema 生成 Dart 模型，schema 由 Go 结构体导出（或反过来用 OpenAPI 生成两边）。契约样例同时作为 Dart 侧解析测试的 fixture。

收益：后端改字段时 Dart 侧编译期或测试期就报错，而不是运行时渲染出空白。代价：引入代码生成，CI 要多一步 `build_runner`。

### 3.2 事件流：从"推送"升级为"可重放的状态机"

现状：事件带完整值，断线靠重连快照恢复；丢事件无补偿。

做法：每个事件带单调 `seq`；客户端记录最后 `seq`，发现缺口就重新拉快照（或用 `Last-Event-ID` 让服务端重放）。队列溢出时发 `resync` 而不是静默丢。`api_level` 之外再加一份 `capabilities`（来源能力、可用接口），支持以后 Emby 或新来源接入时不必升 `api_level`。

收益：状态不同步这一类 bug 从根上消失；`library` 这种"变更 id 列表"型事件才有正确语义。

### 3.3 状态层：消除 Riverpod override 陷阱 + 全面类型化

现状：`sessionProvider` 定义为 `throw UnimplementedError()`，握手后用嵌套 `ProviderScope` override；链上每个 provider 都必须手写 `dependencies`，漏一个就是整屏错误。已经踩了两次。

做法：让 session 成为一个正常的异步 provider（握手结果放进根部 `ProviderScope` 的一个 notifier），删掉"抛异常 + 嵌套 Scope"这个模式；再加一条测试或自定义 lint 扫描"读 `apiClientProvider` 却没有声明 `dependencies`"的 provider。

同时把 `nowPlayingProvider` / `scrapeStatusProvider` 的 `Map<String, dynamic>` 换成模型 + 解析测试。现在字段变了不会报错，只会渲染错。

### 3.4 来源抽象：按能力位而不是按来源名

现状：`MediaSource` / `SourceCapabilities` 接口已经对了，但 `sourceCapsProvider` 仍然用 `status.local` 推断能力，本质还是"按来源名称判断"，与 06 §4.3 的目标相反。

做法：能力由后端在 `status` 或 `capabilities` 里直接给出，界面只读能力位。`EmbySource` 接入时页面不改。分页统一成游标或统一的 `start` / `total` 语义（本地库现在用 `start`，Emby 未必）。

### 3.5 UI 层：拆大文件、禁字面量样式

`detail_page.dart` 634 行、`home_page.dart` 445 行，建议按"数据 provider / 布局骨架 / 区块组件"三层拆，区块组件（海报卡、剧集行、演职员条）要能被本地库和 Emby 共用。

颜色、字号、圆角一律走 `MeowTokens`；加一条 review 清单或 lint，禁止组件里出现字面量颜色。平台判断（`Platform.isWindows`）只允许出现在 `core/window/` 和平台目录里。

### 3.6 测试金字塔

模型解析与 provider 单测（已有）→ 组件测试（已有详情页一处）→ golden 截图（明 / 暗 × 顶栏 / 侧栏四种组合，方案阶段 2 要求，尚未做）→ 一个端到端冒烟（守护进程 + UI 握手 + 首屏）。

golden 需要固定字体和平台，先在 Windows 上做一套；Linux / macOS 的差异靠 `WindowShell` 的组件测试覆盖，不要把三套 golden 都铺开。

### 3.7 依赖与文档治理

- `material_ui` 是 pub.dev 上的官方 Material 库（已核实页面描述为 "The official Flutter Material UI Library"），不是仿冒包；但仍要锁 Flutter SDK 版本，`pubspec.lock` 已入库，保持。
- `app/README.md` 补齐：构建命令、联调步骤、首次构建需要管理员权限或开发者模式（`start ms-settings:developers`）、Flutter 版本、目录结构。
- 07 文档按批次分节；08 只留状态。

## 4. 需要决定的事

1. **顺序**：先做批次 A + B（安全网 + 可交付闭环），再继续铺页面；还是继续铺阶段 3 / 4，把 A / B 并行塞进去？本方案建议前者，理由是 B 不做完，新界面无法随包分发，阶段 3 / 4 的成果在发版里都体现不到。
2. **阶段 0 判据**：接受"闸门未过就继续"的现状（记为已接受风险），还是先把批次 C 做完再动阶段 3 的剩余部分？
