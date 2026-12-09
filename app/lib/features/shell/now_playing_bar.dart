import 'package:material_ui/material_ui.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/providers.dart';
import '../../core/theme/tokens.dart';

/// The strip at the bottom that shows what the daemon is playing. Fed by the
/// `now_playing` event; it never polls.
class NowPlayingBar extends ConsumerWidget {
  const NowPlayingBar({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final playing = ref.watch(nowPlayingProvider);
    if (playing == null) return const SizedBox.shrink();

    final tokens = context.tokens;
    final i18n = ref.watch(i18nProvider);
    final title = (playing['title'] as String?) ?? '';
    final position = (playing['position'] as num?)?.toDouble() ?? 0;
    final duration = (playing['duration'] as num?)?.toDouble() ?? 0;
    final progress = duration > 0 ? (position / duration).clamp(0.0, 1.0) : 0.0;

    return Container(
      height: 56,
      color: tokens.card,
      padding: const EdgeInsets.symmetric(horizontal: 16),
      child: Row(
        children: [
          Icon(Icons.play_circle_outline, color: MeowTokens.accent, size: 20),
          const SizedBox(width: 10),
          Flexible(
            child: Text(
              '${i18n.t('shell.nowPlaying')} · $title',
              overflow: TextOverflow.ellipsis,
              style: TextStyle(color: tokens.text, fontSize: 13),
            ),
          ),
          const SizedBox(width: 16),
          Expanded(
            child: ClipRRect(
              borderRadius: BorderRadius.circular(2),
              child: LinearProgressIndicator(
                value: progress,
                minHeight: 3,
                backgroundColor: tokens.chip,
                valueColor: const AlwaysStoppedAnimation(MeowTokens.accent),
              ),
            ),
          ),
        ],
      ),
    );
  }
}
