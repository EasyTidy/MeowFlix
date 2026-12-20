import 'dart:async';

import 'package:material_ui/material_ui.dart';
import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:window_manager/window_manager.dart';


import '../../core/player/playback_api.dart';
import '../../core/player/player_session_provider.dart';
import '../../core/providers.dart';
import '../../core/window/window_shell_impl.dart';
import 'builtin_player_controller.dart';
import 'player_engine.dart';

/// Full-screen embedded player for a daemon-owned playback session.
class PlayerPage extends ConsumerStatefulWidget {
  const PlayerPage({super.key, this.controller});

  /// Test seam: when given, the page uses this controller instead of creating
  /// a media_kit engine and calling the daemon.
  final BuiltinPlayerController? controller;

  @override
  ConsumerState<PlayerPage> createState() => _PlayerPageState();
}

class _PlayerPageState extends ConsumerState<PlayerPage> {
  BuiltinPlayerController? _controller;
  bool _ownsController = false;
  bool _fullscreen = false;
  bool _leaving = false;
  final _focus = FocusNode();

  @override
  void initState() {
    super.initState();
    final injected = widget.controller;
    if (injected != null) {
      _controller = injected;
    } else {
      final session = ref.read(playerSessionProvider);
      if (session != null) {
        _ownsController = true;
        _controller = BuiltinPlayerController(
          engine: MediaKitPlayerEngine(),
          api: PlaybackApi(ref.read(apiClientProvider)),
          session: session,
        );
        WindowManagerShell.instance.setBeforeClose(
          () async => _controller?.close(),
        );
      }
    }
    _controller?.addListener(_onControllerChanged);
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (!mounted) return;
      _controller?.start();
      _focus.requestFocus();
    });
  }

  void _onControllerChanged() {
    if (!mounted) return;
    final c = _controller;
    if (c == null) return;
    if (c.ended && c.error == null && !_leaving) {
      unawaited(_leave());
      return;
    }
    setState(() {});
  }

  Future<void> _leave() async {
    if (_leaving) return;
    _leaving = true;
    if (_fullscreen) await _toggleFullscreen();
    final c = _controller;
    await c?.close();
    if (!mounted) return;
    if (_ownsController) {
      ref.read(playerSessionProvider.notifier).clear();
    }
    Navigator.of(context).maybePop();
  }

  Future<void> _toggleFullscreen() async {
    _fullscreen = !_fullscreen;
    try {
      WindowManager.instance.getCurrent()?.isFullScreen = _fullscreen;
    } on Object {
      // Non-desktop platforms have no window manager; keep the in-app view.
    }
    if (mounted) setState(() {});
  }

  Future<void> _handleKey(KeyEvent event) async {
    final c = _controller;
    if (c == null || event is! KeyDownEvent) return;
    final key = event.logicalKey;
    c.wakeOsd();
    if (key == LogicalKeyboardKey.space) {
      await c.togglePlay();
    } else if (key == LogicalKeyboardKey.arrowLeft) {
      await c.seekBy(HardwareKeyboard.instance.isShiftPressed ? -1 : -5);
    } else if (key == LogicalKeyboardKey.arrowRight) {
      await c.seekBy(HardwareKeyboard.instance.isShiftPressed ? 1 : 5);
    } else if (key == LogicalKeyboardKey.keyA) {
      _showAudioSheet();
    } else if (key.keyLabel.length == 1 &&
        '123456789'.contains(key.keyLabel)) {
      final n = int.parse(key.keyLabel);
      await c.seekTo(c.durationSeconds * n / 10);
    } else if (key == LogicalKeyboardKey.arrowUp) {
      await c.setVolume(c.volume + 5);
    } else if (key == LogicalKeyboardKey.arrowDown) {
      await c.setVolume(c.volume - 5);
    } else if (key == LogicalKeyboardKey.keyM) {
      await c.toggleMute();
    } else if (key == LogicalKeyboardKey.keyF) {
      await _toggleFullscreen();
    } else if (key == LogicalKeyboardKey.escape) {
      if (_fullscreen) {
        await _toggleFullscreen();
      } else {
        await _leave();
      }
    }
  }

  void _showChaptersSheet() {
    final c = _controller;
    if (c == null) return;
    final i18n = ref.read(i18nProvider);
    final chapters = c.session.chapters;
    showModalBottomSheet<void>(
      context: context,
      backgroundColor: const Color(0xFF161616),
      builder: (_) => chapters.isEmpty
          ? Padding(
              padding: const EdgeInsets.all(24),
              child: Text(
                i18n.t('player.noChapters'),
                style: const TextStyle(color: Colors.white70),
              ),
            )
          : ListView(
              shrinkWrap: true,
              children: [
                for (var i = 0; i < chapters.length; i++)
                  ListTile(
                    leading: Icon(
                      i == c.currentChapter
                          ? Icons.play_arrow
                          : Icons.list,
                      color: Colors.white,
                    ),
                    title: Text(
                      chapters[i].title.isEmpty
                          ? _clock(Duration(
                              milliseconds: (chapters[i].start * 1000).round()))
                          : chapters[i].title,
                      style: const TextStyle(color: Colors.white),
                    ),
                    subtitle: Text(
                      _clock(Duration(
                          milliseconds: (chapters[i].start * 1000).round())),
                      style: const TextStyle(color: Colors.white54),
                    ),
                    onTap: () {
                      Navigator.of(context).pop();
                      c.jumpToChapter(i);
                    },
                  ),
              ],
            ),
    );
  }

  void _showAudioSheet() {
    final c = _controller;
    if (c == null) return;
    final i18n = ref.read(i18nProvider);
    final tracks = c.audioTracks;
    showModalBottomSheet<void>(
      context: context,
      backgroundColor: const Color(0xFF161616),
      builder: (_) => tracks.isEmpty
          ? Padding(
              padding: const EdgeInsets.all(24),
              child: Text(
                i18n.t('player.noAudio'),
                style: const TextStyle(color: Colors.white70),
              ),
            )
          : ListView(
              shrinkWrap: true,
              children: [
                for (final t in tracks)
                  ListTile(
                    leading: Icon(
                      t.selected ? Icons.check_circle : Icons.radio_button_unchecked,
                      color: Colors.white,
                    ),
                    title: Text(
                      t.title.isNotEmpty
                          ? t.title
                          : (t.language.isNotEmpty
                              ? t.language
                              : 'Audio ${t.id}'),
                      style: const TextStyle(color: Colors.white),
                    ),
                    onTap: () {
                      Navigator.of(context).pop();
                      c.selectAudioTrack(t.id);
                    },
                  ),
              ],
            ),
    );
  }

  static String _clock(Duration d) {
    final total = d.inSeconds.clamp(0, 359999);
    final h = total ~/ 3600;
    final m = (total % 3600) ~/ 60;
    final s = total % 60;
    String two(int v) => v.toString().padLeft(2, '0');
    return h > 0 ? '$h:${two(m)}:${two(s)}' : '${two(m)}:${two(s)}';
  }

  @override
  void dispose() {
    _controller?.removeListener(_onControllerChanged);
    if (_ownsController) {
      WindowManagerShell.instance.setBeforeClose(null);
      unawaited(_controller?.close());
    }
    if (_fullscreen) {
      _fullscreen = false;
      try {
        WindowManager.instance.getCurrent()?.isFullScreen = false;
      } on Object {
        // No native window (tests); nothing to restore.
      }
    }
    _controller?.dispose();
    _focus.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final i18n = ref.watch(i18nProvider);
    final c = _controller;
    if (c == null) {
      return Scaffold(
        backgroundColor: Colors.black,
        body: Center(
          child: Text(
            i18n.t('player.noSession'),
            style: const TextStyle(color: Colors.white),
          ),
        ),
      );
    }
    final posSec = c.positionSeconds;
    final durSec = c.durationSeconds;
    final sliderMax = durSec > 0 ? durSec : 1.0;
    final sliderValue = posSec.clamp(0.0, sliderMax).toDouble();
    final skip = c.session.skip;

    return Scaffold(
      backgroundColor: Colors.black,
      body: KeyboardListener(
        focusNode: _focus,
        autofocus: true,
        onKeyEvent: _handleKey,
        child: MouseRegion(
          onHover: (_) => c.wakeOsd(),
          child: Stack(
              children: [
                Positioned.fill(
                  child: GestureDetector(
                    behavior: HitTestBehavior.opaque,
                    onTap: c.togglePlay,
                    child: Center(child: c.engine.buildVideo()),
                  ),
                ),
                if (c.loading)
                  const Positioned.fill(
                    child: Center(
                      child: CircularProgressIndicator(color: Colors.white),
                    ),
                  ),
                if (c.error != null)
                  Positioned.fill(
                    child: Center(
                      child: Container(
                        padding: const EdgeInsets.all(24),
                        decoration: BoxDecoration(
                          color: const Color(0xCC000000),
                          borderRadius: BorderRadius.circular(16),
                        ),
                        child: Column(
                          mainAxisSize: MainAxisSize.min,
                          children: [
                            Text(
                              c.error!,
                              textAlign: TextAlign.center,
                              style: const TextStyle(
                                color: Colors.white,
                                fontSize: 15,
                              ),
                            ),
                            const SizedBox(height: 16),
                            FilledButton(
                              onPressed: _leave,
                              child: Text(i18n.t('player.close')),
                            ),
                          ],
                        ),
                      ),
                    ),
                  ),
                // Top title strip.
                Positioned(
                  top: 0,
                  left: 0,
                  right: 0,
                  child: AnimatedOpacity(
                    duration: const Duration(milliseconds: 200),
                    opacity: c.showOsd ? 1 : 0,
                    child: Container(
                      padding: const EdgeInsets.fromLTRB(12, 10, 12, 28),
                      decoration: const BoxDecoration(
                        gradient: LinearGradient(
                          begin: Alignment.topCenter,
                          end: Alignment.bottomCenter,
                          colors: [Color(0xCC000000), Color(0x00000000)],
                        ),
                      ),
                      child: Row(
                        children: [
                          IgnorePointer(
                            ignoring: !c.showOsd,
                            child: IconButton(
                              onPressed: _leave,
                              icon: const Icon(
                                Icons.arrow_back,
                                color: Colors.white,
                              ),
                              tooltip: i18n.t('player.back'),
                            ),
                          ),
                          Expanded(
                            child: DragToMoveArea(
                              child: SizedBox(
                                height: 48,
                                child: Align(
                                  alignment: Alignment.centerLeft,
                                  child: Text(
                                    c.session.title,
                                    maxLines: 1,
                                    overflow: TextOverflow.ellipsis,
                                    style: const TextStyle(
                                      color: Colors.white,
                                      fontSize: 16,
                                      fontWeight: FontWeight.w600,
                                    ),
                                  ),
                                ),
                              ),
                            ),
                          ),
                        ],
                      ),
                    ),
                  ),
                ),
                if (c.notice.isNotEmpty)
                  Positioned(
                    top: 72,
                    left: 0,
                    right: 0,
                    child: Center(
                      child: Container(
                        padding: const EdgeInsets.symmetric(
                          horizontal: 14,
                          vertical: 8,
                        ),
                        decoration: BoxDecoration(
                          color: const Color(0xCC000000),
                          borderRadius: BorderRadius.circular(999),
                        ),
                        child: Text(
                          c.notice,
                          style: const TextStyle(color: Colors.white),
                        ),
                      ),
                    ),
                  ),
                // Bottom OSD.
                Positioned(
                  left: 0,
                  right: 0,
                  bottom: 0,
                  child: AnimatedOpacity(
                    duration: const Duration(milliseconds: 200),
                    opacity: c.showOsd ? 1 : 0,
                    child: IgnorePointer(
                      ignoring: !c.showOsd,
                      child: Container(
                        padding: const EdgeInsets.fromLTRB(16, 36, 16, 12),
                        decoration: const BoxDecoration(
                          gradient: LinearGradient(
                            begin: Alignment.bottomCenter,
                            end: Alignment.topCenter,
                            colors: [Color(0xDD000000), Color(0x00000000)],
                          ),
                        ),
                        child: Column(
                          mainAxisSize: MainAxisSize.min,
                          children: [
                            Row(
                              children: [
                                Text(
                                  _clock(c.position),
                                  style: const TextStyle(
                                    color: Colors.white70,
                                    fontSize: 12,
                                  ),
                                ),
                                Expanded(
                                  child: Slider(
                                    value: sliderValue,
                                    max: sliderMax,
                                    onChanged: durSec > 0
                                        ? (v) => c.seekTo(v)
                                        : null,
                                  ),
                                ),
                                Text(
                                  _clock(c.duration),
                                  style: const TextStyle(
                                    color: Colors.white70,
                                    fontSize: 12,
                                  ),
                                ),
                              ],
                            ),
                            Row(
                              children: [
                                IconButton(
                                  onPressed: c.hasPrevious ? c.previous : null,
                                  icon: const Icon(
                                    Icons.skip_previous,
                                    color: Colors.white,
                                  ),
                                  tooltip: i18n.t('player.previous'),
                                ),
                                IconButton(
                                  onPressed: () => c.seekBy(-10),
                                  icon: const Icon(
                                    Icons.replay_10,
                                    color: Colors.white,
                                  ),
                                  tooltip: i18n.t('player.back10'),
                                ),
                                IconButton(
                                  onPressed: c.togglePlay,
                                  icon: Icon(
                                    c.paused
                                        ? Icons.play_arrow
                                        : Icons.pause,
                                    color: Colors.white,
                                    size: 32,
                                  ),
                                  tooltip: i18n.t(c.paused ? 'player.play' : 'player.pause'),
                                ),
                                IconButton(
                                  onPressed: () => c.seekBy(10),
                                  icon: const Icon(
                                    Icons.forward_10,
                                    color: Colors.white,
                                  ),
                                  tooltip: i18n.t('player.forward10'),
                                ),
                                IconButton(
                                  onPressed: c.hasNext ? c.next : null,
                                  icon: const Icon(
                                    Icons.skip_next,
                                    color: Colors.white,
                                  ),
                                  tooltip: i18n.t('player.next'),
                                ),
                                if (skip?.introAt(posSec) ?? false)
                                  TextButton(
                                    onPressed: () => c.skip('intro'),
                                    child: Text(i18n.t('player.skipIntro')),
                                  ),
                                if (skip?.outroAt(posSec) ?? false)
                                  TextButton(
                                    onPressed: () => c.skip('outro'),
                                    child: Text(i18n.t('player.skipOutro')),
                                  ),
                                const Spacer(),
                                IconButton(
                                  onPressed: _showChaptersSheet,
                                  icon: const Icon(
                                    Icons.bookmark,
                                    color: Colors.white,
                                  ),
                                  tooltip: i18n.t('player.chapters'),
                                ),
                                IconButton(
                                  onPressed: _showAudioSheet,
                                  icon: const Icon(
                                    Icons.audiotrack,
                                    color: Colors.white,
                                  ),
                                  tooltip: i18n.t('player.audio'),
                                ),
                                IconButton(
                                  onPressed: c.toggleMute,
                                  icon: Icon(
                                    c.volume <= 0
                                        ? Icons.volume_off
                                        : Icons.volume_up,
                                    color: Colors.white,
                                  ),
                                  tooltip: i18n.t('player.mute'),
                                ),
                                IconButton(
                                  onPressed: _toggleFullscreen,
                                  icon: Icon(
                                    _fullscreen
                                        ? Icons.fullscreen_exit
                                        : Icons.fullscreen,
                                    color: Colors.white,
                                  ),
                                  tooltip: i18n.t('player.fullscreen'),
                                ),
                                IconButton(
                                  onPressed: _leave,
                                  icon: const Icon(
                                    Icons.logout,
                                    color: Colors.white,
                                  ),
                                  tooltip: i18n.t('player.exit'),
                                ),
                              ],
                            ),
                          ],
                        ),
                      ),
                    ),
                  ),
                ),
              ],
            ),
        ),
      ),
    );
  }
}
