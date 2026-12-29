/// Strips the build-date fourth segment from a release version.
///
/// Releases are tagged `v1.7.0.20261213` so rebuilding the same three-part
/// version still gets its own shell directory. The UI shows the three-part
/// form and displays the build date separately (Settings → About).
String shortVersion(String version) {
  final match = RegExp(r'^((?:v)?\d+\.\d+\.\d+)\.\d{8}$').firstMatch(version);
  return match?.group(1) ?? version;
}

/// One side-rail entry: a path and whether the daemon wants it shown. Home
/// and Settings are never listed (they are pinned to the ends) and the search
/// entry follows [DaemonStatus.navSearch].
class NavEntry {
  const NavEntry({required this.path, required this.on});

  final String path;
  final bool on;
}

/// The rail's entry order when the status does not carry one (an older
/// daemon). Matches config.DefaultNavItems.
const defaultNavEntries = <NavEntry>[
  NavEntry(path: '/recent', on: true),
  NavEntry(path: '/movies', on: true),
  NavEntry(path: '/tv', on: true),
  NavEntry(path: '/collections', on: true),
  NavEntry(path: '/playlists', on: true),
];

/// Daemon state as reported by `GET /api/status` and the `status` event.
///
/// Only the fields the shell needs today are typed; the rest of the payload is
/// kept in [raw] so pages can read them without a model change.
class DaemonStatus {
  const DaemonStatus({
    required this.apiLevel,
    required this.version,
    required this.state,
    required this.language,
    required this.theme,
    required this.nav,
    this.navStart = 'expanded',
    this.navSearch = true,
    this.navItems = const [],
    this.navGenres = const [],
    this.topFade = true,
    this.ambient = 'follow',
    this.icon = 'classic',
    this.backdrop = '',
    this.font = '',
    this.imageCache = true,
    this.imageCacheDays = 30,
    this.error,
    this.notes = const [],
    this.playing = false,
    this.local = false,
    this.localItems = 0,
    this.connected = false,
    this.playerDefault = '',
    this.raw = const {},
  });

  /// Interface contract level. The shell refuses to run against a different
  /// value: the UI directory and the daemon are always shipped together.
  final int apiLevel;
  final String version;

  /// [version] without the build-date segment: `v1.7.0.20261213` → `v1.7.0`.
  /// The build date is shown separately (see [raw] `build_date`).
  String get displayVersion => shortVersion(version);

  /// starting | running | retrying | config_error | stopped
  final String state;
  final String language; // auto | zh | en
  final String theme; // auto | light | dark
  final String nav; // top | side

  /// nav.start: the side rail's state at launch (expanded | collapsed).
  final String navStart;

  /// nav.search: the rail keeps its search field. When off, the search entry
  /// returns to the item list.
  final bool navSearch;

  /// nav.items: the rail's entries in order, with the defaults applied.
  final List<NavEntry> navItems;

  /// nav.genres: genre shortcuts shown under the rail's type section.
  final List<String> navGenres;

  /// The rail's entry order to render: the daemon's list, or the default when
  /// an older daemon sends none.
  List<NavEntry> get railEntries =>
      navItems.isEmpty ? defaultNavEntries : navItems;

  /// library.top_fade: the top bar melts into the artwork.
  final bool topFade;

  /// library.ambient: follow (artwork's dominant colour) | theme.
  final String ambient;
  final String icon; // logo style: classic | line | night | screen
  final String backdrop; // off | mica
  final String font; // ui.font: "" (bundled Source Han Sans) | system family

  /// ui.image_cache: keep artwork in the on-disk cache between launches.
  final bool imageCache;

  /// ui.image_cache_days: how long an on-disk image entry stays valid.
  final int imageCacheDays;
  final String? error;
  final List<String> notes;
  final bool playing;
  final bool local;
  final int localItems;
  final bool connected;

  /// players.default: builtin | mpv | vlc | ...
  final String playerDefault;
  final Map<String, dynamic> raw;

  CastStatus? get cast {
    final value = raw['cast'];
    return value is Map<String, dynamic> ? CastStatus.fromJson(value) : null;
  }

  bool get isRunning => state == 'running';

  /// `server.enabled`: the optional media-server integration is on. When the
  /// status does not say (older daemon, first frame) the switch stays visible.
  bool get mediaServerEnabled {
    final emby = raw['emby'];
    if (emby is Map) return emby['enabled'] != false;
    return true;
  }

  factory DaemonStatus.fromJson(Map<String, dynamic> json) {
    return DaemonStatus(
      apiLevel: (json['api_level'] as num?)?.toInt() ?? 0,
      version: json['version'] as String? ?? '',
      state: json['state'] as String? ?? 'starting',
      language: json['language'] as String? ?? 'auto',
      theme: json['theme'] as String? ?? 'auto',
      nav: json['nav'] as String? ?? 'top',
      navStart: json['nav_start'] as String? ?? 'expanded',
      navSearch: json['nav_search'] as bool? ?? true,
      navItems: _navItems(json['nav_items']),
      navGenres: (json['nav_genres'] as List?)?.whereType<String>().toList() ??
          const [],
      topFade: json['top_fade'] as bool? ?? true,
      ambient: json['ambient'] as String? ?? 'follow',
      icon: json['icon'] as String? ?? 'classic',
      backdrop: json['backdrop'] as String? ?? '',
      font: json['font'] as String? ?? '',
      imageCache: json['image_cache'] as bool? ?? true,
      imageCacheDays: (json['image_cache_days'] as num?)?.toInt() ?? 30,
      error: json['error'] as String?,
      notes: (json['notes'] as List?)?.cast<String>() ?? const [],
      playing: json['playing'] as bool? ?? false,
      local: json['local'] as bool? ?? false,
      localItems: (json['local_items'] as num?)?.toInt() ?? 0,
      connected: json['connected'] as bool? ?? false,
      playerDefault: json['player_default'] as String? ?? '',
      raw: json,
    );
  }

  static List<NavEntry> _navItems(Object? raw) {
    if (raw is! List) return const [];
    return [
      for (final e in raw.whereType<Map<String, dynamic>>())
        if ((e['path'] as String? ?? '').isNotEmpty)
          NavEntry(path: e['path'] as String, on: e['on'] != false),
    ];
  }
}

/// Remote-only status. Unlike now_playing this excludes UI and local starts.
class CastStatus {
  CastStatus.fromJson(Map<String, dynamic> json)
      : session = (json['session_id'] as num?)?.toInt() ?? 0,
        attempt = (json['attempt_seq'] as num?)?.toInt() ?? 0,
        ready = json['ready'] == true,
        available = json['player_available'] == true,
        player = json['player'] as String? ?? '',
        device = json['device_name'] as String? ?? '',
        result = json['result'] as String? ?? '',
        actualPlayer = json['actual_player'] as String? ?? '',
        error = json['error_code'] as String? ?? '';

  final int session, attempt;
  final bool ready, available;
  final String player, device, result, actualPlayer, error;
}
