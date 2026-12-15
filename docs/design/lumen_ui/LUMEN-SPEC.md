# LUMEN · 流明 — 实现契约（v1.0）

> 这不是设计稿，是一份**给 AI 智能体读的施工规范**。
> 目标：任何人（或 AI）按这份文件实现，出来的东西和参考实现一致，而不是"看起来差不多"。

---

## 0. 先读这一段：为什么照着图做会偏

设计稿给的是**结果像素**，AI 缺的是**决策规则**。三个必错的地方：

| 偏差来源 | 现象 | 本文件的解法 |
|---|---|---|
| 目测近似 | `#111` 代替 `#101218`，16px 代替 14px | §2 所有数值是 token，**禁止近似** |
| 只做静态 | 没有 hover / focus / disabled / 空态 | §3 每个组件都有**状态矩阵** |
| 写死尺寸 | 换屏就散、换语言就断 | §4 布局用**公式**（clamp / vh / 栅格） |

**给 AI 的使用协议（照做，别跳步）：**

1. 读完本文件，先输出一份 tokens 摘要（颜色 / 字阶 / 圆角 / 动效各一行），作为"我读到了"的自证。
2. 检查你要改的项目是否已有等价 token。**没有就报告，不要自造。**
3. 实现顺序固定：tokens → 页面骨架 → 组件 → 状态 → 响应式 → 自检。
4. 每个组件做完，对照 §3 的尺寸表与状态矩阵逐条核。
5. 交付时附「偏差申报」：哪些条目没做到、为什么。**没做到却不说，比做不到更糟。**

---

## 1. 设计意图（三条可判定的规则）

不是形容词，是可以拿来做代码审查的规则。

**R1 · 一屏一金块。**
`accent` 只允许出现在四类元素：播放控件、主按钮、选中态、进度条。同一屏内**实心金色块 ≤ 2 个**（含播放键）。超了就是错。

**R2 · 层级不用边框。**
禁止用 `border: 1px solid #333` 分割内容。层级只允许三种手段：
① 明度差（canvas → surface → raised → overlay）；
② 渐变遮罩（`linear-gradient` 把内容"坐进"背景）；
③ 悬停抬升（`translateY(-2~-4px)` + 阴影加深）。

**R3 · 文字永远压在遮罩上。**
任何文字叠在图片上，必须垫一层渐变：底部 40% 起渐深到 85–92% 不透明。没有例外。

---

## 2. Tokens（唯一真相）

改设计 = 只改这一节。**任何地方出现 `#` 开头的色值或裸数字，都要能在这里找到出处。**

### 2.1 颜色 · 深色（默认）

```json
{
  "canvas":        "#08090C",
  "surface":       "#101218",
  "raised":        "#171A22",
  "overlay":       "#1F232C",
  "hairline":      "#12FFFFFF",
  "hairlineStrong":"#29FFFFFF",
  "textPrimary":   "#F4F5F7",
  "textSecondary": "#9AA1AF",
  "textTertiary":  "#626878",
  "accent":        "#E8B45F",
  "accentPressed": "#D19E48",
  "accentSoft":    "#1FE8B45F",
  "onAccent":      "#1A1305",
  "info":          "#6E9CF6",
  "success":       "#4FC49A",
  "warning":       "#F0B429",
  "danger":        "#F2555A",
  "dangerSoft":    "#1FF2555A"
}
```

| 名字 | 用途（唯一） | 禁止用于 |
|---|---|---|
| canvas | 页面底 | 卡片底 |
| surface | 面板 / 卡片底 | 按钮底 |
| raised | 按钮、输入框、标签片底 | 弹层 |
| overlay | 下拉菜单、搜索浮层、开关轨道 | 卡片底 |
| hairline | 1px 描边、分割线 | 文字 |
| accent | 见 R1 | 装饰、图标默认色 |
| danger | 仅 12% 底 + 红字 + 红描边 | 实心红按钮 |

### 2.2 浅色映射（同一语义，换值不改结构）

```json
{
  "canvas":"#F6F5F2","surface":"#FFFFFF","raised":"#FBFAF7","overlay":"#FFFFFF",
  "hairline":"#14000000","hairlineStrong":"#29000000",
  "textPrimary":"#14161B","textSecondary":"#5C6270","textTertiary":"#8A909E",
  "accent":"#B67A22","accentSoft":"#1FB67A22","onAccent":"#FFFFFF","danger":"#D8383E"
}
```

> 实现要求：颜色必须走**变量层**（CSS 自定义属性 / `LumenPalette` 扩展 / SwiftUI Environment），
> 不允许在组件里写死 `if (dark) #x else #y`。

### 2.3 字阶

| Token | size / line-height / weight / letter-spacing | 用途 |
|---|---|---|
| display | 32 / 1.2 / 700 / -0.6 | 详情页片名（PC 可到 38–60，见 §4） |
| title | 22 / 1.27 / 600 / -0.3 | 页面标题 |
| headline | 17 / 1.4 / 600 / -0.1 | 区块标题 |
| body | 15 / 1.47 / 400 / 0 | 正文、简介 |
| label | 13 / 1.38 / 500 / 0 | 元信息、按钮文字（按钮用 15/600） |
| caption | 11 / 1.45 / 500 / +0.4 | 角标、计数、辅助说明 |
| numeric | 13 / 1.3 / 500 / 0 + `tabular-nums` | 评分、时长、集数（**必须等宽数字**） |

字体栈：`Inter → PingFang SC → Noto Sans SC → system-ui`。
中文不用衬线，英文不用全大写（除 `caption` 的标签类文字，字距 +1.2）。

### 2.4 间距 / 圆角 / 尺寸

```
间距（4pt 网格）：2 4 8 12 16 20 24 32 40 48
页面左右边距：20（移动）｜ clamp(28px, 3.2vw, 56px)（PC）
卡片内留白：16
圆角：xs 6 · sm 10 · md 14 · lg 20 · xl 28 · full 999
```
> 例外只有一处：PC 版式的**容器**（封面缩略 12、面板 16）。组件内部一律 14，不要混用。
| 组件 | 尺寸 |
|---|---|
| 按钮 | 高 48 / 38 / 32，左右内边距 20 / 16 / 12 |
| 输入框 | 高 54（多行最小 96） |
| 搜索框 | 高 48（PC 34） |
| 图标按钮 | 44 × 44，图标 20 |
| Hero 播放键 | 76（大号 88），进度环 3.4px |
| 迷你播放键 | 40 |
| 海报 | 宽 118 起，比例 2:3，圆角 14 |
| 底部 tab | 高 56 + 安全区 |

### 2.5 阴影 / 光晕（只有这四个）

```css
--e1: 0 1px 2px rgba(0,0,0,.40);                          /* 按钮、开关拇指 */
--e2: 0 8px 24px rgba(0,0,0,.45);                         /* 卡片悬停 */
--e3: 0 20px 48px rgba(0,0,0,.55);                        /* 弹层、菜单 */
--glow: 0 8px 28px rgba(232,180,95,.25), 0 4px 12px rgba(0,0,0,.40);  /* 仅播放键 */
--ring: 0 0 0 4px rgba(232,180,95,.30);                   /* 聚焦光环，0 模糊 */
```
> 聚焦环必须用 `0 0 0 4px`（硬环），不要用 `blur`。糊一片在暗色界面上会脏。

### 2.6 动效（三档，不要第四节）

```
fast 120ms · base 200ms · slow 320ms
standard   cubic-bezier(.2, 0, 0, 1)     ← 默认，进出场都用它
emphasized cubic-bezier(.05, .7, .1, 1)  ← 只给：播放键回弹、菜单展开、分段滑块
```
**禁止**：所有控件集体 `transition: all .3s`；禁止弹跳超过 1.04 倍。

### 2.7 模糊（有性能代价，一屏最多一处大范围）

```
内边距模糊 blur(12px)  ← 迷你播放键、小浮层
导航栏     blur(24px)
弹层/菜单  blur(32px)
```
---

## 3. 组件契约（16 个）

每个组件给：**用途 / 结构树 / 尺寸 / 状态矩阵 / 不可省略的细节 / 常见错误**。
标 ★ 的是"看起来简单、实际最容易做错"的项。

### 3.1 按钮 Button ★

```
[容器 radius 14] padding 0 20 · height 48
 ├ 渐变层：linear-gradient(180deg, rgba(255,255,255,.16), transparent 55%)   ← 仅 primary
 ├ 图标 18px · 间距 8
 └ 文案 15/600
```

| 变体 | 背景 | 文字 | 描边 |
|---|---|---|---|
| primary | accent | onAccent | 无 · e1 |
| secondary | raised | textPrimary | 1px hairline |
| ghost | 透明 | textSecondary | 无 |
| danger | dangerSoft | danger | 1px danger@28% |

| 状态 | 变化 |
|---|---|
| hover | secondary/ghost：底色升一阶（raised→overlay） |
| pressed | **scale .97 @120ms**；primary 底色换 accentPressed |
| disabled | 底色 raised、字 textTertiary、opacity 1、`pointer-events:none` |
| loading | 左侧 16px 环形 loader，文案变"正在…"，禁用点击 |

**不可省略**：primary 顶部那道 16% 白渐变。没有它，金色看起来是"黄"的，不是"亮"的。
**常见错误**：用 opacity .4 做禁用（会透出背景，显脏）；按钮高度用 line-height 撑（必须定高）。

### 3.2 图标按钮 IconButton
44×44 圆形，图标 20，颜色 textSecondary。hover：`rgba(255,255,255,.06)` 底。选中：`accentSoft` 底 + accent 图标。
**不可省略**：热区永远 44，即使视觉只有 20。

### 3.3 分段控件 Segmented
```
[轨道] height 40(32 dense) · padding 3 · radius 999 · bg raised · 1px hairline
 ├ 滑块：absolute，宽 = 1/n，bg overlay + hairline + e1，transform translateX 平移 200ms emphasized
 └ 文本项：flex 1，选中 600 / 未选 500；选中 textPrimary，未选 textSecondary
```
**不可省略**：滑块是**滑动**过去的，不是淡入淡出。这是它和"一排 chip"的唯一区别。
**常见错误**：用背景色切换代替滑块；选中态用金色填充（违反 R1，分段控件不是主操作）。

### 3.4 标签片 Tag
高 30（padding 7/14），radius 999，bg raised，1px hairline，12.5/500。
选中：bg accentSoft、描边 accent@50%、文字 accent、600。

### 3.5 Hero 播放键 HeroPlayButton ★★

```
[外框 76×76]
 ├ 进度环：SVG circle r = (76-3.4)/2，stroke 3.4，从 -90° 起顺时针
 │   轨道 textPrimary@18%，进度 accent，linecap round
 └ 圆面：inset 10，radius 50%，bg accent
      ├ 径向高光：radial-gradient(at 30% 22%, rgba(255,255,255,.45), transparent 62%)
      ├ box-shadow: --glow
      └ 图标：play/pause，尺寸 = 圆面 × .5，颜色 onAccent
```

| 状态 | 变化 |
|---|---|
| hover | 光晕扩大（不放大尺寸） |
| pressed | **scale .94 @180ms emphasized**（全 App 唯一的回弹） |
| playing | 图标换成 pause，交叉淡入 200ms |

**不可省略**：进度环从 12 点开始；pressed 用 emphasized 曲线。
**常见错误**：把播放键做成纯圆形色块（没有环、没有光晕）；用 Material 的 FAB（它的阴影是 Material 的，不是我们的）。

### 3.6 迷你播放键 MiniPlay
40×40 圆，`background: rgba(0,0,0,.42)` + `backdrop-filter: blur(12px)`，图标 22 白色。
默认 opacity .0 → 卡片 hover 时 opacity 1 + scale .9→1。触屏设备常显。

### 3.7 继续观看卡 ContinueWatchingCard
```
宽 236（PC 286）· 16:9
 ├ 圆角 14，底部遮罩 linear-gradient(transparent 45%, #B3000000)
 ├ 居中迷你播放键 44
 ├ 右下角时间 10.5px tabular-nums，白色 90%
 └ 贴底进度条 2px（轨道白 22%，进度 accent）
标题 13.5/600（hover 变 accent）· 副标题 11 textTertiary
```

### 3.8 进度条 ProgressBar
高 3（卡片内 2）。三层：轨道 `textPrimary@14%` → 缓冲 `@32%` → 已看 `accent`。
可拖拽时端点加 12px 圆点（accent + e1）。

### 3.9 输入框 TextField ★

```
[label 12px，间距 6]
[容器 height 54，radius 14，bg raised]
 ├ 左图标 18（有内容时 textTertiary，聚焦时 accent）
 ├ 文本 15/400，光标 accent 宽 1.5
 └ 右图标（清除/可见性）
[helper / error 11px，间距 6]
```

| 状态 | 描边 | 附加 |
|---|---|---|
| 静默 | 1px hairline | — |
| hover | 1px hairlineStrong | — |
| focus | 1.5px accent | `--ring` 4px 硬环 |
| error | 1.5px danger | 红环 4px @16%；helper 变红 |
| disabled | 1px hairline，bg surface | opacity .6，禁止手势 |

**不可省略**：标签在框**外**，聚焦时变 accent。中文用浮动标签会挤。
**常见错误**：用 `OutlineInputBorder` 默认样式（圆角、粗细都不对）；聚焦时只改边框不发光环。

### 3.10 搜索 SearchField / Overlay ★

```
[胶囊 height 48，radius 999，bg raised，1px hairline]
 ├ 放大镜 19 textTertiary（聚焦变 accent）
 ├ 占位"搜索影片、剧集、演员" 14.5 textTertiary
 └ 右侧 ⌘K 键帽：10.5px，1px hairlineStrong，radius 6
```
展开浮层（贴下方 8px，radius 20，blur 32，e3）：
1. **最近搜索**：标题 10px 字距 1.2 + 右侧"清空"；chips（history 图标 + 文字）
2. **发现**：金底 chips（accentSoft + accent + 600）
3. **结果**：行高 70，缩略 38×54（radius 4）+ 标题 14 + `年份 · 类型` 11 + 右侧角标

**不可省略**：结果行**不做关键词高亮**。海报已经够花，再染色就乱。
**常见错误**：搜索框一进来就展开满屏；用模态遮罩挡住整个页面（应该只是浮层，点击外部关闭）。

### 3.11 下拉选择 Select ★

```
[触发器 height 54（紧凑 44），结构同 TextField]
 ├ 左图标 18
 ├ 当前值 14.5（未选时 textTertiary + 占位文案）
 ├ 右侧 hint 11 textTertiary
 └ 箭头 20，展开时 rotate 180° + 变 accent
```
菜单：与触发器**同宽**（或 `max-content` 但需防越界），top +8，radius 14，bg overlay，blur 32，e3，max-height 42vh 可滚动。

| 项状态 | 表现 |
|---|---|
| 默认 | 14px textPrimary，行高 42，左右内边距 8，hover 白 5% |
| 选中 | accent 600 + 右侧 16px 对勾 |
| 禁用 | **不隐藏**，文字 40% + 锁图标 + `pointer-events:none` |
| 分组 | 分组标题 10px 全大写 + 字距 1.2，上边距 8 |

**不可省略**：禁用项要显示。用户需要知道有更好的，只是拿不到。
**常见错误**：用系统 `<select>` 或 Material `PopupMenuButton` 默认样式；菜单居中弹出遮住已选值。

### 3.12 角标 Badge
高 14–16，padding 2/5，radius 3，9.5px/700，字距 0.7。
三款：outline（1px hairlineStrong + textSecondary）｜gold（accentSoft + accent）｜solid（黑 55% + 白）。
**只允许 "新" 用 gold**，因为它有时效。

### 3.13 评分 Rating
一颗金星 15 + 数字 13/600 tabular + `/ 10` 11 textTertiary。紧凑版 13px 星 + 数字。
**不要五颗星**：海报墙上五颗星是噪音，一个数字更快读。

### 3.14 开关 Switch
40×24，radius 999。轨道 off = overlay + 1px hairlineStrong；on = accent。
拇指 20 白 + e1，`transform` 位移 200ms emphasized。

### 3.15 海报卡 PosterCard ★
```
宽 118+（栅格自适应）· 比例 2:3 · radius 14
 ├ 图片（cover，底部 45% 起加深）
 ├ 左上角标组：left 8 / top 8，间距 4
 └ 贴底进度 2px
标题 13.5/500，图**外**，上边距 8；副标题 11 textTertiary
hover：translateY(-2~-3px) + e2 + 标题变 accent
```
**不可省略**：标题永远排在图外。海报上的字不可控（比例、裁切、语言都不定）。
**常见错误**：把片名画在海报图上；用固定宽高（必须比例 + 栅格）。

### 3.16 骨架屏 Skeleton
bg `linear-gradient(100deg, raised 30%, overlay 50%, raised 70%)`，background-size 220%，1.6s 循环。
海报位与最终尺寸**完全一致**，否则加载完会跳。
---

## 4. 页面版式（用公式，不用像素）

### 4.1 移动端（390 × 844）

```
┌────────────── 390 ──────────────┐
│ 状态栏 44（安全区）              │
│ ┌─────────────────────────────┐ │
│ │ Hero 图：全宽 · 高 230       │ │
│ │ 底部 40% 起渐变到 92%        │ │
│ │ left 20 / bottom 32          │ │
│ │ h1 32/700（可两行）           │ │
│ │ meta 12：★8.7 · 2024 · 2h46m │ │
│ │ [播放 40][＋44][↓44] gap 10  │ │
│ └─────────────────────────────┘ │
│ row 标题 14/600 ──────── 全部 ›  │
│ ┌─150─┐ ┌─150─┐  gap 10（出血）  │
├─────────────────────────────────┤
│ tabbar 56 + 安全区 · blur 24     │
└─────────────────────────────────┘
```

### 4.2 PC · 左侧图标轨（1440 × 900）

```
┌ 76 ┬────────────────────────────────────────┐
│ ▣  │ topbar 64：透明 → 滚动后 blur22 + 底边线 │
│ ▢  │ hero clamp(500px, 72vh, 720px)          │
│ ▢  │ 内容左边界 clamp(28px, 3.2vw, 56px)     │
│    │ rows 上间距 26                           │
│    │ posters 6 列 · gap 20/16                │
│ ▢  │ 底部留白 72                             │
└────┴────────────────────────────────────────┘
hero 遮罩：linear-gradient(90deg, canvas 0%, canvas@92% 22%,
           canvas@55% 48%, canvas@10% 75%, canvas@35% 100%)
```

### 4.3 PC · 顶部导航（1440 × 900）

```
┌──────────── nav 68，透明 → scrolled 磨砂 ─────────┐
│ ▣ Lumen  首页 影片 片库⌄ 发现 我的    🔍  ⌘K  头像 │
├───────────────────────────────────────────────────┤
│ hero 从 y=0 开始（页面 main 不做 padding-top）     │
│ 首页 72vh ｜ 详情 52vh                            │
├───────────────────────────────────────────────────┤
│ 详情页：subnav 52，sticky top:68，blur 18         │
│ 简介 剧集³ 演员¹² 相似 技术规格 ─────── 已看 49m   │
└───────────────────────────────────────────────────┘
```

导航状态机：
| 状态 | 背景 | 附加 |
|---|---|---|
| top（scrollY ≤ 40） | `linear-gradient(180deg, canvas@78%, transparent)` | 无 |
| scrolled（> 40） | `rgba(10,11,15,.84)` | blur 22 / 1px 底边 / e2 |
| 搜索框（始终） | `rgba(8,9,12,.42)` + 1px 白 12% | 透明态必需，否则压亮画面不可读 |

### 4.4 断点

| 断点 | 影响 |
|---|---|
| < 640 | 单列；海报 3 列；导航只留 logo/搜索/汉堡；subnav 横向滚动 |
| 640–1000 | 2 列；海报 4 列；隐藏一级导航文字，保留汉堡 |
| 1000–1440 | 6 列；完整导航 |
| ≥ 1600 | 内容不拉伸，hero 仍满宽 |

**公式清单**（照抄，别自己算）：
```
hero 首页   clamp(500px, 72vh, 720px)
hero 详情   clamp(400px, 52vh, 530px)
PC 左右边距  clamp(28px, 3.2vw, 56px)
正文宽度     max-width: 58ch（简介 46ch）
海报栅格     repeat(6, minmax(0,1fr)) → 4 → 3
详情栅格     minmax(0,1fr) 264px，gap clamp(32px,4vw,64px)
```

---

## 5. Flutter 落地映射（若目标是 Flutter）

| 设计 | 实现 | 备注 |
|---|---|---|
| accent / surface / raised… | `LumenPalette extends ThemeExtension` | 用 `LumenPalette.of(ctx)`，不碰 `Colors.grey` |
| 按钮 | `GestureDetector` + `AnimatedScale` + `AnimatedContainer` | **不要** `ElevatedButton`（默认 elevation/最小尺寸/水波纹都不对） |
| 输入框 | `TextField` + `InputDecoration(border: InputBorder.none)` | 外框自己画，`filled:false` |
| 下拉 | `OverlayPortal` + `CompositedTransformFollower` | 不用 `PopupMenuButton`（撑不开行高/分组） |
| 播放键 | `CustomPaint` 画环 + `AnimatedSwitcher` 换图标 | 环用 `drawArc`，从 `-pi/2` 开始 |
| 分段 | `Stack` + `AnimatedAlign` + `FractionallySizedBox` | 滑块是同一 widget 移动，不是重建 |
| 海报 | `Image.network(cacheWidth: maxWidth*3, filterQuality: low)` | 必须给占位底色 |
| 模糊 | `BackdropFilter(ImageFilter.blur(sigmaX:24, sigmaY:24))` | 整屏只许一处 |
| 动效 | `AnimatedScale/AnimatedContainer` + `Cubic(...)` | 不引第三方动画库 |

**必须自绘**：按钮、播放键、分段滑块、进度条、下拉菜单、输入框外框。
**禁止**：`Card`（默认 margin/圆角/elevation）、`ElevatedButton`、`Theme.of(ctx).colorScheme.surfaceTint` 染色。

---

## 6. 十大常见偏差（拿这个自查）

| # | ❌ 错的 | ✅ 对的 | 为什么 |
|---|---|---|---|
| 1 | 金色按钮没有顶部高光 | 加 `rgba(255,255,255,.16)` 渐变 | 少了它金色显脏（棕） |
| 2 | 禁用按钮 `opacity: .4` | 换 raised 底 + textTertiary 字，opacity 1 | 半透明会透出背景，像坏图 |
| 3 | 焦点只用 `border-color` | 1.5px 边 + `0 0 0 4px` 硬环 | 深色底上只换颜色看不出来 |
| 4 | 卡片之间画 1px 分割线 | 加大留白 / hover 底色 | 违反 R2，且线会显廉价 |
| 5 | 片名画在海报图上 | 排在图外，13.5/500 | 海报文字不可控 |
| 6 | 五个星星评分 | 一颗星 + 数字 | 海报墙噪音 |
| 7 | `transition: all .3s` | 只过渡具体属性，120–200ms | all 会让布局属性也动画，掉帧 |
| 8 | 菜单居中弹在触发器上 | 贴下方 8px，同宽，max-height 42vh | 遮住已选值 |
| 9 | 搜索框无底座压在图上 | `rgba(8,9,12,.42)` + 12% 白边 | 亮画面上完全不可读 |
| 10 | 海报固定 160×240 | `aspect-ratio: 2/3` + 栅格 | 换屏必崩 |

---

## 7. 验收清单（实现完逐条打勾，交付时附结果）

**Token 层**
- [ ] 所有颜色来自 token，文件内 grep 不到裸 `#` 值（除 token 定义处）
- [ ] 字号只出现 7 档 + PC 标题的 clamp
- [ ] 圆角只用 6/10/14/20/28/999
- [ ] 动效只有 120/200/320 三档
- [ ] 明暗切换只换变量，不改任何结构

**组件层**
- [ ] 按钮有 hover / pressed / disabled / loading 四态
- [ ] pressed 有 `.97` 缩放，120ms
- [ ] 播放键有进度环，从 12 点起，pressed 用 emphasized
- [ ] 输入框有静默/聚焦/错误/禁用，聚焦有 4px 硬环
- [ ] 下拉菜单禁用项可见（锁 + 40%），当前项有勾
- [ ] 分段控件滑块是"移动"过去的，不是淡入
- [ ] 搜索浮层可点外部关闭、Esc 关闭、⌘K 唤出

**版式层**
- [ ] hero 高度用 clamp，不写死
- [ ] 正文行宽 ≤ 58ch
- [ ] 海报用 `aspect-ratio: 2/3`
- [ ] 640 / 1000 两个断点行为正确
- [ ] 图片上有文字的地方都有渐变遮罩

**验证方法（别凭感觉）**
- 取色：DevTools 吸管 / Flutter 里读 `LumenPalette.of(ctx)`，与 §2 逐个比
- 量距：截图后叠一层 4pt 网格，间距应是 4 的倍数
- 状态：强制 `:hover` / `:focus` / `[disabled]` 各截一张，和 §3 状态矩阵对
- 对照：把参考页与自己实现**同尺寸并排**截图，差异一眼可见

**克制层**
- [ ] 一屏实心金块 ≤ 2
- [ ] 大范围 blur ≤ 1 处
- [ ] 没有为装饰新增颜色
- [ ] 没有第三方 UI 库的默认样式漏出来

---

## 8. 文件索引与一条可直接用的指令

| 文件 | 作用 |
|---|---|
| `LUMEN-SPEC.md` | **本文件**，唯一准绳 |
| `README.md` | 设计说明与决策记录（背景，非规范） |
| `lib/theme/lumen_tokens.dart` | 令牌的 Flutter 实现 |
| `lib/theme/lumen_theme.dart` | ThemeData 装配 + 语义色扩展 |
| `lib/widgets/*.dart` | 组件参考实现 |
| `showcase/index.html` | 控件总览（含明暗、状态演示） |
| `showcase/pc.html` | PC · 左侧图标轨版式 |
| `showcase/topnav.html` | PC · 顶部导航版式（分类面板 + 二级 tab） |

参考实现（网页版）的关键 CSS 片段都在 `showcase/style.css` 与 `pc.css` 里，
但**以本文件的数值为准**；两者若冲突，改代码，不改文件。

### 交给 AI 的指令（复制即用）

```
你是一名严格按规范实现的设计工程师。

1. 先完整阅读 LUMEN-SPEC.md，并输出 tokens 摘要（颜色/字阶/圆角/动效各一行）。
2. 检查当前项目里是否已存在等价 token；缺失的列出来，不要自行发明。
3. 按 §3 的组件契约逐个实现，每个组件做完对照"状态矩阵"和"不可省略的细节"自查。
4. 布局一律使用 §4 的公式，禁止写死像素宽度或高度。
5. 完成后对照 §7 验收清单逐条打勾，并输出"偏差申报"：
   哪些条目没做到、原因、建议的取舍。
6. 任何时候都不允许新增颜色、字号、圆角档位。缺了就停下来问我。

如果某处规范自相矛盾，指出来，不要猜。
```

---

*LUMEN v1.0 · 2026-12 · 契约优先于像素*
