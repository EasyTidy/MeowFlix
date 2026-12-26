import 'dart:io';

import '../../bootstrap/instance_record.dart';

/// Resolves the executable to use for a player window. Prefer the daemon's
/// current `ui-<version>/` shell next to its executable over this process's own
/// path: after an in-place update the already-running shell may live in an old
/// directory (which cleanup may have partially removed), so spawning from
/// [Platform.resolvedExecutable] can fail before Flutter loads app.so.
String resolvePlayerExecutable(
  String configPath, {
  String? resolvedExecutable,
  String? pathSeparator,
}) {
  final fallback = resolvedExecutable ?? Platform.resolvedExecutable;
  final sep = pathSeparator ?? Platform.pathSeparator;
  final record = InstanceRecord.read(configPath);
  if (record == null ||
      record.version.isEmpty ||
      record.exe.isEmpty ||
      record.shell == 'web') {
    return fallback;
  }
  final root = File(record.exe).parent.path;
  final dirName = 'ui-${record.version}';
  final candidates = <String>[
    if (Platform.isWindows) '$root$sep$dirName${sep}meowflix_ui.exe',
    if (Platform.isMacOS) ...[
      '$root$sep$dirName${sep}meowflix_ui.app${sep}Contents${sep}MacOS${sep}meowflix_ui',
      '$root$sep$dirName${sep}meowflix_ui',
    ],
    if (!Platform.isWindows && !Platform.isMacOS)
      '$root$sep$dirName${sep}meowflix_ui',
  ];
  for (final candidate in candidates) {
    if (!File(candidate).existsSync()) continue;
    if (Platform.isWindows && !_windowsShellComplete(candidate, sep)) continue;
    return candidate;
  }
  return fallback;
}

/// A Windows release shell needs data/app.so (AOT); a half-deleted old
/// directory can still contain meowflix_ui.exe while failing to start.
bool _windowsShellComplete(String executable, String sep) {
  final dir = File(executable).parent.path;
  return File('$dir${sep}data${sep}app.so').existsSync();
}

/// Launches a dedicated player process/window for the daemon-owned [sessionId].
///
/// The main shell stays open; the new process bootstraps against the same
/// daemon and opens `/player?session=<id>` in its own native window.
Future<bool> openPlayerWindow({
  required String configPath,
  required String sessionId,
  bool dev = false,
}) async {
  try {
    final executable = resolvePlayerExecutable(configPath);
    final route = '/player?session=${Uri.encodeQueryComponent(sessionId)}';
    await Process.start(
      executable,
      [
        '--config',
        configPath,
        '--route',
        route,
        if (dev) '--dev',
      ],
      mode: ProcessStartMode.detached,
      workingDirectory: File(executable).parent.path,
    );
    return true;
  } on Object {
    return false;
  }
}
