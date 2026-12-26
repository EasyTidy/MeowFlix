import 'dart:convert';
import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:meowflix_ui/core/player/player_window.dart';

String _shellPath(String dir) {
  if (Platform.isWindows) return '$dir${Platform.pathSeparator}meowflix_ui.exe';
  if (Platform.isMacOS) {
    return '$dir${Platform.pathSeparator}meowflix_ui.app'
        '${Platform.pathSeparator}Contents${Platform.pathSeparator}MacOS'
        '${Platform.pathSeparator}meowflix_ui';
  }
  return '$dir${Platform.pathSeparator}meowflix_ui';
}

void main() {
  test('player window uses the daemon current shell directory', () {
    final root = Directory.systemTemp.createTempSync('mf-player-');
    addTearDown(() => root.deleteSync(recursive: true));
    final config = File('${root.path}${Platform.pathSeparator}meowflix.yaml')
      ..writeAsStringSync('');
    File('${root.path}${Platform.pathSeparator}.meowflix-instance.json')
        .writeAsStringSync(jsonEncode({
      'pid': 1,
      'url': 'http://127.0.0.1:18096/',
      'key': 'k',
      'config': config.path,
      'version': 'v2.0.0',
      'shell': 'auto',
      'exe': '${root.path}${Platform.pathSeparator}meowflix.exe',
    }));
    final uiDir =
        Directory('${root.path}${Platform.pathSeparator}ui-v2.0.0')
          ..createSync();
    final shell = File(_shellPath(uiDir.path))
      ..createSync(recursive: true);
    if (Platform.isWindows) {
      final data = Directory('${uiDir.path}${Platform.pathSeparator}data')
        ..createSync();
      File('${data.path}${Platform.pathSeparator}app.so').writeAsStringSync('aot');
    }

    expect(
      resolvePlayerExecutable(config.path, resolvedExecutable: 'old-ui.exe'),
      shell.path,
    );

    if (Platform.isWindows) {
      File('${uiDir.path}${Platform.pathSeparator}data'
              '${Platform.pathSeparator}app.so')
          .deleteSync();
      expect(
        resolvePlayerExecutable(config.path, resolvedExecutable: 'old-ui.exe'),
        'old-ui.exe',
      );
    }
  });
}
