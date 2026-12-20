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
  });

  final PlayerEngine engine;
  final PlaybackSessionClient api;
  final PlaybackSession session;
  final Duration tick;

  Duration position = Duration.zero;
  Duration duration = Duration.zero;
  bool paused = false;
  double volume = 100;
  bool showOsd = true;
  bool loading = true;
  String? error;
  String notice = '';
  bool ended = false;

  bool _started = false;
  bool _disposed = false;
  bool _closed = false;
  bool _ending = false;
  double _preMuteVolume = 100;
  Timer? _ticker;
  Timer? _osdTimer;
  Timer? _noticeTimer;
  StreamSubscription<Duration>? _posSub;
  StreamSubscription<Duration>? _durSub;
  StreamSubscription<bool>? _playingSub;
  StreamSubscription<void>? _completedSub;
  StreamSubscription<String>? _errorSub;

  bool get closed => _closed;

  double get positionSeconds => position.inMilliseconds / 1000;
  double get durationSeconds => duration.inMilliseconds / 1000;

  Future<void> start() async {
    if (_started) return;
    _started = true;
    loading = true;
    _notify();
    try {
      await engine.open(session.mediaUrl, start: session.position);
      if (_closed) return;
      if (session.position > 0) {
        position = Duration(milliseconds: (session.position * 1000).round());
      }
      if (session.duration > 0) {
        duration = Duration(milliseconds: (session.duration * 1000).round());
      }
      _bind();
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
    _errorSub = engine.errorStream.listen((message) {
      if (_closed) return;
      error = message;
      loading = false;
      _notify();
      unawaited(_finish());
    });
  }

  Future<void> _report() async {
    if (_closed || _ending) return;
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
    }
  }

  Future<void> _onCompleted() async {
    if (_closed || _ending) return;
    _ending = true;
    _ticker?.cancel();
    try {
      await api.progress(
        session.id,
        position: durationSeconds > 0 ? durationSeconds : positionSeconds,
        duration: durationSeconds,
        paused: true,
        state: 'ended',
      );
    } on Object {
      // The daemon may already have settled the session.
    }
    ended = true;
    await _finish();
  }

  Future<void> _finish() async {
    if (_closed) return;
    _closed = true;
    _ticker?.cancel();
    _osdTimer?.cancel();
    await _posSub?.cancel();
    await _durSub?.cancel();
    await _playingSub?.cancel();
    await _completedSub?.cancel();
    await _errorSub?.cancel();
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
    _osdTimer?.cancel();
    _noticeTimer?.cancel();
    _posSub?.cancel();
    _durSub?.cancel();
    _playingSub?.cancel();
    _completedSub?.cancel();
    _errorSub?.cancel();
    super.dispose();
  }
}
