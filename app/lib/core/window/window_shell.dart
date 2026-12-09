import 'package:material_ui/material_ui.dart';

/// The window frame, behind one interface so pages never see platform code.
///
/// Windows draws its own title area (no system frame); macOS keeps the traffic
/// lights and only needs insets; Linux keeps the system title bar.
abstract class WindowShell {
  /// Whether the app must draw minimize / maximize / close itself.
  bool get drawsOwnControls;

  /// Space to leave at the top for system window controls.
  EdgeInsets get titleBarInsets;

  /// Wraps [child] in a region that drags the window.
  Widget dragArea({required Widget child});

  Future<void> minimize();
  Future<void> toggleMaximize();
  Future<void> close();

  /// Fires when the maximized state changes.
  Stream<bool> get maximized;

  /// Shows the window once the first frame is ready.
  Future<void> show();
}
