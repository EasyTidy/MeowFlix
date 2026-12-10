import 'package:material_ui/material_ui.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/brand.dart';
import '../../core/providers.dart';
import '../../core/theme/tokens.dart';

/// The window title strip. On Windows the app draws it (and the window
/// buttons); on macOS the traffic lights sit in the inset and the buttons are
/// hidden; on Linux the system title bar is used and this strip is hidden.
///
/// [overStage] makes the strip transparent so the page's artwork shows through
/// the top bar (the shell draws the scrim gradient for the whole strip).
/// [frosted] keeps the bar translucent on top of the shell's backdrop blur.
class TitleBar extends ConsumerWidget {
  const TitleBar({super.key, this.overStage = false, this.frosted = false});

  static const height = 34.0;
  final bool overStage;
  final bool frosted;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final shell = ref.watch(windowShellProvider);
    final tokens = context.tokens;
    final status = ref.watch(statusProvider);
    final mica = ref.watch(micaEnabledProvider);
    final headerMuted =
        overStage ? tokens.stageInk2 : tokens.headerMuted;

    if (!shell.drawsOwnControls && shell.titleBarInsets == EdgeInsets.zero) {
      // Linux: the system title bar already says "MeowFlix".
      return const SizedBox.shrink();
    }

    final row = Row(
      children: [
        Padding(
          padding: const EdgeInsets.symmetric(horizontal: 12),
          child: Row(
            children: [
              BrandLogo(size: 16, style: status?.icon ?? 'classic'),
              const SizedBox(width: 8),
              Text(
                'MeowFlix',
                style: TextStyle(
                  color: headerMuted,
                  fontSize: 12,
                  fontWeight: FontWeight.w600,
                ),
              ),
              if (status != null) ...[
                const SizedBox(width: 8),
                Text(
                  status.version,
                  style: TextStyle(color: headerMuted, fontSize: 11),
                ),
              ],
            ],
          ),
        ),
        const Spacer(),
        if (shell.drawsOwnControls) WindowButtons(overStage: overStage),
      ],
    );

    return Container(
      height: height,
      color: overStage
          ? Colors.transparent
          : (mica || frosted
              ? tokens.headerBg.withValues(alpha: 0.72)
              : tokens.headerBg),
      child: shell.dragArea(child: row),
    );
  }
}

/// Minimise / maximise / close, drawn at the right edge of the title strip or
/// of the top bar (which is the title strip on Windows).
class WindowButtons extends ConsumerWidget {
  const WindowButtons({
    super.key,
    required this.overStage,
    this.height = TitleBar.height,
  });

  /// Width of the three buttons; the top bar reserves this much so its own
  /// tool icons never sit underneath them.
  static const width = 3 * 46.0;

  final bool overStage;
  final double height;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final shell = ref.watch(windowShellProvider);
    final tokens = context.tokens;
    final color = overStage ? tokens.stageInk : tokens.headerMuted;
    final hover = overStage ? tokens.stageChip : tokens.chipHover;
    return Row(
      children: [
        _Button(
          icon: Icons.remove,
          onTap: shell.minimize,
          color: color,
          hover: hover,
          height: height,
        ),
        _Button(
          icon: Icons.crop_square,
          onTap: shell.toggleMaximize,
          color: color,
          hover: hover,
          height: height,
        ),
        _Button(
          icon: Icons.close,
          onTap: shell.close,
          color: color,
          hover: hover,
          height: height,
          isClose: true,
        ),
      ],
    );
  }
}

class _Button extends StatefulWidget {
  const _Button({
    required this.icon,
    required this.onTap,
    required this.color,
    required this.hover,
    required this.height,
    this.isClose = false,
  });

  final IconData icon;
  final Future<void> Function() onTap;
  final Color color;
  final Color hover;
  final double height;
  final bool isClose;

  @override
  State<_Button> createState() => _ButtonState();
}

class _ButtonState extends State<_Button> {
  bool _hover = false;

  @override
  Widget build(BuildContext context) {
    final tokens = context.tokens;
    final bg = _hover
        ? (widget.isClose ? tokens.err : widget.hover)
        : Colors.transparent;
    return MouseRegion(
      cursor: SystemMouseCursors.click,
      onEnter: (_) => setState(() => _hover = true),
      onExit: (_) => setState(() => _hover = false),
      child: GestureDetector(
        onTap: () => widget.onTap(),
        child: Container(
          width: 46,
          height: widget.height,
          color: bg,
          child: Icon(
            widget.icon,
            size: 15,
            color: _hover && widget.isClose ? tokens.accentInk : widget.color,
          ),
        ),
      ),
    );
  }
}
