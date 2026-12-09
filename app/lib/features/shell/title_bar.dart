import 'package:material_ui/material_ui.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/providers.dart';
import '../../core/theme/tokens.dart';

/// The window title strip. On Windows the app draws it (and the window
/// buttons); on macOS the traffic lights sit in the inset and the buttons are
/// hidden; on Linux the system title bar is used and this strip is hidden.
class TitleBar extends ConsumerWidget {
  const TitleBar({super.key});

  static const height = 34.0;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final shell = ref.watch(windowShellProvider);
    final tokens = context.tokens;
    final status = ref.watch(statusProvider);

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
              Container(
                width: 14,
                height: 14,
                decoration: const BoxDecoration(
                  gradient: MeowTokens.brandGradient,
                  shape: BoxShape.circle,
                ),
              ),
              const SizedBox(width: 8),
              Text(
                'MeowFlix',
                style: TextStyle(
                  color: tokens.headerMuted,
                  fontSize: 12,
                  fontWeight: FontWeight.w600,
                ),
              ),
              if (status != null) ...[
                const SizedBox(width: 8),
                Text(
                  status.version,
                  style: TextStyle(color: tokens.headerMuted, fontSize: 11),
                ),
              ],
            ],
          ),
        ),
        const Spacer(),
        if (shell.drawsOwnControls) const _WindowButtons(),
      ],
    );

    return Container(
      height: height,
      color: tokens.headerBg,
      child: shell.dragArea(child: row),
    );
  }
}

class _WindowButtons extends ConsumerWidget {
  const _WindowButtons();

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final shell = ref.watch(windowShellProvider);
    final tokens = context.tokens;
    return Row(
      children: [
        _Button(icon: Icons.remove, onTap: shell.minimize, color: tokens.headerMuted),
        _Button(icon: Icons.crop_square, onTap: shell.toggleMaximize, color: tokens.headerMuted),
        _Button(icon: Icons.close, onTap: shell.close, color: tokens.headerMuted, isClose: true),
      ],
    );
  }
}

class _Button extends StatefulWidget {
  const _Button({
    required this.icon,
    required this.onTap,
    required this.color,
    this.isClose = false,
  });

  final IconData icon;
  final Future<void> Function() onTap;
  final Color color;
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
        ? (widget.isClose ? tokens.err : tokens.chipHover)
        : Colors.transparent;
    return MouseRegion(
      cursor: SystemMouseCursors.click,
      onEnter: (_) => setState(() => _hover = true),
      onExit: (_) => setState(() => _hover = false),
      child: GestureDetector(
        onTap: () => widget.onTap(),
        child: Container(
          width: 46,
          height: TitleBar.height,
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
