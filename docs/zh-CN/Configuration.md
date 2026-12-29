# 配置指南

MeowFlix 通过单个 YAML 文件（`meowflix.yaml`）进行配置。复制模板开始：

```bash
cp configs/meowflix.example.yaml meowflix.yaml
```

敏感字段可以通过环境变量覆盖，避免在磁盘上存储凭据：

| 变量 | 字段 |
|:---|:---|
| `MEOWFLIX_SERVER_ADDRESS` | `server.address` |
| `MEOWFLIX_USERNAME` | `server.username` |
| `MEOWFLIX_PASSWORD` | `server.password` |
| `MEOWFLIX_API_KEY` | `server.api_key` |
| `MEOWFLIX_OPENLIST_TOKEN` | `openlist.token` |

---

## 快速开始（最小配置）

最少只需要改 3 处：

```yaml
server:
  type: emby                  # emby | jellyfin
  address: http://192.168.1.10:8096   # ← 你的服务器地址
  username: alice             # ← 你的用户名
  password: "your-password"   # ← 你的密码
```

> **注意：** 只有 **用户名 + 密码** 才能作为 Play On / 投放目标。
> 纯 API Key 无法注册为可投放设备。

---

## 完整配置参考

### `server` — 媒体服务器连接

```yaml
server:
  enabled: true                           # Emby 串流插件；关闭后本地媒体库仍可正常使用
  type: emby                              # emby | jellyfin
  address: https://emby.example.com       # 必填 — 必须以 http:// 或 https:// 开头
  username: alice
  password: ""
  api_key: ""                             # 可选备用（不能作为投放目标）
  device_name: "MeowFlix (客厅电脑)"       # 在 Play On / 投放列表中显示的名称
  skip_tls_verify: false                  # 自签名证书时设为 true
```

### `playback` — 路径映射与路由

```yaml
playback:
  # 服务器路径 → 本地挂载盘映射（NAS 场景）
  path_maps:
    - src: /mnt/disk1          # 服务器上的路径前缀
      dst: E:\                 # 本地盘符或挂载点
    - src: /mnt/disk2/media
      dst: F:\media

  # 命中这些前缀时强制走本地磁盘播放
  force_disk_prefixes: []

  # strm / 网盘源的直连域名
  direct_url_hosts: []

  path_check: false            # 路径转换后校验文件是否真实存在（支持 NFC/NFD）
  one_instance: false          # 限制播放器单实例运行
```

**路由优先级：** 本地已挂载磁盘（经 `path_check` 验证）→ Openlist 直连 → 服务器 HTTP 串流。

### `players` — 播放器选择与偏好

`players.cast` 仅控制网页发起的新投放，不改变本地库、应用内点播或已启动的队列。`by_path` 命中时优先；否则指定 `mpv`、`vlc`、`mpc-hc`、`potplayer`，或使用 `auto` 按以上顺序检测。新建桌面配置使用 `auto`，旧配置省略此项或设为 `""` 时沿用 `default`（`builtin` 回退到外置 mpv）。已填路径优先于探测，失效时请修正或清空；手选播放器不可用时不会静默切换。仅填写真实路径，勿照搬示例。

```yaml
players:
  cast: auto
  default: builtin              # 默认播放器：builtin 内置播放器 | mpv | vlc | mpc-hc | potplayer
  fullscreen: false             # 启动时全屏播放

  # 按路径关键字路由到不同播放器
  by_path:
    - player: vlc
      match: [".iso", "__bdmv"]

  # 播放器路径 — 只填实际安装了的
  exe:
    mpv: C:\Green\mpv\mpv.exe
    vlc: C:\Green\vlc\vlc.exe
    mpc-hc: C:\Program Files\MPC-HC\mpc-hc64.exe
    potplayer: C:\Program Files\DAUM\PotPlayer\PotPlayerMini64.exe
    # generic: C:\Path\To\AnyPlayer.exe   # 可选：任意播放器（只启动不遥控）
```

| 播放器 | 遥控支持 | 备注 |
|:---|:---|:---|
| **builtin** | 内置播放器（默认） | 内嵌于 Flutter 桌面壳（libmpv），无需配置播放器路径 |
| **mpv** | 全支持（暂停、快进、音量、静音、字幕/音轨、消息、连播） | 推荐 |
| VLC | 大部分（HTTP 接口：暂停、快进、音量、音轨、停止） | DisplayMessage 无声忽略 |
| MPC-HC | 大部分（Web 接口：暂停、快进、音量、静音、停止、上一集/下一集） | 需在 MPC 选项里启用 Web 界面 |
| PotPlayer | 仅启动/停止 | 无运行时控制与进度同步 |
| Generic | 仅启动/停止 | 任意可执行文件 |

### `openlist` — 网盘直连（兼容 AList）

让播放器直接串流网盘，绕过服务器中转。

```yaml
openlist:
  host: ""                     # 例：http://192.168.31.10:5255 — 留空禁用
  token: ""                    # AList API 密钥

  # 服务器路径前缀 → openlist 路径前缀
  # dst 可以为空（根路径映射）
  path_maps:
    - src: /volume1/video
      dst: ""
```

### `subtitle` — 字幕选择

```yaml
subtitle:
  # 优先级顺序 — 首个关键字匹配即选中
  priority: ["中英", "双语", "简", "chi", "ass", "srt"]
```

### `version` — 多版本选择

```yaml
version:
  # 多版本媒体的优先级（如不同分辨率）
  prefer: ["remux", "2160", "1080"]
```

### `log` — 日志

```yaml
log:
  level: info                  # debug | info | warn | error
  file: ./meowflix.log
  mask_sensitive: true         # 日志中脱敏 token/域名
```

### `ui` — 本地设置页

```yaml
ui:
  enabled: true
  listen: 127.0.0.1:18096      # 只能是本机回环地址
  theme: auto                  # 界面风格：auto 跟随系统 | light 明亮 | dark 暗色
  language: auto               # 界面语言：auto 跟随系统 | zh 中文 | en English
```

设置页只有两个入口：

- **双击 `meowflix.exe`**。已经有实例在运行（不论是「2-启动.bat」、开机自启、Windows 服务还是命令行
  `-config` 启动的），只打开它的设置页，不会再启动第二个；没有在运行，就按原来的方式启动程序，并打开设置页。
  双击读取的是 exe 同目录下的 `meowflix.yaml`。
- **托盘菜单「打开设置」**（需开启 `tray.enabled`）。

直接在浏览器里输入地址只会看到提示页。每次打开用的是一次性链接，打开后浏览器会话有效 12 小时。
原理：运行中的程序把设置页地址和一个随机启动密钥写入配置文件同目录的 `.meowflix-instance.json`，
双击的 exe 凭密钥换取一次性链接；能读到这个文件的人本来也能读到配置文件。

页面上可以用表单修改全部设置，也可以切到「YAML 编辑」直接改原文。保存前会校验，校验不通过不会写入文件；
通过表单保存时会保留配置文件里的注释。

界面有明亮和暗色两种风格，由 `ui.theme` 决定（默认跟随系统），也可以在「界面与托盘」里选；
右上角 ◐ 按钮可在当前窗口临时切换。

导航栏位置由 `nav.position` 决定：`top`（默认）保持原来的顶部导航栏，`side` 改为左侧导航栏。
侧边导航的入口顺序、启动时的展开状态、搜索框与类型快捷入口都在 `nav` 段配置（旧键 `ui.nav` 仍可读取，
但两个界面都只写 `nav.position`）。

界面语言由 `ui.language` 决定（默认跟随系统），中英文可选，同时作用于设置页、媒体库和托盘菜单；右上角「文/A」按钮可在当前窗口临时切换。媒体库里的片名、简介等来自媒体服务器，保持原样。

设置页在 MeowFlix 自己的窗口里打开（Windows 自带的 WebView2，即 Edge 内核）：没有地址栏，标题栏颜色、标题和图标跟随页面的明亮/暗色风格与图标样式（Windows 11 可改标题栏颜色，Windows 10 只区分明暗）。同一时间只开一个窗口，再次打开会切到已有窗口。缺少 WebView2 运行时时，退回 Edge / Chrome 的应用窗口，再退回默认浏览器。

### 媒体库：主页、电影、剧集

页面顶部的「主页 / 电影 / 剧集」直接浏览媒体服务器上的内容，点播放就在**本机播放器**里播放。
它和网页端「播放到 → MeowFlix」走同一套播放路径（本地磁盘 → 网盘直连 → 服务器串流），进度同步回服务器。

- **主页**：继续观看、接下来、各电影/剧集库的最新添加；顶部大图展示正在看的内容。
- **电影 / 剧集**：按媒体库筛选；按添加时间、上映时间、名称、评分、年份排序。
- **详情页**：简介、评分、类型、演职人员。剧集可切换季、查看每集进度；点某一集即从该集开始播放，整季排进播放队列（支持上一集/下一集和自动连播）。
- 顶部搜索框搜索电影、剧集和单集。正在播放时顶部显示进度条和暂停/停止/上一集/下一集按钮。
- 图片经本程序转发，页面接触不到服务器地址和令牌。浏览需要用户名 + 密码登录（只填 api_key 无法浏览）。

### 运行方式（Windows）

「设置」页的「运行方式」卡片管理启动方式，效果与 `deploy/windows` 下的脚本相同：

| 方式 | 说明 | 权限 |
|:---|:---|:---|
| 开机自启 | 登录后在后台运行（无控制台窗口），写入当前用户的启动项 | 无需管理员 |
| Windows 服务 | 开机即运行，无需登录；服务模式下没有托盘图标 | 安装/启动/停止/卸载会弹出 UAC 确认 |
| 前台运行 | 双击 `meowflix.exe` 或「2-启动.bat」，始终可用 | — |

开机自启和服务二选一：安装服务时会移除指向本程序的开机自启。从普通进程安装或启动服务后，
当前进程退出、由服务接管，设置页在服务就绪后自动重新打开。

同一张卡片可以**创建桌面快捷方式**「MeowFlix」：双击即打开设置页，程序未运行时会先启动。
快捷方式运行 `meowflix.exe -settings -config <配置路径>`，图标跟随 `tray.icon` 样式。
配置文件缺失或填错时，程序不会退出，而是保持设置页可用，方便修正。

设置页只监听本机，并拒绝来自其他网站的请求（校验 Host / Origin），
局域网内其他设备无法访问。

### `nav` — 导航栏与侧边栏

```yaml
nav:
  position: top            # top 顶部导航栏 | side 侧边导航栏
  start: expanded          # 侧边栏启动时：expanded 展开 | collapsed 折叠
  search: true             # 侧边栏顶部的搜索框；关闭后「搜索」回到入口列表
  genres: [剧情, 动作]      # 侧边栏「类型」分组，顺序即显示顺序（最多 8 个）
  items:                   # 侧边栏入口顺序；首页固定在首位，设置固定在底部
    - { path: /recent, on: true }
    - { path: /movies, on: true }
    - { path: /tv, on: true }
    - { path: /collections, on: true }
```

`nav.position` 取代旧的 `ui.nav`，`nav.genres` 取代 `library.nav_genres`：旧键仍会读取并迁移，
但设置页与 web 端都只写新键。`nav.items` 里没写的入口按默认顺序补在末尾，`on: false` 的入口不显示；
这些开关只作用于侧边导航，顶部导航保持全部入口。设置页「设置 → 导航」可以改这六项；
「类型快捷入口」在 Emby / Jellyfin 来源下不可用（服务器来源不声明类型）。

### `library` — 资源库首页布局

```yaml
library:
  genre_shelves: true      # 显示「按类型」胶囊和类型货架
  genre_rows: []           # 指定类型；留空自动选最常见的，如 [动作, 剧情]
  ambient: follow          # 首页渐变底色：follow 跟随海报主色 | dark 深色 | light 浅色
  # nav_genres 已迁移到 nav.genres；这里只保留读取兼容，新配置请写 nav 段
```

类型来自刮削时写入 SQLite 的 TMDB genres；关闭货架不会删除数据，重新打开无需重扫。
`ambient` 控制首页封面渐变到哪种底色：`follow` 跟随海报主色，`dark` / `light` 固定使用
深色或浅色方案。设置页「设置 → 首页背景」可以直接选择。

**媒体库与刮削参数保存在 SQLite（类似 tinyMediaManager）**：设置页「媒体库」页可以
添加/编辑/删除媒体库目录、选择类型与启用状态，并配置 TMDB Key/镜像/语言、NFO 与图片开关。
首次启动会把配置文件中的 `scrape.roots`、`scrape.tmdb.*`、`write_nfo`、`download_images`
导入 SQLite 作为初始值；之后以 SQLite 为准，修改配置文件中的这些字段不再生效
（`scrape.db` 与 `scrape.enabled` 仍由配置文件决定）。

### `tray` — 系统托盘图标

```yaml
tray:
  enabled: false               # 默认不显示（与加入托盘前一致）。仅 Windows；以服务方式运行时不显示
  icon: classic                # 图标样式：classic | screen | line | night
```

`icon` 同时决定托盘图标和设置页图标，保存后立即切换。也可以在设置页「界面与托盘」里点选：

![图标样式](../../assets/logo-styles.png)

| 值 | 名称 | 说明 |
|:---|:---|:---|
| `classic` | 经典（默认） | 橙红底，白色猫头，脸部是播放键 |
| `screen` | 屏幕猫 | 紫色底，长着猫耳朵的电视屏幕 |
| `line` | 线条 | 青色圆底，白色线条猫头 |
| `night` | 夜猫 | 深蓝星空底，金色猫头，适合深色任务栏 |

托盘菜单：打开设置、检查更新 / 安装新版本、重新加载配置、打开日志、退出。
左键单击图标直接打开设置页。用开机自启（隐藏控制台窗口）运行时，托盘是退出程序的入口。
运行中关闭托盘立即生效；关闭后再次开启需要重启程序。

### `update` — 自动更新

```yaml
update:
  enabled: true                # 定期检查；启动 1 分钟后首次检查
  auto_install: false          # 发现新版本后自动安装
  interval_hours: 24
  prerelease: false
  repo: EasyTidy/MeowFlix
  api_base: https://api.github.com
  mirror: ""                   # 下载镜像，见下
```

更新来源是 GitHub Release。安装流程：下载本平台的压缩包 → 按同一 Release 的
`SHA256SUMS.txt` 校验 → 试运行新程序 `-version` → 替换当前可执行文件（旧文件保留为
`meowflix.exe.old`，下次启动时清理）→ 重启。正在播放时会等播放结束再重启。

`mirror` 用于 GitHub 下载慢或无法访问的网络，支持两种写法：

| 写法 | 示例 | 实际请求 |
|:---|:---|:---|
| 前缀 | `https://ghfast.top/` | `https://ghfast.top/https://github.com/…/meowflix_….zip` |
| 模板 | `https://example.com/get?u={url}` | `{url}` 替换为原始下载地址 |

镜像只影响下载（压缩包和校验文件）。查询最新版本走 `api_base`；API 不可用时，
会改为通过镜像访问 `github.com/<repo>/releases/latest` 的跳转来获取版本号。

开发版（`dev` 或 `git describe` 生成的版本号）只提示新版本，不会自动安装。
以 Windows 服务运行时，更新后进程退出，由服务的失败重启策略拉起新版本。

### `scrape` — 本地媒体库刮削

```yaml
scrape:
  enabled: true
  db: ./meowflix.db          # 相对配置文件所在目录
  tmdb:
    api_key: ""              # v3 key 或 v4 token（eyJ 开头）
    api_base: https://api.themoviedb.org/3
    image_base: https://image.tmdb.org/t/p
    language: zh-CN
  write_nfo: true            # 写 Emby/Jellyfin/Kodi 兼容的 .nfo
  download_images: true      # 下载 poster / fanart / 剧照
  reuse_nfo: true            # 本地已有 .nfo 时直接复用其中的信息（默认开启）
  watch:
    enabled: false           # 监控本地媒体目录，新增视频文件时自动增量识别扫描（仅本地目录）
  proxy:
    mode: system             # system 跟随系统代理 | none 直连 | http 手动 HTTP 代理 | socks5 手动 SOCKS5 代理
    url: ""                  # http / socks5 模式下的代理地址，如 127.0.0.1:7890
  roots:
    - path: Z:\电影         # 本地磁盘或已挂载的网盘路径
      kind: auto             # auto | movies | tv
```

- TMDB 支持两种配置方式：
  - **自己填写 Key**：填写自己的 TMDB v3 key 或 v4 token（`api_key`），`api_base` 可指向官方地址或自己的镜像服务（镜像服务按现有方式自带 key 和地址）。
  - **内置代理**：发布构建可通过 GitHub Actions 变量 `TMDB_PROXY_URL` 注入内置 TMDB 代理地址；未填写 `api_key` 且 `api_base` 为空/官方默认地址时，客户端自动改用内置代理。代理地址本身不是凭据：客户端先完成证明工作量的握手，获取有效期很短的签名 token 后再调用代理；代理只开放刮削所需的白名单只读接口，并做缓存与限流。
- 扫描会递归识别电影、剧集目录/季目录和单集文件，解析中文片名、年份、`S01E02`、
  `第01集`、`1x02`，多版本（2160p/1080p）合并为同一部，跳过 sample/花絮/回收站。
- 匹配用 TMDB：片名相似度 + 年份打分，低于阈值标记为 `failed`，不会写入错误信息。
- 结果写入 SQLite（`libraries`、`items`、`scrape_runs` 三张表），可重复扫描（整库替换）。
- 扫描会先在本地解析片名并立即写入索引（界面可马上看到条目），再按设置访问 TMDB 补全元数据；
  本地已有 NFO（电影 `<影片>.nfo`/`movie.nfo`、剧集 `tvshow.nfo`、单集 `<单集>.nfo`）且
  `reuse_nfo` 开启时直接复用 NFO 信息并跳过 TMDB 请求。
- TMDB 连续请求失败时会停止后续匹配并保留已建立的本地索引，避免无代理/网络不可达时长时间等待。
- `proxy.mode` 可选 `system`（Windows 读取系统代理，macOS 读取系统网络代理，其他平台或未配置时回退到
  `HTTP_PROXY`/`HTTPS_PROXY` 环境变量）、`none`（直连，忽略系统/环境代理）、`http`、`socks5`。
- 命令行先行（设置页入口和共享 DLL 随后提供）：

```bash
meowflix scrape -config meowflix.yaml                      # 扫描 SQLite 里所有启用的媒体库
meowflix scrape -config meowflix.yaml "Z:\电影" "Z:\剧集"  # 直接传入目录（可多个）
meowflix scrape -config meowflix.yaml -library 2            # 按媒体库 ID 扫描
meowflix scrape -config meowflix.yaml -root "Z:\电影" -json # 指定目录并输出 JSON
meowflix scrape -config meowflix.yaml -no-match             # 只建索引，不访问 TMDB
meowflix scrape -config meowflix.yaml -tmdb-key KEY -tmdb-api URL -tmdb-image URL
                                                           # 本次运行覆盖 TMDB 参数（不写库）
```

TMDB 参数也可以临时覆盖：`-tmdb-key`、`-tmdb-api`、`-tmdb-image`、`-tmdb-lang`；
代理可用 `-proxy-mode`、`-proxy-url` 覆盖，NFO 复用可用 `-no-nfo-reuse` 临时关闭；
覆盖只对本次运行生效，不修改 SQLite 中的设置。

命令行会优先使用 SQLite 里的刮削设置（TMDB Key/镜像/语言、NFO/图片开关），
并用数据库中的媒体库目录；传入的目录会顺带登记成媒体库，之后可以在设置页管理。

国内访问 TMDB 不稳定时，把 `tmdb.api_base` / `image_base` 换成可用的镜像。

### 配置热加载

程序每秒检查一次配置文件，文件保存后约 2 秒内自动生效：

- `log`、`ui`、`tray`、`update` 的改动立即应用，不影响投放会话；
- 其他改动（服务器、播放器、路径映射等）会重建投放会话；若正在播放，等本次播放结束后再应用；
- 新配置无效时继续使用旧配置，错误显示在日志和设置页上。

---

## Windows：双击设置（免命令行）

如果你下载的是 release `.zip`，解压后双击 `1-首次设置.bat`。
它会从模板创建 `meowflix.yaml` 并用记事本打开。

完整步骤见 [新手入门指南（Windows）](Getting-Started-Windows.md)。

---

## 运行

```bash
# 前台运行（Ctrl+C 停止）
meowflix -config meowflix.yaml

# 指定其他配置路径
meowflix -config /path/to/custom.yaml

# 查看版本
meowflix -version
```

关于自启动，见主 README 中的[运行方式](../../README.zh-CN.md#运行方式)。
