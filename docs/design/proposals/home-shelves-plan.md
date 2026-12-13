# 首页货架与货架设置 · 实施方案

> 范围：首页货架的内容编排、标题行、全部跳转、数量、设置项。
> 结论：全部跳转要做，数量要做。两者都落在守护进程和路由上，UI 改动不大。
> 配套原型：`docs/design/proposals/home-shelves.html`

## 0. 一句话结论

货架现在的问题不在视觉，在**内容编排**（同一部片在三个货架重复）和**缺少出口**（标题行没有数量、规则和「全部」）。本次改动按三期走：P0 解决重复和可读性，P1 补「全部」跳转与数量并把设置项列表化，P2 做卡片与首屏的细节。

## 1. 现状

| # | 问题 | 位置 |
|---|---|---|
| 1 | 每行独立查询，没有跨货架去重；类型货架按评分排，导致「动作 / 冒险 / 高分推荐」高度重合 | `internal/ui/local.go:282-391`（类型行 `:354` 用 `SortRating`）|
| 2 | 类型货架未配置时默认取前两个类型（`genres[:2]`），通常是最泛的「动作 / 冒险」 | `internal/ui/local.go:344-350` |
| 3 | 标题行只有标题，没有数量、规则说明、「全部」入口 | `app/lib/features/home/home_page.dart:670-676` |
| 4 | 右侧卡片被窗口边缘硬切，箭头要 hover 才出现，看起来像 bug | `app/lib/features/home/home_page.dart:717-750` |
| 5 | 桌面端纵向滚轮滚不动货架：横向 `ListView` 只取滚动事件的 dx，项目里没有 `ScrollBehavior` 覆盖 | 全局 grep 无 `ScrollBehavior` |
| 6 | 设置项是「开关 + 逗号文本框」，要用户记住类型名，不能排序，看不到效果 | `app/lib/features/settings/library_page.dart:27-63` |
| 7 | 每行上限不统一：继续观看 12、收藏 18、合集 12、类型 16、最近添加 / 高分 18 | `internal/ui/local.go:283,324,333,354,387,390` |
| 8 | 导航「最近观看」实际显示的是最近添加（`/recent` → `sort=updated`），文案与内容不符 | `app/lib/features/shell/nav_items.dart:64` + `browse/grid_controller.dart:45` |
| 9 | `ListItems` 已经返回 total，但首页把它丢弃了 | `internal/ui/local.go:312,354,375`（`list, _, err :=`）|

## 2. 目标形态

```
继续观看                              3 部 · 全部 ›
最近添加              按加入时间倒序 · 18 部 · 全部 ›
动作              该类型里最新加入的 · 14 部 · 全部 ›
```

- 顺序按意图排：接着看 → 新加的 → 我标记的 → 合集 → 类型 → 高分。
- 同一张海报只出现在最靠前的一个货架里。
- 标题行回答三个问题：这是什么、按什么规则、一共有多少、怎么看完。
- 设置项是一张可拖拽的货架列表，每行能看到当前会出多少部。

## 3. 内容编排（P0）

### 3.1 顺序

现状：继续观看 → 收藏 → 合集 → 类型 → 最近添加 → 高分推荐。
改为：**继续观看 → 最近添加 → 我的收藏 → 合集 → 类型（按配置顺序）→ 高分推荐**。

理由：「接着看」是最高频意图；「新加的」最容易带来「今晚看什么」；收藏是静态的，不该压在最近添加前面。

### 3.2 跨货架去重

按顺序生成，维护 `seen map[int64]bool`；后面的货架跳过已出现的条目。合集是伪条目，不参与去重。去重后不足 6 部的货架不返回。

实现放在 SQL 层，不在 Go 里过滤：

```go
// pkg/scrape/model.go
type Query struct {
    // ...现有字段
    Exclude []int64 // 排除这些条目（首页跨货架去重）
}

// pkg/scrape/store.go ListItems
if len(q.Exclude) > 0 {
    where = append(where, "id NOT IN ("+strings.Repeat("?,", len(q.Exclude)-1)+"?)")
    for _, id := range q.Exclude { args = append(args, id) }
}
```

这样 `ListItems` 返回的 `total` 天然是**去重后的总数**，第 6 节的「数量」直接复用。

规模：6 个货架 × 最多 24 条 ≈ 150 个 ID，远低于 SQLite 变量上限（默认 999）。

### 3.3 类型货架排序

从 `SortRating` 改成 `SortUpdated`（该类型里最新加入的）。高分片已经在「高分推荐」里，类型行再按评分排只会让所有类型行长得一样。

### 3.4 每行上限

统一默认 12（继续观看保持 12），可在设置里按货架覆盖。

## 4. 货架标题行（P0）

| 元素 | 规格 |
|---|---|
| 标题 | 17/600 textPrimary（现状不变）|
| 规则说明 | 12px textTertiary，只给有规则的行（最近添加：按加入时间倒序；类型：该类型里最新加入的）|
| 数量 | 12px textTertiary，`tabular-nums` |
| 「全部 ›」 | 13/500 textSecondary，hover 变 accent |

数量 = 该货架规则下的总数（去重后），不是行内显示的条数。行内显示前 N 张，「全部」跳到完整列表。

## 5. 全部跳转（P1 · 已确认要做）

### 5.1 落点

| 货架 | 落点 | 状态 |
|---|---|---|
| 继续观看 | `/continue` | **新增**：新页面 + 守护进程分页接口 |
| 最近添加 | `/recent` | 现成 |
| 我的收藏 | `/all?favorite=1` | **新增** `kind=all` |
| 合集 | `/collections` | 现成 |
| 类型 | `/genre/:name` | 现成 |
| 高分推荐 | `/all?sort=rating` | **新增** `kind=all` |

### 5.2 为什么需要 `/all`

收藏和高分是**电影 + 剧集合并**的货架，而 `/movies`、`/tv` 是单一类型页。落到单一类型页会少掉一半内容。所以需要一个合并浏览页 `/all`（全部影片），它同时也是上一轮筛选弹窗的落点。

### 5.3 browse 页 URL 参数化

现在筛选和排序都是页面状态（`browse_page.dart:47-51`），刷新或后退就丢。改为从 URL 读初始值，变化时写回：

```
/all?sort=rating&dir=desc&favorite=1&genre=科幻&year=2020&rating=7&watch=unwatched
```

| 参数 | 取值 | 说明 |
|---|---|---|
| `sort` | `added\|title\|year\|rating\|runtime\|played` | 排序字段 |
| `dir` | `asc\|desc` | 方向 |
| `favorite` | `1` | 仅收藏 |
| `genre` | 类型名 | |
| `year` | `2020`（年代）/ `older` | |
| `rating` | `8\|7\|6` | 最低评分 |
| `watch` | `unwatched\|inprogress\|watched` | 播放状态 |

用 `context.replace` 写回，保证后退、刷新、复制链接都能复现同一视图。

### 5.4 守护进程新增能力

```
GET /api/local/items?kind=all&dir=desc&watch=unwatched&...
GET /api/local/continue?start=0&limit=60
```

- `kind=all`：电影 + 剧集合并（现有 `kind` 只接受 movies / tv）。
- `dir`：排序方向。现在本地写死（`store.go:765-777`），服务器侧有 `order` 但 Flutter 写死 Descending（`lib_source.dart:49`）。
- `watch`：播放状态，join `play_history`。这是上一轮筛选弹窗里「播放状态」字段的落点。
- `/api/local/continue`：继续观看是 `play_history` 数据源，不是 items 的筛选条件，必须单独走。store 的 `Continue(libraryID, limit)`（`store.go:1574`）需要加 offset 和 total。

## 6. 数量（P1 · 已确认要做）

### 6.1 首页每行带 total

```go
type localRow struct {
    Kind  string      `json:"kind"`
    Title string      `json:"title"`
    Genre string      `json:"genre,omitempty"`
    Total int         `json:"total"`   // 新增：去重后的总数
    Items []localItem `json:"items"`
}
```

`ListItems` 已经返回 total，现在被丢弃（`local.go:312,354,375`），接上即可。继续观看和合集没有 total，需要：

- 继续观看：`ContinueCount(libraryID)`，或让 `Continue` 返回 `(items, total, err)`。
- 合集：`st.Collections(0)` 返回全部，`total = len(cols)`。

### 6.2 设置页用轻量接口

不要让设置页拉整个 home（home 要 `decorateWatch` 和拼图片 URL，不便宜）。新增：

```
GET /api/local/shelves
→ { "shelves": [ { "kind": "continue", "enabled": true, "total": 3 },
                 { "kind": "genre", "genre": "动作", "enabled": true, "total": 14 } ] }
```

只返回配置和每行 total，不返回 items；**未启用的货架也要算 total**，用户打开开关前就知道有没有内容。

## 7. 货架设置（P1）

### 7.1 界面

从「开关 + 逗号文本框」改成货架列表，每行：

拖拽手柄 · 名称 · 类型徽章（固定 / 类型）· 参数 · 当前会出多少部 · 开关

- 固定货架（继续观看 / 最近添加 / 收藏 / 合集 / 高分）**可隐藏不可删除**。
- 类型货架可添加多个、可删除，类型用下拉选，不手打。
- 每行显示「当前会出多少部」，数量为 0 的货架自动不显示。
- `nav_genres`（导航里的类型入口）移到导航设置，不和货架混在一起。

### 7.2 配置结构

```yaml
library:
  shelves:
    - { kind: continue }
    - { kind: recent, limit: 18 }
    - { kind: favorites }
    - { kind: collections }
    - { kind: genre, genre: 动作 }
    - { kind: top }
```

兼容：老的 `genre_shelves` / `genre_rows` 仍然读取并映射成 `shelves`；没有 `shelves` 键时用默认顺序。

## 8. 行与卡片

| 项 | 改动 | 优先级 |
|---|---|---|
| 右侧渐隐 | 96px，canvas → 透明，把「硬切」变成「还有更多」；箭头仍 hover 出现 | P0 |
| 滚轮横向滚动 | 给货架 `ListView` 加 `ScrollBehavior` 或用 `Listener` 把 dy 转成 dx | P0 |
| 继续观看卡片宽度 | 236 → 286（规范 §3.7 写的是「236（PC 286）」）| P2 |
| 海报卡宽度 | 138 → 150，一屏 7 张 | P2 |
| 合集卡副标题 | 改成「含 N 部」（daemon 已有 `ItemCount`）| P2 |
| hero 高度 | 72vh → 60vh，让「继续观看」标题在首屏底部露出 | P2 |

## 9. 落地清单

**守护进程 / 存储**

- `pkg/scrape/model.go`：`Query.Exclude`、新增 `SortRuntime` / `SortPlayed`（如做播放时长 / 播放日期排序）
- `pkg/scrape/store.go`：`ListItems` 的 `NOT IN`；`Continue` 加 offset 与 total
- `internal/ui/local.go`：`localRow.Total`；货架顺序与去重；类型行改 `SortUpdated`；`/api/local/continue`、`/api/local/shelves`；`items` 支持 `kind=all` / `dir` / `watch`
- `internal/ui/library.go` + `app/lib/core/source/lib_source.dart`：把年份 / 评分 / 收藏 / 已看透传给媒体服务器，`order` 跟随 `dir`

**客户端**

- `app/lib/core/models/media.dart`：`HomeShelf.total`、`ItemQuery` 扩展
- `app/lib/core/source/local_source.dart`：解析 `total`、新增 continue / shelves 接口
- `app/lib/router.dart`：`/continue`、`/all`
- `app/lib/features/browse/browse_page.dart`：URL 参数化、`kind: all / continue`
- `app/lib/features/home/home_page.dart`：标题行、渐隐、滚轮、卡片尺寸
- `app/lib/features/settings/library_page.dart`：货架列表
- `app/lib/core/i18n/translations/{zh,en}.dart`：新增文案

## 10. 分期与验收

**P0**（守护进程 + 少量 UI）：顺序、跨货架去重、类型行排序、标题行数量与规则、右侧渐隐、滚轮横向滚动。

验收：
- [ ] 首页任意一部片只出现在一个货架里（合集除外）
- [ ] 类型行不再和「高分推荐」大面积重合
- [ ] 每行标题右侧有数量；「最近添加」「类型」行有规则说明
- [ ] 右侧被裁切的卡片落在渐隐里，不是硬边
- [ ] 鼠标停在货架上滚轮能横向滚动

**P1**：全部跳转、数量、设置列表化。

验收：
- [ ] 六个货架的「全部」都能跳到对应列表，且内容与货架规则一致
- [ ] `/all?favorite=1` 的条数等于「我的收藏」行的 total
- [ ] 刷新或后退后，`/all` 的筛选和排序保持不变
- [ ] 设置页每行显示的部数与首页该行 total 一致；关闭开关后首页不再出现该行
- [ ] 老配置（`genre_shelves` / `genre_rows`）升级后行为不变

**P2**：合集卡「含 N 部」、继续观看 286 宽、海报 150 宽、hero 60vh。

## 11. 未决问题

1. `/all` 页叫什么、是否进侧边导航（建议「全部影片」，进侧边导航）。
2. 播放状态筛选（`watch=`）是否随 `/all` 一起做——它同时是筛选弹窗的一个字段，建议一起做。
3. 继续观看「全部」页的卡片用 16:9 还是 2:3（列表页统一 2:3 更省空间）。
4. 导航「最近观看」文案要改成「最近添加」，「继续观看」单独成页（现状见第 1 节第 8 条）。

## 12. 说明

本方案基于代码阅读与原型渲染验证，**没有修改任何代码，也没有运行应用**。原型里 4 行货架与 7 行设置列表已渲染确认（继续观看 286 宽、其余 150 宽，右侧渐隐与箭头正常）。
