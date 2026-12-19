# Trakt 双向同步设计

> 日期：2026-12-19
> 状态：已实现（分支 `feat/trakt-two-way-sync`，任务 0–11 提交，任务 12 本地回归与文档同步完成）；真实 Trakt/Cloudflare 端到端冒烟待执行，见 §14
> 范围：本地媒体库 ↔ Trakt（已看状态、播放进度、个人评分）+ 多客户端冲突策略 + 剧集历史集补齐

## 1. 背景与现状

目前 Trakt 是**单向**的（`internal/daemon/trakt.go`）：

- 本地播放时上报 scrobble `start/stop`；手动标记已看/取消已看推 `/sync/history` / `/sync/history/remove`
- 只读拉取 `/sync/history`、`/sync/ratings` 仅用于 Agent 口味分析，不写回本地
- Emby 投屏的观看状态留给 Emby 自己的 Trakt 插件，MeowFlix 不重复上报

本地相关数据结构：

- `pkg/scrape/store.go` schema v16
  - `play_history(item_id PK, position, duration, updated_at)`：电影/单集的本地播放进度；已看阈值 `position >= duration * 0.95`
  - `items.rating`：目前同时是 TMDB 评分和手动编辑的「评分」，没有独立的用户个人评分字段
  - 取消已看 = 删除 `play_history` 行；没有墓碑/变更来源记录
- Trakt 凭证与 token 存在 SQLite `settings` 表（`trakt.client_id/secret/access_token/...`）

单向模型无法处理多客户端并发写入，例如 A 设备看到 5 分钟、C 设备看到 10 分钟，后同步的设备会把进度覆盖回去。

## 2. 目标 / 非目标 / 反目标

### 目标

1. 本地媒体库（按 TMDB 映射）与 Trakt 双向同步：已看状态、播放进度、个人评分
2. 多台 MeowFlix 设备 + 任意第三方 Trakt 客户端（Infuse、Kodi、Trakt 网页等）并发写入时，按可配置冲突策略合并，结果可预期、可复盘
3. 提供一套适合大多数用户的最佳默认值；高级设置可逐项覆盖，支持「每次询问」
4. 首次开启双向同步时先预览合并结果并确认，不静默覆盖 Trakt 历史
5. 可选的剧集历史集补齐：同步到第 N 集已看时，用户可以选择把之前的剧集也标记并同步，或仅本地标记，或保持现状

### 非目标（v1）

- Emby / Jellyfin 投屏观看状态（仍交给服务器端的 Trakt 插件）
- Trakt watchlist / collection / lists / comments
- 多次观看的播放次数与完整历史明细（只同步「是否已看」+ 最新进度；不删除也不补齐多条历史）
- 跨设备直接 P2P 同步或自建同步服务器
- 未匹配 TMDB 的条目（跳过并计数，提示去「刮削 → 未匹配」处理）

### 反目标

- 旧设备/离线设备后期同步导致进度回退或已看被误改未看
- 同步回环（本地应用远端值 → 又被当成本地变更推回）
- 同步阻塞本地播放；播放中的条目被远端进度打断
- 首次开启就清空/覆盖已有 Trakt 历史
- 把 TMDB 社区评分误当个人评分上传到 Trakt

## 3. 方案选择

| 方案 | 做法 | 取舍 |
|---|---|---|
| **A（采用）** | Trakt 作为汇聚点；每台设备本地维护 outbox（待推送变更）、baseline（上次同步基线）、游标；每轮拉远端变化 → 按策略与本地 outbox 合并 → 应用本地 → 推送结果 → 更新基线 | 无需新服务；离线可积压；兼容任意 Trakt 客户端；冲突策略集中在本地同步引擎，可测试 |
| B | 纯最近写入优先（LWW）：谁的时间戳新谁赢 | 实现简单但会出现 5 分钟覆盖 10 分钟、依赖设备时钟，不满足核心诉求 |
| C | 自建中心同步服务保存每设备状态做三方合并 | 冲突判断最准但需要服务器、账号与隐私边界，超出桌面应用范围 |

采用 A。

## 3.1 Trakt 登录改造：内置 Production 应用 + 自定义 Client ID（PKCE + Cloudflare 回调）

Trakt 已对新应用默认启用 PKCE，不再发放 Client Secret；OAuth 路由位于 `https://auth.trakt.tv`，API 仍在 `https://api.trakt.tv`。采用「两条腿走」：

### 3.1.1 两条腿

- **内置应用（默认，普通用户开箱即用）**：项目 owner 注册 Trakt Production 应用 `MeowFlix`，公开的 Client ID 在构建时通过 `-X github.com/EasyTidy/MeowFlix/internal/trakt.DefaultClientID=<id>` 注入（GitHub Actions 仓库变量 `TRAKT_CLIENT_ID`；本地开发可由 `scripts/build.sh` 从环境变量读取）。客户端无需任何 Client Secret。
- **自定义 Client ID（备用，高级用户 / 自建 fork）**：设置页填写自己的 Client ID（Trakt Development 应用即可，Development 状态只有自己用、无 16 人限制问题）。在 Trakt 应用的 Redirect URIs 里登记 `https://auth.meowflix.easytidy.net/oauth/trakt/callback`；没有 Client Secret 也可以走 PKCE。旧的带 secret 应用仍可填 secret（PKCE 流程不发送）。

设置存储：继续用 SQLite `settings` 的 `trakt.client_id`（空 = 使用内置 ID）、`trakt.client_secret`（可选、已废弃）、`trakt.access_token` / `refresh_token` / `expires_at`；`TraktStatus` 增加 `builtin_available`、`using_builtin`、`redirect_uri`。`TraktSaveSettings(clientID, clientSecret)`：允许空 secret；内置可用时允许空 Client ID。

### 3.1.2 Redirect URI 与 Cloudflare Worker

- **固定 Redirect URI**：`https://auth.meowflix.easytidy.net/oauth/trakt/callback`
  - 子域：`auth.meowflix.easytidy.net`（自定义域绑定到 Cloudflare Worker）
  - Worker 源码：`deploy/cloudflare/trakt-oauth-worker.js`；部署说明：`deploy/cloudflare/README.md`
- Worker 只做一件事：读取 Trakt 回传的 `code` 与 `state`，把 `state` base64url 解码为 `{n, h, p}`（nonce、loopback 主机、端口），校验 `h` 仅允许 `127.0.0.1` / `localhost` / `::1`、`p` 为 1–65535，成功后 `302` 跳转到 `http://<h>:<p>/oauth/trakt/callback?code=...&state=...`；非法输入返回 400 错误页（HTML 转义，不记录、不转发 code 到其它地址）。这样不会引入 open redirect，Worker 也不持有任何密钥。

### 3.1.3 PKCE 授权码流程

1. `POST /api/trakt/auth/start`（本地设置服务，需 session）：daemon 生成 `code_verifier`（RFC 7636，43–128 字符）、`code_challenge = BASE64URL(SHA256(verifier))`、随机 state nonce；`state = base64url(JSON{"n":nonce,"h":"127.0.0.1","p":<设置服务端口>})`；pending 存内存（TTL 10 分钟、单飞，同一时刻只保留一个 pending 或按 state 索引）；返回 `{url}`：
   `https://auth.trakt.tv/oauth/authorize?response_type=code&client_id=<选中ID>&redirect_uri=https%3A%2F%2Fauth.meowflix.easytidy.net%2Foauth%2Ftrakt%2Fcallback&state=<state>&code_challenge=<challenge>&code_challenge_method=S256`
2. 设置页用系统浏览器打开该 URL，显示「等待浏览器授权…」；daemon 授权完成后发布 `trakt` 事件刷新状态。
3. 用户在 Trakt 授权 → 回调 Cloudflare Worker → 302 到本机 `GET /oauth/trakt/callback?code=&state=`（添加到设置服务 `public()`，无需 session；Host 仍受 loopback guard 约束）。
4. daemon 校验 state 与 pending 匹配且未过期/未使用；`POST https://auth.trakt.tv/oauth/token` JSON：`code`、`client_id`（当前选中的内置或自定义 ID）、`redirect_uri`（上面的固定 Cloudflare URI）、`grant_type=authorization_code`、`code_verifier`；仅当 `trakt.client_secret` 非空时附带 `client_secret`。成功后保存 token、清除 pending、拉取账号 ID（`/users/settings`，api.trakt.tv）、发布 `trakt` 事件，返回成功 HTML 页（失败返回失败页并保留错误日志）。
5. 刷新 token：`POST https://auth.trakt.tv/oauth/token` JSON：`refresh_token`、`grant_type=refresh_token`、`client_id`、`redirect_uri`（同一个固定 Cloudflare URI）；`client_secret` 仅在非空时附带。Trakt refresh token 单次有效，必须保存轮换后的新 refresh_token。
6. 旧 Device Code 流程的客户端方法保留兼容但不再作为 UI 主路径；其 OAuth 请求同样改走 `https://auth.trakt.tv` 且 `client_secret` 为空时不发送。

安全要点：`code_verifier` 只存在 daemon 内存；state nonce 单次使用、10 分钟过期；Worker 仅允许 loopback 跳转；Client ID 是公开信息可内置；任何构建都不内置 Client Secret。

### 3.1.4 部署与配置（维护者）

- 在 Trakt 创建 Production 应用：名称 `MeowFlix`，描述用申请文案，Redirect URI 填 `https://auth.meowflix.easytidy.net/oauth/trakt/callback`，Allowed origins 留空；提交 Production access 申请，通过后把 Production Client ID 配到 GitHub 仓库变量 `TRAKT_CLIENT_ID`（release workflow 的 Go 构建 ldflags 注入；`scripts/build.sh` 也读取 `TRAKT_CLIENT_ID` 环境变量）。
- Cloudflare Worker：绑定自定义域 `auth.meowflix.easytidy.net`，路由 `/oauth/trakt/callback`，部署 `deploy/cloudflare/trakt-oauth-worker.js`；无需 KV/D1/密钥。
- 普通用户：安装/更新 MeowFlix 后直接在 Trakt 设置页点「连接 Trakt」即可；需要自定义应用的用户在设置页切换「自定义 Client ID」，按其屏幕显示的 Redirect URI 配置自己的 Trakt 应用。

## 4. 数据模型

### 4.1 本地新增 SQLite 表（schema v17）

> 具体列名实现时可微调，语义保持不变。

```sql
-- 同步元数据（游标、设备 ID、首次同步标记等）
CREATE TABLE trakt_sync_meta (
  key   TEXT PRIMARY KEY,
  value TEXT NOT NULL
);
-- key 示例：device_id, trakt_account_id, last_activities(json), last_sync_at, first_sync_done, initial_sync_at

-- 每条媒体（电影/单集）的同步基线与远端快照
CREATE TABLE trakt_sync_items (
  entity           TEXT PRIMARY KEY, -- "movie:<tmdb>" | "episode:<show_tmdb>:<season>:<episode>"
  local_item_id    INTEGER NOT NULL DEFAULT 0, -- 仅作主展示引用；本地映射按 TMDB 动态解析（见 §6.7）
  kind             TEXT NOT NULL,    -- movie | episode
  tmdb_id          INTEGER NOT NULL DEFAULT 0, -- 电影 TMDB 或剧集 TMDB
  season           INTEGER NOT NULL DEFAULT 0,
  episode          INTEGER NOT NULL DEFAULT 0,
  trakt_id         INTEGER NOT NULL DEFAULT 0, -- Trakt 的 movie/episode ID（可选缓存）
  base_watched     INTEGER NOT NULL DEFAULT 0,
  base_progress    REAL NOT NULL DEFAULT 0,    -- 0..100 完成度百分比
  base_rating      INTEGER NOT NULL DEFAULT 0, -- 1..10，0=未评分
  base_synced_at   INTEGER NOT NULL DEFAULT 0,
  remote_watched   INTEGER NOT NULL DEFAULT 0,
  remote_watched_at INTEGER NOT NULL DEFAULT 0,
  remote_progress  REAL NOT NULL DEFAULT 0,
  remote_progress_at INTEGER NOT NULL DEFAULT 0,
  remote_rating    INTEGER NOT NULL DEFAULT 0,
  remote_rated_at  INTEGER NOT NULL DEFAULT 0,
  local_only_watched INTEGER NOT NULL DEFAULT 0, -- 用户选择「仅本地标记」的集
  updated_at       INTEGER NOT NULL DEFAULT 0
);

-- 本地待推送变更队列（每 entity+field 只保留最新一条，天然合并高频进度写入）
CREATE TABLE trakt_outbox (
  id          INTEGER PRIMARY KEY AUTOINCREMENT,
  entity      TEXT NOT NULL,
  field       TEXT NOT NULL, -- watched | progress | rating
  op          TEXT NOT NULL, -- set | clear | reset_progress
  value       REAL NOT NULL DEFAULT 0,
  changed_at  INTEGER NOT NULL,
  local_item_id INTEGER NOT NULL DEFAULT 0,
  UNIQUE (entity, field)
);

-- 冲突记录（自动裁决与「每次询问」的待确认项）
CREATE TABLE trakt_conflicts (
  id           INTEGER PRIMARY KEY AUTOINCREMENT,
  entity       TEXT NOT NULL,
  field        TEXT NOT NULL,
  local_value  TEXT NOT NULL DEFAULT '',
  remote_value TEXT NOT NULL DEFAULT '',
  local_at     INTEGER NOT NULL DEFAULT 0,
  remote_at    INTEGER NOT NULL DEFAULT 0,
  resolution   TEXT NOT NULL DEFAULT 'pending', -- pending | auto:<policy> | local | remote | farthest | latest
  resolved_value TEXT NOT NULL DEFAULT '',
  created_at   INTEGER NOT NULL,
  resolved_at  INTEGER NOT NULL DEFAULT 0
);

-- 剧集历史集补齐的候选项与用户选择（幂等记录，避免重复提示）
CREATE TABLE trakt_series_backfill (
  library_id    INTEGER NOT NULL,
  series_key    TEXT NOT NULL,
  series_tmdb   INTEGER NOT NULL DEFAULT 0,
  watermark_season  INTEGER NOT NULL DEFAULT 0,
  watermark_episode INTEGER NOT NULL DEFAULT 0,
  state         TEXT NOT NULL DEFAULT 'pending', -- pending | dismissed | done_local | done_sync
  updated_at    INTEGER NOT NULL,
  PRIMARY KEY (library_id, series_key)
);
```

### 4.1.1 已看状态与播放进度分离（支持重看）

为支持「已看过的条目重新观看时进度照常同步」，本地不能再用 `position >= 95%` 同时表达「已看」和「当前进度」：

- `play_history` 增加 `watched INTEGER NOT NULL DEFAULT 0`、`watched_at INTEGER NOT NULL DEFAULT 0`（schema v17 迁移）：
  - 迁移：现有 `position >= duration * 0.95` 的行置 `watched=1, watched_at=updated_at, position=0`；其余置 `watched=0`
  - `SetItemWatched(true)`：写 `watched=1, watched_at=now`，清空当前进度（`position=0`）；`SetItemWatched(false)`：`watched=0, watched_at=0` 并清进度
  - `SetSeriesWatched` 同理作用到每集
  - 本地播放进度（`SetProgress`）只更新 `position/duration/updated_at`，不改 `watched`；已看条目重看时 `watched` 保持为 1，同时存在 0–95% 进度，可出现在「继续观看」并跨设备同步
  - `WatchInfo.Played()` 改为返回 `watched == 1`；「继续观看」条件为 `position > 0 AND position < duration * 0.95`（重看进度可见）；播放达到阈值时写 `watched=1` 并清进度
- 同步合并时 watched 与 progress 是**两个独立字段**，允许同时为真（Trakt 也允许 history 与 playback 并存）
- 仅在产生 watched=true 事件且该事件时间不早于当前进度时间时清除进度；之后的新进度（重看）保留并继续同步

### 4.2 本地「我的评分」与 TMDB 评分分离

当前 `items.rating` 既是 TMDB 评分又被手动编辑覆盖，不能直接当作 Trakt 个人评分同步（否则会把 TMDB 评分批量上传）。新增本地用户评分存储：

- 新表 `item_user_ratings(item_id INTEGER PRIMARY KEY, rating INTEGER NOT NULL, updated_at INTEGER NOT NULL)`（1–10；删除行 = 未评分）
- 元数据编辑弹窗：现有「评分」明确为 TMDB 评分；新增「我的评分」（0/留空 = 未评分，1–10）
- UI 详情/评分展示：个人评分单独显示（如星标/数字），不影响 TMDB 评分排序
- 历史手动改过的 `items.rating` 无法区分来源，**不迁移为个人评分**，避免误上传

### 4.3 变更捕获（写本地时入 outbox）

所有会改变同步字段的本地入口统一走 store 的同步记录方法（或由 daemon 包装），并标记来源：

- 本地播放进度保存（`internal/daemon/daemon.go` 的播放进度回调）→ `progress.set`（percent = position/duration*100）；播放停止/暂停时立即入队，播放中最多节流 1 次/10 秒；**开启双向同步后旧的实时 scrobble start/stop 停用**（见 §5.4）
- 显式「清除进度 / 移出继续观看」→ `progress.clear`（本地清进度；是否删除 Trakt playback 进度受 `allow_reset` 约束，见 §6.2）
- 显式「从头播放」→ 记录重置意图，实际保存到播放进度后入队 `progress.reset_progress`（允许降低远端进度，受 `allow_reset` 控制）
- `LocalWatched` 标记已看/取消已看（含剧集批量）→ `watched.set` / `watched.clear`；剧集级操作展开为本地已知每集的一条记录
- 元数据编辑修改「我的评分」→ `rating.set` / `rating.clear`
- 从 Trakt 应用远端值时**不写 outbox**（直接写本地表并更新 baseline）；只有用户在本地再次操作才重新入队
- 播放进度在播放过程中持续变化时，outbox 按 `(entity, field)` upsert 只保留最新值

### 4.4 设置存储

同步策略和开关存在 SQLite `settings` 表（与 Trakt 凭证一致，避免把 UI 设置散落到 YAML），键名 `trakt.sync.*`：

```
trakt.sync.enabled            = true/false       默认 true（连接 Trakt 后）
trakt.sync.interval_minutes   = 15               默认 15，可选 5/15/30/60/0(仅手动)
trakt.sync.progress_policy    = farthest         farthest|latest|local|remote|ask  默认 farthest
trakt.sync.watched_policy     = watched_wins     watched_wins|latest|local|remote|ask 默认 watched_wins
trakt.sync.rating_policy      = latest           latest|local|remote|ask          默认 latest
trakt.sync.allow_reset        = true             显式「从头播放」允许降低远端进度 默认 true
trakt.sync.series_backfill    = ask              ask|off|local|sync               默认 ask（仅提示，不自动改）
```

首次同步前 `first_sync_done=false`，完成预览确认后才置 true。

`trakt.sync.enabled=false`（关闭双向同步）时回到现有行为：旧的实时 scrobble start/stop 与手动已看单向推送继续工作；同步状态（baseline/outbox）保留但暂停。

## 5. 同步引擎

运行在 daemon 内的独立 goroutine（新包 `internal/traktsync`，Trakt HTTP 客户端复用/扩展 `internal/trakt`）。

### 5.1 触发时机

- daemon 启动 / Trakt 连接成功 / 配置热重载后
- 本地变更入队后（防抖 3–5 秒；本地播放停止/暂停、标记已看、改个人评分）；播放中进度按 §5.4 节流推送
- 定时器：默认每 15 分钟拉取一次
- 设置页「立即同步」手动触发
- 同一时刻只允许一个同步轮次（single-flight + mutex）；手动触发在飞行中时排队一次

### 5.2 一轮同步流程

1. **本地 outbox 快照**：读取待推送项（local 值 + changed_at）
2. **检测/拉取远端变化**：
   - `GET /sync/last_activities`，与 `trakt_sync_meta.last_activities` 比较（history / playback / ratings 等时间戳）
   - history 变化：分页 `GET /sync/history`（`start_at` 增量优先；为检测远端删除需维护远端已看集合快照并完整分页 diff；大库时在后台执行）
   - playback 变化：`GET /sync/playback`（分页拉全量当前进度，diff 出新增/更新/消失 = 远端清除）
   - ratings 变化：分页 `GET /sync/ratings`
   - 结果写入 `trakt_sync_items.remote_*`（远端快照）；远端消失视为一次「远端清除/取消已看/取消评分」变更
3. **合并**（见 §6）：对每个 entity/field，结合 baseline、remote 快照、本地 outbox 计算最终值，并产出：本地需要应用的操作 + 需要推送到 Trakt 的操作 + 冲突记录
4. **应用本地**：
   - 写 `play_history` / `item_user_ratings` / `local_only_watched` 等，**不产生 outbox**
   - 更新 baseline
   - 发布 library 事件让 Flutter/Web 界面刷新；`trakt` 事件更新同步状态
   - 若某条目正在本地播放：暂缓应用该条目的远端进度，等播放结束/停止后再合并
5. **推送 Trakt**：按字段批量调用（见 §7），成功后更新 baseline 与 `last_activities` 游标；失败的放回 outbox / 退避重试
6. 如果远端在同步期间又变化（对比 `last_activities`），最多再执行一轮收敛
7. 写同步状态：`last_sync_at`、`last_error`、待推送数、待确认冲突数

### 5.3 回环与并发保护

- baseline 是防止回环的核心：只有「本地值与 baseline 不同且有 outbox」才算本地变更；只有「远端值与基线快照不同」才算远端变更
- 远端应用本地后更新 baseline，不产生 outbox
- 推送前再次读取远端当前值（或用本轮拉取结果）；若远端已被其他客户端改掉，按冲突策略重新裁决
- 同步轮次与 scrobble 共享 Trakt 客户端限流/退避；429 按 `Retry-After` 指数退避，单次失败不丢 outbox

### 5.4 实时 scrobble 与引擎所有权

开启双向同步后：

- **停用旧的实时 start/stop scrobble**（`internal/daemon/trakt.go` 的 `startTraktScrobble` 等）：所有 Trakt 写入统一经过 outbox + 冲突策略 + baseline，避免 80% 自动已看绕过本机 95% 阈值和「每次询问」
- 播放中：本地进度照常写入 SQLite 并更新 outbox；引擎在播放期间至多每 5 分钟按策略尝试推送一次进度（`farthest` 下本机较低进度不会覆盖远端较高进度），暂停/停止时立即触发一次同步；对当前正在播放的条目暂缓应用远端值
- 代价：Trakt 网页/其他客户端不再实时看到「正在观看」状态，进度在暂停/停止或节流同步后更新；文档和设置页提示这一点
- 关闭双向同步时恢复原有实时 scrobble 行为（§4.4）

## 6. 冲突解决

### 6.1 基本规则

每个可同步字段（watched / progress / rating）独立判断：

- 只有本地变了（outbox 存在且 remote == baseline）→ 推送本地值
- 只有远端变了（无本地 outbox 且 remote != baseline）→ 应用远端值
- 两边都没变 → 无操作
- 两边都变了（本地 outbox 存在且 remote != baseline）→ **按该字段冲突策略裁决**，并写入 `trakt_conflicts` 一条记录

「本地变了」的判断基于 outbox 的 `changed_at`；「远端变了」的时间取 Trakt 返回的时间戳（`played_at` / `paused_at` / `rated_at`；删除类事件取 `last_activities` 对应时间戳近似）。

### 6.2 播放进度策略

进度统一换算为 0–100 的完成度百分比（本地 `position/duration*100`），这样不同片源/时长也能比较。

| 策略 | 规则 | 说明 |
|---|---|---|
| **`farthest` 最远进度优先（默认）** | 取百分比更高的一方；相等时取时间更新的一方 | 防止进度回退；不依赖时钟可比性 |
| `latest` 最近播放优先 | 取 `changed_at` / `paused_at` 更新的一方 | 后看的 5 分钟会覆盖 10 分钟（适合重看） |
| `local` 本地优先 | 本地 outbox 赢 | |
| `remote` Trakt 优先 | 远端值赢 | |
| `ask` 每次询问 | 该项进入 `trakt_conflicts(resolution=pending)`，本地与远端都不动，等用户在设置页选择 | 阻塞该字段的后续同步，不影响其它条目 |

补充规则：

- **显式清除/重置**：两种 outbox 操作区分——
  - `progress.clear`（用户点「清除进度 / 移出继续观看」）：本地清进度；`allow_reset=true` 时同时删除 Trakt playback 进度（`DELETE /sync/playback/{id}`，实现前确认）；`allow_reset=false` 时只清本地并记录冲突
  - `progress.reset_progress`（用户点「从头播放」）：开始播放时只记重置意图，实际保存到播放进度后才以较低进度入队；`allow_reset=true` 时允许覆盖远端较高进度，`allow_reset=false` 时按普通 `progress.set` 走策略（`farthest` 下通常保留远端值并记录冲突）
- 远端清除（`/sync/playback` 消失）且本地没有新 outbox 时，按远端清除应用
- **watched 与 progress 独立**：允许已看且有重看进度并存（§4.1.1）。产生 watched=true 事件且事件时间不早于当前进度时间时，清空进度（本地与远端）；反之（已看后又产生的更新进度 = 重看）进度照常按进度策略同步，不清除已看
- **已看阈值**：本地达到 `position >= duration * 0.95`（或手动标记）时写 watched=1 并入队 `watched.set`，不高频推送 95% 以上进度。推给 Trakt 的未看完进度用进度写入接口/scrobble pause（不触发 Trakt 80% 自动已看），只有明确的 watched 操作用 history add
- 回退保护：即使远端当前进度高于本地、而本地 outbox 是较低进度，`farthest` 下不会把较低值推回 Trakt；本地被更新为较高值后 outbox 清除

### 6.3 已看 / 未看策略

| 策略 | 规则 |
|---|---|
| **`watched_wins` 已看优先（默认）** | 双方同时变更时，已看赢；单边未看仍会正常传播（例如 Trakt 网页取消已看且本地未改 → 本地取消） |
| `latest` 最近操作优先 | 比较本地 `changed_at` 与远端时间（删除类用 `last_activities` 近似）；新者赢 |
| `local` 本地优先 | |
| `remote` Trakt 优先 | |
| `ask` 每次询问 | 进入待确认冲突列表 |

- 剧集按集合并（见 §6.5）；「标记整剧已看/取消」在本地展开为已知集的逐集操作
- 本地选择「仅本地标记」的集（`local_only_watched=1`）不在 outbox 中，远端 absence 不会把它清掉；用户本地取消已看才清除该标记（若之前同步过则产生 `watched.clear`）

### 6.4 评分策略

| 策略 | 规则 |
|---|---|
| **`latest` 最新评价优先（默认）** | 取 `rated_at` / 本地 `changed_at` 更新的一方；一方取消评分按新时间覆盖 |
| `local` / `remote` / `ask` | 同上 |

- 只同步本地「我的评分」（`item_user_ratings`），不碰 TMDB `items.rating`

### 6.5 剧集粒度

- 传输与合并以单集（`episode:<show_tmdb>:<season>:<episode>`）为最小粒度，电影为 `movie:<tmdb>`
- 远端返回剧集级/整剧级已看（无具体集）时，展开为本地该剧已知的所有集（SxxEyy，排除 S00 特别篇）
- 本地「标记整剧已看」同样展开为本地已知集的逐集 `watched.set` 批量推送（分块，遵守 API 批量上限），避免 Trakt 整剧已看把本机不认识的集/未来集也标掉
- 未匹配 TMDB 的本地条目不参与同步，状态里显示跳过数量

### 6.6 首次启用双向同步

`first_sync_done=false` 时打开同步（或首次启用开关）：

1. 先完整拉取一次远端状态，再与本地现状比较（不走普通增量摩擦逻辑）
2. 生成预览：Trakt 已看 X 项、本地已看 Y 项、将合并已看并集；进度冲突 Z 项（按默认/所选策略列出示例）；个人评分冲突 W 项；本地未匹配无法同步 N 项
3. 预览同时给出剧集历史集补齐候选数量（由拉到的 Trakt 已看集计算：存在更早未看本地集的剧集数、可补齐集数）；确认前不修改本地/远端
4. 用户在设置页点击确认后才执行首次合并与推送；取消则双向同步保持关闭，现有单向 scrobble/watched 推送行为不变
5. 首次合并默认规则：已看取并集（满足 `watched_wins`），进度按进度策略（默认 `farthest`），评分按 `latest`；只把本地有而 Trakt 没有的字段推给 Trakt，不删除 Trakt 已有历史；写入初始 baseline 与 `first_sync_done=true`
6. 确认合并后、按 `series_backfill` 策略登记/执行补齐候选（默认 `ask` 只登记为 pending 列表，不自动标记；若设为 `local`/`sync` 则按策略执行）

### 6.7 同一实体对应多个本地条目

本地库允许同一部电影/同一集出现在多个媒体库或存在多个版本条目。同步实体始终以 `movie:<tmdb>` / `episode:<show_tmdb>:<season>:<episode>` 为主键，不存一对一的 `local_item_id` 关系：

- 远端应用到本地时，按 TMDB ID 查询**所有匹配的本地条目**并一起更新 watched/rating；进度按百分比换算到每个条目的 duration 再写 `position`
- 本地任意副本产生变更都映射到同一实体并 upsert 同一个 outbox 行（按 `changed_at` 保留最新；进度百分比按该副本自己的 duration 计算）
- 本地某个副本无 TMDB 映射时，该副本的变更不能参与同步，只在状态里计数提示
- `trakt_sync_items.local_item_id` 只作展示用主引用（取任意/最小匹配条目），不作为映射依据

### 6.8 账号身份与断开/换绑

- `trakt_sync_meta.trakt_account_id` 保存当前 Trakt 账号标识（连接后从 `/users/settings` 或 `/users/me` 获取）
- 授权 token 刷新不算换账号，保留 baseline/outbox 继续同步
- 首次连接发现 `trakt_account_id` 与已保存不同（换绑另一账号），或用户显式点击断开 Trakt：**清空** `trakt_sync_items` / `trakt_outbox` / `trakt_conflicts` / `trakt_series_backfill`，重置游标与 `first_sync_done=false`，本地媒体库状态保持不变；下次连接（即使重新连同一账号）重新走首次同步预览确认，不把旧账号 baseline 拿去和新账号比较
- 旧版本升级上来没有 `trakt_account_id`：按首次同步处理（`first_sync_done=false`）

## 7. Trakt API 面

复用 `internal/trakt` 客户端（带自动 token refresh；OAuth 端点使用 `https://auth.trakt.tv`，见 §3.1），新增/扩展：

| 用途 | 端点 | 备注 |
|---|---|---|
| 变化检测 | `GET /sync/last_activities` | 记录各类型时间戳到 `trakt_sync_meta` |
| 已看拉取 | `GET /sync/history?page=&limit=&start_at=&end_at=` | 分页；维护远端已看集合快照以发现删除 |
| 已看写入/移除 | `POST /sync/history`、`POST /sync/history/remove` | 批量 movies/episodes；实现前确认每批上限 |
| 进度拉取 | `GET /sync/playback?page=&limit=` | 返回 movie/episode 的 progress 与 paused_at；分页 |
| 进度写入 | `POST /scrobble/pause`（逐项） | 确认是否能直接写任意进度；必要时验证 `POST /sync/playback` 可用性；若只能 scrobble，则用 pause 上报进度、watch 走 history |
| 进度清除 | 已看时由 history 处理；否则确认 `DELETE /sync/playback/{id}` 或 scrobble stop 行为 | 实现前用真实账号验证 |
| 评分拉取 | `GET /sync/ratings?page=&limit=` | movie/episode（show 级评分 v1 不写本地，记录在同步缓存） |
| 评分写入/移除 | `POST /sync/ratings`、`POST /sync/ratings/remove` | 1–10 整数 |
| 限流 | HTTP 429 + `Retry-After` | 指数退避；同步与 scrobble 共用退避状态 |

实现时需用真实 Trakt 账号验证一次：`/sync/playback` 写入方式、`/sync/history` 的 `start_at` 过滤与分页上限、Trakt 已看 80% 阈值对 pause 进度的影响、`last_activities` 字段名。以上未确认点不得靠猜，在实现计划里列为前置 spike。

## 8. 设置界面与交互

Trakt 设置页（Flutter，内置网页设置页同步补齐或至少展示状态）：

### 8.1 认证区（在双向同步区之上）

- 未连接时：默认选中「使用 MeowFlix 内置应用」；可切换「自定义 Client ID」→ 显示 Client ID 输入、可选 Client Secret（旧应用，留空即可，默认不展示高级项）、只读 Redirect URI + 复制按钮（`https://auth.meowflix.easytidy.net/oauth/trakt/callback`）
-「连接 Trakt」按钮 → `POST /api/trakt/auth/start` → 系统浏览器打开授权页；页面显示等待授权，`trakt` 事件到达后刷新为已连接；取消/超时给出重试提示
- 已连接：显示当前账号（如有）与断开按钮（断开清空同步元数据，见 §6.8）
- 保留旧的 `POST /api/trakt/device` 路由兼容，但 Flutter/Web 设置页不再以设备码 UI 为主

### 8.1.1 双向同步区

- **双向同步** 开关（默认开，首次打开弹确认预览）
- **同步间隔**：默认 15 分钟（5/15/30/60/仅手动）
- **立即同步** 按钮 + 状态：上次同步时间、同步中、待推送数、待确认冲突数、最后错误
- 开启双向同步时显示说明：实时 scrobble 由同步引擎接管（Trakt 网页不再实时显示“正在观看”）；点击「断开」会清空本机 Trakt 同步元数据，下次连接重新走首次同步预览
- **冲突处理**（高级折叠/展开）：
  - 播放进度冲突：最远进度优先（默认）/ 最近播放优先 / 本地优先 / Trakt 优先 / 每次询问
  - 已看冲突：已看优先（默认）/ 最近操作优先 / 本地优先 / Trakt 优先 / 每次询问
  - 评分冲突：最新评价优先（默认）/ 本地优先 / Trakt 优先 / 每次询问
  - 显式「从头播放」允许重置进度（默认开）
- **剧集历史集补齐**（见 §9）：每次询问（默认）/ 不提示 / 自动仅本地标记 / 自动标记并同步

### 8.2 列表与记录

- **待确认冲突**（`ask` 策略产生）：每条显示媒体、本机值与时间、Trakt 值与时间、可选操作（本地/Trakt/最远/最新），处理后从列表消失
- **冲突记录**：最近 N 条自动裁决结果，例如 `《电影》进度：本机 05:00 vs Trakt 10:00 → 采用 Trakt 10:00（最远进度）`
- **剧集补齐候选**：`《某剧》已同步到 S01E05，前面 4 集本机未看` → 按钮 [仅本地标记] [标记并同步到 Trakt] [忽略此剧]；显示映射缺失提示（未匹配集无法推送）

### 8.3 API / 状态字段

- `GET /api/trakt/status` 扩展：`sync_enabled`、`sync`（`state`、`last_sync_at`、`pending`、`pending_conflicts`、`last_error`、`backfill_candidates` 数量）
- `GET/PUT /api/trakt/sync`：策略与开关读写
- `POST /api/trakt/sync/run`：立即同步
- `GET /api/trakt/sync/conflicts`、`POST /api/trakt/sync/conflicts/{id}/resolve`
- `GET /api/trakt/sync/backfill`、`POST /api/trakt/sync/backfill/{series}/resolve`（local / sync / dismiss）
- 新增 `trakt_sync` 事件推送同步状态变化（或复用 `trakt` 事件）

## 9. 剧集历史集补齐（可选特性）

### 9.1 触发条件

当某剧集的一集被标记为已看（来源：Trakt 拉取或本地播放达到已看），且本地库中该剧存在**排序在它之前**（`(season, episode)` 更小，排除 S00 特别篇）且尚未看的集时：

- 按 `trakt.sync.series_backfill` 策略处理：
  - `ask`（默认）：只登记候选到 `trakt_series_backfill(state=pending)`，在 Trakt 设置页列出，不自动改、不阻塞当前集的正常同步
  - `off`：不检测、不提示
  - `local`：自动仅本地标记这些之前的集
  - `sync`：自动本地标记并推送到 Trakt
- 同一个 `(library_id, series_key)` 记录水位 `watermark = (season, episode)`；用户选择「忽略」后记住，直到出现更高的已看集水位再重新提示（除非设为 off）

### 9.2 用户选择与行为

| 选择 | 本地 | Trakt | 后续行为 |
|---|---|---|---|
| **仅本地标记** | 将水位之前的未看集写为已看（`position=duration`，更新 `play_history`） | 不推送；这些集记 `local_only_watched=1` 并写 baseline，远端 absence 不会清掉 | 仅影响本机继续观看/已看展示；以后用户本地取消已看可清除标记 |
| **标记并同步** | 同上写本地已看 | 生成 `watched.set` outbox 并推送 `/sync/history`（逐集批量，受冲突策略约束） | 之后成为正常已看状态，参与双向同步 |
| **忽略此剧**（或保持现状） | 不改 | 不改 | 重新记 `state=dismissed`；当前已经发生的第 N 集正常同步，之后的集照常同步（即现有「只同步当前集和开启设置之后的新集」行为） |

补充：

- 补齐只处理本地库已有的集；本地缺失的集不凭空创建；未匹配 TMDB 的集只能本地标记，推送时跳过并在结果里提示
- 不标记水位之后的集；不会改变已看/未看冲突的既有裁决
- 水位为整剧级已看事件时，按本地已知集全部视为「之前」，同样走此流程（通常无候选）
- 候选清理：用户手动把之前的集都标为已看后，候选自动消失（`state=done_*` 或重新计算无未看前集）

## 10. 错误处理与可观测性

- 同步错误写 `trakt_sync_meta`/状态并发布 `trakt` 事件，设置页显示最后错误（脱敏，不显示 token）；原始错误进日志
- 网络失败/429/5xx：保留 outbox，指数退避（1m/5m/15m/30m，上限 1h），下一个定时周期重试
- 401/token 失效：触发一次 refresh；失败则标记需要重新连接，暂停同步
- 本地库未启用/未连接 Trakt：同步器不启动，状态显示原因
- 日志记录每次同步摘要（拉取/推送/冲突/跳过条数）与冲突裁决明细（便于复盘多客户端问题）

## 11. 测试策略

- `internal/trakt` 客户端：httptest 模拟 Trakt，覆盖 last_activities、history/playback/ratings 分页、批量 payload、429 退避、token refresh
- `internal/traktsync` 纯合并函数表驱动测试（核心）：
  - A 5min / C 10min：两种同步顺序 + 双方都离线后同步 → 默认均为 10min；`latest` 策略下后看者胜；`local`/`remote` 各自生效
  - 进度百分比比较（不同时长片源）；相等进度取新时间
  - 显式 `reset_progress` 允许降低进度；关闭 `allow_reset` 时不降低
  - watched vs progress：已看覆盖未看完进度；双方同时变更按 watched 策略；单边取消已看可传播
  - 评分 latest/local/remote/ask
  - 双向回环保护：应用远端不产生 outbox；同步第二轮无操作
  - ask 策略：冲突挂起且不影响其它条目；resolve 后收敛
  - 剧集粒度：整剧已看展开、单集独立冲突、series backfill 三种选择（local 不推送且不被远端清除、sync 推送、dismiss 后不重复提示、水位更新后重新提示、缺集/未匹配处理）
  - 已看与重看进度并存：已看条目产生新进度后双向同步；新 watched 事件清进度；重看完成保持已看
  - 清除进度（`progress.clear`）与从头播放（`progress.reset_progress`）在 `allow_reset` 开/关下的行为
  - 同一 TMDB 对应多个本地副本：远端应用于全部副本；副本间进度百分比换算；同实体 outbox 合并
  - 账号切换/断开：清空同步元数据、重新首次预览；旧账号 baseline 不泄漏到新账号
  - 首次同步从旧 Trakt 历史检测剧集补齐候选并列入预览，确认后只登记不自动改（ask 策略）
  - 开启双向同步后旧实时 scrobble 停用；关闭后恢复
- 集成：用两个独立 store + 同一个假 Trakt 服务模拟两台设备并发，验证基线/游标/outbox 落盘与重启恢复
- 真实 Trakt 手动验证（实现阶段）：pause 进度、history 删除、last_activities 字段

## 12. 实施拆分建议（供后续计划）

1. **前置 spike**：确认 Trakt API 细节（§7 未确认项）并更新本文档
2. **数据层**：schema v17 表 + store 方法（outbox/baseline/冲突/补齐/用户评分）；进度与已看/评分入口接入 outbox
3. **同步引擎核心**：pure merge 函数 + Trakt 客户端扩展 + 拉取/合并/推送/游标 + 单飞/退避 + 状态与日志
4. **首次同步与冲突 UI**：预览确认、策略设置、冲突记录/待确认、立即同步、状态
5. **剧集历史集补齐**：候选检测、设置项、列表与三种操作
6. **评分 UI 分离**：`item_user_ratings`、元数据编辑「我的评分」、详情展示
7. **网页设置页同步补齐** & Flutter 设置页
8. 全量测试与真机验证（双设备/第三方 Trakt 客户端场景）

## 13. 已确认决策（2026-12-19）

- 同步范围：已看状态 + 播放进度 + 个人评分（不含 watchlist/collection、不含 Emby 投屏）
- 默认策略：进度「最远进度优先」、已看「已看优先」、评分「最新评价优先」；高级可逐项覆盖并支持「每次询问」
- 首次开启双向同步：先预览合并结果并确认，不静默覆盖 Trakt
- 显式「从头播放」默认允许重置远端进度
- 剧集历史集补齐为可选特性：全局默认 `ask`（仅提示不自动改，保持现有只同步当前集及后续集的行为），用户可按剧选择「仅本地标记 / 标记并同步 / 忽略」
- 已看与重看进度并存：本地新增独立 watched 状态（迁移现有数据），重看进度照常双向同步
- 开启双向同步后由同步引擎独占 Trakt 写入：停用旧的实时 start/stop scrobble；关闭双向同步时恢复旧行为
- Trakt 登录采用两条腿：内置 Production 应用 Client ID（默认，普通用户无忧）+ 自定义 Client ID（备用）；PKCE 授权码流程，不内置/不要求 Client Secret
- 回调由 Cloudflare Worker 处理，固定域名：`https://auth.meowflix.easytidy.net/oauth/trakt/callback`（子域 `auth.meowflix.easytidy.net`）

### 由设计确定的实现决定（非用户拍板，可评审）

- 清除进度与从头播放是两种 outbox 操作（`progress.clear` / `progress.reset_progress`），降低进度仅在 `allow_reset=true` 时允许
- 同一 TMDB 实体按动态查询映射到全部本地副本；outbox 按实体合并
- 以 `trakt_account_id` 识别账号；换绑或显式断开时清空同步元数据并重新首次预览；token 刷新不重置
- 首次同步拉到的旧 Trakt 历史同样参与剧集补齐候选检测（预览显示数量，确认后按策略登记/执行）

## 14. 待实现时确认的细节

- Trakt `/sync/playback` 是否支持写入，否则用 `/scrobble/pause` 逐项上报进度的频率与批量上限
- `/sync/history` 增量参数 `start_at` 的时区/精度与分页上限；删除检测是否需要周期性全量 history 快照
- `last_activities` 返回字段与粒度（能否区分某类型删除事件时间）
- Trakt 对 80% 已看阈值与 pause 进度的实际行为（确保未完成进度不被提前标已看）
- 本地未匹配条目在首次预览中的展示与跳转入口
- Trakt 删除 playback 进度（`DELETE /sync/playback/{id}`）在进度清除场景的可用性
- Trakt Production 应用的申请审核结果与 `https://auth.trakt.tv/oauth/token` 的 PKCE/refresh 实际返回（实现前用真实账号走通一次）
- **真实 Trakt API 探针尚未执行**（截至任务 1）：当前环境只有开发 Client ID、未完成用户账号授权，无法运行真实账号探针；待任务 12/用户授权后执行 `go test ./internal/trakt -tags traktlive -run TestLiveProbe -v`（设置 `TRAKT_CLIENT_ID`、`TRAKT_ACCESS_TOKEN`；写探针另需 `TRAKT_LIVE_WRITE=1` 与 `TRAKT_LIVE_MOVIE_TMDB`）并回填上文结论。在此之前 `internal/trakt/api_ext.go` 按 Trakt API v2 公开契约与 `httptest` 单测实现，上文关于 `/sync/playback` 写入方式、`start_at` 分页细节、`last_activities` 删除表现、80% 阈值与 `DELETE /sync/playback/{id}` 的未决项**仍未用真实账号确认**。
- **最终状态（2026-12-19，任务 12）**：本地全量回归已通过（`go build ./...`、`GOOS=linux GOARCH=amd64 go build ./...`、`go vet -unsafeptr=false ./...`、`go test -count=1 ./...`、`flutter analyze`、`flutter test`、`node --check internal/ui/web/app.js internal/ui/web/i18n.js`、`node --test deploy/cloudflare/worker.test.mjs`）；但**真实 Trakt API 探针（`-tags traktlive`）与真实 Trakt/Cloudflare 端到端冒烟仍未执行**，原因：当前环境没有已部署的 Cloudflare Worker（`auth.meowflix.easytidy.net` 尚未部署）、没有用户的 Trakt 授权 token、未注入 Production Client ID（用户只提供了 Development Client ID，未提交到仓库）。因此本节以上所有关于真实 Trakt API 行为的条目**仍未确认**，实现以 Trakt API v2 公开契约与 httptest 单元测试为准，不得把未验证项当作已确认结论。
- **最终边界修复（2026-12-19）**：实现按审查裁定补充：`last_activities` 播放字段按 `paused_at` 解析并兼容旧 `playback_at`（仍待真实探针确认）；`POST /api/local/clear-progress` 成为显式清进度入口（保留已看，入队 `progress.clear`）；写入所有权为 `enabled && first_sync_done=1`；`LocalWatched(false)`/补齐清理 pending progress；PKCE 回调检测账号变化重置同步状态；pending 冲突 superseded 与 resolve 严格匹配 outbox；≥95% tick 幂等；补齐 `sync` 触发同步；分页触顶返回明确错误；schema v17 迁移只在升级时执行一次。以上均为本地单测/回归覆盖，**真实 Trakt 账号端到端行为仍未验证**。
- **待办真实环境冒烟项**（待用户完成 Trakt Production 应用申请、Cloudflare Worker 部署（自定义域 `auth.meowflix.easytidy.net`、路由 `/oauth/trakt/callback`）与 `TRAKT_CLIENT_ID` 注入后执行，步骤详见 `HANDOFF.md` / `task-12-brief.md` 步骤 2）：
  1. 内置应用「连接 Trakt」经 `https://auth.meowflix.easytidy.net/oauth/trakt/callback` 跳回本机成功页并显示已连接；自定义 Client ID（Trakt Development 应用登记同一 Redirect URI）同样走通；
  2. 首次开启双向同步 → 预览计数 → 确认；已看并集合并、本地已看推送、Trakt 旧历史拉回；
  3. 双设备（A 5 分钟 / C 10 分钟，两种顺序）最终两端均为 10 分钟；抽查 `latest` / `local` / `remote` / `ask`；
  4. 重看：已看条目看到 10% 后两端保留已看且进度同步，看完后进度清空；
  5. 剧集补齐：Trakt 仅有 S01E05 时出现候选并验证「仅本地标记」「标记并同步」「忽略」；
  6. 断开 Trakt → 同步元数据清空；重连重新预览；
  7. 关闭双向同步 → 旧实时 scrobble 恢复；
  8. 运行 `go test ./internal/trakt -tags traktlive -run TestLiveProbe -v`（设置 `TRAKT_CLIENT_ID`、`TRAKT_ACCESS_TOKEN`；写探针另设 `TRAKT_LIVE_WRITE=1` 与 `TRAKT_LIVE_MOVIE_TMDB`）并回填本节各未决项结论。
