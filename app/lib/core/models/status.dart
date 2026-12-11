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
    this.connected = false,
    this.raw = const {},
  });

  /// Interface contract level. The shell refuses to run against a different
  /// value: the UI directory and the daemon are always shipped together.
  final int apiLevel;
  final String version;

  /// starting | running | retrying | config_error | stopped
  final String state;
  final String language; // auto | zh | en
  final String theme; // auto | light | dark
  final String nav; // top | side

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
  final bool connected;
  final Map<String, dynamic> raw;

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
      connected: json['connected'] as bool? ?? false,
      raw: json,
    );
  }
}
