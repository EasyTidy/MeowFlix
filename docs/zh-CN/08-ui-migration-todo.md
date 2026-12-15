# MeowFlix — Flutter UI 迁移 TODO

> 依据：[06-flutter-ui-migration.md](06-flutter-ui-migration.md) 的第 7 节阶段划分
> 本次改动明细：[07-ui-migration-changes.md](07-ui-migration-changes.md)
> 更新日期：2026-12-09　状态：阶段 0 接口完成、阶段 1 完成、阶段 2 基本完成、阶段 3 进行中（本地库网格已完成）；批次 A+B（CI 安全网、事件收口、启动器、更新器、发版）已完成，见 07 文档第 12 节

图例：`[x]` 已完成　`[~]` 部分完成　`[ ]` 未开始

## 阶段 0：契约与 PoC

**接口**

- [x] `POST /api/session`：launch key 换 Bearer 令牌（复用现有会话表）
- [x] `requireSession` 同时接受 Cookie 与 Bearer
- [x] `GET /api/events`：SSE，连接后先发 6 种事件快照（status / now_playing / scrape / trakt / library / config），15s 心跳；队列溢出发 `resync` 并重发快照
- [x] `Status` 增加 `api_level`
- [x] 错误体统一为 `{error, code}`
- [x] 契约样例 `testdata/api/*.json` 与对应 handler 测试（替换 `fakeBackend`）——9 个端点，见 07 文档第 10 节
- [x] 列表接口统一返回 `[]` 而非 `null`（审查报告 M25）——9 处 `nonNil` 归一化

**PoC（Flutter）**

- [x] 最小工程：读实例记录 → 换令牌 → 连事件流
- [x] 无边框窗口外壳（Windows 自绘标题栏与按钮，macOS 红绿灯留白）
- [x] 首页轮播 + 背板取色
- [x] 5,000 条海报网格（滚动流畅度、内存稳定性）——5,000 条种子数据实测，见 07 文档 7.3
- [~] 中文字体检查：界面中文（导航、搜索框提示）正常渲染，输入法实测无豆腐块；日文字形与逐级字重仍需目视核对
- [x] 中文输入法检查（Windows 微软拼音，搜索框）：组词、候选选择、中英切换、退格、回车提交均正常；回车后光标保持、不再全选
- [x] 窗口行为实测（Windows）：拖拽移动、边缘缩放、最小尺寸 960×600、最大化/还原、左右 Snap 均通过；双显示器 DPI 144↔120 切换正常，布局无溢出
- [x] 事件流恢复：`ui.listen` 改端口已修复并实测（客户端重读实例记录、重新换令牌）；Windows 上守护进程退出会由 kill-on-close 关闭界面，属设计行为，Linux/macOS 的重启路径待实测
- [x] 压缩包体积增量评估：界面目录 28.0 MB 未压缩 / 11.6 MB zip
- [ ] macOS、Linux PoC 构建并显示窗口
- [ ] Windows ARM64 构建可行性确认

## 阶段 1：后端接口

- [x] Bearer 令牌认证
- [x] 事件流 6 种事件（`status` / `now_playing` / `scrape` / `library` / `config` / `trakt`）+ 溢出 `resync`
- [x] `api_level` 契约版本
- [x] 事件发布点：`setStatus`、刮削开始 / 进度（2s 节流）/ 结束、手动识别、修复结束、标记已看、影库增删改、Trakt 轮询与设置变更、配置重载
- [x] 错误体 `{error, code}`（`writeErr` + `errorCode`）
- [x] 配置项 `ui.shell: auto | flutter | web`（解析 + 校验）
- [x] Trakt 设备授权轮询下沉：守护进程在 `StartTraktDevice` 后用 `safeGo` 轮询（`internal/daemon/trakt.go:147`），结果发 `trakt` 事件，界面只消费事件
- [x] 错误体覆盖 `library.go`、图片接口、守卫层的手写纯文本响应（契约样例 9 个端点）
- [x] 列表接口返回 `[]`
- [x] 三平台界面启动器支持 Flutter（`internal/instance/uilauncher.go`、`spawnui_*.go`、`features.go`、`cmd/meowflix/main.go`），找不到 UI 目录则回落浏览器
- [x] 启动器读取并消费 `ui.shell`（`ui.shell: web` 有测试保证行为不变）
- [x] 更新器解出 UI 目录、自愈、清理（`internal/update/shell.go`）
- [x] Go 测试：`POST /api/session`、`GET /api/events`、事件桥接、`ui.shell: web` 行为不变

## 阶段 2：Flutter 基座

- [x] 接口客户端（Bearer、语言头、错误映射、`TransportException`）
- [x] 事件流客户端（自实现 SSE 解析、心跳、重连）
- [x] 模型：`DaemonStatus`、`MediaItem`、`Page`、`ItemQuery`、`ApiException`
- [x] 主题令牌（明 / 暗两套，取自旧 `style.css`）
- [x] 多语言骨架：稳定英文 key + 按语言分文件 + 三级回退，加语言只需一个文件 + 一行注册（见 07 文档第 8、9 节与 09-i18n.md）
- [x] `WindowShell` 接口 + `window_manager` 实现
- [x] 外壳：顶栏 / 侧栏两种导航、标题栏、状态提示条、正在播放条
- [x] 顶栏单行化：品牌靠左、导航以窗口水平居中、工具栏靠右；搜索 / 设置 / 媒体库改成图标，媒体库图标下拉可切本地或 Emby（多服务器可直接选，走 `POST /api/emby/servers/current`）；Windows 的窗口按钮并入同一行
- [x] `PageChrome` 单一框架来源 + 路由 → 页面类别映射
- [x] 路由表（设置页 tab 路径化，修 L32）
- [x] 连接等待页（45s 超时、版本不匹配提示）
- [x] 迁移到 `material_ui` 包（19 个 import 已替换，`flutter analyze` 无告警）
- [x] 单元测试：模型解析、SSE 解析、路由分类（7 个用例）
- [x] `LocalSource` / `LibSource` 两个 `MediaSource` 实现：`LibSource` 适配 `/api/library/*`（home / items / item / episodes / image / play / playstate），数据形状差异由适配层吸收并加单测
- [x] 来源切换、服务器切换：`sourceModeProvider`（auto / local / lib）+ `mediaSourceProvider` 按当前来源选实现；设置页「媒体库来源」卡片可切来源与运行时服务器（`POST /api/emby/servers/current`）
- [x] 图片加载与缓存层（含 Bearer 头，256 条 LRU + 并发去重）
- [ ] 四种组合（明 / 暗 × 顶栏 / 侧栏）截图对比测试
- [~] CI：PR 上 Windows 的 `flutter analyze` + `flutter test` 已接入；三平台 `flutter build` 在 `release.yml`，待首个 tag 实测
- [x] Flutter SDK 版本固定（`app/.flutter-version` = 3.50.2），CI 与本地一致

## 阶段 3：媒体库浏览

- [x] 网格、最近观看、类型、合集：分页网格、三类列表、合集网格与合集页（`/collection/:id`）均已完成
- [x] 详情页：分季分集、演职员、文件路径、版本选择、音轨选择与章节展示均已完成
- [x] 搜索：关键词搜索页（`q` 入地址、300ms 防抖、结果网格、输入法组合期不触发搜索）；筛选条默认勾选影视+剧，还可勾选集、演员、媒体服务器（多服务器下拉切换），不勾选媒体服务器时搜本地库，全部类型不勾选则不发请求；`kind`/`by`/`src`/`server` 入地址可复现；演职员搜索按 `by=person` 走 `people` JSON 精确匹配，详情页点演职员即可查其作品；媒体服务器走 `/api/library/persons` + `PersonIds`
- [~] 播放与播放控制、正在播放条接真实进度：本地播放的暂停 / 继续 / 停止 / 拖动进度已实现，进度随 `now_playing` 每 3 秒更新；待真实播放实测
- [x] 收藏、已看标记：两个来源都可写——本地库走 `/api/local/*`，媒体服务器经 `UserState` 代理到 Emby 的 `FavoriteItems` / `PlayedItems`（实测改写真生效并已还原）
- [x] 合集编辑：手动合集独立成表，id 走 `1<<40` 区间与 TMDB 合集共用一个 id 空间；可新建 / 改名 / 删除 / 增删影片，TMDB 合集因每次刮削会重写而拒绝写入（409）
- [x] 扫描中原地刷新（后端扫描进度按 2s 节流发布 `library`，首页 / 网格 / 详情页监听 revision）

## 阶段 4：设置与管理

- [x] 表单渲染器与字段校验：`SettingsTab` + `SettingsDraft` 统一加载/编辑/保存，保存带 revision，409 冲突提示
- [x] 常规、播放、媒体服务器、刮削、媒体库、更新、关于各分类已完成（刮削含 TMDB / 媒体库目录 / 扫描 / 修复 / 未匹配列表 / 手动匹配）
- [x] 刮削进度（消费 `scrape` 事件）：阶段、进度条、已匹配/失败、当前文件、识别/修复后台任务
- [x] Trakt 设备授权：轮询已下沉守护进程，界面消费 `trakt` 事件，显示授权码/链接并等待连接；真实授权待用户配置凭据后验证
- [x] 日志查看（`GET /api/log` 尾读 + 「关于」页日志卡）与配置热重载冲突提示（revision 409）已完成

## 阶段 5：打包、更新、CI

- [x] 产物布局（`ui-<tag>/` 与守护进程同级）
- [x] 三平台构建任务（`release.yml` 的 `flutter` 任务；Windows ARM64 复用 x64 界面，macOS 共用通用包）
- [x] 更新器解包 UI 目录并自愈（`Install` 解界面、`EnsureShell` 启动自愈、`PruneShellDirs` 清理）
- [~] 安装包：Windows NSIS 与 Linux nfpm / macOS pkg 已带 UI 目录，待真实发版验证

## 阶段 6：其他平台验证

- [ ] macOS：红绿灯留白、字体、窗口按钮缺失时的布局
- [ ] Linux：系统标题栏、字体回退、`utf8` locale
- [ ] 输入法、HiDPI、多显示器逐项过一遍

## 阶段 7－8：灰度与清理

- [ ] `ui.shell: auto` 灰度、按版本推进
- [ ] 旧网页冻结与下线
- [ ] 删除 `internal/ui/web`、`theme.js`、`i18n.js` 等页面资源
- [ ] 移除 `api/launch` 的浏览器路径（若不再需要）

## 最近一次验证

| 检查 | 结果 |
|---|---|
| `go build ./...` | 通过 |
| `go test ./internal/ui ./internal/daemon ./internal/config` | 通过 |
| `flutter analyze` | No issues found |
| `flutter test` | 124 / 124 通过（含 Lumen token、设置页卡片导航与行布局断言、`LibSource` 数据形状与端点映射、下拉焦点外环、「配置文件服务器」、品牌标识、合集编辑、按人搜索与顶栏三段布局回归） |
| `flutter build windows --debug` | 通过（12-10 13:00）：junction 回退补丁绕过开发者模式限制；真机截图确认首页 / 电影页 |
| Lumen UI 落地 | 通过：`analyze` 无告警、119 项测试通过、widget golden 截图核对；偏差见 07 文档第 30 节 |
| 设置页改版 | 通过：分类卡片 + `/settings/<id>` 面包屑、共享行组件，真机核对 4 个路由（07 §30.6） |
| 构建恢复 | 通过：`windows/flutter/ephemeral/.plugin_symlinks` 用 junction 恢复，`flutter_tools` 加 1314 回退；修复 `home_page` dispose 写 provider 异常（07 §30.5） |
| 端到端联调（守护进程 + UI） | 通过：握手、事件流、外壳渲染正常 |
| 本地库网格（5,000 条种子） | 通过：84 次请求收敛，滚动 40 次内存 +4.4 MB，无异常输出 |
| 国际化 key 改造 | 通过：中文与英文界面逐页核对，无 key 泄漏 |
| 新增语言流程 | 通过：临时加一份只翻 2 条的日语表，未翻条目回退英文，测试自动覆盖 |
| Go 侧 i18n key 改造 | 通过：86 个英文 key 与中英两表对齐，AST 校验无中文直传，临时日语表只翻 1 条时仅报告不失败 |
| 接口契约样例 | 通过：9 个端点固化到 `testdata/api/`，结构化比对 + 禁止 `null`；去掉一处归一化即可复现失败 |
| 空列表返回 `[]` | 通过：9 处列表归一化，运行时 `/api/local/search?q=`、`/api/emby/servers` 均返回 `[]` |
| 详情页 | 通过：分季分集、演职员、文件路径；4 个组件测试，真机截图（演示库无剧集数据） |
| 首页轮播与背板取色 | 通过：8 秒自动切换实测（标题与圆点同步变化），取色经真实 PNG 解码测试 |
| 批次 A：CI 安全网 | 通过：`ci.yml` 新增 Windows Flutter 任务；`app/.flutter-version` 固定 3.50.2 |
| 批次 A：事件收口 | 通过：快照 6 种事件、library/config 发布点、溢出 `resync`；新增 5 个 ui 测试 |
| 批次 A：Flutter 语言与 trakt | 通过：`flutter analyze` 无告警、`flutter test` 51/51；去掉了等待页/错误页的 `'zh'` 硬编码 |
| 批次 B：启动器 | 通过：`ui.shell: web` 不启动 Flutter 有测试；`auto`/`flutter` 解析 `ui-<tag>/` |
| 批次 B：更新器 | 通过：解出界面、路径穿越拒绝、自愈下载三个 Go 测试 |
| 批次 C：事件流恢复 | 发现并修复：`ui.listen` 改端口后客户端仍连旧地址。修复后同一界面进程 18197↔18198 自动跟随，无需重启 |
| 批次 C：体积 | 界面目录 28.0 MB / zip 11.6 MB（15 个文件） |
| 批次 C：Windows 输入法 | 通过：微软拼音组词与候选正常；修复了回车后失焦（`onEditingComplete`）与全选（`selectAllOnFocus: false`） |
| 批次 C：Windows 窗口行为 | 通过：拖拽 +108,+53；400×300 被夹到最小 960×600；左右 Snap 与最大化/还原正常；144↔120 DPI 切换后布局正常 |
| 搜索页（批次 D 首项） | 通过：`q` 入地址、防抖、结果网格；API 实测 `星际` 5 条、`星际穿越` 2 条 |
| 播放控制（批次 D） | 通过：`POST /api/local/playstate` 校验与空闲 503 实测；本地播放进度随事件推送，播放条含暂停 / 继续 / 停止 / 拖动；用户实测播放条出现、暂停继续同步、拖动正常 |
| 已看 / 收藏（批次 D） | 通过：详情页两个按钮组件测试（乐观更新、文案切换）；媒体服务器侧直连 Emby 校验 `IsPlayed` 由 False→True→False |
| 合集视图（批次 D） | 通过：API 实测 77 个合集、首个合集 2 部电影；合集网格与合集页组件测试；手动合集增删改实测（新建 → 加 3 部 → 删） |
| 详情页版本/音轨/章节（批次 D） | 通过：API 实测 item 14000 有 2 条音轨、32 个章节（probe ok）；组件测试覆盖版本切换后的播放参数；音轨下拉与章节条渲染正常 |
| 搜索 / 类型页（审查 H5） | 通过：搜索改走 `/api/local/search`（含剧集/分集）；类型页合并电影与剧集并按评分排序；JSON 适配器测试覆盖 |
| 网格滚动中刷新（审查 H6） | 通过：在途请求期间到达的 `library` 刷新会排队补跑，受控 Completer 测试确认最终为新数据 |
| 设置表单（批次 E 首片） | 通过：常规 / 播放 / 媒体服务器 / 媒体库 / 更新 / 关于 六个分类可编辑并保存；`SettingsDraft` 单测与通用页组件测试；`flutter test` 69/69 |
| 刮削分类与进度（批次 E） | 通过：API 实测 5 个媒体库目录、TMDB 已配置、索引 485 部电影/48 部剧集；刮削页组件测试；进度由 `scrape` 事件驱动；`flutter test` 74/74 |
| Trakt 设备授权（批次 E） | 通过：守护进程后台轮询 + `trakt` 事件（含 device_code/user_code/URL）；设置页等待与已连接两种状态组件测试；真实授权待配置凭据 |
| 日志查看（批次 E） | 通过：`GET /api/log?lines=5` 本机返回 640 字符；About 页日志卡组件测试；Go 路由测试；`flutter test` 78/78 |
| 未匹配/手动匹配（批次 E） | 通过：未匹配卡片组件测试与模型解析；本机当前 0 个未匹配/失败条目，真实 TMDB 搜索待有数据时验证；`flutter test` 79/79 |
| 审查 M8：事件消费者 | 通过：`scrape` 进度、`trakt` 授权、`config` 快照文档均被解析；推送的 config 文档跳过 HTTP 拉取有测试；`flutter test` 81/81 |
| 组件设计落地（12 文档） | 通过：令牌/主题/卡片/网格/状态块/播放条/表单/顶栏按设计调整；`copyWith` 修复；`flutter test` 83/83 |
| 可选云母 + 沉浸式顶栏 | 通过：`flutter_acrylic` 加载无错误；本机 Windows 11 26300 启用 `ui.backdrop: mica`；首页/详情顶部图延伸到顶栏、滚动 4px 后变为毛玻璃（`BackdropFilter` 模糊 18、72% 纸面色）；`flutter test` 84/84 |
| 实际安装目录部署 | 通过：`D:\ProgramData\meowflix` 换上新 exe + `ui-v0.0.0-local/`，旧 exe 备份为 `.bak-20261209-195441`；启动后监听 18096、界面自动拉起并连上事件流、Emby 会话恢复 |
| `go build ./...` / `go vet` / `go test ./...` | 全部通过（新增 12 个 Go 用例） |

## 建议的下一步顺序

1. ~~详情页（`/item/:id`）：接 `/api/local/item/{id}`，做分季分集与演职员~~——已完成，版本 / 音轨 / 章节待做。
2. ~~首页轮播与取色~~——已完成；无边框窗口实测、中文字体与输入法检查仍待做。
3. ~~启动器接 `ui.shell` + 三平台构建任务~~——已完成（批次 B）；首个 tag 发版时验证三个平台的产物。
4. ~~补 `POST /api/session` 与 `GET /api/events` 的 Go 测试~~——已完成（批次 A）。
5. 进入批次 C（阶段 0 判据实测）或批次 D（阶段 3 剩余页面），两者可并行；见 10 文档第 4 节的顺序取舍。
