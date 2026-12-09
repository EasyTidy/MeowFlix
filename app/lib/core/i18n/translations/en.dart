/// English copy, the fallback language.
///
/// This table must stay complete: it is what a partially translated language
/// falls back to, and it is what the English UI shows. `i18n_test.dart` fails
/// when a key is missing here.
///
/// Keep the section comments aligned with `zh.dart`.
library;

const Map<String, String> enMessages = {
  // Navigation and page titles.
  'nav.home': 'Home',
  'nav.recent': 'Recently added',
  'nav.movies': 'Movies',
  'nav.tv': 'TV shows',
  'nav.collections': 'Collections',
  'nav.search': 'Search',
  'nav.settings': 'Settings',
  'page.home': 'Home',
  'page.recent': 'Recently added',
  'page.movies': 'Movies',
  'page.tv': 'TV shows',
  'page.collections': 'Collections',
  'page.genre': 'Genre',
  'page.detail': 'Details',
  'page.search': 'Search',
  'search.hint': 'Search titles, cast…',
  'search.prompt': 'Type a keyword to search',
  'search.empty': 'No matches',
  'search.emptyHint': 'Try a different keyword',

  // Shell: title bar, status banner, now-playing strip, startup.
  'shell.nowPlaying': 'Now playing',
  'shell.pause': 'Pause',
  'shell.resume': 'Resume',
  'shell.stop': 'Stop',
  'shell.connecting': 'Connecting',
  'shell.connectionLost': 'Connection lost, reconnecting',
  'shell.waitingDaemon': 'Waiting for MeowFlix to start',
  'shell.versionMismatch': 'Interface and daemon versions do not match',
  'shell.localLibrary': 'Local library',
  'shell.mediaServer': 'Media server',

  // Shared actions.
  'common.retry': 'Retry',
  'common.loadFailed': 'Failed to load',
  'common.play': 'Play',
  'common.resume': 'Resume',
  'common.watched': 'Watched',

  // Home: billboard and shelves.
  'home.empty': 'Your library is empty',
  'home.emptyHint': 'The billboard and shelves appear after a scan',

  // Detail page.
  'detail.overview': 'Overview',
  'detail.seasons': 'Seasons',
  'detail.season': 'Season {n}',
  'detail.specials': 'Specials',
  'detail.episodes': '{n} episodes',
  'detail.files': 'Files',
  'detail.cast': 'Cast & crew',
  'detail.notFound': 'This item no longer exists',
  'detail.minutes': '{n} min',
  'detail.markWatched': 'Mark watched',
  'detail.markUnwatched': 'Mark unwatched',
  'detail.favorite': 'Favorite',
  'detail.unfavorite': 'Unfavorite',
  'detail.versions': 'Version',
  'detail.audio': 'Audio',
  'detail.chapters': 'Chapters',
  'detail.chapter': 'Chapter {n}',
  'detail.default': '(default)',
  'detail.audioTrack': 'Track {n}',

  // Not-yet-migrated pages.
  'placeholder.underConstruction': 'This page is under construction',
  'placeholder.stageHome': 'Stage 3: carousel, colour sampling, shelves',
  'placeholder.stageSearch': 'Stage 3: keyword and people search',
  'placeholder.stageDetail':
      'Stage 3: seasons, episodes, cast, versions / audio / chapters',
  'placeholder.stageSettings': 'Stage 4: form renderer and categories',

  // Media grid.
  'grid.empty': 'Nothing here yet',
  'grid.emptyHint': 'Posters show up after the library is scanned',

  // Settings categories.
  'settings.general': 'General',
  'settings.playback': 'Playback',
  'settings.server': 'Media server',
  'settings.scrape': 'Scraping',
  'settings.library': 'Library',
  'settings.update': 'Updates',
  'settings.about': 'About',

  // Daemon status card.
  'status.state': 'State',
  'status.version': 'Version',
  'status.config': 'Config',
  'status.error': 'Error',
  'status.note': 'Note',
};
