import 'dart:io';
import 'dart:ui' show Color;

import 'package:flutter_acrylic/flutter_acrylic.dart' as acrylic;

/// Optional Windows window material. Mica needs Windows 11 22H2 (build
/// 22621+); everywhere else the window stays solid paper. The effect is
/// applied after the handshake, so the connecting page can stay opaque.
class WindowBackdrop {
  WindowBackdrop._();

  static acrylic.WindowEffect? _effect;
  static bool? _dark;
  static Color? _color;
  static bool _busy = false;

  static bool get isSupported {
    if (!Platform.isWindows) return false;
    return supportsMicaVersion(Platform.operatingSystemVersion);
  }

  /// Parses the OS version string Flutter reports. Depending on the Windows
  /// locale it is either `Windows 10.0.22631` or
  /// `"Windows 11 专业版" 10.0 (Build 26300)`. The build number is what
  /// distinguishes Windows 11 22H2 from earlier releases.
  static bool supportsMicaVersion(String version) {
    final dotted = RegExp(r'\d+\.\d+\.(\d+)').firstMatch(version);
    final build = dotted != null
        ? int.tryParse(dotted.group(1) ?? '')
        : int.tryParse(
            RegExp(
                  r'\(Build\s+(\d+)\)',
                  caseSensitive: false,
                ).firstMatch(version)?.group(1) ??
                '',
          );
    return build != null && build >= 22621;
  }

  /// Hook for the platform channel; call once in main before runApp.
  static Future<void> initialize() async {
    if (!Platform.isWindows) return;
    try {
      await acrylic.Window.initialize();
    } on Object {
      // A missing plugin registration must not stop the app from starting.
    }
  }

  /// Applies (or removes) Mica. Falls back to a solid window whenever the
  /// operating system cannot show it.
  static Future<void> apply({
    required bool mica,
    required bool dark,
    required Color color,
  }) async {
    if (!Platform.isWindows || _busy) return;
    final effect = mica && isSupported
        ? acrylic.WindowEffect.mica
        : acrylic.WindowEffect.solid;
    if (_effect == effect && _dark == dark && _color == color) return;
    _busy = true;
    try {
      await acrylic.Window.setEffect(effect: effect, dark: dark, color: color);
      _color = color;
      _effect = effect;
      _dark = dark;
    } on Object {
      // Older Windows builds keep the default window background.
    } finally {
      _busy = false;
    }
  }
}
