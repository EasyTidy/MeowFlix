# 侧边导航栏设置 · 实施方案

> 范围：侧边导航栏（`ui.nav: side`）可配置项的取舍、设置页形态、配置与渲染改动。
> 结论：新增「导航」设置分类，共 **5 类 6 项**；不做图标 / 颜色 / 宽度这类装饰项。
> 配套原型：`docs/design/proposals/side-nav-settings.html`

## 0. 一句话结论

侧边栏现在**几乎没有可配置项**，而且已有的两个设置项里有一个是死的（`nav_genres` 配了不渲染）。本次建议只加「会影响你每天怎么点」的四类设置：**布局、入口、搜索框、类型快捷入口**；顺序与开关用一张可拖拽的列表承载，类型入口把逗号文本框换成多选下拉。配置落在新的 `nav` 段，避免和「通用」页抢同一个 `ui` 段。

## 1. 建议设置哪些类型（核心答案）

| 分组 | 设置项 | 控件 | 配置键 | 为什么值得做 |
|---|---|---|---|---|
| 布局 | 导航位置：顶部 / 侧边 | 两选分段（带示意图） | `nav.position` | 已有（`ui.nav`），但埋在「通用 → 界面」第 6 行；侧边栏用户找不到 |
| 布局 | 启动时：展开 / 折叠 | 两选分段 | `nav.start` | 折叠态现在每次启动都丢（`providers.dart:131-140` `build() => false`） |
| 入口 | 入口顺序与开关 | 可拖拽列表（6 行） | `nav.items` | 顺序现在写死（`side_nav.dart:34` `const preferred`），不能关掉用不到的入口 |
| 侧边栏元素 | 搜索框：显示 / 隐藏 | 开关 | `nav.search` | 侧栏搜索框常驻，有人更想用列表里的「搜索」条目 |
| 侧边栏元素 | 类型快捷入口 | 多选下拉（上限 8，带数量） | `nav.genres` | 现在是死设置：配了不渲染（见 §2） |

**入口列表的固定规则**：首页固定在首位、设置固定在底部，两者不可关、不可拖出位置；「搜索」条目跟随搜索框开关（搜索框开着时它显示为「由搜索框提供」并禁用）；源不支持的入口（如未启用合集）显示为禁用并写明原因，不隐藏（规范 §3.11）。

### 明确不做的（以及理由）

| 不做 | 理由 |
|---|---|
| 图标 / 颜色 / 圆角 / 宽度自定义 | 纯装饰，会让侧栏脱离 LUMEN 规范；宽度 224 / 72 是经过行高与图标尺寸算出来的 |
| 自定义分组、给入口改名 | 入口只有 6 个，分组和改名的收益低于维护成本 |
| 「设置」入口的位置 | 固定底部是导航的稳定锚点，放开会让用户每次都要重新找设置 |
| 入口角标（新片数 / 未看数） | 需要为每个入口多一次查询，且侧栏会长期带噪；列为 P2 候选 |
| 折叠态显示类型入口 | 72px 放不下文字，web 端也是整组隐藏（`library-chrome.css:194`）；首字徽章列为 P2 候选 |

## 2. 现状（带代码位置）

| # | 问题 | 位置 |
|---|---|---|
| 1 | **`nav_genres` 是死设置**：配置项、文档、i18n 都在，Flutter 侧栏没有任何类型入口渲染；只有 web 端实现了（`renderSideGenres`） | `internal/config/config.go:52-54`、`docs/zh-CN/Configuration.md:219`、`app/lib/features/settings/library_page.dart:57-68`、`internal/ui/web/library-core.js:144-153` |
| 2 | 入口顺序写死，用户不能调也不能关 | `app/lib/features/shell/side_nav.dart:34` |
| 3 | 折叠状态不持久化，每次启动都展开 | `app/lib/core/providers.dart:127-140`（只有 `toggle()` / `expand()`） |
| 4 | 「导航布局」在「通用」页第 6 行，和日志、托盘混在一起 | `app/lib/features/settings/general_page.dart:107-114` |
| 5 | 类型入口用逗号文本框，要用户记住类型名，且看不到效果 | `app/lib/features/settings/library_page.dart:57-68`（web 端已经是多选下拉：`web/app.js:1417-1470`） |
| 6 | `/api/local/genres` 只返回名称，没有数量 | `internal/ui/local.go:429-442` |
| 7 | 侧栏没有任何入口能配置「搜索框要不要常驻」 | `side_nav.dart` 的 `_SideSearchField` 无开关 |

## 3. 目标形态

设置页新增「导航」分类，插在「通用」之后（分类卡 8 → 9 张，卡片高度与间距不变）：

```
导航
├─ 布局        导航位置 [顶部|侧边]      启动时 [展开|折叠]
├─ 入口        ⠿ 首页 固定 🔒
│              ⠿ 最近添加            [开]
│              ⠿ 电影                [开]
│              ⠿ 剧集                [开]
│              ⠿ 合集                [开]
│              ⠿ 搜索 由搜索框提供 🔒
└─ 侧边栏元素   搜索框               [开]
               类型快捷入口  动作、科幻、动画   3 / 8
```

侧边栏渲染结果（视觉语言不变：3px 铜金条 + 中性填充、42px 行高、12px 分组标题）：

```
[搜索框]            展开 224      折叠 72      精简（搜索框/合集/类型都关）
媒体库              媒体库        图标列        媒体库
  首页 / 最近添加    首页 …        首页 …        首页 / 最近添加 / 电影 / 剧集 / 搜索
  电影 / 剧集 / 合集
类型                （折叠态隐藏）              （无类型分组）
  动作 / 科幻 / 动画
设置（固定底部）     设置          设置          设置
```

## 4. 详细设计

### 4.1 布局

- **导航位置**：两选分段，左侧带 32×24 的迷你示意图（顶栏 / 侧栏），避免只靠文字区分。写入 `nav.position`。
- **启动时**：只做「展开 / 折叠」两选。**「记住上次」暂不做**：现有 `/api/local/prefs` 存在 SQLite 的 settings 表里，且本地库未启用时直接 503（`local.go:1197-1202`），不能承载全局 UI 状态；要做需要一个不依赖本地库的 UI 状态存储（见 §8）。

### 4.2 入口列表

数据模型用有序数组，未列出的入口按默认顺序追加在末尾（向前兼容旧配置）：

```yaml
nav:
  position: side          # top | side
  start: expanded         # expanded | collapsed
  search: true
  genres: [动作, 科幻, 动画]
  items:
    - { path: /recent, on: true }
    - { path: /movies, on: true }
    - { path: /tv, on: true }
    - { path: /collections, on: true }
```

规则：

- `/home` 与 `/settings` 不出现在 `items` 里：首页永远第一、设置永远垫底。
- 顺序即 `items` 的顺序；`on: false` 的入口不渲染。
- 拖拽：被拖的行抬起（overlay 底 + e2 阴影 + 铜金描边），落点用 2px 铜金线标出；松手写草稿，保存后生效。首页不可拖出首位。
- 「搜索」行不落配置：搜索框开着时它显示为禁用 + 「由搜索框提供」；关掉搜索框后它按默认位置出现在列表里。
- 源不支持的入口（`navItems(ref)` 按 capabilities 决定，`nav_items.dart:49-70`）显示为禁用 + 原因，不隐藏。

### 4.3 类型快捷入口

- 控件：多选下拉，与触发器同宽 320，贴在触发器下方 6px；顶部带筛选框，列表每行是复选框 + 类型名 + 数量，底部显示「已选 N / 8」。
- **上限 8（已确认）**：web 端是 10（`library-core.js:149` `slice(0, 10)`），但 Flutter 侧栏行高 42px + 分组标题，8 个是 580px 侧栏能完整显示的上限。选满后其余项变禁用，不消失。web 端保持 10 不动，两端上限不同是刻意为之。
- 顺序按选择顺序显示（与 `nav.genres` 数组顺序一致）。
- 数量：把 `/api/local/genres` 从 `{"genres": ["动作", …]}` 扩成 `{"genres": [{"name": "动作", "count": 214}, …]}`；旧字段保留兼容，Flutter 端按新结构读。若本期不做数量，多选下拉里省略数字列，其余不变。**口径与首页货架的数量一致**（已确认，见 `home-shelves-plan.md` §6），避免同一个类型在设置页和首页显示两个数。
- Emby 源下整行禁用，文案写「当前来源不提供类型（Emby 声明 `genres: false`）；切回本地库后可用」——是能力声明为 false，不是「暂时没数据」，见 §4.6。
- 侧栏渲染：类型分组用 web 端同款标签图标，标题「类型」；折叠态整组隐藏。

### 4.4 搜索框

- 开关关闭后，侧栏顶部不再有输入框，「搜索」条目回到入口列表（避免功能消失）。
- 折叠态仍保留搜索图标按钮（点击展开并聚焦，现状已如此）。

### 4.5 侧边栏渲染规则

| 状态 | 搜索框 | 媒体库分组 | 类型分组 | 设置 |
|---|---|---|---|---|
| 展开 224 | 输入框（可关） | `nav.items` 顺序，未开的隐藏 | `nav.genres` 顺序 | 固定底部 |
| 折叠 72 | 图标按钮 | 图标 + tooltip | 整组隐藏 | 图标 |
| 精简 | 无 | 同上，搜索条目回到列表 | 无 | 固定底部 |

### 4.6 媒体服务器（Emby / Jellyfin）来源下的展示与设置

**结论：来源只决定「哪些入口和元素可用」，不改变设置项本身。** `nav.*` 是全局配置，两个来源共用一套；来源切换是**运行时控件**，不进设置页（设置页里已有的来源选择在「设置 → 服务器」，`server_page.dart` 的 `_sourceSection`）。

**侧边栏现在缺来源切换**：来源切换只存在于顶栏（`top_nav.dart` 的 `_SourceIcon` / `_SourceMenu`）和「设置 → 服务器」页；侧边栏模式下（`app_shell.dart` 的 side 分支：`TitleBar` + `SideNav`）没有任何入口，换源必须进设置页。web 端侧栏有常驻的 `.source-switch` 分段（`index.html:31-34`、`library-chrome.css:114`），Flutter 应对齐。

| 元素 | 本地库 | Emby / Jellyfin |
|---|---|---|
| 来源分段（搜索框下方） | 「本地库」选中 | 「服务器」选中 |
| 媒体库分组 | `nav.items` 的顺序与开关 | 同一套 `nav.items`；入口集合由 capabilities 决定（`nav_items.dart:50-53`） |
| 类型分组 | 按 `nav.genres` 渲染 | **不渲染**（`caps.genres == false`，`lib_source.dart:21`） |
| 服务器分组 | 不渲染 | ≥ 2 台时渲染，每行头像 + 名称，点击 `POST /api/emby/servers/current` |
| 底部 | 设置 | 设置 |

规则：

- 分段只有两个来源（本地库 / 服务器），具体服务器交给「服务器」分组；`server.enabled: false` 时不显示分段（与顶栏 `status.mediaServerEnabled` 的判断一致）。
- **「服务器」分组 ≥ 2 台才显示**（已确认，与 web 端 `app.js:552` 的 `show = embySourceActive() && list.length >= 2` 一致）。只有 1 台时，在来源分段下方加一行 12px 辅助文字「当前：<服务器名>」，让用户知道连的是哪台；本地库来源下不显示这行。侧栏 224 宽里分段已占满，服务器名放不下分段右侧，只能放在下方。
- 折叠态放不下分段，来源收成一个图标按钮（当前来源的头像 / 类型字母徽章），点击弹出与顶栏同款的来源菜单（本地库 + 各服务器 + 「添加服务器…」）。web 端折叠态是直接隐藏来源切换（`library-chrome.css:191`），这里保留入口。
- 服务器行**不用导航选中态**（3px 铜金条 + 填充），当前服务器用铜金头像区分，避免把「当前服务器」误读成「当前页面」。
- 设置页在 Emby 源下：布局 / 入口 / 搜索框照常可改；「类型快捷入口」整行禁用并写明原因。合集在两个来源都可用（两侧 `caps.collections` 都是 true），不需要特殊处理；`collectionEdit` 在 Emby 为 false，但那是合集页的事，与导航无关。
- ~~入口开关只作用于侧边栏~~（2026-12-19 改为）：`nav.items` 的入口开关与排序对顶部导航和侧边栏都生效；`nav.search` / `nav.genres` 仍只作用于侧边栏。

**范围外提醒**：Emby 源下库页的筛选与排序本身有已知限制（`lib_source.dart:44-53` 的 `_query` 不发 year / rating / favorite，排序方向写死 `Descending`），会影响从入口跳进库页后的可用筛选，但不属于导航设置。

## 5. 配置与后端改动

### 5.1 为什么要新开 `nav` 段

设置页每个 tab 声明 `sectionNames`，保存时把**这些段的整份草稿**连同 revision 一起 PUT（`settings_draft.dart:54-58`、`settings_tab.dart:66-79`）。「通用」页已经持有 `ui`，「库」页持有 `library`。导航页如果也写 `ui` 或 `library`：

- 两个 tab 同时持有同一段的草稿，后保存的一方会 409「配置已变更，请重新加载」；
- 用户在「通用」改了主题、在「导航」改了入口，先后保存就会互相打断。

所以导航页必须**独占一个段**。做法：新增 `nav` 段，把 `ui.nav` → `nav.position`、`library.nav_genres` → `nav.genres` 迁过来，旧键保留读取兼容（`nav.position` 为空时回落到 `ui.nav`）。

**兼容期 3–5 个发行版**（已确认）：期间旧键只读不写——两个 UI 都只写 `nav.*`；文档在 `nav` 段稳定后把旧键标为废弃，到期删除读取回落。删除前需要确认没有 UI 还在写旧键（web 端 `app.js:1568` 是最后一个写入点）。

### 5.2 后端清单

| 改动 | 位置 |
|---|---|
| 新增 `NavConfig`（position / start / search / genres / items）+ `Validate` + `Default` | `internal/config/config.go`（参照 `LibraryConfig:44-58`、`UIConfig:130-160`） |
| 旧键迁移：`ui.nav`、`library.nav_genres` → `nav` | `config.go` 加载后的一次性归一 |
| status 输出加 `nav_start` / `nav_search` / `nav_items` / `nav_genres` | `internal/ui/server.go:60-80`（status 结构）、`internal/daemon/daemon.go:197-203` |
| `/api/local/genres` 返回 name + count | `internal/ui/local.go:429-442`（`st.Genres(0)` 需要带计数，或加一个 count 查询） |
| web 端设置页把 `nav_genres` 改读写 `nav.genres` | `internal/ui/web/app.js:1417-1470`、`1567-1568`（否则 web 与 Flutter 会双写两处） |
| 文档 | `docs/zh-CN/Configuration.md:219` 附近补 `nav` 段 |

### 5.3 Flutter 清单

| 改动 | 位置 |
|---|---|
| 新增 `NavSettingsPage`（`sectionNames => ['nav']`），三类 section | `app/lib/features/settings/nav_page.dart`（新文件，参照 `library_page.dart`） |
| 分类表加一项 `nav`，插在 `general` 之后 | `app/lib/features/settings/settings_page.dart:44-101` |
| 「通用」页删掉「导航布局」行；「库」页删掉「侧边栏类型」文本框 | `general_page.dart:107-114`、`library_page.dart:57-68` |
| 入口列表控件（拖拽 + 开关 + 禁用态） | 新 widget，放在 `settings_widgets.dart` 旁边；行高 56，与货架设置列表一致 |
| 类型多选下拉（320 宽、上限 8、带数量） | 新 widget |
| 侧栏按 `nav.items` 排序与过滤，替换 `const preferred` | `app/lib/features/shell/side_nav.dart:34-49` |
| 侧栏渲染类型分组（展开态） | `side_nav.dart` 新增 `_SideSection` |
| 搜索框按 `nav.search` 显示/隐藏 | `side_nav.dart` `_SideSearchField` |
| 折叠初值读 `nav.start` | `app/lib/core/providers.dart:127-140`（`build()` 改成读 status） |
| status 模型加字段 | `app/lib/core/models/status.dart` |
| i18n 新增 `settings.nav*` / `settings.navItems` 等键 | `app/lib/core/i18n/translations/zh.dart`、`en.dart` |
| 侧栏来源分段 + 折叠态来源图标与菜单 | `side_nav.dart`，复用 `top_nav.dart` 的 `_SourceMenu` / `_pickLocal` / `_pickServer` |
| 服务器分组（≥ 2 台） | `side_nav.dart`，数据来自 `embyServersProvider` |
| 类型分组与设置页类型行按 `caps.genres` 判定 | `side_nav.dart`、`nav_page.dart`（读 `sourceCapsProvider`） |

## 6. 分期与验收

**P0 · 修死设置（不改设置页）**

- 侧栏按 `library.nav_genres` 渲染类型分组（与 web 端对齐），并用 `caps.genres` 判定；折叠态隐藏。
- 入口顺序改读 `nav.items`，没有配置时回落现有 `preferred` 顺序。
- 折叠初值读 `nav.start`（默认展开，行为不变）。
- **补上侧边栏的来源切换**：搜索框下方的两段分段 + 折叠态图标菜单；服务器 ≥ 2 台时出「服务器」分组。这是功能缺失，不是设置项，所以放 P0。
- 验收：配了类型就能在侧栏看到；改配置顺序侧栏跟着变；重启后折叠状态按配置生效；Emby 源下不出现类型分组；侧边栏模式下可直接切换本地库 / 服务器；点击服务器分组里的另一台会切过去；`server.enabled: false` 时不出现来源分段。

**P1 · 「导航」设置页**

- 新增 `nav` 段与迁移；`NavSettingsPage` 三组设置；分类卡 9 张；通用 / 库两页删除旧行；web 端同步键位。
- `/api/local/genres` 带数量。
- 验收：六项设置都能保存并在下一次启动生效；入口拖拽后顺序与侧栏一致；关闭的入口不显示；搜索框关掉后「搜索」条目出现；类型选满 8 个后其余项禁用；Emby 源下类型行禁用并写明原因；两个设置页来回保存不出现 409。

**P2 · 增强（可选）**

- 「记住上次」折叠状态（需要不依赖本地库的 UI 状态存储）。
- 折叠态类型入口显示首字徽章。
- 入口角标（新片数）。

## 7. 未决问题

1. ~~类型入口上限~~ **已定：8**（2026-12-12 确认）。web 端维持 10，不改。
2. ~~入口开关是否也作用于顶部导航~~ **已定：只作用于侧边栏**（2026-12-12 确认）。**2026-12-19 改为**：`nav.items` 的入口开关与排序对顶部导航也生效；`nav.search` / `nav.genres` 仍只作用于侧边栏。
3. ~~旧键兼容期~~ **已定：3–5 个发行版后删除**（2026-12-12 确认）。期间旧键只读不写，web 端 `app.js:1568` 是最后一个写入点，要先改掉。
4. ~~类型数量的口径~~ **已定：与首页货架的数量口径一致**（2026-12-12 确认，见 `home-shelves-plan.md` §6）。
5. ~~折叠态的来源入口~~ **已定：图标按钮 + 菜单**（2026-12-12 确认）。web 端折叠态是直接隐藏，这里保留入口。
6. ~~「服务器」分组是否常驻~~ **已定：≥ 2 台才显示**（与 web 端一致），**并在来源分段下方显示当前服务器名**，解决只有 1 台时看不到连的是哪台的问题。
