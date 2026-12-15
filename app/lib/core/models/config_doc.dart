/// The document returned by `GET /api/config`: the file's sections plus the
/// hash a save must echo (a stale hash is rejected with 409).
class ConfigDocument {
  const ConfigDocument({
    this.config = const {},
    this.exists = false,
    this.parseError,
    this.revision = '',
  });

  final Map<String, dynamic> config;
  final bool exists;
  final String? parseError;
  final String revision;

  factory ConfigDocument.fromJson(Map<String, dynamic> json) {
    final raw = json['config'];
    return ConfigDocument(
      config: raw is Map ? raw.cast<String, dynamic>() : const {},
      exists: json['exists'] as bool? ?? false,
      parseError: json['parse_error'] as String?,
      revision: json['revision'] as String? ?? '',
    );
  }

  Map<String, dynamic> section(String name) {
    final raw = config[name];
    return raw is Map ? raw.cast<String, dynamic>() : const {};
  }
}
