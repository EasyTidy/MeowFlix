# 直接媒体来源与媒体库深度设计（下一版本 vNext）

> 状态：设计稿（待评审） · 2026-12-19  
> 关联现状：`internal/daemon/scrape.go`（本地扫描）、`pkg/scrape`（索引与 TMDB 匹配）、`pkg/resolver`（播放路由）、`pkg/openlist`（网盘直连）、`internal/ui/local.go`（媒体库 API）、`app/lib/core/source/`（Flutter 数据源）

## 1. 目标与边界

### 1.1 目标

1. 让 MeowFlix 不依赖 Emby/Jellyfin 也能直接访问家庭媒体来源：SMB、WebDAV、OpenList（网盘聚合）、可选 rclone。
2. 提供统一的媒体源抽象，扫描/刮削/播放/字幕与现有本地库共用同一套体验。
3. 支持远程只读来源的安全流式播放（Range/seek），并为未来内置播放器和外部 mpv/VLC 提供同一个播放 URL。
4. 网盘挂载不重复造轮子：优先复用成熟的 OpenList/AList 与 rclone 生态，不要求用户安装内核驱动。
5. 媒体库深度达到 Infuse 常用体验：预告片/花絮（Extras）、多版本/导演剪辑版标识、人物页、下一集/缺集提示。

### 1.2 不在本版本（或后续阶段）

- 不实现各家网盘原生 API（由 OpenList / rclone 适配器承担）。
- 不默认安装 WinFsp 或要求管理员权限挂载盘符；系统盘符挂载作为高级可选方案（见 §2）。
- 不实现 DLNA/UPnP 发现与播放服务端（vNext+）。
- 不做跨设备账号同步/多用户 Profile（单独设计）。

## 2. 网盘直接挂载：成熟方案调研与结论

### 2.1 结论先行

**有成熟方案，且不需要 MeowFlix 自己实现网盘协议。** 现有生态成熟且分工明确：

- **OpenList / AList**：网盘聚合层，支持 40+ 网盘（尤其国内网盘覆盖面最好），提供 HTTP API 和 302 直链（`raw_url`），也提供 WebDAV。AList 被收购后维护放缓，社区 fork **OpenList** 维护活跃，新项目建议优先适配 OpenList（兼容 AList API）。OpenList 本身**不是**本地磁盘 mounter，需要 WebDAV 客户端或 rclone 才能挂成盘符；但它的 302 raw_url 非常适合 MeowFlix 直接串流。
- **rclone**：最成熟的开源云存储同步/挂载工具，支持 70+ 后端（Google Drive、OneDrive、Dropbox、S3、WebDAV、Mega、pCloud、加密 `crypt` 等）。  
  - `rclone mount`（Windows 需安装 **WinFsp**）可挂成真实盘符，支持 VFS 缓存、按需读取；  
  - `rclone serve webdav` 在本机回环端口提供 WebDAV/HTTP，无需内核驱动，配合任意 WebDAV/HTTP Range 客户端即可浏览和流式播放；对媒体库更适合 MeowFlix 自己通过本地桥读取（无需用户开 WinFsp，也不需要管理员权限）。  
  - rclone 的 MIT 许可、CLI/RC 接口、配置加密能力都适合作为可选后端。
- **CloudDrive2**：商业闭源桌面挂载工具，优势是 GUI、真实盘符、对 115/123/夸克等国内网盘较稳定；缺点是付费/闭源、WebDAV 走代理速度受限、无法嵌入 MeowFlix，需要用户额外安装。
- **RaiDrive / Mountain Duck**：商业挂载客户端（Mountain Duck 5 在 Windows/macOS 用系统 Cloud Files/File Provider），功能完整但闭源付费，不适合作为内置依赖。
- **WinFsp / FUSE / Dokan / ProjFS**：只是文件系统驱动层；Windows 上 `rclone mount` 依赖 WinFsp；纯 `serve webdav` 不需要驱动。Windows 自带 WebDAV `net use` 有大文件 50MB 默认限制和 BasicAuth 注册表限制，不推荐用于 4K 媒体。

### 2.2 MeowFlix 推荐策略

**vNext 不实现系统级网盘挂载，不默认依赖 WinFsp/CloudDrive2。** 采用两层：

1. **OpenList 一等来源**：把现有 `openlist.host/token/path_maps` 升级成可在 UI 配置的“媒体来源”；浏览/扫描走 OpenList API，播放优先用其 302 `raw_url`（现有 Smart Routing 逻辑复用）。已有 OpenList/AList 用户零成本接入，覆盖百度/阿里/115/123/夸克等。
2. **rclone 可选后端**：自动探测本机 `rclone` 可执行文件（后续可提供下载/配置引导）；使用 `rclone serve webdav --addr 127.0.0.1:<free-port> --vfs-cache-mode minimal/off` 或直接把已有 rclone remote 作为 WebDAV 端点接入；MeowFlix 通过本地 WebDAV 客户端浏览/读取，经统一 Stream Bridge 播放。高级用户可自行 `rclone mount` 成盘符，再让 MeowFlix 把该本地目录当普通本地媒体源扫描。
3. **原生 SMB / WebDAV**：不依赖任何外部进程，直接接入 NAS 与自建 WebDAV；覆盖家庭 NAS 主流场景。
4. **引导文档**：设置页提供“想挂成 Windows 盘符？”的说明链接（OpenList WebDAV、rclone mount + WinFsp、CloudDrive2 三条路线），但产物本身不耦合它们。

### 2.3 风险提示

- 网盘供应商 API/风控/限速经常变化，第三方聚合方案可能随时失效；播放链路需保留直接失败提示和本地缓存兜底。
- 国内网盘有会员/第三方权益限制（如阿里云盘三方应用权益、115 风控、下载限速）；设计不承诺绕过限速。
- 网盘挂载不是备份；文档明确只读挂载与删除/写入风险；MeowFlix 对云盘来源默认只读，不写 NFO/不自动删除。

### 2.4 网盘授权认证策略（推荐）

个人/开源项目不适合为每个网盘分别申请 OAuth 开发者应用：各平台审核差异大（Google 受限 scope 需要隐私政策/验证甚至安全评估，Microsoft/Dropbox 相对容易但公开分发仍需发布者验证，国内网盘多依赖 Cookie/扫码/第三方协议且风控频繁变化），而且集中保管用户 refresh token 会带来合规和安全风险。

**结论：MeowFlix 不代办各网盘 OAuth，不做中央 token 代理；把网盘供应商认证委托给成熟的适配器，MeowFlix 只认证到适配器。**

分层策略：

1. **OpenList / AList（首选云盘来源）**
   - 用户在 OpenList 管理界面完成各网盘的扫码/登录/Cookie/刷新令牌配置；OpenList 维护各驱动所需的 client ID 与登录流程。
   - MeowFlix 只保存 OpenList 的 `host` + 一个 API token（以及可选路径映射），不接触网盘密码、Cookie 或 refresh token。
   - 播放走 OpenList `raw_url`（302 直链）；直链失败回退本地 Stream Bridge。
   - 适合国内网盘与“难申请权限”的来源；对用户来说只需配置一次 OpenList，而不是逐个申请开发者应用。
   - 许可注意：OpenList 为 AGPL，vNext 优先连接用户已有/自行运行的 OpenList；若后续提供内置引导下载，只作为独立进程运行并提供来源与许可证声明，不把其代码静态合入 MeowFlix。

2. **rclone（国际网盘与高级用户可选）**
   - 认证完全由 `rclone config` / `rclone authorize` 在本地浏览器完成；MeowFlix 探测已有 rclone 与 `rclone.conf`，让用户选择 remote 与路径。
   - 若 MeowFlix 代管配置，存放在自身数据目录（严格权限，可选 rclone encrypted config），不修改用户全局配置；OAuth token 留在 rclone 配置中，MeowFlix 只读取 remote 列表。
   - 适用于 Google Drive、OneDrive、Dropbox、S3、Mega、WebDAV、crypt 等；部分后端 rclone 提供默认/自有 Client ID，流量大时用户可在 rclone 配置中换成自己的 Client ID，MeowFlix 不强制。
   - rclone 以 `rclone serve webdav` 回环端口（随机凭据）供 MeowFlix 浏览/播放，默认不需要 WinFsp。

3. **原生标准协议（SMB / WebDAV / 未来 NFS）**
   - 只使用用户名/密码或匿名访问，没有 OAuth 开发者申请问题；由 MeowFlix 自己管理凭据并做连接测试。
   - 凭据优先保存到系统密钥链/DPAPI（不可用时 SQLite 加密 + 严格文件权限），API 只返回 `password_set: true`，永不写入日志/错误详情/导出。

4. **自定义 OAuth Client ID（高级可选，非必需）**
   - 为高级用户保留“使用自己的 Client ID/Secret”字段（例如通过 rclone/OpenList 已有配置或后续原生驱动）；默认流程不要求普通用户申请开发者应用。
   - 未来若 MeowFlix 自己申请少量主流网盘 OAuth 应用，只考虑个人易申请、审核成本低且用户量验证过的 1–2 家；在完成隐私政策/验证前不把“一键登录所有网盘”作为承诺。

5. **不做的事**
   - 不建立 MeowFlix 中央服务器保存用户网盘 refresh token 或中转下载；
   - 不要求用户为每个网盘单独注册开发者应用；
   - 不绕过网盘官方权限/会员限制或把 Cookie 抓取逻辑硬编码进 MeowFlix。

**授权生命周期与错误处理**

- MeowFlix 定期在测试连接/扫描/播放打开时检查适配器 token 状态；适配器返回 401/403 时标记来源为 `needs_auth`，UI 显示“重新授权 OpenList/rclone”并引导用户到对应适配器界面，不循环重试。
- 适配器 token 过期/刷新由 OpenList/rclone 自己负责；MeowFlix 不直接刷新网盘 token。
- 断开/删除来源只清理 MeowFlix 索引与保存的适配器 token 引用，不删除 OpenList/rclone 中的远端配置，除非用户明确选择“同时清理适配器配置”。

## 3. 来源抽象与数据模型

### 3.1 统一 VFS 接口

在 Go 侧新增“媒体来源”抽象（`internal/source` 或 `pkg/source`），扫描与流桥只依赖它：

```go
type MediaSource interface {
    Type() string                          // local | smb | webdav | openlist | rclone
    Test(ctx context.Context) error
    Stat(ctx context.Context, path string) (Entry, error)
    ReadDir(ctx context.Context, path string) ([]Entry, error)
    OpenRange(ctx context.Context, path string, offset, length int64) (io.ReadCloser, int64, error)
    ReadFile(ctx context.Context, path string, maxBytes int64) ([]byte, error) // NFO 等小文件
}

type Entry struct {
    Path    string
    Name    string
    IsDir   bool
    Size    int64
    ModTime time.Time
}
```

- `local`：包装 `os.Open`/`Seek`。
- `smb`：Go 纯实现 `github.com/hirochachacha/go-smb2`（SMB2/3），通过 `ReadAt`/分段读取实现 Range；支持账号密码/域；不要求系统已映射盘符。
- `webdav`：Go WebDAV 客户端（`gowebdav`/`go-webdav`），`PROPFIND` 列目录，Range GET 读取流。
- `openlist`：复用/扩展 `pkg/openlist`：`/api/fs/list` 浏览，`/api/fs/get` 获取 `raw_url` 与元数据；支持直连 302。
- `rclone`：由 MeowFlix 管理一个只监听 `127.0.0.1` 的 `rclone serve webdav` 子进程（随机端口、退出清理），通过 WebDAV VFS 访问；也允许用户直接填写已有 WebDAV 端点（OpenList WebDAV 或 rclone serve）。
- 远程来源统一 **只读**；可写本地来源维持现有 NFO/海报导出能力。

### 3.2 数据模型（SQLite schema v19 候补；v18 已由字幕偏好占用）

现有 `libraries`/`items` 以本地 `paths TEXT` 为核心；新增来源表并保持旧数据无缝：

```sql
CREATE TABLE media_sources (
  id          INTEGER PRIMARY KEY AUTOINCREMENT,
  kind        TEXT NOT NULL,          -- local | smb | webdav | openlist | rclone
  name        TEXT NOT NULL,
  config_json TEXT NOT NULL,          -- host/share/root/url/remote/path_maps...
  secret_json TEXT NOT NULL DEFAULT '{}', -- 加密/遮掩的凭据（见 §6）
  enabled     INTEGER NOT NULL DEFAULT 1,
  created_at  INTEGER NOT NULL,
  updated_at  INTEGER NOT NULL
);

ALTER TABLE libraries ADD COLUMN source_id INTEGER NOT NULL DEFAULT 0;
ALTER TABLE items ADD COLUMN source_id INTEGER NOT NULL DEFAULT 0;  -- 或通过 library 关联推导
```

- 旧数据迁移：现有 `libraries.root` 视为本地文件系统 `source_id=0`（隐式 local source），`items.paths` 语义不变。
- 远程来源：每个远程来源下的根目录仍是一条 `libraries` 记录（`root` 存虚拟路径，例如 `smb://nas/video` 或 `openlist:/Movies`，`source_id` 指向 `media_sources.id`）；`items.paths` 存相对来源的路径（如 `/Movies/Inception (2010)/inception.mkv`），展示/播放时用 `source_id + path` 重新解析。
- `scrape.roots` 继续兼容；UI 新增的来源/库统一写入 `libraries` + `media_sources`，配置重载不再覆盖 UI 添加的来源。
- 路径安全：所有来源路径必须归一化并校验无 `..` 越界；OpenList/WebDAV URL 编码统一；Windows UNC/盘符本地路径仍走 local。

### 3.3 Resolver 扩展

`pkg/resolver` 增加新方法或让 `Decision` 携带来源引用：

```go
type Decision struct {
    Method     Method // + MethodSourceBridge
    MediaPath  string // bridge URL 或直连 URL/本地路径
    SourceRef  *SourceRef // source_id + remote path
    PlayMethod string
    ...
}
```

- 本地文件：`MethodDirectDisk`，继续直传路径给播放器。
- 远程来源：新增 `MethodSourceBridge`，返回 `http://127.0.0.1:<ui-port>/api/stream/<token>`；OpenList 仍可优先直连 `raw_url`（若内置播放器/外部播放器可直接打开且不需要额外 Header；失败则回退 bridge）。
- Emby/Jellyfin 现有路径规则保持不变。

## 4. 远程播放：本地 Stream Bridge

### 4.1 为什么需要桥

- 不把来源凭据交给 mpv/Flutter，也不要求 mpv 支持 SMB/WebDAV/OpenList；
- 统一 Range/seek、超时、重试、并发与日志；
- 内置播放器与外部 mpv/VLC 使用同一个 URL，行为一致。

### 4.2 API 与协议

新增无需 session 的受签名 URL（或同 session Bearer 均可）：

```
GET|HEAD /api/stream/{token}
```

- `token`：服务端 HMAC 签名，payload `{source_id, path, exp, session_id}`，默认有效 2 小时或随会话结束失效；不在 URL 明文放凭据；
- 支持 `Range: bytes=start-end`，返回 `206 Partial Content`、`Content-Range`、`Content-Length`、`Accept-Ranges: bytes`；
- 流式代理：SMB/WebDAV/OpenList/rclone 的 `OpenRange` → 响应 `io.Copy`；大文件不整体缓存；读缓冲/read-ahead 可配置（默认 1–4MB）；
- HEAD 返回大小/accept-ranges/类型；
- 超时与取消：客户端断开时取消上游读取；来源错误返回恰当 5xx/4xx（不泄露凭据）；限速/并发上限可配置；
- 本地媒体缓存：仅做小范围读缓冲，不做整文件落盘；离线缓存留作后续（手机端/下载场景）。

### 4.3 性能与稳定性

- 每条流最多重试一次连接级错误（Range 相同偏移），避免用户感知；
- 同一来源共享连接池/Session；SMB 客户端并发上限；WebDAV/rclone 复用 HTTP/2 keep-alive；
- 监控日志：记录 source_id/path 哈希、耗时、字节数，不记录密码/token；
- 打开大文件列表/扫描走来源自己的 API，不走 stream bridge。

## 5. 远程扫描与刮削

### 5.1 扫描流程

1. UI 添加来源（测试连接）→ 选择/填写根路径（或浏览来源目录）→ 创建 library + 触发扫描；
2. daemon 用统一 `MediaSource` 遍历目录（并发，可取消，进度事件复用 `scrape` 事件）；
3. 文件名解析复用现有 `pkg/scrape`（电影/剧集/季/集、中文命名、版本关键词）；
4. NFO 读取：通过 `ReadFile` 读取远程 `movie.nfo`/`tvshow.nfo`/单集 `.nfo`；读取失败不影响扫描；
5. TMDB 匹配/元数据补齐复用现有引擎；DM 图片仍由 daemon 代理下载/缓存，不依赖来源可写；
6. 写入 SQLite items/libraries，保留 existing 的增量/重命名/隐藏/收藏/播放进度逻辑；
7. 远程来源只读：不写 NFO、不下载海报到来源、不删除源文件。

### 5.2 增量与性能

- 记录每库的目录/文件快照（path/size/mtime）或按需全量扫描；vNext 支持“只扫描变更项”（按来源能力获取 mtime）；
- 远程网络慢：扫描并发限制、每来源独立状态（`scanning/error/last_scan_at`）、可后台继续与取消；
- 大库（5,000+ 条目）分页/节流发布 `library` 事件，沿用现有前端刷新机制。

### 5.3 STRM 文件支持（与远程来源同批实现）

STRM 是 Emby/Jellyfin/Infuse 生态中「文件本身只保存播放目标 URL」的轻量媒体条目，大量云盘工具（alist-strm 等）会为网盘资源生成 `.strm` 目录。MeowFlix 现有 `pkg/resolver` 对媒体服务器的 `strm/http` 源已有 `DirectURL` 直连逻辑，但本地/OpenList 扫描器目前不把 `.strm` 当视频文件，需要补齐。

**vNext 纳入范围：**

1. **扫描识别**
   - `videoExts` 增加 `.strm`（大小写不敏感）；文件名仍按现有规则解析电影/剧集/季集，`Show.S01E01.strm` 与视频文件同权；
   - 同目录/同 basename 的 `.nfo`、海报/背景图继续复用；NFO 的解析与元数据优先级不变；
   - 远程来源（OpenList/WebDAV/SMB/rclone）中的 `.strm` 通过统一 VFS `ReadFile` 读取内容，无需下载整个文件。

2. **内容解析**
   - 读取限制 64KB；取第一行非空、非注释内容，去掉 BOM/首尾空白/引号；
   - vNext 接受 `http://` / `https://` URL；其他 scheme（`file://`、`javascript:` 等）与非 URL 文本拒绝并标记为不可播放源，避免本地任意文件读取与注入；
   - 记录解析后的目标 URL 供播放/诊断使用（URL 中的 token/query 脱敏，不进日志）。

3. **播放解析**
   - 选中路径扩展名为 `.strm` 时，先通过所属 `MediaSource` 读取内容，再生成播放描述：
     - 普通 http(s) URL：`MethodDirectURL`，内置播放器/外部 mpv 直接打开（支持 Range/seek 的服务器）；
     - URL 指向已配置 OpenList 时：优先刷新/使用 OpenList `raw_url`，失效回退本地 Stream Bridge；
     - 需要鉴权 Header 的 URL：经 Stream Bridge 加上请求头后代理，避免把凭据写进播放器参数；
   - `.strm` 与真实视频文件可同时作为同一影片的多版本路径，现有版本选择规则继续适用；
   - 不要求 `.strm` 目标可被 ffprobe 立即探测：时长/章节未知时播放器运行中获取，详情页可显示「STRM 源」标签与目标 host（不展示 token）。

4. **业务一致性**
   - `.strm` 条目正常参与 TMDB 匹配、NFO、已看/继续观看、进度保存、片头片尾标记与 Trakt 双向同步（进度写入规则与普通本地条目一致，不依赖远端文件可读）；
   - 远端链接失效/403 时给出明确可操作错误（"STRM 目标无法访问，请检查网盘授权或重新生成 STRM"），不污染本地索引。

5. **与直接来源的关系**
   - OpenList/WebDAV/SMB 直接扫描云盘目录和扫描「本地/远端已有 .strm 目录」是两条互补路径：前者无需生成中间文件，后者兼容用户已有 strm 媒体库（包括 alist-strm 生成的 Emby/Jellyfin 目录）；
   - 两者共用同一来源、扫描器、索引和播放管线，不需要为 .strm 单独建库。

6. **测试**
   - 扫描器包含 `.strm` 并正确识别 SxxExx / 年份 / 多版本；NFO 与侧车文件匹配；
   - STRM 内容解析：BOM、空行、注释、超长行、非 http(s)、空文件；
   - 本地/远程来源读取 `.strm`（OpenList VFS）；播放决策返回直连 URL 或 bridge URL；OpenList raw_url 失效回退；
   - 进度/已看/Trakt 同步与普通条目一致；日志不泄露 STRM URL 中的 query token。

## 6. 凭据与安全

- 凭据不写入公开日志、不进入错误详情、不返回给 Flutter（API 返回 `password_set: true` 等掩码字段）；
- 优先使用系统密钥存储（Windows DPAPI/Credential Manager、macOS Keychain、Linux Secret Service）；不可用时存 SQLite 并设置严格文件权限，文档说明；
- 配置文件/导出备份脱敏；OpenList token、SMB 密码、WebDAV 密码、rclone 配置路径均按敏感字段处理；
- TLS 默认校验，`skip_tls_verify` 仅高级选项并显示风险提示；
- 只读来源 UI 明确标记，禁止自动写操作。

### 6.1 凭据分级

| 凭据 | 保存位置 | 说明 |
|---|---|---|
| SMB/WebDAV 用户名密码 | 系统密钥链/DPAPI，回退 SQLite 加密 | MeowFlix 自身来源认证 |
| OpenList API token | 系统密钥链/DPAPI + 掩码 | 只授权 MeowFlix 访问 OpenList API；网盘 token 在 OpenList |
| rclone remote 配置 | 用户已有 `rclone.conf` 或 MeowFlix 数据目录下的专用配置 | OAuth token 不复制进 MeowFlix 数据库 |
| 在线字幕 API Key | 系统密钥链/DPAPI | 仅用户自备，日志与 UI 读取均掩码 |

- 来源测试失败/令牌失效区分 `needs_auth` 与网络错误，引导用户到 OpenList/rclone 重新授权，不在 MeowFlix 内保存或刷新第三方网盘 token。

## 7. 设置与浏览 UI

### 7.1 设置 → 媒体来源

新增/重构设置页「媒体来源」：

- 来源卡片列表：名称、类型、状态（已连接/失败）、条目数、上次扫描、启用开关；
- 添加来源向导：
  - SMB：主机、共享名、根目录、用户名/密码（可选域）、测试连接；
  - WebDAV：URL、根路径、用户名/密码、TLS 选项；
  - OpenList：Host、Token（复用 `openlist` 配置语义）、远程根目录、路径映射（跨来源时提供）；
  - rclone：remote 名称或 `serve webdav` 地址、检测 rclone 状态；
- 每来源操作：测试连接、浏览目录、编辑、删除（删除前确认，仅删索引不删远程文件）、立即扫描/取消；
- 保持现有本地库文件夹管理不变，作为「本地文件夹」来源呈现。

### 7.2 浏览与聚合

- Home/Browse 默认聚合所有已启用来源的本地索引（沿用现有排序/去重/分页/筛选）；
- 可选来源筛选（source picker）：查看某一来源的内容；
- 搜索覆盖所有来源索引；详情页/播放使用正确来源路径；
- 一个作品跨多个来源（如同一电影在 NAS + 本地）：沿用现有 TMDB 去重合并，路径列表保留各来源版本并显示来源标签；
- 加载/错误态：来源离线时索引仍可显示缓存元数据，播放时明确提示来源不可用并可重试。

## 8. 媒体库深度

### 8.1 Extras / 预告片

- **本地 Extras 扫描**（Plex/Jellyfin 约定）：
  - 视频同目录 `trailers/`、`extras/`、`featurettes/`、`behind the scenes/`、`deleted scenes/`、`interviews/`、`shorts/`、`clips/`、`other/`（大小写不敏感）；
  - 或文件名后缀 `-trailer`、`-featurette` 等；
  - 记录：`extras(id, item_id, kind, title, path, source_id, duration, thumb, created_at)`；
  - 详情页新增「预告片 / 花絮」横向卡片列，点击用内置/外置播放器播放（不走进度/Trakt 进度规则）。
- **在线预告片**：TMDB `/movie/{id}/videos` 或 `/tv/{id}/videos` 在匹配/刷新时写入 `trailer_key`（或 `item_videos` 表），详情页提供「观看预告片」按钮，vNext 用系统浏览器打开 YouTube/TMDB 链接（内置播放 YouTube 不列入本版本）。

### 8.2 多版本与 Editions

- 解析文件名/NFO 中的版本标签：`Director's Cut`、`Extended`、`Unrated`、`Theatrical`、`IMAX`、`Remastered`、`Final Cut`、`导演剪辑版`、`加长版`、`未删减`、`修复版` 等，写入每条路径的版本标注（`version_label`，解析失败回退文件名）。
- 现有 `version.prefer` 与分版本/合并逻辑保留；详情页版本选择/播放请求显示清晰标签（例如 `4K · Director's Cut`），并记住上次该条目的选择。
- 同一影片多版本不重复创建多余卡片：继续合并为同一 item 的多路径，详情页提供版本下拉；手动拆分版本能力保留。

### 8.3 人物页

- TMDB 匹配时保存 People 的 `tmdb_id`（`Person` 结构扩展 `{name, role, profile, tmdb_id}`），并在 items 更新时维护 `item_people(item_id, person_id, role, ord)` 索引（或先通过 JSON 查询，但为人物页建索引更稳）。
- 新增 `GET /api/local/person/{tmdb_id}`（或按姓名聚合）返回：
  - 人物照片/简介/生日/出生地（TMDB person details，可缓存 SQLite `person_cache`）；
  - 本库中出演/执导的作品（按类型/年份分组）。
- Flutter 新增 `/person/:id` 页面；详情页演职员点击从「搜索该人」升级为进入人物页（同时保留搜索其作品的入口）。

### 8.4 下一集 / 缺集提示

- 为本地剧集增加“下一集”计算：对每个观看进度中的 series，找第一集未看且未看完的 episode（按 season/episode 排序），Home 增加固定货架「接下来观看」（`nextup`）并可加入货架排序（兼容旧配置）。
- 缺集检测：保存 TMDB TV 的季/集总数（或季列表缓存），详情页在季选择/剧集列表提示“本季共 N 集，缺少 M 集/特别篇”，不阻塞播放；未匹配 TMDB 的剧集显示未知。
- 剧集详情页“更多来自本季”与 Season/Episode 排序逻辑复用现有接口。

### 8.5 后续（Phase 2，不在 vNext 强制范围）

- 元数据源 fallback/可切换（TVDB、AniDB、IMDb 线索、动画绝对集号与 TMDB episode group）；
- 智能合集/保存的筛选（smart collections/smart playlists）；
- 字幕/音轨/版本的跨设备偏好同步；
- DLNA/UPnP 与 FTP/SFTP 来源；把 OS 盘符挂载（rclone mount/OpenList WebDAV）做成设置项引导。

## 9. 数据迁移与兼容

- schema version 18 → 19：新表 `media_sources`、可选 `item_extras`、`item_people`/`person_cache`、`items.source_id` / `libraries.source_id` 默认 0（`item_subtitle_prefs` 已在 v18 完成）；现有本地库数据行为不变。
- `GET /api/local/items`、home、detail JSON 字段向后兼容；新增字段 omitempty。
- 旧 `openlist` 配置继续可用；首次进入媒体来源页可提示迁移为 OpenList 来源。
- 配置字段新增（非敏感部分可进 YAML，凭据优先 SQLite 加密/系统密钥）：

```yaml
sources: []                 # UI 管理的来源主要存 SQLite；此节保留启动引导/导入
scrape:
  proxy: ...
library:
  ...
playback:
  ...
```

## 10. 验收标准

1. 本地增加 SMB / WebDAV 来源后，可浏览、测试连接、扫描进库，并在首页/搜索出现；点击播放能在内置或外置播放器开始，拖动/快进（Range）正常。
2. OpenList 来源复用现有 token/映射，扫描远端目录并在播放时优先 302 直链；直链失败自动回退本地 Stream Bridge。
3. rclone 后端：本机有 rclone 时可直接选择已配置 remote，`rclone serve webdav` 自动启停；断开/重启后能重连。
4. 来源断开或凭据失效时：列表仍可看索引，播放提示明确；凭据不出现在日志/API/异常中。
5. Extras：带 `trailers/`、`extras/` 的本地目录出现预告片/花絮行并可播放；TMDB 预告片按钮可打开对应视频页。
6. Editions：同一影片的多版本文件显示 edition 标签并可切换播放；导演剪辑版不会被误合并丢失。
7. 人物页：点击演职员可打开人物页并列出本库相关作品。
8. Next Up/缺集：继续观看的剧集在 Home「接下来观看」正确排序；详情页显示缺集提示（有 TMDB 数据时）。
9. 旧库迁移无数据丢失，原有本地扫描、Emby 投屏、Trakt 同步、字幕优先级回归通过。
10. `.strm` 目录（本地或 OpenList 远端）可扫描入库，点击播放解析目标 URL，NFO/进度/Trakt 行为与普通视频一致；非法 URL 给出明确不可播放提示。

## 11. 实施拆分（建议）

| 阶段 | 内容 |
|---|---|
| M1 | 统一 `MediaSource` + SQLite v19 来源表 + Stream Bridge（local/WebDAV/SMB/OpenList）；来源设置页与浏览 |
| M2 | OpenList 一等来源迁移 + rclone `serve webdav` 适配；`.strm` 扫描/解析/播放；扫描进度/错误/取消；来源筛选与聚合 |
| M3 | 媒体库深度：本地 Extras + TMDB 预告片；Editions 标签与版本选择；Next Up/缺集 |
| M4 | 人物页与索引；性能压测（5k 条目/远程慢网/大文件 seek）；安全与凭据审计 |
| 后续 | NFS/DLNA/FTP、smart collections、备用元数据源、系统盘符挂载引导 |

## 12. 主要风险

- 第三方网盘协议经常变化，OpenList/rclone 适配层需可升级、可替换；失败时不影响本地来源。
- 远程流依赖网络延迟，4K remux seek 可能需 read-ahead 与更长超时；需真实 NAS/云盘压测。
- 只读来源与 NFO/海报导出逻辑边界需明确，避免扫描写脏远端目录。
- 凭据存储/导出脱敏是安全底线，评审必须覆盖日志、API 响应与错误路径。
