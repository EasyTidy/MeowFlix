# 库页工具栏与媒体库来源：五项改动设计

日期：2026-12-12

## 意图

本地库和 Emby 的日常浏览体验补齐：来源菜单显示可读的名称与图标、排序/筛选覆盖 Emby 常用维度、视图支持横竖两种卡片排列、提供按当前筛选随机播放的入口。

## 目标

1. 来源菜单：配置文件里的 Emby 服务器优先显示服务器名，取不到名字时才显示地址。
2. 来源图标：媒体库模式下优先显示服务器头像/splashscreen；没有图片时显示 Emby/Jellyfin/Plex 的字母徽标；本地库保持现有媒体库图标。
3. 排序新增：播放时长、上次播放日期。
4. 筛选新增：播放状态（未看 / 观看中 / 已看）、官方分级（PG-13 / R 等）。
5. 视图切换：竖版 2:3 海报网格 ↔ 横版 16:9 宽卡片网格（替换现在的网格/列表）。
6. 随机播放：工具栏加随机按钮，按当前筛选随机选一部并立即播放。

## 非目标

- 不引入 Emby/Jellyfin/Plex 的官方 logo 素材，只用字母/文字徽标。
- Emby 来源下的随机播放先在已加载条目中随机（本地库使用服务端整库随机）。
- 不做分级的多地区切换，默认取 US 分级（TMDB release_dates / content_ratings）。

## 实现方案

### 1. Emby 服务器名称

- 守护进程新增 `EmbyServerName(id)`：对目标服务器请求 `/System/Info/Public` 读取 `ServerName`（无需登录），带 5 秒超时与缓存。
- `GET /api/emby/servers` 响应增加 `config_name` 与 `config_type`；已保存服务器继续用 `name` / `type`。
- 来源菜单：配置文件服务器显示 `config_name`，为空时回退 `config_address`。

### 2. 来源图标

- 媒体库模式：`/api/emby/servers/{id}/image`（id=0 为配置文件服务器）按以下顺序取图，圆形裁剪到 24px：
  1. **用户头像**（`/Users/{uid}/Images/Primary`）；
  2. **服务器 splashscreen**（`/Branding/Splashscreen`）；
  3. **favicon**（`/favicon.ico`）；
  4. 都没有时显示类型字母徽标（E / J / P），颜色用 `raised` 底 + `textPrimary`。
- 现有的 `EmbyServerImage` 顺序是 splashscreen → 用户头像，需要改成头像优先，并新增 favicon 一步。Emby/Jellyfin 的 favicon 是 ICO：daemon 侧解析 ICO（PNG 负载直接用；BMP 负载转成 PNG）后以 `image/png` 返回，Flutter 端只负责 `Image.memory`。
- 本地库模式：继续用 `Icons.video_library_outlined`。
- 实现在 `_ToolIcon` 旁新增 `_SourceIcon`，保持同样的 40×40 热区与悬浮态。

### 3. 排序：播放时长 / 上次播放

- `scrape.Sort` 增加 `SortRuntime`、`SortLastPlayed`。
- `runtime` 直接排序（0 排最后）；`last played` 使用 `play_history.updated_at` LEFT JOIN，未播放的排在最后。
- `/api/local/items` 解析 `sort=runtime|lastplayed`；工具栏排序菜单补两项；`browse.sort` 持久化接受新值。

### 4. 筛选：播放状态 / 官方分级

**播放状态**：`scrape.Query.PlayStatus`（`unplayed | progress | played`），SQL 用 `play_history` 判定：
- unplayed：无记录或 position=0；
- progress：0 < position < duration×0.95；
- played：position ≥ duration×0.95。

**官方分级**：
- `items` 增加 `certification TEXT NOT NULL DEFAULT ''`，schema 版本 +1。
- TMDB 详情请求追加 `release_dates`（电影）/ `content_ratings`（剧集），解析 US 分级写入 `Item.Certification`；更新 `movieDetail`/`tvDetail` 与匹配写入路径。
- 新增回填 `BackfillCertifications`（启动后与扫描后各跑一次，最多 500 条），旧库无需手动重扫也能逐步补齐。
- `GET /api/local/certifications` 返回库内出现过的分级值；筛选弹窗加「分级」下拉；`Query.Certification` 精确匹配。
- 分级口径：电影取 `release_dates[US].certification`，剧集取 `content_ratings[US].rating`；为空表示未分级（不参与筛选）。

### 5. 视图：竖版 / 横版

- 移除列表视图，改为两档：竖版（现有 2:3 `MediaCard`）与横版（16:9 `MediaCard(wide: true)`，使用现有 `LumenWideCard`）。
- 横版网格：每行 4 个（按内容宽度自适应），卡片宽度约 300，间距沿用 `meowGridDelegate` 的规则改造；底部同样懒加载。
- 视图选择只存在页面状态（不持久化），保持与设计稿一致的两个图标按钮。

### 6. 随机播放

- 本地库：新增 `GET /api/local/random`，接受与 `/api/local/items` 相同的筛选/sort 无关参数（kind/genre/year/rating/certification/played/favorite），`ORDER BY RANDOM() LIMIT 1` 返回一个 `localItem`；空库返回 404。
- 前端工具栏加随机按钮（shuffle 图标，文案「随机播放」）；点击后：
  - 本地来源：调用 `/api/local/random`，`playMedia` 立即播放；无结果时 SnackBar 提示。
  - Emby 来源：从当前已加载的 `GridState.items` 中随机取一条并播放。
- 随机不受当前排序影响，但遵循筛选条件。

## 影响面

- Go：`pkg/scrape`（排序、筛选、分级字段与回填）、`internal/ui`（新路由与响应字段）、`internal/daemon`（服务器名、随机、回填）、schema 迁移。
- Flutter：`browse_page.dart` 工具栏、`top_nav.dart` 来源图标、`media_source`/`local_source` 查询字段、i18n。
- 测试：排序/筛选/随机 SQL 的 store 测试；分级解析的 TMDB 测试；ICO 解码（PNG/BMP 两种负载）的单元测试；工具栏与来源图标的 widget 测试。

## 留给实现者的决定

- 横版网格的列宽与响应式断点，按现有 `meowGridDelegate` 的间距与卡片比例微调。
- 分级缩写与本地化文案、字母徽标的配色，沿用现有 Lumen token。
