import 'package:material_ui/material_ui.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';

import '../../core/providers.dart';
import '../../core/theme/tokens.dart';
import 'nav_items.dart';

/// Vertical navigation rail (`ui.nav: side`).
class SideNav extends ConsumerWidget {
  const SideNav({super.key, required this.items, required this.location});

  final List<NavItem> items;
  final String location;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final tokens = context.tokens;
    final i18n = ref.watch(i18nProvider);
    final mica = ref.watch(micaEnabledProvider);
    return Container(
      width: 200,
      color: mica ? tokens.headerBg.withValues(alpha: 0.72) : tokens.headerBg,
      child: ListView(
        padding: const EdgeInsets.symmetric(vertical: 12, horizontal: 8),
        children: [
          for (final item in items)
            Padding(
              padding: const EdgeInsets.only(bottom: 2),
              child: _SideItem(
                label: i18n.t(item.labelKey),
                icon: item.icon,
                active: item.isActive(location),
                onTap: () => context.go(item.path),
              ),
            ),
        ],
      ),
    );
  }
}

class _SideItem extends StatelessWidget {
  const _SideItem({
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
  Widget build(BuildContext context) {
    final tokens = context.tokens;
    final color = active ? tokens.headerText : tokens.headerMuted;
    return InkWell(
      onTap: onTap,
      borderRadius: BorderRadius.circular(MeowTokens.radiusSm),
      hoverColor: tokens.chipHover,
      focusColor: tokens.focus.withValues(alpha: 0.18),
      child: Container(
        height: MeowTokens.controlH,
        padding: const EdgeInsets.symmetric(horizontal: MeowTokens.spaceSm),
        alignment: Alignment.centerLeft,
        decoration: BoxDecoration(
          color: active ? tokens.chip : null,
          borderRadius: BorderRadius.circular(MeowTokens.radiusSm),
        ),
        child: Row(
          children: [
            Icon(icon, size: 18, color: color),
            const SizedBox(width: 10),
            Text(
              label,
              style: TextStyle(
                color: color,
                fontSize: MeowTokens.textSm,
                fontWeight: active ? FontWeight.w600 : FontWeight.w500,
              ),
            ),
          ],
        ),
      ),
    );
  }
}
