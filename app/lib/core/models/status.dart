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
    required     this.nav,
    this.icon = 'classic',
    this.backdrop = '',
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
  final String icon; // logo style: classic | line | night | screen
  final String backdrop; // off | mica
  final String? error;
  final List<String> notes;
  final bool playing;
  final bool local;
  final bool connected;
  final Map<String, dynamic> raw;

  bool get isRunning => state == 'running';

  factory DaemonStatus.fromJson(Map<String, dynamic> json) {
    return DaemonStatus(
      apiLevel: (json['api_level'] as num?)?.toInt() ?? 0,
      version: json['version'] as String? ?? '',
      state: json['state'] as String? ?? 'starting',
      language: json['language'] as String? ?? 'auto',
      theme: json['theme'] as String? ?? 'auto',
      nav: json['nav'] as String? ?? 'top',
      icon: json['icon'] as String? ?? 'classic',
      backdrop: json['backdrop'] as String? ?? '',
      error: json['error'] as String?,
      notes: (json['notes'] as List?)?.cast<String>() ?? const [],
      playing: json['playing'] as bool? ?? false,
      local: json['local'] as bool? ?? false,
      connected: json['connected'] as bool? ?? false,
      raw: json,
    );
  }
}
