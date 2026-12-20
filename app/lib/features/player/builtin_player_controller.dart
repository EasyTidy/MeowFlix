import 'dart:async';

import 'package:flutter/foundation.dart';

import '../../core/player/playback_api.dart';
import '../../core/player/playback_session.dart';
import 'player_engine.dart';

/// Owns one built-in playback session: opens the engine, reports progress to
/// the daemon, applies skip decisions and settles the session on close.
class BuiltinPlayerController extends ChangeNotifier {
  BuiltinPlayerController({
    required this.engine,
    required this.api,
    required this.session,
    this.tick = const Duration(seconds: 1),
    this.openTimeout = const Duration(seconds: 15),
  });

  final PlayerEngine engine;
  final PlaybackSessionClient api;
  PlaybackSession session;
  final Duration tick;
  final Duration openTimeout;

  Duration position = Duration.zero;
  Duration duration = Duration.zero;
  bool paused = false;
  double volume = 100;
  bool showOsd = true;
  bool loading = true;
  String? error;
  String notice = '';
  bool ended = false;
  List<PlaybackAudioTrack> audioTracks = [];
  bool _appliedInitialAudio = false;
  String? _failedCodec;

  bool _started = false;
  bool _disposed = false;
  bool _closed = false;
  bool _ending = false;
  bool _reporting = false;
  double _preMuteVolume = 100;
  Timer? _ticker;
  Timer? _openTimer;
  Timer? _osdTimer;
  Timer? _noticeTimer;
  StreamSubscription<Duration>? _posSub;
  StreamSubscription<Duration>? _durSub;
  StreamSubscription<bool>? _playingSub;
  StreamSubscription<void>? _completedSub;
  StreamSubscription<String>? _errorSub;
  StreamSubscription<List<PlaybackAudioTrack>>? _tracksSub;

  bool get closed => _closed;

  double get positionSeconds => position.inMilliseconds / 1000;
  double get durationSeconds => duration.inMilliseconds / 1000;

  Future<void> start() async {
    if (_started) return;
    _started = true;
    loading = true;
    _notify();
    // media_kit reports open failures asynchronously on the error stream, so
    // subscribe before opening; otherwise the error can arrive while unbound
    // and be dropped by the broadcast stream.
    _bind();
    _openTimer = Timer(openTimeout, () {
      if (_closed || !loading) return;
      error = 'Open timed out';
      loading = false;
      _notify();
      unawaited(_finish());
    });
    try {
      await engine.open(session.mediaUrl, start: session.position);
      _openTimer?.cancel();
      if (_closed) return;
      if (session.position > 0) {
        position = Duration(milliseconds: (session.position * 1000).round());
      }
      if (session.duration > 0) {
        duration = Duration(milliseconds: (session.duration * 1000).round());
      }
      _ticker = Timer.periodic(tick, (_) => _report());
      loading = false;
      _showOsdThenHide();
      _notify();
    } on Object catch (e) {
      _openTimer?.cancel();
      if (_closed) return;
      error = '$e';
      loading = false;
      _notify();
      await _finish();
    }
  }

  void _bind() {
    _posSub = engine.positionStream.listen((d) {
      position = d;
      _notify();
    });
    _durSub = engine.durationStream.listen((d) {
      duration = d;
      _notify();
    });
    _playingSub = engine.playingStream.listen((playing) {
      paused = !playing;
      _notify();
    });
    _completedSub = engine.completedStream.listen((_) => _onCompleted());
    _tracksSub = engine.audioTracksStream.listen((tracks) {
      audioTracks = tracks;
      if (_failedCodec != null && _applyAudioFallback()) {
        _notify();
        return;
      }
      final wanted = session.audioTrack;
      if (!_appliedInitialAudio && wanted > 0 && tracks.isNotEmpty) {
        _appliedInitialAudio = true;
        final index = wanted - 1;
        if (index >= 0 && index < tracks.length) {
          unawaited(selectAudioTrack(tracks[index].id));
        }
      }
      _notify();
    });
    _errorSub = engine.errorStream.listen((message) {
      if (_closed) return;
      final decoder =
          RegExp(r"Failed to initialize a decoder for codec '([^']+)'")
              .firstMatch(message);
      if (decoder != null) {
        _failedCodec = decoder.group(1)!.toLowerCase();
        if (_applyAudioFallback()) return;
        if (audioTracks.isNotEmpty) _failOpen(message);
        return;
      }
      _failOpen(message);
    });
  }

  /// TrueHD/DTS-HD streams can be unsupported by the bundled libmpv build.
  /// Switch to another decodable audio track instead of ending playback.
  bool _applyAudioFallback() {
    final failed = _failedCodec;
    if (failed == null) return false;
    PlaybackAudioTrack? alt;
    for (final t in audioTracks) {
      final codec = t.codec.toLowerCase();
      if (codec.isEmpty || codec == failed) continue;
      if (!t.selected) {
        alt = t;
        break;
      }
      alt ??= t;
    }
    if (alt == null) return false;
    _failedCodec = null;
    final label = alt.title.isNotEmpty
        ? alt.title
        : (alt.language.isNotEmpty ? alt.language : 'Audio ${alt.id}');
    unawaited(selectAudioTrack(alt.id));
    _showNotice('已切换到音轨：$label');
    return true;
  }

  void _failOpen(String message) {
    error = message;
    loading = false;
    _notify();
    unawaited(_finish());
  }

  Future<void> _report() async {
    if (_closed || _ending || _reporting) return;
    _reporting = true;
    try {
      final result = await api.progress(
        session.id,
        position: positionSeconds,
        duration: durationSeconds,
        paused: paused,
      );
      if (_closed || result.skip == null) return;
      final skip = result.skip!;
      await engine.seek(Duration(milliseconds: (skip.seekTo * 1000).round()));
      if (skip.notify.isNotEmpty) _showNotice(skip.notify);
    } on Object {
      // Progress ticks are best-effort; the next tick retries.
    } finally {
      _reporting = false;
    }
  }

  Future<void> _onCompleted() async {
    if (_closed || _ending) return;
    _ending = true;
    _ticker?.cancel();
    final atEnd = durationSeconds > 0 ? durationSeconds : positionSeconds;
    PlaybackSession? next;
    try {
      next = await api.advance(
        session.id,
        delta: 1,
        position: atEnd,
        duration: durationSeconds,
      );
    } on Object {
      next = null;
    }
    if (_closed) return;
    if (next != null) {
      _ending = false;
      await _switchTo(next);
      return;
    }
    ended = true;
    await _finish();
  }

  bool get hasNext =>
      session.queueLen > 0 && session.queueIndex + 1 < session.queueLen;
  bool get hasPrevious => session.queueIndex > 0;

  Future<void> next() => _advance(1);
  Future<void> previous() => _advance(-1);

  Future<void> _advance(int delta) async {
    if (_closed || _ending) return;
    if (delta > 0 && !hasNext) return;
    if (delta < 0 && !hasPrevious) return;
    _ending = true;
    PlaybackSession? next;
    try {
      next = await api.advance(
        session.id,
        delta: delta,
        position: positionSeconds,
        duration: durationSeconds,
      );
    } on Object {
      next = null;
    }
    if (_closed) return;
    _ending = false;
    if (next == null) {
      if (delta > 0) {
        ended = true;
        await _finish();
      }
      return;
    }
    await _switchTo(next);
  }

  Future<void> _switchTo(PlaybackSession next) async {
    session = next;
    _appliedInitialAudio = false;
    _failedCodec = null;
    audioTracks = [];
    position = Duration(milliseconds: (next.position * 1000).round());
    duration = next.duration > 0
        ? Duration(milliseconds: (next.duration * 1000).round())
        : Duration.zero;
    error = null;
    notice = '';
    loading = true;
    ended = false;
    _ticker?.cancel();
    _notify();
    try {
      await engine.open(next.mediaUrl, start: next.position);
      if (_closed) return;
      _ticker = Timer.periodic(tick, (_) => _report());
      loading = false;
      _showOsdThenHide();
      _notify();
    } on Object catch (e) {
      error = '$e';
      loading = false;
      _notify();
      await _finish();
    }
  }

  Future<void> skip(String kind) async {
    if (_closed) return;
    final action = await api.skip(session.id, kind);
    if (action == null || _closed) return;
    await seekTo(action.seekTo);
    if (action.notify.isNotEmpty) _showNotice(action.notify);
  }

  List<PlaybackChapter> get chapters => session.chapters;

  int get currentChapter {
    final pos = positionSeconds;
    var index = -1;
    for (var i = 0; i < session.chapters.length; i++) {
      if (session.chapters[i].start <= pos) index = i;
    }
    return index;
  }

  Future<void> jumpToChapter(int index) async {
    if (index < 0 || index >= session.chapters.length) return;
    await seekTo(session.chapters[index].start);
  }

  Future<void> selectAudioTrack(int id) async {
    await engine.selectAudioTrack(id);
    audioTracks = [
      for (final t in audioTracks)
        PlaybackAudioTrack(
          id: t.id,
          title: t.title,
          language: t.language,
          selected: t.id == id,
        ),
    ];
    _notify();
  }

  Future<void> _finish() async {
    if (_closed) return;
    _closed = true;
    _ticker?.cancel();
    _openTimer?.cancel();
    _osdTimer?.cancel();
    // Do not await subscription teardown: cancelling a broadcast
    // subscription can complete on a later turn, and the daemon stop below
    // must go out promptly.
    unawaited(_posSub?.cancel() ?? Future<void>.value());
    unawaited(_durSub?.cancel() ?? Future<void>.value());
    unawaited(_playingSub?.cancel() ?? Future<void>.value());
    unawaited(_completedSub?.cancel() ?? Future<void>.value());
    unawaited(_errorSub?.cancel() ?? Future<void>.value());
    unawaited(_tracksSub?.cancel() ?? Future<void>.value());
    try {
      await api.stop(
        session.id,
        position: positionSeconds,
        duration: durationSeconds,
      );
    } on Object {
      // Stop is idempotent on the daemon; a network error must not keep the
      // page from closing.
    }
    try {
      await engine.dispose();
    } on Object {
      // Engine teardown errors are not actionable for the user.
    }
    _notify();
  }

  /// Settles the session and releases the engine (idempotent).
  Future<void> close() => _finish();

  Future<void> togglePlay() async {
    if (_closed) return;
    if (paused) {
      await engine.play();
      paused = false;
    } else {
      await engine.pause();
      paused = true;
    }
    _showOsdThenHide();
    _notify();
  }

  Future<void> seekBy(double seconds) =>
      seekTo(positionSeconds + seconds);

  Future<void> seekTo(double seconds) async {
    if (_closed) return;
    var target = seconds;
    if (target < 0) target = 0;
    final max = durationSeconds;
    if (max > 0 && target > max) target = max;
    position = Duration(milliseconds: (target * 1000).round());
    await engine.seek(position);
    _showOsdThenHide();
    _notify();
  }

  Future<void> setVolume(double value) async {
    if (_closed) return;
    final v = value.clamp(0.0, 100.0).toDouble();
    volume = v;
    await engine.setVolume(v);
    _notify();
  }

  Future<void> toggleMute() async {
    if (volume > 0) {
      _preMuteVolume = volume;
      await setVolume(0);
    } else {
      await setVolume(_preMuteVolume <= 0 ? 100 : _preMuteVolume);
    }
  }

  void _showNotice(String text) {
    notice = text;
    _notify();
    _noticeTimer?.cancel();
    _noticeTimer = Timer(const Duration(seconds: 2), () {
      notice = '';
      _notify();
    });
  }

  void _showOsdThenHide() {
    showOsd = true;
    _osdTimer?.cancel();
    _osdTimer = Timer(const Duration(seconds: 3), () {
      showOsd = false;
      _notify();
    });
  }

  void wakeOsd() {
    if (!_closed) _showOsdThenHide();
  }

  void _notify() {
    if (!_disposed) notifyListeners();
  }

  @override
  void dispose() {
    _disposed = true;
    _ticker?.cancel();
    _openTimer?.cancel();
    _osdTimer?.cancel();
    _noticeTimer?.cancel();
    _posSub?.cancel();
    _durSub?.cancel();
    _playingSub?.cancel();
    _completedSub?.cancel();
    _errorSub?.cancel();
    _tracksSub?.cancel();
    super.dispose();
  }
}
