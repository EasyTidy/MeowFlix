# MeowFlix — Flutter UI 迁移：本次改动记录

> 对应方案：[06-flutter-ui-migration.md](06-flutter-ui-migration.md)
> 覆盖范围：阶段 0（契约与 PoC 的接口部分）、阶段 1（后端接口）、阶段 2（Flutter 基座骨架）、阶段 3 第一批（本地库网格）、国际化 key 改造与可插拔结构、接口契约样例、详情页与首页、批次 A+B（安全网与可交付闭环）
> 记录日期：2026-12-09

## 0. 一句话概括

旧网页**零改动**。后端新增三条契约（Bearer 令牌会话、SSE 事件流、`api_level`），Flutter 侧新建 `app/` 工程，已完成"读实例记录 → 换令牌 → 连事件流 → 渲染外壳"这条最小闭环，页面本身仍是占位。

改动统计：

| 区域 | 内容 |
|---|---|
| Go 侧 | 6 个文件修改（+171 / −9）、1 个文件新增（`internal/ui/events.go`，167 行） |
| Flutter 侧 | 新工程 `app/`，30 个 Dart 源文件、3 个测试文件（7 个用例） |

## 1. Go 侧改动

### 1.1 按文件

| 文件 | 改动 | 对应方案 |
|---|---|---|
| `internal/ui/auth.go` | 新增 `Auth.NewSession()`：不加 ticket 直接签发会话。复用现有 12 小时滑动过期的会话表，先 `pruneLocked`，超过 `maxSessions` 时 `dropOldestLocked` | 3.4 令牌认证 |
| `internal/ui/server.go` | 见 1.2 | 3.4 |
| `internal/ui/events.go`（新增） | `EventHub` 与 `GET /api/events` 的 SSE 实现，见 1.3 | 3.4、4.6 |
| `internal/daemon/daemon.go` | 增加 `events *ui.EventHub` 字段并在 `New` 中初始化；`setStatus` 在**释放锁之后**调用 `publishStatus()`；新增 `publishStatus` / `publishScrape` / `publishTrakt`；实现 `ui.EventPublisher` 的 `SubscribeEvents`；`Status()` 填 `APIVersion` | 4.6 |
| `internal/daemon/scrape.go` | 三处发布 `scrape` 事件：开始、进度回调、结束 | 4.6 |
| `internal/daemon/trakt.go` | `TraktPollDevice` 返回前发布 `trakt` 事件 | 3.4 |
| `internal/config/config.go` | `UIConfig` 增加 `Shell`（`yaml/json: shell`），新增 `Shells = {auto, flutter, web}`，`Validate` 校验取值 | 3.4 灰度开关 |

### 1.2 `internal/ui/server.go` 细节

1. `const APIVersion = 1`，`Status` 增加 `APIVersion int` 字段（`json:"api_level"`）。
2. 新增可选接口 `EventPublisher`：

   ```go
   type EventPublisher interface {
       SubscribeEvents(fn func(Event)) (cancel func())
   }
   ```

   `Start` 里用类型断言探测后端是否实现，实现了就把事件桥接进 `handler.eventsHub`，`Server.Close` 时解绑。未实现的后端只是不推送更新，仍能正常返回快照 —— 旧网页与测试桩不受影响。

3. 路由新增两条，`public()` 放行 `/api/session`：

   ```go
   mux.HandleFunc("GET /api/events", h.events)
   mux.HandleFunc("POST /api/session", h.session)
   ```

4. `requireSession` 改为**先认 Bearer、再认 Cookie**。Cookie 路径（浏览器内嵌页面、`/login` 跳转）行为完全不变。
5. `handler.session`：校验 `X-MeowFlix-Launch-Key`，通过则返回 `{token, api_level}`，否则 403。
6. `bearerToken(r)`：大小写不敏感地解析 `Authorization: Bearer <token>`。
7. 错误体统一：`writeErr` 现在输出 `{error, code}`，`errorCode(status)` 把 HTTP 状态映射为稳定 code。

### 1.3 `internal/ui/events.go` 细节

- 事件名常量：`status`、`now_playing`、`scrape`、`library`、`config`、`trakt`。
- `EventHub`：`Publish` 遍历订阅者、**队列满就丢事件而非阻塞守护进程**（`eventQueue = 32`）；提供 `Subscribe()`、`SubscribeFunc(fn)`、`Len()`。
- `handler.events`：连接建立后**先发三条快照**（status / now_playing / scrape），此后每 15 秒发 `: ping` 心跳；响应头 `text/event-stream; charset=utf-8`、`Cache-Control: no-store`。
- 语义：事件携带**当前完整值**（`library` 例外，携带变更 id 列表），所以断线重连只需重新拿快照，不必补发历史。

## 2. 接口契约变更

### 2.1 `POST /api/session`（新增）

```
POST /api/session
X-MeowFlix-Launch-Key: <instance record 里的 key>
X-MeowFlix-Lang: zh

200 {"token":"…","api_level":1}
403 {"error":"…","code":"forbidden"}
```

令牌即现有会话表中的一项，之后所有请求（含图片）带 `Authorization: Bearer <token>`。

### 2.2 `GET /api/events`（新增）

```
event: status
data: {"api_level":1,"version":"…","state":"running",…}

event: now_playing
data: {…}

event: scrape
data: {…}

: ping
```

### 2.3 错误体（变更）

```json
{ "error": "面向用户的本地化文案", "code": "forbidden" }
```

`code` 取值：`bad_request`、`unauthorized`、`forbidden`、`not_found`、`config_conflict`、`unsupported_media_type`、`invalid`、`internal`。

### 2.4 `GET /api/status`（变更）

新增 `api_level` 字段。界面会把它与自身编译期常量比较，不一致直接拒绝启动并给出提示（对应方案 6.1：UI 目录与守护进程始终同版本发布）。

### 2.5 配置（变更）

```yaml
ui:
  shell: auto   # auto | flutter | web，留空等同旧行为
```

目前只是**被解析与校验**，尚未被启动器消费（见 08 文档待办）。

## 3. Flutter 侧：`app/` 新工程

### 3.1 依赖与约束

```yaml
environment:
  sdk: ^3.13.0
  flutter: ">=3.47.0"

dependencies:
  flutter_riverpod: ^2.6.1
  go_router: ^14.6.2
  dio: ^5.7.0
  window_manager: ^0.4.3
  url_launcher: ^6.3.1
  material_ui: ^1.13.0   # Flutter 3.47 起 flutter/material.dart 的替代包
```

`analysis_options.yaml` 排除 `build/` 与三个平台目录，并启用 `prefer_single_quotes`、`always_declare_return_types`。

### 3.2 目录

```
app/lib/
  main.dart                      入口：解析参数、建窗口、握手、注入 Session、起事件流
  router.dart                    go_router 路由表
  bootstrap/
    instance_record.dart         读 .meowflix-instance.json
    bootstrap.dart               Bootstrapper（换令牌 + 校验 api_level + 超时重试）、LaunchArgs
  core/
    api/api_client.dart          Bearer + 语言头 + 统一错误映射
    events/event_stream.dart     SSE 客户端与解析
    models/{status,media,api_error}.dart
    source/media_source.dart     MediaSource 接口 + SourceCapabilities
    theme/tokens.dart            颜色令牌（明 / 暗）+ 字体回退链
    theme/page_chrome.dart       PageChrome、PageKind
    i18n/i18n.dart               中文原文作 key
    window/window_shell.dart     窗口抽象接口
    window/window_shell_impl.dart window_manager 实现
    providers.dart               Riverpod 装配
  features/
    shell/                       标题栏、顶 / 侧导航、状态条、正在播放条、占位组件
    home/ browse/ detail/ search/ settings/ connecting/
app/test/                        models、event_stream、page_chrome 共 7 个用例
```

### 3.3 启动序列（对应方案 3.3）

```
main(args)
  → LaunchArgs.parse(--config / --route)
  → WindowManagerShell.initialize()          窗口按平台配置，等待首帧后显示
  → Bootstrapper.connect()                   循环重试，间隔 800 ms，上限 45 s
      1. InstanceRecord.read(configPath)      每次重试都重读，守护进程可能刚写
      2. POST api/session（launch key）
      3. GET api/status → 取 api_level 比对
      4. 不一致 → ApiLevelMismatch，界面停止并提示
  → Session 注入 ProviderScope
  → eventStreamProvider 启动，收到快照后外壳渲染
```

握手期间显示 `ConnectingPage`；45 秒超时后显示失败信息并在 10 秒后退出（对应方案第 6 条）。

### 3.4 关键抽象

| 抽象 | 作用 |
|---|---|
| `PageChrome` + `pageChromeProvider` | 框架外观的**唯一计算点**：导航布局、页面类别、明暗、透明顶栏。取代旧页面 11 个 `<body>` 状态类（方案 4.4） |
| `MeowTokens`（`ThemeExtension`） | 明 / 暗两套颜色令牌，取自旧 `style.css` 的 `:root` 与深色块，组件不写死颜色 |
| `MediaSource` / `SourceCapabilities` | 本地刮削库与 Emby 服务器共用一个接口；页面按能力位决定入口，而不是判断来源名称（方案 4.3） |
| `WindowShell` | 平台差异隔离：谁画窗口按钮、顶部留白、拖拽区。Windows 自绘按钮，macOS 保留红绿灯，Linux 用系统标题栏（方案 4.8） |
| `I18n` | 中文原文作 key，缺失即回退原文，中英可增量补齐（方案 4.9） |
| `EventStreamClient` | 自实现 SSE 解析（Dio `ResponseType.stream`），处理心跳注释、分块边界、EOF 尾部事件 |

### 3.5 外壳与路由

- `AppShell`：标题栏 → 状态提示条 →（顶栏导航 / 侧栏导航 + 内容）→ 正在播放条。
- 路由：`/home`、`/recent`、`/movies`、`/tv`、`/genre/:name`、`/collections`、`/item/:id`、`/search?q=`、`/settings/:tab`。
  设置页 tab 进入路径，修掉方案 1.4 中「tab 不在地址里」的问题（L32）。
- 设置页已接真实 `status` 事件，展示守护进程状态卡；表单渲染器留到阶段 4。
- 其余页面为 `FeaturePlaceholder`，标注对应迁移阶段，逐个替换。

### 3.6 状态同步

`eventStreamProvider` 持有一条长连接：收到事件写对应 provider；`onError` / `onDone` 后 2 秒重连；重连后靠快照恢复一致，不做补发。

### 3.7 首次真实编译时修复的问题

| 问题 | 原因 | 处理 |
|---|---|---|
| `POST /api/session` 返回 415，握手失败 | 守护进程的 CSRF 守卫要求带 body 的方法声明 `application/json`，而 `createSession` 没设 Content-Type | `createSession` 发送 `{}` 并显式声明 JSON；`ApiClient.request` 对非 `GET/HEAD/DELETE` 一律补上 JSON 类型，避免后续 `POST /api/reload` 之类同样踩坑 |
| 窗口整屏变红，显示 `UnimplementedError`（**根因**） | 握手后 `sessionProvider` 在嵌套 `ProviderScope` 中被 override，但 `apiClientProvider` / `i18nProvider` / `configProvider` / `routerProvider` 没声明 `dependencies`，Riverpod 拒绝读取覆盖值，回退到原始 provider 的 `throw` | 依赖链补 `dependencies: [sessionProvider, …]`；同时把 session 作为 `eventStreamProvider(session)` 的 family 参数显式传入，不再隐式读取 |
| `Providers are not allowed to modify other providers during their initialization` | `eventStreamProvider` 创建时同步 `controller.start()`，里面改了 `connectionProvider` | 改为 `Future.microtask(controller.start)`，脱离 provider 构建期 |
| `ListTile background color or ink splashes may be invisible` | 设置页侧栏的 `Container(color:)` 遮住 ListTile 的选中色与 ink | 每个 `ListTile` 外包一层透明 `Material` |
| 窗口整屏变红（潜在触发点） | `mediaSourceProvider` 直接 `throw UnimplementedError`，页面一旦读它就渲染成错误屏 | 改为返回 `EmptyMediaSource`（空列表 / 空图），阶段 3 再替换为真实实现 |
| `flutter build windows` 报 `C1083` 找不到 `cpp_client_wrapper/*.cc` | `windows/flutter/ephemeral/cpp_client_wrapper` 只剩 `include/flutter`，其余文件被裁掉 | 用 `robocopy` 从 `%FLUTTER%\bin\cache\artifacts\engine\windows-x64\cpp_client_wrapper` 补齐，重新构建即通过 |

## 4. 验证结果

| 检查 | 命令 | 结果 |
|---|---|---|
| Go 编译 | `go build ./...` | 通过 |
| Go 测试 | `go test ./internal/ui ./internal/daemon ./internal/config` | 通过 |
| Flutter 静态分析 | `flutter analyze` | `No issues found` |
| Flutter 单元测试 | `flutter test` | 7 / 7 通过 |
| Windows 构建 | `flutter build windows --debug` | 通过，产物 `app/build/windows/x64/runner/Debug/meowflix_ui.exe` |
| 端到端联调 | 守护进程 + `meowflix_ui --config …` | 通过：换令牌、`api_level` 校验、连事件流、外壳渲染均正常 |

## 5. 已知限制与未完成项

完整待办见 [08-ui-migration-todo.md](08-ui-migration-todo.md)，这里只列会影响正确性理解的几条。

### 5.1 构建环境

`flutter build windows` 需要能创建符号链接（插件的原生部分靠它挂进构建）。本机未开「开发人员模式」，因此：

- 首次构建用**管理员身份**跑一次，`windows/flutter/ephemeral/.plugin_symlinks` 就会被建好；
- 之后普通权限的增量构建可以直接使用已有链接（链接存在且目标匹配时会跳过重建）；
- 换机器、清理 `ephemeral` 或新增插件后，仍需开发者模式（`start ms-settings:developers`）或再一次管理员构建。

**2026-12-10 更新**：已用 junction 回退把这一条绕开，普通用户权限即可构建，做法与补丁位置见 §30.5。上面的管理员 / 开发者模式路径仍适用于未打补丁的 SDK。

这不是代码问题，但会影响 CI 与新人上手，见 08 文档阶段 5 的打包条目。

### 5.2 后端只做了一半（阶段 1 剩余）

- 列表接口仍可能返回 `null` 而不是 `[]`（审查报告 M25，已在第 10 节修复）。
- 错误体只在 `writeErr` 层统一；`library.go`、图片接口、守卫层里手写的纯文本响应还没替换。
- Trakt 轮询**没有真正下沉**到守护进程：目前只是轮询结果多了一条事件通知，调用仍是界面发起。
- `ui.shell` 配置项只被解析校验，启动器还没读它。

### 5.3 Flutter 侧尚未接真数据

- `mediaSourceProvider` 抛 `UnimplementedError`，`LocalSource` / `EmbySource` 未实现。
- 首页、列表、详情、搜索均为占位页；无图片加载与缓存层。
- 窗口的无边框拖拽、Snap 布局、多显示器缩放在 Windows 上尚未实测。

### 5.4 测试覆盖

有：模型解析、SSE 解析、路由 → 页面类别映射。
无：Go 侧的 `POST /api/session`、`GET /api/events`、事件桥接测试；`testdata/api/*.json` 契约样例。

## 6. 兼容性

- `/login`、Cookie 会话、内嵌网页全部保留，`ui.shell` 为空时行为与改动前一致。
- 新增的 `api_level` 是纯增量字段，旧网页忽略它。
- `writeErr` 增加了 `code` 字段，旧的 `error` 字段照旧，前端现有读取方式不受影响。
- 会话表由 `Auth` 持有，`ui.listen` 改端口后令牌仍有效，界面只需重读地址。

## 7. 阶段 3 第一批：本地库网格（2026-12-09 续）

按 08 文档「建议的下一步」第 1 条实现：`LocalSource` + 网格页，并用 5,000 条种子数据验证滚动。

### 7.1 新增与改动

| 文件 | 内容 |
|---|---|
| `app/lib/core/source/local_source.dart`（新增） | `LocalSource implements MediaSource`，对接 `/api/local/*`：列表（`start`/`limit`/`kind`/`genre`/`search`/`sort`）、详情、分集、播放、图片 URL。`fromJson` 把 `localItem` 映射成 `MediaItem`（`name`→title、`primary_url`→poster、position/duration 已是秒） |
| `app/lib/core/image/image_cache.dart`（新增） | 带 Bearer 头的图片缓存：256 条 LRU、并发请求去重、`MeowImage` 组件（占位与失败态都不抛错） |
| `app/lib/features/browse/grid_controller.dart`（新增） | `BrowseQuery` + `GridState` + `GridNotifier`：每页 60 条、滚动接近底部自动加载、`exhausted` 收敛、失败保留已加载条目 |
| `app/lib/features/browse/browse_page.dart` | 占位换成网格：`GridView.builder` 懒构建、`library` 事件触发 `refresh()`、卡片显示海报 / 标题 / 年份 / 进度 |
| `app/lib/core/providers.dart` | `mediaSourceProvider` 从 `EmptyMediaSource` 切到 `LocalSource`；新增 `imageCacheProvider` |
| `app/lib/router.dart` | `/genre/:name` 把类型名传给网格页 |
| `app/lib/core/i18n/i18n.dart` | 空态、失败、重试三条文案 |
| 测试 | `local_source_test.dart`（6）、`grid_controller_test.dart`（4） |

### 7.2 实测确认的契约细节

- `/api/local/items` 的偏移参数是 **`start`**（不是 `offset`），`kind` 取 `movie` / `series`，返回 `{items, total}`。
- **`primary_url` / `backdrop_url` 已经是完整代理 URL**（`/api/local/image?size=w342&path=…&v=2`），不是裸 TMDB 路径。`LocalSource.imageUrl` 对以 `/api/` 开头或带 `?` 的路径直接透传，只有裸路径才补 `size`——最初按裸路径实现，联调时发现会二次拼接。
- 本地来源没有独立的「最近观看」接口：`recent` 用 `sort=updated`；`collections` 暂用无 `kind` 的列表，合集专用接口留到合集页。

### 7.3 验证

| 检查 | 结果 |
|---|---|
| `flutter analyze` | No issues found |
| `flutter test` | 19 / 19 通过（新增 10 个） |
| `flutter build windows --debug` | 通过 |
| 端到端（5,000 条种子数据） | 电影页首屏 60 条，滚动 40 次持续翻页，无异常输出，内存 488.8 → 493.2 MB |
| 分页收敛 | 单测覆盖：5,000 条用 84 次请求加载完，`exhausted` 后不再请求 |

### 7.4 未做

- `EmbySource` 与来源切换 UI 未做（`sourceCapsProvider` 仍按 `status.local` 推断）。
- 首页轮播 / 货架、详情页、搜索页仍为占位。
- 演示库的 TMDB 镜像未配置真实 key，海报显示占位块；本次验证的是布局与滚动，真实图片解码内存尚未测。

## 8. 国际化 key 改造（2026-12-09 续）

原实现拿中文原文当 key（`i18n.t('电影')`）。多一个空格、全半角差异或改一处文案，就会变成"查不到"；英文缺失时静默回退中文，漏翻译也不容易被发现。改为稳定的英文标识符。

### 8.1 结构

| 项 | 改前 | 改后 |
|---|---|---|
| key 形式 | 中文文案 | 点分标识符（`nav.movies`、`grid.empty`） |
| 表 | 只有 `zh → en` 一张 | `_zh` 与 `_en` 两张，key 对齐，共 43 条 |
| 缺 key | 返回 key（英文界面泄漏中文） | debug 下 `assert` 失败；release 回退文案 |
| 英文缺译 | 回退中文，不可见 | 由测试保证不漏 |
| `ui.language: auto` | 一律当中文 | 跟随 `PlatformDispatcher.locale` |

新增 `app/test/i18n_test.dart`（9 个用例）：中英 key 集合一致、值非空、key 命名规范、英文不得等于中文、逐 key 双语解析、未知 key 触发断言。

### 8.2 调用点迁移

- `nav_items.dart`：`label` → `labelKey`
- `top_nav` / `side_nav`：按 key 翻译
- `settings_page`：分类 key、状态卡标签、阶段提示
- `placeholder.dart`：`title` / `stage` → `titleKey` / `stageKey`
- `browse_page` / `router`：`title` → `titleKey`；类型页用 `titleText` 传 URL 里的类型名
- 清掉 5 个从未使用的窗口按钮 key（`common.quit` 等）
- `main.dart` 启动失败提示接回 `shell.versionMismatch`

### 8.3 一并修掉的两个语言 bug

| 问题 | 原因 | 处理 |
|---|---|---|
| 配置 `ui.language: en` 后 UI 仍是中文 | `Bootstrapper.language` 默认 `zh`，`main.dart` 也传 `zh`，且握手后从不采纳 `status.language` | 握手拿到 `status` 后写回 `client.language`；`i18nProvider` 优先读 `status.language`，回退握手值 |
| `ui.language: auto` 永远中文 | `isEnglish` 只判断 `== 'en'` | `auto` 跟随平台 locale，未知值回退中文 |

### 8.4 又一个 Riverpod 依赖坑

英文界面第一版网格显示 `Failed to load / UnimplementedError`。原因：`browseGridProvider` 是 family provider，没声明 `dependencies`，在嵌套 `ProviderScope` 下读 `mediaSourceProvider` 时拿不到 `sessionProvider` 的 override，回退到抛异常的原始定义。补 `dependencies: [mediaSourceProvider, sessionProvider]` 后正常。

规则：凡在 session 链上（直接或间接读 `apiClientProvider`）的 provider，包括 `NotifierProvider.family`，都必须声明这条依赖。

### 8.5 验证

| 检查 | 结果 |
|---|---|
| `flutter analyze` | No issues |
| `flutter test` | 28 / 28（新增 9 个 i18n 用例） |
| `flutter build windows --debug` | 通过 |
| 中文界面（`ui.language: zh`） | 导航、标题、网格、播放条全部中文，无 key 泄漏 |
| 英文界面（`ui.language: en`） | 导航、标题、网格、播放条全部英文，无中文残留 |

Go 侧 `internal/i18n` 保持"中文原文作 key"的设计：它是结构化的 `fmt` 映射，且有 `TestEveryMessageTranslated` 兜底，与 Dart 侧按字符串字面量查找的风险不同；如需统一可另开一次改动。

## 9. 国际化结构改为可插拔（2026-12-09 续）

第 8 节解决了"中文 key"的问题，但结构仍不利于开源贡献新语言：`t()` 只有英文/中文两个分支，加一门语言必须改核心判断；语言标签写死 `zh|en`；没有回退链；两种语言挤在同一文件；后端 `ui.language` 是白名单，配置写 `ja` 直接校验失败。

### 9.1 结构

| 项 | 改前 | 改后 |
|---|---|---|
| 语言表 | `i18n.dart` 内两张私有表 | `translations/zh.dart`、`translations/en.dart`，每语言一个文件 |
| 加语言 | 改 `I18n.t` 判断 + 加表 | 新建一个文件 + 注册表加一行 |
| 语言标签 | 只认 `zh` / `en` | 任意标签，`zh-CN` → `zh`，`pt_BR` → `pt` |
| 回退 | 二元判断 | 目标 → 英文 → 中文 → key（仅 release） |
| 缺译 | 要么改代码，要么显示中文 | 逐 key 回退英文，半成品可合并 |
| 测试 | 断言中英 key 集合相等 | 注册表驱动，新语言自动纳入；多余 key 报错 |
| 后端 | `ui.language` 只能 `auto|zh|en` | 接受任意 BCP-47 风格标签 |

### 9.2 后端

`internal/config` 去掉 `Languages` 白名单，改为 `languageTag` 正则校验，配置写 `ja`、`zh-CN` 都能通过。守护进程自身的托盘文案仍由 `internal/i18n` 提供（中英两种），未知语言回退系统语言。

### 9.3 贡献者文档

新增 `docs/zh-CN/09-i18n.md`：目录、三步加语言、key 规范、查找顺序、测试保证、已知限制（无复数 / RTL、托盘语言独立），以及"为什么不用 ARB"的说明。中英文 README 各加一节入口。

### 9.4 验证

| 检查 | 结果 |
|---|---|
| `flutter analyze` | No issues |
| `flutter test` | 35 / 35（i18n 用例从 9 增至 16） |
| `go build ./...` | 通过 |
| `go test ./internal/config ./internal/i18n` | 通过 |
| 临时新增 `ja` 表（只翻 2 条） | 一个文件 + 注册表一行即可生效；未翻的 key 回退英文，`i18n_test` 自动纳入检查并通过，验证后已移除 |
| 中文 / 英文界面 | 与第 8 节一致，无回归 |

验证过程中发现 `i18n_test` 原先把 `ja` 当作"未注册语言"的样例，任何人加日语都会让测试变红，已改为私有标签 `xx`。

### 9.5 Go 侧同步

`internal/i18n` 原来是中文原文当 key + 单个 `en` map + `Normalize` 只认中英。现在与界面完全对齐：

- key 改为英文标识符：`keys.go` 中 86 个常量，按 `daemon` / `tray` / `start` / `instance` / `library` / `scrape` / `trakt` 分组，调用点写作 `i18n.T(lang, i18n.KeyLibraryContinueWatching)`
- 中文与英文各一张表（`zh.go` 为源、`en.go` 为回退），`catalog` 注册表加语言只需一个文件 + 一行
- `Normalize` 支持任意标签，未注册回退英文

测试从"正则扫描中文"升级为 AST：解析 `keys.go` 校验常量与两张表完全对齐，并扫描调用点禁止中文字面量直传。这一条是关键——Go 的 untyped string 常量能隐式转成 `Key`，`i18n.T(lang, "继续观看")` 编译不报错，但运行时会绕过翻译表显示中文，只有测试能拦住。

迁移中另有 5 处 `fmt.Errorf("本地刮削库未启用或不可用")`（`daemon/library.go`）改为 `i18n.Errorf(key)`，这些错误此前不会翻译。

临时加一份只翻 1 条的日语表验证过：测试输出 `ja: 1 of 86 messages translated` 并继续通过，说明半成品可以合并；验证后已移除。

## 10. 契约样例与空列表（2026-12-09 续）

阶段 1 剩下的两项：handler 没有契约测试（`fakeBackend` 全零返回，等于没测形状），以及 M25（空列表编码成 `null`）。

### 10.1 空列表

`/api/local/*`、`/api/library/*`、`/api/libraries`、`/api/fs/dirs`、`/api/emby/servers`、`/api/scrape/*` 共 9 处直接透传后端切片，空数据时编码成 `"items": null`。页面取 `.length` 抛异常，列表停在上一次的内容。

统一用 `nonNil` 归一化后再写出：

```go
func nonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}
```

放在响应组装处，而不是在 `writeJSON` 里做反射改写：后者要深拷贝结构体，`time.Time` 这类带未导出字段的类型会被清零，风险大于收益。

### 10.2 契约样例

`internal/ui/testdata/api/*.json` 固化 9 个响应：`status`、`local/home`、`local/items`、`local/search`、`scrape/items`、`libraries`、`fs/dirs`、`emby/servers`，以及 503 错误体。

- 用可注入的 `fixtureLib`（嵌入 `LocalLibrary` 接口，只实现空态用到的 6 个方法）替换原来全零返回的 `fakeBackend`；
- `fakeBackend.Status` 返回真实的 `api_level` / `version` / `nav` / `theme`，不再是零值；
- 比较前先断言响应里没有 `null`，再与样例做结构化比对；
- `go test ./internal/ui -run TestAPIContract -update` 重新生成，diff 即契约变更记录。

### 10.3 验证

| 检查 | 结果 |
|---|---|
| `go build ./...` | 通过 |
| `go test ./...` | 通过（新增 9 个契约用例） |
| 回归自检 | 去掉一处 `nonNil` 后测试报 `/api/libraries: "items" is null`，改回即绿 |
| 运行时 | `/api/local/search?q=` → `{"items":[],"total":0}`；`/api/emby/servers` → `{"servers":[],...}` |
| 界面 | 中文界面网格、导航、播放条无回归 |

## 11. 详情页与首页（2026-12-09 续）

阶段 0 的判据「首页轮播 + 背板取色」与阶段 3 的详情页。

### 11.1 数据层

`/api/local/item/{id}` 一次返回条目、全部剧集和演职员。前端原来要打两次（`item()` 与 `episodes()` 各请求一遍详情），现在统一为 `MediaSource.detail(id)`：

- `MediaDetail`：`item` + `episodes`；`seasons` 由剧集里的 `season` 聚合，特别篇（season 0）排最后
- `MediaItem` 补齐详情字段：`genres`、`rating`、`status`、`runtimeMinutes`（`runtime_ticks / 600000000`）、`people`、`paths`、`played`、`logo`、`still`
- `HomeFeed` / `HomeShelf`：`featured`、`rows`、`ambient`、`nav_genres`、`top_fade`；空货架在解析时丢掉
- 接口只加 `home()` 与 `detail()`，`item()` / `episodes()` 改为基于 `detail()`，Emby 实现以后照样能接

### 11.2 详情页

- 顶部 420px 背板，底部渐隐到页面底色，标题压在背板上
- 左侧 150×225 海报，右侧标题、★评分、年份 · 时长 · 状态 · 类型，以及播放 / 继续观看
- 剧集：季度 chips + 单集列表（剧照、S1E2、简介、进度条、已看标记），默认选中「第一个还有未看剧集的季」
- 演职员：横向头像列表；文件：`paths` 可选文本
- 播放走 `POST /api/local/play`；剧集条目由守护进程决定续播哪一集，前端不猜

### 11.3 首页

- 轮播 8 秒自动切换，圆点跟随；手动翻页后重新计时；只有一条时不启动定时器
- 背板取色：`ambientColorFromRgba` 对 40px 缩略图求加权平均——跳过近黑（遮幅黑边）与近白（标题字），按饱和度加权，否则每部片子都算出同一块灰
- 取样用的是同一个图片 URL，命中 `ImageCache` 既有条目，不额外下载
- `ambient: follow | dark | light` 已在 Go 侧校验，仅 `follow` 取样
- 货架复用网格的 `MediaCard`（从 `browse_page` 抽到 `core/widgets`），合集货架点开合集页，其余进详情

### 11.4 验证

| 检查 | 结果 |
|---|---|
| `flutter analyze` | No issues found |
| `flutter test` | 51 / 51 通过（新增 16 个） |
| 轮播 | 真机间隔 9 秒两次截图：标题 0342 → 3311，圆点第 1 → 第 2 |
| 详情页 | 真机截图 + 4 个组件测试（首播季选择、切季换列表、播放参数、缺失条目） |
| 取色 | 真实 PNG 解码后取样，纯绿图取到的绿色分量最大 |

演示库的限制：5,000 条种子只有电影，海报路径是 `/demo/*` 占位文件，所以截图里看不到图片，也看不到分季分集与演职员；这两块由组件测试与解析测试覆盖。

## 12. 批次 A + B：安全网与可交付闭环（2026-12-09 续）

对应 [10-ui-migration-review-and-plan.md](10-ui-migration-review-and-plan.md) 第 2 节的批次 A、B。目标是先把闸门和交付链路补齐，再继续铺阶段 3/4 的页面。

### 12.1 批次 A：安全网与契约收口

**CI 与版本固定**

- `.github/workflows/ci.yml` 新增 `flutter` 任务（Windows）：`flutter pub get` → `flutter analyze` → `flutter test`。Dart 改动从此能让 PR 变红。
- 新增 `app/.flutter-version`（`3.50.2`，对应 Dart 3.14），CI 与本地用同一份版本文件；`release.yml` 的三平台 Flutter 构建也读它。
- 三个平台的 `flutter build` 放在 `release.yml`（PR 只跑 Windows 的分析与测试，避免每次 PR 都下载三套工具链）。

**Go 契约测试**

新增 `internal/ui/events_test.go`：

| 用例 | 覆盖 |
|---|---|
| `TestSessionExchange` | 错误 launch key 403；正确 key 换到 `{token, api_level}`；Bearer 令牌无需 Cookie 访问 API |
| `TestSnapshotEvents` | 快照包含 6 种事件（status / now_playing / scrape / trakt / library / config）；`Status` 只取一次；library 携带 revision |
| `TestEventsStreamPush` | 真实 SSE 端点先收快照，再收到 backend 发布的事件，payload 原样到达 |
| `TestEventHubOverflowSignalsResync` | 队列满后不再静默丢弃，`resync` 信号到达，已排队事件保留 |
| `TestSubscribeFuncForwardsResync` | 守护进程 hub → 服务端 hub 的 `SubscribeFunc` 桥接保留 `resync` 语义 |

**事件发布点补齐**

- `library` 事件：扫描结束、扫描进度（2 秒节流）、手动识别完成、元数据修复结束、标记已看/未看、影库增删改。载荷为 `{revision, ids}`，revision 单调递增，空 ids 表示整体重载。
- `config` 事件：配置文件重载并应用后发布，界面据此重新拉取 `GET /api/config`。
- 连接快照补齐 `trakt` / `library` / `config`，并且 `Status` 只调用一次，避免 status 与 now_playing 取自两个时刻。
- 队列溢出改为 `resync`：订阅者自己的队列满时发 `resync` 并立即重发快照；守护进程 hub 溢出时经桥接把 `resync` 送到 SSE 处理器，同样重发快照，不再有静默缺口。

**Flutter 侧**

- `providers.dart` 的 `_dispatch` 补 `trakt`（新增 `traktStatusProvider`）与 `resync`（使 config 与 library 缓存失效）；`library` 事件改为自增 `libraryRevisionProvider`，不再用 `invalidate` 重置为 0。
- `main.dart` 去掉三处硬编码 `'zh'`：等待页、版本不匹配页、超时页统一使用 `_language`，初始为 `auto`（跟随系统），握手后用 `Bootstrap.onLanguage` 采纳守护进程的 `ui.language`；版本检查移到语言采纳之后，错误页也跟随守护进程语言。
- `app/README.md` 重写：构建、联调、首次构建的开发者模式/管理员权限、版本固定、`ui-<tag>/` 产物布局。

### 12.2 批次 B：可交付闭环

**三平台启动器**

- `internal/instance/uilauncher.go`：`UIExecutable(exePath, shell, version)` 按 `ui.shell` 解析：`web` 永远返回空（旧网页行为不变）；`auto`/空 与 `flutter` 在 `ui-<tag>/` 存在时返回界面程序，否则回落浏览器；查找顺序为可执行文件旁 → 系统安装位置（Linux `/usr/lib/meowflix`，macOS `/usr/local/lib/meowflix`）。
- 平台程序名：Windows `meowflix_ui.exe`；Linux `meowflix_ui`；macOS `meowflix_ui.app/Contents/MacOS/meowflix_ui`（与 `AppInfo.xcconfig` 的 `PRODUCT_NAME` 一致）。
- `spawnui_windows.go` / `spawnui_other.go`：以 `--config <绝对路径> --route /settings` 启动；Windows 加入按配置命名的 kill-on-close 作业。
- 实例记录新增 `version` / `shell` / `exe` 字段，双击 `meowflix.exe` 时无需再问守护进程即可解析界面目录；旧记录没有这些字段时保持原有网页路径。
- 守护进程 `openSettings` 与托盘菜单优先走 Flutter；启动失败或目录缺失时回落到现有 WebView2 / 浏览器路径。

**更新器**

- `internal/update/shell.go`（新增）：
  - `Install` 同一次下载里把 `ui-<tag>/` 解到可执行文件旁（zip 与 tar.gz），并防止路径穿越与符号链接；老版本压缩包没有该目录时跳过，不报错。
  - `EnsureShell`：启动时发现 `ui-<tag>/` 缺失且安装目录可写，就下载本版本压缩包补齐（覆盖“旧更新器只解出单个二进制”的升级路径）。
  - `PruneShellDirs`：启动时删除版本不匹配的 `ui-*/`；仍被占用的目录留到下次启动。
  - `ShellInstalled` / `ShellDirWritable`：判断自愈是否需要执行。
- 守护进程 `Run` 在首次配置加载后执行清理与后台自愈；`ui.shell: web` 时不做自愈。

**发版与安装包**

- `release.yml` 新增 `flutter` 任务：Windows x64、Linux amd64/arm64（`ubuntu-24.04-arm`）、macOS 各自原生构建，产物上传为 `ui-<goos>-<goarch>/ui-<tag>/`。
- `binaries` 任务下载界面产物并放进每个压缩包；Windows ARM64 复用 x64 界面（系统模拟），macOS 两个架构共用通用包。
- Windows NSIS：安装 `ui-*`，卸载经 `FindFirst/FindNext` 删除所有 `ui-*` 目录。
- Linux nfpm：新增 `dist/nfpm/ui` 树，安装到 `/usr/lib/meowflix/`。
- macOS pkg：界面装到 `/usr/local/lib/meowflix/ui-<tag>/`。

### 12.3 验证

| 检查 | 结果 |
|---|---|
| `go build ./...` | 通过 |
| `go vet -unsafeptr=false ./...` | 通过 |
| `go test -count=1 ./...` | 全部包通过（新增 12 个 Go 用例：ui 5、instance 2、update 5） |
| `flutter analyze` | No issues found（Flutter 3.50.2 / Dart 3.14.2） |
| `flutter test` | 51 / 51 通过 |
| `ui.shell: web` 行为不变 | `TestUIExecutableRespectsShell`：即使 `ui-<tag>/` 存在也返回空，走原网页路径 |
| 事件溢出收敛 | `TestEventHubOverflowSignalsResync` + `TestSubscribeFuncForwardsResync` |
| 更新器解界面 | `TestInstallExtractsShell`、`TestInstallRejectsShellTraversal`、`TestEnsureShellDownloadsCurrentVersion`、`TestExtractShellPreservesSymlinks`、`TestExtractShellRejectsEscapingSymlink` |

### 12.4 未验证与已知限制

- 本机完成了 `flutter analyze` / `flutter test`，但没有在三个平台实际执行 `flutter build` 和发版流程；`release.yml` 的三平台构建要等第一个 tag 才能实测。本机尝试 `flutter build windows --release` 时 Flutter 要求启用 Windows 开发者模式（插件符号链接），因此没有生成本地产物；CI 的 `windows-latest` 与 `app/README.md` 已覆盖这一前提。
- `ubuntu-24.04-arm` runner 与 macOS 通用二进制按当前 Flutter 默认行为选择，若 runner 标签或产物布局有变，需要按实际调整。
- Windows ARM64 依赖系统模拟运行 x64 界面；ARM64 原生 Flutter 构建仍按 06 文档的结论留待阶段 0 判据确认。
- 阶段 0 的其余判据（中文字体、输入法、窗口行为、事件流恢复实测、体积、macOS/Linux PoC）仍未执行，属于批次 C。

## 13. 批次 C（进行中）：事件流恢复与体积实测（2026-12-09 续）

批次 C 是阶段 0 的技术风险闸门。先把本机能自动验证的两项做完，其余需要目视/其他平台的项目列入待办。

### 13.1 事件流恢复：发现并修复

**复现**：在隔离实例（`dist/local/meowflix.yaml`）上把 `ui.listen` 从 `127.0.0.1:18197` 改成 `18198`。守护进程正常热重载并在 18198 监听，实例记录也更新为 18198，但界面进程仍停留在 `SynSent 127.0.0.1:18197`，永远不会恢复——它只用握手时的固定 `Session.baseUrl` 重连，令牌也是旧的。

**根因**：`EventStreamController._connect` 只重建 SSE 客户端，不重读 `.meowflix-instance.json`；`ui.listen` 改端口、守护进程重启换新令牌/启动密钥这两种情况都恢复不了。

**修复**（`app/lib/core/providers.dart`、`bootstrap/bootstrap.dart`、`core/api/api_client.dart`）：

- `Session` 增加 `configPath`，`baseUrl` 改为可变；`ApiClient` 增加 `setBaseUrl`。
- 每次（重）连都重新读取实例记录：URL 变了就更新客户端地址，再用新的启动密钥调用 `POST /api/session` 换令牌（5 秒超时），最后建立 SSE。
- 用 `_generation` 序号丢弃过期的异步连接，防止旧请求覆盖新连接；`dispose` 时递增序号。

**验证**：同一个界面进程 `PID 38496`，把监听端口 18197 → 18198 → 18197 来回切换，连接依次变为 `Established → 18198`、`Established → 18197`，界面无需重启。

**Windows 说明**：守护进程退出时，kill-on-close 作业会关闭界面进程，所以“守护进程重启后界面自己重连”在 Windows 上不会发生（这是设计行为）；上述修复覆盖 `ui.listen` 改端口，以及 Linux/macOS 上界面存活时的守护进程重启。

### 13.2 压缩包体积

| 项 | 数值 |
|---|---|
| 界面目录文件数 | 15 |
| 未压缩 | 28.0 MB |
| zip（Optimal） | 11.6 MB |

在 06 文档预估的“十几到二十几 MB（压缩后）”范围内，偏小。

### 13.3 部署到实际安装目录

- 备份旧程序：`D:\ProgramData\meowflix\meowflix.exe.bak-20261209-195441`
- 新程序：`D:\ProgramData\meowflix\meowflix.exe`（`v0.0.0-local`，SHA256 `4c15cd26…`）
- 界面：`D:\ProgramData\meowflix\ui-v0.0.0-local\`（`data/app.so` 与构建产物一致）
- 以该目录的 `meowflix.yaml` 启动后：监听 `127.0.0.1:18096`，界面进程自动拉起并建立事件流连接，Emby 会话恢复（同一设备 ID）。
- 注意：构建版本是 `v0.0.0-local`，更新检查会提示 `v1.5.21.1207` 可用；`auto_install` 未开启，不会自动替换。

### 13.4 批次 C 剩余（未完成）

- 中文字体（无日文字形、粗细一致）、中文输入法：需要目视/输入实测。
- 窗口行为：拖拽、缩放、最大化到工作区、Snap、多显示器不同缩放。
- macOS、Linux PoC 构建与启动；Windows ARM64 可行性。
- 守护进程重启后的事件流恢复（Linux/macOS 上界面存活时的路径），需要在对应平台实测。

### 13.5 Windows 输入法与窗口行为实测（2026-12-09 续）

为了让输入法有真实的输入目标，这一轮先落地了批次 D 的第一项：搜索页。

- `app/lib/features/search/search_page.dart`：`/search?q=` 关键词搜索，300ms 防抖；输入法组合期间（`composing` 有效）不触发搜索，避免替换路由打断候选框；回车提交；结果网格复用 `MediaCard`。
- `onEditingComplete: () {}` 与 `selectAllOnFocus: false`：Flutter 在 Windows 上默认会在 `TextInputAction.search` 时失焦，并在重新聚焦时全选文本；这两项让回车后光标留在原位、可以继续改词。
- 新增 `test/search_page_test.dart` 两个组件测试；`flutter test` 53/53。

实测结果（Windows 11，微软拼音，双显示器 150% / 125%）：

| 项 | 结果 |
|---|---|
| 输入法组词与候选 | 通过：候选框跟随光标，选词后只插入一次，无乱码 |
| 中英切换、退格、中文标点 | 通过 |
| 回车提交 | 通过：结果正常，光标保留，不再全选 |
| 搜索数据 | `星际` 5 条、`星际穿越` 2 条、`的` 478 条（直连 API 核对） |
| 窗口拖拽 | 通过：标题栏拖拽移动约 +108,+53 |
| 窗口缩放与最小尺寸 | 通过：请求 400×300 被夹到 960×600（代码里的 `minimumSize`） |
| 最大化 / 还原 | 通过：最大化铺满工作区，还原回 1280×800 |
| Snap | 通过：Win+← / Win+→ 分别贴左/右半屏；Snap Assist 会短暂抢焦点，属系统行为 |
| 多显示器不同缩放 | 通过：窗口从 144 DPI 移到 120 DPI 显示器再移回，DPI 与布局都正常，无溢出 |

中文字体的“无日文字形、粗细一致”仍需逐字目视；macOS / Linux / ARM64 仍按用户要求暂不验证。

## 14. 批次 D：本地播放控制与正在播放进度（2026-12-09 续）

### 14.1 后端

- `playback.NowPlaying` 增加 `paused`，本地播放与投屏共用同一种状态结构。
- `app.PlayLocal` 现在记录 `itemID / title / player / position / duration / paused`；进度协程每 5 秒读取播放器位置并更新快照，结束前先清空本地会话，再回调 `onDone`，事件里就是“空闲”。
- `App.LocalNowPlaying()` 返回本地播放快照；`App.LocalPlaystate()` 支持 `PlayPause | Pause | Resume | Stop | Seek`，转成 `player.Control` 发给 mpv/VLC 等。
- `Daemon.nowPlaying()` 优先投屏会话，否则回退本地播放；`publishNowPlaying()` 在开播、每 3 秒保存进度和结束时推送 `now_playing` 事件。
- 新接口 `POST /api/local/playstate`，body `{command, position}`；命令白名单校验，成功返回最新 `Status`。

### 14.2 Flutter

- `MediaSource` 增加 `playstate(command, position)`、`setWatched(id, watched)`、`setFavorite(id, favorite)`；`LocalSource` 分别调用 `/api/local/playstate`、`/api/local/watched`、`/api/local/favorite`。
- `NowPlayingBar` 改为有状态组件：播放/暂停、停止、拖动进度（拖动中先本地预览，松手才发 Seek），显示当前位置与总时长；`now_playing` 为 `null` 时整条隐藏。
- `_dispatch` 把 SSE 对 `null` 的包装（`{"value": null}`）还原为空闲状态，避免播放结束后留下一条空标题的播放条。
- 新增 i18n：`shell.pause` / `shell.resume` / `shell.stop`。

### 14.3 验证

| 检查 | 结果 |
|---|---|
| `go vet -unsafeptr=false ./...` | 通过 |
| `go test -count=1 ./...` | 全部包通过 |
| `flutter analyze` | No issues found |
| `flutter test` | 53 / 53 通过 |
| `POST /api/local/playstate` 空闲 | 503（nothing is playing locally），白名单外命令 400，合法命令 200（新增 `TestLocalPlaystateRoute`） |
| 真实播放 | 用户实测通过：播放条正常出现，暂停/继续同步，拖动 Seek 正常 |

### 14.4 详情页：已看与收藏

- 详情页播放按钮旁新增「标记已看/标记未看」和「收藏/取消收藏」两个按钮，复用 `MediaSource.setWatched` / `setFavorite`（`POST /api/local/watched`、`/api/local/favorite`）。
- 点击后先乐观更新按钮文案与图标，请求失败回滚并弹出错误；守护进程的 `library` 事件会让详情页重新拉取，服务端状态最终覆盖本地状态。
- 新增 i18n：`detail.markWatched` / `detail.markUnwatched` / `detail.favorite` / `detail.unfavorite`。
- 组件测试覆盖：点击后调用 `setWatched('7', true)`、文案变为「标记未看」；收藏同理变为「取消收藏」。`flutter test` 54/54。

## 15. 批次 D：合集视图（2026-12-09 续）

- `MediaSource` 增加 `collections()` 与 `collection(id)`；`LocalSource` 接 `/api/local/collections` 与 `/api/local/collection/{id}`，新增 `MediaCollection` 模型（合集 + 电影列表）。
- 合集伪条目的 type 保留为 `collection`（此前被映射成 `movie`），便于界面区分；`MediaCard` 仍按海报渲染。
- `/collections` 不再复用普通网格（以前会落到默认查询，显示整个媒体库），现在走 `collectionsProvider`，显示合集网格；点击进入 `/collection/:id`。
- `CollectionPage` 显示合集名与其中的电影，复用 `MediaCard`，点击电影进详情；`library` 事件会让网格和合集页原地刷新。
- 路由新增 `/collection/:id`；首页合集货架仍跳到合集网格。
- 验证：API 实测 77 个合集，首个合集 2 部电影；`flutter analyze` 无告警，`flutter test` 56/56（新增合集解析与页面组件测试）。
- 未做：合集编辑（改名、排序、增删成员）还没有后端接口，留到后续批次。

## 16. 批次 D：详情页版本 / 音轨 / 章节（2026-12-09 续）

- 新增模型 `MediaVersion` / `AudioTrack` / `MediaChapter` / `MediaInfo`，`MediaSource.mediaInfo(id, {path})` 接 `GET /api/local/media/{id}?path=`；ffprobe 不可用时返回空，界面自动隐藏整块。
- `MediaSource.play` 增加 `path`（文件版本）与 `audio`（1-based 音轨序号），`LocalSource` 把它们并入 `/api/local/play` 请求；剧集卡片的播放不带这两个参数，只有详情页主播放按钮使用当前选择。
- 详情页新增媒体选项块：
  - 版本：多于一个文件时显示 ChoiceChip，切换后重新拉取该文件的音轨与章节；
  - 音轨：多于一条时显示下拉框，标签为「语言/标题 + 编码 + 声道 +（默认）」；
  - 章节：横向卡片条，显示章节标题与 `H:MM:SS` 时间（只展示，不跳转）。
- 新增 i18n：`detail.versions/audio/chapters/chapter/default/audioTrack`。
- 验证：item 14000 实测 2 条音轨、32 个章节、probe ok；`flutter analyze` 无告警，`flutter test` 59/59（新增媒体信息解析、选项渲染、版本选择后播放参数的测试）。
- 未做：章节点击跳转（需要给 `/api/local/play` 增加起始位置参数）；合集编辑仍缺后端接口。

## 17. 代码审查修复：P0 发布链路与更新器安全（2026-12-09 续）

对应 [11-ui-migration-code-review.md](11-ui-migration-code-review.md) 的 P0。

### 17.1 发布产物（H1）

- Flutter 任务先 `tar -czf ui-<os>-<arch>.tar.gz ui-<tag>` 再上传；`binaries` 下载后 `tar -xzf` 进压缩包。`upload-artifact` 会丢文件权限与符号链接，tar 包把可执行位和 macOS framework 链接完整带过去。
- 最终 zip / tar.gz / .deb / .rpm / .pkg 都从带权限的目录生成；Linux / macOS 的 `meowflix_ui` 不再是 0644。

### 17.2 macOS 架构（H2）

- 不再声称通用界面：Flutter 任务只在 Apple Silicon 上构建 macOS 界面，`darwin/amd64` 包不再复用 arm64 界面（没有界面，回落内嵌网页）。
- 通用 `.pkg` 仍包含两个架构的 Go 守护进程；postinstall 在 Intel Mac 上删除 `/usr/local/lib/meowflix/ui-*`，让回落行为明确。
- 06 / 07 / `README-macOS.txt` 已同步说明「界面仅 Apple Silicon」。

### 17.3 自愈与清理（H3、H4）

- 新增 `internal/uidir`：`ui-<version>/` 的命名、平台可执行文件路径、系统安装目录只在这里定义，`instance` 与 `update` 都改用它（同时解决可维护性条目 12）。
- `ShellInstalled` 改为确认目录里确实存在当前平台的界面可执行文件；残缺目录不再阻止自愈。
- `installShellDir` 先复制到同目录的 `.tmp-*`，再删除旧目录并 `rename`，中断不会留下「看起来已安装」的半成品。
- `PruneShellDirs` 只删除包含界面可执行文件的 `ui-*` 目录；`ui-assets/`、`ui-old/` 之类无关目录不会被碰。
- `copyTree` 改为逐文件显式关闭句柄。

### 17.4 闸门与打包细节（M2、M3、L6）

- 打 tag 时 `release.yml` 的 Flutter 任务先跑 `flutter analyze` + `flutter test`，再构建。
- Linux 包声明 GTK / lzma 依赖（deb：`libgtk-3-0`、`liblzma5`；rpm：`gtk3`、`xz-libs`）。
- NSIS 卸载改为每次删除后重新 `FindFirst`，避免枚举中途删除导致旧 `ui-*` 残留，并加 50 次上限。
- `release.yml` 顶层权限降为 `contents: read`，只有 `release` 任务持有 `contents: write`。
- macOS 卸载说明补上 `/usr/local/lib/meowflix`。

### 17.5 验证与未做

- 新增 uidir 测试 3 个、更新器测试 2 个（残缺目录不算已安装、无关 `ui-assets` 不被删）；`go build ./...` / `go vet` / `go test ./...` 通过。
- 未做：真实 tag 发版验证（需要推 tag 后在 Linux/macOS 上解包确认）；nfpm 对整棵树强制 0755 的低优先级问题仍保留。

## 18. 代码审查修复：P1 功能回退（2026-12-09 续）

### 18.1 搜索覆盖所有类型（H5）

- `MediaSource` 新增 `search(query)`，`LocalSource` 改打 `/api/local/search?q=`，该接口同时查电影、剧集和分集（旧网页用的就是它）。搜索页不再走 `/api/local/items?search=`（那个接口缺省只查电影）。
- 类型页（`/genre/:name`）此前也只有电影：`LocalSource.items` 在「kind 为空 + genre 非空」时分两次请求 movie / series，合并后按评分排序再分页，和旧网页一致。
- 测试：新增一个 JSON 适配器，验证搜索返回剧集、类型页合并两种类型并按评分排序。

### 18.2 滚动中刷新不再丢（H6）

- `GridNotifier.refresh()` 在 `_busy` 时不再直接返回，而是记 `_pendingRefresh`；在途的 `loadMore()` 结束后补跑一次刷新，并用刷新后的 state 覆盖旧数据。
- 测试：用一个受控的 `_SlowSource` 在请求未完成时触发 refresh，确认会再发一次请求且最终显示新数据。

## 19. 代码审查修复：P2 契约对齐（2026-12-09 续）

- **M4 重连校验 `api_level`**：`ApiClient.createSession` 现在返回 `api_level`；事件流重连发现与 `Session.apiLevel` 不一致时不再发送旧请求，状态变为 `versionMismatch`，状态条显示「版本不匹配」。
- **M5 Unix 孤儿界面**：实例记录消失（守护进程退出或更新）超过 45 秒时界面进程 `exit(0)`；Windows 仍由 kill-on-close 作业负责。
- **M6 `library` revision / ids 对齐**：界面采纳服务端 revision（服务端重启归零也会触发刷新），并按事件里的 `ids` 只失效对应的详情页；`resync` 不再手动加 revision，等快照里的权威值。守护进程的 revision 在没有订阅者时也递增（L1）。
- **M7 合集 404**：`LocalSource.collection` 把 404 映射成 `null`，页面显示「条目不存在」而不是「加载失败」。
- **M9 播放条错误**：暂停/停止/拖动失败时弹出 SnackBar，不再静默吞掉。
- **M10 暂停状态对账**：`player.Handle` 增加 `Paused()`。mpv 读取观察到的 `pause` 属性，VLC 读取 status.xml 的 `state`；`LocalPlaystate` 先问播放器真实状态再决定 Pause/Unpause，用户用播放器快捷键暂停后不会发反方向命令。MPC/PotPlayer/generic 仍报 unknown，退回最后命令的乐观值。
- **M11 id 解析**：本地接口要求数字 id；非数字 id 在发请求前抛 `ApiException`，不再发送 `{"id": null}` 换一个 400。
- 测试：VLC 暂停状态测试、合集 404 与非数字 id 测试；`go test ./...`、`flutter test` 64/64 通过。
- 未做：**M8**（`scrape` / `trakt` / `config` 事件的消费者）随批次 E 的设置页一起补；L2/L3/L4/L5 等低优先级项留待后续。

## 20. 代码审查修复：P3 可维护性（2026-12-09 续）

- **目录规则收敛**（P3-12，已在 17.3 落地）：`internal/uidir` 是 `ui-<version>/`、平台可执行文件名和系统安装目录的唯一来源，`instance` 与 `update` 不再各写一份。
- **能力位改读来源**（P3-13）：`sourceCapsProvider` 改为 `ref.watch(mediaSourceProvider).caps`，不再从 `status.local` 猜；`LocalSource.caps` 从死代码变成入口开关的依据。
- **`_Message` 去重**（P3-13）：五个页面里的同一份空态/错误组件提取为 `core/widgets/message_view.dart`，页面改为 `MessageView`。
- **播放状态模型化**（P3-14）：新增 `NowPlaying`（`item_id/title/player/position/duration/paused`）及 `fromJson` 测试；`nowPlayingProvider` 从 `Map<String, dynamic>?` 改为类型化 Notifier，播放条不再按字符串取字段，字段改名会在解析测试里报错。
- **网格注释**（P3-15）：`GridNotifier` 的注释不再声称「只保留可见单元格」，改为如实说明列表在 provider 生命周期内驻留、海报由图片缓存 LRU 管理。`autoDispose` 本次未改（会牵动分页状态与现有测试），留作后续。
- **未做**：`detail_page.dart` 拆分、音频语言表移出 widget 并进 i18n、07 文档按批次重构；这些不影响功能，留待单独整理。
- 验证：`flutter analyze` 无告警，`flutter test` 65/65 通过。

## 21. 批次 E：设置表单（2026-12-09 续）

- 新增 `ConfigDocument`（`GET /api/config` 的 config/exists/parse_error/revision），`configProvider` 改为类型化且 autoDispose。
- 新增 `SettingsTab` 基类与 `SettingsDraft`：按分类只克隆自己负责的 section，记录基线判断 dirty；保存时把 section 连同加载时的 `revision` 发给 `PUT /api/config`，409 显示「配置文件已被其他窗口修改」，未保存时收到新配置只提示、不覆盖用户编辑。
- 新增通用控件：`SettingsSection` / `SettingsField` / `SettingsTextField` / `SettingsToggle` / `SettingsSelect` / `SettingsSaveBar` / `SettingsNotice`。
- 已实现分类：
  - **常规**：`ui.enabled/listen/theme/language/nav/shell`，`log.level/file/mask_sensitive`，`tray.enabled/icon`；
  - **播放**：`players.default/fullscreen/exe`（mpv/VLC/MPC-HP/PotPlayer/generic 路径），`playback.path_check/one_instance`；
  - **媒体服务器**：`server.enabled/type/address/username/password/api_key/device_name/skip_tls_verify`；
  - **媒体库**：`library.genre_shelves/ambient/top_fade/genre_rows/nav_genres`（列表用逗号编辑）；
  - **更新**：`update.*` 字段 + 当前版本/最新版本/可安装/说明 + 「检查更新」「安装更新」按钮；
  - **关于**：状态、版本、commit、构建时间、配置路径、API 级别、本地条目、连接状态、提示与错误，以及「重新加载配置」。
- 设置页右侧不再每题都显示状态卡；状态卡只属于「关于」。刮削分类暂显示占位提示。
- 编辑 `ui.listen` 保存后，守护进程会先返回响应再关闭旧服务；界面用事件流重连续航（13.1）。
- 验证：`flutter analyze` 无告警，`flutter test` 69/69（`SettingsDraft` 3 个单测 + 通用页组件测试）。
- 未做：刮削分类与进度、Trakt 设备授权、日志查看；`config` / `scrape` / `trakt` 事件仍未作为数据源消费（M8），随后续设置页补。

## 22. 批次 E：刮削分类与扫描进度（2026-12-09 续）

- 新增类型化模型 `ScrapeStatus` / `ScrapeSettings` / `LibraryFolder`；`scrapeStatusProvider` 从 `Map` 改为类型化 Notifier，`scrape` 事件现在真正被解析消费（审查 M8 的 scrape 部分），不再只是写进一个没人读的 map。
- 新增 `scrapeSettingsProvider`（`GET /api/library/settings`）与 `librariesProvider`（`GET /api/libraries`）。
- 刮削分类页 `scrape_page.dart`：
  - **TMDB**：API Key（留空保留现有，显示已配置/未配置）、API 地址、图片地址、元数据语言、写 NFO、下载图片；保存走 `PUT /api/library/settings`。
  - **媒体库目录**：列出 5 个现有目录（名称/路径/类型/启用开关），支持扫描单个目录、删除（带确认）和新增目录（名称/路径/类型）。
  - **扫描**：扫描全部、取消、修复元数据；显示索引计数（电影/剧集/分集）、阶段（扫描目录/匹配/写入）、进度条、已匹配/失败、当前文件，以及识别/修复后台任务的进度；TMDB 未配置时给出提示。
  - 进度完全来自 `scrape` 事件（守护进程每 2 秒节流 + 开始/结束/识别/修复发布），页面不轮询。
- 验证：`flutter analyze` 无告警，`flutter test` 74/74（新增 ScrapeStatus/ScrapeSettings/LibraryFolder 解析测试与刮削页组件测试）。
- 未做：未匹配列表与手动匹配界面、目录选择器（当前手输路径）、Trakt 设备授权、日志查看；`config` / `trakt` 事件的消费者仍待补。

## 23. 批次 E：Trakt 设备授权（2026-12-09 续）

- **轮询下沉到守护进程**：`TraktStartDevice` 拿到 device code 后启动后台轮询（按 Trakt 给的 interval，`slow_down` 时退避），授权成功/过期/拒绝都通过 `trakt` 事件发布；界面不再调用 `/api/trakt/device/poll`（旧网页仍可用该端点）。
- `ui.TraktStatus` 增加 `device_code / user_code / verification_url`：授权进行中时状态里带出挑战，页面刷新或重新打开都能继续显示，不需要重新申请。
- 更换 Trakt 凭据或断开连接会清掉进行中的挑战。
- Flutter 新增类型化 `TraktStatus`，`traktStatusProvider` 改为解析 `trakt` 事件（审查 M8 的 trakt 部分）。
- 设置页新增 **Trakt** 分类：
  - 填写并保存 Client ID / Client Secret（Secret 已设置时留空保留）；
  - 「开始授权」→ 显示等待提示、授权码（大字）、「打开授权页面」（`url_launcher` 外部浏览器）；
  - 授权成功后事件把状态改为已连接，页面显示「断开连接」；
  - 未配置时提示先保存凭据，错误通过提示条显示。
- 验证：`flutter analyze` 无告警，`flutter test` 77/77（TraktStatus 解析、等待授权页、已连接页组件测试）。
- 本机 Trakt 未配置凭据，因此没有发起真实授权；真实 Trakt 授权需要用户填写 Client ID / Secret 后走一遍。
- 未做：日志查看；`config` 事件的负载消费（仍在每次事件后 `invalidate` 重新拉取）；未匹配列表与手动匹配。

## 24. 批次 E：日志查看（2026-12-09 续）

- `ui.Backend` 增加 `LogTail(lines)`；新路由 `GET /api/log?lines=N`（默认 200，上限 2000）返回 `{text}`。实现只读取日志文件末尾最多 256 KiB 并丢弃不完整的第一行，避免大日志把整个文件读进界面；日志走控制台（未配置 `log.file`）时返回 503 并说明原因。
- Flutter 新增 `logProvider`（autoDispose），「关于」页增加「最近日志」卡片：等宽字体、可选中复制、240px 高可滚动区域，带「重新加载」。
- 配置热重载冲突提示此前已完成（`revision` 409 + 提示条），至此批次 E 的「日志查看、配置热重载冲突提示」两项都齐了。
- 验证：Go 侧新增 `TestLogTailRoute`；本机 `GET /api/log?lines=5` 返回 640 字符；`flutter analyze` 无告警，`flutter test` 78/78（新增 About 页状态 + 日志组件测试）。
- 批次 E 剩余：刮削页的未匹配列表 / 手动匹配；`config` 事件仍只做 invalidate（M8 的 config 部分）。

## 25. 批次 E：未匹配条目与手动匹配（2026-12-09 续）

- 新增 `UnmatchedItem` / `ScrapeHit` 模型；`unmatchedProvider` 并行拉取 `state=unmatched` 与 `state=failed` 两类条目（各上限 80），`scrapeSearchProvider` 走 `/api/scrape/search`。
- 刮削页新增「未匹配条目」卡片：海报缩略图、标题、年份与状态（未匹配 / 匹配失败）、「匹配」按钮；列表为空时显示「没有待匹配条目」。
- 「匹配」弹窗：预填条目标题，回车或点搜索查 TMDB，结果列表带海报/年份/简介；选中后 `POST /api/scrape/match {id, tmdb_id}` 把工作交给后台识别队列，弹窗关闭并提示「已加入识别队列」。
- `library` 事件会失效未匹配列表和媒体库列表，扫描/识别结束后无需手动刷新；识别进度继续显示在扫描卡里。
- 验证：`flutter analyze` 无告警，`flutter test` 79/79（UnmatchedItem/ScrapeHit 解析、刮削页未匹配卡片组件测试）。本机媒体库当前 0 个未匹配/失败条目，因此弹窗的真实 TMDB 搜索未在实例上走一遍。

## 26. 审查 M8 收口：消费 `config` 事件负载（2026-12-09 续）

- 新增 `configDocProvider`：连接快照里的 `config` 事件带完整 `configDoc`，现在被解析并保存；`configProvider` 优先返回这份推送文档，不再额外发一次 `GET /api/config`。
- 配置重载的 `config` 事件是空对象：清除推送文档并让 `configProvider` 重新读一次文件，保证设置页看到的是刚应用的配置。
- 设置页保存/手动重新加载后会主动清掉推送文档再拉取，避免「保存后读到旧快照」。
- 至此 M8 的三个事件消费者都齐了：`scrape`（扫描/识别进度）、`trakt`（设备授权与连接状态）、`config`（配置文档）。
- 验证：`flutter analyze` 无告警，`flutter test` 81/81（新增 ConfigDocument 解析与「推送文档跳过 HTTP」测试）。

## 27. 审查收尾：favorite 事件、SSE 写超时、详情选择复位（2026-12-09 续）

- **收藏走 Backend（补齐事件发布）**：`localFavorite` 不再直接写 store，改为 `Backend.LocalFavorite`；守护进程保存后 `publishLibrary(itemID)`，详情页的乐观状态和列表里的收藏货架都会被 `library` 事件纠正/刷新（与 `LocalWatched` 一致）。
- **SSE 写超时（L3）**：事件流在每次发送事件/心跳前 `http.NewResponseController(w).SetWriteDeadline(30s)`；不读数据的客户端不会再让发送 goroutine 永久阻塞。
- **详情选择复位（L4）**：
  - 切换到另一个条目时清空 `_versionPath` / `_audio`，不会把上一部片的版本/音轨带到新条目；
  - `_MediaOptions` 在切换版本、探测尚未返回时保留上一次成功的信息，选项区不再整块闪没再出现。
- **L5 的收敛**：收藏/已看现在都会触发 `library` 事件，详情页重新拉取后以服务端值为准。
- 验证：Go 侧新增 `TestLocalFavoriteRoute`；`go test ./...`、`flutter analyze`、`flutter test` 81/81 通过。

## 28. 按 12 组件设计文档优化界面（2026-12-09 续）

- **令牌与主题**（`core/theme/tokens.dart`）：按 [12-ui-component-design.md](12-ui-component-design.md) 补齐页面组 / 舞台组 / 语义组颜色、字号 12–40、间距 4–64、圆角 6/10/14、控件高 36、顶栏 56、播放条 72、120/220ms 与 `Cubic(0.16,1,0.3,1)`；`copyWith` 从 `=> this` 改为真正的覆盖，`lerp` 覆盖所有字段。
- **主题**：新增 `textTheme`（正文 15/1.6，标题 600）、按钮主题（36px、pill、1px 描边；主按钮 accent）、芯片主题（28px、paper-3、12px）、输入框主题（36px、1px muted 描边、6px 圆角、焦点 accent）、开关、分隔线、滚动条、页面切换；舞台颜色作为 `MeowTokens` 的独立字段，不随明暗变化。
- **组件**：
  - 海报卡：2:3、10px 圆角、标题 13/600、数字 12 灰色 + tabular-nums，悬浮上浮 2px（220ms ease-out），徽标 22px、进度 3px；元信息不再用 `·` 连接。
  - 网格统一为 168px / 16 / 24（`core/widgets/meow_grid.dart`），浏览、搜索、合集共用。
  - 空态 / 错误态：`MessageView` 改成 `.state` 面板（paper-2、14px 圆角、17px 标题、最大 48ch 说明）。
  - 正在播放条：72px、paper-2、顶部 1px 分隔、标题 13/600、时间 12 tabular、滑块 accent；去掉「正在播放 · 标题」的点连接。
  - 设置表单：字段标签 13/600、提示 12、输入/下拉 36px、保存条贴底并带顶部分隔。
  - 详情页：标题 28/600、评分/年份/时长/状态用 12 间距的 Wrap（数字 tabular）、类型改为芯片；播放按钮走主题；剧集行按 `.list-row` 重排（160px 剧照、集号 44px 内联同色、标题 15/600、13px 简介、上下边框）；季节芯片 28px。
  - 首页舞台：标题 40/600、舞台色 scrim / ink、元信息 12 间距；顶栏 56px、导航项 36px、来源徽标 28px。
- 验证：`flutter analyze` 无告警，`flutter test` 83/83（新增令牌 `copyWith` 与主题测试；详情页元信息断言改为独立字段）。
- 未做：局部间距仍有字面量；设置分类仍用侧栏列表而非 `.cat-row`；`docs/ui-preview/` 是设计源文件，未改动。

## 29. 可选云母材质与沉浸式顶栏（2026-12-09 续）

### 29.1 `ui.backdrop: off | mica`

- 配置新增 `ui.backdrop`（默认 `off`）；`GET /api/status` 增加 `backdrop` 字段，设置页「常规」增加「窗口材质」下拉，保存后热重载即可切换。
- Flutter 侧引入 `flutter_acrylic`（1.1.4）：
  - `main()` 调 `Window.initialize()`；握手后根据 `status.backdrop` 和系统版本应用效果。
  - `WindowBackdrop.isSupported` 要求 Windows 且 build ≥ 22621（Windows 11 22H2）；Windows 10 和其他平台自动保持纯色。
  - 主题明暗变化时同步 Mica 的 dark 参数。
- 启用 Mica 时：
  - Scaffold 背景透明；标题栏、顶栏、侧栏、设置侧栏改为 72% 不透明度的 surface；首页与详情页的页面底色改为 62% 不透明度，Mica 从内容缝隙透出。
  - 普通页面/卡片保持实心纸张，保证可读性。
- 本机测试实例已写入 `ui.backdrop: mica`（Windows 11 26300），设置页可随时切回「纯色」。
- 测试：新增 `supportsMicaVersion` 单测；`flutter analyze` 无告警，`flutter test` 84/84。

### 29.2 首页 / 详情页的沉浸式顶栏

- 首页和详情页在顶部时，作品图延伸到窗口顶端，标题栏和顶栏叠在图上：
  - 顶栏背景为 `stageScrim` → 透明的渐变，文字/图标使用 `stageInk` / `stageInk2`，当前项与悬浮态用 `stageChip`；
  - 滚动超过 4px 后顶栏变为毛玻璃：滑过的海报经 `BackdropFilter` 模糊（σ=18），顶栏以 72% 纸面色叠加，保留页面色调；
  - 两种状态都用 Stack 叠放，页面内容始终从 y=0 开始，切换毛玻璃/透明不会让内容跳动。
- 侧栏导航模式不套用沉浸式顶栏（保持原有布局）。

### 29.3 滚动后的毛玻璃顶栏

- 沉浸式页面滚出顶部后，原「实心纸面」改为毛玻璃：`ClipRect` + `BackdropFilter(ImageFilter.blur(σ=18))` 包住整个标题栏/顶栏条，`TitleBar`、`TopNav` 增加 `frosted` 参数，背景使用 `headerBg` 72% 不透明度。
- 与 Mica 共用同一透明度：开启云母时，模糊后的窗口材质与海报一起透出。
- 非沉浸式页面（顶栏不在内容之上）仍用实心背景，不做模糊，避免无意义的绘制开销。

## 30. Lumen 设计落地（2026-12-10）

按 `docs/design/lumen_ui/LUMEN-SPEC.md` 调整 App 视觉；showcase CSS 只作关键片段参考，数值冲突一律取规范，设计文件保持不动。

### 30.1 数值冲突的取舍

| 项目 | showcase CSS | 规范（采用） |
|---|---|---|
| 首页 hero | `clamp(440px,64vh,660px)` | `clamp(500px,72vh,720px)` |
| 禁用态透明度 | `.38` | `1`（换底色，不整体变淡） |
| 阴影 e1 | `rgba(0,0,0,.45)` | `rgba(0,0,0,.40)` |
| 导航毛玻璃 | blur 22 | token §2.7 的 24（规范内部 §4.3 写 22，取唯一数值源） |

规范自身两处不一致也按上表处理；`LumenSizes` 漏了按钮高 32 档，按 §2.4 补 `buttonCompact=32`。

### 30.2 修正设计目录里无法编译的部分

- 浅色板改顶层 `LumenColorsLight`：Dart 不允许类内声明类，原 `LumenColors.Light` 是 16 处编译错误的根因；
- `LumenPalette` 补齐 `hairlineStrong`，覆盖规范 §2.1 全部语义色；组件只从 palette 取色，避免浅色模式下 danger 仍用深色值；
- import 统一用 `material_ui`，与项目 fork 一致。

新增 `app/lib/core/theme/lumen.dart`（tokens / palette / ThemeData）与 `app/lib/core/widgets/lumen.dart`（按钮高光、播放键进度环、分段滑块、三层进度、评分、角标、开关、搜索胶囊、骨架、2:3 海报卡）。`MeowTokens` / `meowTheme` 保留 API 但数值与装配改为 Lumen，避免动到 80+ 现有测试。

### 30.3 页面调整

- 首页：hero 用规范公式；5 段水平渐隐 + 底部 40%→92% 遮罩；标题 32/38；评分改「一星 + 数字」；播放/详情换 `LumenButton`；圆点 5→16；货架边距 `clamp(28,3.2vw,56)`；海报卡统一走 `MediaCard → LumenPosterCard`。
- 详情页：hero `clamp(400px,52vh,530px)`；标题 display；分季 chip 改滑块式 `LumenSegmented`；单集进度 2px 三层条；单集行去掉 1px 分割线，靠留白 + hover 分层。
- 导航：顶栏 68，选中态 `accentSoft` + 金色文字，≥1000px 显示 48 高搜索胶囊与 ⌘K；滚动后毛玻璃 σ=24、顶部遮罩 78%。
- 播放条：3px 三层 `LumenProgress` 替代 Slider，播放/停止换 44 热区图标按钮，时钟用等宽数字。
- 设置 / 连接页：所有 `FilledButton` 换 `LumenButton`，扫描进度换 `LumenProgress`。

### 30.4 验证与偏差

| 检查 | 结果 |
|---|---|
| `flutter analyze` | No issues found |
| `flutter test` | 84 / 84 通过（更新 2 处旧字阶断言与 1 处按钮类型断言） |
| 视觉自检 | widget golden（1600×900）：铜金主按钮、深灰次按钮、2:3 海报与 hero 遮罩均符合；测试环境缺中文字体，字形显示方块，真机不受影响 |
| `flutter build windows --debug` | 通过（13:00 构建），真机截图确认首页 / 电影页均为 Lumen 主题 |

偏差申报：

1. `connecting_page` 的无限循环 `LinearProgressIndicator` 保留：`LumenProgress` 只接受确定值，传假值反而误导。
2. 浅色 `accentPressed` 规范未列，取 showcase CSS 的 `#9D6716`。
3. 规范 §2.7 blur 24 与 §4.3 blur 22 冲突取 24；§2.4 的 32 按钮档原实现缺失，已补。

### 30.5 构建恢复与真机联调（2026-12-10）

上一轮把「开发者模式关闭导致无法构建」记为偏差，实际根因不是「关了就不能构建」，而是**插件符号链接被清空后 Flutter 必须重建**。这一段把绕法固定下来，换机器或清理 `ephemeral` 后不必再开开发者模式。

**根因**

`flutter_tools` 的 `_createPlatformPluginSymlinks` 只在链接「存在且指向正确目标」时跳过创建；一旦 `windows/flutter/ephemeral/.plugin_symlinks` 为空，普通用户 + 无开发者模式就撞 `ERROR_PRIVILEGE_NOT_HELD (1314)`。另外 `refreshPluginsList` 在 `.flutter-plugins-dependencies` 变化时会 `force: true` 先删整个目录，手工补的链接也会被清掉。

**绕法：junction 回退**

目录 junction 不需要管理员权限或开发者模式，Dart 仍把它识别为 `link`（`typeSync == link`、`targetSync` 返回目标路径）。两处配合：

1. `windows/flutter/ephemeral/.plugin_symlinks` 下的 4 个插件目录用 `New-Item -ItemType Junction` 建好；
2. `flutter_tools/lib/src/flutter_plugins.dart` 的 `link.createSync` 失败且 `errorCode == 1314` 时，改用 `cmd /c mklink /J` 建 junction（补 `dart:io` 导入）。原文件备份在 `%TEMP%\meowflix-demo\flutter_plugins.dart.bak`，SDK 升级后补丁会被覆盖，需要重打。

补丁只影响本机 Flutter SDK，不进仓库；CI 的 `windows-latest` 默认有符号链接权限，不受影响。

**顺带修复的运行时异常**

新 exe 首次启动报 `Tried to modify a provider while the widget tree was building`：`home_page.dart` 在 `dispose()` 里调 `_setOverlay(false)` 写 `stageOverlayProvider`，而 unmount 属于构建期。改为 `scheduleMicrotask` 延后重置。

**验证**

- `flutter analyze` 无问题；`flutter test` 84 / 84 通过；构建 `exit=0`
- 真机截图：首页（铜金播放键、7.5 评分、圆点、货架）、电影页（5000 条网格）、路由参数生效
- 像素抽查 `#08090C` / `#101218`，确认深色画布未被 Mica 透出
- 备注：截图偶尔抓到窗口首帧残留（显示上一次的页面），以第二次截图为准

### 30.6 设置页改版（2026-12-10）

把 §28 留下的「设置分类仍用侧栏列表而非 `.cat-row`」一并收掉，设置页整体换成 Lumen 的卡片 + 行布局。

**结构**

- `/settings` 只列分类卡片（图标、标题、一行说明、右箭头），不再在首屏放表单；`/settings/<id>` 是单个分类，顶部为「← 设置 › 分类名」面包屑，返回键与点「设置」都回到卡片页。未知分类回退到卡片页。
- 分类表集中在 `SettingsPage.categories`（id、图标、标题 / 说明 key、页面构造器），新增分类只改这一处。新增 8 条 `settings.*Desc` 与 `common.back` 文案（中英）。

**共享组件**（`settings_widgets.dart`）

- `SettingsMetrics`：内容列最宽 920 居中、控件列统一 320、行最小高 64、行宽 < 560 时控件换到标签下方。
- `SettingsText`：标签 14/500、正文 14、次要 12 三档。
- `SettingsScroll` / `SettingsSection` / `SettingsRow` / `SettingsField` / `SettingsToggle` / `SettingsBlock` / `SettingsActions` / `SettingsTextField` / `SettingsSelect`：常规、播放、服务器、媒体库四页只用这些组件，因此未改页面代码即换上新样式。
- 开关换 `LumenSwitch`，下拉换 `LumenSelect`，按钮全部为 `LumenButton`。

**逐页**

- 刮削：媒体库目录、扫描、未匹配条目拆成独立分组；扫描组显示索引统计与「配置 TMDB Key 后才能扫描匹配」提示。
- Trakt：授权码单独放大（accent、字距 2），「授权码」改为下方说明文字；未保存凭据时显示 warning 色提示。
- 关于：状态 / 版本 / 配置路径等改为右对齐的 `SettingsRow`，连接状态带图标；日志面板改 canvas 底 + hairline 边框。
- 更新、加载失败重试同步换 `LumenButton`。

**验证**

| 检查 | 结果 |
|---|---|
| `flutter analyze` | No issues found |
| `flutter test` | 94 / 94 通过（新增卡片页、卡片进入 / 返回、行宽换行 2 例；`trakt_page_test` 按新布局分别断言授权码与说明） |
| `flutter build windows --debug` | 通过。中断的构建留下空的 `cpp_client_wrapper`，而 `unpack_windows.stamp` 仍判定为最新导致 C1083；删掉 stamp 重建即恢复 |
| 真机截图 | `/settings`、`/settings/scrape`、`/settings/about`、`/settings/trakt` 均正常渲染，日志无异常 |

备注：Git Bash 下传 `--route /settings` 会被改写成 `d:/Program Files/Git/settings`（go_router 报 no routes），需 `MSYS_NO_PATHCONV=1`。

### 30.7 Emby 内容源与来源切换（2026-12-10）

网页版能直接用已连接的 Emby/Jellyfin，Flutter 版此前只有 `LocalSource`，连了服务器也看不到内容。本节补上第二个 `MediaSource` 实现和来源切换。

**`LibSource`（`app/lib/core/source/lib_source.dart`）**

适配 `/api/library/*`，两端形状差异全在适配层吸收：

| 差异 | 本地库 | 媒体服务器 |
|---|---|---|
| id | 数字 | 字符串 |
| 类型 | `movie` / `series` / `episode` | `Movie` / `Series` / `Episode` / `BoxSet` |
| 图片 | 现成 URL | `{item_id, kind, tag}`，走 `/api/library/image/{item}/{kind}?tag=&w=` |
| 时长 | 秒 | .NET 100ns ticks（÷10,000,000） |
| 首页 | `featured` + `shelves` + `genres` | `views` + `rows`（resume / nextup / latest），无 `featured`，用 resume 行当 hero |
| 播放 | `POST /api/local/play` | `POST /api/play`（`item_id` + `from_start`） |

端点映射：`items` → `api/library/items`（`kind` → `type`、`library` → `parent`、`updated` → `DateCreated`+`Descending`、`offset` → `start`）；`detail`/`item` → `api/library/item/{id}`；`episodes` → `api/library/episodes/{series}?season=`；`collections` → `items?type=BoxSet`；`mediaInfo` 无对应端点，返回空（`caps.versions = false`）。

**传输控制走 `/api/local/playstate`**：`/api/playstate` 只白名单 `PlayPause` / `Stop` / `NextTrack` / `PreviousTrack`，而播放条会发 `Seek`。两者最终都驱动同一个 `curApp`，所以媒体服务器内容也用 `api/local/playstate`，`Pause` / `Resume` / `Seek` 才不会被 400 拒绝。

**来源切换**

- `sourceModeProvider`（`auto` / `local` / `lib`）+ `useLibSourceProvider`（`auto` 下判定 `status.connected && !status.local`）。`mediaSourceProvider` 与设置页的「当前来源」文案都读 `useLibSourceProvider`，避免两处各写一遍判定而漂移；新增依赖时必须同步写进 `mediaSourceProvider` 的 `dependencies`，否则 Riverpod 会断言失败。
- 设置页「媒体服务器」顶部新增「媒体库来源」卡片：来源下拉 + 服务器下拉，运行时切换调 `POST /api/emby/servers/current`，随后 `invalidate(mediaSourceProvider)` 让所有页面重拉数据。这块是运行时状态，不进 `SettingsDraft`、不触发保存栏。
- `GET /api/emby/servers` 由 `embyServersProvider` 读取，模型在 `core/models/emby_server.dart`。

**未支持的操作显式失败**：`/api/library/*` 没有收藏与已看端点，`setFavorite` / `setWatched` 抛 `ApiException(501, unsupported)`，详情页现有的 try/catch 会提示，不会假装保存成功。

**验证**

| 检查 | 结果 |
|---|---|
| `flutter analyze` | No issues found（app 与 `docs/design/lumen_ui`） |
| `flutter test` | 124 / 124 通过，新增 9 例 `lib_source_test.dart`（形状映射、查询参数、resume 当 hero、季参数、搜索、播放与传输端点、不支持操作的报错、图片 URL 宽度）、1 例 `LumenSelect` 焦点外环回归、1 例「配置文件服务器显示已连接」、3 例品牌标识、2 例合集编辑、3 例本地合集端点与 5 例顶栏布局 |
| 设计稿包 | 8 处 `package:flutter/material.dart` 换 `material_ui` 并补依赖；顺带修掉此前从未被分析的嵌套类 / 缺字段 / 多余空断言 |

**品牌标识**：标题栏与等待页原本各画一个铜金渐变圆当占位。改为 `core/brand.dart` 的 `BrandLogo`，读仓库根 `assets/logo-{classic,line,night,screen}.png`（拷到 `app/assets/logos/`），样式取 `status.icon`（即 `tray.icon`），未知值回落 classic——与托盘图标保持同一套。窗口图标同步换成同一张：`app_icon.ico` 用 16/24/32/48/64/128 的**未压缩 BMP 条目** + 256 的 PNG 条目（全部用 PNG 时 `System.Drawing.Icon` 这类 GDI+ 消费者会解出花屏，Windows 也只保证 256 支持 PNG），macOS `AppIcon.appiconset` 的 7 张按 `Contents.json` 尺寸重生成。

**「配了服务器却显示未连接」**：`GET /api/emby/servers` 只列 SQLite 里的**已保存服务器**，而设置页的表单写的是 `server.*` 配置文件。只填表单时该接口返回空列表，来源卡片却把「列表为空」当成「未连接」，实际守护进程 `connected: true`（`POST /Users/AuthenticateByName` 成功，`/api/library/items` 能取到 3344 条）。改为：列表为空但 `config_address` 非空时显示「配置文件：{地址} · 已连接/未连接」，状态取 `status.connected`；`!useLib` 时不再显示服务器行，避免本地模式下误报。

顺带查清日志里的 `WebSocket 404`：用真实 token 直接探 `wss://<host>/embywebsocket` 与 `/socket` 都是 404，而同一 token 的 `/System/Info/Public` 与 `/api/library/*` 正常。服务端是 Emby 4.9.5（`ServerName: Sugar-NAS`），说明反向代理没放行 WebSocket 路径。影响面仅是「网页端点 Play On 投屏」，浏览与播放走 HTTP 不受影响，因此 UI 仍显示已连接。

**下拉选完仍高亮**：`LumenSelect` 打开时 `requestFocus()` 让 Esc 可用，关闭后焦点仍停在触发器上，`FocusableActionDetector` 的焦点高亮保持 true，控件就一直画金色外环。改为关闭即清高亮，并记住这次聚焦来自指针（`_focusFromPointer`），指针聚焦不再画环；Esc 收起时 `keepRing` 保留环，键盘用户仍有可见焦点。测试断言触发器的 `foregroundDecoration` 边框色：打开时是 accent，选完回到 hairline。

### 30.8 三个后端缺口补齐（2026-12-10）

排期里挂着的三项「依赖后端改动」全部落地。

**演职员搜索**

`items.people` 存的是 JSON 数组，所以按人查就是匹配这条 JSON 的 `name` 字段：

```sql
-- personNeedle 用 json.Marshal 生成 `"name":"Tom Hanks"`，带引号才能不误伤 "Tommy"
people LIKE ?
```

`GET /api/local/search?q=&by=person` 只查 movie / series（一集的演员表会把代表作淹没），上限 60 条。前端 `MediaSource.search(query, {byPerson})`，详情页点演职员即跳 `/search?q=名字&by=person`，搜索页把 `by` 一起写进地址并显示「演职员：xxx」。媒体服务器没有「按人搜条目」的参数，因此先 `GET /Persons?SearchTerm=` 拿 `PersonID`，再 `GET /Items?PersonIds=`——为此给 `ItemQuery` 加了 `PersonID`，`Browser` 加了 `Persons`。

**手动合集**

TMDB 合集是从刮削结果派生出来的（`items.collection_id`），每次匹配都会重写，不能直接编辑。因此另建两张表并把两类合集塞进同一个 id 空间：

| 表 | 用途 |
|---|---|
| `manual_collections` | 名字、时间戳 |
| `manual_collection_items` | 成员，`ON DELETE CASCADE` 跟着条目一起清理 |

手动合集的公开 id = 行 id + `CollectionManualBase`（`1 << 40`），TMDB id 都是几千，两者不会撞。`localCollection` 按 id 是否越界分流：手动合集读成员表（保持加入顺序），派生合集仍按年份排序。写入端点 `POST/PUT/DELETE /api/local/collections[/{id}]` 与 `POST/DELETE /api/local/collection/{id}/items`，对 TMDB id 一律回 409（改了也会被下次刮削覆盖，不如明说）。详情页对 `editable` 的合集显示「添加影片 / 重命名 / 删除」，每张卡右上角有移除按钮；合集列表页多一个「新建合集」。

**媒体服务器收藏与已看**

新增 `mediaserver.UserState`（`SetFavorite` / `SetPlayed`），Emby 侧映射到 `POST/DELETE /Users/{userId}/FavoriteItems/{itemId}` 与 `PlayedItems/{itemId}`；API-key 模式下没有 user id，`c.user()` 直接返回 `ErrNoUser`，比让服务端回 404 更好查。`ui.Backend` 加 `UserState()`，`POST /api/library/favorite` 与 `/api/library/watched` 走它，前端 `LibSource` 的两个方法从抛 501 改成真实 POST，`caps.favorites` 打开。

**验证**

| 检查 | 结果 |
|---|---|
| `go build ./...` / `go test ./...` | 全通过（新增 3 例手动合集、1 例按人查、4 例 Emby 用户状态、1 例 Emby 人员端点） |
| 手动合集 API | 新建 → 加 3 部 → 详情 `editable=true` → 列表可见 → 删除后 GET 回 404；UTF-8 名称、改名、TMDB id 写 409 均实测 |
| 按人搜索 | 给演示条目写入 `{"name":"测试演员"}` 后 `by=person` 命中 1 条、同词按标题命中 0 条，随后还原数据 |
| 媒体服务器已看 | 直连 Emby 读 `UserData.Played`：标记前 False → 经 `/api/library/watched` 置 True → 取消回 False |
| `flutter analyze` / `flutter test` | No issues；124 / 124 |
| 真机 | `/collections` 显示「新建合集」与手动合集；`/collection/{id}` 显示添加/改名/删除与逐卡移除 |

### 30.9 顶栏单行化与 hero 提亮（2026-12-10）

用户给了一张参考图：一行之内「品牌靠左、导航居中、工具靠右」，导航只有首页/电影/剧集/合集/最近观看，右边是搜索、设置、媒体库三个图标。

**为什么用 Stack 而不是 Row**：Row 会把导航居中在「品牌和工具之外的剩余空间」里，右工具一多导航就偏左。改成三个 `Positioned.fill + Align` 叠在一起，`Alignment.center` 对齐的是整条 bar（也就是整个窗口）的水平中心，品牌与工具各占自己那一侧，互不影响。测试断言 `top-nav-center` 的中心落在 `窗口宽 / 2 ± 1px`。

**标题栏并入顶栏**：原本 34px 标题条（品牌 + 窗口按钮）+ 68px 顶栏两行，现在顶栏自己就是标题栏——品牌、`dragArea`、窗口按钮都在里面。侧栏模式下仍走原来的 `TitleBar`，所以两套导航各自只有一行品牌。窗口按钮用 `Positioned` 叠在右侧而不是参与布局，因此工具栏的右内边距要手动让出 `3 × 46px`：最早没让，截图里齿轮/Library 图标和最小化/关闭按钮叠在同一个像素上（测试断言 `settings.right < minimise.left` 才能挡住）。

**搜索 / 设置 / 媒体库图标化**：`navItems()` 仍带 `/search` 与 `/settings`（侧栏需要），顶栏在渲染时过滤掉这两项，改在右侧画放大镜与齿轮，当前路由前缀匹配时高亮。媒体库图标是自绘的 `OverlayPortal` 菜单（和 `LumenSelect` 同一套贴边逻辑，锚点改成右下对齐）：第一行「本地媒体库」，分隔线后逐个列出 `GET /api/emby/servers` 的服务器；点本地写 `sourceMode = local`，点服务器写 `sourceMode = lib` 并在不是当前服务器时 `POST /api/emby/servers/current`，然后 invalidate 服务器列表与来源。配置文件里写死的服务器没有行可选，只显示地址。

**hero 偏暗**：首页 billboard 的横向渐隐原来终点是 `canvas@0.35`，整幅画右半边都被压了一层；改成 `[1, 0.90, 0.52, 0.06, 0]`、`stops [0, 0.16, 0.38, 0.62, 1]`，右侧 38% 保持原色。底部压暗起点从 40% 抬到 52%，顶部渐隐 0.75 → 0.55，顶栏遮罩 0.78 → 0.5。

| 检查 | 结果 |
|---|---|
| `flutter analyze` / `flutter test` | No issues；124 / 124（新增 5 例顶栏：三段位置、图标化、菜单内容、菜单不出界、窗口按钮不重叠） |
| 真机 | 首页顶栏如图：`MeowFlix dev` 靠左、导航正中、右侧搜索/齿轮/媒体库 + 最小化/最大化/关闭，互不重叠 |


## 31. 图片磁盘缓存与设置项（2026-12-11）

**缓存格式**：`<配置目录>/cache/images/<16 位 FNV-1a>.mfc`。文件不是裸图片，而是自描述容器：8 字节魔数 `MFCIMG01`、元数据长度、载荷 FNV-1a 校验和、JSON 元数据（URL、创建/过期/续期时间）、原始图片字节。扩展名与魔数让图片查看器、缩略图服务不会把它当成图片，只有本程序会读写。

**TTL 与续期**：默认 30 天（`ui.image_cache_days`）。读取命中时，如果剩余有效期 ≤ 7 天，就在原地把过期时间延长 30 天，不回源、不联网；每个周期只续一次。软件关闭期间没有读取，条目到期后下次启动 `purgeExpired()` 删除，用到时重新下载。

**缓存键**：只取 URL 的 path + query，丢掉回环地址和端口，daemon 换端口后缓存仍然有效。

**设置项**：`ui.image_cache`（默认 true）与 `ui.image_cache_days`（默认 30，1–3650）。Flutter「设置 → 常规 → 界面与语言」新增「图片缓存」开关与「缓存时长」下拉；状态事件把两个值发给界面，`imageCacheSettingsProvider` 只在值变化时重建缓存。网页设置页同步加了两个字段。

| 检查 | 结果 |
|---|---|
| `go build ./...` / `go test ./...` | 全通过（新增 1 例 image cache 配置校验；API 契约 `status.json` 增加 `image_cache` / `image_cache_days`） |
| `flutter analyze` / `flutter test` | No issues；142 / 142（新增 8 例磁盘缓存：容器往返、过期删除、静默续期、启动清理、损坏条目、无魔数、不同 URL、缓存键） |
| 真机 | 首页加载后生成 16 个 `.mfc`（约 1.1 MB），魔数 `MFCIMG01`，`expires = created + 30 天`；重启前后 17 → 17 个文件，重写 0、新增 0，全部命中磁盘缓存 |

## 32. 五套固定主题（2026-12-11）

`ui.theme` 从 auto/light/dark 改为五套固定配色，默认 `dark_gold`：

| id | 名称 | 来源 | 强调色 |
|---|---|---|---|
| `dark_gold` | 曜石金（默认） | `docs/design/dark-gold.html` | 铜金 `#E8B45F` |
| `dark_warm` | 暖夜金 | `docs/design/index(1).html` 暗色 | 铜金 `#E8B45F` |
| `light_full` | 素白靛 | `docs/design/light-full.html` | 靛蓝 `#3B3FA8` / 白字 |
| `light_warm` | 暖沙靛 | `docs/design/index(1).html` 亮色 | 靛蓝 `#3B3FA8` / 白字 |
| `oled` | 纯黑金 | `docs/design/oled-full.html` | 亮铜金 `#F2C46B` |

- Flutter：`MeowTheme` 枚举 + `LumenPalette.paletteFor(scheme)`；每套调色板各自 const，`meowTheme(scheme)` 同时挂 `LumenPalette` 与 `MeowTokens`。`LumenRating` 使用独立的 `star` 色，靛蓝亮色主题下星级仍是金色。
- 旧值 `auto/light/dark` 仍被接受：`dark → dark_warm`、`light → light_warm`、`auto/空 → dark_gold`，旧配置或旧 daemon 不会报错。
- 设置页与网页设置页都列出五套名称；网页自身仍只分 light/dark，按方案亮度映射。
- 页面切换动画同时调整：进入 260ms / 返回 200ms，`emphasized` 缓出，新页淡入上浮、旧页交叉淡出到 55%。

| 检查 | 结果 |
|---|---|
| `go test ./internal/config ./internal/ui ./internal/daemon` | 通过（主题取值含旧值校验） |
| `flutter analyze` / `flutter test --no-pub` | No issues；150 / 150 |

## 33. 云母材质覆盖设置页、卡片与对话框（2026-12-12）

### 33.1 修复云母在本机不生效

Dart 3.14 在中文 Windows 上把系统版本报告为 `"Windows 11 专业版" 10.0 (Build 26300)`，原 `supportsMicaVersion` 只认 `10.0.26300` 这种点分格式，导致 `WindowBackdrop.isSupported` 恒为 false：配置写了 `ui.backdrop: mica`，窗口实际仍是纯色，顶栏/侧栏/首页的 72% / 62% 透明规则也全部没生效。

- 解析改为先找 `\d+\.\d+\.(\d+)`，找不到再找 `\(Build\s+(\d+)\)`；两段都返回 build 号，仍以 22621（Windows 11 22H2）为门槛。
- `backdrop_test.dart` 增加中文 Windows 版本串的正反例。

### 33.2 设置页与卡片的云母层

- 普通内容页（浏览、搜索、合集、设置）在云母开启时由 shell 铺一层 62% 不透明度的 `canvas`（与首页/详情页一致）；首页/详情页自己已经铺了同一层，不重复叠加。
- 设置分类卡、设置分组卡改为 72% 不透明度的 `surface`；图标块与分隔线不变。
- 设置页底部保存条属于 chrome，改为 72% `canvas`，让云母在底边透出。
- 透明度常量集中到 `LumenMaterial.micaChromeAlpha / micaPageAlpha / micaCardAlpha / micaDialogAlpha`，顶栏、标题栏、侧栏的原字面量 0.72 一并改用常量。

### 33.3 对话框

- 主题的 `dialogTheme.backgroundColor` 在云母开启时改为 86% 不透明度的 `overlay`；`meowTheme` / `lumenTheme` 新增 `mica` 参数，由 `_App` 依据 `windowBackdropProvider` 传入，切换材质时主题随之重建。
- 新增 `MicaDialogSurface`：在对话框内容后面叠一层按对话框圆角裁剪的 `BackdropFilter`（σ=24），把页面内容磨砂化；云母关闭时原样返回，不产生额外图层。
- 只包裹没有自定义底色的对话框：刮削目录删除、TMDB 手动匹配、详情页拆分版本、多选合并/加入合集。合集页的三个对话框自己指定了 `tokens.card` 底色，保持原样。

### 33.4 托盘

系统托盘菜单由 Go 侧 `internal/tray/systray` 用 Win32 `TrackPopupMenu` 绘制，Windows 不为此类经典菜单提供云母背景，Flutter 与 Go 都无法套用；本次不改托盘。

| 检查 | 结果 |
|---|---|
| `flutter analyze --no-pub` | No issues |
| `flutter test --no-pub` | 151 / 151 通过（新增 1 个版本串测试） |
| 真机（Windows 11 26300，`ui.backdrop: mica`） | 云母生效；设置页/卡片半透明，删除确认对话框背景磨砂 |

## 34. 卡片菜单改版：合集选择对话框、编辑元数据 / 图像（2026-12-12）

### 34.1 菜单结构

- 「加入合集」从菜单内联的合集列表改为一行按钮；点击关闭菜单并弹出合集选择对话框（云母开启时同样走 `MicaDialogSurface`）。没有合集或加载失败时用 SnackBar 提示。
- 本地条目（数字 id）新增「编辑元数据」「编辑图像」两行；Emby 条目仍只显示详情/多选。

### 34.2 编辑元数据

- 对话框编辑标题、年份、简介（简介支持多行，`LumenTextField` 新增 `maxLines` / `minLines`，多行时控件高度改为自适应）。
- 保存走 `POST /api/local/item/metadata`，`Store.SetItemMetadata` 只更新 title / year / overview / updated_at，不动 TMDB id 与匹配状态；守护进程随后 `publishLibrary`，网格与详情页自动刷新。

### 34.3 编辑图像

- `GET /api/local/item/{id}/images` 用条目的 TMDB id 拉取详情（`append_to_response=images`），返回海报（w342）与背景图（w780）候选；当前选中的图排在最前。未匹配、未配置 API Key 分别返回可读错误。
- `TMDB.Images` 增加 `posters` / `backdrops` 两个数组；`Store.SetItemImages` 写入所选 TMDB 路径；`POST /api/local/item/images` 保存，路径按图片代理同样的规则校验。
- 对话框分「海报」「背景图」两栏，选中项带金色边框与对勾；保存后同样广播 library 事件。

### 34.4 取消按钮对比度

- 主题 `textButtonTheme` 的前景色由 `textSecondary` 改为 `textPrimary`，对话框里的文字型「取消」不再发灰。
- 刮削目录删除、TMDB 手动匹配两个对话框的取消按钮由 ghost 改为 secondary（`raised` 底 + `textPrimary` 文字 + 描边）。

| 检查 | 结果 |
|---|---|
| `go test ./...` | 通过（新增元数据/图像写入的 store 测试） |
| `flutter analyze --no-pub` | No issues |
| `flutter test --no-pub` | 152 / 152 通过（卡片菜单测试覆盖合集对话框与元数据编辑器） |

### 34.5 多选栏的批量操作

- 多选浮动栏新增「收藏」「标记已播放」：对勾选的每个条目依次调用当前源的 `setFavorite(true)` / `setWatched(true)`，完成后清空选择并刷新浏览、搜索、首页与详情缓存。
- 收藏按钮按 `SourceCapabilities.favorites` 显示；失败时保留选择并用 SnackBar 报告原因，方便重试。

| 检查 | 结果 |
|---|---|
| `flutter test --no-pub` | 154 / 154 通过（新增多选栏两个批量操作用例） |

## 35. 对话框去掉磨砂层、托盘改为石墨色圆角菜单（2026-12-12）

### 35.1 对话框只做半透明，不再模糊

截图里对话框四周的「光线散射」来自 `MicaDialogSurface`：`AlertDialog` 的外层布局占满整个窗口，所以那层 `BackdropFilter`（σ=24）实际把整页控件都糊开了，窗口两边的开关、按钮被拉成一条条光斑。

- 删除 `MicaDialogSurface` 与全部调用点，对话框恢复为普通的主题 86% 半透明面板；背景仍是原来的 barrier 压暗，不再有模糊和光斑。
- 取消按钮的对比度调整（secondary 变体 + 主文字色）保持不变。

### 35.2 托盘菜单

托盘是 Go 侧 `internal/tray/systray` 自绘的原生菜单。原来用的是偏蓝的 `#20242C / #2C323C`，与应用的曜石金主题不一致。

- 底色改为应用 `dark_gold` 的石墨色：菜单底 `#161616`（surface）、悬浮行 `#1D1D1D`（raised）、正文 `#F0F0F0`、禁用 `#808080`、分隔线 `#2A2A2A`；强调色仍为铜金 `#E8B45F`。悬浮行不再把文字染成金色，和应用内的菜单行一致。
- 圆角：在 `WM_INITMENUPOPUP` 时枚举本线程的 `#32768`（系统弹出菜单类）窗口，设置 `DWMWA_WINDOW_CORNER_PREFERENCE = DWMWCP_ROUND`（Windows 11 系统圆角），同时设置 `DWMWA_USE_IMMERSIVE_DARK_MODE` 与 `DWMWA_BORDER_COLOR`。
- 不能直接用 `FindWindow("#32768")`（会命中其他窗口的隐藏菜单），因此按线程枚举；也不能用 `SetWindowRgn` 剪纸——实测会让菜单只画出左半截，最终交给 DWM 圆角。
- 真机（Windows 11 26300）截图确认：四角为系统圆角，底色石墨，分隔线与文字层级与设置页一致。

| 检查 | 结果 |
|---|---|
| `go test ./...` | 通过 |
| `flutter analyze --no-pub` | No issues |
| `flutter test --no-pub` | 154 / 154 通过 |

## 36. 主界面改用原生云母，修复标题栏按钮重影（2026-12-12）

### 36.1 去掉应用自己加的透明层

云母开启时，窗口本身已经是透明的；此前又叠了 62% 的页面纸面、72% 的设置卡片和 72% 的标题栏/顶栏/侧栏，等于在云母上再加一层自制玻璃。现在：

- 浏览、搜索、合集、设置等普通页不再铺任何底色，Scaffold 透明直接透出 DWM 云母；
- 设置分组卡、分类卡改回实心 `surface`，保存条改回实心 `canvas`；
- 标题栏、顶栏、侧栏改回实心 `headerBg`；只有滚动后的毛玻璃顶栏和沉浸式顶栏仍使用 72% 纸面（它们叠在作品图上，不属于云母层）；
- 首页 / 详情页的 62% 舞台色遮罩属于「特殊颜色逻辑」，维持原样；
- 对话框（86% 半透明、无模糊）与托盘弹出菜单的逻辑不变。

### 36.2 标题栏按钮重影

重影来自窗口的原生标题栏按钮：窗口保留 `WS_CAPTION`（`DwmExtendFrameIntoClientArea(-1)` 让 DWM 在客户区绘制标题栏字形），而 Flutter 自绘的三个按钮叠在上面。之前标题栏是 72% 半透明，原生字形从后面透出来，位置又因按钮宽度（44 vs 46px）略有偏移，看起来就是重影。

标题栏改为实心后，原生字形被完全盖住；真机截图确认最小化/最大化/关闭均为单层清晰图标。

| 检查 | 结果 |
|---|---|
| `flutter analyze --no-pub` | No issues |
| `flutter test --no-pub` | 154 / 154 通过 |
| 真机（Windows 11 26300） | 标题栏无重影；设置页背景直接透出原生云母，卡片实心 |

## 37. 侧栏/顶栏云母与设置玻璃卡片（2026-12-12）

### 37.1 侧栏和顶栏

- 侧栏、标题栏、顶栏恢复云母透出（72% `headerBg`）；首页/详情页的沉浸式顶栏逻辑不变。
- 窗口按钮下新增 `CaptionBackdrop`：在按钮后面垫一条不透明的 `headerBg`，左侧 28px 渐入，宽度比自绘按钮多 40px（原生按钮 3×46，自绘 3×44）。这样 DWM 画在扩展边框里的原生标题栏字形被盖住，又不会留下一个硬边黑块。
- 试过用 `DwmExtendFrameIntoClientArea(hwnd, {0,0,1,0})` 重置边框来去掉原生按钮，实测云母区会变成纯黑，因此保留扩展边框，只用垫层解决。

### 37.2 设置卡片与保存条

- 云母下的设置分类卡、分组卡改为 WinUI 的 `CardBackgroundFillColorDefault` 思路：不是实心 surface，而是一层极淡的提亮/压暗——暗色主题 `white 5%` 底、`white 8%` 边框、`white 6%` 分隔线，hover 提到 8%；亮色主题改用黑色同比例。
- 颜色集中在 `LumenMaterial.micaCardFill / micaCardFillHover / micaCardBorder / micaCardDivider`。
- 设置页底部保存条由实心 `canvas` 改为 72% `surface` 的 chrome 条，和标题栏同一层，云母从背后透出。

| 检查 | 结果 |
|---|---|
| `flutter analyze --no-pub` | No issues |
| `flutter test --no-pub` | 154 / 154 通过 |
| 真机（Windows 11 26300） | 侧栏/顶栏云母可见；窗口按钮无重影；设置卡片与保存条融入云母 |

### 37.3 表单控件（输入框 / 下拉）

截图里的输入框和下拉触发器还是实心 `raised`，压在玻璃卡片上像一块块黑砖。现在云母下改用 WinUI 的控件填充：

- 新增主题扩展 `LumenGlass`（`enabled / controlFill / controlFillHover / controlBorder`），由 `lumenTheme` / `meowTheme` 随 `mica` 参数挂载；控件只读 `Theme`，不依赖 Riverpod，测试里没有 `ProviderScope` 也能正常渲染。
- `_LumenControlFrame`（输入框和下拉共用）在启用时：底色为 `white 5.5%`（亮色主题 `black 4%`），hover 提到 `9% / 6%`，边框 `white 9%`；聚焦仍是金色描边。未启用云母时保持原来的实心 `raised`。
- 下拉展开的菜单仍用实心 `overlay`（弹出菜单逻辑不变）。

| 检查 | 结果 |
|---|---|
| `flutter analyze --no-pub` | No issues |
| `flutter test --no-pub` | 154 / 154 通过 |
| 真机（Windows 11 26300） | 输入框/下拉与卡片、云母融为一体，文字对比度不变 |

### 37.4 「跟随封面」取不到可见颜色

原因有两层：

1. `ambientColorFromRgba` 返回的是整张剧照的 **RGB 平均值**。电影剧照大多偏暗，平均值接近黑色（实测一张剧照是 `#1F2823`）；再以 45% 混进 `#0F0F0F` 的画布后，几乎看不出变化。
2. 旧网页版的 `computePalette` 并不是直接用平均值，而是把平均值转成 HSL，**固定亮度**（暗色 0.185 / 亮色 0.88）、把饱和度压到 10%–32%，只保留作品色相。

现在按旧版算法修正：

- 采样权重改为「离中间调 0.45 越近权重越高」，跳过近黑/近白；
- 平均值转 HSL 后固定亮度、钳制饱和度；`ambientColorProvider` 读取 `effectiveThemeProvider`，暗色给深色 tint、亮色给浅色 tint；
- 舞台渐变直接用 tint 作为 `fadeBase`（不再先和画布混 45%），顶栏的 tint 混合比例由 0.32 提到 0.55；
- 单测覆盖：纯红保留红色相且为深色、暗色剧照能得到比画布亮的 tint、亮色模式得到浅色 tint。

真机（首页 Batman 剧照）确认渐变区出现明显的红紫色调，随首页轮播切换。

| 检查 | 结果 |
|---|---|
| `flutter analyze --no-pub` | No issues |
| `flutter test --no-pub` | 156 / 156 通过 |

### 37.5 首页/详情页底色跟随作品色

37.4 只修好了 hero 下方的渐变，但货架区仍压在 `tokens.bg`（纯黑）上，所以往下滚动后看不到任何作品色。现在：

- 首页和详情页的页面底色改为 `tint ?? tokens.bg`；云母开启时仍以 62% 叠在云母上。
- `StageBackdrop` 渐变最后一档、以及滚动时盖住作品图的遮罩都改用同一个 `fadeBase`（tint），货架与渐变落到同一种颜色，不再出现纯黑带。
- 未启用「跟随封面」或没有 tint 时，行为回到原来的页面色。

真机滚动到货架确认：Titanic 作品下整页呈暖棕色调，不再纯黑。

### 37.6 关闭「顶部渐变」后仍有渐变 / 图上文字可读性

**多余渐变**：`library.top_fade` 之前只控制了 `TopNav` 自己的渐变，`AppShell` 在沉浸式状态下还会无条件叠一层 scrim（浅色主题为白色 60%），所以关掉开关后顶部依旧发白。现在 shell 的 scrim 同样受 `top_fade` 控制；关闭时顶栏完全透明，只保留图标与文字。

**图上文字可读性**：没有 scrim 后，导航、窗口按钮、首页/详情的标题、评分、简介直接压在作品图上，亮图或暗图上都可能看不清。新增 `stageTextShadows(context)`：暗色主题给白色文字配黑色柔光，浅色主题给深色文字配白色柔光。应用在：

- 顶栏导航项、品牌文字/版本号、工具图标；
- 窗口最小化/最大化/关闭图标（仅在沉浸式状态下）；
- 首页主视觉的标题、元信息、简介；
- 详情页的标题、元信息、简介。

标题 logo（透明 PNG）无法加文字阴影，保持原样。

### 37.7 去掉柔光，改回更淡的顶部 scrim（2026-12-12）

浅色模式下给图上文字加白色柔光观感不佳。最终方案：

- 移除 `stageTextShadows` 及顶栏、窗口按钮、首页/详情标题与简介上的全部阴影；
- `AppShell` 恢复原来的顶部 scrim（不再受 `top_fade` 间接影响），但透明度从浅色 60% / 暗色 50% 降到 **30%**，渐变到 0；
- `top_fade` 继续控制 `TopNav` 自己的“融入作品图”渐变；scrim 只负责最低限度的可读性。

真机浅色模式确认：顶部只有很淡的一层白色渐变，文字恢复无光晕的干净字形。

## 38. 来源切换、跨库合并与电影/剧集筛选排序（2026-12-12）

### 38.1 媒体库切换

来源菜单里「只在配置文件里写了地址」的媒体服务器以前是灰色不可点的（`onTap: null`）。守护进程其实已经通过同一个 `/api/library/*` 读取它，所以现在点这一行会把来源固定为 `lib` 并刷新媒体源，可以在本地库和 Emby 之间来回切换。

### 38.2 不同存储位置的版本/季度合并

扫描器按根目录逐库运行，同一个电影放在两个磁盘、或一部剧的两季分散在两个根目录时，会生成两行（键可能因文件夹解析不同而不同）。新增 `Store.MergeDuplicates`，在守护进程启动时和每次全量扫描结束后运行：

- 先按 **TMDB id + kind** 合并（同一部片的中英文键也能合并，例如 `m:bumblebee:2018` 与 `m:大黄蜂bumblebee:2018`）；不同 TMDB id 的同名片（1998/2014 的《哥斯拉》）不会误合。
- 再按 **key** 合并剩余重复（未匹配的同一文件、同一集）。
- 电影/单集复用 `CombineItems`（路径并集 + 按所属库写 path override，后续扫描不会重建副本）；剧集额外把被合并剧集的**所有单集**的 `series_key`/`key` 改写到保留的剧集键上，并给这些文件写 override，详情页就能按 `series_key` 跨库列出全部季度。
- 详情页查询单集时去掉了 `library_id` 限制，改为按 `series_key` 跨库读取。
- `stripOverriddenPaths` 同时过滤剧集行，避免已合并的剧集目录在下次扫描时重建。

实测本机库：重复的《鬼灭之刃》剧集合为一条且两季都在；《大黄蜂》《头号玩家》《碟中谍4》等跨 123Pan/本地盘的影片合为多版本；同名不同片的《哥斯拉》《神奇四侠》《神奇女侠》保持两条。

### 38.3 电影/剧集筛选与排序

电影、剧集页顶部新增筛选栏（Emby 常用子集）：**排序、类型、年代、最低评分、收藏**，以及「重置」。

- 排序：标题 / 最近添加 / 年份 / 评分，**永久生效**：保存在 SQLite `settings` 的 `browse.sort`，通过 `GET/PUT /api/local/prefs` 读写，重启守护进程或界面后仍然使用。
- 筛选：`GET /api/local/items` 新增 `year_from`、`year_to`、`rating_min`、`favorite` 参数，`scrape.Query` 对应新增字段；类型下拉来自 `/api/local/genres`。
- 变更筛选后网格回到顶部；排序切换会重建网格并持久化。界面不区分电影/剧集，两页共用同一个排序偏好。

| 检查 | 结果 |
|---|---|
| `go test ./...` | 通过（新增按 TMDB 合并的 store 测试） |
| `flutter analyze --no-pub` | No issues |
| `flutter test --no-pub` | 156 / 156 通过 |

### 38.4 筛选条与标题同一行

窗口内容宽度 ≥ 1000 逻辑像素时，「电影/剧集 + 数量」和筛选条排成一行（标题居左、筛选居右）；更窄时自动回退为上下两行，避免溢出。

## 39. 图片加载骨架（2026-12-12）

`MeowImage` 以前把「加载中」和「加载失败」都画成同一个带图标的占位块，看不出区别。现在：

- 加载中：`_ImageSkeleton` 在 `placeholder` 与 `chipHover` 之间做 1.1s 的往返呼吸动画（系统开启“减少动画”时停在静态色）；
- 只有请求返回空字节、图片解码失败，或根本没有图片引用时，才显示原来的带图标占位块；
- 图片切换（ref 变化）时重置失败标记并重新进入骨架状态。

## 40. 库页工具栏按设计稿重做（2026-12-12）

参考 `docs/design/proposals/toolbar-topnav.html` 的「库页工具栏」：

- **排序**：紧跟标题的 212px 菜单（当前项高亮、勾选），选项为最近添加 / 标题 / 年份 / 评分；选择仍写入 SQLite 的 `browse.sort`，重启保持。
- **筛选**：收进一个 520px 弹窗（类型 / 年份 / 评分 / 收藏），改动实时生效，弹窗内直接显示结果数；工具栏按钮在筛选生效时变为金色并带数量角标；底部有重置 / 结果显示 / 完成。弹窗改为实心 `surface` 背景，避免海报透过 86% 半透明弹窗影响可读性。
- **视图**：网格 / 列表分段开关。列表行含 48×68 缩略图、标题、年份与类型、评分、进度条、时长，点击进入详情。
- **计数**：右侧显示「466 项」；筛选生效时显示「12 / 466 项」（未筛选总数由 `browseTotalProvider` 轻量请求得到）。
- 窄窗口（<1000）仍回退为标题+排序一行、工具栏一行的布局。

## 41. 图片骨架更明显（2026-12-12）

上一版骨架只在两种接近的颜色之间呼吸，暗色下几乎与页面背景溶在一起。现在改为**横向扫光**：底色 `placeholder`、高光混入 10% 白（亮色主题 6% 黑），并加 1px `hairline` 边框；开启“减少动画”时停在中间帧。加载失败仍回到带图标的占位块。

## 42. 两处点击/裁切问题（2026-12-12）

- **非首页最右按钮点不到**：`CaptionBackdrop` 的不透明垫层比工具图标区域更宽，会拦截右侧「媒体库」按钮的点击。垫层改为 `IgnorePointer`，只负责绘制。
- **最右侧海报的 ⋯ 菜单被裁切**：`LumenMenuAnchor` 打开菜单时计算水平余量，超出窗口就从右边缘向左偏移，菜单不再被窗口裁掉。

## 43. 来源名称/图标、排序筛选扩展、横竖版与随机播放（2026-12-12）

### 43.1 来源名称与图标

- 守护进程新增 `EmbyServerName(id)`：请求 `/System/Info/Public` 读取 `ServerName`，缓存 10 分钟，启动时预取配置服务器的名字；`/api/emby/servers` 增加 `config_name` / `config_type`。来源菜单优先显示服务器名，取不到名字才显示地址。
- 来源图标在媒体库模式下按顺序取图：**用户头像 → splashscreen → favicon → 类型字母徽标（E/J/P）**。daemon 把 Emby/Jellyfin 的 ICO favicon 解析成 PNG（支持 PNG/BMP 两种负载），`MeowImage` 新增 `fallback` 参数用于字母徽标。

### 43.2 排序与筛选

- 排序新增「播放时长」「播放日期」：`runtime DESC`；播放日期用 `play_history.updated_at` 的 LEFT JOIN，未播放排最后；仍存入 SQLite `browse.sort`。
- 筛选新增「播放状态」（未看 / 观看中 / 已看，按 `play_history` 的 position/duration 判定）与「分级」（TMDB 的 US release_dates / content_ratings，schema 12 的 `items.certification`，启动/扫描后回填）。
- 筛选弹窗实时生效，按钮带已启用数量角标；`GET /api/local/random` 按同一组筛选随机返回一条。

### 43.3 视图与随机播放

- 视图切换由「网格/列表」改为「竖版 2:3 海报 / 横版 16:9 宽卡」，横版每列最大 380px；列表视图及其行组件删除。
- 工具栏新增「随机播放」：本地库调用 `/api/local/random`（整库随机），Emby 来源在已加载条目中随机；结果立即播放，无结果时提示。

| 检查 | 结果 |
|---|---|
| `go test ./...` | 通过（新增排序/筛选/随机/ICO/服务器名测试） |
| `flutter analyze --no-pub` | No issues |
| `flutter test --no-pub` | 161 / 161 通过 |
