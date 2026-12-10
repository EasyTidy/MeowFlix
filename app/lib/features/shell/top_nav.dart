import 'package:material_ui/material_ui.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';

import '../../core/providers.dart';
import '../../core/theme/lumen.dart';
import '../../core/theme/tokens.dart';
import '../../core/widgets/lumen.dart';
import 'nav_items.dart';

/// Horizontal navigation bar (`ui.nav: top`, the default). [overStage] makes
/// it transparent so the home/detail artwork shows behind it; [frosted] keeps
/// it translucent on top of the shell's backdrop blur once the page scrolls.
class TopNav extends ConsumerWidget {
  const TopNav({
    super.key,
    required this.items,
    required this.location,
    this.overStage = false,
    this.frosted = false,
  });

  final List<NavItem> items;
  final String location;
  final bool overStage;
  final bool frosted;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final tokens = context.tokens;
    final i18n = ref.watch(i18nProvider);
    final mica = ref.watch(micaEnabledProvider);
    return Container(
      height: MeowTokens.barH,
      color: overStage
          ? Colors.transparent
          : (mica || frosted
              ? tokens.headerBg.withValues(alpha: 0.72)
              : tokens.headerBg),
      padding: const EdgeInsets.symmetric(horizontal: MeowTokens.spaceXl),
      child: Row(
        children: [
          for (final item in items) ...[
            _NavButton(
              label: i18n.t(item.labelKey),
              icon: item.icon,
              active: item.isActive(location),
              overStage: overStage,
              onTap: () => context.go(item.path),
            ),
            const SizedBox(width: 4),
          ],
          if (MediaQuery.sizeOf(context).width >= 1000)
            SizedBox(
              width: 260,
              child: LumenSearchField(
                hint: i18n.t('search.hint'),
                onTap: () => context.go('/search'),
              ),
            ),
          const Spacer(),
          _SourceBadge(overStage: overStage),
        ],
      ),
    );
  }
}

class _NavButton extends StatelessWidget {
  const _NavButton({
    required this.label,
    required this.icon,
    required this.active,
    required this.overStage,
    required this.onTap,
  });

  final String label;
  final IconData icon;
  final bool active;
  final bool overStage;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final p = LumenPalette.of(context);
    // R1：选中态是四处允许用金色的场景之一，底色用 accentSoft。
    final color = active
        ? p.accent
        : (overStage ? p.textPrimary : p.textSecondary);
    return InkWell(
      onTap: onTap,
      borderRadius: LumenRadius.rMd,
      hoverColor: p.hairline,
      child: Container(
        height: LumenSizes.buttonHeightSm,
        padding: const EdgeInsets.symmetric(horizontal: LumenSpace.sm),
        alignment: Alignment.center,
        decoration: BoxDecoration(
          color: active ? p.accentSoft : null,
          borderRadius: LumenRadius.rMd,
        ),
        child: Row(
          children: [
            Icon(icon, size: 20, color: color),
            const SizedBox(width: LumenSpace.xs),
            Text(
              label,
              style: LumenType.label.copyWith(
                color: color,
                fontWeight: active ? FontWeight.w600 : FontWeight.w500,
              ),
            ),
          ],
        ),
      ),
    );
  }
}

/// Shows which library is active. Switching lives in the settings page until
/// the source picker lands.
class _SourceBadge extends ConsumerWidget {
  const _SourceBadge({required this.overStage});

  final bool overStage;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final status = ref.watch(statusProvider);
    final i18n = ref.watch(i18nProvider);
    final tokens = context.tokens;
    final local = status?.local ?? false;
    final label =
        local ? i18n.t('shell.localLibrary') : i18n.t('shell.mediaServer');
    return Container(
      height: 28,
      padding: const EdgeInsets.symmetric(horizontal: MeowTokens.spaceSm),
      alignment: Alignment.center,
      decoration: BoxDecoration(
        color: overStage ? tokens.stageChip : tokens.chip,
        borderRadius: BorderRadius.circular(999),
      ),
      child: Text(
        label,
        style: TextStyle(
          color: overStage ? tokens.stageInk2 : tokens.muted,
          fontSize: MeowTokens.textXs,
        ),
      ),
    );
  }
}
