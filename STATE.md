# MeowFlix · 当前状态（STATE）

- 最后更新：2026-12-24 · Claude Code（合并 upstream/main、发版验收资料与发版前准备）
- 当前分支：`main`（已合并 `upstream/main` `eb713f2`，本地合并提交 `41a0e47`；PR #48 媒体来源 M1、#49 私密媒体库、#50 成人刮削、#51 MCP 串流链接、#52 观影记录、#53 影院模式均已合并）。
- 这一棒想达成：完成 v1.9.1.20261224 发版前准备（CHANGELOG/Release Notes/README/STATE/Issue 模板），按验收清单完成人工复测后推 tag 发版。



## 2026-12-24 合并 upstream/main、验收资料与发版前准备

- 同步：`git fetch upstream` 后合并 `upstream/main`（`eb713f2`，含 PR #50–#53；本地合并提交 `41a0e47`）。本地 `main` 领先 `upstream/main` 2 个提交，工作区改动见下。
- 已合并到 main 的功能线：媒体来源 M1（#48）、私密媒体库（#49）、成人内容刮削（#50）、MCP 播放串流链接（#51）、观影记录（#52）、影院模式（#53）。
- 验证：`go test -count=1 ./...` 全部通过；`cd app && flutter test --no-pub` 344 项通过；验收 API 脚本 `dist/release-acceptance/scripts/verify_api.py` 52/52 通过（私密锁/AI 可见性/串流 Range 与吊销/TTL 过期/影院规则/远程 WebDAV/观影记录 CRUD）；1 分钟 TTL 到期实测 403。
- 验收资料包（`dist/release-acceptance/`，gitignored）：合成测试媒体、mock WebDAV、隔离验收实例（18199）、mock Metatube（18188，`dist/adult-test`）、模拟首次安装实例（`dist/first-run-test`，18096）、`acceptance-record.md` 及发版文档草稿。
- 发版前准备（2026-12-24 已落盘，待提交）：
  - `CHANGELOG.md`：切分 `v1.8.0.20261219` 历史与 `v1.9.1.20261224`；补充 PR #48–#53 条目、播放器补充与已知限制。
  - `docs/release-notes/2026-12-24-v1.9.1.20261224.md`：用户版 Release Notes（含升级提示、已知限制、签名/SmartScreen/SHA256 说明）。
  - `README.zh-CN.md` / `README.md`：定位改为 cast-first + 媒体库/内置播放器 + AI 接入，快速开始按 cast-first 重排，补隐私默认值表与 AI 接入小节。
  - `.github/ISSUE_TEMPLATE/`：bug_report / feature_request / config 中英双语模板。
  - 本文件（STATE.md）更新到合并后状态。
- 人工复测清单（自动置信度 < 90%，详见 `dist/release-acceptance/acceptance-record.md`）：Windows 全新安装与 SmartScreen、cast-first 3 分钟计时、外部播放器、内置播放器真实桌面、Windows Hello/锁屏自动上锁、真实 TMDB/真实 Metatube、影院模式 OSD/快捷键、观影记录真实窗口与 TMDB 补齐、真实设备串流与 LAN 跨设备、成人 NFO 第三方兼容、密码解锁 UI 与退避、P2 项（IPv6/大库/播放列表连播）。
- 新增：Flutter 详情页「设为私密 / 取消私密」入口（`app/lib/features/detail/detail_page.dart`），与「设为成人」并列，含中英文文案与 widget 测试；已不再列为已知限制。
- 待拍板：stream token payload 路径可解码是否接受或排期改不透明 ID。
- 发版动作：`git tag v1.9.1.20261224 && git push origin v1.9.1.20261224` 触发 `.github/workflows/release.yml`（Go/Flutter 测试 → 各平台包 → `SHA256SUMS.txt` → GitHub Release）；需要发版前配置 `TRAKT_CLIENT_ID`、`UPDATE_PUBLIC_KEY`、`UPDATE_SIGNING_KEY`（可选）；发版后补截图并按周观察 issue。

## 2026-12-23 影院模式（分支 `feat/cinema-mode`，基于 `feat/external-watchlog`）

- 计划：`docs/superpowers/plans/2026-12-21-cinema-mode.md`；规格：`docs/superpowers/specs/2026-12-21-private-library-adult-mcp-stream-design.md`（§1、§2、§3、§8、§9、§10、§11 第 15 条）。
- 已完成（Task 1–5）：
  - 配置：`playback.cinema.{enabled=false, pre_roll_min=1, pre_roll_max=2, sources=["trailers","featurettes"], folder="", exclude_current=true, max_clip_minutes=5, no_repeat_recent=20, include_adult=false}`；`Config.Validate` 校验范围/枚举/folder 非空白/`include_adult` 依赖 `scrape.adult.enabled`。
  - 片段存取：`pkg/scrape/clips.go` 的 `CinemaClip` 与 `Store.SyncCinemaClips`（按 source+root 前缀增删改、保留手动 private/adult 标记）、`CinemaClips`、`UpdateCinemaClipFlags`、`DeleteCinemaClip`（NotFound 错误）。
  - 片段池：`pkg/scrape/cinema_pool.go` `SelectPreRollClips` 纯逻辑（sources 单复数映射、时长上限、私密/成人过滤、`exclude_current` 只排除当前片非 trailer 片段、最近不重复不足时按最旧补回、随机洗牌/数量上限）；`cinema_recent` settings 读写（重启保留）。
  - 扫描：本地/远程扫描器把 extras/trailers/featurettes 目录及 trailer/featurette 垃圾文件收集为 `ScanResult.Clips`（不进入主条目/计数），独立 `ScanClipFolder` 扫描额外文件夹；`Engine.Run` 发布条目后解析父条目 id、继承父条目 private/adult 并同步 `cinema_clips`，额外文件夹同时同步；daemon 把 `scrape.ClipDurationProbe` 接到 `ffprobe.ProbeDuration`，失败留 0 不阻塞扫描。
  - 预播队列：`CreatePlaybackSession` 仅对启用影院模式的本地电影新开始（非续播、非 playlist/from_here、单条目）构建 `[片段…, 正片]`；预播阶段 `builtinSession` 不启动 Tracker/Trakt scrobble/presence、不写播放历史/进度/已看；片段播完（advance/state=ended）自动进下一片段或正片；片段不可用时跳过并记录 `clip_id` 日志，全部不可用直接正片；`SkipPreRoll` + `POST /api/playback/sessions/{id}/skip-preroll` 直接切正片。
  - `now_playing`/DTO：`ui.PlaybackSession` 增加 `phase`/`pre_roll`（含 index/total/title/kind/upcoming）；`playback.NowPlaying` 与 `agent.NowPlaying` 增加预播 phase/clip/upcoming；agent 在 upcoming 为私密/隐藏成人（或不可解析）时只返回 `{playing:true, private:true}` 占位，本机 PlaybackSession 仍保留真实 upcoming。
  - Flutter：播放器解析 `phase`/`pre_roll`，OSD 显示「预告/花絮 index/total」与「跳过」按钮（调用 `skip-preroll`，Enter/Select 快捷键跳过），顶部提供本次播放影院模式临时快捷开关；设置 → 播放新增影院模式分组（enabled/min/max/片段类型多选/附加文件夹选择/防剧透/时长上限/最近不重复/成人开关受成人刮削约束）与片段池列表（删除/标记私密成人/重新扫描，调用本机 `/api/cinema/clips*`；LAN 404）。
- 验证（2026-12-23 Task 6 实测）：
  - `go build ./...` 通过；`go test ./...` 全量通过（新增 `TestSelectPreRoll*`、扫描/片段同步、预播资格/空池/历史隔离/跳过推进/不可播放片段跳过/now_playing 阶段与私密 upcoming 遮蔽、片段 HTTP 等测试；`internal/ffprobe` 编译通过）。
  - `cd app && flutter analyze --no-pub`：No issues found；`flutter test`：344 项全部通过（含新增 `test/cinema_player_test.dart` 2 项、`test/cinema_settings_test.dart` 3 项）。
  - §11 第 15 条逐项核对：默认关（配置默认+禁用会话测试）；开启后从片头电影取 1–2 随机片段（配置校验/随机范围，确定性 min=max 测试覆盖队列）；自动进正片与跳过（daemon 测试+本机实测）；空池直接正片（测试）；续播/剧集/playlist/from_here 不插播（测试）；`exclude_current` 保留当前片 trailer（pool 测试）；`max_clip_minutes` 过滤（pool 测试）；`no_repeat_recent`（pool 测试+落库）；`sources` 映射（pool 测试）；`include_adult`（配置校验+pool 测试）；片段不写历史/不标已看/无 Trakt/skip（`TestPreRollDoesNotTouchHistory` 等）；私密/成人片段过滤（pool 测试）；片段打开失败自动跳过（`TestPreRollSkipsUnplayableClip`）；外部播放器/Emby 投屏路径未插入预播（仅内置 `CreatePlaybackSession` 构造预播）。
  - 本机实例冒烟（临时目录/db/独立端口，`meowflix scrape -no-match` 索引真实模拟文件 `Dune.2021.mkv`、`Dune.2021.trailer.mkv`、`extras/bonus.mkv`，DB 显示 1 条目 + 2 片段且 item_id 关联正确）：启动 daemon 后 `POST /api/playback/sessions {item_id:1, from_start:true}` 返回 `phase:"preroll"`、`pre_roll:{index:1,total:1,upcoming:...}` 且 `media_url` 指向 trailer；预播 progress 后 `play_history` 仍为 0、`GET /api/agent/now_playing` 返回 phase/clip/upcoming；`POST .../skip-preroll` 切到正片路径且 `phase` 消失；正片 progress 后 `play_history` 保存 `(1, 15, 100, watched=0)`；进程按 PID 停止并清理临时目录。
- 未实测 / 未覆盖（如实记录）：
  - 真实桌面播放器播放预告片/正片与人工观察 OSD/快捷键未做（沙箱无桌面；通过 daemon HTTP 冒烟 + Flutter widget 测试覆盖 DTO/OSD/跳过逻辑）。
  - 真实 ffprobe 时长探测未在含真实视频文件的场景验证（本机冒烟用占位文件；Hook 失败返回 0 不阻塞扫描）。
  - 远程来源（WebDAV/SMB/OpenList）片段登记与播放走 Stream Bridge 仅有代码路径与既有 source 测试，未做真实远程片段播放实测。
  - 片段池「重新扫描」接口只重扫配置的额外片段文件夹；库内片段在正常库扫描时同步（`Engine.Run`）。
  - Windows 实机与真实影片 GUI 验收未做；`go test` 在 minis-lib Linux 沙箱运行。

## 2026-12-23 观影记录（分支 `feat/external-watchlog`，基于 `main` `707a415`）

- 计划：`docs/superpowers/plans/2026-12-21-external-watchlog.md`；规格：`docs/superpowers/specs/2026-12-21-private-library-adult-mcp-stream-design.md`（§1、§2、§3、§7、§9、§10、§11 第 14 条）。
- 已完成（Task 1–5）：
  - 存储：`pkg/scrape/watchlog.go` 独立 `external_watches` 表 CRUD、标题必填/评分 0–10/日期 `YYYY-MM-DD`/`venue_kind` 枚举校验、去重（同 `tmdb_id` 非 0 或同 `title`+`year`（year=0 仅 title）且同 `watched_at`；`force` 可重复）、列表筛选/排序/分页、`IncludeAdult` 默认隐藏成人、`LocalItemsByTMDB`；与 `items`/`play_history`/Trakt/口味画像完全隔离（无外键、不合并）。
  - 配置与 daemon：`agent.watchlog.enabled=false`、`agent.lan.allow_watchlog=false`；`Daemon.AgentWatchlogEnabled/ExternalWatchCreate/List/Update/Delete/LocalMatches`；创建成功后可选 TMDB 补齐（未配置/未匹配/网络失败保留 `unmatched`，成人记录无显式 `tmdb_id` 不走普通 TMDB，显式 `tmdb_id` 允许补齐）。
  - HTTP：本机 `/api/external-watches*`（不受 AI 写开关限制、始终可读成人记录、仅回环路由，LAN 404）；agent `/api/agent/external-watches*`（读随 `agent.include_adult` 过滤成人；写要求 `agent.watchlog.enabled` 且 LAN 上下文 `allow_watchlog`；错误码 `watchlog_disabled` 403 / `not_found` 404 / `bad_request` 400）。新增 `agent.LANContext.AllowWatchlog` 并透传 LAN 监听与 in-process MCP 转发。
  - MCP/CLI/AI Skill：`add_external_watch`、`list_external_watches`、`update_external_watch`、`remove_external_watch`（工具总数 14）；`agentclient` 支持 PATCH/DELETE + 路径 `{id}`、`watchlog_disabled` 退出码 3、`not_found` 退出码 1；`meowflix lib watch list|add|update|remove`；`internal/agentskills/SKILL.md` 中英文观影记录章节与写开关提示。
  - Flutter：独立「观影记录」导航入口与 `/watchlog` 路由；列表（标题/年份/日期/地点/评分/收藏星标/库内已有徽标）、搜索/收藏/地点筛选、统计条、添加/编辑表单（日期默认今天）、收藏 PATCH、删除确认、空态/错误态；设置页 AI 接入新增 `agent.watchlog.enabled` 与 `agent.lan.allow_watchlog` 开关；中英文文案。
- 验证（2026-12-23 Task 6 实测）：
  - `go build ./...` 通过；`go test ./...` 全量通过（含 `pkg/scrape` watchlog 存储/隔离/去重、`internal/config`、`internal/daemon`、`internal/ui`、`internal/agent`、`internal/mcp`、`internal/agentclient`、`cmd/meowflix`、`internal/agentskills`）。
  - `cd app && flutter test`：338 项全部通过（含新增 `test/watchlog_page_test.dart` 7 项、`test/agent_stream_settings_test.dart` 新增 watchlog 设置用例）。
  - §11 第 14 条逐项核对：UI/MCP/CLI CRUD 均有测试；本地实例 CLI 实测 `watch add`（含 `duplicate:true` 第二次）、`watch list --favorite`、`watch update --favorite false --rating 9`、MCP stdio `list_external_watches`、本地 UI 鉴权接口 `GET /api/external-watches` 均返回记录；热重载关闭 `agent.watchlog.enabled` 后 `watch add` 返回 `watchlog_disabled`（exit 3）而 `watch list` 仍 200；LAN `allow_watchlog` 闸门由 `TestLANWatchlogGate` 覆盖；TMDB 失败仍保存 `unmatched`（`TestWatchlogCreateSurvivesTMDBFailure`）、隔离（`TestWatchlogIsolatedFromLibrary`/`TestAgentWatchlogNotInTaste` 对应断言）、成人可见性（`TestAgentWatchlogAdultVisibility`）、AI Skill 文案（`TestBundledSkillCoversWatchlog`）。
- 未实测 / 未覆盖（如实记录）：
  - Flutter 观影记录页面与设置开关仅在 widget 测试中验证，未做真实桌面窗口人工点按/截图；`watch remove` CLI 本地冒烟在关闭写开关后执行返回 `watchlog_disabled`（符合门控），删除路径由 Go/Flutter 单测覆盖。
  - 真实 TMDB 网络补齐未实测（使用注入 resolver 的 daemon 单测）；「库内已有」徽标按 `tmdb_id` 匹配本地非私密条目，未按标题+年份模糊匹配。
  - `go test` 使用默认缓存/并行，`go build ./...` 与 `python/go` 相关验收均在 minis-lib Linux 沙箱执行；Windows 实机未验证。

## 2026-12-22 MCP 播放串流链接（分支 `feat/mcp-stream-links`，提交 `3da6f61..4ceea6c` + 文档收尾）

- 计划：`docs/superpowers/plans/2026-12-21-mcp-stream-links.md`；规格：`docs/superpowers/specs/2026-12-21-private-library-adult-mcp-stream-design.md`（§6、§11 第 9–13/16 条）。验收完整记录见 `.superpowers/sdd/2026-12-21-mcp-stream-links/task-7-report.md`（本机未跟踪）。
- 已完成（Task 1–6，提交 `3da6f61..4ceea6c`）：
  - 配置：`agent.stream.{enabled=false, public_base_url="", ttl_minutes=15 (1..120), bind_client_ip=false}`、`agent.lan.allow_stream=false`；`config.Validate` 校验 TTL 与 http(s) `public_base_url`；`Daemon.AgentStreamEnabled/AgentStreamConfig` 读实时配置。
  - Bridge v2：`pkg/source/bridge.go` `SignAgent/VerifyAgent`（payload 含 `purpose:"agent-stream"`、source_id、path、item_id、generation、可选 ip、subtitle、exp；与 v1 token 互相拒绝）；`ServeRange` 导出复用。
  - daemon：`IssueAgentStream`/`IssueAgentStreamLink`（私密与隐藏成人统一 `ErrNotFound`；本地文件与远程来源、sidecar 字幕、TTL、`bind_client_ip`、每进程随机 `streamGen`）、`ServeAgentStream`（GET/HEAD + 单 Range；非法/过期/吊销/IP 不符/路径越权统一 403 `forbidden`；错误不回显路径/来源；日志仅 item_id/status/bytes）、`RevokeAgentStreams`（generation 递增即全部失效）；基址由 UI `agentStreamBase` 解析（`public_base_url` → configured；LAN 请求 Host → lan；回环绑定地址 → local_only，支持 `[::1]`）。
  - HTTP/MCP：`POST /api/agent/stream`、`GET /api/agent/stream/{token}`（免 session，仅签名 token；LAN 上 GET/HEAD 免 LAN bearer）、`GET /api/agent/targets`、`POST /api/agent/play` `target=device`（不启动服务端播放、不动 `now_playing`、不要求 `agent.playback.enabled`；`source=emby` → 400 `bad_request`）；`POST /api/agent/stream-revoke` 仅本机路由（LAN 404）；LAN `allow_stream` 与 `allow_playback` 独立，`allow_stream=false` → 403 `stream_disabled`。
  - MCP/CLI：新增只读工具 `list_play_targets`（共 10 个工具）；`play_item` 增加 `target` enum `server|device`；`cmd/meowflix lib play --target device` 输出 StreamLink JSON，非法 target 退出码 1。
  - 设置页（Flutter）：AI 接入页「播放串流链接」分组（enabled、TTL 校验 1–120、public_base_url 校验、bind_client_ip、`local_only` 提示、吊销全部串流链接确认/本地化失败提示）；LAN 区块 `allow_stream` 开关；保存前补齐 `agent.stream` 4 字段并保留 `agent.lan` 既有字段。
- 验证（2026-12-22 Task 7 实测）：
  - `go build ./...` 通过；`go test -count=1 ./...` 31 个有测试的包全部 `ok`、0 FAIL（含 `internal/config`、`internal/daemon`、`internal/ui`、`internal/mcp`、`internal/agentclient`、`cmd/meowflix`、`pkg/source`）。
  - `cd app && flutter test --no-pub`：330 项全部通过（含 `test/agent_stream_settings_test.dart` 10 项）；`flutter analyze --no-pub`：No issues found。
  - §11 第 9–13 条逐条核对通过：Range 206/HEAD/全量 GET、过期 403、重新签发新 token、`list_play_targets` 随开关；可达基址三分支（configured/lan/local_only，含 `[::1]`）；LAN 双开关 5 个子用例（`allow_stream=false` → `stream_disabled`、`allow_playback`/`allow_stream` 独立）；`target=device` 不改 `now_playing`、不阻塞、`source=emby` → `bad_request`；吊销后旧链接立即 403。测试证据见 `task-7-report.md` §2。
  - 结构检查：默认 `agent.stream.enabled=false`、`agent.lan.allow_stream=false`；`/api/agent/stream/` 免 session 前缀仅 `cleanPath` 后带尾斜杠的 GET/HEAD 签名拉流（签发与吊销仍需会话，吊销仅本机）；响应体/错误/日志不含路径、来源凭据、token；`play_item target=device` 不触达服务端播放。
  - 隔离本机实例 CLI 冒烟（临时目录、独立端口 `127.0.0.1:18196`、`agent.playback.enabled=false`、`agent.stream.enabled=true`，36 字节测试 mp4，`scrape --no-match` 索引 id=1）：`meowflix lib play --source local --id 1 --target device` exit 0 返回 `target=device`、`reachable_from=local_only`、`direct_play=true`、`subtitles=[]` 的 StreamLink；随后 `now-playing` 为 `{"playing":false}`；`--target server` 返回 `playback_disabled`（exit 3，证明串流开关独立于播放开关）；`--source emby --target device` 返回 `bad_request`（exit 1）；curl Range `bytes=4-7` → 206 `Content-Range: bytes 4-7/36` body `EFGH`，HEAD → 200 `Content-Length: 36`，全量 GET 36 字节，篡改 token 403；daemon 日志仅 `item_id/status/bytes`。冒烟进程按精确 PID 停止并清理临时目录。
- 未实测 / 未覆盖（如实记录）：
  - 真实设备播放器（mpv/VLC/手机/电视）拉流播放、字幕轨与 seek 未实测（仅 curl Range/HEAD/GET + 单测）。
  - LAN 真实跨设备未实测：另一主机经 LAN 监听器签发（`reachable_from=lan`、Host 基址）、LAN bearer token、`allow_stream`/`allow_playback` 独立、`bind_client_ip` 真实来源 IP、TLS 场景仅 httptest/单测。
  - IPv6 UI 监听实机（`[::1]` 启动 daemon + 真实客户端拉流）未实测，仅单测 `TestStreamBaseUsesBoundLoopbackHost`。
  - mDNS / 服务发现未实现（不在本计划范围）。
  - 设置页真实 Windows 窗口人工交互/截图未做（仅 widget 测试 + `flutter analyze`）。
  - 真实远程来源（WebDAV/OpenList 等）拉流与 Range 未实测（假 source 单测覆盖）；15 分钟真实 TTL 到期未等待（短 TTL 单测覆盖）。
- 已知限制 / 观察：
  - `GET /api/agent/targets` 在 LAN 上返回有效权限（全局开关 AND `allow_*`）；`hints` 为英文固定文案，未配置 `public_base_url` 时多一条提示（条数不固定）。
  - CLI `--source emby --target device` 由服务端返回 400 `bad_request`（不在客户端提前拒绝）；`--target` 校验位于 `gateLocalCLI` 之后。
  - stream token 为 `<base64url(JSON payload)>.<HMAC>`，payload 含 `p` 路径字段（与既有 v1 bridge 编码及规格 §6 payload 定义一致）；响应体/错误/日志无明文路径，但拿到链接者可 base64url 解码看到路径；若后续要求不可读路径需改为服务端查表/不透明 ID。
  - Task 1–6 评审遗留 deferred minor 见 `.superpowers/sdd/2026-12-21-mcp-stream-links/progress.md`（`public_base_url_set` 未去尾斜杠、基址解析 ui/daemon 各一份、非规范路径/LAN targets 401 测试缺口、CLI 测试细节、`didUpdateWidget` 外部值不重校验基线）。
  - 分支尚未合并到 `main`；`feat/mcp-stream-links` 基于 `feat/adult-scraping` 的 `3da6f61`（本地 `main` 已合并 `feat/adult-scraping` 为 `1759831`），合并/PR 时注意顺序。

## 2026-12-22 成人内容刮削（分支 `feat/adult-scraping`，提交 `d67aaa2..77c0862` + 文档收尾）

- 计划：`docs/superpowers/plans/2026-12-21-adult-scraping.md`；规格：`docs/superpowers/specs/2026-12-21-private-library-adult-mcp-stream-design.md`（§5、§11 第 7/8 条）。验收记录见 `.superpowers/sdd/2026-12-21-adult-scraping/task-7-report.md`（本机未跟踪）。
- 已完成（Task 1–7）：
  - 配置与标记：`scrape.adult.{enabled=false, provider="", api_base, api_key, language="zh-CN", providers, sites, template, timeout_seconds=15 (1..60), concurrency=1 (1..4)}`；`agent.include_adult=false`；`scrape.roots[].adult` 与 `media_sources.adult` 新条目/扫描继承 `is_adult=1`，重命名/去重/手动清除规则保留人工标记；`POST /api/local/item/flags` 批量设置私密/成人。schema 沿用 v20 `items.is_adult` 与 `adult_meta` 表。
  - 番号与 NFO：`ParseAdultNumber` 覆盖标准番号/FC2-PPV/分隔符与常见发布装饰、避免普通标题误报；NFO 写入/读取成人字段（num/title/original_title/outline/actors/tags/studio/label/publisher/series/cover/fanart/trailer/source_url 等），普通条目不写成人字段。
  - 刮削器：`AdultScraper` 三种 provider——`metatube`（`/v1/movies/search?q=`、`/v1/movies/{provider}/{id}?lazy=false`、Bearer、providers 大小写不敏感过滤、5 分钟 TTL 详情缓存、超时、错误脱敏不泄露 api_key）；`tmdb`（`include_adult=true` 搜索/详情，空值回退 `scrape.tmdb.*`，非 tmdb provider 不继承 TMDB key）；`custom`（JSON 模板：请求方法/路径/查询参数/body/响应字段映射，含路径转义、文件模板回退、公开占位模板）。`api_key` 不进日志/错误详情。
  - 引擎与接口：成人条目只走成人分支（`scrape.adult.enabled=false` 时既不调用成人刮削器也不回退普通 TMDB；失败保留旧值/标记 failed；成人剧集不回退 TMDB 补集）；`daemon` 接线 `scrape.adult.*`、`roots[].adult`、来源 `adult`；`POST /api/local/adult-scrape`（`item_ids` 省略 = 全部成人条目）仅注册在回环会话路由，LAN 监听器 404；绝对图片 URL 支持本地代理与导出。
  - AI 可见性：`agent.include_adult=false` 时 `/api/agent/*`（search/candidates/overview counts+genres/history/taste/item/now_playing/play 等）全部排除成人条目，详情 404 `not_found`、播放 `not_playable`、now_playing 仅占位；打开后成人条目可见并带 `"adult":true`；私密锁始终优先（私密成人条目永不可见）；MCP 经 agentclient 调同一套 `/api/agent/*`，自动继承过滤。
  - Flutter 设置页：scrape 页「成人刮削」区块（默认隐藏，开启弹 18+ 确认，provider/api_base/api_key 密码输入/providers/language/sites/template/timeout/concurrency，关闭即时 PUT `enabled=false` 并保留其余配置）；agent 页 `include_adult` 开关；sources 页「成人内容库」勾选与 round-trip；中英文文案。
- 验证（2026-12-22 Task 7 实测）：
  - `go build ./...` 通过；`go test -count=1 ./...` 全量 30 个测试包 ok、0 FAIL（含 `pkg/scrape` 成人各 provider/NFO/番号/引擎、`internal/config`、`internal/daemon`、`internal/ui`、`internal/mcp`、`internal/agent` 等）。
  - `cd app && flutter analyze --no-pub`：No issues found；`flutter test --no-pub`：311 项全部通过（含 `test/adult_settings_test.dart`）。
  - 结构检查：`grep -rniE "javbus|javdb|jav321|fanza|mgstage|pornhub|xvideos|missav|dmm\.co|sehuatang" --include='*.go' --include='*.dart' --include='*.json' pkg internal app api cmd` 仅命中设置页输入占位提示 `FANZA, MGS` 与对应 widget 测试断言（为 provider 标识示例，非域名）；生产 Go/JSON 无任何真实站点域名或默认地址。计划文档示例已改为中性 `example-site`；规格文档保留的站点名仅作插件标识说明。
  - 默认值核对：`scrape.adult.enabled=false`、`agent.include_adult=false` 均由测试断言；手动刮削路由本机限定且有 LAN 404 测试。
- 未实测 / 未覆盖（如实记录）：
  - 真实 Metatube 服务联调（用户自建服务）、真实 TMDB key 拉取成人条目、真实 custom 元数据服务联调均未执行，全部以 httptest 模拟服务验证协议/字段/超时/缓存/脱敏。
  - Flutter 人工 GUI 截图与真实窗口交互未做（仅 widget 测试 + 静态分析）；设置页 18+ 确认与表单交互在测试中覆盖，未在真实 Windows 窗口人工点按。
  - 真实媒体库大批量扫描/成人 NFO 被第三方媒体服务器读取的兼容性未实测。
- 终审修复（final-fix 浪潮）：
  - 成人 provider（metatube / tmdb / custom 与手动刮削）沿用 `scrape.proxy`（system / http / socks5 / none；none 忽略环境代理）；daemon 的 `adultOptionsFromConfig` 透传 `scrape.proxy`，`AdultOptions.Proxy` 在未注入 HTTPClient 时生效。
  - 引擎新增成人连续错误熔断（阈值沿用 `maxConsecutiveErrors=2`）：仅传输/超时/5xx（含 429）计入，达到阈值后设置 warning「成人刮削连续请求失败，已跳过后续成人匹配并保留未处理条目」，后续成人条目不发请求且保留原状态；普通条目匹配不受影响，「无候选项」不触发熔断。
  - Flutter 入口补齐：设置页成人区块显示未刮削成人条目数（`GET /api/scrape/status` 新增 `adult_unscraped`）与「立即刮削成人条目」按钮（`POST /api/local/adult-scrape`，成功显示 processed/failed，403 `adult_scraper_disabled` 本地化提示，仅在 enabled 且配置合法时显示）；详情页新增「设为成人 / 取消成人」（`POST /api/local/item/flags`，403 `private_locked` 本地化提示），本地条目 JSON 新增 `adult` 字段，`MediaItem.isAdult` 解析并刷新 provider。
  - 配置校验：`scrape.adult.api_base` 校验前 TrimSpace、设置页保存前 trim；`enabled && provider=custom` 要求模板非空（可用 sites["template"] 回退），内联 JSON 校验 search.path / detail.path / detail.fields 基本结构，前端 `_validate` 同步提示。
  - 已知限制：CLI / FFI 入口仍不构造成人刮削器（成人条目只在 daemon 扫描与 `POST /api/local/adult-scrape` 中处理）；成人 provider 沿用 `scrape.proxy`。
- 交接说明：
  - **成人条目暂不同步 Trakt**：v1 既定取舍，`hiddenFromTrakt` 同时排除私密与成人条目，保持不变；后续如需同步再单独立项。
  - `GET /api/config`（仅本机已鉴权设置页）返回配置中的 `scrape.adult.api_key` 供表单回显，与现有 `scrape.tmdb.api_key`/`server.password` 规则一致；刮削器错误文本、超时与日志均将 api_key 替换为 `***`，手动刮削响应只返回 `{processed, failed}`，不包含密钥。
  - Task 1–6 评审遗留 deferred minor 见 `.superpowers/sdd/2026-12-21-adult-scraping/progress.md`（如 `roots[].adult` OR 合并无法通过库标记取消、`adult_meta` 孤立行到下次全量重扫清理、dedupeByTMDB 同 TMDB 新成人文件与手动清除边界、custom 模板文件读取错误丢弃、agent 可见性谓词重复等）。
  - 分支尚未合并到 `main`；`feat/adult-scraping` 基于 `feat/private-library`（后者亦未合并），合并顺序需先 private-library 再 adult-scraping 或一并 PR。

## 2026-12-21 私密媒体库（分支 `feat/private-library`，提交 `25fd34b..d448f58` + 文档收尾）

## 2026-12-21 私密媒体库（分支 `feat/private-library`，提交 `25fd34b..d448f58` + 文档收尾）

- 计划：`docs/superpowers/plans/2026-12-21-private-library.md`（本机未跟踪文件，保留不变）；规格：`docs/superpowers/specs/2026-12-21-private-library-adult-mcp-stream-design.md`（本分支已提交，§4.5 已按 Task 3 裁定修订）。
- 已完成（Task 1–7）：
  - schema v20：`items.is_private` / `is_adult`（`idx_items_flags`）等；`scrape.Visibility{IncludePrivate, IncludeAdult}`（零值两条都隐藏）经 `applyVisibility` 贯穿 `ListItems/Counts/GenreCounts/Continue/ContinuePage/Collections/ManualCollections/Certifications/搜索/随机`；`SetPrivate/SetAdult`（剧集级联分集）；`sync_store.go` 的 Trakt 映射查询显式 `is_private=0`。
  - 本机 UI：`/api/local/*` 统一 `h.vis(r) = {IncludePrivate: PrivateUnlocked(), IncludeAdult: true}`；锁定态私密详情/图片/媒体 404，播放/创建会话/删除/编辑/收藏/进度等写操作 403 `private_locked`；首页货架、类型、计数、续播、合集、播放列表均按 vis 过滤。
  - Agent/MCP：恒用 `Visibility{}` 且二次过滤，私密/成人条目详情 404 `not_found`、播放 `not_playable`，`now_playing` 对私密/成人只返回 `{playing:true, private:true}`，overview/history/taste/计数均排除；Trakt 同步/outbox/presence 跳过私密条目；NFO/海报导出跳过私密条目（不请求偏远图片、不写文件）；日志/进度标题经 `Item.DisplayTitle()` 显示 `[私密]`。
  - 配置与状态机：`private.{enabled=false, auto_lock_minutes=10 (0..1440), hide_when_locked=true（固定）}`；`internal/private` Argon2id（time=1, memory=64MB, threads=4, keyLen=32，16 字节盐）与 `private.auth`（Windows `CryptProtectData` DPAPI(CurrentUser) 加密，原子写 0600）；进程启动必为 locked；连续 5 次失败 30s 起指数退避上限 5 分钟；`Reset()` 仅解锁态允许。
  - 路由与 Hello：`/api/private/{status,unlock,lock,password,hello,reset}` 仅注册在本机回环 mux，不在 `agentRoutes`（LAN 监听器 404）；`unlock method=hello` 与 `hello enabled=true` 前必须经 `internal/winhello`（通过 SystemRoot 下 PowerShell 5.1 调 WinRT `UserConsentVerifier`）完成真实本机验证；解锁/上锁/改密通过 SSE `private` 事件广播。
  - 上锁触发：手动上锁、空闲超过 `auto_lock_minutes`（`Touch()` 只由本机已鉴权且非被动的 UI 请求续期，1s 播放进度心跳不续期）、锁屏/切用户（30s 轮询 `WTSQueryInformation(WTSInfoEx)` 的 `SessionState/SessionFlags`）、休眠唤醒（墙钟跳变）、配置关闭开关、修改密码；`auto_lock_minutes=0` 不自动锁。
  - 锁定不打断播放：已开始的会话、已开始的队列（含私密分集）、已签发 stream token 在 TTL 内继续服务；新的私密会话/流签发被拒为 `private_locked`；停止后需重新解锁。
  - Flutter：设置页「私密媒体库」面板（状态、启用、自动锁定分钟数校验、密码解锁/Windows Hello 按钮、立即上锁、仅解锁态重置、设置/修改密码）；`privateStatusProvider` 订阅 SSE `private` 事件与 403 `private_locked`，锁变化使首页/列表缓存失效；私密详情页在锁定或 404 时回到 `/home`；中英文文案与错误码本地化。
- 验证（2026-12-21 Task 8 实测，完整记录见 `.superpowers/sdd/2026-12-21-private-library/task-8-report.md`）：
  - `go build ./...` 通过；`go test ./...` 通过；`go test -count=1 ./...` 全量 31 个测试包 ok、0 FAIL（首次并行运行 `pkg/player/vlc` 测试链接因 Windows 系统资源不足临时失败，隔离后单独重跑全量通过）。
  - `cd app && flutter test --no-pub`：286 项全部通过（含 `test/private_settings_test.dart` 13 项）；`flutter analyze --no-pub`：No issues found。
  - 结构检查：`grep -rn "is_private" pkg/scrape internal` 共 15 处非测试命中，均为 schema/写入/`applyVisibility`/`sync_store.go` 显式过滤/`sourcePathPrivate` 流拒绝查询；`IncludePrivate: true` 仅 4 处：`ui/local.go:880`、`ui/local.go:982`（合集存在性/并发回退查询，响应仍按请求 vis 过滤）与 `pkg/scrape/visibility_test.go`、`internal/ui/private_visibility_test.go`（测试）；`daemon/private.go:235` 的 `localVisibility()` 以 `PrivateUnlocked()` 作为唯一放行依据。Agent 恒 `Visibility{}` 且二次过滤。
- 未实测 / 未覆盖（如实记录）：
  - **Windows Hello 真实交互弹窗未实测**：`CheckAvailabilityAsync` 本机返回 Available（Task 4 已验证）；`RequestVerificationAsync` 会弹系统 PIN/生物识别对话框，无人值守环境未人工点按；密码解锁路径由 Go 单测覆盖，真实 UI 手动点按未做。
  - **Windows 锁屏真实事件未实测**：采用 30s 轮询 `WTSInfoEx`（daemon 无窗口消息循环，非 `WM_WTSSESSION_CHANGE`/`WTSRegisterSessionNotification`），解析逻辑有表驱动单测与注入时钟测试；真实锁屏/切用户/休眠唤醒需人工复核，锁屏检测最多延迟一个轮询周期。
  - **无独立「私密媒体库」浏览入口与「设为私密」按钮/HTTP 标记接口**：`Store.SetPrivate/SetAdult` 已实现并有测试，但 `/api/local/*` 尚无标记写入口、前端无设为私密按钮（后续条目标记 UI）；当前私密标记需直接操作 DB/测试工具。
  - 成人刮削（§5）、MCP 串流链接（§6）、外部观影记录（§7）、影院模式（§8）不在本分支实现范围，其余四份计划文件与规格均未跟踪保留在原处。
  - 设置页截图/人工 GUI 交互检查未做（Task 7 仅 widget 测试 + 静态分析）；`hide_when_locked` 固定 true。
  - Task 1–7 审查遗留的 deferred minor 见 `.superpowers/sdd/2026-12-21-private-library/progress.md`（如播放列表改名/删除不隐藏仅私密播放列表、字幕偏好/跳过标记端点未加 `private_locked`、`Genres` 无 vis 参数等）。

## 2026-12-20 内置播放器 P2a（分支 `feat/builtin-player-p2`，基于 P1）

- [x] schema v18：`item_subtitle_prefs` / `series_subtitle_prefs` 表与 `pkg/scrape/subtitle_store.go`；`GET/PUT /api/local/item/{id}/subtitle-pref`、`GET/PUT /api/local/series/subtitle-pref`
- [x] 本地外挂字幕：`internal/daemon/subtitlescan.go` 识别同 basename `.srt/.ass/.ssa/.vtt/.sub`（语言/forced），UTF-8 BOM/UTF-16LE/BE/GB18030/Big5 检测并转 UTF-8 缓存到 `<config>/cache/subtitles/...`；会话 DTO 带 `series_key` 与 `external_subtitles`
- [x] Flutter：media_kit 字幕轨/外挂轨切换、`sub-delay`、字号/描边/颜色/位置/ASS 原始样式（libmpv 属性）、字幕偏好读写与跨集语言偏好；OSD 字幕按钮与 `S` 快捷键；字幕面板（关闭/内封/外挂/延迟/样式）
- [x] 验证：`go test ./pkg/scrape ./internal/ui ./internal/daemon`、`flutter analyze`、播放器相关 Flutter 测试（27 项）通过
- [ ] 待做：P2b 在线字幕（OpenSubtitles，用户自备 Key）与 P2 完整 GUI 冒烟；独立播放器窗口作为后续独立设计项已记录在规格 §10

## 2026-12-20 内置播放器 P1（分支 `feat/builtin-player-p1`，基于 P0）

- [x] daemon：`/api/playback/sessions/{id}/next|previous` 同 id 队列切换并结算旧条目（95% 已看/收尾 Trakt/CDN），`/skip` 手动跳过（无标记 409），`PlaybackSession` 增加 `chapters`（ffprobe）与 `audio_track`；队列耗尽返回 `{"done":true}`
- [x] Flutter：控制器完成时调用 `advance` 自动连播，上一集/下一集、手动跳过、章节跳转、音轨切换（media_kit `setAudioTrack` + 初始音轨序号）；OSD 增加对应按钮与章节/音轨面板，键盘 `A`、Shift+方向键 ±1s、`1–9` 跳转
- [x] 验证：`go build ./...`、`go vet -unsafeptr=false ./...`、`go test -count=1 ./...`、`flutter analyze`、`flutter test` 268 项全部通过
- [x] 本机 GUI 冒烟（2026-12-20，隔离 dev 实例 18197，`players.default=builtin`）：点击继续观看启动内置播放，确认内嵌视频+内嵌字幕渲染、OSD（标题/进度/上一集/±10s/暂停/下一集/章节/音轨/音量/全屏）、无外部 mpv 进程；暂停后 `now_playing.paused=true`；Esc 退出后 `now_playing=null`，SQLite `play_history` 保存位置 418.793/3448.96；未发现崩溃或 daemon 错误
- 下一步：PR #41 评审/合并；随后 P2（字幕全链路，schema v18）与「直接媒体来源与媒体库深度」（v19）计划

## 2026-12-20 内置播放器 P0（分支 `feat/builtin-player`）

- [x] 设计稿评审并补充 daemon 会话归属/API 约定：`docs/superpowers/specs/2026-12-19-builtin-player-subtitles-design.md`（§0）；实现计划 `docs/superpowers/plans/2026-12-20-builtin-player-p0.md`
- [x] Go：`/api/playback/sessions`（创建/查询/progress/stop）契约与处理器（`internal/ui/playback.go`）
- [x] Go：daemon 内置会话核心（`internal/daemon/builtin_session.go`）：复用 `prepareLocalItem`、`saveLocalProgress`、Trakt scrobble/presence、`pkg/skip.Tracker`；旧会话 410/stale、stop 幂等、`state=ended` 一次性结算；内置会话期间 `/api/local/playstate` 返回 409；`/api/status` 暴露 `player_default`
- [x] Flutter：`media_kit` 1.2.6 / `media_kit_video` 2.0.1 / `media_kit_libs_video` 1.0.7 接入；`core/player` 会话模型与 API；`LocalSource.play` 在 `players.default=builtin` 时走会话 API，失败回退外置播放器；设置页新增「内置播放器」选项
- [x] Flutter：顶层 `/player` 路由、`PlayerEngine`/`MediaKitPlayerEngine`、`BuiltinPlayerController`、`PlayerPage` 基础 OSD（播放/暂停、±10s/±5s、拖动、音量/静音、全屏、Esc、片头片尾自动跳过与提示、完成/错误结算）；`NowPlayingBar` 在内置会话时隐藏
- [x] 验证：
  - `go build ./...`、`go vet -unsafeptr=false ./...`、`GOOS=linux GOARCH=amd64 go build ./...`、`go test -count=1 ./...` 全部通过
  - `cd app && flutter analyze` 无问题；`flutter test` 259 项全部通过
  - `flutter build windows --debug --no-pub` 首次尝试 400s 超时（仅出现 media_kit CMake 警告，未报错）；**本机 GUI 冒烟（播真实电影/进度/退出/确认无外置 mpv）尚未执行**
- 下一步：本机 GUI 冒烟（`./scripts/dev.sh --ui`，`players.default=builtin` 播本地电影）；通过后按同一设计进入 P1 计划（队列/下一集/章节/音轨/片头片尾按钮）与 P2（字幕），随后再做「直接媒体来源与媒体库深度」（schema 顺延 v19）。

## 进度

- [x] PR #33 合入 `main`（`5a0ff15`，2026-12-15）：跳过片头片尾——`pkg/skip` 解析链（manual > chapters > external）、schema v13 `skip_markers`、IntroDB 按 IMDb 查询、投放与本地两条播放路径、设置页开关与详情页标记编辑
- [x] PR #34 合入 `main`（`bd0bc9b`，2026-12-15）：扫描本地先行 + 无代理快速失败 + `scrape.proxy` 代理设置 + 本地 NFO 复用（`nfo` 状态）
- [x] PR #35 合入 `main`（`f086ea5` / `a3a0159`，2026-12-16）：命名播放列表（`playlists` / `playlist_items`）、元数据编辑扩展（单集剧照、类型、演职员、评分、外部 ID）、卡片与详情操作（播放、从这里开始连播、标记已看、从继续观看移除、从媒体库移除）
- [x] PR #36 合入 `main`（`f3e8c02` / `b5baaf7` + `75b8f1b`，2026-12-17）：Emby 媒体库与本地功能对齐（genres、分页继续观看、可恢复筛选、首页 billboard 与货架/高分榜、切换来源自动刷新、自动命名服务器显示名更新）
- [x] CHANGELOG 补齐 PR #33–#36 记录并推到上游（`c56b69f`，2026-12-18）；本地 `main` 已快进到该提交
- [x] Trakt 双向同步（分支 `feat/trakt-two-way-sync`，任务 0–11 实现 + 任务 12 文档/回归 + 最终边界修复波次）
  - schema v17（`pkg/scrape/store.go`）：`play_history` 增加 `watched` / `watched_at`（迁移旧数据按 95% 阈值置已看并清进度；该 95% 迁移仅在 v16→v17 升级时执行一次，后续 Open 不重写同步写入的 `watched=0, position>=95%` 数据）；新增 `item_user_ratings`、`trakt_sync_meta`、`trakt_sync_items`（含 `base_watched_at`）、`trakt_outbox`、`trakt_conflicts`、`trakt_series_backfill`。
  - 最终边界修复（2026-12-19）：`last_activities` 读取 `paused_at`（兼容 `playback_at`）；新增 `POST /api/local/clear-progress` / `LocalClearProgress` 清进度保留已看（Flutter「移除继续观看」改走）；写入所有权改为 `enabled && first_sync_done=1`（确认前/取消/断开/重置恢复旧 scrobble 与直接已看推送）；PKCE 回调换账号清空同步状态；pending 冲突 superseded 与陈旧 resolve 拒绝；≥95% tick 幂等与 enqueue 失败不删 progress；补齐「标记并同步」触发同步；Flutter 已看+重看进度可续播；分页触顶报错不误删；网页同步表单未加载时禁用保存并提示重试。
  - 引擎 `internal/traktsync`：合并（`merge.go`）、增量同步/首次预览确认/冲突裁决（`engine.go`）、剧集补齐（`backfill.go`）、7 个 `trakt.sync.*` 设置（`settings.go`）；daemon 生命周期/调度/HTTP（`internal/daemon/traktsync.go`、`trakt_auth.go`、`internal/ui/trakt.go`）。
  - Trakt 客户端：PKCE 登录（`internal/trakt/auth_pkce.go`）、扩展 API（`api_ext.go`：last_activities / history / playback / ratings / DELETE playback）、`live_probe_test.go`（`-tags traktlive`，需真实 token）。
  - 登录两条腿：内置 Production Client ID（`TRAKT_CLIENT_ID` ldflags 注入；GitHub `release.yml` 与 `scripts/build.sh`/`dev.sh` 读取）+ 自定义 Client ID；Cloudflare Worker `deploy/cloudflare/trakt-oauth-worker.js` 处理 `https://auth.meowflix.easytidy.net/oauth/trakt/callback`（`node --test deploy/cloudflare/worker.test.mjs` 5 项通过）。
  - UI：Flutter Trakt 设置页同步/冲突/补齐与首次预览确认、个人评分编辑与详情展示；内置网页设置页同步区与个人评分。
  - 实时观看（Check-in，2026-12-19 追加）：双向同步确认后按 `trakt.sync.realtime_status`（默认 true）在播放时发送 `POST /checkin` 仅上报「正在观看」（无进度、不写 outbox/baseline），停止/切集/95% 时 `DELETE /checkin`；播放中进度 tick 仅写本地，停止时经 outbox 立即同步一次最终进度；Trakt 在删除 Check-in 时按 elapsed time 保存 paused playback 进度，daemon 用 echo 抑制在 Check-in 活跃及停止后的首轮成功同步前忽略该远端进度变化，并以本机最终进度覆盖或清理（<1%/95% 入队 clear），避免虚假冲突记录；设置页有开关与已看冲突说明，残留冲突按已看策略自动合并。分集 Check-in 请求体待真实账号探针确认。
  - 本地回归证据（2026-12-19，最终边界修复后）：`go build ./...`、`GOOS=linux GOARCH=amd64 go build ./...`、`go vet -unsafeptr=false ./...`、`go test -count=1 ./...` 全部通过；`flutter analyze` 无问题；`flutter test` 234 项全部通过；`node --check internal/ui/web/app.js internal/ui/web/i18n.js` 通过；`node --test deploy/cloudflare/worker.test.mjs` 5/5 通过；`node scripts/test-trakt-sync-web.mjs` 通过。
  - **真实 Trakt/Cloudflare 冒烟：已部分执行（2026-12-19 晚）**：Cloudflare Worker 已部署到 `auth.meowflix.easytidy.net`；本地版本注入 Development Client ID 后完成 PKCE 授权、首次同步、真实进度写入与 Check-in 联调，联调中发现并修复了 `progress_too_low`（<1%）、进度浮点舍入冲突、Check-in 删除时 Trakt 写入 elapsed playback 等问题（详见文末「2026-12-19 本轮：Trakt 真实联调…」）。Trakt Production 应用/Production Client ID 还未配置；完整冒烟清单中的双设备、ask 冲突、三种补齐、断开重连、关闭同步恢复实时 scrobble、429/退避、`live_probe` 等仍未逐项确认（见 HANDOFF）。
- [x] 当前 schema v17（`pkg/scrape/store.go`，分支 `feat/trakt-two-way-sync`），含 `item_user_ratings`、`trakt_sync_*` 系列表（见上）；`main` 仍为 v16，含 `skip_markers`、`playlists`、`playlist_items`、`hidden_items` 等表
- [x] 2026-12-19：四份接力文档同步到 HEAD（本轮）
- [x] 2026-12-19：mpv 连播结束判定修复提交（`70b61d5`）
- [x] 2026-12-19：顶部导航遵循 `nav.items` 入口开关与排序（`088d829`）；`nav.search` / `nav.genres` 仅作用于侧边栏
- [x] 2026-12-19：更新失败提示改为本地化友好文案（`ae208bf`）
- [x] 2026-12-19：Windows `meowflix.exe` 嵌入应用图标（`cmd/meowflix/rsrc_windows_{amd64,arm64}.syso`）
- [x] 2026-12-19：`meowflix lib` 重定向/管道输出保留调用方句柄（`cmd/meowflix/console_windows.go`）
- [x] 2026-12-19：关闭「开启 AI 功能」时本地 `meowflix lib` 返回 `skills_disabled` 并提示 AI 先向用户确认、告知开启路径；错误信息附 `/open-settings/agent` 直达链接，点击打开 Flutter 设置窗口的 AI 接入页（无桌面壳回退到网页 AI 页；远程 MCP 仍由局域网开关控制）
- [x] 跳过片头片尾核心实现（分支 `feat/skip-intro-outro`，3 个提交 `1bc0ac4` / `fd54401` / `86fa439`）
  - `pkg/scrape`：schema v13 新增 `skip_markers` 表，`SkipMarkers/SaveSkipMarker/DeleteSkipMarker`；`TMDB.ExternalIMDB` 走 `/external_ids` 解析 IMDb。
  - `pkg/skip`：目标键（`tmdb:` / `imdb:` / `item:`）、按字段合并与校验（`Validate` 丢弃负值/`start>=end`/超 runtime）、`Tracker`（锁存、自适应 `FastPoll`、`Manual`、`Active`、`Status`）、章节标题匹配（`intro/opening/片头`、`outro/ending/credits/片尾`，intro 优先）、`IntroDBClient`（`GET /segments?imdb_id=...`，剧集附 `season/episode`，电影附 `is_movie=true`，5s 超时）、Provider 链（`manual > chapters > external`，chapters 缓存、external 7 天 TTL 负缓存、失败不缓存）。
  - `internal/ffprobe`：从 `internal/ui/ffprobe.go` 抽出共享 ffprobe 查找/自动下载与 `ProbeChapters`；`internal/ui` 保留薄包装。
  - 配置：`playback.skip`（`auto_intro`/`auto_outro`/`external_lookup` 缺省 true，指针经 `Config.Default()` 填成 true 以便设置页正确显示；`external_url` 校验 http(s)），示例配置已补注释。
  - 播放路径：`pkg/playback.Controller` 通过可选 `SkipResolver` 在每项开始前解析标记、`reportUntilExit` 自适应 1s/5s 轮询并自动 seek/提示；`Controller.Skip(kind)` 手动跳过；`NowPlaying.Skip` 带 `skip` 字段。`App.PlayLocalWithOptions` 同样接入，`App.LocalSkip` / `App.SkipActive` 支持本地与投屏手动跳过，`now_playing` 带 `skip`。
  - 守护进程：`internal/daemon/skip.go` 组装 Provider 链、构造本地目标（无 TMDB 退回 `item:<lib>:<key>`，series 走 item key）、`SkipMarkers/SaveSkipMarkers/LocalSkip`；`startApp` 注入 `daemonSkipResolver`。
  - HTTP API：`GET /api/skip/markers?item_id=|target=`、`PUT /api/skip/markers`（缺省保留、`null` 清除）、`POST /api/local/skip`；`Backend` 接口与 `fakeBackend` 已补齐。
  - 界面：Flutter `NowPlaying.skip` 模型 + now-playing 条「跳过片头/片尾」按钮 + 设置→播放三开关 + 详情页「编辑片头片尾」弹窗（电影按钮 + 每集剪刀图标，支持 `mm:ss`/秒）；WebView 设置加同样字段、nowbar 加跳过按钮；Go/Web/Flutter 中英文案同步。
  - 测试证据：
    - `go vet -unsafeptr=false ./...` 通过
    - `go test -count=1 ./...` 全部通过（含新增 `pkg/skip`、`pkg/scrape`、`pkg/playback`、`internal/app`、`internal/daemon`、`internal/ui`、`internal/config`、`internal/ffprobe` 用例）
    - `GOOS=linux GOARCH=amd64 go build ./...` 通过；`go test -c -o /dev/null ./internal/install`、`./internal/ffprobe` 交叉编译通过
    - `app/`：`flutter analyze` 无问题；`flutter test` 187 项全部通过；`node --check` 校验改动的 Web JS
- [x] PR #32 合入 `main`（`6703e1e`）：dev 配置启用本地刮削库、Windows 二进制改为 GUI 子系统
- [x] 项目接力文档建立并推送：`PROJECT.md`、`HANDOFF.md`、`STATE.md`、`DECISIONS.md`
- [x] PR #31 合入 `main`（`7688819`）：开发版实例隔离 + 安装名从 MeowFlixEmby 改为 MeowFlix + 首次运行默认配置 + 首次配置模板修正
- [x] 「跳过片头 / 片尾」设计文档落盘：`docs/superpowers/specs/2026-12-15-skip-intro-outro-design.md`

## 下一步

0. **v1.9.1.20261224 发版前验收与发布**：
   - 按 `meowflix-release-checklist.md` 与 `dist/release-acceptance/acceptance-record.md` 完成 P0/P1 人工复测（自动置信度 < 90% 项已汇总在 STATE 2026-12-24 小节）；P2 项确认写入 Release Notes。
   - 复核本轮发版前改动（CHANGELOG / Release Notes / README / STATE / Issue 模板）并提交到 main。
   - 推 `v1.9.1.20261224` tag → CI 构建与 `SHA256SUMS.txt` → 核对产物 → 发布 GitHub Release（附件、截图、已知限制、SmartScreen/校验说明）→ 一周观察 issue。
   - 发版前拍板：stream token 路径可见是否接受（或写入已知限制/排期改不透明 ID）。
1. **vNext 设计评审**：`docs/superpowers/specs/2026-12-19-builtin-player-subtitles-design.md` 与 `docs/superpowers/specs/2026-12-19-media-sources-library-depth-design.md` 待评审后分阶段实现。
2. 发版后再评估：在线字幕、跳过片头增强、远程影院片段时长探测、stream token 不透明 ID。
3. 投屏条目的 ProviderIDs 若只有单集 IMDb（非剧集 IMDb），external 查询可能查不到；可后续用本地库按路径/标题关联，或补充 series IMDb 获取。
4. Trakt 双向同步剩余项：Production 应用 Client ID 配置与 `HANDOFF.md` 中剩余真实冒烟。

## 悬而未决 / 待验证

### Trakt 双向同步（2026-12-19）

- **真实 Trakt/Cloudflare 冒烟部分执行**：Worker 已部署、Development Client ID 下 PKCE 授权/首次同步/进度/Check-in 已联调（发现问题已修）；**Production 应用/Client ID、双设备、ask 冲突、三种补齐、断开重连、关闭同步恢复 scrobble、429 退避、token refresh 与 live_probe 仍未逐项验证**。未验证项不得写成已确认。
- 已知限制 / 设计取舍（按实现事实）：
  - 双向同步确认后旧的实时 scrobble 停用（确认前/关闭/账号重置恢复旧行为）；`trakt.sync.realtime_status=true`（默认）时改为 Trakt Check-in 上报「正在观看」，停止/95% 取消并用 `POST /scrobble/pause` 经 outbox 推送最终进度（停止时立即同步一次，仍遵守 <1% 下限与退避）。Trakt 删除 Check-in 会按 elapsed time 写入 paused playback 进度，daemon 用 echo 抑制在 Check-in 活跃期间及停止后的首轮成功同步前忽略该远端进度；确认前/关闭同步时仍恢复旧实时 scrobble。
  - Emby 投屏观看状态仍交给服务器端 Trakt 插件，不在双向同步范围内；未匹配 TMDB 的本地条目不参与同步，只在状态中计数/提示。
  - watchlist / collection / lists / 评论、多次观看计数与完整历史明细不在 v1；剧集级/整剧级远端历史会展开为本地已知集（排除 S00）。
  - 本地补齐的「仅本地标记」集（`local_only_watched`）不会被远端 absence 清除；本地手动取消已看后标记清除。整剧标记已看不触发补齐检测（仅单集/播放路径触发，见任务 8 报告）。
  - Web 内置设置页只提供同步设置、状态、立即同步与首次确认；冲突逐条裁决与剧集补齐操作在 Flutter 设置页提供（Web 仅显示计数）。Flutter 冲突值显示为百分比/已看/未看/数字，实体名直接显示 `movie:<tmdb>` / `episode:...` 键。
  - 内置网页媒体库（`internal/ui/web/library-core.js`、`library-detail.js`）对「已看 + 重看进度」仅显示已看标记、隐藏进度条（既有前端逻辑，未在本次范围）；个人评分仅在详情页与元数据编辑弹窗展示，卡片未显示。
  - `internal/trakt/live_probe_test.go` 写探针会打印响应摘要/可能含账号数据，仅在一次性测试账号上运行。
  - 若干审查遗留 minor 记录在 SDD `progress.md`（如 `TraktSaveSettings` 空 `client_id` 语义变化旧客户端需知、解析失败静默回退默认设置、部分大文件可拆分等）。

### 其它既有待验证

- IntroDB 公开读取仅接受 `imdb_id`（OpenAPI 见 `https://api.introdb.app/openapi.json`）；本地无 IMDb 时用 TMDB `/external_ids` 现查，需用户配置 TMDB API Key，且受 TMDB 限流影响（无缓存到目标本身，随 external 7 天 TTL 缓存结果）。
- 投屏条目 ProviderIds 可能缺失或只带单集 IMDb：v1 接受，查不到则回退 manual/chapters。
- 投屏路径解析标记在播放器启动前同步执行（上限 10s 上下文；外部客户端 5s 超时），网络很差时首个画面可能延迟；如体验不好可改为后台解析动态挂载 Tracker。
- Flutter 设置页的 `playback.skip` 缺省值依赖 `Config.Default()` 把指针填为 true；若未来改回 nil 需同步改 Web `!!val` 与 Flutter `_skipOpt` 的默认处理。
- 本机 `go test ./internal/daemon` 的 `coreEqual` 已显式比较 SkipConfig 的布尔有效值与 URL（指针不能进 `%+v` 比较）。

- 播放列表按顺序本地连播、卡片「从这里开始连播」在真实播放器下的表现尚未实测。
- Emby 的 genres、分页继续观看与可恢复筛选依赖服务器版本，只读验证覆盖不到写操作（收藏/已看/移除）。
- 仓库残留三个 `.cindy-worktrees` 工作树（cheerful-hertz / inspiring-torvalds / trusty-fermi），对应分支均已合入上游，可清理。
## 踩到的坑

- Linux CI 会测试非 Windows 构建标签文件；本地 Windows 开发容易漏改 `install_other.go`（PR #31 曾因此失败）。新增 `internal/ffprobe` 的 `ffprobe_windows.go`/`ffprobe_other.go` 也要保持同签名。
- 上游 `origin` 只有 `main`；PR 来自 fork，更新 PR 需推到 fork 的分支（`git push forkold <branch>`）。
- 仓库里 `pkg/mediaserver/emby/browse.go`、`pkg/mediaserver/library.go`、`pkg/scrape/engine_test.go`、`pkg/scrape/store_test.go` 在当前 gofmt 下本就有格式差异，提交前只格式化自己改的文件，避免无关 churn。
- WebView 设置页 bool 字段用 `!!val`，所以新增 `*bool` 配置必须在 `Config.Default()` 里填成 true 指针，否则首次保存会被写成 false。
- 接力文档 `STATE.md` 里的「本机无 gh CLI / WSL」已过时：本机现在有 `gh` CLI（SaboZhang 账号）与可用 Flutter 3.50.2 / Node。

- `git fetch` 一次带多个 refspec 时，只要有一个 ref 不存在，整条命令就中止且不更新任何远程跟踪引用；判断远端状态前先确认 fetch 没有报错（本轮曾因此误判 CHANGELOG 提交不存在）。
## 2026-12-15 本轮：扫描体验 / 代理 / NFO 复用（已合并 upstream/main 5a0ff15）

- [x] 扫描本地先行：沿用上游 `UpsertItems` 立即发布本地解析结果；匹配阶段保持上游 4 worker 并发与批写入
- [x] 无代理快速失败：TMDB 网络错误最多 2 次尝试、12s 超时；连续 2 个条目错误中止后续匹配并保留本地索引；命中完美分提前结束标题变体搜索；中止时跳过导出与远程回填
- [x] 代理设置：新增 `pkg/scrape/proxy.go` 与平台系统代理实现（Windows 注册表 / macOS scutil / 其他回退环境变量）；模式 `system|none|http|socks5`；接入 TMDB、导出、UI 图片代理、CLI `-proxy-mode/-proxy-url`、FFI、Web 设置页、Flutter 设置页（`ScrapeSettings.proxy_mode/proxy_url`）
- [x] 本地 NFO 复用：新增 `pkg/scrape/nfo.go`、`MatchNFO="nfo"` 状态、`scrape.reuse_nfo` 默认 true；NFO 命中跳过 TMDB/导出覆写，手工匹配优先；Web/Flutter 增加筛选与开关；旧客户端 PUT 省略新字段时 UI 层保留原值
- [x] 合并 upstream/main 并解决冲突（engine/model/scan/tmdb/config/daemon/i18n/ffi/cli/app.js 及上游新增 relay 文档），保留上游的跳过片头片尾、并发扫描匹配、重复合并、upsert 等全部能力
- 测试证据：
  - `go build ./...` 通过
  - `go test -count=1 ./...` 全部通过（含 `pkg/scrape` 新增 NFO/代理/快速失败用例）
  - `cd app && flutter analyze`：`No issues found!`
  - `cd app && flutter test`：189 项全部通过
  - `node --check internal/ui/web/app.js internal/ui/web/i18n.js` 通过

## 2026-12-19 本轮：文档同步 + 本机真实环境冒烟

- 文档同步：`STATE.md` / `HANDOFF.md` / `PROJECT.md` / `DECISIONS.md` 已同步到 `c56b69f`（PR #33–#36 之后）。
- 基线：`go build ./...`、`go vet -unsafeptr=false ./...`、`go test -count=1 ./...` 全绿；`flutter analyze` 无问题，`flutter test` 204 项通过。
- 冒烟环境：临时沙箱目录 + 独立配置 + 开发身份（`MEOWFLIX_DEV=1`，端口 18197），不触碰真实媒体库；Emby 用 `meowflix.local.yaml` 里的测试服只读访问。
- 通过项：
  - 扫描与 NFO 复用：电影/剧集命中本地 NFO（状态 `nfo`，标题/简介/评分/时长/类型来自 NFO），无 NFO 条目保持 `unmatched`；刮削设置读写持久化（`proxy_mode` system→none、`reuse_nfo` 保持）。
  - 跳过片头片尾：章节自动解析（Intro 5–15s、Outro 55–65s，来源 `chapters`）；mpv 实播自动跳过（4.7s→15s、53.8s→69.5s）；手动标记覆盖章节（来源 `manual`）；手动「跳过片尾」按钮生效（→19.9s）；`Seek` 生效。
  - 播放列表：创建 / 加入 / 排序 / 改名 / 移除条目 / 删除全部正常；非法顺序（重复 ID、外来 ID）返回 400。
  - 元数据编辑：标题、年份、评分、类型、简介、演职员写入后回读一致。
  - 卡片动作：收藏、标记已看、取消已看（继续观看清空）、从媒体库移除后重新扫描保持隐藏。
  - 继续观看：播放 12 秒后条目出现在继续观看（total=1），本地首页货架为 `continue`。
  - Emby 只读：首页（6 货架 / 10 featured / 42 类型）、genres（42）、继续观看分页（total 21）、条目列表（total 3346，分页、type=Movie 474 / Series 45、类型筛选「爱情」16、年份区间 634、评分≥8 862、收藏 0、排序生效）、条目详情、剧集列表（50 集）。
  - 更新检查：`POST /api/update/check` 返回 200，latest `v1.7.0.20261213`，开发版按预期拒绝自动更新。
- 未通过 / 待处理：
  - 播放列表顺序连播在本机不推进（daemon 只等播放器进程退出，而本机 mpv 便携配置 `idle=yes` 让 mpv 片尾不退出）——同日已修复并复验通过，见文末「2026-12-19 连播结束判定修复」。
  - `GET /api/library/persons` 无搜索与搜索「斯」都返回 0 条，未能验证有数据场景。
- 环境备注：沙箱目录 `%TEMP%\meowflix-smoke` 因安全策略不允许删除工作区外目录而保留；守护进程已停止，无残留 mpv 进程。
## 2026-12-19 连播结束判定修复

- 现象：播放列表顺序连播不推进、`now_playing` 停在最后一条；本机 mpv 便携配置 `idle=yes`（`E:\Program Files (x86)\mpv_config-2026.04.14\portable_config\mpv.conf`）让 mpv 片尾不退出，而 daemon 只等播放器进程退出。
- 修复（`pkg/player/mpv`，已提交 `70b61d5`）：
  - 启动参数加 `--idle=no`，覆盖用户配置。
  - 把 mpv 的 `end-file` 事件当作播放结束：`Wait()` 现在等「进程退出」或「最后一条结束」；只对最后一条（`playlist_entry_id >= lastEntry`）判定结束，避免打断 mpv 原生播放列表。
  - 判定结束后主动发 `quit`（独立 goroutine，不阻塞 IPC 读循环），避免 IPC 客户端保持连接时留下孤儿窗口。
- 测试（先写失败测试再实现）：`TestStartArgsDisablesIdle`、`TestEndFileEndsWait`、`TestEndFileOfEarlierEntryKeepsPlaying`、`TestEndFileQuitsPlayer`；`go vet -unsafeptr=false ./...` 与 `go test -count=1 ./...` 全绿。
- 真机复验（真实 mpv，保留 `idle=yes` 配置）：单条播完 `playing` 变 false 且无残留 mpv 进程；播放列表「第一集 → Smoke Movie」约 36 秒自动推进到下一条；停止后无孤儿进程。
- 备注：沙箱目录 `%TEMP%\meowflix-smoke` 仍在（安全策略不允许删除工作区外目录）。
## 2026-12-19 顶部导航开关修复

- 现象：默认顶部导航布局下，设置 → 导航的入口开关、拖拽排序保存后顶栏不变；搜索框开关也看似无效果。
- 根因：`TopNav` 直接渲染固定 `navItems(ref)`，只读 `nav.items` / `nav.search` 的是侧边栏；顶栏完全忽略 `status.railEntries`。
- 修复（`088d829`）：
  - `arrangedNavItems()` 按 `nav.items` 过滤关闭项并应用顺序（首页固定首位，未列出的入口按默认顺序追加），顶栏与侧边栏共用同一套规则。
  - 规则确认（2026-12-19）：`nav.items` 的入口开关与排序对顶部导航和侧边栏都生效；`nav.search` / `nav.genres`（侧边栏元素）只作用于侧边栏，顶栏搜索图标保持不变。
- 测试证据：`flutter analyze` 无问题；`flutter test` 206 项全部通过（新增顶栏开关/排序、`navSearch` 不影响顶栏两条用例）；`go build ./...`、`go vet -unsafeptr=false ./...`、`go test -count=1 ./...` 全绿。
- 冒烟环境：`%TEMP%\meowflix-smoke` 已切 `ui.shell: flutter` 并部署新构建的 `ui-dev/meowflix_ui.exe`（daemon 端口 18197，Flutter 窗口已打开）。

## 2026-12-19 本轮：Trakt 真实联调 / UI 与媒体库修复 / vNext 设计

### 已完成并提交（分支 `feat/trakt-two-way-sync`）

- Trakt 真实联调与 Cloudflare：
  - Cloudflare Worker 部署到 `auth.meowflix.easytidy.net`（custom domain，`wrangler.toml` 入库；失败页/成功页已美化，Worker 测试 6 项通过）；最新 Worker 版本 `aa237c02-e6f7-4480-90be-7ca3dfac74cd`。
  - 开发版本地构建通过 `TRAKT_CLIENT_ID` 注入 Development Client ID（不写入仓库）完成 PKCE 授权；遇到的 `invalid_grant: this user is not allowed to sign in to this client` 是 Trakt Development 应用允许名单限制，不是代码/Worker 问题。
  - 真实账号联调发现：`/scrobble/pause` 对 <1% 返回 `422 progress_too_low`；Trakt Check-in 删除时会按 elapsed time 保存 paused playback；本地/远端进度舍入会制造伪冲突；均已修复（`0e760b8`、`36887b3`、`72b3b3f`、`168690b`）。
  - Check-in 实时观看：`POST /checkin`/`DELETE /checkin`、409 不干扰其他设备、播放中进度只写本地、停止经 outbox 立即同步一次、95%/停止取消、重看完成清远端进度（同时修复此前最终审查 parked 的 rewatch 回归）、echo 抑制。
  - 授权结果页（本地 daemon `/oauth/trakt/callback`）美化为卡片样式并补 CSP；`trakt.sync.realtime_status` 设置（Flutter/Web）默认开启。
- 本地库/UI 修复：
  - 扫描完成页面自动刷新（`73814a9`：grid/detail/search/home 按 library revision 失效；详情/总数自动释放）。
  - NFO 复用条目缺失海报/背景图：新增 `BackfillArtwork`（只填空字段），扫描与启动执行并发布 library 事件；开发库补齐 32 项，20 部 NFO 剧集海报全部补齐（`7637ab1`）。
  - 首页货架与设置页一致：配置接口解析旧 `genre_shelves/genre_rows` 为显式 shelves；首页与 `/api/local/shelves` 共用构建逻辑与去重计数；设置页显示货架总数，首页合集单位改「个」（`d374a7f`）。
  - 类型中英文统一：`Action/动作`、`Adventure/冒险` 等 TMDB 类型按配置语言规范化并迁移旧数据（不改 `updated_at`），货架/配置类型名同步规范化（`accb358`）。
  - 横向货架滚轮：普通纵向滚轮只滚页面，`Shift+滚轮` 横滚货架并独占，触控板横向滚动保持原生（`0e66f93`）。
  - 详情页交互：剧集行右侧播放图标改为真实 `LumenIconButton`（tooltip 播放/继续观看）；行主体点击进入单集详情页，播放按钮独立播放（`0fed36d`、`dd6ddca`）；单集详情新增「更多来自 第N季」横向卡片列（箭头、Shift+滚轮、点击进详情、hover 播放），剧集列表缩略图 hover 增加播放按钮（`6c55ad8`）。
- vNext 设计稿（待评审，未实现）：
  - `docs/superpowers/specs/2026-12-19-builtin-player-subtitles-design.md`
  - `docs/superpowers/specs/2026-12-19-media-sources-library-depth-design.md`（含 OpenList 深度集成、rclone/SMB/WebDAV、授权分层、`.strm` 支持）
  - 设计稿最新提交：`754853a`；分支 HEAD 含全部 UI 修复与设计稿（进度/交接文档随后提交）。

### 验证证据（本轮最新）

- `go test -count=1 ./...` 全部通过（2026-12-19，含 genre/checkin/track 回归）。
- `flutter analyze` 无问题；`flutter test` 244 项全部通过。
- `node --test deploy/cloudflare/worker.test.mjs` 6/6 通过；`node --check internal/ui/web/app.js internal/ui/web/i18n.js` 通过；`node scripts/test-trakt-sync-web.mjs` 通过。
- 开发实例 `dist/local`：daemon 与 Flutter UI 已用当前分支构建并部署（含 `TRAKT_CLIENT_ID` 开发 ID）；本轮 UI/同步修复已在开发版验证/复现。

### 仍待处理

- Trakt 完整真实冒烟（见「悬而未决」）；Production Client ID 注入与 release；分支合并/发版。
- vNext 两份设计稿待用户评审；评审通过后按计划实现。
- 设计稿相关背景结论：网盘匹配/挂载采用「OpenList 为主 + rclone 可选 + SMB/WebDAV 原生」，不代办网盘 OAuth、不做中央 token 代理；`.strm` 与直接来源同批支持。
- 已知未清理：旧开发测试产生的 Trakt 冲突历史已从开发库删掉；`dist/local` 里旧 exe 备份若干；`.superpowers/sdd` 账本为本机未跟踪目录。
