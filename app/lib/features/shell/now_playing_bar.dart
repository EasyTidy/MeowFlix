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
    final title = (playing['title'] as String?) ?? '';
    final position = (playing['position'] as num?)?.toDouble() ?? 0;
    final duration = (playing['duration'] as num?)?.toDouble() ?? 0;
    final paused = playing['paused'] == true;
    final shown = _dragging ?? position;
    final progress = duration > 0 ? (shown / duration).clamp(0.0, 1.0) : 0.0;

    return Container(
      height: 56,
      color: tokens.card,
      padding: const EdgeInsets.symmetric(horizontal: 12),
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
          Flexible(
            child: Text(
              '${i18n.t('shell.nowPlaying')} · $title',
              overflow: TextOverflow.ellipsis,
              style: TextStyle(color: tokens.text, fontSize: 13),
            ),
          ),
          const SizedBox(width: 12),
          Text(
            _clock(shown),
            style: TextStyle(color: tokens.muted, fontSize: 11),
          ),
          Expanded(
            child: SliderTheme(
              data: SliderTheme.of(context).copyWith(
                trackHeight: 3,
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
          Text(
            _clock(duration),
            style: TextStyle(color: tokens.muted, fontSize: 11),
          ),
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
