# MeowFlix — Flutter UI 迁移 TODO

> 依据：[06-flutter-ui-migration.md](06-flutter-ui-migration.md) 的第 7 节阶段划分
> 本次改动明细：[07-ui-migration-changes.md](07-ui-migration-changes.md)
> 更新日期：2026-12-09　状态：阶段 0－2 基本完成、阶段 3 进行中（本地库网格已完成）

图例：`[x]` 已完成　`[~]` 部分完成　`[ ]` 未开始

## 阶段 0：契约与 PoC

**接口**

- [x] `POST /api/session`：launch key 换 Bearer 令牌（复用现有会话表）
- [x] `requireSession` 同时接受 Cookie 与 Bearer
- [x] `GET /api/events`：SSE，连接后先发 status / now_playing / scrape 快照，15s 心跳
- [x] `Status` 增加 `api_level`
- [x] 错误体统一为 `{error, code}`
- [x] 契约样例 `testdata/api/*.json` 与对应 handler 测试（替换 `fakeBackend`）——9 个端点，见 07 文档第 10 节
- [x] 列表接口统一返回 `[]` 而非 `null`（审查报告 M25）——9 处 `nonNil` 归一化

**PoC（Flutter）**

- [x] 最小工程：读实例记录 → 换令牌 → 连事件流
- [x] 无边框窗口外壳（Windows 自绘标题栏与按钮，macOS 红绿灯留白）
- [x] 首页轮播 + 背板取色
- [x] 5,000 条海报网格（滚动流畅度、内存稳定性）——5,000 条种子数据实测，见 07 文档 7.3
- [ ] 中文字体检查（无日文字形、粗细一致）
- [ ] 中文输入法检查（搜索框、设置输入框）
- [ ] 窗口行为实测（拖拽、缩放、最大化到工作区、Snap、多显示器不同缩放）
- [ ] 事件流恢复实测（守护进程重启、`ui.listen` 改端口）
- [ ] 压缩包体积增量评估
- [ ] macOS、Linux PoC 构建并显示窗口
- [ ] Windows ARM64 构建可行性确认

## 阶段 1：后端接口

- [x] Bearer 令牌认证
- [x] 事件流 6 种事件（`status` / `now_playing` / `scrape` / `library` / `config` / `trakt`）
- [x] `api_level` 契约版本
- [x] 事件发布点：`setStatus`、刮削开始 / 进度 / 结束、Trakt 轮询结果
- [x] 错误体 `{error, code}`（`writeErr` + `errorCode`）
- [x] 配置项 `ui.shell: auto | flutter | web`（解析 + 校验）
- [~] Trakt 设备授权轮询下沉：结果已发事件，但轮询仍由界面调用
- [ ] 错误体覆盖 `library.go`、图片接口、守卫层的手写纯文本响应
- [ ] 列表接口返回 `[]`
- [ ] 三平台界面启动器支持 Flutter（`spawn_windows.go`、`spawn_other.go`、`features.go`、`cmd/meowflix/main.go`），找不到 UI 目录则回落浏览器
- [ ] 启动器读取并消费 `ui.shell`
- [ ] 更新器解出 UI 目录、自愈、清理（`internal/update/install.go`）
- [ ] Go 测试：`POST /api/session`、`GET /api/events`、事件桥接、`ui.shell: web` 行为不变

## 阶段 2：Flutter 基座

- [x] 接口客户端（Bearer、语言头、错误映射、`TransportException`）
- [x] 事件流客户端（自实现 SSE 解析、心跳、重连）
- [x] 模型：`DaemonStatus`、`MediaItem`、`Page`、`ItemQuery`、`ApiException`
- [x] 主题令牌（明 / 暗两套，取自旧 `style.css`）
- [x] 多语言骨架：稳定英文 key + 按语言分文件 + 三级回退，加语言只需一个文件 + 一行注册（见 07 文档第 8、9 节与 09-i18n.md）
- [x] `WindowShell` 接口 + `window_manager` 实现
- [x] 外壳：顶栏 / 侧栏两种导航、标题栏、状态提示条、正在播放条
- [x] `PageChrome` 单一框架来源 + 路由 → 页面类别映射
- [x] 路由表（设置页 tab 路径化，修 L32）
- [x] 连接等待页（45s 超时、版本不匹配提示）
- [x] 迁移到 `material_ui` 包（19 个 import 已替换，`flutter analyze` 无告警）
- [x] 单元测试：模型解析、SSE 解析、路由分类（7 个用例）
- [~] `LocalSource` / `EmbySource` 两个 `MediaSource` 实现：`LocalSource` 完成，`EmbySource` 待做
- [ ] 来源切换、服务器切换（目前只显示当前来源徽标）
- [x] 图片加载与缓存层（含 Bearer 头，256 条 LRU + 并发去重）
- [ ] 四种组合（明 / 暗 × 顶栏 / 侧栏）截图对比测试
- [ ] CI 三平台 `flutter build` 绿灯

## 阶段 3：媒体库浏览

- [~] 网格、最近观看、类型、合集：分页网格与三类列表已完成，合集专用视图待做
- [~] 详情页：分季分集、演职员、文件路径已完成；版本 / 音轨 / 章节待做
- [ ] 搜索（关键词、演职员搜索，`q` 入地址）
- [ ] 播放与播放控制、正在播放条接真实进度
- [ ] 收藏、已看标记、合集编辑
- [ ] 扫描中原地刷新（消费 `library` 事件）

## 阶段 4：设置与管理

- [ ] 表单渲染器与字段校验
- [ ] 常规、播放、媒体服务器、刮削、媒体库、更新、关于各分类
- [ ] 刮削进度（消费 `scrape` 事件）
- [ ] Trakt 设备授权（消费 `trakt` 事件，去掉界面轮询）
- [ ] 日志查看、配置热重载冲突提示

## 阶段 5：打包、更新、CI

- [ ] 产物布局（UI 目录与守护进程同级）
- [ ] 三平台构建任务
- [ ] 更新器解包 UI 目录并自愈
- [ ] 安装包（Windows 安装器、macOS app/dmg、Linux 包）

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
| `flutter test` | 51 / 51 通过（含 16 个 i18n、12 个详情/首页解析、4 个详情页组件用例） |
| `flutter build windows --debug` | 通过（首次构建需管理员权限建插件符号链接） |
| 端到端联调（守护进程 + UI） | 通过：握手、事件流、外壳渲染正常 |
| 本地库网格（5,000 条种子） | 通过：84 次请求收敛，滚动 40 次内存 +4.4 MB，无异常输出 |
| 国际化 key 改造 | 通过：中文与英文界面逐页核对，无 key 泄漏 |
| 新增语言流程 | 通过：临时加一份只翻 2 条的日语表，未翻条目回退英文，测试自动覆盖 |
| Go 侧 i18n key 改造 | 通过：86 个英文 key 与中英两表对齐，AST 校验无中文直传，临时日语表只翻 1 条时仅报告不失败 |
| 接口契约样例 | 通过：9 个端点固化到 `testdata/api/`，结构化比对 + 禁止 `null`；去掉一处归一化即可复现失败 |
| 空列表返回 `[]` | 通过：9 处列表归一化，运行时 `/api/local/search?q=`、`/api/emby/servers` 均返回 `[]` |
| 详情页 | 通过：分季分集、演职员、文件路径；4 个组件测试，真机截图（演示库无剧集数据） |
| 首页轮播与背板取色 | 通过：8 秒自动切换实测（标题与圆点同步变化），取色经真实 PNG 解码测试 |

## 建议的下一步顺序

1. ~~详情页（`/item/:id`）：接 `/api/local/item/{id}`，做分季分集与演职员~~——已完成，版本 / 音轨 / 章节待做。
2. ~~首页轮播与取色~~——已完成；无边框窗口实测、中文字体与输入法检查仍待做。
3. 启动器接 `ui.shell` + 三平台构建任务，让 CI 从阶段 2 起持续保证可编译。
4. 补 `POST /api/session` 与 `GET /api/events` 的 Go 测试，稳定契约后再铺开页面。
