import 'package:material_ui/material_ui.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/models/api_error.dart';
import '../../core/providers.dart';
import '../../core/theme/lumen.dart';
import '../../core/theme/tokens.dart';
import '../../core/widgets/lumen.dart';

/// The strip at the bottom that shows what the daemon is playing. Fed by the
/// `now_playing` event; it never polls. Transport controls go back through the
/// media source so the bar works for local playback (cast sessions keep their
/// own controller).
class NowPlayingBar extends ConsumerStatefulWidget {
  const NowPlayingBar({super.key});

  @override
  ConsumerState<NowPlayingBar> createState() => _NowPlayingBarState();
}

class _NowPlayingBarState extends ConsumerState<NowPlayingBar> {
  /// While the user drags the slider, preview this position instead of the
  /// last event value so the thumb does not jump back under the finger.
  double? _dragging;

  Future<void> _skip(String kind) async {
    try {
      await ref
          .read(apiClientProvider)
          .post<void>('api/local/skip', body: {'kind': kind});
    } on Object catch (error) {
      if (!mounted) return;
      ScaffoldMessenger.of(context)
          .showSnackBar(SnackBar(content: Text(friendlyError(error))));
    }
  }

  Future<void> _control(String command, {double position = 0}) async {
    try {
      await ref
          .read(mediaSourceProvider)
          .playstate(command, position: position);
    } on Object catch (error) {
      // The daemon explains why (nothing playing, local library disabled,
      // player does not support the command); do not swallow it.
      if (!mounted) return;
      ScaffoldMessenger.of(context)
          .showSnackBar(SnackBar(content: Text(friendlyError(error))));
    }
  }

  @override
  Widget build(BuildContext context) {
    final playing = ref.watch(nowPlayingProvider);
    if (playing == null) return const SizedBox.shrink();
    // The embedded player draws its own OSD; do not stack a second bar.
    if (playing.player == 'builtin') return const SizedBox.shrink();

    final p = LumenPalette.of(context);
    final i18n = ref.watch(i18nProvider);
    final title = playing.title;
    final position = playing.position;
    final duration = playing.duration;
    final paused = playing.paused;
    final skipActive = playing.skip?.active ?? '';
    final shown = _dragging ?? position;
    final progress = duration > 0 ? (shown / duration).clamp(0.0, 1.0) : 0.0;

    final clockStyle = LumenType.numeric.copyWith(color: p.textSecondary);

    return Padding(
      padding: const EdgeInsets.fromLTRB(24, 0, 24, 16),
      child: Center(
        child: ConstrainedBox(
          constraints: const BoxConstraints(maxWidth: 960),
          child: Container(
            height: MeowTokens.nowBarH,
            decoration: BoxDecoration(
              color: p.surface,
              borderRadius: LumenRadius.rLg,
              border: Border.all(color: p.hairline),
              boxShadow: LumenShadow.e2,
            ),
            padding: const EdgeInsets.symmetric(horizontal: MeowTokens.spaceXl),
            child: Row(
              children: [
                LumenIconButton(
                  icon: paused ? Icons.play_arrow : Icons.pause,
                  tooltip: i18n.t(paused ? 'shell.resume' : 'shell.pause'),
                  selected: true,
                  onTap: () => _control('PlayPause'),
                ),
                const SizedBox(width: MeowTokens.spaceXs),
                Flexible(
                  flex: 2,
                  child: Column(
                    mainAxisAlignment: MainAxisAlignment.center,
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Text(
                        title,
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: LumenType.label.copyWith(
                          color: p.textPrimary,
                          fontWeight: FontWeight.w600,
                        ),
                      ),
                      Text(
                        i18n.t('shell.nowPlaying'),
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: LumenType.caption.copyWith(
                          color: p.textTertiary,
                        ),
                      ),
                    ],
                  ),
                ),
                const SizedBox(width: MeowTokens.spaceMd),
                Text(_clock(shown), style: clockStyle),
                Expanded(
                  flex: 3,
                  // R2：播放条用 3px 三层进度条，不用 Slider 的轨道 + 圆形拇指。
                  child: LumenProgress(
                    value: progress,
                    onSeek: (v) => setState(() => _dragging = v * duration),
                    onSeekEnd: (v) {
                      setState(() => _dragging = null);
                      _control('Seek', position: v * duration);
                    },
                  ),
                ),
                Text(_clock(duration), style: clockStyle),
                if (skipActive == 'intro' || skipActive == 'outro') ...[
                  const SizedBox(width: MeowTokens.spaceXs),
                  TextButton(
                    onPressed: () => _skip(skipActive),
                    child: Text(
                      i18n.t(skipActive == 'intro' ? 'skip.intro' : 'skip.outro'),
                    ),
                  ),
                ],
                LumenIconButton(
                  icon: Icons.stop,
                  tooltip: i18n.t('shell.stop'),
                  onTap: () => _control('Stop'),
                ),
              ],
            ),
          ),
        ),
      ),
    );
  }

  static String _clock(double seconds) {
    final total = seconds.isFinite && seconds > 0 ? seconds.round() : 0;
    final minutes = total ~/ 60;
    final rest = total % 60;
    return '$minutes:${rest.toString().padLeft(2, '0')}';
  }
}
