---
name: meowflix-cli
description: 用 meowflix 命令行查询并控制 MeowFlix 本地媒体库与播放，以及记录/查询观影记录。当用户要求「找部片 / 推荐一部 / 我收藏里有什么 / 播一下某某 / 暂停 / 继续 / 跳到 2 分钟 / 现在在放什么 / 我在影院或平台看了某片 / 帮我记一下看过的片子」，或需要诊断 daemon_not_running、skills_disabled、playback_disabled、playback_busy、nothing_playing、not_playable、watchlog_disabled 时使用。命令一律是 meowflix lib <子命令>。
version: "1.0.0"
license: MIT
metadata:
  hermes:
    tags: [meowflix, cli, media, playback, mcp]
---

# 用 meowflix 命令行操作 MeowFlix

## 概述

`meowflix` 面向 AI 的命令组只有 **`meowflix lib <子命令>`**。它不启动守护进程，只跟正在运行的
MeowFlix 通信；输出默认是精简 JSON，`--table` 才是表格。

**核心原则：先 `overview` 探活，再从结果里取 id，最后才动播放。** 不要猜 id，不要自己改配置。

## 0. 本机位置与探活

安装本技能时，MeowFlix 把**自己这一份程序的实际位置**写在了下面（不一定是默认安装目录）：

```text
{{EXE}}
```

先按这个完整路径探活：

```powershell
# Windows PowerShell（& 是调用运算符，路径带空格也必须加）
& "{{EXE}}" lib overview
```

```bash
# macOS / Linux
"{{EXE}}" lib overview
```

- 退出码 0 → 一切正常，读 `playback_control` 判断能否控制播放。
- 退出码 2 / `daemon_not_running` → MeowFlix 没在运行。**请用户先打开 MeowFlix**，不要自己起进程。
- 退出码 3 / `skills_disabled` → 设置里的「开启 AI 功能」未开启：**先向用户确认是否开启**，并把错误信息里的设置链接作为可点击的 Markdown 链接发给用户（如 `[打开 MeowFlix AI 设置](链接)`），同时说明路径：MeowFlix → 设置 → AI 接入 → 连接 AI 助手（Agent Skills）→ 打开「开启 AI 功能」→ 确认开启 → 保存；用户同意并在设置里开启前不要重试，也不要绕过。
- **路径不存在、命令找不到、无法执行** → 不要自己猜路径，也不要全盘搜索目录。直接问用户确认安装位置：
  「MeowFlix 装在哪里？请给我 meowflix（Windows 上是 meowflix.exe）的完整路径」。
  拿到用户确认的路径后，用它替换本文里的路径再执行；用户改过安装位置时，把新路径记在这一节。
- 如果用户已经把 meowflix 加进 PATH（或设置了指向它的环境变量），也可以直接用 `meowflix lib ...`。
- 提示找不到配置文件时才加 `--config <绝对路径>`；否则 CLI 会自己找安装目录或当前目录的 `meowflix.yaml`。
  同样不要猜配置路径，问用户。
- Windows 上 CLI 是 GUI 子系统：务必在 `cmd` / PowerShell 里执行。Git Bash / mintty 下会得到空输出但退出码 0。

## 1. 命令表

全局参数：`--config <path>`、`--table`、`--remote <url> --token <tok>`（局域网，见 §5）。

| 命令 | 关键参数 | 用途 |
|---|---|---|
| `lib overview` | — | 探活、各来源状态、条目数、`playback_control` |
| `lib search <词...>` | `--person`（查询当人名）、`--source`、`--kind`、`--genre`、`--year-from`、`--year-to`、`--rating-min`、`--runtime-max`、`--watched`、`--sort`、`--dir`、`--limit`、`--offset` | 按片名/人名搜索 |
| `lib candidates` | 同上（`--watched` 默认 `unwatched`） | 推荐候选 |
| `lib taste` | `--source`、`--fresh` | 口味画像 |
| `lib history` | `--page`、`--limit`、`--fresh` | 观看历史 |
| `lib item` | `--id <id> --source local\|emby` | 单条详情 |
| `lib now-playing` | — | 当前播放快照 |
| `lib play` | `--id <id> --source local\|emby` `[--target server\|device]` `[--from-start]` `[--replace]` | 起播；`--target device` 只支持本地条目并返回串流链接 JSON，不改变服务端播放状态 |
| `lib control` | `pause` / `resume` / `play-pause` / `stop` / `seek --position <秒>` | 控制播放 |
| `lib watch` | `list` / `add` / `update` / `remove`；`--title`、`--year`、`--kind`、`--tmdb-id`、`--watched-at`、`--venue`、`--venue-kind`、`--rating`、`--favorite`、`--note`、`--is-adult`、`--force`、`--id`、`--query`、`--from`、`--to`、`--limit`、`--offset` | 观影记录（外部已看收藏）增删改查 |

取值：`--source` 取 `local|emby|all`（`play`/`item` 只接受 `local|emby`）；`--kind` 取 `movie|series|any`；
`--sort` 取 `title|year|rating|added|runtime`；`--dir` 取 `asc|desc`；`--limit` 1–50（默认 20）；
`--offset` ≥ 0；`--watched` 取 `unwatched|watched|all`；`--target` 取 `server|device`（默认 `server`）。

MCP 工具 `list_play_targets` 返回当前可用的播放目标（`server` 是否可用、`device` 是否可用、`public_base_url`
是否已配置）；`play_item` 同样支持 `target: "device"`，返回给目标设备打开的直连串流链接（含 `stream_url`、
`subtitles`、`expires_at`、`reachable_from`）。

`--limit` 按来源分别生效：`--source all` 时最多返回 `2 × limit` 条，`total` 是合并后的命中总数。
`--genre` 用各来源自己的叫法（本地库多为中文如「科幻」，Emby 可能英文），不确定就先看 `overview` 的 `genres`。

## 2. 典型工作流

```bash
B="{{EXE}}"

# 找未看的高分科幻片
"$B" lib candidates --kind movie --genre 科幻 --rating-min 8 --limit 5
# 取返回 items[] 里的 source 与 id，再起播（用户没说要覆盖正在播的，就别加 --replace）
"$B" lib play --id 14059 --source local
# 确认在播
"$B" lib now-playing
# 暂停、跳到第 2 分钟
"$B" lib control pause
"$B" lib control seek --position 120
```

Windows PowerShell 把 `"$B"` 换成 `& "$B"`，赋值写成 `$B = '{{EXE}}'`。

## 3. 输出与解析

列表统一形如：

```json
{"items":[{"source":"local","id":"14059","kind":"movie","title":"…","year":2014,
           "rating":8.5,"runtime":169,"genres":["科幻"],"watched":false}],
 "total":12,"limit":5,"offset":0,
 "sources":{"local":{"ok":true},"emby":{"ok":false,"code":"emby_not_connected"}}}
```

- `sources.<name>.ok=false` 只代表该来源没答上，其它来源的结果仍有效。
- `truncated: true` 表示被截断，用 `--offset` 翻页。
- 响应不含文件路径、图片 URL、凭据与 token。

## 4. 退出码与处理

stderr 是单行 JSON：`{"code":"…","error":"…"}`。

| 退出码 | code | 该做什么 |
|---|---|---|
| 0 | — | 成功 |
| 1 | `bad_request` | 参数拼错（如把 `--rating-min` 写成 `--min-rating`）；按 §1 修正 |
| 1 | `not_playable` | id 不存在/不是视频/无可播文件；重新取 id |
| 2 | `daemon_not_running` | 让用户启动 MeowFlix |
| 3 | `playback_disabled` | 用户在设置里没开「允许 AI 控制播放」；提示去开，别绕过 |
| 3 | `player_not_configured` | 服务端播放需要外部本地播放器（内置播放器只能在桌面界面点播，MCP/CLI 用不了）。提示用户在 MeowFlix → 设置 → 播放 → 播放器路径 配置 mpv/VLC 等可执行文件后重试；也可以改用 `target=device` 获取串流链接让设备播放，别绕过 |
| 3 | `stream_disabled` | 串流链接未开启（或局域网未开 `allow_stream`）：提示用户在 MeowFlix 设置 → AI 接入里开启「启用串流链接」/「允许局域网串流」，别绕过 |
| 3 | `watchlog_disabled` | 观影记录写入未开启（`agent.watchlog.enabled=false` 或局域网未开 `allow_watchlog`）：提示用户在 MeowFlix 设置 → AI 接入 → 观影记录写入里开启；读工具仍可用，别绕过 |
| 3 | `skills_disabled` | 「开启 AI 功能」未开启：先向用户确认，把错误里的设置链接做成可点击的 Markdown 链接发给用户，并告知在 MeowFlix 设置 → AI 接入 → 连接 AI 助手（Agent Skills）里打开「开启 AI 功能」→ 确认开启 → 保存；不要绕过 |
| 3 | `playback_busy` | 有片在播；先问用户，同意才加 `--replace` |
| 3 | `nothing_playing` | 当前没有播放会话；先 `play` |
| 3 | `unauthorized` / `forbidden_origin` / `rate_limited` | 局域网模式：token 错 / Origin 不允许 / 失败过多限速 30 秒 |
| 4 | `emby_not_connected` / `local_disabled` / `trakt_not_connected` / `upstream_failed` | 来源不可用；换 `--source local` 或告知用户 |
| 1 | `not_found` | 条目/观影记录不存在；把原始 code 告诉用户 |
| 5 | `internal` | 内部错误；把原始 code 告诉用户 |

## 5. 局域网 / 远端

```bash
"{{EXE}}" lib overview --remote http://192.168.31.20:18097 --token "$MEOWFLIX_AGENT_TOKEN"
```

也认 `MEOWFLIX_AGENT_URL` / `MEOWFLIX_AGENT_TOKEN`。局域网写操作要 `agent.playback.enabled` 与
`agent.lan.allow_playback` 两个开关都开，否则返回 `playback_disabled`。局域网串流链接要
`agent.stream.enabled` 与 `agent.lan.allow_stream` 两个开关都开（与 `allow_playback` 相互独立），
否则返回 `stream_disabled`。局域网写入观影记录还要 `agent.watchlog.enabled` 与
`agent.lan.allow_watchlog` 两个开关都开，否则返回 `watchlog_disabled`。

## 6. 常见错误

| 错误 | 正确做法 |
|---|---|
| 记录的路径找不到文件 / 命令不存在 | 问用户要 MeowFlix 的完整路径，别猜、别搜盘；拿到后替换 §0 的路径 |
| `meowflix search …` / `meowflix play …` / `meowflix pause` | 都在 `lib` 下：`meowflix lib search`、`meowflix lib play`、`meowflix lib control pause` |
| `--min-rating` / `--json` | 是 `--rating-min`；JSON 本来就是默认输出 |
| 只给 `--id` 不给 `--source` | `item` / `play` 必须同时给 `--source local|emby` |
| Git Bash 里输出为空但 exit 0 | 换 `cmd.exe` / PowerShell |
| 用文件名或路径当 id | id 是库内标识（本地数字串 / Emby GUID），从 `search`、`candidates` 结果取 |
| 在 `pause` 上加 `--position` | 位置只对 `control seek` 有意义 |
| 想自己改配置或起 daemon「修好」 | 只读失败就报告；开关变更交给用户在设置页操作 |
| 返回 `skills_disabled` | 不要换其它命令或接口绕过；先向用户确认是否开启 AI 功能，把错误里 `/open-settings/agent` 的链接作为可点击链接发给用户并告知开启路径：设置 → AI 接入 → 连接 AI 助手（Agent Skills）→ 开启 AI 功能 → 确认开启 → 保存 |
| 返回 `watchlog_disabled` | 观影记录写入开关关闭（`agent.watchlog.enabled` 或局域网 `allow_watchlog`）；提示用户到 MeowFlix 设置 → AI 接入 → 观影记录写入里开启，读工具 `list_external_watches` 不受影响 |

## 7. 观影记录（外部已看收藏）

观影记录记录用户在电影院、电视或其他平台看过的影视，只在 MeowFlix 应用内展示，不要求本地有文件，也不会进入本地媒体库或播放历史。

**何时调用 `add_external_watch`：** 用户说「我在电影院看了《X》」「我在 Netflix/爱奇艺/电视上看了某片」「帮我记一下看过的片子」「把 X 加到收藏」时。参数：`title`（必填）、`year?`、`kind?`（`movie|series|unknown`，默认 `movie`）、`tmdb_id?`、`watched_at?`（`YYYY-MM-DD`）、`venue?`（影院/平台名）、`venue_kind?`（`cinema|streaming|tv|other`）、`rating?`（0–10，0=未评分）、`favorite?`、`note?`、`is_adult?`、`force?`。

- **不要编造**用户没说的年份、日期、地点或评分；可留空或先询问用户。`watched_at` 留空表示未填写。
- 重复添加同一 `tmdb_id`，或相同 `title`+`year` 且相同 `watched_at`（或都为空）时不会新建，返回已有记录并带 `duplicate: true`；确实要重复记录同一部片时用 `force: true` 或填写不同的 `watched_at`。
- `list_external_watches` 只读，随时可用；支持 `query`、`year`、`venue_kind`、`favorite`、`from`、`to`、`limit`、`offset`。
- `update_external_watch` / `remove_external_watch` 按 `id` 操作；**修改或删除前先向用户确认具体记录 id**，先 `list_external_watches` 查到 id 再操作。
- 写入需要 `agent.watchlog.enabled=true`（局域网还需 `agent.lan.allow_watchlog=true`）；关闭时返回 `watchlog_disabled`（退出码 3），提示用户在 MeowFlix 设置 → AI 接入 → 观影记录写入（`agent.watchlog.enabled`）里开启。`agent.include_adult=false` 时成人记录不会出现在 AI 列表里；AI 仍可添加成人记录并拿到创建结果，但后续列表不返回。
- CLI 等价命令：

```bash
"{{EXE}}" lib watch add --title "Dune" --year 2021 --watched-at 2026-12-01 --venue "万达影城" --venue-kind cinema --rating 8 --favorite
"{{EXE}}" lib watch list --favorite --venue-kind cinema
"{{EXE}}" lib watch update --id 1 --favorite false
"{{EXE}}" lib watch remove --id 1
```

English: when the user says they watched a movie/show at a cinema or on a streaming service, call `add_external_watch` to record it. Do not invent unknown year/date/venue/rating; leave optional fields empty or ask. Use `list_external_watches` to read, and confirm the record id with the user before `update_external_watch` or `remove_external_watch`. If writes are disabled (`watchlog_disabled`), ask the user to enable `agent.watchlog.enabled` in Settings → AI → Watchlog writes; read tools still work.
