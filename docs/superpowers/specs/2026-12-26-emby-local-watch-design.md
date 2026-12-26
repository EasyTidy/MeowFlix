# Emby 媒体库本地观看记录与 Trakt 单向推送设计

## 意图

部分用户只在 Emby/Jellyfin 上使用媒体库，没有在 Emby 侧安装/配置 Trakt 插件，但希望自己通过 MeowFlix 播放时产生的观看记录和续播进度留在本地，并且可以选择把这些记录单向推到 Trakt。

这次不改 Emby 媒体库页面显示，也不从 Trakt 拉取历史；它只是播放链路旁路的一份本地观看记录，以及可选的单向上报。

## 目标

- 捕获所有经过 MeowFlix 播放控制器的 Emby/Jellyfin 媒体库播放：包括 Emby 库页面发起的播放、Emby 网页/客户端的 Play On 远程播放，以及排队连播的每一集。现有向 Emby 服务器回传播放开始/进度/停止的链路（`/Sessions/Playing*`）保持不变，本地记录和 Trakt 单向推送是并行旁路，不替代 Emby 回传。
- 在本地 SQLite（现有 `meowflix.db`）保存每条 MediaItem 的最新观看记录：影片/剧集元数据、TMDB/IMDb 标识、当前位置、总时长、是否已看、观看时间与更新时间。
- 提供可选的 Trakt 单向推送开关（默认关闭）：开启且 Trakt 已连接时，把本地观看记录作为进度或已看事件推送到 Trakt；失败时保留待推送队列并重试。
- Trakt 设置页提供开关与重复上报提醒，但 Emby 媒体库页面保持展示 Emby 服务器状态，不混入本地记录。
- 只记录 Movie / Episode；Series、Season、BoxSet 等不可直接播放的条目忽略。

## 非目标

- 不轮询、不导入 Emby 服务器上已有的完整观看状态/历史。
- 不从 Trakt 拉取历史、不做双向合并、冲突解决或首次同步预览。
- 不改变 Emby 媒体库的「继续观看 / 已看」显示与操作；本地记录不从 Emby 拉取，也不额外通过 `PlayedItems` 接口改写 Emby 用户状态——Emby 用户状态仍由现有播放会话回传链路由 Emby 服务器自行更新。
- 不替代现有的本地刮削库 Trakt 双向同步（`internal/traktsync`）和其 outbox/冲突机制。
- 不捕获 MeowFlix 之外（直接在 Emby 客户端/电视播放）产生的记录。
- 不记录手动在 Emby UI 点击「标记已看/未看」产生的变更（首版只跟随 MeowFlix 播放）。
- 不新增观看历史管理界面或查询 API。

## 约束与边界

- 本地库使用现有 `pkg/scrape.Store`（`meowflix.db`，schema 版本从 20 升到 21）。此功能依赖本地库已打开，沿用当前 Trakt 集成的前提：`scrape.enabled` 为 true（默认开启）时可用。
- Emby 条目可能没有 TMDB 映射（或剧集缺少所属剧集 TMDB）：本地记录照常保存，但不产生 Trakt 推送任务；下次无法自动补推，除非后续重新上报（首版接受）。
- 观看阈值与本地刮削库一致：`duration > 0 && position >= duration * 0.95` 视为已看，并把 position 清为 0；低于阈值时保存 position 且不改变已看标记。已看条目重看且低于阈值时保持 watched=true。同一次播放会话内重复达到阈值是幂等的；开始一次新的播放并再次达到阈值视为重看，刷新 `watched_at` 并再次产生一次已看事件。
- 只记录每个 `(server_key, item_id)` 的最新状态，不记录完整逐次播放事件流水。
- Trakt 推送默认关闭。Emby 服务器如果已装 Trakt 插件，同时开启可能重复上报；设置项必须提示这一点。
- 推送队列持久化在 SQLite，不依赖内存；应用重启后继续重试。
- 播放回调不能阻塞播放器：Trak 网络上报绝不能同步发生在播放器进度回调里，必须交给后台 worker。
- 既有 Trakt 刷新 token 与客户端构造复用 `d.traktClient`；不存储或记录任何 token/密码明文。Trakt 代理/取消能力若当前基线尚未具备，不要求本功能重复实现其它 Trakt 修复，但 worker 自身必须可被关闭/断开/开关关闭取消当前请求。

## 实现方案

### 考虑过的采集方式

1. **在播放控制器挂观察者（选用）**：`playback.Options` 增加可选回调，播放 start/progress/stop 时带上 `MediaItem` 和位置/时长。覆盖 Play On 连播和 Emby 库播放，不需要额外轮询；缺点是要扩展现有 `MediaItem` 元数据（剧集的所属剧集 ProviderIDs）并小心不阻塞播放。
2. **后台定期读取 Emby `/Users/{id}/Items` 用户数据**：实现简单、能拿到服务器所有历史，但改变了需求范围，会导入 MeowFlix 之外的播放，还要处理服务器轮询频率与冲突；已由用户排除。
3. **复用本地刮削库 `play_history` / Trakt outbox**：数据模型和同步引擎是为 TMDB 刮削条目设计的，Emby 条目没有本地 `items.id`，强行映射会污染现有双向同步与冲突表；不采用。

### 考虑的 Trakt 推送方式

1. **持久化队列 + 单 worker（选用）**：本地记录变更时把最新进度/已看操作合并进队列表，后台 worker 去重、节流、失败退避重试。应用崩溃/离线不丢；不会在播放进度 tick 里发起网络请求。
2. **播放时内存 scrobble（类似现有 `startTraktScrobble`）**：改动小，但进程退出/网络失败就丢事件，进度不能可靠落到 Trakt，且对进度频次没有持久化节流；不采用。
3. **直接复用 `traktsync.Engine` outbox**：其实体/基线/冲突模型面向双向合并，会把 Emby 记录混入本地库同步，无法满足“单向、不改 Emby 库显示”的边界；不采用。

## 设计

### 1. 数据模型（SQLite schema v21）

新增两张表，归 `scrape.Store` 管理，新文件 `pkg/scrape/emby_watch.go`。

`emby_watch_history`：每个服务器媒体条目一行最新状态。

| 列 | 说明 |
| --- | --- |
| `server_key` | 归一化后的服务器地址（与当前 app 实际连接的 `cfg.Server.Address` 对应），用作多服务器隔离 |
| `item_id` | Emby 条目 ID |
| `item_type` | `Movie` / `Episode` |
| `title` | 条目标题（Movie 名或 Episode 名） |
| `series_title` | 剧集名（Movie 为空） |
| `season` / `episode` | 季/集号 |
| `tmdb_id` | Movie 为电影 TMDB id；Episode 为所属剧集 TMDB id；无映射为 0 |
| `imdb_id` | 可取到的 IMDb id，没有为空 |
| `position` / `duration` | 秒 |
| `watched` / `watched_at` | 0/1 与 Unix 秒；最近一次达到已看阈值的播放会话时间，同一会话重复 tick 不更新 |
| `updated_at` | 最近一次变更 Unix 秒 |

主键 `(server_key, item_id)`。

`emby_watch_push`：待推送 Trakt 的操作队列，按目标实体去重。

| 列 | 说明 |
| --- | --- |
| `id` | 自增 |
| `server_key`, `item_id` | 来源记录 |
| `entity_key` | Trakt 实体键：`movie:<tmdb>` 或 `episode:<show_tmdb>:<season>:<episode>` |
| `item_type`, `tmdb_id`, `season`, `episode` | 构造 Trakt 请求所需的映射快照；无 TMDB 不写队列 |
| `field` | `progress` 或 `watched` |
| `value` | progress 为 1..95 的百分比；watched 为 1 |
| `changed_at` | 本次操作时间 Unix 秒 |
| `attempts` / `next_retry_at` | 失败重试状态 |

唯一键是 `(entity_key, field)`：新值覆盖旧值；`entity_key` 不同服务器上同一 Trakt 条目也会合并成一条待推送记录（最终 Trakt 状态一致）。

### 2. 采集链路

- `mediaserver.MediaItem` 增加 `SeriesID` 与 `SeriesProviderIDs`（`map[string]string`，key 小写）。`emby.Client.ResolveItem` 在已有 `c.Item(ctx, itemID)` 元数据填充后，若条目是 Episode 且 `SeriesID` 非空，best-effort 再取一次 `c.Item(ctx, seriesID)` 得到所属剧集 `ProviderIDs`；剧集请求失败不影响播放和其他元数据。
- `playback.Options` 增加可选 `Observer`（或等价回调接口），事件包含：阶段 `start | progress | stopped`、`*mediaserver.MediaItem`、位置秒、时长秒、是否暂停。`session.playItem` 在开始播放成功后发 `start`；`reportUntilExit` 每次进度 tick 发 `progress`；无论正常退出、用户停止还是上下文取消，最终都发一次 `stopped`（使用最后一次读数）。回调必须快且不能返回错误影响播放；实现需从 panic/慢回调中保护播放流程，具体同步方式由实现者决定，但不得阻塞播放器等待网络。
- `app.App` 增加 `SetPlaybackObserver`（与现有 `SetSkipResolver` 同样的注入时机，daemon 在 `startApp` 建好 App 后、Run 前设置），`runRemote` 构造 `playback.Options` 时传入。
- Daemon 在 `startApp` 注入 observer，server key 取本次实际使用的 `cfg.Server.Address`（已包含 SQLite 切换服务器后的覆盖值）。observer 将事件交给新文件 `internal/daemon/emby_watch.go` 的 recorder：
  - 只处理 Movie / Episode；
  - 每次 `progress` / `stopped` / `start` 都按 95% 规则 upsert `emby_watch_history`；
  - 本地记录写入与 Trakt 开关无关，始终进行（只要本地库打开）；
  - recorder 在内存中按每次播放会话跟踪“这次会话是否已经达到并通知过已看”，同一会话的后续 tick 不重复入队；新播放会话重新开始计数；
  - 记录更新后按规则合并入队（见下节）。入队同样与开关无关（只要映射到 TMDB），保证开关关闭期间或 Trakt 未连接期间的记录在之后开启/连接时仍可单向推送；开关只决定 worker 是否真正发网络请求；
  - 入队/记录后唤醒后台 worker。写入使用短超时上下文，不能因数据库 bug 让播放器卡死。

### 3. 元数据映射

- Movie：`tmdb_id` 取 `ProviderIDs["tmdb"]`，`imdb_id` 取 `ProviderIDs["imdb"]`。
- Episode：Trakt 的 `ShowTMDB` 必须取所属剧集的 `SeriesProviderIDs["tmdb"]`，`season`/`episode` 取条目元数据。条目自身的 `ProviderIDs["tmdb"]` 可能是单集 id，绝不能回退作为 Trakt 的 ShowTMDB；所属剧集 TMDB 缺失时，本地 `tmdb_id` 可以留 0（或仅作展示，不参与推送），该集只落本地、不写推送队列。
- 无法解析出正整数 TMDB 的记录仍落本地，不写入推送队列。

### 4. Trakt 推送队列与 worker

- 设置项 `emby_watch_sync` 存为 SQLite settings key `trakt.sync.emby_watch_sync`（默认 `false`），复用现有 `GET/PUT /api/trakt/sync` 与 `traktsync.Settings`（或等价的持久化设置读取），不影响现有同步开关语义。
- 入队只看「本地库可用 + 映射到 TMDB」；本地事件始终写入/合并到推送队列。worker 只在「开关开启 + Trakt 已连接」时消费队列并发网络请求；关闭开关会暂停消费，重新开启后继续推送尚未成功的任务，已经成功的任务已删除不会重复推送。
- 入队规则（针对同一 Trakt 实体）：
  - 未达到 95% 且进度百分比在 1..95 时：写 `progress` 任务，新进度覆盖同一实体的旧 `progress`；新插入的 progress 设置 `next_retry_at = now + 30s` 做节流，后续 tick 更新 value 时不推迟该时间，这样播放中约每 30 秒最多发一次；`stopped` 时把该实体待发 progress 的 `next_retry_at` 调为 now 立即发送最终进度。
  - 达到 95%：记录 `watched`，删除同一实体尚未发送的 `progress` 任务，写入 `watched` 任务并立即可发；同一播放会话只触发一次，`watched` 任务优先于进度。新播放会话重看再次达到阈值会再产生一次 watched 事件。
  - 进度 < 1% 或 duration <= 0：不产生进度推送；如果已有待发 progress 且 playback 停止在 <1%，删除该待发 progress（视为清掉续播）。
  - 重试中的任务收到新值时覆盖 value；若 watched 已入队，则去掉 pending progress。
- 后台 worker：单 goroutine，启动时、本地入队后、开启开关或 Trakt 连接/重连成功后触发；从队列表取 `next_retry_at <= now` 的任务：
  - `watched` → `trakt.Client.AddHistory`（Movie 用 `Movies: []int64{tmdb}`；Episode 用 `Shows: [{TMDB: show, Seasons: [{Number: season, Episodes: []int{episode}}]}]`）；
  - `progress` → `trakt.Client.Scrobble(ctx, media, "pause", pct)`；若播放中希望标记开始可发 `start`，但不得因为 `start` 失败阻塞核心进度/已看落库。
  - 成功删除任务；失败保留并按退避更新 `attempts`/`next_retry_at`（建议 1m、5m、15m、30m、1h 递增，封顶后继续按小时重试，不永久丢弃），日志记录不含凭据的错误。
  - 通过 `d.traktClient` 构造客户端，worker 持有可取消的 context，使断开 Trakt、关闭开关或 daemon 关闭能取消正在进行的上报，且不阻塞退出；网络请求上下文应有超时。
  - 通过窄接口（例如只含 `AddHistory` 与 `Scrobble`）注入客户端，便于用 fake 测试。
- 断开 Trakt、切换凭据、切换 Trakt 账号时：worker 取消当前请求并清空 `emby_watch_push` 队列，避免把旧账号的记录推给新账号。普通断开之后新产生的本地播放事件仍会继续入队，重新连接并开启开关后推送到当前新账号；断开前尚未推送的旧任务被丢弃（本地观看记录保留）。切换开关不清空队列。

### 5. 设置与界面

- Flutter Trakt 设置页（`app/lib/features/settings/trakt_page.dart` 及其模型/翻译）新增「Emby 媒体库观看记录」开关，默认关闭，带说明与提醒：
  - 中文要点：“记录通过 MeowFlix 播放的 Emby 媒体库进度和已看，并单向推送到 Trakt；不从 Trakt 拉取历史，也不改变 Emby 媒体库页面。若 Emby 服务器已启用 Trakt 插件，请勿同时开启，以免重复上报。”
  - 英文对应翻译。
- 开关通过现有 `GET/PUT /api/trakt/sync` 保存；保存后立即唤醒 worker（若开启且已连接）。
- 不修改 Emby 媒体库页面、不新增历史页面。

## 留给建造者决定的部分

- 观察者回调的精确类型名与异步/同步保护实现（只要满足不阻塞播放、不因回调 panic 影响播放）。
- Trakt 进度节流的精确时间窗口与队列清理 SQL 细节（需覆盖“未发 progress 被 watched 覆盖”“重复 watched 幂等”）。
- worker 调度/唤醒的内部 channel/timer 结构、错误分类与日志措辞。
- 无（队列的断开清空、开关暂停/恢复、重看与同会话幂等规则均已在上文固定）。
- 具体文件拆分与测试辅助 fake 的命名。

## 验收与测试重点

- 迁移 v20→v21 幂等，`emby_watch_history` upsert 和各读取/队列操作正确；95% 阈值、已看时间幂等、重看低于阈值保持已看不回退。
- `emby.ResolveItem` 对 Episode 充实所属剧集 `SeriesProviderIDs`/`SeriesID`；剧集详情接口失败时播放解析不失败。
- 播放控制器在 start/progress/stop（含取消）发出 observer 事件；observer 为空时不改变既有行为。
- Daemon recorder：只记录 Movie/Episode；server 切换按 server_key 隔离；无 TMDB 只落本地不排队；Episode 缺所属剧集 TMDB 时即使自身有 tmdb provider 也不排队；开关关闭时本地照常记录并入队，但 worker 不发网络请求；达到已看时丢弃未发 progress 并入队 watched；同会话重复 tick 不再入队，新会话达到阈值再次入队 watched。
- 推送 worker：成功出队、失败退避、watched 用 AddHistory、progress 用 Scrobble pause 且百分比钳制在 1..95、断开/关闭开关时不发起网络请求、重新开启后继续推送待发任务、断开/凭据变更/换账号清队、关闭开关不清队。
- Trakt settings `emby_watch_sync` 默认 false、解析/格式化 round-trip、旧配置缺键兼容。
- Flutter 设置模型与开关保存/回显；`dart analyze` 通过。
- 现有 Go 测试（尤其 `pkg/playback`、`pkg/mediaserver/emby`、`internal/traktsync`、`internal/daemon`）不回归。
