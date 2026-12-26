import 'dart:async';
import 'dart:math' as math;
import 'dart:convert';
import 'dart:io';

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
  bool hdrPassthrough = false;
  bool _handingOff = false;
  double volume = 100;
  bool showOsd = true;
  bool loading = true;
  String? error;
  String notice = '';
  bool ended = false;
  List<PlaybackAudioTrack> audioTracks = [];
  List<PlaybackSubtitleTrack> subtitleTracks = [];
  double subtitleDelay = 0;
  SubtitleStyle subtitleStyle = const SubtitleStyle();
  String? activeExternalSubtitle;
  String? activeInternalSubtitle;
  List<ExternalSubtitle> mountedSubtitles = [];
  static String _subtitleKey(String path) {
    final normalized = path.replaceAll('\\', '/');
    return Platform.isWindows ? normalized.toLowerCase() : normalized;
  }

  /// Scanned sidecars plus manually mounted files, deduplicated by path so the
  /// same subtitle can never be mounted/shown twice.
  List<ExternalSubtitle> get allExternalSubtitles {
    final seen = <String>{};
    final out = <ExternalSubtitle>[];
    for (final sub in [...session.externalSubtitles, ...mountedSubtitles]) {
      if (seen.add(_subtitleKey(sub.path))) out.add(sub);
    }
    return out;
  }

  bool _appliedInitialAudio = false;
  String? _failedCodec;
  bool _tracksReady = false;
  SubtitlePref? _pendingSubtitlePref;
  SeriesSubtitlePref? _pendingSeriesPref;
  Timer? _subtitleTracksFallback;
  String _prefKind = 'inner';
  String _prefKey = '';

  bool _started = false;
  bool _disposed = false;
  bool _closed = false;
  bool _ending = false;
  bool _awaitingNext = false;
  bool _nextDeclined = false;
  bool _mediaCompleted = false;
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
  StreamSubscription<List<PlaybackSubtitleTrack>>? _subtitlesSub;

  bool get closed => _closed;

  double get positionSeconds => position.inMilliseconds / 1000;
  double get durationSeconds => duration.inMilliseconds / 1000;

  Future<void> start() async {
    if (_started) return;
    _started = true;
    _mediaCompleted = false;
    _nextDeclined = false;
    hdrPassthrough = session.hdrPassthrough;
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
      _startSubtitleFallback();
      unawaited(_loadSubtitlePrefs());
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
    _subtitlesSub = engine.subtitleTracksStream.listen((tracks) {
      subtitleTracks = tracks;
      if (activeExternalSubtitle == null) {
        for (final t in tracks) {
          if (t.selected) {
            activeInternalSubtitle = t.id;
            break;
          }
        }
      }
      if (!_tracksReady && tracks.isNotEmpty) {
        _markSubtitleTracksReady();
      }
      _notify();
    });
    _errorSub = engine.errorStream.listen((message) {
      if (_closed) return;
      // Missing/unsupported external subtitle files are non-fatal: the movie
      // can still play and the user can pick another subtitle.
      final lower = message.toLowerCase();
      if (lower.contains('can not open external file') ||
          lower.contains('failed to load external subtitle') ||
          lower.contains('sub-add')) {
        return;
      }
      final decoder = RegExp(
        r"Failed to initialize a decoder for codec '([^']+)'",
      ).firstMatch(message);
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

  void _markSubtitleTracksReady() {
    if (_tracksReady) return;
    _tracksReady = true;
    _subtitleTracksFallback?.cancel();
    _subtitleTracksFallback = null;
    final pending = _pendingSubtitlePref;
    final series = _pendingSeriesPref;
    _pendingSubtitlePref = null;
    _pendingSeriesPref = null;
    if (pending != null) {
      unawaited(_applySubtitlePref(pending));
    } else if (series != null) {
      unawaited(_applySeriesPref(series));
    }
  }

  void _startSubtitleFallback() {
    _subtitleTracksFallback?.cancel();
    _subtitleTracksFallback = Timer(const Duration(seconds: 2), () {
      if (!_closed && !_tracksReady) _markSubtitleTracksReady();
    });
  }

  Future<void> _loadSubtitlePrefs() async {
    final pref = await api.subtitlePref(session.itemId);
    if (_closed) return;
    if (pref != null) {
      _prefKind = pref.kind;
      _prefKey = pref.key;
      subtitleDelay = pref.delayMs / 1000;
      await engine.setSubtitleDelay(subtitleDelay);
      if (pref.styleJson.isNotEmpty && pref.styleJson != '{}') {
        try {
          final map = jsonDecode(pref.styleJson);
          if (map is Map) {
            subtitleStyle = SubtitleStyle.fromJson(
              Map<String, dynamic>.from(map),
            );
          }
        } on Object {
          // Ignore a malformed style blob and keep defaults.
        }
      }
      await engine.applySubtitleStyle(subtitleStyle);
      // Wait until the loaded file's tracks are known; setting sid before
      // that is overwritten by mpv's automatic subtitle selection.
      if (_tracksReady) {
        await _applySubtitlePref(pref);
      } else {
        _pendingSubtitlePref = pref;
      }
      return;
    }
    if (session.seriesKey.isEmpty) return;
    final series = await api.seriesSubtitlePref(session.seriesKey);
    if (_closed || series == null || series.language.isEmpty) return;
    if (_tracksReady) {
      await _applySeriesPref(series);
    } else {
      _pendingSeriesPref = series;
    }
  }

  Future<void> _applySubtitlePref(SubtitlePref pref) async {
    if (_closed) return;
    _prefKind = pref.kind;
    _prefKey = pref.key;
    switch (pref.kind) {
      case 'off':
        await engine.disableSubtitle();
        activeExternalSubtitle = null;
        activeInternalSubtitle = null;
      case 'inner':
        PlaybackSubtitleTrack? match;
        for (final t in subtitleTracks) {
          if (t.id == pref.key) {
            match = t;
            break;
          }
        }
        if (match == null && pref.key.startsWith('{')) {
          try {
            final meta = jsonDecode(pref.key);
            if (meta is Map) {
              final title = meta['title']?.toString() ?? '';
              final codec = meta['codec']?.toString() ?? '';
              final lang = meta['language']?.toString() ?? '';
              final id = meta['id']?.toString() ?? '';
              for (final t in subtitleTracks) {
                if (t.id == id) {
                  match = t;
                  break;
                }
              }
              match ??= subtitleTracks
                  .where(
                    (t) =>
                        t.title == title &&
                        t.codec == codec &&
                        t.language == lang,
                  )
                  .firstOrNull;
            }
          } on Object {
            // Legacy plain track id.
          }
        }
        if (match != null) {
          await engine.selectSubtitleTrack(match.id);
          activeInternalSubtitle = match.id;
        } else if (pref.key.isNotEmpty && !pref.key.startsWith('{')) {
          await engine.selectSubtitleTrack(pref.key);
          activeInternalSubtitle = pref.key;
        }
        activeExternalSubtitle = null;
      case 'external':
        ExternalSubtitle? match;
        for (final s in allExternalSubtitles) {
          if (s.path == pref.key) match = s;
        }
        if (match == null &&
            pref.key.isNotEmpty &&
            File(pref.key).existsSync()) {
          final remounted = await api.mountSubtitle(pref.key);
          if (remounted != null) {
            final key = _subtitleKey(remounted.path);
            if (!allExternalSubtitles.any((s) => _subtitleKey(s.path) == key)) {
              mountedSubtitles = [...mountedSubtitles, remounted];
            }
            match = remounted;
          }
        }
        if (match != null) {
          await engine.selectExternalSubtitle(
            match.cachePath,
            title: match.title,
            language: match.language,
          );
          activeExternalSubtitle = match.path;
          activeInternalSubtitle = null;
        }
    }
    _notify();
  }

  Future<void> _applySeriesPref(SeriesSubtitlePref series) async {
    if (_closed || series.language.isEmpty) return;
    final lang = series.language.toLowerCase();
    bool matches(String value) => value.toLowerCase().startsWith(lang);
    for (final s in allExternalSubtitles) {
      if (matches(s.language) &&
          (!series.preferAss || s.path.toLowerCase().endsWith('.ass'))) {
        await _selectExternal(s, save: false);
        return;
      }
    }
    for (final t in subtitleTracks) {
      if (matches(t.language)) {
        await _selectInternal(t, save: false);
        return;
      }
    }
  }

  Future<void> _selectInternal(
    PlaybackSubtitleTrack track, {
    bool save = true,
  }) async {
    await engine.selectSubtitleTrack(track.id);
    activeInternalSubtitle = track.id;
    activeExternalSubtitle = null;
    _prefKind = 'inner';
    _prefKey = jsonEncode({
      'id': track.id,
      'title': track.title,
      'language': track.language,
      'codec': track.codec,
    });
    _notify();
    if (save) {
      await api.saveSubtitlePref(
        session.itemId,
        kind: 'inner',
        key: track.id,
        delayMs: (subtitleDelay * 1000).round(),
        styleJson: jsonEncode(subtitleStyle.toJson()),
      );
      await _saveSeriesLanguage(track.language, preferAss: false);
    }
  }

  Future<void> selectInternalSubtitle(String id) async {
    for (final t in subtitleTracks) {
      if (t.id == id) {
        await _selectInternal(t);
        return;
      }
    }
  }

  Future<void> _selectExternal(ExternalSubtitle sub, {bool save = true}) async {
    await engine.selectExternalSubtitle(
      sub.cachePath,
      title: sub.title,
      language: sub.language,
    );
    activeExternalSubtitle = sub.path;
    activeInternalSubtitle = null;
    _prefKind = 'external';
    _prefKey = sub.path;
    _notify();
    if (save) {
      await api.saveSubtitlePref(
        session.itemId,
        kind: 'external',
        key: sub.path,
        delayMs: (subtitleDelay * 1000).round(),
        styleJson: jsonEncode(subtitleStyle.toJson()),
      );
      await _saveSeriesLanguage(
        sub.language,
        preferAss: sub.path.toLowerCase().endsWith('.ass'),
      );
    }
  }

  Future<void> selectExternalSubtitle(ExternalSubtitle sub) =>
      _selectExternal(sub);

  /// Manually mounts an arbitrary local subtitle file and switches to it.
  /// Mounting a file that is already in the list (scanned sidecar or a
  /// previous manual mount) selects the existing entry instead of duplicating.
  Future<bool> mountSubtitle(String path) async {
    final key = _subtitleKey(path);
    for (final existing in allExternalSubtitles) {
      if (_subtitleKey(existing.path) == key) {
        await _selectExternal(existing);
        _showNotice(
          '已选择字幕：${existing.title.isNotEmpty ? existing.title : existing.path}',
        );
        return true;
      }
    }
    final sub = await api.mountSubtitle(path);
    if (sub == null || _closed) {
      _showNotice('挂载字幕失败');
      return false;
    }
    final subKey = _subtitleKey(sub.path);
    final existingScanned = session.externalSubtitles
        .where((s) => _subtitleKey(s.path) == subKey)
        .firstOrNull;
    if (existingScanned != null) {
      await _selectExternal(existingScanned);
      _showNotice(
        '已选择字幕：${existingScanned.title.isNotEmpty ? existingScanned.title : existingScanned.path}',
      );
      return true;
    }
    mountedSubtitles = [
      ...mountedSubtitles.where((s) => _subtitleKey(s.path) != subKey),
      sub,
    ];
    await _selectExternal(sub);
    _showNotice('已挂载字幕：${sub.title.isNotEmpty ? sub.title : sub.path}');
    return true;
  }

  Future<void> disableSubtitles() async {
    await engine.disableSubtitle();
    activeExternalSubtitle = null;
    activeInternalSubtitle = null;
    _prefKind = 'off';
    _prefKey = '';
    _notify();
    await api.saveSubtitlePref(
      session.itemId,
      kind: 'off',
      key: '',
      delayMs: (subtitleDelay * 1000).round(),
      styleJson: jsonEncode(subtitleStyle.toJson()),
    );
  }

  Future<void> setSubtitleDelay(double seconds) async {
    subtitleDelay = seconds;
    await engine.setSubtitleDelay(seconds);
    _notify();
    await _saveCurrentSubtitlePref();
  }

  Future<void> applySubtitleStyle(SubtitleStyle style) async {
    subtitleStyle = style;
    await engine.applySubtitleStyle(style);
    _notify();
    await _saveCurrentSubtitlePref();
  }

  Future<void> _saveCurrentSubtitlePref() => api.saveSubtitlePref(
    session.itemId,
    kind: _prefKind,
    key: _prefKey,
    delayMs: (subtitleDelay * 1000).round(),
    styleJson: jsonEncode(subtitleStyle.toJson()),
  );

  Future<void> _saveSeriesLanguage(
    String language, {
    required bool preferAss,
  }) async {
    if (session.seriesKey.isEmpty || language.isEmpty) return;
    await api.saveSeriesSubtitlePref(
      session.seriesKey,
      language: language,
      preferAss: preferAss,
    );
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
    if (_closed || _ending || _awaitingNext || _mediaCompleted) return;
    _mediaCompleted = true;
    _ending = true;
    _ticker?.cancel();
    final atEnd = durationSeconds > 0 ? durationSeconds : positionSeconds;
    // Ask before switching when auto-next is off, and always at a season
    // boundary. Cinema pre-roll clips advance through their own sequence.
    final askNext = !session.isPreRoll &&
        hasNext &&
        (!session.autoNext || nextStartsNewSeason);
    if (askNext) {
      _ending = false;
      if (_nextDeclined) {
        ended = true;
        await _finish();
        return;
      }
      _awaitingNext = true;
      _notify();
      return;
    }
    if (!session.autoNext && !session.isPreRoll) {
      _ending = false;
      ended = true;
      await _finish();
      return;
    }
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

  /// True in the last 30 seconds (or last 10% for short clips) of the item.
  bool get isNearEnd {
    if (durationSeconds <= 0) return false;
    final remaining = durationSeconds - positionSeconds;
    final window = math.min(30.0, durationSeconds * 0.1);
    return remaining <= window;
  }

  /// True when the "continue next episode?" prompt should be visible: either
  /// near the end of the current item or once it has completed.
  bool get showingNextPrompt {
    if (_closed || _nextDeclined) return false;
    if (_awaitingNext) return true;
    return !session.isPreRoll &&
        hasNext &&
        session.next != null &&
        isNearEnd &&
        (!session.autoNext || nextStartsNewSeason);
  }

  /// True when the next queue item begins a later season; the player asks
  /// before crossing that boundary even when auto-next is enabled.
  bool get nextStartsNewSeason {
    final n = session.next;
    return n != null &&
        n.isEpisode &&
        n.season > 0 &&
        n.season > session.season;
  }

  /// True near the end of the current item when auto-next will switch.
  bool get showUpNextNotice =>
      session.autoNext &&
      hasNext &&
      session.next != null &&
      !nextStartsNewSeason &&
      !session.isPreRoll &&
      !_awaitingNext &&
      isNearEnd;

  Future<void> next() => _advance(1);
  Future<void> previous() => _advance(-1);

  /// Confirms the end-of-episode prompt and starts the next queue item.
  Future<void> continueNext() async {
    if (_closed) return;
    await _advance(1);
  }

  /// Declines the end-of-episode prompt. If the current item is still
  /// playing, let it finish; once it has ended, close the playback session.
  Future<void> declineNext() async {
    if (_closed) return;
    _nextDeclined = true;
    _awaitingNext = false;
    if (_mediaCompleted) {
      ended = true;
      _notify();
      await _finish();
      return;
    }
    _notify();
  }

  Future<void> _advance(int delta) async {
    if (_closed || _ending) return;
    if (delta > 0 && !hasNext) return;
    if (delta < 0 && !hasPrevious) return;
    _awaitingNext = false;
    _nextDeclined = false;
    _mediaCompleted = false;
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
    _awaitingNext = false;
    _nextDeclined = false;
    _mediaCompleted = false;
    _appliedInitialAudio = false;
    _failedCodec = null;
    _tracksReady = false;
    _subtitleTracksFallback?.cancel();
    _subtitleTracksFallback = null;
    _pendingSubtitlePref = null;
    _pendingSeriesPref = null;
    audioTracks = [];
    subtitleTracks = [];
    mountedSubtitles = [];
    activeExternalSubtitle = null;
    activeInternalSubtitle = null;
    _prefKind = 'inner';
    _prefKey = '';
    subtitleDelay = 0;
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
      _startSubtitleFallback();
      unawaited(_loadSubtitlePrefs());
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

  /// Skips the remaining cinema pre-roll clips and switches to the feature.
  Future<void> skipPreRoll() async {
    if (_closed || _ending) return;
    _ending = true;
    PlaybackSession? next;
    try {
      next = await api.skipPreRoll(session.id);
    } on Object {
      next = null;
    }
    if (_closed) return;
    _ending = false;
    if (next != null) {
      await _switchTo(next);
    }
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
    _subtitleTracksFallback?.cancel();
    _subtitleTracksFallback?.cancel();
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
    unawaited(_subtitlesSub?.cancel() ?? Future<void>.value());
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

  /// Hands the current position to external mpv with HDR passthrough and
  /// closes the embedded player once the external process takes over.
  Future<void> handoffHdr() async {
    if (_closed || _handingOff) return;
    _handingOff = true;
    try {
      await api.handoffHdr(
        session.id,
        position: positionSeconds,
        duration: durationSeconds,
      );
    } on Object catch (error) {
      _handingOff = false;
      _showNotice('启动 HDR 播放失败：$error');
      _notify();
      return;
    }
    _handingOff = false;
    hdrPassthrough = true;
    ended = true;
    _notify();
    await _finish();
  }

  Future<void> togglePlay() async {
    if (_closed || _awaitingNext) return;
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

  Future<void> seekBy(double seconds) => seekTo(positionSeconds + seconds);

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
    _subtitleTracksFallback?.cancel();
    _subtitleTracksFallback?.cancel();
    _osdTimer?.cancel();
    _noticeTimer?.cancel();
    _posSub?.cancel();
    _durSub?.cancel();
    _playingSub?.cancel();
    _completedSub?.cancel();
    _errorSub?.cancel();
    _tracksSub?.cancel();
    _subtitlesSub?.cancel();
    super.dispose();
  }
}
