import 'package:material_ui/material_ui.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/providers.dart';
import '../../core/theme/tokens.dart';

/// Stand-in for a page that has not been migrated yet. Each page replaces this
/// with its real implementation, one at a time (migration stages 3 and 4).
class FeaturePlaceholder extends ConsumerWidget {
  const FeaturePlaceholder({
    super.key,
    required this.titleKey,
    required this.stageKey,
    this.note,
  });

  /// Translation key for the page title (`page.home`).
  final String titleKey;

  /// Translation key for the migration-stage hint.
  final String stageKey;
  final String? note;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final tokens = context.tokens;
    final i18n = ref.watch(i18nProvider);
    return Center(
      child: Column(
        mainAxisSize: MainAxisSize.min,
        children: [
          Icon(Icons.construction_outlined, size: 40, color: tokens.muted),
          const SizedBox(height: 12),
          Text(
            i18n.t(titleKey),
            style: TextStyle(
              color: tokens.text,
              fontSize: 18,
              fontWeight: FontWeight.w600,
            ),
          ),
          const SizedBox(height: 6),
          Text(
            i18n.t('placeholder.underConstruction'),
            style: TextStyle(color: tokens.muted, fontSize: 13),
          ),
          const SizedBox(height: 4),
          Text(
            i18n.t(stageKey),
            style: TextStyle(color: tokens.muted, fontSize: 12),
          ),
          if (note != null) ...[
            const SizedBox(height: 12),
            Text(note!, style: TextStyle(color: tokens.muted, fontSize: 12)),
          ],
        ],
      ),
    );
  }
}
