import 'package:go_router/go_router.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';

import '../../core/providers.dart';
import '../../core/theme/lumen.dart';

/// Bottom-right progress bubble for the three background scraper jobs: a
/// library scan, a manual match/refresh batch, and a missing-metadata repair.
/// The daemon pushes `scrape` events, so it follows work started anywhere
/// (including a card menu) and stays visible while the user browses elsewhere.
class ScanBubble extends ConsumerWidget {
  const ScanBubble({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final status = ref.watch(scrapeStatusProvider);
    if (status == null || !status.active) return const SizedBox.shrink();

    final i18n = ref.watch(i18nProvider);
    final p = LumenPalette.of(context);
    final String phase;
    final String detail;
    final double progress;

    if (status.repairRunning) {
      progress = status.repairTotal > 0
          ? (status.repairDone / status.repairTotal).clamp(0.0, 1.0)
          : 0;
      phase = i18n.t('settings.repairRunning');
      detail = [
        '${status.repairDone}/${status.repairTotal}',
        i18n.t('settings.repairFixed', {'n': '${status.repairFixed}'}),
        if (status.repairCurrent.isNotEmpty) status.repairCurrent,
      ].join(' · ');
    } else if (status.identifyRunning) {
      progress = status.identifyTotal > 0
          ? (status.identifyDone / status.identifyTotal).clamp(0.0, 1.0)
          : 0;
      phase = i18n.t('settings.identifyRunning');
      detail = [
        '${status.identifyDone}/${status.identifyTotal}',
        if (status.identifyCurrent.isNotEmpty) status.identifyCurrent,
      ].join(' · ');
    } else {
      progress = status.progress;
      phase = switch (status.phase) {
        'match' => i18n.t('settings.phase.match'),
        'write' => i18n.t('settings.phase.write'),
        'scan' => i18n.t('settings.phase.scan'),
        _ => i18n.t('settings.scanRunning'),
      };
      detail = status.phase == 'scan' && status.total == 0
          ? i18n.t('settings.dirsScanned', {'n': '${status.dirs}'})
          : [
              '${status.done}/${status.total}',
              '${(progress * 100).round()}%',
              if (status.current.isNotEmpty) status.current,
            ].join(' · ');
    }

    return Tooltip(
      message: i18n.t('shell.viewScanProgress'),
      child: GestureDetector(
        onTap: () => context.go('/settings/scrape'),
        child: ConstrainedBox(
          constraints: const BoxConstraints(maxWidth: 380),
          child: Container(
            padding: const EdgeInsets.symmetric(
              horizontal: LumenSpace.lg,
              vertical: LumenSpace.md,
            ),
            decoration: BoxDecoration(
              color: p.surface,
              borderRadius: LumenRadius.rLg,
              border: Border.all(color: p.hairline),
              boxShadow: LumenShadow.e2,
            ),
            child: Row(
              mainAxisSize: MainAxisSize.min,
              children: [
                SizedBox(
                  width: 22,
                  height: 22,
                  child: CircularProgressIndicator(
                    value: progress > 0 ? progress : null,
                    strokeWidth: 2.5,
                  ),
                ),
                const SizedBox(width: LumenSpace.md),
                Expanded(
                  child: Column(
                    mainAxisSize: MainAxisSize.min,
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Text(
                        phase,
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: LumenType.label.copyWith(
                          color: p.textPrimary,
                          fontWeight: FontWeight.w600,
                        ),
                      ),
                      const SizedBox(height: 2),
                      Text(
                        detail,
                        maxLines: 2,
                        overflow: TextOverflow.ellipsis,
                        style: LumenType.caption.copyWith(color: p.textSecondary),
                      ),
                    ],
                  ),
                ),
              ],
            ),
          ),
        ),
      ),
    );
  }
}
