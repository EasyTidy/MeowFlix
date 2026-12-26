import 'dart:convert';
import 'dart:io';

/// The daemon's record file, written next to the config as
/// `.meowflix-instance.json`. The shell reads it to find the loopback base URL
/// and the launch key; whoever can read it can read the config as well, so it
/// adds no trust boundary.
class InstanceRecord {
  const InstanceRecord({
    required this.pid,
    required this.url,
    required this.key,
    required this.config,
    this.uiError,
    this.version = '',
    this.shell = '',
    this.exe = '',
  });

  /// File name, in the config file's directory.
  static const fileName = '.meowflix-instance.json';

  final int pid;
  final String url;
  final String key;
  final String config;
  final String? uiError;

  /// Daemon build version and shell choice, used to locate the current
  /// versioned shell directory for player windows.
  final String version;
  final String shell;

  /// Daemon executable path, used to locate the `ui-<version>/` directory.
  final String exe;

  bool get hasEndpoint => url.isNotEmpty && key.isNotEmpty;

  /// Reads the record for [configPath]. Returns null when the file is missing
  /// or unreadable, which is the normal state while the daemon starts up.
  static InstanceRecord? read(String configPath) {
    final dir = File(configPath).parent.path;
    final file = File('$dir${Platform.pathSeparator}$fileName');
    try {
      if (!file.existsSync()) return null;
      final json = jsonDecode(file.readAsStringSync());
      if (json is! Map<String, dynamic>) return null;
      return InstanceRecord(
        pid: (json['pid'] as num?)?.toInt() ?? 0,
        url: json['url'] as String? ?? '',
        key: json['key'] as String? ?? '',
        config: json['config'] as String? ?? configPath,
        uiError: json['ui_error'] as String?,
        version: json['version'] as String? ?? '',
        shell: json['shell'] as String? ?? '',
        exe: json['exe'] as String? ?? '',
      );
    } on Object {
      return null;
    }
  }
}
