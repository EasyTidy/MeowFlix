# MeowFlix 首次使用与快速投放实施方案

> 2026-12-29 · 待评审，未实施 · 代码基线 `main@b04d546` · 需求来源：`docs/meowflix-first-run-draft.pdf`（工作区草案）

## 1. 交付目标与范围

**首期只解决一件事：让第一次打开桌面版的用户，知道如何连接服务器，并能从 Emby / Jellyfin 网页把影片投到本机。** 不把建库、刮削、TMDB Key、编辑 YAML 或观看进度同步变成前置步骤。

| 阶段 | 交付内容 | 粗估（单人） | 发布关系 |
|---|---|---:|---|
| P0 首次投放 | 两屏引导、外置播放器自动选择、真实投放反馈、中英文文档和回归 | 4～6 人天 | 独立发布，本文详细拆解 |
| P1 内置播放器接收投放 | 未安装外置播放器也能接收网页投放 | 3～6+ 人天 | 单独设计，不阻塞 P0 |
| P2 统一续播 | 本地进度单向回写，验证后再做服务器进度拉取和冲突处理 | 7～12 人天 | 独立立项，不阻塞 P0/P1 |

**验收口径：** 在桌面版已安装、服务器及测试媒体可用、网页已登录、已有受支持的外置播放器时，从双击程序到网页 Play On 后本机实际出画，目标 ≤ 3 分钟。手动连接最多填写地址、用户名、密码；发现服务器后可少填。计时用于人工验收，不上传遥测，不承诺所有网络环境下的耗时。

P0 以 Windows Flutter 桌面版实机验证为主，Go 逻辑保持跨平台。Web 设置页和 headless 包保留原行为，不要求复制引导。首期不改播放协议、不重写播放器驱动、不增加 SQLite 表、不强制迁移旧配置，不承诺 PotPlayer 的暂停、拖动或进度回传。

## 2. 用户流程

```text
首次进入 /settings 或 /home
  ├─ 已配置 / 已跳过 / 状态不可确定 → 原页面，设置里可手动进入「快速投放」
  └─ 确认是首次使用 → 连接服务器（同时检查播放器）
       ├─ 仅使用本地媒体库 → /settings/library，不要求联网或登录
       ├─ 稍后设置 → 原页面，不重复弹出
       └─ 发现并选择服务器 / 手动填三项 → 测试连接 → 保存并启用投放
            ├─ 没有可用播放器 → 选择文件 / 重新检测 / 稍后处理
            └─ 服务器会话与播放器均就绪 → 展示设备名和 Play On 操作
                 ├─ 收到网页投放并成功启动 → 展示实际播放器 → 进入首页
                 └─ 失败 → 显示具体原因和修复入口，可重试或直接离开
```

### 屏一：连接服务器

- 标题「用本机播放器播放 Emby / Jellyfin 视频」。主按钮「连接并开启投放」，次入口「仅使用本地媒体库」「稍后设置」。沿用 Lumen 组件、当前主题和中英文翻译。
- 提供「发现局域网服务器」按钮，用户点击才发起发现；发现失败、超时或列表为空时仍可手填。公开用户、免密账号沿用现有逻辑。手填默认不展示名称、设备名、API Key、TLS 和服务器类型；高级设置保留在原设置页。
- 本机探测不阻塞输入。显示推荐播放器、切换入口及能力限制。未找到时允许先保存服务器，不把登录失败和播放器缺失混为一谈。

### 屏二：验证投放

- 分别显示「已登录」「投放连接就绪」「播放器可用」。显示实际设备名和服务器名，提供「打开服务器网页」「复制设备名」「更换播放器」「进入首页」。打开已验证服务器的 HTTP(S) 网页地址，保留反代子路径，不拼接密码、令牌或 API Key。
- 指引「在网页点播放到 / Play On → 选择该设备 → 播放一部影片」。网页不可打开时显示可复制地址；长时间未投放只显示排查提示，不判定失败，不阻止退出。
- 只在收到新的远程播放指令且播放器启动成功后显示「已收到投放，已启动 {播放器}」。驱动启动不等于首帧已解码，不显示未经验证的“已出画”。

## 3. 实施任务（建议按独立 PR 顺序交付）

### PR 1：识别首次启动，保护旧用户（0.5 人天）

**涉及：** `internal/config/firstrun.go`、`internal/daemon/daemon.go`、`internal/ui/`、`pkg/scrape/store.go` 现有设置读写能力。

- [ ] 保留 `EnsureFile` 等现有调用契约，在实际创建配置的分支提供 `created` 结果给 daemon。只有新建桌面配置、数据库也为新库且无预置服务器和媒体库时，初始化 `settings` 键 `ui.onboarding.cast.v1=pending`。保留开发版与正式版隔离；headless 不初始化。配置或数据库创建失败、无法确认新旧时不自动弹出。
- [ ] 不以“没有服务器”“本地条目为零”或“缺少标记”推断新用户。已有 YAML、已有数据库、纯本地用户、空库、私密库锁定、服务器临时断线均不得触发。
- [ ] 新增回环 API `GET /api/onboarding` 和 `PUT /api/onboarding`，使用现有 UI 鉴权和请求校验。读取仅返回引导状态；写入只允许 `skipped`、`local`、`configured`、`verified`，幂等，禁止任意设置键透传。`pending` 只由初始化写入；无标记为 `inactive`。
- [ ] 「稍后设置」写 `skipped`，「仅使用本地媒体库」写 `local`，成功保存服务器写 `configured`，实际远程启动后写 `verified`。只有 `pending` 可自动展示；关闭未提交的窗口下次可继续。若已保存服务器但写标记失败，重新检查已有配置，避免再次要求添加。手动重开不清空设置，不降级已验证状态。
- [ ] 测试全新安装、旧库配新 YAML、新库配旧 YAML、重复启动、不可写目录、headless 及开发版。状态接口缺失或失败时回到原页面。

### PR 2：投放专用播放器选择（1～1.5 人天）

**涉及：** `internal/config/config.go`、`internal/config/firstrun.go`、`internal/daemon/player_detect.go`、`internal/app/app.go`、`pkg/player/registry.go`、`app/lib/features/settings/playback_page.dart`、示例配置。

- [ ] 新增可选 `players.cast`：空值沿用旧行为，`auto` 自动选择，或明确指定 `mpv`、`vlc`、`mpc-hc`、`potplayer`。仅新建桌面配置写 `auto`，全局 `Default()` 不填此字段。旧版明确指定的播放器、`players.by_path`、`players.exe` 及 `players.default` 原样保留。
- [ ] 复用 `GET /api/players/detect` 和现有探测器。将候选选择提取成可注入、可单测的 Go 函数；由 daemon 提供探测结果给 app，避免 `internal/app` 反向依赖 daemon。检查已配置路径是否有效，不改写用户路径，不将临时探测结果永久填进 YAML。
- [ ] 选择顺序：原有路径规则优先 → 明确指定的投放播放器 → `auto` 下按 **mpv → VLC → MPC-HC → PotPlayer** 选择可用的驱动。手选失效时给出修复入口，不静默换播放器。仅 PotPlayer 可用时明确提示「支持启动和停止，不支持进度回传」。
- [ ] 投放使用独立注册表或选择策略，不修改本地播放共享注册表。注意 `runRemote()` 的控制器也服务应用内服务器点播：在 `pkg/playback/controller.go` 的 WebSocket `dispatch` 与直接 `Play()` 入口区分来源，只有远程新会话使用投放策略。追加队列沿用已有会话策略。原本地库、CLI、MCP、应用内点播行为保持不变。
- [ ] 设置页新增「投放播放器」，与「默认播放器」分开。引导页和设置页共用同一选择结果及文件选择器。手动修改时基于最新配置只改相应字段，沿用现有配置校验、敏感字段保留和重载机制；与服务器保存串行，禁止拿旧草稿覆盖新账号。重新检测应刷新运行时选择，不要求重启。
- [ ] 测试仅 VLC、仅 PotPlayer、多个可选、无播放器、手动路径无效、`by_path` 覆盖、旧配置默认 `builtin → mpv`、切换后本地仍用内置播放器、保存设置后新字段不丢失。

### PR 3：让投放就绪与启动结果可验证（0.75～1.25 人天）

**涉及：** `pkg/mediaserver/emby/websocket.go`、`pkg/playback/{controller,session}.go`、`internal/app/app.go`、`internal/daemon/daemon.go`、`internal/ui/server.go`、`app/lib/core/models/status.dart`。

- [ ] 保留原 `connected` 的认证语义。在 `connectOnce` 完成能力注册和 WebSocket 建连后报告就绪；断线、重连、停用、换服时立即撤销。播放器缺失独立展示，不把已登录误报成可播放。
- [ ] 在既有 `/api/status` 增加可选 `cast` 对象，通过现有状态刷新机制更新。建议字段：`session_id`（不含凭据的本地会话代号）、`ready`、`device_name`、`player`、`player_available`、`attempt_seq`、`result`、`actual_player`、`error_code`。不返回媒体地址、命令行、密钥或原始错误。字段缺失时不显示成功，保持旧客户端兼容。
- [ ] 在 PR 2 区分来源的基础上，仅远程新播放请求推进 `attempt_seq`。在解析失败、找不到播放器、`pl.Start` 失败或成功处报告 `failed` / `started`；用轻量回调更新内存状态，不阻塞播放，不替换已有 Emby 记录和 Trakt 观察者。
- [ ] 进入验证页记录会话与当前序号，只认之后的远程请求。断线或切换服务器重建基线，忽略旧会话迟到事件。`now_playing` 合并了本地和远程状态，不能单独作为依据。快速启动又退出时仍能读取最近一次结果。
- [ ] 测试登录成功但注册失败、WebSocket 重连、旧事件、应用内服务器点播、本地播放、远程解析或启动失败、失败后重试成功。验证 UI 合约、旧字段及现有进度回传没有回归。

### PR 4：Flutter 两屏引导及手动入口（1.25～1.75 人天）

**涉及：** 新建 `app/lib/features/onboarding/`；修改 `app/lib/router.dart`、`features/settings/{settings_page,server_page,server_dialog,playback_page}.dart`、`features/home/home_page.dart`、`core/i18n/translations/{zh,en}.dart`（相对 `app/lib/`）。

- [ ] 新建 `onboarding_page.dart`、`onboarding_controller.dart`、`connect_server_step.dart`、`cast_ready_step.dart`，用 Riverpod 管理状态和异步操作，避免把完整配置或明文密码写入持久化状态。
- [ ] 在 Flutter 启动入口只判断一次：初始路径为 `/settings` 或 `/home` 且 `pending` 时进入 `/onboarding`，保留退出目标。双击新进程与唤起已有 daemon 都覆盖；不拦截 `/player`、`/settings/agent` 等明确深链。离开后同一窗口不循环跳转。
- [ ] 设置分类页增加「快速投放」入口，首页无内容时提供「连接服务器」「添加本地媒体库」。已有服务器手动进入默认展示当前状态，切换或修改走原入口，不自动新增重复服务器。
- [ ] 将发现、测试、保存从设置页私有方法抽到共享服务。复用 `GET /api/emby/servers/discover`、`POST /api/emby/servers/test`、`POST /api/emby/servers`。手填测试时类型留空，使用返回的 `type`、`username`、`name` 保存；避免默认传 `emby` 跳过 Jellyfin 识别。首台服务器由后端自动激活，不重复调用 `activate`。
- [ ] 提交期间防连点，测试失败保留输入；保存成功后刷新配置、服务器和来源缓存。遇到重载延迟或响应丢失先查询已保存列表，不盲目重复创建。明确区分连接失败、凭据错误、播放器缺失和投放失败；等待期间可以离开，页面释放后取消订阅。
- [ ] 补充 Widget 测试：首次/跳过/手动重开、仅本地、不拦截深链、手动 Jellyfin、发现免密、登录失败重试、播放器切换、错误恢复、中英文及小窗口布局。

### PR 5：文档、联调与发布验收（0.5～1 人天）

- [ ] 更新 `README.md`、`README.zh-CN.md`、`docs/Getting-Started-Windows.md`、`docs/zh-CN/Getting-Started-Windows.md`：保留现有投放优先顺序，主线只写「启动 → 连接 → Play On」；YAML、批处理移到高级章节，媒体库及 AI 接入均可选。
- [ ] 配置文档和 `configs/meowflix.example.yaml` 说明 `players.cast` 缺省值与 `auto` 的区别、优先级和播放器限制。TMDB 仅在主动建库时说明；按构建实际启用的代理能力提示，不承诺所有构建免 Key。
- [ ] 全量验证后再更新 `CHANGELOG.md`。记录操作系统、构建版本、服务器类型、播放器、首次出画耗时与失败原因，不记录密码和令牌。

## 4. 验收与回退

### 自动化验证（实施后执行）

在仓库根目录运行：

```powershell
go test -count=1 ./internal/config ./internal/app ./internal/daemon ./internal/ui ./pkg/player/... ./pkg/playback ./pkg/mediaserver/emby
go test -count=1 ./...
go vet -unsafeptr=false ./...
go build ./...
Push-Location app
try {
  flutter analyze
  flutter test --no-pub
} finally { Pop-Location }
git diff --check
```

### 人工验收矩阵

使用隔离配置目录、测试服务器和测试账号。至少各跑一次 Emby 与 Jellyfin 的全新安装路径，记录实际出画时间。没有真实环境或未通过的项目标记「待验证」，不能用 mock 结果替代。

| 场景 | 必须观察到的结果 |
|---|---|
| 新安装 + Emby + mpv | 手填三项，设备名与网页一致，实际出画；暂停、拖动、停止及进度回传正常 |
| 新安装 + Jellyfin + 仅 VLC | 自动选择 VLC，发现或手填后可投放，不尝试启动 mpv |
| 仅 PotPlayer / 无播放器 | 前者提示能力限制且能启动；后者保留服务器配置，可手选、重检或退出，不能假报成功 |
| 登录成功但 WebSocket 断开 | 只显示已登录，恢复后才显示就绪；旧请求不触发成功 |
| 验证页打开时本地播放或应用内点播 | 不标记首次网页投放成功；真实远程启动后才更新 |
| 跳过 / 仅本地 / 已有配置升级 | 下次启动不弹引导，不改旧播放器和服务器，不触发局域网发现 |
| 托盘、重复双击、播放器窗口、设置深链 | 正确到达目标窗口，不覆盖播放页或反复弹窗 |
| Web / headless / 未启用内置代理的构建 | 原入口可用，不强制桌面引导，投放不依赖 TMDB |

**发布门槛：** 两种服务器实机主路径通过；首次配置、旧配置、无播放器和误报回归通过；自动化检查通过。若目标环境没有可用播放器，验收的是修复路径，不计入三分钟出画样本。

**回退：** 引导异常先停用 Flutter 自动跳转，保留原设置入口；投放选择异常可将 `players.cast` 恢复为空，回到原选择逻辑。回退代码时同步回退桌面壳与 daemon，先备份配置并确认旧版本对新增字段的读取行为；保留服务器、媒体库及历史记录，不以清库处理问题。

## 5. 后续独立立项

- **P1 内置投放：** 先验证远程媒体解析、独立 Flutter 播放窗口拉起、遥控、进度上报和退出清理。原型以无外置播放器的机器成功出画为验收，再覆盖队列、切集和异常恢复。完成前不将 `builtin` 作为外置投放可选项。
- **P2a 单向回写（3～5 人天）：** 默认关闭，按服务器与账号授权。复用本地 `saveLocalProgress` 和现有上报能力，先验证两端接收进度的语义。仅同步可靠映射的电影和剧集；版本不明、同名歧义、私密内容一律跳过。覆盖离线重试、幂等及 Trakt 去重。
- **P2b 拉取合并（4～7 人天）：** 验证服务器可用时间戳、已看、重新观看与清空进度的语义，再设计冲突裁决。不要仅凭标题或更大的播放秒数覆盖本地进度。先只读预览，再允许写回。另出数据迁移和回退设计。

**建议评审时先确认两点：** 是否接受「稍后设置」后只保留手动入口；是否接受 P0 仍要求至少一个可用外置播放器。按本文默认值即可先启动 PR 1 和 PR 2。
