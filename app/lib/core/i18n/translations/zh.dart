/// Chinese copy, the source language.
///
/// Every key used by the app must exist here, and the value must be non-empty;
/// `i18n_test.dart` enforces both. Keys are stable identifiers (`nav.movies`),
/// never the text itself, so copy can be reworded without touching call sites.
///
/// Keep the section comments aligned with `en.dart` so a reviewer can diff the
/// two files side by side.
library;

const Map<String, String> zhMessages = {
  // Navigation and page titles.
  'nav.home': '首页',
  'nav.recent': '最近观看',
  'nav.movies': '电影',
  'nav.tv': '剧集',
  'nav.collections': '合集',
  'nav.search': '搜索',
  'nav.settings': '设置',
  'page.home': '首页',
  'page.recent': '最近观看',
  'page.movies': '电影',
  'page.tv': '剧集',
  'page.collections': '合集',
  'page.genre': '类型',
  'page.detail': '详情',
  'page.search': '搜索',
  'search.hint': '搜索标题、演员…',
  'search.prompt': '输入关键词开始搜索',
  'search.empty': '没有找到匹配的内容',
  'search.emptyHint': '换个关键词试试',

  // Shell: title bar, status banner, now-playing strip, startup.
  'shell.nowPlaying': '正在播放',
  'shell.pause': '暂停',
  'shell.resume': '继续',
  'shell.stop': '停止',
  'shell.connecting': '正在连接',
  'shell.connectionLost': '连接已断开，正在重连',
  'shell.waitingDaemon': '正在等待 MeowFlix 启动',
  'shell.versionMismatch': '界面与守护进程版本不一致',
  'shell.localLibrary': '本地媒体库',
  'shell.mediaServer': '媒体服务器',

  // Shared actions.
  'common.retry': '重试',
  'common.loadFailed': '加载失败',
  'common.play': '播放',
  'common.resume': '继续观看',
  'common.watched': '已看',

  // Home: billboard and shelves.
  'home.empty': '媒体库里还没有内容',
  'home.emptyHint': '扫描完成后这里会显示轮播与货架',

  // Detail page.
  'detail.overview': '简介',
  'detail.seasons': '分季',
  'detail.season': '第 {n} 季',
  'detail.specials': '特别篇',
  'detail.episodes': '{n} 集',
  'detail.files': '文件',
  'detail.cast': '演职员',
  'detail.notFound': '这个条目已经不存在',
  'detail.minutes': '{n} 分钟',
  'detail.markWatched': '标记已看',
  'detail.markUnwatched': '标记未看',
  'detail.favorite': '收藏',
  'detail.unfavorite': '取消收藏',
  'detail.versions': '版本',
  'detail.audio': '音频',
  'detail.chapters': '章节',
  'detail.chapter': '章节 {n}',
  'detail.default': '（默认）',
  'detail.audioTrack': '音轨 {n}',

  // Not-yet-migrated pages.
  'placeholder.underConstruction': '此页面正在建设中',
  'placeholder.stageHome': '阶段 3：轮播、取色背景、货架',
  'placeholder.stageSearch': '阶段 3：关键词搜索、演职员搜索',
  'placeholder.stageDetail': '阶段 3：分季分集、演职员、版本 / 音轨 / 章节',
  'placeholder.stageSettings': '阶段 4：表单渲染器与各分类',

  // Media grid.
  'grid.empty': '暂无内容',
  'grid.emptyHint': '扫描媒体库后这里会显示海报',

  // Settings categories.
  'settings.general': '常规',
  'settings.playback': '播放',
  'settings.server': '媒体服务器',
  'settings.scrape': '刮削',
  'settings.library': '媒体库',
  'settings.update': '更新',
  'settings.about': '关于',

  // Daemon status card.
  'status.state': '状态',
  'status.version': '版本',
  'status.config': '配置',
  'status.error': '错误',
  'status.note': '提示',
};
