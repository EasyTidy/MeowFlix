# Lumen · 流明
影视 App 的 Flutter 控件系统 · v1.0

暗场为底，铜金只留给播放。
本目录既是设计文件，也是可以直接跑起来的代码。

---

## 一句话设计主张

**影院里没有多余的灯。** 所以整个界面只用一种强调色（铜金 #E8B45F），它只出现在四个地方：播放、主按钮、选中态、进度。一屏最多两处实心金块，画面才不会脏。

---

## 颜色

| 角色 | Token | 深色 | 用途 |
|---|---|---|---|
| 画布 | `canvas` | `#08090C` | 页面底，比纯黑略偏蓝，避免 OLED 上的死黑 |
| 面板 | `surface` | `#101218` | 卡片、面板 |
| 控件底 | `raised` | `#171A22` | 输入框、按钮、标签 |
| 弹层 | `overlay` | `#1F232C` | 下拉菜单、搜索浮层、开关轨道 |
| 描边 | `hairline` | `#FFFFFF12` | 1px 发丝线，永远不用纯灰 |
| 正文 | `textPrimary` | `#F4F5F7` | 不纯白，长时间看不刺眼 |
| 次要 | `textSecondary` | `#9AA1AF` | 说明、元信息 |
| 弱 | `textTertiary` | `#626878` | 占位符、计数、提示 |
| 强调 | `accent` | `#E8B45F` | 播放 / 主操作 |
| 危险 | `danger` | `#F2555A` | 只用 12% 底 + 红字 |
| 信息 | `info` | `#6E9CF6` | IMAX、投屏 |
| 成功 | `success` | `#4FC49A` | 缓存完成 |

浅色是一套等价映射（`LumenColors.Light`），米白 `#F6F5F2` 打底，金降饱和到 `#B67A22`——同一种语义，不换组件代码。

## 字阶

`display 32/700` · `title 22/600` · `headline 17/600` · `body 15/400` · `label 13/500` · `caption 11/500 (+0.4)`

数字（评分、时长、集数）一律用 `LumenType.numeric`，开 `tabularFigures`，避免跳动。

## 间距与圆角

4pt 网格：`4 8 12 16 20 24 32 40 48`，页面边距 20，卡片内留白 16。
圆角：`6 / 10 / 14 / 20 / 999`。按钮和输入框统一 14，卡片与菜单 20 / 14，胶囊一律 999。

## 高度

按钮 `48 / 38 / 32`，输入框 54，搜索 48，图标按钮触达区 44×44，Hero 播放键 76（大号 88）。

---

## 组件与决策

### 按钮
- 主按钮金色实心，顶部一道 16% 白色渐变模拟金属反光——这是它看起来「亮」而不是「黄」的原因。
- 次按钮用 `raised` + 发丝线，与卡片同色，只「浮起来一点」。
- 危险操作不做实心红，12% 红底 + 红字，二次确认才是真正的防线。
- 按下 0.97 / 120ms，不做弹跳。

### 播放
- Hero 播放键 = 金色圆面 + 外圈 3.4px 进度环 + 28px 柔光。全 App 唯一允许 `emphasized` 曲线的控件（0.94 → 1 带一点回弹）。
- 迷你播放键 40px，42% 黑 + 12px 模糊，只在海报上出现。
- 进度条 3px：已看金 / 缓冲白 30% / 剩余 14%；继续观看卡贴底 2px，不抢画面。

### 下拉选择
- 不用 `PopupMenuButton`：撑不开自定义行高和分组。用 `OverlayPortal + CompositedTransformFollower`，菜单贴住触发器，200ms 淡入 + 上移 4px。
- 禁用项不隐藏——用户需要知道有更好的，只是拿不到。用锁图标 + 40% 透明。
- 行高 42，分组标题 10px 全大写 + 1.2 字距。

### 输入框
- 三态：静默 1px 发丝线 → 聚焦金线 1.5px + 4px 光环（`0 blur + 4 spread`，比糊一片更克制）→ 错误红 + 16% 红环。
- 标签在框外，聚焦时变金；用 `ContentPadding` 而非浮动标签，中文标签浮动容易挤。

### 搜索
- 胶囊 48 高，右侧 `⌘K` 提示；点击/聚焦才展开浮层（最近搜索 → 发现 → 结果）。
- 结果行 38×54 缩略图 + 标题 + 「年份 · 类型」。命中文字**不做高亮染色**——海报已经够花了。

### 海报卡
- 2:3、圆角 14；角标左上 8px；标题排在图外（海报上的字不可控，绝不往图里塞标题）。
- hover 上浮 2px + e2 阴影，仅桌面/web 有意义。

---

## 文件结构

```
lib/theme/lumen_tokens.dart   色 · 字 · 距 · 角 · 影 · 动效（唯一数值来源）
lib/theme/lumen_theme.dart    ThemeData 装配 + LumenPalette 语义色扩展
lib/widgets/lumen_buttons.dart   LumenButton / IconButton / Segmented / Tag
lib/widgets/lumen_play.dart      HeroPlayButton / MiniPlay / ContinueWatchingCard
lib/widgets/lumen_fields.dart    TextField / SearchField / SearchOverlay / ResultTile
lib/widgets/lumen_dropdown.dart  LumenSelect<T>
lib/widgets/lumen_misc.dart      Badge / Rating / Switch / Progress / PosterCard / Skeleton
lib/main.dart                 控件总览页（flutter run 直接看）
showcase/index.html           控件总览（可交互）
showcase/pc.html              PC 版式 · 左侧图标轨
showcase/topnav.html          PC 版式 · 顶部导航（含分类大面板与二级 tab）
```

## 接入

```dart
MaterialApp(
  theme: LumenTheme.dark(),
  home: ...,
);
```

页面里取语义色：`LumenPalette.of(context).textSecondary`。不要让业务代码出现 `Colors.grey`。

要求 **Flutter 3.27+**（用了 `Color.withValues` 与 `DialogThemeData`），无第三方依赖。

## 落地提醒

1. **模糊有代价**：整屏只允许一处 `BackdropFilter`（导航栏或搜索浮层）。海报卡不要用模糊做 hover，中低端机会掉帧。
2. **图片三件套**：海报请给 `cacheWidth`、`filterQuality: FilterQuality.low`，加载前用固定底色占位，否则列表滚动会闪白。
3. **动效克制**：除播放键外全部 120–200ms 标准曲线。
4. **不要新增颜色**：缺语义色时先在 `LumenPalette` 加字段，不要就地 `Color(0x...)`。