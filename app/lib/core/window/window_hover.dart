import 'dart:io';

import 'package:flutter/foundation.dart';
import 'package:flutter/services.dart';

/// Hover state of the maximize button, reported by the Windows runner.
///
/// The runner answers `WM_NCHITTEST` with `HTMAXBUTTON` over that button so
/// Windows 11 shows the snap layouts flyout. A non-client hit means Flutter
/// itself no longer receives mouse enter/exit for the button, so the runner
/// reports the transitions over a method channel instead.
class MaximizeButtonHover {
  MaximizeButtonHover._();

  /// Whether the pointer is over the maximize button.
  static final hovered = ValueNotifier<bool>(false);

  static bool _bound = false;

  /// Registers the handler for the runner's hover notifications. Call once
  /// from `main()`; a no-op off Windows and when called again.
  static void bind() {
    if (_bound || !Platform.isWindows) return;
    _bound = true;
    const channel = MethodChannel('meowflix/window');
    channel.setMethodCallHandler((call) async {
      if (call.method == 'maximizeHover') {
        hovered.value = call.arguments == true;
      }
      return null;
    });
  }
}
