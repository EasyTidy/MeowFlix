import 'package:material_ui/material_ui.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';

import '../../core/providers.dart';
import '../../core/theme/tokens.dart';
import 'nav_items.dart';

/// Horizontal navigation bar (`ui.nav: top`, the default).
class TopNav extends ConsumerWidget {
  const TopNav({super.key, required this.items, required this.location});

  final List<NavItem> items;
  final String location;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final tokens = context.tokens;
    final i18n = ref.watch(i18nProvider);
    return Container(
      height: 52,
      color: tokens.headerBg,
      padding: const EdgeInsets.symmetric(horizontal: 16),
      child: Row(
        children: [
          for (final item in items) ...[
            _NavButton(
              label: i18n.t(item.labelKey),
              icon: item.icon,
              active: item.isActive(location),
              onTap: () => context.go(item.path),
            ),
            const SizedBox(width: 4),
          ],
          const Spacer(),
          const _SourceBadge(),
        ],
      ),
    );
  }
}

class _NavButton extends StatefulWidget {
  const _NavButton({
    required this.label,
    required this.icon,
    required this.active,
    required this.onTap,
  });

  final String label;
  final IconData icon;
  final bool active;
  final VoidCallback onTap;

  @override
  State<_NavButton> createState() => _NavButtonState();
}

class _NavButtonState extends State<_NavButton> {
  bool _hover = false;

  @override
  Widget build(BuildContext context) {
    final tokens = context.tokens;
    final color = widget.active ? tokens.headerText : tokens.headerMuted;
    return MouseRegion(
      cursor: SystemMouseCursors.click,
      onEnter: (_) => setState(() => _hover = true),
      onExit: (_) => setState(() => _hover = false),
      child: GestureDetector(
        onTap: widget.onTap,
        child: Container(
          padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 8),
          decoration: BoxDecoration(
            color: widget.active
                ? tokens.chip
                : (_hover ? tokens.chipHover : Colors.transparent),
            borderRadius: BorderRadius.circular(8),
          ),
          child: Row(
            children: [
              Icon(widget.icon, size: 17, color: color),
              const SizedBox(width: 6),
              Text(
                widget.label,
                style: TextStyle(
                  color: color,
                  fontSize: 13,
                  fontWeight: widget.active ? FontWeight.w600 : FontWeight.w400,
                ),
              ),
            ],
          ),
        ),
      ),
    );
  }
}

/// Shows which library is active. Switching lives in the settings page until
/// the source picker lands.
class _SourceBadge extends ConsumerWidget {
  const _SourceBadge();

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final status = ref.watch(statusProvider);
    final i18n = ref.watch(i18nProvider);
    final tokens = context.tokens;
    final local = status?.local ?? false;
    final label =
        local ? i18n.t('shell.localLibrary') : i18n.t('shell.mediaServer');
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 5),
      decoration: BoxDecoration(
        color: tokens.chip,
        borderRadius: BorderRadius.circular(20),
      ),
      child: Text(label, style: TextStyle(color: tokens.headerMuted, fontSize: 12)),
    );
  }
}
