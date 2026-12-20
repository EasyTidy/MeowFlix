# MeowFlix · 开发与运行指南（HANDOFF）

> 更新于 2026-12-20 · Claude Code（内置播放器 P0 实现）

## 环境要求

- **Go**：`go.mod` 要求 `go 1.26.0`（README 里的 1.25+ 是下限说明，以 `go.mod` 为准）。
- **Flutter**：仅在改桌面壳 `app/` 时需要；版本由 `app/.flutter-version` 固定，CI 也读这个文件。
- **ffprobe**：非必需。daemon 在缺少 ffprobe 时会按需下载固定版本（`internal/ui/ffprobe.go`，带 SHA-256 校验）到本地数据目录。
- **C 工具链**：只有构建 FFI 共享库（`scripts/build-shared.sh`）时需要 `CGO_ENABLED=1`。

## 常用命令（在仓库根目录执行）

```bash
# 构建 / 测试（与 CI 一致）
go build ./...
go vet -unsafeptr=false ./...
go test -count=1 ./...
go test -race -count=1 ./...          # Linux 上的 CI 额外跑 race

# 只跑某个包 / 单个测试
go test -count=1 ./internal/install
go test -count=1 -run TestDevIdentityIsSeparate ./internal/install

# Flutter 界面（app/ 目录）
cd app && flutter pub get && flutter analyze && flutter test
cd app && flutter build windows --release

# 本地隔离开发部署（Windows 上通过 Git Bash）
./scripts/dev.sh --ui        # 构建 Go + Flutter（开发图标）并启动
./scripts/dev.sh --no-ui     # 只重建 Go daemon
./scripts/dev.sh --build-only

# 发布相关
scripts/build.sh             # 宿主平台 → dist/
scripts/build.sh all         # windows/linux/darwin × amd64/arm64
scripts/package.sh           # 当前平台可打的安装包 → dist/installers/
scripts/build-shared.sh      # FFI 共享库 + 头文件
```

版本号格式 `v<major>.<minor>.<patch>.<YYYYMMDD>`，用 `-ldflags -X main.version=... -X main.commit=... -X main.buildDate=...` 注入；推 `v*` tag 会触发 `.github/workflows/release.yml` 生成各平台二进制、安装包、FFI 库与 `SHA256SUMS.txt`。

## Windows 可执行文件图标

- `cmd/meowflix/rsrc_windows_amd64.syso` 与 `rsrc_windows_arm64.syso` 为 Go Windows 可执行文件嵌入资源图标（由 `app/windows/runner/resources/app_icon.ico` 生成），`go build` 会按目标架构自动链接，`scripts/build.sh`、`scripts/dev.sh` 与 release 工作流无需额外参数。
- 更换应用图标后重新生成：`go run github.com/akavel/rsrc@v0.10.2 -ico app/windows/runner/resources/app_icon.ico -arch <amd64|arm64> -o cmd/meowflix/rsrc_windows_<arch>.syso`。

## 运行方式

- 前台：`meowflix -config meowflix.yaml`（Ctrl+C 退出）。
- 后台/自启：Windows 服务（`MeowFlix`，旧名 `MeowFlixEmby` 仍被识别用于卸载迁移）、登录自启（HKCU Run + 隐藏窗口 `.vbs`）、Linux systemd、macOS launchd。
- 首次运行若没有配置文件会生成默认配置；`configs/meowflix.example.yaml` 默认 `server.enabled: false`，复制后可直接启动，填好地址/账号后再启用。
- 开发版与发布版可同时运行：开发版端口 18197、配置 `meowflix-dev.yaml`、数据目录 `MeowFlixDev`、自动更新关闭。

## CI（GitHub Actions，`.github/workflows/ci.yml`）

- `ubuntu-latest` / `windows-latest` 矩阵：`go vet -unsafeptr=false ./...` + `go test -count=1 ./...`，Linux 额外 `go test -race -count=1 ./...`。
- `Flutter (windows)`：读取 `app/.flutter-version` 安装 Flutter → `flutter pub get` → `flutter analyze` → `flutter test`。
- **注意**：CI 在 Linux 上编译测试 `internal/install` 的非 Windows 分支（`install_other.go`），本地 Windows 只会编译 `install_windows.go`。改平台相关文件后要同时看另一平台实现，最好 `GOOS=linux GOARCH=amd64 go test -c ./internal/install` 交叉编译验证。

## 仓库与协作

- 本机 clone（`E:\coding\MeowFlixEmby`）的远端：`upstream` = `https://github.com/EasyTidy/MeowFlix.git`（主仓库，`main` 跟踪 `upstream/main`）、`forkold` = `https://github.com/SaboZhang/MeowFlixEmby.git`（PR 源）、`origin` = `https://github.com/SaboZhang/MeowFlix.git`（旧仓库，main 停在 `f93e13f`）。
- PR 来自 fork `forkold`：更新 PR 用 `git push forkold <local-branch>:<pr-branch>`，不要推到 `upstream`。
- 推送仍需正常权限确认；上一条记录里曾用 `git push https://github.com/SaboZhang/MeowFlixEmby.git <local-branch>:<pr-branch>` 快进更新 PR。
- 本地曾执行 `git fetch origin '+refs/pull/*/head:refs/remotes/pull/*'` 拉取过全部 PR refs，属本地缓存，可忽略。

## 开发环境实测坑

- **本机（Windows）已有 `gh` CLI**（2.106.1，WinGet 安装）：看 PR 状态可直接 `gh pr view <n>`；WSL 未确认，需要 Linux 测试仍靠 CI 或交叉编译。
- **非 Windows 与 Windows 的实现容易漂移**：`internal/install` 的 `install_windows.go` 与 `install_other.go` 必须保持同一套身份规则（`currentName()` 区分 `MeowFlix` / `MeowFlixDev`；`MigrateLegacy` 在 `Dev()` 时直接返回）。PR #31 的 Linux CI 失败就是 `install_other.go` 写死 `AppName` 导致的。
- **`go vet` 需要 `-unsafeptr=false`**：`internal/window` 的标准 Win32 消息参数用法会触发 unsafeptr 警告。
- **Git 自动换行**：提交文档可能出现 `LF will be replaced by CRLF` 警告，不影响内容。
- **跨平台数据目录**：Windows 用 `%LOCALAPPDATA%`，其他平台用 `os.UserConfigDir()`；dev 构建必须用 `currentName()` 而不是常量 `AppName`。

## 密钥与敏感信息

- 配置里可能包含 Emby/Jellyfin 密码、TMDB API key、Trakt token 等，均只写在本地未跟踪的 `meowflix.yaml` / 数据库里；文档与提交**不写密钥值**。如需提及，只写字段名（如 `server.password`、`agent.lan.token`）。

## 刮削代理与 NFO 复用（2026-12-15）

- 代理设置：SQLite `proxy.mode` / `proxy.url`（配置 `scrape.proxy.mode/url` 作首次 seed）；Web 设置页「媒体库 → 刮削设置」和 Flutter「设置 → 刮削」均可选 `跟随系统代理 / 不使用代理 / HTTP(S) 代理 / SOCKS5 代理`。CLI 可用 `-proxy-mode`、`-proxy-url` 覆盖。
- Windows 系统代理读取 `HKCU\Software\Microsoft\Windows\CurrentVersion\Internet Settings` 的 `ProxyEnable`/`ProxyServer`；不解析 PAC；macOS 读取 `scutil --proxy`；其他平台回退 `HTTP_PROXY`/`HTTPS_PROXY`。
- NFO 复用：默认 `scrape.reuse_nfo: true`，CLI 可用 `-no-nfo-reuse` 临时关闭；NFO 命中状态 `nfo`，手工匹配 `manual` 不会被覆盖；旧版 Flutter/Web 客户端 PUT `/api/library/settings` 不带新字段时后端保留原值。
- UI 静态文件在 `internal/ui/web`（需 `go build` 重新嵌入），Flutter 在 `app/`；改动后分别跑 `node --check internal/ui/web/app.js internal/ui/web/i18n.js` 与 `cd app && flutter analyze && flutter test`。

## 本机冒烟环境（2026-12-19 实测）

- Go 1.26.4（`go version`）、Flutter（`D:\ProgramData\flutter\bin\flutter.bat`）。
- ffprobe / ffmpeg 在 `D:\ffmpeg\bin`（已在 PATH），可用于造测试影片与章节。
- mpv 在 `E:\Program Files (x86)\mpv_config-2026.04.14\mpv.exe`（不在 PATH，配置里写绝对路径）。
- 仓库根有未跟踪的 `meowflix.local.yaml`（被 `.gitignore` 的 `meowflix.*.yaml` 忽略）：指向真实 Emby 测试服与 openlist，字段名 `server.address` / `server.username` / `server.password` / `openlist.token`，**不要把值写进文档或提交**。
- 开发版实例：端口 18197、配置 `meowflix-dev.yaml`、数据目录 `%LOCALAPPDATA%\MeowFlixDev`、自动更新关闭；与已安装的发布版互不干扰。

## PR #33–#36 新增接口速查

- 跳过片头片尾：`GET /api/skip/markers?item_id=|target=`、`PUT /api/skip/markers`、`POST /api/local/skip`。
- 播放列表：`GET/POST /api/local/playlists`、`GET/PUT/DELETE /api/local/playlists/{id}`、`POST /api/local/playlists/{id}/items`、`DELETE /api/local/playlists/{id}/items/{item}`、`PUT /api/local/playlists/{id}/order`。
- 元数据与图片：`POST /api/local/item/metadata`、`GET /api/local/item/{id}/images`、`POST /api/local/item/images`、`DELETE /api/local/item/{id}`。
- Emby 浏览：`GET /api/library/home`、`/api/library/genres`、`/api/library/continue`、`/api/library/items`、`/api/library/item/{id}`、`/api/library/episodes/{series}`、`/api/library/persons`、`POST /api/library/favorite`、`POST /api/library/watched`。

## Trakt 双向同步（2026-12-19，分支 `feat/trakt-two-way-sync`）

### 架构速览

- 引擎：`internal/traktsync`（`merge.go` 纯合并/策略、`engine.go` 拉取-合并-应用-推送与首次预览/冲突裁决、`backfill.go` 剧集补齐、`settings.go` 设置、`remote.go` 适配 `internal/trakt` 客户端）。daemon 侧调度与生命周期在 `internal/daemon/traktsync.go`，PKCE 授权在 `internal/daemon/trakt_auth.go`。
- Trakt 客户端：`internal/trakt/trakt.go`（API base `https://api.trakt.tv`、OAuth base `https://auth.trakt.tv`，自动 token refresh）与 `api_ext.go`（`LastActivities`、`HistorySince`、`Playback`、`DeletePlayback`、`SetRatings`、`RemoveRatings`）。
- 本地变更捕获：`LocalWatched`、`EditLocalItem`（`user_rating`）、`saveLocalProgress`、`LocalClearProgress` 仅在 `syncOwnsWrites = trakt.sync.enabled && trakt_sync_meta.first_sync_done == "1"` 时写 `trakt_outbox`；首次确认前（或关闭/重置后）保留旧实时 scrobble / 直接已看推送且不写 outbox。确认后旧 `startTraktScrobble` / `traktPushWatched` 直接返回；断开、换凭据、账号重置（`first_sync_done=0`）恢复旧行为（若仍连接）。
- `LocalWatched(false)`（含剧集展开）与剧集补齐 `local`/`sync` 会删除对应实体的 pending `progress` outbox；`saveLocalProgress` 仅在进度从 `watched=false` 跨到 `>=95%` 时入队 `watched.set`、在入队成功时删除 pending `progress` 并触发同步，重复 `>=95%` tick 不再刷新 `watched_at` 或重复入队。

### 设置键（SQLite `settings` 表，`trakt.sync.*` 共 7 个）

| 键 | 取值 | 默认 |
|---|---|---|
| `trakt.sync.enabled` | `true` / `false` | `true`（连接 Trakt 后） |
| `trakt.sync.interval_minutes` | `0`（仅手动）/ `5` / `15` / `30` / `60` | `15` |
| `trakt.sync.progress_policy` | `farthest` / `latest` / `local` / `remote` / `ask` | `farthest` |
| `trakt.sync.watched_policy` | `watched_wins` / `latest` / `local` / `remote` / `ask` | `watched_wins` |
| `trakt.sync.rating_policy` | `latest` / `local` / `remote` / `ask` | `latest` |
| `trakt.sync.allow_reset` | `true` / `false`（显式重置是否允许降低远端进度） | `true` |
| `trakt.sync.series_backfill` | `ask` / `off` / `local` / `sync` | `ask` |
| `trakt.sync.realtime_status` | `true` / `false`（双向同步时用 Trakt Check-in 显示正在观看） | `true` |

其它相关 settings 键：`trakt.client_id`（空 = 内置应用）、`trakt.client_secret`（可选、旧应用）、`trakt.access_token` / `trakt.refresh_token` / `trakt.expires_at`、`trakt.account_id`（用于账号身份/换绑检测，token 刷新不重置同步状态）。HTTP `GET/PUT /api/trakt/sync` 使用 `traktsync.Settings` JSON：`enabled`、`interval_minutes`、`progress_policy`、`watched_policy`、`rating_policy`、`allow_reset`、`series_backfill`、`realtime_status`（不是 `trakt.sync.*` 字面键）。

实时观看状态（Check-in）：
- 双向同步确认后、`trakt.sync.realtime_status=true` 时，本机播放首个进度回调发送 `POST /checkin`，只设置 Trakt「正在观看」，不携带进度、不写 `/sync/playback`、不写 history/rating、不写 outbox/baseline；`DELETE /checkin` 取消。未开启开关/未确认同步时回落旧实时 scrobble。
- 停止/退出/切集/本机达到 95% 时取消本次 Check-in；只删除本次成功创建的 Check-in，`POST /checkin` 返回 409（其他设备/手动 Check-in 已存在）时静默跳过，不删除别人的 Check-in。
- 播放停止回调保存最终进度后，经 outbox 触发一次立即同步（取消 Check-in 完成后，绕过 4 秒防抖/定时周期，仍走单飞/退避/合并策略）；不足 1% 的进度仍按 Trakt 下限跳过。
- 重看看完（已看状态再次达到 95%）会删除 pending progress outbox，并在存在远端进度时入队 `progress.clear` 后触发同步，保持已看不变。
- Check-in 在影片时长走完后可能被 Trakt 自动标记已看；本机在停止/95% 时取消以减少冲突，残留冲突按现有已看同步策略自动合并（默认 `watched_wins`），设置页开关下方有说明文案。分集 Check-in 的 `show.tmdb + episode.season/number` 请求体在真实账号联调中已调用并触发 Trakt 的 elapsed playback（见文末联调记录）；完整 Probe 4 清单仍待复核。
- Trakt 在 `DELETE /checkin` 时会按 elapsed time 自动保存（或覆盖）一条 paused playback 进度，可能与本机实际进度不同；daemon 对成功 Check-in 的实体记录 echo 抑制，同步引擎在该 Check-in 活跃期间及停止后的下一轮成功同步前忽略远端 playback 进度变化（仅同步 TraktID 用于清理），停止时以本机最终进度覆盖或清理（不足 1%/达到 95% 时入队 `progress.clear`），不再产生冲突记录；成功同步后清除抑制。实时状态开启时播放中的非最终进度 tick 只写本地，停止时 final 保存才入队一次进度。

### HTTP 路由

认证：
- `POST /api/trakt/auth/start`（需 session）→ `{url, redirect_uri}`，用系统浏览器打开；等待回调期间 `trakt` 事件推送状态。
- `GET /oauth/trakt/callback?code=&state=`（无需 session，public；仍受 loopback Host 约束）→ 成功/失败 HTML 页。
- `GET /api/trakt/status` → `configured/connected/builtin_available/using_builtin/redirect_uri/...` 与 `sync` 摘要（`enabled/syncing/last_sync_at/last_error/pending/pending_conflicts/backfill_candidates/needs_initial_sync/first_sync_done/backfill_skipped/next_retry_at`）。
- `POST /api/trakt/settings`（原有）、`POST /api/trakt/device` / `POST /api/trakt/device/poll`（旧设备码兼容保留，UI 不再以它为主）、`POST /api/trakt/disconnect`（清 token + 清同步元数据）。

同步：
- `GET /api/trakt/sync` / `PUT /api/trakt/sync`
- `POST /api/trakt/sync/run`（立即同步；在飞时排队一次，返回最终 `TraktStatus`）
- `GET /api/trakt/sync/preview`、`POST /api/trakt/sync/confirm`
- `GET /api/trakt/sync/conflicts`（`{"conflicts":[...]}`）、`POST /api/trakt/sync/conflicts/{id}/resolve`（`{"choice":"local|remote|farthest|latest"}`）
- `GET /api/trakt/sync/backfill`（`{"candidates":[...]}`）、`POST /api/trakt/sync/backfill/{library}/{series}/resolve`（`{"choice":"local|sync|dismiss"}`；`series` 为 URL 路径段，Flutter 用 `Uri.encodeComponent`）
- 常见错误码映射：`ErrInitialSyncPending` → 409 `initial_sync_pending`；`ErrBackoff` → 503 `sync_backoff`；`ErrConflictStale` → 409 `conflict_stale`；参数非法 400；run/preview/confirm 上游错误 502；冲突/补齐读写不可用 503；设置保存失败 422。
- 个人评分：`POST /api/local/item/metadata` 接受可由选字段 `user_rating`（`0` 清除、`1..10` 设置、缺失/`null` 不改），不覆盖 TMDB `rating`；本地条目 JSON 带 `user_rating`。
- 本地清进度：`POST /api/local/clear-progress`（body `{"id":<itemID>}`，`Backend.LocalClearProgress`）只清 `position`/`duration`、保留 `watched`/`watched_at`；`syncOwnsWrites` 为真时入队 `progress.clear` 并触发同步（引擎推送 `DELETE /sync/playback/{id}`，不清已看、不调 `RemoveHistory`）。无效/缺少 id 返回 400，后端错误 502。Flutter 卡片「从继续观看移除」改走该接口；`LocalWatched(false)` 仍是取消已看。

### 数据表（SQLite schema v17，`pkg/scrape/store.go` / `sync_store.go`）

- `play_history` 新增 `watched INTEGER NOT NULL DEFAULT 0`、`watched_at INTEGER NOT NULL DEFAULT 0`；迁移把 `position >= duration * 0.95` 的旧行置 `watched=1, watched_at=updated_at, position=0`，其余 `watched=0`。迁移仅在旧 `PRAGMA user_version < 17`（或首次新增列）时执行一次；v17 后续 Open 不再重写（保留远端同步写入的 `watched=0, position>=95%` 记录）。`SetItemWatched` / `SetSeriesWatched` 写 `watched` 并清进度；`SetProgress` 不改已看条目的 `watched`/`watched_at`（重复 ≥95% 保存幂等，仅未看→已看时写 `watched_at`）；`SetSyncedProgress` 只写进度的 position/duration/watched 不强制已看（远端 playback 不误标已看）；`ClearProgress` 只清 position/duration，保留 watched 行（`watched=0` 时删行）。
- 新增 `item_user_ratings(item_id PK, rating 1..10, updated_at)`：个人评分；历史 `items.rating` 不迁移为个人评分。
- 新增 `trakt_sync_meta(key, value)`：`first_sync_done`、`last_activities`、`last_sync_at`、`last_error`、`backoff_failures`、`next_retry_at` 等游标/状态（账号 ID 在 `settings.trakt.account_id`）。
- 新增 `trakt_sync_items`：每个 `entity`（`movie:<tmdb>` / `episode:<show_tmdb>:<season>:<episode>`）的 baseline（含 `base_watched_at`）、远端快照（watched/progress/rating 与时间）、`local_only_watched`。
- 新增 `trakt_outbox`：`(entity, field)` 唯一，field 为 `watched` / `progress` / `rating`，op 为 `set` / `clear` / `reset_progress`，只保留最新值。
- 新增 `trakt_conflicts`：自动裁决记录与 `resolution=pending` 的待确认冲突；同一 `(entity, field)` 的新合并结论会把旧 pending 标为 `resolution=superseded`（不再计入待确认、不可再 resolve，`ListConflicts` 仍可显示）。
- 新增 `trakt_series_backfill`：`(library_id, series_key)` 的补齐水位与 `state`（`pending` / `dismissed` / `done_local` / `done_sync`）。
- `trakt.account_id` 继续存于 `settings` 表而非 `trakt_sync_meta`（按任务 3 裁定）。

### 排障

- **429 / 限流与退避**：`APIError` 携带 `Retry-After`（秒数或 HTTP 日期）；引擎失败后按 `1m / 5m / 15m / 30m / 1h` 退避，若错误带 `Retry-After` 则取其值；退避期间 `RunOnce` 立即返回 `ErrBackoff`，HTTP `POST /api/trakt/sync/run` 返回 503 `sync_backoff`，设置页显示最后错误/下次重试时间。成功一轮后清空退避计数。取消轮次（断开/重连/关闭）不写 `last_error` 也不计退避。
- **token refresh**：OAuth 请求走 `https://auth.trakt.tv/oauth/token`（refresh 也带固定 `redirect_uri=https://auth.meowflix.easytidy.net/oauth/trakt/callback`，仅当本地存有 `client_secret` 时附带）；Trakt refresh token 单次有效，客户端保存轮换后的新 `refresh_token`。401 触发一次 refresh；若 refresh 失败则状态需要重新授权/重连，同步轮次报错并暂停。token 刷新不算换账号，保留 baseline。
- **首次预览**：连接 Trakt 后 `first_sync_done=false` / `needs_initial_sync=true` 时，调度器不会启动/不执行实际同步，手动轮次返回 `ErrInitialSyncPending`（HTTP 409 `initial_sync_pending`），不会写入同步数据；未确认期间旧实时 scrobble / 直接已看推送继续生效且本地 hooks 不入队。设置页先 `GET /api/trakt/sync/preview` 展示计数，用户确认后 `PUT /api/trakt/sync`（如需启用）并 `POST /api/trakt/sync/confirm` 才执行首次合并（已看取并集、进度按策略、评分按 latest，只推本地有而远端无的字段，不删 Trakt 历史）并写 `first_sync_done=1`，随后 `configureTraktSync` 启动调度器。Flutter 首次预览从关闭状态点击开启触发时，取消弹窗会显式 `PUT /api/trakt/sync` 写回 `enabled=false`。断开、更换凭据或授权回调发现账号变化会清空同步元数据并重新要求预览。
- **PKCE 回调与换绑**：`POST /api/trakt/auth/start` 生成 43 字符 verifier 与随机 nonce，`state=base64url(JSON{"n":nonce,"h":loopbackHost,"p":uiPort})`，pending 在 daemon 内存中 TTL 10 分钟、单次使用；浏览器授权后 Trakt 回调固定地址 `https://auth.meowflix.easytidy.net/oauth/trakt/callback`，Worker 校验 `h ∈ {127.0.0.1, localhost, ::1}` 且 `p` 为 1–65535（缺失即拒绝）后 302 到 `http://<h>:<p>/oauth/trakt/callback?code=&state=`。若 `ui.listen` 不是回环地址，`auth/start` 会报错（Worker 只允许回环）。回调失败页显示脱敏错误（HTML 转义），详细错误看 daemon 日志。state 过期/不匹配/重放会失败，重新点「连接 Trakt」即可。回调取到新账号 ID 后与已存 `trakt.account_id` 比较：不同则先重置全部同步状态并置 `first_sync_done=0` 再写入新 ID（同账号重连保留同步状态），随后 `reconnectTraktSync`。
- **冲突陈旧**：`ask` pending 冲突在本地再次变更后，旧记录标 `superseded`；`ResolveConflict` 必须找到与记录 `local_value`/`local_at` 完全匹配的当前 outbox，否则返回 `ErrConflictStale`（409 `conflict_stale`），不写远端/本地/baseline。
- **播放活动字段**：`last_activities` 的播放时间戳按 Trakt v2 的 `paused_at` 解析（兼容旧 `playback_at`），`diffActivities` 使用 `PlaybackAt` 判断是否拉取 `/sync/playback`。
- **同步无反应**：确认已连接 Trakt、本地库已启用、`trakt.sync.enabled=true` 且 `first_sync_done=1`（首次预览已确认）；间隔为 `0` 时只有手动/本地变更（停止/暂停/已看/评分/补齐「标记并同步」后约 4 秒防抖）触发；`needs_initial_sync=true` 时需先确认首次预览（否则返回 409 `initial_sync_pending`）；处于退避中时 `next_retry_at` 未到会返回 503 `sync_backoff`。分页在 `syncMaxPages` 上限仍是满页时返回 `history/playback/ratings pagination exceeded` 并让本轮失败，不把截断快照当远端删除。
- **内置网页同步设置**：`GET /api/trakt/sync` 成功前/失败时表单与「保存/立即同步/确认」按钮保持禁用并提示重试（`#trakt-sync-retry`）；读取失败不会用 HTML/默认占位值覆盖已存设置。

### Trakt Production 应用与 Cloudflare Worker 部署（维护者）

1. **Cloudflare Worker**：源码 `deploy/cloudflare/trakt-oauth-worker.js`，说明见 `deploy/cloudflare/README.md`。`deploy/cloudflare/wrangler.toml` 已入库（`name = "meowflix-trakt-oauth"`、`main = "trakt-oauth-worker.js"`、`compatibility_date = "2026-12-19"`、`routes = [{ pattern = "auth.meowflix.easytidy.net", custom_domain = true }]`），在本机联网代理环境执行 `wrangler deploy`；或在 Dashboard 粘贴 Worker 代码后添加 Custom Domain `auth.meowflix.easytidy.net`。Worker 绑定整域名，对 `/oauth/trakt/callback` 以外路径返回 400 错误页；不需要 KV/D1/环境变量/Secret；`meowflix.easytidy.net` 主域可另作官网。
2. **Trakt Production 应用**：在 Trakt 创建应用 `MeowFlix`，Redirect URI 填 `https://auth.meowflix.easytidy.net/oauth/trakt/callback`，Allowed origins 留空；提交 Production access 申请。审核通过后把 **Production Client ID** 配到 GitHub 仓库变量 `TRAKT_CLIENT_ID`（`.github/workflows/release.yml` 的 Go 构建通过 `-X github.com/EasyTidy/MeowFlix/internal/trakt.DefaultClientID=$TRAKT_CLIENT_ID` 注入；`scripts/build.sh`、`scripts/dev.sh` 也读取环境变量 `TRAKT_CLIENT_ID`）。本地开发联调可设 `TRAKT_CLIENT_ID=<Development Client ID>` 再构建；**不要把 Client ID/Secret 写进仓库或文档**。
3. 使用自定义 Client ID 的高级用户：在自己 Trakt 应用的 Redirect URIs 登记同一地址 `https://auth.meowflix.easytidy.net/oauth/trakt/callback`，在设置页切到「自定义 Client ID」填写即可（PKCE 不需要 Client Secret；旧应用可填 Secret）。

### 手动验证命令与冒烟清单

本地自动检查：

```bash
go build ./... && GOOS=linux GOARCH=amd64 go build ./... && go vet -unsafeptr=false ./...
go test -count=1 ./...
cd app && flutter analyze && flutter test
node --check internal/ui/web/app.js internal/ui/web/i18n.js
node --test deploy/cloudflare/worker.test.mjs
node --check deploy/cloudflare/trakt-oauth-worker.js
# 真实 Trakt 只读探针（需授权后的 access token；写探针另需 TRAKT_LIVE_WRITE=1 与一次性测试电影 TMDB）
TRAKT_CLIENT_ID=<id> TRAKT_ACCESS_TOKEN=<token> go test ./internal/trakt -tags traktlive -run TestLiveProbe -v
```

真实环境冒烟（按 `task-12-brief.md` 步骤 2，**部分执行（2026-12-19 晚）**；Cloudflare Worker 已部署 + 本地 Development Client ID 注入已联调）：

已执行/验证：
- Cloudflare Worker 部署到 `auth.meowflix.easytidy.net`（custom domain，最新版本 `aa237c02-e6f7-4480-90be-7ca3dfac74cd`）；失败页/成功页已美化（Worker 6 项测试通过，含错误页/空参数隐藏）。
- Development Client ID（本地 ldflags 注入，不写入仓库）经 PKCE 授权成功；首次遇到 `invalid_grant: this user is not allowed to sign in to this client`，确认是 Development 应用允许名单限制（需把授权账号加入允许列表），非代码/Worker 问题。
- 首次同步/增量进度同步/已看、手动同步在开发实例跑通；联调发现并修复：<1% 进度被 Trakt `422 progress_too_low` 拒绝、进度舍入伪冲突、Check-in 删除时 Trakt 写入 elapsed playback 导致冲突、Check-in echo 处理。
- Check-in 实时观看、停止时取消 + 立即同步一次最终进度、播放中仅本地进度；真实账号下有 movie/episode Check-in 调用与 Trakt 状态变化记录。
- 本地回归：`go test -count=1 ./...` 全绿；`flutter analyze` 无问题；`flutter test` 244 项通过。

仍未逐项确认（不要写成通过）：
- 内置 Production Client ID + Trakt Production 应用审核/注入 + release 构建（当前只有 Development Client ID 本地注入）；
- 双设备/断点进度合并（A 5 分钟 vs C 10 分钟两种顺序）、`latest/local/remote/ask` 抽查；重看并存（本地回归覆盖）、剧集补齐三种操作、断开清空/重连预览、关闭双向同步恢复旧实时 scrobble、429 退避（真实服务或注入）、token refresh、`go test ./internal/trakt -tags traktlive -run TestLiveProbe -v` 回填规格 §14。

## 踩坑补充

- `git fetch` 一次带多个 refspec 时，只要有一个 ref 不存在，整条命令就中止且不更新任何远程跟踪引用；判断远端状态前先看 fetch 是否报错。

## 2026-12-19（晚）追加修复、联调与 vNext 设计

### Trakt 真实联调与授权 UI
- Cloudflare Worker：源码与 `wrangler.toml` 在 `deploy/cloudflare/`；已部署 `auth.meowflix.easytidy.net`。Worker 失败页改为卡片/深色模式/中文原因提示/折叠技术详情/CSP（提交 `eaa8954`，`worker.test.mjs` 6 项）；本地 daemon `/oauth/trakt/callback` 成功/失败页同步美化并加 CSP（`0e760b8`）。部署/操作网络用了本机代理 `127.0.0.1:10808`：`HTTPS_PROXY=... wrangler deploy`。
- Development Client ID 只通过本地构建 `-ldflags -X github.com/EasyTidy/MeowFlix/internal/trakt.DefaultClientID=...` 注入；仓库/文档不含真实值。Trakt Development 应用只允许所有者 + 被邀请账号；`this user is not allowed to sign in to this client` 需在 Trakt 应用允许名单中处理。
- 真实 API 行为发现与修复：
  - `POST /scrobble/pause` 对 <1% 进度返回 `422 progress_too_low`：同步引擎跳过（远端有更高进度时入队 clear），`trakt.Client.Scrobble` 下限 clamp 到 1%（`0e760b8`）。
  - 本地 pos/dur 浮点尾数与 Trakt 舍入不同会造成伪冲突：进度比较加入 0.005% 容差；冲突记录实体键/进度/同值文案美化（`36887b3`）。
  - 实时观看 Check-in：`trakt.sync.realtime_status`（默认 true）→ `POST /checkin`，停止/95%/切集/关闭取消；409 不删其他设备 Check-in；设置页 Flutter/Web 开关与提示（`72b3b3f`）。
  - Trakt 在 `DELETE /checkin` 时把 elapsed time 存为 paused playback，可能与本地实际进度不同：daemon 记录成功 Check-in 实体的 echo 抑制，同步引擎在活跃及停止后首轮成功同步前忽略远端 playback 进度（仅更新 TraktID 用于清理）；停止时本机最终进度覆盖；<1%/95% 时入队 `progress.clear`；重看完成清 pending progress 与远端 playback（修复此前审查 parked 回归）；实时状态开启时播放中进度仅本地、停止时立即同步一次（`72b3b3f`、`168690b`）。
- 本地回归：`go test -count=1 ./...` 全绿；`flutter test` 244 项通过；Worker 6/6；`node scripts/test-trakt-sync-web.mjs` 通过。

### 本地库 / UI 修复
- 扫描后页面自动刷新：grid 记录库版本并在重新挂载时刷新；详情/总数/筛选/搜索/首页跟随 revision 或 autoDispose（`73814a9`；main 上也已有）。
- NFO 复用条目缺海报/背景图：新增 `BackfillArtwork`（只填空字段），扫描/启动补全并 `publishLibrary`；开发库补齐 32 项、20 部 NFO 剧集 0→全部海报（`7637ab1`）。
- 首页货架与设置页一致：`configDoc` 把旧 `genre_shelves/genre_rows` 解析为显式 shelves；本地首页与 `/api/local/shelves` 共用 `buildLocalShelves`（含去重计数/自动选取类型）；设置页显示货架总数、首页合集单位「个」（`d374a7f`）。
- 类型名统一：新增 `pkg/scrape/genres.go`，按 TMDB 语言规范化 `Action/动作` 等别名并合并计数；扫描/识别写入时规范化，启动迁移旧行（不改 `updated_at`）；配置/导航类型名同步规范化（`accb358`）。
- 首页横向货架滚轮：普通纵向滚轮只滚页面；`Shift+滚轮` 用 `PointerSignalResolver` 独占横滚货架；触控板横向原生（`0e66f93`）。
- 详情页剧集交互：右侧播放图标改为真实 `LumenIconButton`（tooltip 播放/继续观看）；行主体点击进入 `/item/{episodeId}` 单集详情，播放按钮单独播放；单集详情新增「更多来自 第N季」横向卡片列（箭头、Shift+滚轮、点击进详情、hover 播放），剧集行缩略图 hover 增加播放按钮（`0fed36d`、`dd6ddca`、`6c55ad8`）。
- 详情页数据：`MediaItem` 解析 `series_id/series_name`（本地/Emby 源），新增 `seasonEpisodesProvider` 获取同季剧集并过滤当前集。

### vNext 设计稿（待评审，尚未实现）
- `docs/superpowers/specs/2026-12-19-builtin-player-subtitles-design.md`：media_kit/libmpv 内置播放器、PlaybackSession API、OSD/队列/快捷键、字幕轨/在线字幕/样式/偏移、HDR 限制与后续路线。
- `docs/superpowers/specs/2026-12-19-media-sources-library-depth-design.md`：统一 MediaSource、SMB/WebDAV/OpenList/rclone、Stream Bridge、媒体库深度（Extras/Editions/人物页/Next Up/缺集）、STRM 支持、OpenList 授权分层与网盘挂载调研结论。
- 最新设计提交：`754853a`。开发实例 `dist/local` 运行当前分支构建的 daemon/UI；`ui-v0.0.0-local` 与 `dist/local/meowflix.exe` 已更新（本地开发 Client ID 注入），正式安装版未触碰。

## 内置播放器 P0（2026-12-20，分支 `feat/builtin-player`）

- 设计：`docs/superpowers/specs/2026-12-19-builtin-player-subtitles-design.md`；计划：`docs/superpowers/plans/2026-12-20-builtin-player-p0.md`。
- daemon 会话 API（`internal/ui/playback.go`、`internal/daemon/builtin_session.go`）：
  - `POST /api/playback/sessions`（body `{item_id, from_start, from_here, playlist_id, path, audio}`）→ `PlaybackSession{id, item_id, title, media_url, position, player:"builtin", queue_len, queue_index, skip?}`
  - `GET /api/playback/sessions/{id}`；`POST /api/playback/sessions/{id}/progress`（`{position, duration, paused, state}` → `{skip?:{kind,seek_to,notify}, poll_ms?}`）；`POST /api/playback/sessions/{id}/stop`（body 可空，幂等）
  - 会话状态由 daemon 独占；旧/已结束 id 的 progress 返回 410，未知 id 404；内置会话期间 `/api/local/playstate` 返回 409（`ErrBuiltinControlled`）；`/api/local/play` 仍走外置播放器。
  - `/api/status` 新增 `player_default`（`players.default`）。
- Flutter：
  - `app/lib/core/player/`：`PlaybackSession` / `PlaybackProgressResult` / `PlaybackApi`（含 `PlaybackSessionClient`）/ `playerSessionProvider`。
  - `LocalSource.play` 在 `players.default=builtin` 时调会话 API，失败自动回退 `/api/local/play`；设置页新增 `builtin`（「内置播放器」）。
  - `app/lib/features/player/`：`PlayerEngine`/`MediaKitPlayerEngine`（media_kit 1.2.6 + media_kit_video 2.0.1 + media_kit_libs_video 1.0.7）、`BuiltinPlayerController`、`PlayerPage`（顶层 `/player`，无 shell 边框；OSD 播放/暂停、±10s、±5s、拖动、音量/静音、F 全屏、Esc 退出、自动跳过提示、完成/错误结算）。`AppShell` 监听 `playerSessionProvider` 打开播放页；`NowPlayingBar` 在 `player=="builtin"` 时隐藏。
  - `main.dart` 调用 `MediaKit.ensureInitialized()`；`flutter test` 无 Developer Mode 时需按 `.flutter-plugins-dependencies` 在 `app/{windows,linux,macos}/.../.plugin_symlinks` 预建 junction（见本机记忆）。
- 验证：`go build ./...`、`go vet -unsafeptr=false ./...`、`GOOS=linux GOARCH=amd64 go build ./...`、`go test -count=1 ./...`、`cd app && flutter analyze && flutter test`（256 项）全绿。
- 待办：本机 GUI 冒烟（`./scripts/dev.sh --ui` + `players.default=builtin` 播本地电影，验证进度/退出/无外置 mpv）；首次 `flutter build windows --debug --no-pub` 400s 超时未完成，需要时延长超时重跑；P1/P2 计划待写。


## 内置播放器 P1（2026-12-20，分支 `feat/builtin-player-p1`）

- daemon API：`POST /api/playback/sessions/{id}/next|previous`（body 可空 `{position,duration}`；返回同会话新条目或 `{"done":true}`）、`POST /api/playback/sessions/{id}/skip`（body `{kind:"intro"|"outro"}`，无标记 409）；`PlaybackSession` 新增 `chapters[]`、`audio_track`。
- 行为：切换条目在 `saveMu` 下结算旧条目最终进度与 Trakt 钩子；准备失败自动跳到下一候选；队列耗尽结束会话。章节由 `ffprobe.ProbeChapters` 获取（文件不存在/失败忽略；测试可覆盖 `probeChaptersFile`）。
- Flutter：完成时调 `PlaybackSessionClient.advance`（last 返回 null → 结束）；控制器支持 `next/previous/skip/currentChapter/jumpToChapter/audioTracks/selectAudioTrack`；`PlayerEngine` 增加 `audioTracksStream`/`selectAudioTrack`（media_kit `setAudioTrack`）；OSD 增加上下集、手动跳过（按 `session.skip` 区间显隐）、章节与音轨 bottom sheet；键盘 `A` 音轨、Shift+←/→ ±1s、`1–9` 跳转。
- 验证：Go 全套 + Flutter analyze + Flutter test 268 项全绿；本机 GUI 冒烟已完成（隔离 dev 实例，`players.default=builtin`）：内置播放+内嵌字幕正常、OSD 正常、暂停/退出/进度保存正常、无外部 mpv 进程（`now_playing.player=builtin`）。
- 构建提示：p1 worktree 的 `flutter build windows --release` 首次约 12.5 分钟（含 cnativeapi native assets 编译），需预建 `.plugin_symlinks` junction；`dist/local` 为本机冒烟副本（未提交）。


## 内置播放器 P2a（2026-12-20，分支 `feat/builtin-player-p2`）

- schema v18 字幕偏好表；API：`GET/PUT /api/local/item/{id}/subtitle-pref`、`GET/PUT /api/local/series/subtitle-pref`。
- daemon：`scanSubtitleFiles` / `externalSubtitlesFor` / `materializeSubtitle`（UTF-8 BOM、UTF-16LE/BE、GB18030/Big5 评分选择，>10MB 跳过，缓存 `<config>/cache/subtitles/<hash>/<ver>.utf8.<ext>`）；`PlaybackSession` 增加 `series_key`、`external_subtitles`。
- Flutter：`PlaybackSubtitleTrack`/`SubtitleStyle`；`PlayerEngine` 增加字幕轨流与 `selectSubtitleTrack/selectExternalSubtitle/disableSubtitle/setSubtitleDelay/applySubtitleStyle`；控制器恢复偏好、字幕延迟/样式/选轨保存、跨集语言匹配；页面字幕面板（`S` 键）。
- libmpv 属性：`sub-delay`、`sub-font-size`、`sub-border-size`、`sub-color`、`sub-margin-y`、`sub-ass-override`。
- 待做：OpenSubtitles 在线字幕（P2b）、本机 GUI 字幕冒烟（外挂编码/样式/偏移/跨集记忆）。
