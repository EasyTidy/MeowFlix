import 'dart:io';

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
    final executable = Platform.resolvedExecutable;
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
