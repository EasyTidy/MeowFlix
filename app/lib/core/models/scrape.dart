/// Scraper state from `GET /api/scrape/status` and the `scrape` event.
class ScrapeStatus {
  const ScrapeStatus({
    this.roots = const [],
    this.counts = const {},
    this.running = false,
    this.phase = '',
    this.total = 0,
    this.done = 0,
    this.matched = 0,
    this.failed = 0,
    this.current = '',
    this.error = '',
    this.tmdb = false,
    this.db = '',
    this.adultUnscraped = 0,
    this.dirs = 0,
    this.emptyDirs = 0,
    this.identifyRunning = false,
    this.identifyCurrent = '',
    this.identifyDone = 0,
    this.identifyTotal = 0,
    this.repairRunning = false,
    this.repairCurrent = '',
    this.repairDone = 0,
    this.repairTotal = 0,
    this.repairFixed = 0,
    this.artwork = const ArtworkStatus(),
  });

  final List<String> roots;
  final Map<String, int> counts;
  final bool running;
  final String phase;
  final int total;
  final int done;
  final int matched;
  final int failed;
  final String current;
  final String error;
  final bool tmdb;
  final String db;
  final int adultUnscraped;
  final int dirs;
  final int emptyDirs;

  final bool identifyRunning;
  final String identifyCurrent;
  final int identifyDone;
  final int identifyTotal;
  final bool repairRunning;
  final String repairCurrent;
  final int repairDone;
  final int repairTotal;
  final int repairFixed;

  final ArtworkStatus artwork;

  bool get active => running || identifyRunning || repairRunning || artwork.running;
  double get progress => total > 0 ? (done / total).clamp(0.0, 1.0) : 0.0;

  int count(String kind) => counts[kind] ?? 0;

  factory ScrapeStatus.fromJson(Map<String, dynamic> json) {
    final rawCounts = json['counts'];
    final counts = <String, int>{};
    if (rawCounts is Map) {
      rawCounts.forEach((key, value) {
        if (value is num) counts['$key'] = value.toInt();
      });
    }
    int intOf(String key) => (json[key] as num?)?.toInt() ?? 0;
    String strOf(String key) => json[key] as String? ?? '';
    bool boolOf(String key) => json[key] as bool? ?? false;
    final rawRoots = json['roots'];
    return ScrapeStatus(
      roots: rawRoots is List
          ? rawRoots.whereType<String>().toList()
          : const [],
      counts: counts,
      running: boolOf('running'),
      phase: strOf('phase'),
      total: intOf('total'),
      done: intOf('done'),
      matched: intOf('matched'),
      failed: intOf('failed'),
      current: strOf('current'),
      error: strOf('error'),
      tmdb: boolOf('tmdb'),
      db: strOf('db'),
      adultUnscraped: intOf('adult_unscraped'),
      dirs: intOf('dirs'),
      emptyDirs: intOf('empty_dirs'),
      identifyRunning: boolOf('identify_running'),
      identifyCurrent: strOf('identify_current'),
      identifyDone: intOf('identify_done'),
      identifyTotal: intOf('identify_total'),
      repairRunning: boolOf('repair_running'),
      repairCurrent: strOf('repair_current'),
      repairDone: intOf('repair_done'),
      repairTotal: intOf('repair_total'),
      repairFixed: intOf('repair_fixed'),
      artwork: ArtworkStatus.fromJson(json['artwork']),
    );
  }
}

/// Progress of the independent missing-artwork pass.
class ArtworkStatus {
  const ArtworkStatus({
    this.running = false,
    this.total = 0,
    this.done = 0,
    this.updated = 0,
    this.failed = 0,
    this.unavailable = 0,
    this.finished = 0,
    this.error = '',
  });

  final bool running;
  final int total;
  final int done;
  final int updated;
  final int failed;
  final int unavailable;
  final int finished;
  final String error;

  double get progress => total > 0 ? (done / total).clamp(0.0, 1.0) : 0.0;

  factory ArtworkStatus.fromJson(Object? data) {
    if (data is! Map) return const ArtworkStatus();
    int read(String key) => (data[key] as num?)?.toInt() ?? 0;
    return ArtworkStatus(
      running: data['running'] == true,
      total: read('total'),
      done: read('done'),
      updated: read('updated'),
      failed: read('failed'),
      unavailable: read('unavailable'),
      finished: read('finished'),
      error: data['error'] as String? ?? '',
    );
  }
}

/// Library/scraper settings stored in SQLite (`GET /api/library/settings`).
class ScrapeSettings {
  const ScrapeSettings({
    this.keySet = false,
    this.builtinProxy = false,
    this.tmdbApi = '',
    this.tmdbImage = '',
    this.tmdbLanguage = '',
    this.proxyMode = 'system',
    this.proxyUrl = '',
    this.reuseNfo = true,
    this.writeNfo = false,
    this.downloadImages = false,
    this.watchEnabled = false,
  });

  final bool keySet;
  final bool builtinProxy;
  final String tmdbApi;
  final String tmdbImage;
  final String tmdbLanguage;
  final String proxyMode;
  final String proxyUrl;
  final bool reuseNfo;
  final bool writeNfo;
  final bool downloadImages;
  final bool watchEnabled;

  factory ScrapeSettings.fromJson(Map<String, dynamic> json) => ScrapeSettings(
    keySet: json['key_set'] as bool? ?? false,
    builtinProxy: json['builtin_proxy'] as bool? ?? false,
    tmdbApi: json['tmdb_api'] as String? ?? '',
    tmdbImage: json['tmdb_image'] as String? ?? '',
    tmdbLanguage: json['tmdb_language'] as String? ?? '',
    proxyMode: json['proxy_mode'] as String? ?? 'system',
    proxyUrl: json['proxy_url'] as String? ?? '',
    reuseNfo: json['reuse_nfo'] as bool? ?? true,
    writeNfo: json['write_nfo'] as bool? ?? false,
    downloadImages: json['download_images'] as bool? ?? false,
    watchEnabled: json['watch_enabled'] as bool? ?? false,
  );

  Map<String, dynamic> toJson({String tmdbKey = ''}) => {
    if (tmdbKey.isNotEmpty) 'tmdb_key': tmdbKey,
    'tmdb_api': tmdbApi,
    'tmdb_image': tmdbImage,
    'tmdb_language': tmdbLanguage,
    'proxy_mode': proxyMode,
    'proxy_url': proxyUrl,
    'reuse_nfo': reuseNfo,
    'write_nfo': writeNfo,
    'download_images': downloadImages,
    'watch_enabled': watchEnabled,
  };
}

/// One movie/series that still needs a manual TMDB match
/// (`GET /api/scrape/items?state=unmatched|failed`).
class UnmatchedItem {
  const UnmatchedItem({
    required this.id,
    required this.title,
    this.year,
    this.poster,
    this.state = 'unmatched',
    this.kind = '',
  });

  final int id;
  final String title;
  final int? year;
  final String? poster; // image proxy URL
  final String state;
  final String kind;

  factory UnmatchedItem.fromJson(Map<String, dynamic> json) => UnmatchedItem(
    id: (json['id'] as num?)?.toInt() ?? 0,
    title: json['name'] as String? ?? json['title'] as String? ?? '',
    year: (json['year'] as num?)?.toInt(),
    poster: json['primary_url'] as String?,
    state: json['match_state'] as String? ?? 'unmatched',
    kind: json['type'] as String? ?? '',
  );
}

/// One TMDB search result for the manual match dialog.
class ScrapeHit {
  const ScrapeHit({
    required this.id,
    required this.title,
    this.year = 0,
    this.overview = '',
    this.poster,
  });

  final int id;
  final String title;
  final int year;
  final String overview;
  final String? poster;

  factory ScrapeHit.fromJson(Map<String, dynamic> json) => ScrapeHit(
    id: (json['id'] as num?)?.toInt() ?? 0,
    title: json['title'] as String? ?? '',
    year: (json['year'] as num?)?.toInt() ?? 0,
    overview: json['overview'] as String? ?? '',
    poster: json['poster'] as String?,
  );
}

/// One folder indexed by the scraper (`GET /api/libraries`).
class LibraryFolder {
  const LibraryFolder({
    required this.id,
    required this.name,
    required this.root,
    required this.kind,
    required this.enabled,
    this.sourceId = 0,
  });

  final int id;
  final String name;
  final String root;
  final String kind; // auto | movies | tv
  final bool enabled;
  final int sourceId;

  factory LibraryFolder.fromJson(Map<String, dynamic> json) => LibraryFolder(
    id: (json['id'] as num?)?.toInt() ?? 0,
    name: json['name'] as String? ?? '',
    root: json['root'] as String? ?? '',
    kind: json['kind'] as String? ?? 'auto',
    enabled: json['enabled'] as bool? ?? true,
    sourceId: (json['source_id'] as num?)?.toInt() ?? 0,
  );
}
