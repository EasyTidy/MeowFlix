# MeowFlix 界面组件设计文档

> 面向两类读者：实现这套界面的工程师，以及被要求「照着做」的 LLM。
> 单一事实来源是 `docs/ui-preview/index.html`。本文档与该文件冲突时，以文件为准。

## 0. 怎么用这份文档

- **人类**：先看第 1 节组件清单，再按组件名跳到第 4 节看规格。
- **LLM**：先读第 7 节（硬性约束），再读第 2 节（令牌）和第 4 节（组件规格）。**不要**从设计稿截图反推数值，一律查本文档或源文件。
- 本文档只描述 `docs/ui-preview/index.html` 这份设计提案，**不是** `app/` 里现有 Flutter 代码的说明书。两者差距见第 8 节。

## 1. 组件清单

| 组件 | 类名 | 用途 | 已实现状态 |
| --- | --- | --- | --- |
| 顶栏 | `.topbar` | 全局导航，叠在沉浸式舞台之上 | 默认 / 悬浮 / 当前页 / 透明叠加态 |
| 品牌 | `.brand` | logo + 名称 | 默认 |
| 来源切换 | `.segmented` | 资源库 / Emby 二选一 | 默认 / 按下（`aria-pressed`） |
| 主导航 | `.nav` | 页面级导航 | 默认 / 悬浮 / 当前页（`aria-current="page"`） |
| 图标按钮 | `.icon-btn` | 搜索、设置、播放控制 | 默认 / 悬浮 / 按下 |
| 沉浸式舞台 | `.stage` | 首页主视觉、详情页头图 | 固定形态 |
| 按钮 | `.btn` `.btn-primary` | 主要动作 / 次要动作 | 默认 / 悬浮 / 按下 / 禁用 / 焦点 |
| 芯片 | `.chip` | 类型标签、文件版本 | 默认 / 悬浮（仅 `a.chip`） |
| 元信息行 | `.meta` | 年份、评分、完结状态 | 固定形态 |
| 进度条 | `.progress` | 观看进度 | 固定形态 |
| 徽标 | `.badge` | 已看标记 | 固定形态 |
| 卡片 | `.card` | 海报卡（2:3）/ 剧照卡（16:9） | 默认 / 悬浮（图片上浮 2px） |
| 列表行 | `.list-row` | 剧集行、设置分类行 | 默认（**无悬浮态**，见第 9 节） |
| 表单字段 | `.field` `.input` `.select` `.switch` `.hint` | 设置表单 | 默认 / 悬浮 / 焦点 / 占位符 |
| 保存条 | `.savebar` | 表单底部动作区 | 固定形态 |
| 正在播放条 | `.nowbar` | 全局播放控制 | 固定形态，可整体隐藏 |
| 状态块 | `.state` `.skeleton` | 空状态、错误态、加载骨架 | 三态 |
| 搜索栏 | `.search-bar` | 搜索输入 + 提交 | 复用 `.input` / `.btn` |

**不属于产品界面、不要移植**：`details.preview`（右上角「预览控制」折叠面板，用于切换外观、数据状态、播放条显隐）。

## 2. 设计令牌

所有颜色、字号、间距、圆角、时长都必须在 `:root` 声明，组件里只允许 `var(--*)`。

### 2.1 颜色

三组，**互不混用**：页面组随明暗变化；舞台组与明暗无关；语义组只在反馈时用。

**页面组（浅色 / 深色）**

| 令牌 | 浅色 | 深色 | 用途 |
| --- | --- | --- | --- |
| `--color-paper` | `oklch(97.5% 0.004 250)` | `oklch(14% 0.006 250)` | 页面底色 |
| `--color-paper-2` | `oklch(94.8% 0.005 250)` | `oklch(17.5% 0.007 250)` | 悬浮底、次级面板 |
| `--color-paper-3` | `oklch(91.5% 0.006 250)` | `oklch(21.5% 0.008 250)` | 选中底、芯片、进度槽 |
| `--color-ink` | `oklch(22% 0.010 250)` | `oklch(95% 0.004 250)` | 主文字 |
| `--color-ink-2` | `oklch(38% 0.010 250)` | `oklch(82% 0.006 250)` | 次级文字 |
| `--color-muted` | `oklch(50% 0.010 250)` | `oklch(66% 0.008 250)` | 辅助文字、输入框描边 |
| `--color-rule` | `oklch(86% 0.006 250)` | `oklch(28% 0.008 250)` | 分隔线、描边 |
| `--color-accent` | `oklch(51% 0.185 25)` | `oklch(55% 0.185 25)` | 强调色：主按钮、进度、焦点 |
| `--color-accent-ink` | `oklch(98% 0.004 250)` | `oklch(98% 0.004 250)` | 强调色上的文字 |
| `--color-accent-text` | `oklch(45% 0.180 25)` | `oklch(72% 0.150 25)` | 页面上的强调色文字、图标 |
| `--color-focus` | `oklch(54% 0.190 25)` | `oklch(72% 0.150 25)` | 焦点环 |
| `--color-placeholder` | `oklch(90% 0.006 250)` | `oklch(22% 0.008 250)` | 图片占位底 |
| `--color-on-placeholder` | `oklch(46% 0.008 250)` | `oklch(68% 0.008 250)` | 占位板上的字形 |

**舞台组（模式无关，两种外观下取值相同）**

| 令牌 | 值 | 用途 |
| --- | --- | --- |
| `--color-stage-scrim` | `oklch(11% 0.006 250)` | 遮罩渐变的起点、顶栏渐隐 |
| `--color-stage-ink` | `oklch(96% 0.004 250)` | 舞台上的主文字 |
| `--color-stage-ink-2` | `oklch(82% 0.006 250)` | 舞台上的次级文字 |
| `--color-stage-chip` | `oklch(26% 0.008 250)` | 舞台上的芯片底、按钮悬浮底 |
| `--color-stage-rule` | `oklch(44% 0.008 250)` | 舞台上的描边 |

**语义组**：`--color-ok` / `--color-warn` / `--color-err`，当前只作保留，设计稿里没有实际使用。

**为什么舞台组独立**：照片区域不跟主题反色。浅色模式下舞台仍然是深底浅字，否则深色照片上压深色文字不可读。

### 2.2 字体、字号、间距、圆角、尺寸、动效、层级

| 类别 | 令牌 | 值 |
| --- | --- | --- |
| 字体 | `--font-body` | `"Microsoft YaHei UI", "PingFang SC", "Noto Sans CJK SC", system-ui, sans-serif` |
| 字号 | `--text-xs` / `-sm` / `-base` / `-md` / `-lg` / `-xl` / `-2xl` | 12 / 13 / 15 / 17 / 20 / 28 / 40 px |
| 间距 | `--space-2xs` / `-xs` / `-sm` / `-md` / `-lg` / `-xl` / `-2xl` / `-3xl` | 4 / 8 / 12 / 16 / 24 / 32 / 48 / 64 px |
| 圆角 | `--radius-sm` / `-md` / `-lg` / `-pill` | 6 / 10 / 14 / 999 px |
| 高度 | `--control-h` / `--bar-h` / `--nowbar-h` | 36 / 56 / 72 px |
| 动效 | `--dur-micro` / `--dur-short` / `--ease-out` | 120ms / 220ms / `cubic-bezier(0.16, 1, 0.3, 1)` |
| 层级 | `--z-base` / `-raised` / `-sticky` / `-sticky-nav` | 1 / 10 / 200 / 300 |

正文行高 1.6；标题行高 1.1（仅 `.stage h1`）、字重 600、`text-wrap: balance`。

## 3. 布局规则

- **容器**：`.main` 内边距 `32px 32px (72px + 48px)`；底部那项给正在播放条留位。
- **沉浸式舞台**：用负外边距冲破容器——上 `-88px`（顶栏高 56 + 容器上内边距 32），左右各 `-32px`；`min-height: 100dvh`；内容靠底对齐。
- **网格**：`repeat(auto-fill, minmax(min(168px, 100%), 1fr))`，行距 24px、列距 16px。**注意** `minmax()` 不能嵌套，写成 `minmax(168px, minmax(0, 1fr))` 整条声明会被浏览器丢弃，网格退化成单列整宽。
- **横向货架**：`grid-auto-flow: column`，列宽 `minmax(220px, 280px)`，列距 16px，可横向滚动。
- **屏幕切换**：有 JS 时 `html.js-app .screen { display: none }`，仅 `.is-active` 显示；无 JS 时所有屏堆叠成一份长文档，屏间 `margin-top: 64px`（该规则必须限定在 `html:not(.js-app)`，否则单屏模式下非首页会多出顶部空白）。
- **数据状态**：每个 `.region` 下放四个 `[data-state]` 分支（`full` / `loading` / `empty` / `error`），由 `html[data-state]` 决定显示哪一个；不传参数时默认 `full`。

## 4. 组件规格

### 4.1 顶栏 `.topbar`

`position: sticky; top: 0; z-index: 300; height: 56px; padding: 0 32px; background: var(--color-paper); border-bottom: 1px solid var(--color-rule)`。

| 子件 | 规格 |
| --- | --- |
| `.brand` | flex，间距 8px，字重 600，不换行；logo `22×22` |
| `.segmented` | 内边距 4px，底 `--color-paper-2`，圆角 pill；项高 `36 - 8 = 28px`，左右内边距 12px；`[aria-pressed="true"]` 底 `--color-paper`、字 `--color-ink`、字重 600 |
| `.nav` | 间距 4px，左外边距 16px；项高 36px，左右内边距 12px，圆角 6px，字 `--color-ink-2` 13px，不换行；悬浮底 `--color-paper-2` + 字 `--color-ink`；`[aria-current="page"]` 底 `--color-paper-3` + 字 `--color-ink` + 字重 600 |
| `.icon-btn` | `36×36`，圆角 6px，1px 透明描边，字 `--color-ink-2`；悬浮底 `--color-paper-2`；按下 `translateY(1px)`；**必须有 `aria-label`** |

**透明叠加态**（`html.over-stage`）：背景换成 `linear-gradient(to bottom, var(--color-stage-scrim) 0%, transparent 100%)`，下边框透明；`.brand` / `.nav a` / `.icon-btn` 文字换 `--color-stage-ink`；悬浮底换 `--color-stage-chip`；当前页底换 `--color-stage-chip`；`segmented` 底换 `--color-stage-chip`，按下项底换 `--color-stage-rule`。

**切换条件**：仅当「当前屏有舞台」且 `scrollY < 4` 时为透明叠加态；一开始滚动立刻回到实心。判断依据必须是滚动位置，**不能**用「舞台是否滚完」——否则正文会从透明导航下面透出来。

### 4.2 沉浸式舞台 `.stage`

`position: relative; overflow: hidden; display: flex; align-items: flex-end; min-height: 100dvh; color: var(--color-stage-ink)`。

| 子件 | 规格 |
| --- | --- |
| `.stage-img` | 绝对定位铺满，`object-fit: cover`；主视觉加 `fetchpriority="high"`，`alt=""` |
| `.stage-scrim` | 两层渐变叠加：`to top`（`--color-stage-scrim` 0% → transparent 62%）+ `to right`（0% → transparent 58%） |
| `.stage-body` | `max-width: 780px`，内边距 `48px 32px (72px + 32px)`——底部留出正在播放条 |
| 标题 `h1` | 40px / 行高 1.1 / 字距 -0.01em / 上下外边距 12px |
| 正文 `p` | 最大 62ch，字 `--color-stage-ink-2` |
| `.actions` | flex 可换行，间距 12px，上外边距 24px |
| `.chips` | flex 可换行，间距 8px，上外边距 16px |
| 按钮覆盖 | 描边 `--color-stage-rule`，字 `--color-stage-ink`，悬浮底 `--color-stage-chip` |
| 芯片覆盖 | 底 `--color-stage-chip`，字 `--color-stage-ink-2`，悬浮底 `--color-stage-rule` |

### 4.3 按钮 `.btn`

高 36px，左右内边距 16px，1px `--color-rule` 描边，圆角 pill，透明底，字 `--color-ink` 13px，不换行。

- 悬浮：底 `--color-paper-2`
- 按下：`translateY(1px)`
- 禁用（`[disabled]` / `[aria-disabled="true"]`）：`opacity: 0.55` + `cursor: not-allowed`
- `.btn-primary`：底与描边 `--color-accent`，字 `--color-accent-ink`，字重 600；悬浮底与描边换 `--color-accent-text`
- 过渡只写 `background-color` / `border-color` / `transform`

**一页只有一个实心主按钮**；次要动作一律用描边按钮。

### 4.4 芯片 `.chip` / 元信息 `.meta` / 进度 `.progress` / 徽标 `.badge`

| 组件 | 规格 |
| --- | --- |
| `.chip` | 高 28px，左右内边距 12px，圆角 pill，底 `--color-paper-3`，字 `--color-ink-2` 12px，不换行；`a.chip` 悬浮底 `--color-paper-2` + 字 `--color-ink` |
| `.meta` | flex 可换行，间距 12px，字 `--color-muted` 13px；其中 `.figure` 用 `tabular-nums` + `--color-ink-2`。**不要用 `·` 连接**，靠间距分隔 |
| `.progress` | 高 3px，底 `--color-paper-3`，圆角 pill，溢出裁剪；内部 `<i>` 宽为百分比，底 `--color-accent` |
| `.badge` | 绝对定位在 `.thumb` 右上角（偏移 8px），`22×22`，圆角 pill，底 `--color-paper`，字 `--color-ink`；纯图标时带 `aria-label` |

### 4.5 卡片 `.card`

`display: flex; flex-direction: column; gap: 8px; min-width: 0`。

| 子件 | 规格 |
| --- | --- |
| `.poster` | 2:3，`object-fit: cover`，圆角 10px，底 `--color-placeholder`；`alt=""` + `loading="lazy"` |
| `.still` | 16:9，其余同 `.poster` |
| `.thumb` | `position: relative`，承载徽标与进度条 |
| `.card-title` | 13px，字重 600，单行省略 |
| `.card-sub` | 12px，`--color-muted`，`tabular-nums` |
| 悬浮 | 图片 `translateY(-2px)`，220ms |

**没有图时**用 `.plate` 占位板（`--color-placeholder` 底 + 28px 胶片字形），不要用图库照片顶替。

### 4.6 列表行 `.list-row`

基础：`grid-template-columns: 160px minmax(0, 1fr) auto; gap: 16px; align-items: center; padding: 12px 0; border-top: 1px solid var(--color-rule)`，最后一行补下边框。`h3` 15px；`p` 13px `--color-muted`；右侧 `.figure` 12px `--color-muted` + `tabular-nums` + 右对齐。

| 变体 | 规格 |
| --- | --- |
| `.list-row.episode` | 两列 `minmax(0, 1fr) auto`；集号放在 `<h3>` 内的 `<span class="ep-num">`（`inline-block`，宽 44px，`tabular-nums`）。**不要把集号单独放成一列**，会被判为 eyebrow；也**不要给集号单独上色**，会被判为标题里的强调词 |
| `.cat-row` | 三列 `32px minmax(0, 1fr) 20px`，内边距 `16px 0`；图标色 `--color-accent-text` |

### 4.7 表单 `.field` / `.input` / `.select` / `.switch` / `.savebar`

| 组件 | 规格 |
| --- | --- |
| `.field` | 纵向 flex，间距 4px，最大宽 520px；相邻字段上外边距 16px；`label` 13px 字重 600 |
| `.hint` | 12px `--color-muted`，**`min-height: 1lh`**（预留一行高度，避免校验信息把布局顶开） |
| `.input` / `.select` | 高 36px，左右内边距 12px，1px `--color-muted` 描边，圆角 6px，底 `--color-paper`；悬浮底 `--color-paper-2`；焦点时 `outline-color: var(--color-focus)`；占位符 `--color-muted` |
| `.switch` | 横向 flex，间距 12px，13px；`input` 18×18，`accent-color: var(--color-accent)` |
| `.savebar` | `position: sticky; bottom: 0; z-index: 200`，内边距 `12px 0`，底 `--color-paper`，上边框 `--color-rule`；`.note` 12px `--color-muted`，`margin-inline-end: auto` 把按钮推到右侧 |

原生控件（复选框、下拉弹层、滑块）靠 `color-scheme` 跟随模式：浅色 `light`、深色 `dark`，在令牌块里声明，**不要**靠 `accent-color` 硬凑。

### 4.8 正在播放条 `.nowbar`

`position: fixed; bottom: 0; z-index: 200; height: 72px; padding: 0 32px; background: var(--color-paper-2); border-top: 1px solid var(--color-rule)`。

- `.now-title` 13px 字重 600 单行省略；`.now-sub` 12px `--color-muted`
- `.seek` `flex: 1; min-width: 120px; accent-color: var(--color-accent)`
- `.time` 12px `tabular-nums` 不换行
- 仅 `html[data-bar="on"]` 时显示

### 4.9 状态块 `.state` / 骨架 `.skeleton`

- `.state`：`grid`，`place-items: start`，间距 12px，内边距 `48px 32px`，底 `--color-paper-2`，圆角 14px；`h3` 17px；`p` `--color-muted` 最大 48ch。空态和错误态都带一个动作按钮。
- `.skeleton`：底 `--color-paper-3`，圆角 10px，`pulse 1.6s` 动画；`.skeleton-text` 高 12px、圆角 6px。骨架必须和真实内容同尺寸，否则加载完成时会跳动。

## 5. 无障碍与动效

- **焦点**：全局 `:focus-visible { outline: 2px solid var(--color-focus); outline-offset: 2px }`；输入框用内描边（`outline-offset: -3px`）。
- **语义**：导航项用 `aria-current="page"`；来源切换用 `aria-pressed`；纯图标按钮必须有 `aria-label`；装饰性 SVG 一律 `aria-hidden="true"`；图片 `alt=""`（片名由旁边的标题承担）。
- **标题层级**：每屏一个 `h1`；卡片标题、设置分类标题用 `h2`，不要从 `h1` 跳到 `h3`。
- **减少动效**：`@media (prefers-reduced-motion: reduce)` 下把动画和过渡时长压到 1ms，并关掉骨架脉冲。
- **页面级**：`overflow-x: clip`、`scrollbar-color: var(--color-rule) transparent`、`caret-color: var(--color-accent)`、`::selection` 用强调色。

## 6. 校验方式

改动设计稿后跑静态门槛，深色与浅色各一次：

```
node "C:\Users\tao99\.claude\skills\hallmark\scripts\sloplint.mjs" docs/ui-preview/index.html --scope app
```

浅色需要先造一份把 `data-mode="dark"` 换成 `data-mode="light"` 的临时副本再跑。门槛结果当前为 **0 FAIL / 0 REFLEX / 0 WARN**。

**静态门槛查不出布局问题**，必须实际渲染看过。以下四类问题只有渲染才会暴露：非法 CSS 被整条丢弃、规则被后定义的同名选择器覆盖、透明导航下的文字穿透、原生控件不跟随主题。

渲染层（`sloplint --render`）需要 `puppeteer-core`，当前未安装，所以渲染类门槛（F17–F20、F25 等）没有机器校验。

## 7. 给 LLM 的硬性约束

**必须做**

1. 颜色、字号、间距、圆角、时长一律 `var(--*)`，不写字面量。
2. 舞台内部只用 `--color-stage-*`，不用 `--color-paper` / `--color-ink`。
3. 每个可交互元素都要有 `:focus-visible` 可见焦点。
4. 数字（年份、评分、时长、集号、进度）加 `font-variant-numeric: tabular-nums`。
5. 图片：海报 2:3、剧照 16:9；主视觉 `fetchpriority="high"`，其余 `loading="lazy"`；缺图用 `.plate` 占位板。
6. 新增屏幕时补齐 `full` / `loading` / `empty` / `error` 四个分支。

**不要做**

1. 不要在令牌块外写 `#000`、`#fff`、`oklch(0% …)`、`oklch(100% …)`。
2. 不要写 `transition: all`，只过渡 `transform` / `opacity` / `background-color` / `color` / `border-color`。
3. 不要用 emoji 当图标；图标用内联 SVG，`stroke-width` 1.6–2.4。
4. 不要用 `·` 连接元信息。
5. 不要写 `minmax(a, minmax(b, c))`——嵌套 `minmax()` 非法。
6. 不要用 `vh` 给首屏定高，用 `dvh`。
7. 不要新增侧栏导航、自绘窗口标题栏——本次范围外。
8. 不要把 `details.preview` 搬进产品。
9. 不要给标题里的某个词单独上色（会被判为「强调词」），标题一个颜色到底。

## 8. Flutter 落地映射

| 设计稿 | Flutter |
| --- | --- |
| `--color-*` 页面组 | `ColorScheme`（`surface` / `onSurface` / `primary` / `outline` 等） |
| `--color-stage-*` | **`ThemeExtension`**——它们不随亮度变化，放进 `ColorScheme` 会被明暗分支污染 |
| `--text-*` | `TextTheme` |
| `--space-*` / `--radius-*` / `--control-h` | 常量类 |
| `--ease-out` | `Cubic(0.16, 1, 0.3, 1)`，不要用 `Curves.easeOut` 近似 |
| `.stage` | `Stack`：`Image`（`BoxFit.cover`）+ 渐变遮罩 + 底部对齐的内容列 |
| 透明叠加导航 | `Stack` + `ScrollController` 监听 `offset < 4`，或 `SliverAppBar` |
| `.grid` | `GridView` + `SliverGridDelegateWithMaxCrossAxisExtent(maxCrossAxisExtent: 168, crossAxisSpacing: 16, mainAxisSpacing: 24)` |
| `.row` | 横向 `ListView.builder`，项宽 220–280 |
| 四个数据状态 | 显式状态分支（`AsyncValue` 或自建枚举），不要只判 `null` |

**现有 `app/` 的已知差距**（详见 `docs/zh-CN/11-ui-migration-code-review.md`）：`MeowTokens.copyWith` 是 `=> this` 空实现，任何令牌覆盖都不会生效，落地前必须先修；主题缺 `textTheme`、`scrollbarTheme`、`pageTransitionsTheme`；全应用只有 1 个 `AnimatedContainer`，动效基本没接。

> **2026-12-09 已落地**：`MeowTokens` 按本文档扩展（页面组 / 舞台组 / 语义组、字号、间距、圆角、控件高度、动效常量），`copyWith` 与 `lerp` 补全；主题补 `textTheme`、`scrollbarTheme`、`pageTransitionsTheme`、按钮 / 芯片 / 输入框 / 开关主题。已按第 4 节调整：卡片（2:3、10px 圆角、悬浮上浮 2px/220ms）、网格（168/16/24）、状态块、正在播放条（72px）、表单（36px 控件、1px 描边、6px 圆角）、顶栏（56px/36px 项）、详情页元信息（无 `·` 连接、数字 tabular）、剧集列表行（160px 剧照 + 15px 标题 + 集号 44px 内联）、季节芯片与舞台配色。仍有部分局部间距使用字面量，后续清理。

> **追加**：首页与详情页的顶栏已改为沉浸式——作品图延伸到窗口顶端，顶栏用 `stageScrim` 渐变 + `stageInk` 文字，滚动 4px 后恢复实心纸面；侧栏模式不套用。新增可选窗口材质 `ui.backdrop: mica`（Windows 11 22H2+，`flutter_acrylic`），启用时顶层表面半透明、内容区留出 Mica；Windows 10 与其他平台自动回落实心。

## 9. 已知缺口

- 列表行（剧集行、设置分类行）**没有悬浮态**，只有全局焦点环。
- **`.btn-primary` 的悬浮态对比度不达标**：深色模式下悬浮底 `--color-accent-text`（`oklch(72% 0.150 25)`，相对亮度约 0.35）配 `--color-accent-ink`（近白），实测对比度约 **2.5:1**，低于 4.5:1 的要求；默认态（`--color-accent` 配 `--color-accent-ink`）实测约 5.0:1，达标。静态门槛没有报出这一条。
- 舞台在浅色模式下仍是一条深色照片带，与下方浅色页面之间是硬边。这是有意的取舍（照片区不反色）。
- 剧集行没有剧照位，只有文字；设计稿没有为分集单独准备剧照。
- 媒体库只做了一屏网格，「最近观看 / 剧集 / 合集」三个导航项都指向同一屏。
- 剧照全部是生成的占位图（`docs/ui-preview/img/`，16 张共 33.4 MB），不是真实海报。
- 渲染层门槛未跑（缺 `puppeteer-core`）。
