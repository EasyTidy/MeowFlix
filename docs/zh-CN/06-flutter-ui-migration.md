# MeowFlix — Flutter UI 设计与迁移方案

> 第 6 部分（提案，尚未实施）。上一篇：[05-实施计划](05-implementation-plan.md)
>
> 基于提交 `3e0aadb` 的代码。标注 **[待 PoC 核实]** 的内容是对 Flutter 工具链的判断，没有在本仓库验证过，以阶段 0 的实测为准。工期是单人、熟悉 Flutter 前提下的粗估。

## 0. 结论

1. **Go 守护进程不动，Flutter 做成独立的桌面进程，走回环 HTTP API。** 不走 FFI。
2. **替换范围**：WebView2 窗口（`internal/window` + `internal/webview2`，约 4,400 行 Go）和内嵌网页（`internal/ui/web`，约 6,800 行 JS/CSS/HTML）。托盘、播放、刮削、更新、服务全部留在 Go。
3. **界面与守护进程的接口按最终形态设计，不照搬网页的做法**：Bearer 令牌认证、服务端事件流代替轮询、统一的错误格式、按节保存配置。现有近 60 个 `/api/*` 数据路由继续使用。
4. **从第一天起以 Windows、macOS、Linux 三个平台为目标。** 开发和验证先在 Windows 上做，其余平台最后验证；CI 从基座阶段起三个平台都要能构建。
5. **最大的风险在分发，不在界面代码**：
   - 更新器只从压缩包里解出 `meowflix` 一个文件。老版本升级到第一个 Flutter 版本时拿不到 UI 目录。
   - 发版现在靠一台 Ubuntu 交叉编译 6 个目标。Flutter 桌面不能交叉编译。
6. **迁移方式是双轨并行**：加 `ui.shell` 开关，旧网页在过渡期冻结保留，作为回退和老版本升级后的落脚点；切换完成后缩成一个救援页。
7. **粗估 13–16 周**，其中界面对等约 6 周，其余是接口、打包、更新器、多平台验证和灰度。

## 1. 现状

### 1.1 进程与窗口

```
meowflix.exe（守护进程，Go）
 ├─ 托盘（fyne systray，仅 Windows）
 ├─ 回环 HTTP 服务 127.0.0.1:18096
 │    ├─ GET /        内嵌网页（go:embed web）
 │    └─ /api/*       JSON 接口，近 60 个路由
 └─ 打开界面时：再起一个 meowflix.exe -window
        └─ WebView2 无边框窗口，加载上面的网页
           缺 WebView2 → Edge/Chrome --app → 默认浏览器
```

- macOS / Linux 没有原生窗口，也没有托盘，界面只能在浏览器里开（[window_other.go](../../internal/window/window_other.go)、[tray_other.go](../../internal/tray/tray_other.go)）。
- 以 Windows 服务运行时守护进程在 session 0，窗口由用户双击的那个进程拉起（[instance.go:159-178](../../internal/instance/instance.go#L159-L178)）。

### 1.2 规模

| 部分 | 位置 | 行数 | 迁移后 |
|---|---|---|---|
| 页面脚本 | `internal/ui/web/*.js`（8 个文件） | 4,169 | Dart 重写 |
| 样式 | `internal/ui/web/*.css`（5 个文件） | 2,139 | Flutter 主题与组件 |
| 页面骨架 | `internal/ui/web/index.html` | 458 | Flutter 组件 |
| WebView2 绑定（第三方 fork） | `internal/webview2/` | 3,504 | 删除 |
| 窗口外壳（DWM、拖拽、Snap） | `internal/window/` | 903 | 删除，换成 Flutter 窗口 |
| HTTP 接口 | `internal/ui/*.go`（不含测试） | 约 3,200 | 保留并扩充 |

220 个提交里有 143 个动过 `internal/ui/web/`。

### 1.3 页面与宿主的耦合点

下表右列是新界面的**最终设计**，不是过渡做法。新增的接口都是加法，旧网页在过渡期不受影响。

| 耦合 | 现在怎么做 | 新界面的做法 |
|---|---|---|
| 认证 | 启动密钥 → 一次性票据 → `/login` 303 跳转 → Cookie `meowflix_session_<端口>`（[auth.go](../../internal/ui/auth.go)） | 启动密钥直接换 Bearer 令牌（`POST /api/session`）。没有票据、跳转和 Cookie。见 3.3 |
| 数据同步 | 没有推送，全靠轮询：状态 5 s、播放中 2 s、刮削 4 s / 1 s、Trakt 授权、安装更新 1.5 s、切服务器 20 × 800 ms | 一条服务端事件流（`GET /api/events`）。界面不轮询。见 4.6 |
| 错误 | 三种格式混用：handler 返回 `{"error": …}`，守卫层和图片接口返回纯文本，未知路径返回文件服务的 404 | 所有 `/api/*` 统一返回 `{"error": 文案, "code": 机器可读的码}`。界面按 `code` 分支，按 `error` 显示 |
| 配置保存 | 页面把整份配置的副本发回去 | 只发改动的节，带 `revision`。服务端本来就是按节合并的（[server.go:571-606](../../internal/ui/server.go#L571-L606)）。冲突返回 `409` + `config_conflict` |
| 图片 | 三个图片接口靠 Cookie；缓存靠 WebView2 的 HTTP 缓存 | 请求带 `Authorization` 头；界面自己做磁盘缓存。见 4.7 |
| 窗口桥接 | `meowChrome`、`meowWindow`、`meowRelogin`、`meowOpenExternal`，宿主反向调 `meowWindowState`、`meowToggleNav` | 全部消失。窗口是 Flutter 自己的，重连是客户端逻辑 |
| 打开时的落点 | 登录链接里的 `next=#/路由` | 启动参数 `--route` |
| 版本匹配 | 无。页面和接口打在同一个二进制里 | `Status.api_level`；界面目录名带版本，守护进程只启动同版本的界面。见 6.1 |
| 跨站防护 | 校验 Host、Origin、Sec-Fetch-Site，非 GET 必须是 JSON（[server.go:439-476](../../internal/ui/server.go#L439-L476)） | 规则不变。它防的是浏览器里别的网页，Bearer 请求既伪造不了也不受妨碍 |
| 文案 | 中文原文做 key，约 465 条；接口错误由服务端按 `X-MeowFlix-Lang` 翻译 | 约定不变。顺手把服务端几处写死的中文 / 英文错误补进翻译表 |
| 目录选择 | 服务端 `/api/fs/dirs` | 不变，这本来就是正确设计：服务账号看到的盘符和登录用户不同，不能用本机文件选择框 |

### 1.4 这次要顺带解决的结构问题

[代码审查报告](../../CODE_REVIEW_2026-12-08.md) 第 2.2 节把"改完 A，B 又坏"的前端原因归为四条。新界面在设计上直接避开：

| 现有问题 | Flutter 里的做法 |
|---|---|
| 外观由 `<body>` 上 11 个状态类组合决定，4 个文件各自增删 | 一个不可变的 `PageChrome` 对象，由"路由 + 配置"单向算出 |
| 明暗主题有 5 个状态来源（M28） | 一个 `effectiveThemeProvider`，输入是 `ui.theme`、`library.ambient`、临时切换 |
| 路由竞态靠序号补丁（H11） | 每个页面是独立的组件和 provider，旧页面的异步结果写不到新页面上 |
| 本地和 Emby 详情页各写一份（L33） | 一个详情页，数据来自 `MediaSource` 接口的两个实现 |
| 前端没有任何测试 | 模型解析测试、组件测试、关键页面的截图对比测试 |

## 2. 目标与非目标

**目标**

- 现有界面功能全部对等（清单见第 5 节）。
- Windows、macOS、Linux 都有原生窗口，共用一套界面代码。
- 去掉 WebView2 运行时依赖和自维护的 WebView2 fork。
- 界面有自动化测试，进 CI。

**非目标**

- 不内嵌播放器。播放仍由 Go 拉起 mpv / VLC 等外部播放器。
- 不做手机端和局域网远程访问。服务只监听回环，这是安全前提。
- 迁移期间不加新功能。对等完成、旧界面下线之后再演进。
- 不改刮削、播放、Emby 会话的任何业务逻辑。
- 托盘不在范围内，仍然只有 Windows 有。

## 3. 总体架构

### 3.1 通信方式选型

| 方案 | 做法 | 结论 |
|---|---|---|
| **A. 独立进程 + 回环 HTTP** | Flutter 进程调用 `/api/*`，订阅事件流 | **采用** |
| B. FFI 内嵌 | Flutter 通过 `dart:ffi` 加载 `api/ffi` 的共享库 | 不采用 |
| C. Flutter Web 替换内嵌网页 | 继续用 WebView2 加载 Flutter Web | 不采用 |

不选 B 的原因：

- 守护进程必须能在没有窗口时运行（开机自启、Windows 服务、托盘常驻）。内嵌后关窗口就等于停投放。
- FFI 目前只导出生命周期和刮削，媒体库浏览、设置、播放控制都要重新导出一遍。
- 共享库需要 CGO。现在主程序是 `CGO_ENABLED=0` 的纯 Go 构建。
- 界面崩溃会带走守护进程。

不选 C 的原因：WebView2 依赖和 fork 都还在，macOS / Linux 仍然没有窗口。

### 3.2 进程模型

```
meowflix（Go，入口不变）
 ├─ 托盘、播放、刮削、更新、服务 —— 不变
 ├─ HTTP 服务 —— 多了 /api/session 和 /api/events
 └─ 打开界面：
      ui.shell 允许 且找到 ui-<版本>/ 里的界面程序
          → 启动 meowflix_ui --config <配置绝对路径> [--route /settings]
      否则
          → 浏览器打开内嵌页面（过渡期是旧网页，最终是救援页）
```

- 入口仍是 `meowflix`，快捷方式、自启、服务、`.bat` 都不用改。
- 托盘留在 Go：守护进程比窗口活得久。
- 守护进程退出时界面跟着退出，靠两层保证：Windows 上现有的 kill-on-close 作业对象（[features.go:197-208](../../internal/daemon/features.go#L197-L208)），以及所有平台通用的客户端逻辑（3.3 第 6 步）。

### 3.3 启动、认证与重连

```
meowflix_ui --config <配置绝对路径>
  1. 读配置同目录的 .meowflix-instance.json → { pid, url, key }
  2. POST {url}api/session
       X-MeowFlix-Launch-Key: <key>
     ← { "token": "…", "api_level": 1 }
  3. 之后每个请求（含图片）带 Authorization: Bearer <token>
  4. GET {url}api/events → 保持连接，收到当前状态快照后界面开始渲染
  5. 收到 401，或事件流断开 → 回到第 1 步（守护进程重启、ui.listen 改了端口）
  6. 连不上且记录里的 pid 已不存在 → 显示"正在等待 MeowFlix 启动"，最多 45 秒，然后退出
```

- 2026-12-09：第 5 步已实现——每次重连都重读实例记录并重新用启动密钥换令牌，`ui.listen` 改端口后界面可自动跟随（07 文档 13.1）。Windows 上守护进程退出会由 kill-on-close 作业关闭界面，这是设计行为。
- 启动密钥不经过命令行参数，界面进程自己读记录文件。信任边界和现在一样：能读这个文件的人本来就能读配置。
- 令牌复用现有的会话表（12 小时滑动过期，[auth.go:20-25](../../internal/ui/auth.go#L20-L25)）。会话存在 `Auth` 对象里，比单个 HTTP 服务活得久，`ui.listen` 改端口后令牌继续有效，只需要重读地址。
- Cookie 和 `/login` 跳转继续存在，只给浏览器里的内嵌页面用。

### 3.4 后端需要的改动

全部是加法，旧网页的行为不变。

| 改动 | 位置 | 说明 |
|---|---|---|
| `POST /api/session`，`requireSession` 接受 Bearer | [auth.go](../../internal/ui/auth.go)、[server.go:351-374](../../internal/ui/server.go#L351-L374) | 复用现有会话表 |
| `GET /api/events` 事件流 | 新文件 `internal/ui/events.go`；发布点在 [daemon.go:704](../../internal/daemon/daemon.go#L704) 的 `setStatus`、刮削引擎的 `Progress` 回调（[engine.go:38](../../pkg/scrape/engine.go#L38)） | 见 4.6 |
| Trakt 设备授权的轮询移到守护进程 | [trakt.go](../../internal/daemon/trakt.go) | `POST /api/trakt/device` 之后由守护进程自己等结果，通过事件通知 |
| 错误体统一为 `{error, code}` | [server.go:448-470](../../internal/ui/server.go#L448-L470)、[library.go:224-258](../../internal/ui/library.go#L224-L258)、`writeErr` | 守卫层和图片接口不再返回纯文本 |
| 列表接口统一返回 `[]` 而不是 `null` | 各 handler | 即审查报告 M25 |
| `Status` 加 `api_level` | [server.go:45-69](../../internal/ui/server.go#L45-L69) | 版本不匹配时界面给出明确提示 |
| 窗口启动器支持 Flutter，且三个平台都实现 | [spawn_windows.go](../../internal/instance/spawn_windows.go)、[spawn_other.go](../../internal/instance/spawn_other.go)、[features.go:189-213](../../internal/daemon/features.go#L189-L213)、[main.go:149-184](../../cmd/meowflix/main.go#L149-L184) | 找不到 UI 目录就开浏览器 |
| 配置项 `ui.shell: auto \| flutter \| web` | [config.go:130-138](../../internal/config/config.go#L130-L138) | 灰度开关 |
| 更新器解出 UI 目录、自愈、清理 | [install.go:84-102](../../internal/update/install.go#L84-L102) | 见 6.3 |

> 2026-12-09：启动器（`internal/instance/uilauncher.go`、`spawnui_*.go`）、`ui.shell` 消费、更新器（`internal/update/shell.go`）与三平台发版任务已实现，明细见 [07 文档第 12 节](07-ui-migration-changes.md)。

### 3.5 多平台策略

**先回答一个问题：迁移完成后再适配其他系统，和一开始就适配，差别大吗？** 不大。平台相关的部分很少，而且都集中在边缘：

| 部分 | 平台相关吗 | 差异 |
|---|---|---|
| 页面、组件、状态、接口客户端、主题、多语言 | 否 | 完全共用 |
| 窗口外壳 | 是 | Windows 自绘窗口按钮；macOS 用系统红绿灯；Linux 用系统标题栏。一个接口，三个小实现（4.8） |
| 单窗口 | 是 | 每个平台几十行 |
| 字体回退链 | 是 | 一张表 |
| Go 侧的界面启动器 | 是 | 现在非 Windows 只是两个桩文件：[spawn_other.go](../../internal/instance/spawn_other.go)、[killjob_other.go](../../internal/daemon/killjob_other.go) |
| "运行方式"页（自启、服务、快捷方式） | 已处理 | `GET /api/install` 返回 `supported: false`，界面隐藏这张卡片 |
| 打包与安装包 | 是 | 差异最大的部分（6.1、6.4） |
| CI | 是 | 每个平台一个构建任务 |

反过来，推迟适配的代价更高：产物布局、更新器、启动器、窗口抽象如果先按 Windows 定型，之后要返工。

**所以目标从一开始就是三个平台，做法是：**

- 设计（目录、窗口接口、产物布局、更新器）一次按三个平台定好。
- 开发和逐项验证在 Windows 上进行。
- CI 从阶段 2 起对三个平台都执行 `flutter build`，保证随时能编译，不让只适用于 Windows 的写法混进来。
- 功能对等完成后，集中做一轮 macOS 和 Linux 的验证（阶段 6），再进入灰度。

## 4. Flutter 工程设计

### 4.1 目录

Flutter 工程放在仓库根的 `app/`。`ui/` 这个名字已被 Go 包 `internal/ui` 占用，避免混淆。

```
app/
├─ pubspec.yaml
├─ lib/
│  ├─ main.dart
│  ├─ bootstrap/          读实例记录、换令牌、解析启动参数、重连
│  ├─ core/
│  │  ├─ api/             HTTP 客户端、拦截器（认证、语言头）、错误模型
│  │  ├─ events/          事件流客户端，分发到各状态 provider
│  │  ├─ models/          Status、LocalItem、LibraryItem、ScrapeStatus …
│  │  ├─ source/          MediaSource 接口 + LocalSource / EmbySource
│  │  ├─ theme/           颜色令牌、明暗、取色算法、PageChrome
│  │  ├─ i18n/            t() 与英文表
│  │  └─ window/          WindowShell 接口 + 三个平台的实现
│  └─ features/
│     ├─ shell/           导航（顶栏 / 侧栏）、来源切换、服务器切换、正在播放条、扫描气泡、提示条
│     ├─ home/            本地首页（轮播、货架）、Emby 首页
│     ├─ browse/          电影 / 剧集网格、类型、合集、最近观看
│     ├─ detail/          详情、分季分集、版本 / 音轨 / 章节
│     ├─ search/
│     ├─ settings/        分类首页、表单渲染器、常规 / 播放 / Emby / YAML / 关于
│     ├─ library_admin/   媒体库管理、目录浏览、刮削设置、首页外观
│     ├─ scrape/          扫描进度、匹配列表、手动匹配
│     └─ trakt/
├─ test/                  单元、组件、截图对比
└─ windows/ macos/ linux/ 各平台 runner
```

### 4.2 技术选型

| 用途 | 选择 | 说明 |
|---|---|---|
| 状态管理 | Riverpod | 按路由参数建 provider，页面离开自动释放，天然没有 H11 那类竞态 |
| 路由 | go_router | 路径沿用现有 hash 路由，设置页的分类进路径（修 L32） |
| HTTP | dio | 拦截器处理认证、语言头、统一错误；流式响应用来读事件流 |
| 模型 | json_serializable | 手写类 + 生成解析代码 |
| 窗口 | window_manager **[待 PoC 核实]** | 无边框、拖拽、缩放、最大化 |
| 图片磁盘缓存 | cached_network_image **[待 PoC 核实]** | 见 4.7 |
| 外链 | url_launcher | 保留"只允许已知域名"的白名单 |

取色不引入第三方库，直接移植现有算法（见 4.4）。

### 4.3 数据层：一个接口，两个来源

现在每个视图里都有 `source === "local"` 的分支。新界面把差异收进接口：

```dart
abstract class MediaSource {
  SourceCapabilities get caps;   // 合集、收藏、类型页、版本/音轨选择、媒体库筛选、演职员搜索 …
  Future<HomeDoc> home();
  Future<Page<MediaItem>> items(ItemQuery q);
  Future<ItemDetail> item(String id);
  Future<List<MediaItem>> episodes(String seriesId, {String? seasonId});
  Future<void> play(String id, {bool fromStart, PlayChoice? choice});
  Uri imageUrl(ImageRef ref, {int? width});
}
```

`MediaItem` 是界面用的统一模型，适配两种后端形状：

| 字段 | 本地（`localItem`） | Emby（`LibraryItem`） | 统一后 |
|---|---|---|---|
| ID | `int64` | `string` | `String` |
| 图片 | 现成的相对地址 `*_url` | `{item_id, kind, tag}`，客户端拼地址 | `ImageRef`，由来源解析 |
| 续播位置 | `position` / `duration`（秒） | `position_ticks` / `runtime_ticks` | 秒 |
| 季集号 | `season` / `episode` | `season_number` / `episode_number` | `season` / `episode` |
| 分季 | 没有季对象，详情直接给全部分集 | 季对象 + `season_id`，切季要再请求 | 来源决定是否再请求 |

界面按 `caps` 决定显示什么（合集入口、收藏按钮、版本选择……），不再判断来源名字。

### 4.4 页面状态与主题：单一来源

```dart
// 由路由和配置算出，组件只读
class PageChrome {
  final NavPosition nav;       // top | side      ← ui.nav
  final bool navCollapsed;     //                 ← 本地偏好
  final PageKind page;         // home | detail | list | settings | search
  final Brightness brightness; //                 ← effectiveTheme
  final Color? ambient;        // 跟随海报时的取色
  final bool topFade;          //                 ← library.top_fade
}
```

- **明暗**只有一个计算点。优先级：页面级临时值（本地库外观是深色 / 浅色时）→ 用户手动切换 → `ui.theme` → 系统。
- **颜色令牌**从 [style.css:1-49](../../internal/ui/web/style.css#L1-L49) 平移成 `ThemeExtension`：背景、卡片、文字、次要文字、边框、顶栏、强调色 `#f2545b`、次强调色 `#ff8a3d`，以及由两者组成的品牌渐变。
- **取色算法**原样移植（[library-home.js:129-191](../../internal/ui/web/library-home.js#L129-L191)）：背景图缩到 24×24，顶部两行取平均作顶栏色，其余像素按亮度加权取平均，再压低饱和度和亮度。用 `dart:ui` 解码缩放后读像素，约 60 行。
- 标题栏颜色同步（`meowChrome`）不再需要：Flutter 自己画整个窗口，包括顶部那一条。

### 4.5 路由

| 路径 | 页面 |
|---|---|
| `/home` | 首页（按来源） |
| `/recent`、`/movies`、`/tv` | 最近观看、网格（排序和媒体库筛选进查询参数） |
| `/genre/:name`、`/collections`、`/collection/:id` | 仅本地 |
| `/item/:id` | 详情 |
| `/search?q=&type=` | 搜索 |
| `/settings`、`/settings/:tab` | 设置首页与分类 |

### 4.6 数据同步：事件流

界面不轮询。守护进程通过一条 SSE 连接把状态变化推给界面。

**为什么是 SSE 而不是 WebSocket**：只需要服务端到客户端一个方向，命令继续走普通请求。SSE 就是一个不结束的 HTTP 响应，现有的守卫、认证中间件直接生效，Go 和 Dart 两边都不需要新依赖。

**事件**

| 事件 | 什么时候发 | 载荷 | 取代的轮询 |
|---|---|---|---|
| `status` | 守护进程状态变化 | 完整的 `Status` | 5 s 状态轮询；切服务器时的 20 × 800 ms；安装更新期间的 1.5 s |
| `now_playing` | 开始、暂停、切集、停止时立即发；播放中每秒一次 | `NowPlaying` 或 `null` | 播放中的 2 s 轮询 |
| `scrape` | 扫描、识别、修复有进度时（约每秒一次），以及结束时 | 完整的 `ScrapeStatus` | 4 s / 1 s 刮削轮询 |
| `library` | 条目被写入或修改（合并成批） | `{ "ids": […] }` | 扫描期间每隔几秒重拉第一页 |
| `config` | 配置文件的变更被应用 | `{ "revision": "…" }` | 无。现在页面发现不了外部修改，只能在保存时撞冲突 |
| `trakt` | 设备授权成功、过期或被拒 | `TraktStatus` | 页面轮询 `/api/trakt/device/poll` |

**规则**

- **连上就发快照**：连接建立后立即发一次 `status`、`now_playing`、`scrape`。界面不需要另外请求初始状态。
- **事件是状态，不是增量**：除 `library` 外每个事件都带完整的当前值。断线重连后收到快照就恢复一致，不需要补发历史事件。重连后界面刷新当前列表，覆盖 `library` 可能漏掉的变更。
- **心跳**：每 15 秒一行注释，界面超过 45 秒没收到任何数据就认为断线并重连。
- **语言**：`status` 里的提示文字是服务端翻译的，连接时带 `X-MeowFlix-Lang`，切换语言后重连。
- **没有订阅者时不做额外工作**：`now_playing` 的每秒一次只在有连接且正在播放时才跑。

`GET /api/status` 和 `GET /api/scrape/status` 保留，给救援页、命令行和脚本用。

### 4.7 图片

- 本地来源的地址是相对路径（`/api/local/image?size=…&path=…`），用实例记录里的基地址补全。
- Emby 来源由客户端拼 `/api/library/image/{id}/{kind}?tag=&w=&h=`。
- 所有图片请求带 `Authorization` 头。
- 解码尺寸按显示尺寸限制（海报 300、宽图 560、背景 1920），避免几千张海报撑爆内存。
- 界面做磁盘缓存。本地图片接口是 TMDB 的转发，服务端不落盘；不缓存的话每次冷启动都重新拉图。

### 4.8 窗口外壳

页面只依赖一个接口，平台差异收在实现里：

```dart
abstract class WindowShell {
  bool get drawsOwnControls;        // Windows: true；macOS / Linux: false
  EdgeInsets get titleBarInsets;    // macOS 要给红绿灯让位
  Widget dragArea({required Widget child});
  Future<void> minimize(); Future<void> toggleMaximize(); Future<void> close();
  Stream<bool> get maximized;
}
```

| 行为 | Windows | macOS | Linux |
|---|---|---|---|
| 标题栏 | 无边框，Flutter 画标题区 | 隐藏标题栏，内容延伸到顶部 | 系统标题栏 |
| 窗口按钮 | Flutter 画；顶栏模式下自动隐藏 | 系统红绿灯 | 系统的 |
| 拖拽 | 拖拽区组件 | 拖拽区组件 | 系统标题栏 |
| 边缘缩放、最大化到工作区 | **[待 PoC 核实]** 窗口库是否已处理 | 系统行为 | 系统行为 |
| Snap 布局 | **[待 PoC 核实]** 在 runner 里对最大化按钮区域返回 `HTMAXBUTTON`，拿到系统原生弹层（现在是模拟 Win+Z） | 不适用 | 不适用 |
| 单窗口 | 具名互斥量 + 激活已有窗口 | 系统本来就只启动一个实例 **[待 PoC 核实]** | GTK 应用 ID **[待 PoC 核实]** |

再次打开时把 `--route` 传给已有窗口，三个平台行为一致。

### 4.9 多语言

沿用现在的 key 设计：中文原文做 key，`t('继续播放')`。英文表由脚本从 [i18n.js](../../internal/ui/web/i18n.js) 一次性转成 Dart。

- 和 Go 后端 `internal/i18n` 的约定一致。
- 可以用脚本对比新旧两张表，检查遗漏。
- 现有英文表里"演职人员"有两个译法（[i18n.js:320](../../internal/ui/web/i18n.js#L320) 的 People 和 [:343](../../internal/ui/web/i18n.js#L343) 的 Cast），转换时去重。

### 4.10 设置表单

现有表单已经是数据驱动的（[app.js:4-65](../../internal/ui/web/app.js#L4-L65)）：8 个分组、10 种字段类型。搬成 Dart 常量：

| 字段类型 | 控件 |
|---|---|
| `text`、`number`、`password` | 输入框（密码带显示按钮） |
| `bool` | 开关 |
| `select` | 下拉（未知的当前值追加为一项） |
| `lines` | 多行文本 ↔ 字符串数组 |
| `maps` | `{src, dst}` 行编辑器 |
| `bypath` | `{player, match[]}` 行编辑器 |
| `icon` | 图标单选卡片 |
| `exe` | 每个播放器一行路径 |

配置在 Dart 里保持为 JSON 树，按点分路径读写，**不建强类型的配置类**。后端加一个配置项时前端只加一行描述。

**保存**

- 只发用户改过的节，带上加载时的 `revision`。没碰过的节不出现在请求里，也就不可能被旧副本覆盖。
- 收到 `config` 事件且 `revision` 变了：表单没有未保存的修改就直接重新加载；有的话提示"配置已在别处修改"。
- 保存时撞上 `409 config_conflict`：弹对话框，重新加载或取消。

### 4.11 测试

| 层 | 内容 |
|---|---|
| 契约 | `testdata/api/*.json` 一份样例，Go 的 handler 测试和 Dart 的模型解析测试共用 |
| 单元 | 取色算法（对同一张图，输出和 JS 版一致）、配置路径读写、来源适配、事件流的断线重连 |
| 组件 | 设置表单 10 种字段的读写往返、无限滚动、播放按钮防连点 |
| 截图对比 | 首页、详情、网格、设置，各跑 明 / 暗 × 顶栏 / 侧栏 |

审查报告里"修改导航要人工检查四种组合"这件事，由最后一行自动完成。

## 5. 功能对等清单（旧 → 新）

| 现有实现 | 功能 | Flutter 模块 | 备注 |
|---|---|---|---|
| `library-router.js` | 路由、导航高亮、来源切换、正在播放条、窗口按钮 | `shell/`、`core/window/` | 窗口桥接代码整体消失 |
| `theme.js` | 明暗、标题栏同步、悬浮滚动条 | `core/theme/` | 滚动条用 Flutter 自带的 |
| `i18n.js` | 文案 | `core/i18n/` | 脚本转换 |
| `library-core.js` | 卡片、货架、主视觉、播放、右键菜单、收藏 / 已看 | `core/source/`、共享组件 | 懒加载由列表组件自带 |
| `library-home.js` | 本地首页（7 s 轮播、取色背景、类型标签）、Emby 首页、合集、类型页、最近观看 | `home/`、`browse/` | |
| `library-browse.js` | 网格（每页 60，无限滚动，扫描时原地刷新）、搜索 | `browse/`、`search/` | 原地刷新由 `library` 事件驱动 |
| `library-detail.js` | 详情、分季、分集行、演职员、版本 / 音轨 / 章节、文件路径复制 | `detail/` | 本地和 Emby 合成一个页面 |
| `app.js` 设置部分 | 表单、YAML 编辑、更新、运行方式（自启 / 服务 / 快捷方式）、关于 | `settings/` | |
| `app.js` 媒体库部分 | 媒体库增删改、目录浏览、TMDB 设置、首页外观 | `library_admin/` | |
| `app.js` 刮削部分 | 扫描 / 取消 / 修复、进度、匹配列表、手动匹配弹窗、扫描气泡 | `scrape/` | 进度由 `scrape` 事件驱动 |
| `app.js` Emby / Trakt 部分 | 服务器增删改与切换、Trakt 设备授权 | `settings/`、`trakt/` | |

迁移时顺手修掉的已知问题（都来自审查报告或本次盘点）：

- H11 路由竞态、M28 主题多来源、L32 设置分类不在地址里、M30 配置被旧副本覆盖 —— 由架构解决。
- M29 右键"识别 / 刷新元数据"成功后没有反馈 —— 统一走提示条并刷新当前页。
- L29 合集卡片和影片 ID 撞号时收藏标记串位 —— 卡片的键带上类型。
- 匹配弹窗和服务器弹窗不响应 Esc。
- Trakt 授权码过期或被拒后页面一直轮询 —— 轮询移到守护进程后有明确的结束事件。

## 6. 打包、发版与更新

### 6.1 产物布局

三个平台用同一条规则：**界面放在名为 `ui-<tag>/` 的目录里，守护进程只启动和自己版本一致的那个。**

```
Windows   meowflix_<tag>_windows_<arch>.zip
          ├─ meowflix.exe
          └─ ui-<tag>/
             ├─ meowflix_ui.exe、flutter_windows.dll、data/
             └─ msvcp140.dll、vcruntime140.dll、vcruntime140_1.dll

Linux     meowflix_<tag>_linux_<arch>.tar.gz
          ├─ meowflix
          └─ ui-<tag>/
             └─ meowflix_ui、lib/、data/

macOS     meowflix_<tag>_darwin_<arch>.tar.gz
          ├─ meowflix
          └─ ui-<tag>/
             └─ meowflix_ui.app/
```

- **查找顺序**：可执行文件旁边的 `ui-<tag>/` → 系统安装位置（Linux `/usr/lib/meowflix/`，macOS `/usr/local/lib/meowflix/`）。都没有就开浏览器。
- **版本锁定**：界面和接口总是同一个版本，不存在兼容矩阵。
- **目录名带版本**是为了避开文件占用：界面开着的时候它的文件不能改名或覆盖。新版本解到新目录，旧目录在下次启动时清理。
- macOS 上直接执行 `meowflix_ui.app/Contents/MacOS/meowflix_ui` 并传参 **[待 PoC 核实]**；未签名应用在 Apple 芯片上能否直接运行也要验证 **[待 PoC 核实]**。
- 体积预计每个包增加十几到二十几 MB（压缩后）**[待 PoC 核实]**。

### 6.2 CI

| 任务 | 现在 | 改成 |
|---|---|---|
| Go 二进制 | Ubuntu 上交叉编译 6 个目标 | 不变 |
| Flutter 界面 | — | 每个系统各自的 runner 上构建 |
| 组装 | — | 新任务：把两者合进同一个压缩包 |
| 安装包 | 从压缩包二次打包 | 不变，自动带上 UI 目录 |
| `ci.yml` | `go vet`、`go test` | 加 `flutter analyze`、`flutter test`，以及三个平台的 `flutter build` |

- Windows ARM64、Linux ARM64 需要对应架构的 runner **[待 PoC 核实]**。**Windows ARM64 构建不了时，ARM64 包里放 x64 的界面**（由系统模拟执行），守护进程仍是原生的，不为此推迟进度。
- macOS 的界面构建成通用二进制，两个架构的包共用。
- Linux 的界面要在较老的发行版上构建，否则在旧系统上因 glibc 版本跑不起来。

### 6.3 更新器

现在的流程是：下载压缩包 → 校验 → **只解出 `meowflix(.exe)`** → 冒烟测试 → 改名替换（[install.go:84-102](../../internal/update/install.go#L84-L102)）。要做三件事，zip 和 tar.gz 两种格式都要支持：

1. **解出 UI 目录**：同一次下载里把 `ui-<tag>/` 解到可执行文件旁边。校验仍然是整包 SHA256 + 可选签名，不需要新的信任机制。
2. **自愈**：守护进程启动时如果找不到自己版本的 UI 目录，而且安装目录可写，就在后台下载本版本的压缩包补上。这一步是必需的：
   - **老版本的更新器只认识单个文件。** 从旧版升到第一个 Flutter 版本的用户，拿到的是新的 `meowflix`，没有 UI 目录。
   - 补齐之前开浏览器；补齐之后下次打开就是新界面。
3. **清理**：启动时删除版本不匹配的 `ui-*/`。

系统级安装（`.deb`、`.rpm`、`.pkg`）本来就不能程序内更新（现有的目录可写检查会把它判为不可安装），UI 目录随安装包走，不涉及上面的逻辑。

### 6.4 安装包

| 平台 | 改动 |
|---|---|
| Windows（NSIS） | 带上 UI 目录；卸载时删除所有 `ui-*` |
| Linux（nfpm） | 界面装到 `/usr/lib/meowflix/ui-<tag>/`，声明 GTK 依赖 |
| macOS（pkg） | 界面装到 `/usr/local/lib/meowflix/ui-<tag>/meowflix_ui.app`，命令行程序位置不变 |

## 7. 迁移流程

```
阶段 0  契约与 PoC ──┐
阶段 1  后端接口   ──┼─→ 阶段 2 基座 → 阶段 3 媒体库 → 阶段 4 设置与管理
                     │                                         │
                     └────────── 阶段 5 打包 / 更新 / CI ──────┤
                                                               ↓
                                                   阶段 6 其他平台验证
                                                               ↓
                                                   阶段 7 灰度与切换
                                                               ↓
                                                   阶段 8 清理
```

- 阶段 0–5 在 Windows 上开发和验证，CI 同时保证 macOS、Linux 能构建。
- 整个过程中 `main` 分支随时可发版：新界面在 `app/` 里独立演进，默认关闭。
- 旧网页从阶段 0 起冻结，只修严重问题。

### 阶段 0：契约与 PoC（1–1.5 周）

**做什么**

- 给现有接口补契约样例（`testdata/api/*.json`）和 Go 侧的 handler 测试，替换掉全零返回的 `fakeBackend`。这一步和审查报告 4.1 第二步是同一件事。
- 修 M25（列表返回 `null`）。
- 实现 `POST /api/session` 和只带 `status` 事件的 `/api/events`，够 PoC 用即可。
- 最小 Flutter 工程：读实例记录 → 换令牌 → 连事件流 → 首页轮播（含取色）+ 一个 5,000 条的海报网格 + 无边框窗口。

**是否继续的判据（在 Windows 上）**

| 项 | 标准 |
|---|---|
| 冷启动到首屏 | 不比 WebView2 窗口慢 |
| 海报网格滚动 | 流畅，内存稳定 |
| 中文字体 | 清晰，粗细一致，不出现日文字形 |
| 中文输入法 | 搜索框、设置输入框可正常输入 |
| 窗口 | 拖拽、缩放、最大化到工作区、Snap 布局、多显示器不同缩放比 |
| 事件流 | 守护进程重启、改端口后界面自动恢复 |
| 体积 | 压缩包增量可接受 |

**另外确认（不要求功能完整，只要求能构建并启动）**

- macOS、Linux 上 PoC 能构建并显示窗口。
- Windows ARM64 能否构建，不能就确定用 x64 兜底。

任何一项判据不过，先解决或调整方案，再进入后续阶段。

### 阶段 1：后端接口（1.5–2 周，可与阶段 0 后半并行）

3.4 表里除更新器之外的全部改动：令牌认证、完整的事件流（6 种事件）、Trakt 轮询下沉、错误格式统一、`api_level`、三个平台的启动器、`ui.shell`。

完成标志：

- 事件流和错误格式有 Go 侧的测试。
- `ui.shell: web` 时行为和现在完全一样，旧网页不受任何影响。

### 阶段 2：Flutter 基座（1.5–2 周）

接口客户端、事件流客户端、模型、`MediaSource` 两个实现、主题令牌、多语言、`WindowShell` 接口和 Windows 实现、外壳（两种导航布局、来源切换、服务器切换）、正在播放条、提示条。

完成标志：

- 外壳在 明 / 暗 × 顶栏 / 侧栏 四种组合下有截图对比测试。
- CI 上三个平台的 `flutter build` 通过。

### 阶段 3：媒体库浏览（约 3 周）

按"从只读到可写"的顺序：

1. 网格、最近观看、类型、合集（列表类，最简单）
2. 详情页（分季分集、演职员、版本 / 音轨 / 章节）
3. 首页（轮播、取色、货架）
4. 搜索
5. 播放、收藏 / 已看、右键菜单
6. 扫描时的原地刷新、扫描气泡

完成标志：日常"浏览 → 播放"全流程不需要回到旧界面。此时可以开始自用。

### 阶段 4：设置与管理（2.5–3 周）

1. 表单渲染器 + 常规 / 播放 / Emby 三个分类
2. 媒体库管理、目录浏览、TMDB 设置、首页外观
3. 刮削管理、手动匹配
4. Emby 服务器、Trakt
5. 更新、运行方式、YAML 编辑、关于

完成标志：第 5 节的清单逐项勾完。

### 阶段 5：打包、更新、CI（2–2.5 周，可与阶段 3、4 并行）

6.1–6.4 的全部内容，三个平台一起做。完成标志：

- 打 tag 能产出三个平台带界面的压缩包和安装包。
- Windows 上三条升级路径实测通过：旧版 → 新版（走自愈）、新版 → 新版、安装包覆盖安装。

### 阶段 6：其他平台验证（1–1.5 周）

在 macOS 和 Linux 上：

- 补完 `WindowShell` 的两个实现、单窗口、字体回退链。
- 把第 5 节的清单完整走一遍。
- 验证压缩包和安装包的安装、启动、升级、卸载。
- 验证守护进程退出后界面跟着退出（这两个平台没有作业对象，全靠 3.3 第 6 步）。

完成标志：三个平台的对等清单都勾完。如果某个平台有阻塞问题，该平台的 `ui.shell` 默认值留在 `web`，不拖住其他平台。

### 阶段 7：灰度与切换（跨 2–3 个版本）

| 版本 | `ui.shell` 默认值 | 说明 |
|---|---|---|
| N | `web` | 新界面随包分发，手动开启。收集反馈 |
| N+1 | `auto`（有 Flutter 界面就用） | 设置里保留"使用旧界面" |
| N+2 | `auto` | 去掉设置里的开关，配置文件里仍可写 `web` |

回退手段始终存在：改一行配置，或者删掉 UI 目录。

### 阶段 8：清理（0.5–1 周）

- 删除 `internal/webview2/`、`internal/window/`、`go-webview2` 依赖、`-window` 参数。
- **旧网页缩成救援页**：只保留状态、YAML 编辑、检查更新。它只在 UI 目录缺失（自愈下载中）或界面启动失败时出现。Cookie 认证和 `/login` 随它保留。
- 删除只有旧网页用的接口（如 `/api/trakt/device/poll`）。
- 不做 Flutter Web。

## 8. 风险

| 风险 | 影响 | 应对 |
|---|---|---|
| 老版本更新器拿不到 UI 目录 | 升级后没有新界面 | 自愈下载 + 浏览器兜底（6.3） |
| Flutter 不能交叉编译 | 发版流程变复杂、变慢 | 界面和 Go 分开构建再组装；Windows ARM64 有 x64 兜底 |
| 无边框窗口的系统集成细节 | 现有 900 行 Win32 代码处理的边角情况要重新验证 | 阶段 0 逐项验收，不过不往下走 |
| 中文字体回退 | 界面观感下降 | 显式指定每个平台的字体回退链，阶段 0 和阶段 6 验收 |
| 只在 Windows 上开发，其他平台的问题到阶段 6 才暴露 | 后期返工 | CI 从阶段 2 起三平台构建；阶段 0 确认 PoC 在三个平台都能启动；平台差异收在 `WindowShell` 和打包里 |
| macOS 未签名应用的启动限制 | 新界面在 macOS 上打不开 | 阶段 0 确认；不行就该平台保持浏览器方式，直到解决签名 |
| 事件流是新的后端代码 | 状态不同步的新类型 bug | 事件带完整状态而不是增量；断线重连后以快照为准；Go 侧有测试 |
| 两套界面并行期间的重复工作 | 过渡期每个界面改动要做两遍 | 旧网页冻结；迁移期间不加新功能 |
| 和审查报告里的数据丢失问题（C1、H1）抢人力 | 用户数据风险持续存在 | 那几项先修，再开始本方案 |

## 9. 已确定的决定

| # | 问题 | 决定 |
|---|---|---|
| 1 | 平台 | 从一开始以 Windows、macOS、Linux 为目标。先在 Windows 上验证，其他平台最后验证（3.5、阶段 6） |
| 2 | 旧网页的终态 | 缩成救援页，只在 UI 目录缺失或界面启动失败时用。不保留完整旧网页，不做 Flutter Web（阶段 8） |
| 3 | Windows ARM64 构建不了时 | 用 x64 界面兜底，不推迟整体进度（6.2） |
| 4 | 多语言 key | 沿用现在的设计：中文原文做 key（4.9） |
| 5 | 迁移期间是否加新功能 | 不加。对等完成、旧界面下线之后再加（第 2 节） |
| 6 | 界面与守护进程的接口 | 直接按最终形态做：Bearer 令牌、事件流、统一错误格式、按节保存。不做照搬网页的过渡设计（1.3） |
