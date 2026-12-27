"use strict";
// Page language (Chinese / English). The Chinese text is the key: t() returns
// it unchanged in Chinese and looks it up in EN otherwise, so a missing
// translation shows Chinese instead of nothing. Loaded synchronously in
// <head> so every script can call t() while it builds the page.
//
// The language comes from a per-window override (header button), else the
// configured ui.language (cached from the last status), else the system.
// Changing it reloads the page, because labels are built once at load.
(function () {
  const OVERRIDE = "meowflix-lang";
  const CONFIGURED = "meowflix-lang-config";

  function normalize(v) {
    v = String(v || "").toLowerCase();
    if (v.startsWith("zh")) return "zh";
    if (v.startsWith("en")) return "en";
    return (navigator.language || "zh").toLowerCase().startsWith("zh") ? "zh" : "en";
  }
  function pick() {
    return normalize(localStorage.getItem(OVERRIDE) || localStorage.getItem(CONFIGURED) || "auto");
  }
  const lang = pick();
  document.documentElement.lang = lang === "zh" ? "zh-CN" : "en";

  const EN = {};

  // t translates a Chinese key; {0}, {1}, ... are replaced by args.
  window.t = function (zh, ...args) {
    let s = lang === "en" && EN[zh] !== undefined ? EN[zh] : zh;
    args.forEach((a, i) => { s = s.split("{" + i + "}").join(String(a)); });
    return s;
  };

  window.meowLang = {
    current: lang,
    EN,
    // setConfigured is called with ui.language from each status.
    setConfigured(v) {
      if (!v) return;
      const before = pick();
      localStorage.setItem(CONFIGURED, v);
      if (pick() !== before) location.reload();
    },
    // toggle switches zh <-> en for this window and reloads.
    toggle() {
      const next = lang === "zh" ? "en" : "zh";
      const base = normalize(localStorage.getItem(CONFIGURED) || "auto");
      if (next === base) localStorage.removeItem(OVERRIDE); else localStorage.setItem(OVERRIDE, next);
      location.reload();
    },
    // clearOverride drops the header choice after ui.language is saved.
    clearOverride() {
      if (localStorage.getItem(OVERRIDE) !== null) {
        localStorage.removeItem(OVERRIDE);
        if (pick() !== lang) location.reload();
      }
    },
  };

  // Translate the static markup (index.html, the locked page): text nodes
  // and placeholder / title / aria-label attributes whose text is a key.
  function translateDOM(root) {
    if (lang === "zh") return;
    const walker = document.createTreeWalker(root, NodeFilter.SHOW_TEXT);
    for (let n = walker.nextNode(); n; n = walker.nextNode()) {
      const raw = n.nodeValue, key = raw.trim();
      if (key && EN[key] !== undefined) n.nodeValue = raw.replace(key, EN[key]);
    }
    for (const el of root.querySelectorAll("[placeholder],[title],[aria-label]")) {
      for (const a of ["placeholder", "title", "aria-label"]) {
        const v = el.getAttribute(a);
        if (v && EN[v] !== undefined) el.setAttribute(a, EN[v]);
      }
    }
    if (EN[document.title] !== undefined) document.title = EN[document.title];
  }
  document.addEventListener("DOMContentLoaded", () => translateDOM(document.body));
})();

Object.assign(window.meowLang.EN, {
  // ---- header, navigation, static markup ----
  "向左翻页": "Scroll left", "向右翻页": "Scroll right",
  "资源库": "Library", "媒体来源": "Media source", "按类型": "Genres",
  "刮削": "Scraping", "添加媒体库": "Add library", "编辑媒体库": "Edit library",
  "媒体库目录与刮削设置保存在 SQLite 中（类似 tinyMediaManager）。": "Library folders and scraper settings are stored in SQLite (like tinyMediaManager).",
  "刮削设置": "Scraper settings", "留空保持不变": "leave empty to keep", "已配置，留空保持不变": "configured; leave empty to keep",
  "未配置": "not configured", "目录": "Folder", "浏览…": "Browse…",
  "自动": "Auto", "启用": "Enabled", "已启用": "enabled", "已停用": "disabled", "保存设置": "Save settings",
  "选择目录": "Choose folder", "磁盘": "Drives", "上一级": "Up", "选择此文件夹": "Choose this folder",
  "扫描": "Scan", "编辑": "Edit", "保存": "Save",
  "还没有媒体库，点击右上角添加。": "No libraries yet. Use Add library above.",
  "删除媒体库「{0}」？该库的索引数据也会删除。": "Delete library \"{0}\"? Its index data is deleted too.",
  "扫描已开始，可在「刮削」页查看进度。": "Scan started; see the Scraping tab for progress.",
  "路径不能为空": "Folder is required", "媒体库不存在": "Library not found", "启用刮削": "Enable scraping", "索引数据库": "Index database",
  "媒体目录、TMDB Key、NFO/图片等参数在「媒体库」页管理，保存在 SQLite 中":
    "Folders, TMDB key, NFO/artwork and other options are managed on the Libraries tab (stored in SQLite)",
  "相对配置文件所在目录": "relative to the config file",
  "TMDB API Key": "TMDB API key", "v4 token（eyJ…）或 v3 key；也可先用 TMDB 镜像": "v4 token (eyJ…) or v3 key; a TMDB mirror also works",
  "TMDB API 地址": "TMDB API base", "TMDB 图片地址": "TMDB image base", "TMDB 语言": "TMDB language",
  "留空使用官方地址；可填兼容 GitHub 加速的镜像": "Empty uses the official address; a mirror is allowed",
  "恢复官方地址": "Use official addresses",
  "写入 NFO": "Write NFO", "Emby/Jellyfin/Kodi 兼容的 .nfo": "Emby/Jellyfin/Kodi compatible .nfo",
  "代理": "Proxy", "跟随系统代理": "Follow system proxy", "不使用代理（直连）": "No proxy (direct)",
  "HTTP / HTTPS 代理": "HTTP / HTTPS proxy", "SOCKS5 代理": "SOCKS5 proxy",
  "跟随系统/环境变量代理；也可手动填写 HTTP 或 SOCKS5": "Use the system/environment proxy, or enter an HTTP / SOCKS5 proxy manually",
  "代理地址": "Proxy address", "HTTP/SOCKS5 手动代理时填写，支持 host:port": "Required for manual HTTP/SOCKS5 proxies; host:port is accepted",
  "复用已有 NFO": "Reuse existing NFO", "本地已有 .nfo 时直接使用其中信息，不再请求 TMDB；默认开启": "Use metadata from existing local .nfo files instead of querying TMDB; on by default",
  "请填写代理地址": "Enter a proxy address", "本地 NFO": "Local NFO",
  "本地入库": "Indexing locally", "写入 NFO / 图片": "Writing NFO / artwork",
  "正在扫描目录：已发现 {0} 个视频": "Scanning folders: {0} videos found",
  "正在本地入库：{0}/{1}": "Indexing locally: {0}/{1}",
  "下载图片": "Download artwork", "海报、背景图、剧照": "posters, fanart, episode stills", "开始扫描": "Start scan", "取消扫描": "Cancel scan", "空闲": "Idle",
  "只补缺失图片": "Fill missing artwork only", "正在补图": "Filling missing artwork", "补图完成": "Artwork backfill complete",
  "已处理 {0}/{1}，更新 {2}，失败 {3}，无可用图片 {4}": "Processed {0}/{1}; updated {2}; failed {3}; no artwork available {4}",
  "目录：{0}": "Folders: {0}", "索引：电影 {0} · 剧集 {1} · 单集 {2}": "Index: {0} movies · {1} shows · {2} episodes",
  "TMDB：{0}": "TMDB: {0}", "未配置": "not configured", "已配置": "configured",
  "正在扫描：{0} {1}/{2}，匹配 {3}，失败 {4}": "Scanning: {0} {1}/{2}, matched {3}, failed {4}",
  "上次扫描：共 {0}，匹配 {1}，失败 {2}": "Last scan: {0} items, matched {1}, failed {2}",
  "扫描目录": "Scanning folders", "匹配 TMDB": "Matching TMDB", "写入元数据": "Writing metadata", "扫描中": "Scanning",
  "正在扫描目录：已扫描 {0} 个目录": "Scanning folders: {0} read",
  "，跳过 {0} 个无视频目录": ", skipped {0} folders without videos",
  "已找到 {0} 个条目，跳过 {1} 个无视频目录": "Found {0} items; skipped {1} folders without videos",
  "找到 {0} 个条目，跳过 {1} 个无视频目录": "Found {0} items; skipped {1} folders without videos",
  "正在匹配 TMDB：{0}/{1}，匹配 {2}，失败 {3}": "Matching TMDB: {0}/{1}, matched {2}, failed {3}",
  "正在写入元数据：{0}/{1}": "Writing metadata: {0}/{1}",
  "读取本地 NFO": "Reading local NFO",
  "正在读取本地 NFO：{0}/{1}": "Reading local NFO: {0}/{1}",
  "已扫描 {0} 个目录": "{0} folders read", "扫描完成": "Scan complete", "查看扫描进度": "View scan progress",
  "匹配项": "Matches",
  "按 TMDB 匹配状态筛选；点击条目可手动重新匹配":
    "Filter by TMDB match status; click an item to search again", "未匹配": "Unmatched", "自动匹配": "Auto", "手动匹配": "Manual", "匹配失败": "Failed",
  "手动匹配：{0}": "Match manually: {0}", "输入片名搜索 TMDB": "Search TMDB by title",
  "或直接输入 TMDB 编号": "or enter a TMDB ID", "按编号识别": "Identify by TMDB ID", "请输入 TMDB 编号": "Enter a TMDB ID",
  "识别错误或未匹配时，可搜索正确片名，或填 TMDB 编号（类型需与上面的电影/剧集一致）。":
    "If it was matched wrong or not at all, search the correct title or enter a TMDB ID (the type must match Movie/Show above).",
  "更多操作": "More actions", "已收藏": "Favorited", "收藏": "Favorite", "取消收藏": "Remove favorite",
  "已加入收藏": "Added to favorites", "已取消收藏": "Removed from favorites", "操作失败：": "Failed: ",
  "识别…": "Identify…", "刷新元数据": "Refresh metadata", "正在刷新元数据…": "Refreshing metadata…",
  "元数据已刷新": "Metadata refreshed", "刷新失败：": "Refresh failed: ", "我的收藏": "Favorites", "识别中…": "Identifying…",
  "识别元数据": "Identifying metadata", "已转入后台识别": "Identification moved to the background",
  "识别完成": "Identification finished", "识别失败：": "Identification failed: ",
  "标记为已播放": "Mark as played", "标记为未播放": "Mark as unplayed",
  "已标记为已播放": "Marked as played", "已标记为未播放": "Marked as unplayed",
  "风格": "Genres", "章节": "Chapters", "章节 {0}": "Chapter {0}",
  "Trakt 同步": "Trakt sync", "未连接": "Not connected", "已连接": "Connected", "同步出错": "Sync error",
  "已保存（留空不修改）": "Saved (leave empty to keep)", "连接 Trakt": "Connect Trakt", "断开连接": "Disconnect",
  "等待授权…": "Waiting for authorization…", "请稍候…": "Please wait…", "Trakt 已连接": "Trakt connected",
  "已断开 Trakt": "Trakt disconnected",
  "使用自定义 Client ID": "Use a custom Client ID",
  "请输入自定义 Client ID": "Enter a custom Client ID",
  "Client Secret（可选，旧应用）": "Client Secret (optional, legacy apps)",
  "回调地址 Redirect URI": "Redirect URI",
  "回调地址 Redirect URI：": "Redirect URI: ",
  "等待浏览器授权…": "Waiting for authorization in the browser…",
  "未返回授权地址": "No authorization URL returned",
  "授权等待超时，请重试": "Authorization timed out; try again",
  "本地库的播放进度与已看记录同步到 Trakt（单向，仅本地库；投屏由 Emby 服务器自行同步）":
    "Sync local-library playback progress and watched history to Trakt (one-way, local library only; casting is synced by the Emby server itself)",
  "本地库与 Trakt 双向同步已看状态、播放进度与个人评分（投屏由 Emby 服务器自行同步）":
    "Two-way sync of watched state, playback progress and personal ratings between the local library and Trakt (casting is synced by the Emby server itself)",
  "双向同步": "Two-way sync", "启用双向同步": "Enable two-way sync", "同步间隔": "Sync interval",
  "5 分钟": "5 minutes", "15 分钟": "15 minutes", "30 分钟": "30 minutes", "60 分钟": "60 minutes", "仅手动": "Manual only",
  "进度策略": "Progress policy", "已看策略": "Watched policy", "评分策略": "Rating policy",
  "保留进度最远": "Furthest progress", "取最新": "Latest", "以本机为准": "Prefer local",
  "以 Trakt 为准": "Prefer Trakt", "每次询问": "Ask each time", "已看优先": "Watched wins",
  "保存同步设置": "Save sync settings", "立即同步": "Sync now", "确认首次同步": "Confirm initial sync",
  "本地库未启用": "Local library not enabled", "同步已启用": "Sync enabled", "同步已停用": "Sync disabled",
  "同步中…": "Syncing…", "需要首次同步确认": "Initial sync needs confirmation",
  "上次同步：{0}": "Last sync: {0}", "上次同步：尚未同步": "Last sync: never",
  "待推送：{0}": "Pending: {0}", "待确认冲突：{0}": "Pending conflicts: {0}", "待补齐：{0}": "Backfill candidates: {0}",
  "已开始同步": "Sync started", "已确认首次同步": "Initial sync confirmed", "同步设置已保存": "Sync settings saved",
  "同步设置加载失败，请重试": "Failed to load sync settings; please retry",
  "重试加载同步设置": "Retry loading sync settings",
  "同步设置尚未加载，请重试": "Sync settings are not loaded yet; please retry",
  "扫描缺失数据": "Scan missing metadata",
  "扫描缺失数据：{0}/{1}，已修复 {2}": "Missing metadata: {0}/{1}, repaired {2}",
  "缺失数据扫描完成，修复 {0} 条": "Missing-metadata scan finished; repaired {0}",
  "缺失数据扫描完成，处理 {0} 条，修复 {1} 条": "Missing-metadata scan finished; checked {0}, repaired {1}",
  "没有发现缺失的媒体数据": "No missing media metadata found",
  "缺失数据扫描失败：": "Missing-metadata scan failed: ",
  "已开始扫描缺失数据": "Started scanning for missing metadata",
  "{0}/{1} · {2}%": "{0}/{1} · {2}%",
  "正在读取文件路径…": "Reading file path…", "没有可用的文件路径": "No file path available",
  "没有符合条件的条目。": "No matching items.",
  "匹配已更新。": "Match updated.", "关闭窗口": "Close",
  "按类型货架": "Genre shelves",
  "首页显示「按类型」胶囊和类型货架；关闭后只保留继续观看、最近添加、高分推荐":
    "Show genre chips and shelves on the home page; when off, keep continue watching, recently added and top rated",
  "指定类型": "Genres to show",
  "每行一个类型，如：动作、剧情；留空则自动选择最常见的类型":
    "One genre per line, e.g. Action, Drama; leave empty to pick the most common ones",
  "类型：{0}": "Genre: {0}", "全部": "All",
  "继续观看": "Continue watching", "最近添加": "Recently added", "高分推荐": "Top rated",
  "最近观看": "Recently watched", "正在加载最近观看…": "Loading recently watched…",
  "还没有最近观看记录。": "Nothing watched recently.",
  "本地刮削库为空，请先在命令行运行 meowflix scrape。": "The local library is empty. Run meowflix scrape first.",
  "本地库播放将在下一步开放": "Playing from the local library comes in the next step",
  "该条目没有可用文件": "This item has no playable file",
  "本地刮削库未启用或不可用": "The local library is disabled or unavailable",
  "无效的图片参数": "Invalid image parameters", "图片获取失败": "Image fetch failed",
  "无效的条目 ID": "Invalid item id", "第 {0} 季": "Season {0}",
  "启动、更新与运行方式": "Startup, updates and run mode",
  "媒体目录、刮削与首页外观": "Folders, scraping and home appearance",
  "播放器与播放行为": "Player and playback",
  "串流插件连接与状态": "Streaming plugin and status",
  "直接编辑 YAML 配置": "Edit the YAML config",
  "版本、项目与致谢": "Version, project and credits", "未选择": "None selected",
  "关于": "About", "项目": "Project", "配置文件": "Config file", "发布页": "Releases",
  "致谢": "Credits", "许可": "License",
  "本地媒体库 · TMDB 刮削 · Emby 串流插件": "Local library · TMDB scraping · Emby streaming plugin",
  "影视元数据与图片由 TMDB 提供；设置窗口使用 Microsoft Edge WebView2；应用由 Go 与开源组件驱动。":
    "Metadata and artwork are provided by TMDB; the settings window uses Microsoft Edge WebView2; the app is powered by Go and open-source components.",
  "MeowFlix 以 MIT 许可证发布。TMDB 数据的使用需遵守 TMDB 的使用条款。":
    "MeowFlix is released under the MIT License. TMDB data is subject to TMDB's terms of use.",
  "第 {0} 季 第 {1} 集": "Season {0} Episode {1}", "至今": "Present",
  "主页": "Home", "电影": "Movies", "剧集": "TV Shows", "设置": "Settings", "搜索": "Search",
  "搜索电影、剧集…": "Search movies, shows…",
  "切换明亮 / 暗色": "Switch light / dark", "切换语言": "Switch language",
  "正在本机播放": "Playing on this PC",
  "上一集": "Previous", "暂停 / 继续": "Pause / resume", "停止": "Stop", "下一集": "Next",
  "版本": "Version", "· 配置文件：": "· Config file:", "运行方式": "Start methods", "后台运行方式": "Background start",
  "更新": "Updates", "尚未检查。": "Not checked yet.", "检查更新": "Check for updates",
  "立即更新": "Update now", "发布页": "Release page", "更新说明": "Release notes",
  "YAML 编辑": "YAML editor", "撤销修改": "Discard changes", "保存并应用": "Save and apply",
  "直接编辑配置文件原文（保留注释）。保存前会校验，校验不通过不会写入。":
    "Edit the config file as text (comments are kept). It is validated before saving and never written if invalid.",
  "重新读取": "Reload",
  "请从程序打开设置页": "Open the settings page from the program", "MeowFlix 设置": "MeowFlix Settings",
  "双击 meowflix.exe，或在托盘图标菜单中选择「打开设置」。": "Double-click meowflix.exe, or choose \"Open settings\" in the tray icon menu.",
  "为了安全，设置页不能通过直接输入地址访问。打开的链接只能使用一次。":
    "For security, the settings page cannot be opened by typing its address. Each link works only once.",

  // ---- status ----
  "启动中": "Starting", "运行中": "Running", "连接失败，稍后重试": "Connection failed, retrying",
  "配置有误": "Config error", "已停止": "Stopped", " · 播放中": " · Playing", "无法连接": "Unreachable",
  "配置已更新，将在当前播放结束后生效。": "Config updated; it applies when the current playback ends.",
  "新版本已安装，将在当前播放结束后重启。": "Update installed; restarting when the current playback ends.",
  "正在下载并安装更新…": "Downloading and installing the update…",
  "检查/安装更新失败：": "Update check / install failed: ",
  "发现新版本 {0}（当前 {1}）": "New version {0} available (current {1})",
  "已是最新版本（{0}，最新发布 {1}）": "Up to date ({0}; latest release {1})",
  "。": ". ",
  "下载并安装新版本？安装后程序会自动重启（正在播放时会等播放结束）。":
    "Download and install the new version? MeowFlix restarts afterwards (after the current playback, if any).",
  "会话已过期": "Session expired",

  // ---- settings form: sections ----
  "媒体服务器": "Media server", "播放器": "Players", "播放策略": "Playback",
  "openlist 网盘直连": "openlist cloud direct link", "字幕与版本偏好": "Subtitle & version preferences",
  "界面与托盘": "Interface & tray", "自动更新": "Auto update", "日志": "Logging",
});
Object.assign(window.meowLang.EN, {
  // ---- settings form: fields ----
  "类型": "Type", "服务器地址": "Server address", "必须以 http:// 或 https:// 开头": "Must start with http:// or https://",
  "用户名": "Username", "密码": "Password", "显示": "Show",
  "可选。只填 API Key 时无法作为投放目标，建议用用户名+密码":
    "Optional. With only an API key this PC cannot be a cast target; use username + password.",
  "设备名": "Device name", "在网页「播放到」列表中显示的名字": "Name shown in the web client's \"Play On\" list",
  "跳过证书校验": "Skip TLS verification", "仅自签名证书时开启": "Only for self-signed certificates",
  "默认播放器": "Default player",
  "mpv 支持全部遥控；vlc / mpc-hc 支持大部分；potplayer / generic 仅启动+停止":
    "mpv supports every remote control; vlc / mpc-hc most of them; potplayer / generic only start + stop",
  "builtin 为内置播放器（桌面壳使用，默认）；mpv 支持全部遥控；vlc / mpc-hc 支持大部分；potplayer / generic 仅启动+停止":
    "builtin is the embedded player (used by the desktop shell, default); mpv supports every remote control; vlc / mpc-hc most of them; potplayer / generic only start + stop",
  "全屏启动": "Start fullscreen", "可执行文件路径": "Player executables",
  "完整路径，例如 C:\\Green\\mpv\\mpv.exe": "Full path, e.g. C:\\Green\\mpv\\mpv.exe",
  "按路径选择播放器": "Player by path",
  "媒体路径包含任一关键字时使用指定播放器，关键字用逗号分隔": "Use this player when the media path contains any keyword (comma-separated)",
  "+ 添加": "+ Add", "路径映射": "Path mapping",
  "服务器路径前缀": "Server path prefix", "本地路径前缀": "Local path prefix",
  "NAS 已挂载到本机时，把服务器路径换成本地路径直接读盘": "When the NAS is mounted on this PC, map server paths to local paths and read from disk",
  "校验本地文件存在": "Check that local files exist", "强制本地磁盘前缀": "Force local disk prefixes",
  "每行一个": "One per line", "直连 URL 域名": "Direct URL hosts",
  "strm/http 源命中这些关键字时，播放器直连该 URL。每行一个": "For strm/http sources matching these keywords, the player opens the URL directly. One per line",
  "播放器单实例": "Single player instance",
  "自动播放下一集": "Auto-play next episode",
  "仅内置播放器生效；默认关闭，播完剧集时提示是否继续": "Built-in player only; off by default — asks whether to continue when an episode ends",
  "openlist 地址": "openlist address", "留空关闭。例：http://192.168.31.10:5255": "Leave empty to disable. e.g. http://192.168.31.10:5255",
  "openlist 路径前缀（可空）": "openlist path prefix (may be empty)",
  "字幕关键字优先级": "Subtitle keyword priority", "多版本关键字优先级": "Version keyword priority",
  "越靠前越优先，每行一个": "Higher lines win. One per line",
  "界面风格": "Theme", "跟随系统": "Follow system", "明亮": "Light", "暗色": "Dark",
  "右上角 ◐ 按钮可在本窗口临时切换": "The ◐ button at the top right switches it for this window",
  "首页背景": "Home background", "跟随海报": "Follow artwork", "深色": "Dark", "浅色": "Light",
  "本地媒体库首页封面渐变的颜色；跟随海报会使用封面主色": "Gradient colour on the local library home; Follow artwork samples the poster",
  "最小化": "Minimize", "最大化": "Maximize", "关闭": "Close", "还原": "Restore",
  "常规": "General", "播放": "Playback", "Emby 插件": "Emby plugin", "高级": "Advanced",
  "启用 Emby 串流插件": "Enable Emby casting plugin",
  "关闭后不连接 Emby；本地媒体库和本地播放器照常使用": "When off, MeowFlix does not connect to Emby; the local library and local player keep working",
  "Emby 串流插件": "Emby casting plugin",
  "启用后，网页端「Play On」会把播放投到本机。插件停用或连接失败时，本地媒体库仍可扫描、浏览和用本地播放器播放。": "When enabled, Play On in the web client casts playback to this PC. If the plugin is off or cannot connect, the local library still scans, browses and plays in the local player.",
  "未启用": "Disabled", "启动中": "Starting", "连接中": "Connecting", "已连接": "Connected", "连接失败": "Connection failed",
  "首页外观": "Home appearance", "类型货架": "Genre shelves", "顶部渐变": "Top gradient",
  "关闭后首页顶栏使用纯色，不再向下渐变过渡。": "Uses a solid header colour instead of fading into the artwork.",
  "侧边栏类型": "Sidebar genres",
  "勾选后显示在侧边栏的类型列表；默认不显示。": "Selected genres appear in the side rail; none are shown by default",
  "还没有类型数据，请先扫描媒体库。": "No genres yet; scan the library first",
  "收起 / 展开导航": "Collapse / expand navigation",
  "跟随海报会从封面主色生成渐变；深色 / 浅色使用固定底色。": "Follow artwork samples the poster colour; Dark / Light use a fixed background",
  "类型来自刮削结果；关闭货架不会删除数据。": "Genres come from scraping; turning shelves off keeps the data",
  "保存外观": "Save appearance",
  "导航栏位置": "Navigation", "顶部": "Top", "侧边": "Side",
  "侧边导航会显示媒体库设置入口": "The side navigation also shows a media library settings entry",
  "媒体库设置": "Library settings",
  "界面语言": "Language", "中文": "中文 (Chinese)", "右上角 文/A 按钮可在本窗口临时切换": "The 文/A button at the top right switches it for this window",
  "显示托盘图标": "Show tray icon", "仅 Windows。以服务方式运行时不显示": "Windows only. Not shown when running as a service",
  "图标样式": "Icon style", "托盘图标和本页图标，保存后立即切换": "Tray and page icon; switches as soon as you save",
  "经典": "Classic", "屏幕猫": "Screen cat", "线条": "Line", "夜猫": "Night cat",
  "启用设置页": "Enable settings page", "关闭后只能编辑配置文件来修改设置": "When off, settings can only be changed in the config file",
  "设置页监听地址": "Settings page address", "只能是本机回环地址，如 127.0.0.1:18096": "Loopback addresses only, e.g. 127.0.0.1:18096",
  "定期检查更新": "Check for updates periodically", "自动安装": "Install automatically",
  "发现新版本后自动下载安装，空闲时重启": "Download and install new versions automatically; restart when idle",
  "检查间隔（小时）": "Check interval (hours)", "包含预发布版本": "Include pre-releases", "下载镜像": "Download mirror",
  "GitHub 加速前缀，如 https://ghfast.top/ ；也可用含 {url} 的模板。留空直连 GitHub。下载内容始终校验 SHA256":
    "GitHub proxy prefix such as https://ghfast.top/, or a template containing {url}. Empty downloads from GitHub directly. Downloads are always SHA256-verified",
  "仓库": "Repository", "API 地址": "API address",
  "默认 https://api.github.com ，可换成兼容的代理": "Default https://api.github.com; any compatible proxy works",
  "级别": "Level", "日志文件": "Log file", "留空输出到控制台": "Empty logs to the console",
  "当前由环境变量覆盖；这里保存的是配置文件中的值": "Currently overridden by an environment variable; this saves the config file value",
  "还没有配置文件。填写下面的设置并保存即可创建。": "No config file yet. Fill in the settings below and save to create it.",
  "配置文件无法解析，表单显示的是默认值。请在「YAML 编辑」中修正：\n": "The config file cannot be parsed; the form shows defaults. Fix it in the YAML editor:\n",
  "已保存。": "Saved.", "保存失败：": "Save failed: ", "读取失败：": "Read failed: ",
});
Object.assign(window.meowLang.EN, {
  // ---- start methods ----
  "当前以 Windows 服务运行（开机即运行，无需登录；为 Emby 串流插件提供后台服务；服务模式下没有托盘图标）。":
    "Running as a Windows service (starts at boot without login; provides the background service for the Emby streaming plugin; no tray icon in service mode).",
  "当前以普通进程运行（双击 meowflix.exe 或 2-启动.bat 启动）。以下选项控制 MeowFlix 后台守护进程（Emby 串流插件依赖它运行）；本地资源库和本地播放不依赖 Emby 插件。开机自启与 Windows 服务二选一。":
    "Running as a normal process (meowflix.exe or 2-启动.bat). These options control the MeowFlix background daemon that the Emby streaming plugin depends on; the local library and local playback do not depend on the Emby plugin. Use autostart or the Windows service, not both.",
  "开机自启": "Autostart", "已开启": "On", "已开启（指向其他位置）": "On (points to another install)", "未开启": "Off",
  "登录 Windows 后自动在后台运行守护进程（Emby 插件依赖它提供串流），不显示控制台窗口。无需管理员权限。":
    "Starts the background daemon (which the Emby plugin uses for streaming) after sign-in, without a console window. No admin rights needed.",
  "开启": "Turn on", "关闭": "Turn off",
  "这条开机自启指向另一处安装：\n": "This autostart entry points to another install:\n", "\n确定移除？": "\nRemove it?",
  "已安装 Windows 服务，二者择一": "The Windows service is installed; use one or the other",
  "Windows 服务": "Windows service", "未安装": "Not installed", "（指向其他位置）": " (points to another install)",
  "正在启动": "Starting", "正在停止": "Stopping",
  "开机即运行守护进程（Emby 插件依赖它提供串流），无需登录；适合常开的电脑。安装/启动/卸载需要管理员权限（会弹出 UAC 确认）。":
    "Starts the background daemon (used by the Emby plugin for streaming) at boot without login; good for always-on PCs. Install / start / uninstall need admin rights (UAC prompt).",
  "安装并启动": "Install and start", "启动": "Start", "卸载": "Uninstall",
  "将弹出管理员权限确认。安装后服务会接替当前进程运行，设置页会自动重新打开。继续？":
    "A UAC prompt will appear. The service then takes over from this process and the settings page reopens. Continue?",
  "将弹出管理员权限确认，服务会接替当前进程运行。继续？": "A UAC prompt will appear and the service takes over from this process. Continue?",
  "停止 Windows 服务？": "Stop the Windows service?", "卸载 Windows 服务？": "Uninstall the Windows service?",
  "后台守护进程会随之停止。": " The background daemon stops with it.",
  "桌面快捷方式": "Desktop shortcut", "已创建": "Created", "未创建": "Not created", "创建": "Create", "删除": "Delete",
  "双击快捷方式打开本页；后台守护进程未运行时会先启动。": "Double-click it to open this page; the background daemon starts first if it is not running.",
  "（服务模式下创建在公共桌面）": " (created on the public desktop in service mode)",

  // ---- library ----
  "正在加载媒体库…": "Loading the library…", "正在加载…": "Loading…", "加载失败：": "Load failed: ",
  "无法读取媒体库。": "Cannot read the library.", "前往设置检查服务器连接": "Check the server connection in Settings",
  "媒体库里还没有电影或剧集。": "The library has no movies or shows yet.",
  "查看全部 ›": "See all ›", "全部媒体库": "All libraries", "媒体库": "Library", "排序": "Sort",
  "最新添加": "Recently added", "最新上映": "Newest releases", "名称": "Name", "评分最高": "Top rated", "年份": "Year",
  "共 {0} 部": "{0} titles", "共 {0} 项": "{0} items", "加载更多": "Load more", "已全部加载": "All loaded",
  "合集": "Collections", "共 {0} 个合集": "{0} collections", "还没有合集。": "No collections yet.", "合集：": "Collection: ",
  "这个合集里还没有已入库的影片。": "No indexed movies in this collection yet.",
  "输入关键字搜索电影和剧集。": "Type a keyword to search movies and shows.", "搜索中…": "Searching…",
  "聚合搜索": "All results", "返回": "Back", "剧": "Shows", "集": "Episodes", "演职人员": "People",
  "没有找到「{0}」相关的内容。": "Nothing found for \"{0}\".", "搜索：{0}": "Search: {0}",
  "▶ 播放": "▶ Play", "▶ 继续播放（{0}）": "▶ Resume ({0})", "从头播放": "Play from start", "详情": "Details", "识别影片": "Identify",
  "文件位置": "File location", "复制": "Copy", "已复制": "Copied", "复制失败": "Copy failed",
  "{0} 小时 {1} 分钟": "{0} h {1} min", "{0} 分钟": "{0} min", "已完结": "Ended", "连载中": "Continuing",
  " · {0} 集未看": " · {0} unwatched", "✓ 已看": "✓ Watched", "看到 ": "At ",
  "媒体服务器": "Media server",
  "默认服务器（配置文件）": "Default server (config file)",
  "Emby 服务器": "Emby servers",
  "可保存多个服务器并选择当前使用的一个；配置文件里的「媒体服务器」作为默认项":
    "Save multiple servers and choose the active one; the media-server section in the config file is the default",
  "可保存多个服务器；切换时会把该服务器的配置写入配置文件，作为默认值":
    "Save multiple servers; switching writes that server into the config file as the default",
  "添加服务器": "Add server", "编辑服务器": "Edit server", "默认（配置文件）": "Default (config file)",
  "尚未配置服务器地址": "No server address configured", "使用": "Use", "使用中": "Active",
  "请填写服务器地址": "Enter the server address", "删除这个服务器？": "Delete this server?",
  "正在切换服务器…": "Switching server…", "操作失败：": "Failed: ",
  "已设置，留空保持不变": "Set; leave blank to keep", "可选": "Optional",
  "已保存": "Saved", "已删除": "Deleted",
  "设为默认": "Set as default", "默认": "Default", "服务器": "Servers", "配置文件": "Config file",
  "切换导航位置": "Switch navigation layout", "切换到顶部导航": "Switch to top navigation",
  "切换到侧边导航": "Switch to side navigation", "已切换到顶部导航": "Switched to top navigation",
  "已切换到侧边导航": "Switched to side navigation",
  "演职人员": "Cast", "导演": "Director", "编剧": "Writer", "创作者": "Creator", "故事": "Story",
  "版本": "Version", "音频": "Audio", "（默认）": "(default)", "音轨 {0}": "Track {0}",
  "出品：": "Studios: ", "播放": "Play",
  "已在本机播放器中开始播放": "Started playing in the local player", "播放失败：": "Playback failed: ",
  "第 {0}/{1} 项 · ": "Item {0}/{1} · ",

  // ---- AI access ----
  "AI 接入": "AI access", "MCP、CLI 与局域网": "MCP, CLI and LAN",
  "把本地媒体库与播放能力开放给 AI 客户端（CLI / MCP）。需先开启「开启 AI 功能」；播放与局域网还需显式打开，均默认关闭。":
    "Expose the local library and playback to AI clients (CLI / MCP). Turn on \"Enable AI features\" first; playback and LAN access are also opt-in and off by default.",
  "MCP 端点": "MCP endpoint",
  "CLI 与 MCP 用法": "CLI and MCP usage",
  "未启用 TLS，局域网流量为明文。建议同时配置 tls_cert 与 tls_key。":
    "TLS is off, so LAN traffic is plaintext. Configure tls_cert and tls_key as well.",
  "复制 MCP 地址": "Copy MCP URL", "复制 token": "Copy token", "重新生成 token": "Regenerate token",
  "已复制 MCP 地址": "MCP URL copied", "已复制 token": "Token copied",
  "复制失败，请手动选择": "Copy failed; select the text manually",
  "已生成新的 token，点「保存并应用」后生效": "New token generated; click Save and apply to use it",
  "监听地址为 0.0.0.0 时，请把端点里的 <局域网 IP> 换成本机实际地址。":
    "With a 0.0.0.0 listener, replace <LAN IP> in the endpoint with this machine's actual address.",
  "局域网 IP": "LAN IP",
  "开启 AI 功能": "Enable AI features",
  "开启后 AI 可通过 meowflix CLI 访问媒体库，并可读取本机 Coding Agent 的 skills 配置；关闭时 CLI 会提示先开启":
    "Lets AI access the library through the meowflix CLI and read the coding agents' skills configuration; when off, the CLI asks you to enable it first",
  "允许 AI 控制播放": "Allow AI to control playback",
  "开启后 MCP / CLI 可暂停、继续、跳转或发起播放；关闭时只读工具照常":
    "When on, MCP / CLI can pause, resume, seek or start playback; read-only tools work either way",
  "启用局域网监听": "Enable LAN listener",
  "开启后局域网设备可用独立 token 访问 agent API 与 MCP":
    "When on, LAN devices can reach the agent API and MCP with a separate token",
  "监听地址": "Listen address",
  "形如 0.0.0.0:18097；启用局域网时必填": "Such as 0.0.0.0:18097; required when LAN is on",
  "局域网 token": "LAN token",
  "启用局域网时必填；可点下方重新生成": "Required when LAN is on; regenerate below if needed",
  "TLS 证书": "TLS certificate", "TLS 私钥": "TLS private key",
  "证书与私钥必须成对配置；留空走明文 HTTP": "Certificate and key must be configured together; empty means plaintext HTTP",
  "证书与私钥必须成对配置": "Certificate and key must be configured together",
  "允许局域网播放": "Allow LAN playback",
  "还需同时开启「允许 AI 控制播放」，否则局域网写操作返回 playback_disabled":
    "Requires \"Allow AI to control playback\" too, otherwise LAN writes return playback_disabled",
  "允许的 Origin": "Allowed origins",
  "每行一个；留空则拒绝一切带 Origin 的浏览器请求。非浏览器客户端通常不带 Origin":
    "One per line; empty rejects every browser request carrying an Origin. Non-browser clients usually send none",

  "跳过片头片尾": "Skip intro & outro", "跳过片头": "Skip intro", "跳过片尾": "Skip outro",
  "自动跳过片头": "Auto-skip intro", "自动跳过片尾": "Auto-skip outro",
  "使用在线片头库": "Use online intro database",
  "关闭后仍可在播放条手动跳过": "Manual skip in the now-playing bar still works when off",
  "IntroDB；失败时静默回退，不影响本地章节与手动标记": "IntroDB; failures fall back silently to chapters and manual markers",
  "在线片头库地址": "Online intro database URL",
  "留空使用默认 https://api.introdb.app": "Empty uses https://api.introdb.app",
  "编辑片头片尾": "Edit intro/outro", "片头开始": "Intro start", "片头结束": "Intro end",
  "片尾开始": "Outro start", "片尾结束": "Outro end", "手动": "Manual", "章节": "Chapters", "在线": "Online",
  "留空表示清除手动值（恢复自动来源）；支持秒数或 mm:ss": "Empty clears the manual value (falls back to automatic sources); seconds or mm:ss",
  "片头": "Intro", "片尾": "Outro",
});
