import 'dart:async';
import 'dart:io';

import 'package:material_ui/material_ui.dart';
import 'package:window_manager/window_manager.dart';

import 'window_shell.dart';

/// The window_manager backed implementation. Windows draws its own controls;
/// macOS and Linux keep the system frame.
class WindowManagerShell implements WindowShell {
  WindowManagerShell._();

  static WindowManagerShell? _instance;
  final _maximized = StreamController<bool>.broadcast();

  /// Prepares the window; call once from main() before runApp.
  static Future<WindowManagerShell> initialize({String title = 'MeowFlix'}) async {
    await windowManager.ensureInitialized();
    final isWindows = Platform.isWindows;
    await windowManager.waitUntilReadyToShow(
      WindowOptions(
        size: const Size(1280, 800),
        minimumSize: const Size(960, 600),
        center: true,
        title: title,
        backgroundColor: Colors.transparent,
        skipTaskbar: false,
        titleBarStyle: isWindows ? TitleBarStyle.hidden : TitleBarStyle.normal,
      ),
      () async {
        await windowManager.show();
        await windowManager.focus();
      },
    );
    final shell = WindowManagerShell._();
    _instance = shell;
    return shell;
  }

  static WindowManagerShell get instance =>
      _instance ?? (throw StateError('WindowManagerShell.initialize not called'));

  @override
  bool get drawsOwnControls => Platform.isWindows;

  @override
  EdgeInsets get titleBarInsets {
    if (Platform.isMacOS) return const EdgeInsets.only(left: 78);
    return EdgeInsets.zero;
  }

  @override
  Widget dragArea({required Widget child}) =>
      DragToMoveArea(child: child);

  @override
  Future<void> minimize() => windowManager.minimize();

  @override
  Future<void> toggleMaximize() async {
    if (await windowManager.isMaximized()) {
      await windowManager.unmaximize();
    } else {
      await windowManager.maximize();
    }
    _maximized.add(await windowManager.isMaximized());
  }

  @override
  Future<void> close() => windowManager.close();

  @override
  Stream<bool> get maximized => _maximized.stream;

  @override
  Future<void> show() async {
    await windowManager.show();
    await windowManager.focus();
  }
}
