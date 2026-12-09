import 'package:material_ui/material_ui.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/providers.dart';
import '../../core/theme/tokens.dart';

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
          .showSnackBar(SnackBar(content: Text('$error')));
    }
  }

  @override
  Widget build(BuildContext context) {
    final playing = ref.watch(nowPlayingProvider);
    if (playing == null) return const SizedBox.shrink();

    final tokens = context.tokens;
    final i18n = ref.watch(i18nProvider);
    final title = playing.title;
    final position = playing.position;
    final duration = playing.duration;
    final paused = playing.paused;
    final shown = _dragging ?? position;
    final progress = duration > 0 ? (shown / duration).clamp(0.0, 1.0) : 0.0;

    final clockStyle = TextStyle(
      color: tokens.muted,
      fontSize: MeowTokens.textXs,
      fontFeatures: const [FontFeature.tabularFigures()],
    );

    return Container(
      height: MeowTokens.nowBarH,
      decoration: BoxDecoration(
        color: tokens.card,
        border: Border(top: BorderSide(color: tokens.border)),
      ),
      padding: const EdgeInsets.symmetric(horizontal: MeowTokens.spaceXl),
      child: Row(
        children: [
          IconButton(
            tooltip: i18n.t(paused ? 'shell.resume' : 'shell.pause'),
            icon: Icon(
              paused ? Icons.play_arrow : Icons.pause,
              color: MeowTokens.accent,
              size: 22,
            ),
            onPressed: () => _control('PlayPause'),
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
                  style: TextStyle(
                    color: tokens.text,
                    fontSize: MeowTokens.textSm,
                    fontWeight: FontWeight.w600,
                  ),
                ),
                Text(
                  i18n.t('shell.nowPlaying'),
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: TextStyle(
                    color: tokens.muted,
                    fontSize: MeowTokens.textXs,
                  ),
                ),
              ],
            ),
          ),
          const SizedBox(width: MeowTokens.spaceMd),
          Text(_clock(shown), style: clockStyle),
          Expanded(
            flex: 3,
            child: SliderTheme(
              data: SliderTheme.of(context).copyWith(
                trackHeight: 3,
                activeTrackColor: MeowTokens.accent,
                inactiveTrackColor: tokens.chip,
                thumbColor: MeowTokens.accent,
                thumbShape:
                    const RoundSliderThumbShape(enabledThumbRadius: 5),
                overlayShape:
                    const RoundSliderOverlayShape(overlayRadius: 10),
              ),
              child: Slider(
                value: progress,
                onChanged: duration > 0
                    ? (v) => setState(() => _dragging = v * duration)
                    : null,
                onChangeEnd: duration > 0
                    ? (v) {
                        setState(() => _dragging = null);
                        _control('Seek', position: v * duration);
                      }
                    : null,
              ),
            ),
          ),
          Text(_clock(duration), style: clockStyle),
          IconButton(
            tooltip: i18n.t('shell.stop'),
            icon: Icon(Icons.stop, color: tokens.muted, size: 20),
            onPressed: () => _control('Stop'),
          ),
        ],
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
