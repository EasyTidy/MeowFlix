import 'dart:async';
import 'dart:io';

import 'package:material_ui/material_ui.dart';
import 'package:window_manager/legacy.dart' as legacy;
import 'package:window_manager/window_manager.dart';

import 'window_shell.dart';

/// The window_manager backed implementation. Windows draws its own controls;
/// macOS and Linux keep the system frame.
class WindowManagerShell implements WindowShell {
  WindowManagerShell._(this._window);

  static WindowManagerShell? _instance;
  final _maximized = StreamController<bool>.broadcast();
  ListenerId? _closeListener;
  Future<void> Function()? _beforeClose;

  /// Null when the native window is not available yet (nativeapi returns null
  /// rather than throwing); every action then becomes a no-op.
  final Window? _window;

  /// Prepares the window; call once from main() before runApp.
  ///
  /// The window is hidden here and revealed by [show] after Flutter paints its
  /// first frame, so the user never sees an empty native window (the runner
  /// creates it visible).
  static Future<WindowManagerShell> initialize({
    String title = 'MeowFlix',
    bool dev = false,
    bool playerWindow = false,
  }) async {
    final isWindows = Platform.isWindows;
    if (dev) title = 'MeowFlix Dev';
    if (playerWindow) {
      title = dev ? 'MeowFlix Dev - Player' : 'MeowFlix Player';
    }
    final window = WindowManager.instance.getCurrent();
    if (window != null) {
      window.title = title;
      if (playerWindow) {
        window.setSize(const Size(1280, 720).toNative(), false);
        window.minimumSize = const Size(640, 360).toNative();
        window.center();
        window.backgroundColor = Colors.black.toNative();
        // Windows draws its own caption buttons; other platforms keep the
        // native frame/traffic lights.
        window.titleBarStyle =
            isWindows ? TitleBarStyle.hidden : TitleBarStyle.normal;
      } else {
        window.setSize(const Size(1280, 800).toNative(), false);
        window.minimumSize = const Size(960, 600).toNative();
        window.center();
        window.backgroundColor = Colors.transparent.toNative();
        window.titleBarStyle =
            isWindows ? TitleBarStyle.hidden : TitleBarStyle.normal;
      }
      window.hide();
    }
    // Windows resolves this path under data/flutter_assets; the dev asset is
    // bundled next to the logos. Other platforms keep the exe icon.
    if (dev && isWindows) {
      try {
        // ignore: deprecated_member_use
        await legacy.WindowManager.instance.setIcon('assets/icons/dev.ico');
      } catch (_) {
        // The window icon is cosmetic; never fail startup over it.
      }
    }
    final shell = WindowManagerShell._(window);
    _instance = shell;
    return shell;
  }

  static WindowManagerShell get instance =>
      _instance ?? (throw StateError('WindowManagerShell.initialize not called'));

  /// Null before [initialize] (or in widget tests without a native window).
  static WindowManagerShell? get maybeInstance => _instance;

  @override
  bool get drawsOwnControls => Platform.isWindows;

  @override
  EdgeInsets get titleBarInsets {
    if (Platform.isMacOS) return const EdgeInsets.only(left: 78);
    return EdgeInsets.zero;
  }

  @override
  Widget dragArea({required Widget child}) => DragToMoveArea(child: child);

  @override
  Future<void> minimize() async => _window?.minimize();

  @override
  Future<void> toggleMaximize() async {
    final window = _window;
    if (window == null) return;
    if (window.isMaximized) {
      window.unmaximize();
    } else {
      window.maximize();
    }
    _maximized.add(window.isMaximized);
  }

  /// Registers a handler that runs once before the window closes (e.g. the
  /// built-in player settling its daemon session on Alt+F4). Pass null to
  /// clear it.
  void setBeforeClose(Future<void> Function()? handler) {
    _beforeClose = handler;
    if (handler != null && _closeListener == null) {
      _closeListener = _window?.addListener(_onWindowEvent);
    }
  }

  Future<void> _onWindowEvent(WindowEvent event) async {
    if (event is! WindowCloseRequestedEvent) return;
    final handler = _beforeClose;
    if (handler == null) return;
    event.request.cancel();
    _beforeClose = null;
    try {
      await handler();
    } finally {
      _window?.close();
    }
  }

  @override
  Future<void> close() async => _window?.close();

  @override
  Stream<bool> get maximized => _maximized.stream;

  @override
  Future<void> show() async {
    final window = _window;
    if (window == null) return;
    window.show();
    window.focus();
  }
}
