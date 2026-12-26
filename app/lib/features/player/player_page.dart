import 'dart:async';

import 'package:material_ui/material_ui.dart';
import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:file_selector/file_selector.dart';
import 'package:window_manager/window_manager.dart';

import '../../core/player/playback_api.dart';
import '../../core/player/playback_session.dart';
import '../../core/image/image_cache.dart';
import '../../core/models/media.dart';
import '../../core/player/player_session_provider.dart';
import '../../core/providers.dart';
import '../../core/window/window_shell_impl.dart';
import '../shell/title_bar.dart';
import 'builtin_player_controller.dart';
import 'player_engine.dart';

/// Full-screen embedded player for a daemon-owned playback session.
class PlayerPage extends ConsumerStatefulWidget {
  const PlayerPage({
    super.key,
    this.controller,
    this.sessionId,
    this.standalone = false,
  });

  /// When opened in its own process/window, the daemon session is fetched by id.
  final String? sessionId;
  final bool standalone;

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
  bool _loadingSession = false;
  bool _cinemaMode = false;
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
        _attachSession(session);
      } else if (widget.sessionId != null && widget.sessionId!.isNotEmpty) {
        unawaited(_loadSession(widget.sessionId!));
      }
    }
    _cinemaMode = _controller?.session.isPreRoll ?? false;
    _controller?.addListener(_onControllerChanged);
    if (widget.controller != null || _controller != null) {
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (!mounted) return;
        _controller?.start();
        _focus.requestFocus();
      });
    }
  }

  void _attachSession(PlaybackSession session) {
    _ownsController = true;
    _cinemaMode = session.isPreRoll;
    _controller = BuiltinPlayerController(
      engine: MediaKitPlayerEngine(),
      api: PlaybackApi(ref.read(apiClientProvider)),
      session: session,
    );
    WindowManagerShell.instance.setBeforeClose(
      () async => _controller?.close(),
    );
  }

  Future<void> _loadSession(String id) async {
    setState(() => _loadingSession = true);
    final session = await PlaybackApi(ref.read(apiClientProvider)).session(id);
    if (!mounted) return;
    if (session == null) {
      setState(() => _loadingSession = false);
      return;
    }
    _attachSession(session);
    _controller!.addListener(_onControllerChanged);
    _loadingSession = false;
    setState(() {});
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (!mounted) return;
      _controller?.start();
      _focus.requestFocus();
    });
  }

  bool get _customWindowControls =>
      WindowManagerShell.maybeInstance?.drawsOwnControls ?? false;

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
    if (widget.standalone) {
      if (_ownsController) {
        WindowManagerShell.instance.setBeforeClose(null);
      }
      await WindowManagerShell.instance.close();
      return;
    }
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
    if (c.session.isPreRoll &&
        (key == LogicalKeyboardKey.enter ||
            key == LogicalKeyboardKey.select ||
            key == LogicalKeyboardKey.numpadEnter)) {
      await c.skipPreRoll();
      return;
    }
    if (key == LogicalKeyboardKey.space) {
      await c.togglePlay();
    } else if (key == LogicalKeyboardKey.arrowLeft) {
      await c.seekBy(HardwareKeyboard.instance.isShiftPressed ? -1 : -5);
    } else if (key == LogicalKeyboardKey.arrowRight) {
      await c.seekBy(HardwareKeyboard.instance.isShiftPressed ? 1 : 5);
    } else if (key == LogicalKeyboardKey.keyA) {
      _showAudioSheet();
    } else if (key == LogicalKeyboardKey.keyS) {
      _showSubtitleSheet();
    } else if (key.keyLabel.length == 1 && '123456789'.contains(key.keyLabel)) {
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
                      i == c.currentChapter ? Icons.play_arrow : Icons.list,
                      color: Colors.white,
                    ),
                    title: Text(
                      chapters[i].title.isEmpty
                          ? _clock(
                              Duration(
                                milliseconds: (chapters[i].start * 1000)
                                    .round(),
                              ),
                            )
                          : chapters[i].title,
                      style: const TextStyle(color: Colors.white),
                    ),
                    subtitle: Text(
                      _clock(
                        Duration(
                          milliseconds: (chapters[i].start * 1000).round(),
                        ),
                      ),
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
                      t.selected
                          ? Icons.check_circle
                          : Icons.radio_button_unchecked,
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

  void _showSubtitleSheet() {
    final c = _controller;
    if (c == null) return;
    final i18n = ref.read(i18nProvider);
    SubtitleStyle copyStyle({
      double? fontSize,
      double? outline,
      String? color,
      String? position,
      bool? assOriginal,
    }) => SubtitleStyle(
      fontSize: fontSize ?? c.subtitleStyle.fontSize,
      outline: outline ?? c.subtitleStyle.outline,
      color: color ?? c.subtitleStyle.color,
      position: position ?? c.subtitleStyle.position,
      assOriginal: assOriginal ?? c.subtitleStyle.assOriginal,
    );
    showModalBottomSheet<void>(
      context: context,
      backgroundColor: const Color(0xFF161616),
      isScrollControlled: true,
      builder: (sheetContext) => StatefulBuilder(
        builder: (context, setSheet) {
          final tracks = c.subtitleTracks;
          final ext = c.allExternalSubtitles;
          final activeExt = c.activeExternalSubtitle;
          final activeInner = c.activeInternalSubtitle;
          Widget check(bool on) => Icon(
            on ? Icons.check_circle : Icons.radio_button_unchecked,
            color: Colors.white,
          );
          return SafeArea(
            child: ListView(
              shrinkWrap: true,
              children: [
                Padding(
                  padding: const EdgeInsets.fromLTRB(20, 16, 20, 4),
                  child: Text(
                    i18n.t('player.subtitles'),
                    style: const TextStyle(
                      color: Colors.white,
                      fontSize: 16,
                      fontWeight: FontWeight.w600,
                    ),
                  ),
                ),
                ListTile(
                  leading: check(activeExt == null && activeInner == null),
                  title: Text(
                    i18n.t('player.subtitleOff'),
                    style: const TextStyle(color: Colors.white),
                  ),
                  onTap: () async {
                    await c.disableSubtitles();
                    setSheet(() {});
                  },
                ),
                for (final t in tracks)
                  ListTile(
                    leading: check(activeInner == t.id),
                    title: Text(
                      t.title.isNotEmpty
                          ? t.title
                          : (t.language.isNotEmpty
                                ? t.language
                                : i18n.t('player.subtitleTrack')),
                      style: const TextStyle(color: Colors.white),
                    ),
                    subtitle: Text(
                      [
                        t.language,
                        t.codec,
                      ].where((v) => v.isNotEmpty).join(' · '),
                      style: const TextStyle(color: Colors.white54),
                    ),
                    onTap: () async {
                      await c.selectInternalSubtitle(t.id);
                      setSheet(() {});
                    },
                  ),
                ListTile(
                  leading: const Icon(
                    Icons.file_open_outlined,
                    color: Colors.white,
                  ),
                  title: Text(
                    i18n.t('player.mountSubtitle'),
                    style: const TextStyle(color: Colors.white),
                  ),
                  onTap: () async {
                    final file = await openFile(
                      acceptedTypeGroups: const [
                        XTypeGroup(
                          label: 'Subtitles',
                          extensions: ['srt', 'ass', 'ssa', 'vtt', 'sub'],
                        ),
                      ],
                    );
                    if (file == null) return;
                    final ok = await c.mountSubtitle(file.path);
                    if (!context.mounted) return;
                    setSheet(() {});
                    if (ok) Navigator.of(sheetContext).pop();
                  },
                ),
                for (final sub in ext)
                  ListTile(
                    leading: check(activeExt == sub.path),
                    title: Text(
                      '${i18n.t('player.subtitleExternal')} · '
                      '${sub.title.isNotEmpty ? sub.title : (sub.language.isNotEmpty ? sub.language : sub.path.split(RegExp(r'[\\/]')).last)}',
                      style: const TextStyle(color: Colors.white),
                    ),
                    subtitle: Text(
                      [
                        if (sub.language.isNotEmpty) sub.language,
                        if (sub.forced) 'forced',
                      ].join(' · '),
                      style: const TextStyle(color: Colors.white54),
                    ),
                    onTap: () async {
                      await c.selectExternalSubtitle(sub);
                      setSheet(() {});
                    },
                  ),
                const Divider(color: Colors.white24),
                Padding(
                  padding: const EdgeInsets.symmetric(horizontal: 16),
                  child: Row(
                    children: [
                      Text(
                        i18n.t('player.subtitleDelay'),
                        style: const TextStyle(color: Colors.white70),
                      ),
                      const Spacer(),
                      for (final delta in const [-0.5, -0.1, 0.0, 0.1, 0.5])
                        TextButton(
                          onPressed: () async {
                            final next = delta == 0
                                ? 0.0
                                : c.subtitleDelay + delta;
                            await c.setSubtitleDelay(next);
                            setSheet(() {});
                          },
                          child: Text(
                            delta == 0
                                ? '0'
                                : '${delta > 0 ? '+' : ''}${delta.toStringAsFixed(1)}s',
                            style: const TextStyle(color: Colors.white),
                          ),
                        ),
                    ],
                  ),
                ),
                Padding(
                  padding: const EdgeInsets.symmetric(horizontal: 16),
                  child: Text(
                    '${i18n.t('player.subtitleDelay')}: ${c.subtitleDelay.toStringAsFixed(1)}s',
                    style: const TextStyle(color: Colors.white54, fontSize: 12),
                  ),
                ),
                ListTile(
                  title: Text(
                    i18n.t('player.subtitleStyle'),
                    style: const TextStyle(color: Colors.white70),
                  ),
                ),
                Padding(
                  padding: const EdgeInsets.symmetric(horizontal: 16),
                  child: Row(
                    children: [
                      SizedBox(
                        width: 80,
                        child: Text(
                          i18n.t('player.fontSize'),
                          style: const TextStyle(color: Colors.white70),
                        ),
                      ),
                      Expanded(
                        child: Slider(
                          value: c.subtitleStyle.fontSize.clamp(30, 90),
                          min: 30,
                          max: 90,
                          divisions: 60,
                          onChanged: (v) async {
                            await c.applySubtitleStyle(copyStyle(fontSize: v));
                            setSheet(() {});
                          },
                        ),
                      ),
                      Text(
                        '${c.subtitleStyle.fontSize.round()}',
                        style: const TextStyle(color: Colors.white54),
                      ),
                    ],
                  ),
                ),
                Padding(
                  padding: const EdgeInsets.symmetric(horizontal: 16),
                  child: Row(
                    children: [
                      SizedBox(
                        width: 80,
                        child: Text(
                          i18n.t('player.outline'),
                          style: const TextStyle(color: Colors.white70),
                        ),
                      ),
                      Expanded(
                        child: Slider(
                          value: c.subtitleStyle.outline.clamp(0, 5),
                          min: 0,
                          max: 5,
                          divisions: 10,
                          onChanged: (v) async {
                            await c.applySubtitleStyle(copyStyle(outline: v));
                            setSheet(() {});
                          },
                        ),
                      ),
                      Text(
                        c.subtitleStyle.outline.toStringAsFixed(1),
                        style: const TextStyle(color: Colors.white54),
                      ),
                    ],
                  ),
                ),
                Padding(
                  padding: const EdgeInsets.symmetric(horizontal: 16),
                  child: Row(
                    children: [
                      Text(
                        i18n.t('player.subtitleColor'),
                        style: const TextStyle(color: Colors.white70),
                      ),
                      const SizedBox(width: 16),
                      for (final color in const [
                        '#FFFFFFFF',
                        '#FFFFFF00',
                        '#FF00FFFF',
                      ])
                        Padding(
                          padding: const EdgeInsets.only(right: 8),
                          child: ChoiceChip(
                            selected: c.subtitleStyle.color == color,
                            onSelected: (_) async {
                              await c.applySubtitleStyle(
                                copyStyle(color: color),
                              );
                              setSheet(() {});
                            },
                            label: Text(color.substring(2, 8)),
                          ),
                        ),
                    ],
                  ),
                ),
                SwitchListTile(
                  title: Text(
                    i18n.t('player.subtitleTop'),
                    style: const TextStyle(color: Colors.white),
                  ),
                  value: c.subtitleStyle.position == 'top',
                  onChanged: (v) async {
                    await c.applySubtitleStyle(
                      copyStyle(position: v ? 'top' : 'bottom'),
                    );
                    setSheet(() {});
                  },
                ),
                SwitchListTile(
                  title: Text(
                    i18n.t('player.assOriginal'),
                    style: const TextStyle(color: Colors.white),
                  ),
                  value: c.subtitleStyle.assOriginal,
                  onChanged: (v) async {
                    await c.applySubtitleStyle(copyStyle(assOriginal: v));
                    setSheet(() {});
                  },
                ),
              ],
            ),
          );
        },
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

  Future<void> _toggleCinema() async {
    final c = _controller;
    setState(() => _cinemaMode = !_cinemaMode);
    if (!_cinemaMode && c != null && c.session.isPreRoll) {
      await c.skipPreRoll();
    }
  }

  @override
  Widget build(BuildContext context) {
    final i18n = ref.watch(i18nProvider);
    final c = _controller;
    if (c == null) {
      return Scaffold(
        backgroundColor: Colors.black,
        body: Center(
          child: _loadingSession
              ? const CircularProgressIndicator(color: Colors.white)
              : Column(
                  mainAxisSize: MainAxisSize.min,
                  children: [
                    Text(
                      i18n.t('player.noSession'),
                      style: const TextStyle(color: Colors.white),
                    ),
                    if (widget.standalone) ...[
                      const SizedBox(height: 16),
                      FilledButton(
                        onPressed: _leave,
                        child: Text(i18n.t('player.close')),
                      ),
                    ],
                  ],
                ),
        ),
      );
    }
    final posSec = c.positionSeconds;
    final durSec = c.durationSeconds;
    final sliderMax = durSec > 0 ? durSec : 1.0;
    final sliderValue = posSec.clamp(0.0, sliderMax).toDouble();
    final skip = c.session.skip;
    final next = c.session.next;
    final nextIsEpisode = next?.isEpisode ?? false;
    final nextIsNewSeason = c.nextStartsNewSeason;
    String nextText() {
      if (next == null) return '';
      if (next.isEpisode && next.episode > 0) {
        return i18n.t('player.upNextEpisode', {'episode': '${next.episode}'});
      }
      return i18n.t('player.upNextItem', {'title': next.title});
    }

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
                        if (c.session.mpvConfigured)
                          Tooltip(
                            message: i18n.t('player.hdrHandoff'),
                            child: IconButton(
                              key: const Key('player-hdr-toggle'),
                              onPressed: c.handoffHdr,
                              icon: const Icon(
                                Icons.hdr_on,
                                color: Colors.white70,
                              ),
                            ),
                          ),
                        Tooltip(
                          message: i18n.t(
                            _cinemaMode
                                ? 'player.cinemaOn'
                                : 'player.cinemaOff',
                          ),
                          child: IconButton(
                            key: const Key('player-cinema-toggle'),
                            onPressed: _toggleCinema,
                            icon: Icon(
                              Icons.theaters,
                              color: _cinemaMode
                                  ? const Color(0xFFFFC857)
                                  : Colors.white70,
                            ),
                          ),
                        ),
                        if (_customWindowControls)
                          const SizedBox(width: WindowButtons.width),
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
              if (c.showingNextPrompt || c.showUpNextNotice)
                Positioned(
                  right: 20,
                  bottom: 128,
                  child: Container(
                    key: const Key('player-next-prompt'),
                    width: 340,
                    padding: const EdgeInsets.all(10),
                    decoration: BoxDecoration(
                      color: const Color(0xEE1A1A1A),
                      borderRadius: BorderRadius.circular(14),
                    ),
                    child: Row(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        ClipRRect(
                          borderRadius: BorderRadius.circular(8),
                          child: SizedBox(
                            width: 54,
                            height: 78,
                            child: next?.poster.isNotEmpty == true
                                ? MeowImage(
                                    ref: ImageRef(path: next!.poster),
                                    width: 54,
                                    height: 78,
                                  )
                                : const ColoredBox(
                                    color: Color(0xFF2A2A2A),
                                    child: Icon(
                                      Icons.movie_outlined,
                                      color: Colors.white38,
                                    ),
                                  ),
                          ),
                        ),
                        const SizedBox(width: 10),
                        Expanded(
                          child: Column(
                            mainAxisSize: MainAxisSize.min,
                            crossAxisAlignment: CrossAxisAlignment.start,
                            children: [
                              Text(
                                c.showingNextPrompt
                                    ? nextIsNewSeason
                                        ? i18n.t('player.nextPromptSeason')
                                        : nextIsEpisode
                                            ? i18n.t('player.nextPromptEpisode')
                                            : i18n.t('player.nextPromptItem')
                                    : nextText(),
                                maxLines: 2,
                                overflow: TextOverflow.ellipsis,
                                style: const TextStyle(
                                  color: Colors.white,
                                  fontSize: 13,
                                  fontWeight: FontWeight.w600,
                                ),
                              ),
                              if (next != null && next.title.isNotEmpty) ...[
                                const SizedBox(height: 4),
                                Text(
                                  nextIsNewSeason && c.showingNextPrompt
                                      ? i18n.t('player.nextSeasonInfo', {
                                          'season': '${next.season}',
                                          'episode': '${next.episode}',
                                        })
                                      : nextText(),
                                  maxLines: 2,
                                  overflow: TextOverflow.ellipsis,
                                  style: const TextStyle(
                                    color: Colors.white70,
                                    fontSize: 11,
                                  ),
                                ),
                              ],
                              if (c.showingNextPrompt) ...[
                                const SizedBox(height: 8),
                                Row(
                                  mainAxisSize: MainAxisSize.min,
                                  children: [
                                    TextButton(
                                      key: const Key('player-next-decline'),
                                      onPressed: c.declineNext,
                                      style: TextButton.styleFrom(
                                        padding: const EdgeInsets.symmetric(
                                          horizontal: 8,
                                        ),
                                        minimumSize: const Size(0, 30),
                                        tapTargetSize:
                                            MaterialTapTargetSize.shrinkWrap,
                                      ),
                                      child: Text(
                                        i18n.t('player.nextDecline'),
                                        style: const TextStyle(
                                          color: Colors.white70,
                                          fontSize: 12,
                                        ),
                                      ),
                                    ),
                                    const SizedBox(width: 4),
                                    FilledButton(
                                      key: const Key('player-next-continue'),
                                      onPressed: c.continueNext,
                                      style: FilledButton.styleFrom(
                                        padding: const EdgeInsets.symmetric(
                                          horizontal: 12,
                                        ),
                                        minimumSize: const Size(0, 30),
                                        tapTargetSize:
                                            MaterialTapTargetSize.shrinkWrap,
                                      ),
                                      child: Text(
                                        i18n.t('player.nextContinue'),
                                        style: const TextStyle(fontSize: 12),
                                      ),
                                    ),
                                  ],
                                ),
                              ],
                            ],
                          ),
                        ),
                      ],
                    ),
                  ),
                ),
              // Custom caption buttons for the standalone window on Windows.
              if (_customWindowControls && !_fullscreen)
                Positioned(
                  top: 0,
                  right: 0,
                  child: WindowButtons(overStage: true, height: 34),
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
                          if (c.session.preRoll != null)
                            Padding(
                              padding: const EdgeInsets.only(bottom: 4),
                              child: Row(
                                mainAxisSize: MainAxisSize.min,
                                children: [
                                  Container(
                                    key: const Key('player-preroll-badge'),
                                    padding: const EdgeInsets.symmetric(
                                      horizontal: 10,
                                      vertical: 5,
                                    ),
                                    decoration: BoxDecoration(
                                      color: const Color(0xCC000000),
                                      borderRadius: BorderRadius.circular(999),
                                    ),
                                    child: Text(
                                      i18n.t('player.prerollCount', {
                                        'index': c.session.preRoll!.index,
                                        'total': c.session.preRoll!.total,
                                      }),
                                      style: const TextStyle(
                                        color: Colors.white,
                                        fontSize: 12,
                                      ),
                                    ),
                                  ),
                                  const SizedBox(width: 8),
                                  TextButton(
                                    key: const Key('player-skip-preroll'),
                                    onPressed: c.skipPreRoll,
                                    child: Text(i18n.t('player.skipPreRoll')),
                                  ),
                                ],
                              ),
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
                                  c.paused ? Icons.play_arrow : Icons.pause,
                                  color: Colors.white,
                                  size: 32,
                                ),
                                tooltip: i18n.t(
                                  c.paused ? 'player.play' : 'player.pause',
                                ),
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
                                onPressed: _showSubtitleSheet,
                                icon: const Icon(
                                  Icons.subtitles,
                                  color: Colors.white,
                                ),
                                tooltip: i18n.t('player.subtitles'),
                              ),
                              IconButton(
                                onPressed: c.toggleMute,
                                icon: Icon(
                                  c.volume <= 0
                                      ? Icons.volume_off
                                      : c.volume < 50
                                          ? Icons.volume_down
                                          : Icons.volume_up,
                                  color: Colors.white,
                                ),
                                tooltip: i18n.t(
                                  c.volume <= 0
                                      ? 'player.unmute'
                                      : 'player.mute',
                                ),
                              ),
                              SizedBox(
                                width: 96,
                                child: Slider(
                                  key: const Key('player-volume-slider'),
                                  value: c.volume.clamp(0, 100).toDouble(),
                                  min: 0,
                                  max: 100,
                                  onChanged: (v) => c.setVolume(v),
                                ),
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
