# 设置页 / 资源库前端结构

这个目录通过 `//go:embed web` 打包进程序，新增文件会自动包含，不需要改 Go 代码。
脚本都是普通 `<script>`（不是 ES module），共享全局作用域，因此 **加载顺序很重要**。

## 脚本（按 index.html 中的顺序）

| 文件 | 职责 |
|---|---|
| `i18n.js` | 语言与 `t()` |
| `theme.js` | 明暗主题、原生标题栏、悬浮滚动条 |
| `app.js` | 设置页、状态轮询、刮削管理、通用 `el()/api()` |
| `library-core.js` | 资源库共享状态、卡片/行/主视觉、播放、右键菜单 |
| `library-home.js` | 首页货架、环境色、合集列表/合集详情 |
| `library-browse.js` | 电影/剧集网格、流加载、搜索 |
| `library-detail.js` | 影片/剧集/单集详情、媒体选项 |
| `library-router.js` | 路由、来源切换、导航、窗口集成、启动 |

新增视图时：把它放到对应的 library-*.js，并在 `library-router.js` 的 `route()`
里加一个 case；共享的渲染函数放在 `library-core.js`，不要重复实现卡片/行/播放。

## 样式（按 index.html 中的顺序，顺序即级联优先级）

| 文件 | 职责 |
|---|---|
| `style.css` | 主题变量、设置页通用控件 |
| `library.css` | 资源库基础布局、顶栏、首页、卡片、网格 |
| `library-chrome.css` | 明暗外观、侧边/顶部导航、无边框窗口/标题栏、top_fade |
| `library-pages.css` | 搜索页、详情页媒体选择/封面层、Emby 切换器 |
| `settings.css` | 设置页专属样式（最后加载） |

约定：

- **不要随意调整文件顺序**；后加载的文件本来就会覆盖前面的规则（例如
  `library-chrome.css` 覆盖 `library.css` 的顶栏样式）。需要覆盖时写在对应页面
  的文件里，而不是加到别的文件末尾。
- 页面级样式用 `body.local-home`、`body.detail-art`、`body.local-home-light`
  等作用域前缀，避免影响其他页面。
- 主题相关的颜色/间距优先用 `var(--...)`，不要在页面里硬编码新的全局色值。
- 修改导航/外观时同时检查：首页、详情页、侧边导航、`top_fade: false` 四种组合。
- 临时调试目录统一用 `.tmp-*/`，已在 `.gitignore` 中忽略。
