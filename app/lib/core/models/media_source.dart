import 'dart:convert';

/// One configured media source (schema v19). Secrets are never sent back by
/// the daemon, so editing keeps the stored password/token unless re-entered.
class StoredMediaSource {
  const StoredMediaSource({
    required this.id,
    required this.kind,
    required this.name,
    required this.configJson,
    required this.enabled,
    this.adult = false,
  });

  final int id;
  final String kind;
  final String name;
  final String configJson;
  final bool enabled;

  /// Items first discovered under this source inherit the adult flag. Off by
  /// default and only ever set by the user.
  final bool adult;

  Map<String, dynamic> get config {
    try {
      final decoded = jsonDecode(configJson);
      if (decoded is Map) return Map<String, dynamic>.from(decoded);
    } on Object {
      // Corrupt JSON behaves like an empty config.
    }
    return const {};
  }

  String get root => config['root'] as String? ?? '';
  String get url => config['url'] as String? ?? '';
  String get username => config['username'] as String? ?? '';
  bool get skipTlsVerify => config['skip_tls_verify'] as bool? ?? false;

  factory StoredMediaSource.fromJson(Map<String, dynamic> json) => StoredMediaSource(
        id: (json['id'] as num?)?.toInt() ?? 0,
        kind: json['kind'] as String? ?? '',
        name: json['name'] as String? ?? '',
        configJson: json['config_json'] as String? ?? '{}',
        enabled: json['enabled'] as bool? ?? false,
        adult: json['adult'] as bool? ?? false,
      );
}

class SourceEntry {
  const SourceEntry({
    required this.path,
    required this.name,
    required this.isDir,
    required this.size,
  });

  final String path;
  final String name;
  final bool isDir;
  final int size;

  factory SourceEntry.fromJson(Map<String, dynamic> json) => SourceEntry(
        path: json['path'] as String? ?? '/',
        name: json['name'] as String? ?? '',
        isDir: json['is_dir'] as bool? ?? false,
        size: (json['size'] as num?)?.toInt() ?? 0,
      );
}
