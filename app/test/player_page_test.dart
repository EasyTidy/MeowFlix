import 'dart:async';

import 'package:material_ui/material_ui.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:meowflix_ui/bootstrap/bootstrap.dart';
import 'package:meowflix_ui/core/api/api_client.dart';
import 'package:meowflix_ui/core/providers.dart';
import 'package:meowflix_ui/core/player/playback_api.dart';
import 'package:meowflix_ui/core/player/playback_session.dart';
import 'package:meowflix_ui/features/player/builtin_player_controller.dart';
import 'package:meowflix_ui/features/player/player_engine.dart';
import 'package:meowflix_ui/features/player/player_page.dart';

class FakePlayerEngine implements PlayerEngine {
  final _position = StreamController<Duration>.broadcast();
  final _duration = StreamController<Duration>.broadcast();
  final _playing = StreamController<bool>.broadcast();
  final _completed = StreamController<void>.broadcast();
  final _error = StreamController<String>.broadcast();
  final _audio = StreamController<List<PlaybackAudioTrack>>.broadcast();
  final _subtitle = StreamController<List<PlaybackSubtitleTrack>>.broadcast();

  bool openFails = false;
  bool emitErrorOnOpen = false;
  Completer<void>? openGate;
  String? openedPath;
  double? openedStart;
  Duration? seeked;
  double? volume;
  int playCalls = 0;
  int pauseCalls = 0;
  int disposeCalls = 0;

  void emitPosition(Duration d) => _position.add(d);
  void emitDuration(Duration d) => _duration.add(d);
  void emitPlaying(bool p) => _playing.add(p);
  void emitCompleted() => _completed.add(null);
  void emitError(String message) => _error.add(message);
  void emitAudioTracks(List<PlaybackAudioTrack> tracks) => _audio.add(tracks);
  int? selectedAudio;
  String? selectedSubtitle;
  String? externalSubtitle;
  bool subtitleDisabled = false;
  double? subtitleDelay;
  SubtitleStyle? appliedSubtitleStyle;
  void emitSubtitleTracks(List<PlaybackSubtitleTrack> tracks) =>
      _subtitle.add(tracks);

  @override
  Stream<Duration> get positionStream => _position.stream;
  @override
  Stream<Duration> get durationStream => _duration.stream;
  @override
  Stream<bool> get playingStream => _playing.stream;
  @override
  Stream<void> get completedStream => _completed.stream;
  @override
  Stream<String> get errorStream => _error.stream;
  @override
  Stream<List<PlaybackAudioTrack>> get audioTracksStream => _audio.stream;
  @override
  Stream<List<PlaybackSubtitleTrack>> get subtitleTracksStream =>
      _subtitle.stream;

  @override
  Widget buildVideo() => const SizedBox(key: Key('fake-video'));

  @override
  Future<void> open(String path, {double start = 0}) async {
    if (openFails) throw Exception('cannot open media');
    if (openGate != null) await openGate!.future;
    openedPath = path;
    openedStart = start;
    if (emitErrorOnOpen) _error.add('cannot decode');
  }

  @override
  Future<void> play() async => playCalls++;
  @override
  Future<void> pause() async => pauseCalls++;
  @override
  Future<void> seek(Duration position) async => seeked = position;
  @override
  Future<void> setVolume(double v) async => volume = v;
  @override
  Future<void> selectAudioTrack(int id) async => selectedAudio = id;
  @override
  Future<void> selectSubtitleTrack(String id) async => selectedSubtitle = id;
  @override
  Future<void> selectExternalSubtitle(
    String path, {
    String title = '',
    String language = '',
  }) async {
    externalSubtitle = path;
  }

  @override
  Future<void> disableSubtitle() async => subtitleDisabled = true;
  @override
  Future<void> setSubtitleDelay(double seconds) async =>
      subtitleDelay = seconds;
  @override
  Future<void> applySubtitleStyle(SubtitleStyle style) async =>
      appliedSubtitleStyle = style;
  @override
  Future<void> dispose() async {
    disposeCalls++;
  }
}

class FakePlaybackClient implements PlaybackSessionClient {
  final progressCalls = <Map<String, Object>>[];
  int stopCalls = 0;
  PlaybackProgressResult result = const PlaybackProgressResult();

  @override
  Future<PlaybackProgressResult> progress(
    String id, {
    required double position,
    required double duration,
    required bool paused,
    String state = 'playing',
  }) async {
    progressCalls.add({
      'id': id,
      'position': position,
      'duration': duration,
      'paused': paused,
      'state': state,
    });
    return result;
  }

  @override
  Future<void> stop(
    String id, {
    double position = 0,
    double duration = 0,
  }) async {
    stopCalls++;
  }

  @override
  Future<PlaybackSession?> advance(
    String id, {
    required int delta,
    required double position,
    required double duration,
  }) async {
    advanceCalls.add({
      'delta': delta,
      'position': position,
      'duration': duration,
    });
    return nextSession;
  }

  @override
  Future<PlaybackSkipAction?> skip(String id, String kind) async => skipResult;

  PlaybackSession? skipPreRollResult;
  int skipPreRollCalls = 0;

  @override
  Future<PlaybackSession> skipPreRoll(String id) async {
    skipPreRollCalls++;
    return skipPreRollResult ?? _session;
  }

  final advanceCalls = <Map<String, Object>>[];
  PlaybackSession? nextSession;
  PlaybackSkipAction? skipResult;
  int subtitlePrefCalls = 0;
  final savedSubtitlePrefs = <Map<String, Object>>[];
  final savedSeriesPrefs = <Map<String, Object>>[];

  @override
  Future<SubtitlePref?> subtitlePref(int itemId) async {
    subtitlePrefCalls++;
    return null;
  }

  @override
  Future<void> saveSubtitlePref(
    int itemId, {
    required String kind,
    required String key,
    required int delayMs,
    required String styleJson,
  }) async {
    savedSubtitlePrefs.add({
      'item': itemId,
      'kind': kind,
      'key': key,
      'delayMs': delayMs,
      'style': styleJson,
    });
  }

  @override
  Future<SeriesSubtitlePref?> seriesSubtitlePref(String seriesKey) async =>
      null;

  @override
  Future<void> saveSeriesSubtitlePref(
    String seriesKey, {
    required String language,
    required bool preferAss,
  }) async {
    savedSeriesPrefs.add({
      'series': seriesKey,
      'language': language,
      'preferAss': preferAss,
    });
  }

  ExternalSubtitle? mountResult;
  @override
  Future<ExternalSubtitle?> mountSubtitle(String path) async => mountResult;
}

const _session = PlaybackSession(
  id: 's1',
  itemId: 7,
  title: '测试电影',
  mediaUrl: '/m.mkv',
  position: 12,
  duration: 0,
  paused: false,
  player: 'builtin',
  queueLen: 1,
  queueIndex: 0,
);

BuiltinPlayerController _controller(
  FakePlayerEngine engine,
  FakePlaybackClient api, {
  Duration openTimeout = const Duration(seconds: 15),
  PlaybackSession session = _session,
}) => BuiltinPlayerController(
  engine: engine,
  api: api,
  session: session,
  tick: const Duration(milliseconds: 10),
  openTimeout: openTimeout,
);

const _subtitleSession = PlaybackSession(
  id: 's1',
  itemId: 7,
  title: '测试电影',
  mediaUrl: '/m.mkv',
  position: 0,
  duration: 0,
  paused: false,
  player: 'builtin',
  queueLen: 1,
  queueIndex: 0,
  seriesKey: 's:1',
  externalSubtitles: [
    ExternalSubtitle(
      path: '/dir/Movie.zh.srt',
      cachePath: '/cache/utf8.srt',
      language: 'zh',
    ),
  ],
);

const _queueSession = PlaybackSession(
  id: 's1',
  itemId: 7,
  title: '测试电影',
  mediaUrl: '/m.mkv',
  position: 0,
  duration: 0,
  paused: false,
  player: 'builtin',
  queueLen: 2,
  queueIndex: 0,
);

const _nextSession = PlaybackSession(
  id: 's1',
  itemId: 8,
  title: '下一集',
  mediaUrl: '/n.mkv',
  position: 0,
  duration: 0,
  paused: false,
  player: 'builtin',
  queueLen: 2,
  queueIndex: 1,
  chapters: [
    PlaybackChapter(start: 0, end: 20, title: 'OP'),
    PlaybackChapter(start: 20, end: 100, title: 'Main'),
  ],
  audioTrack: 2,
);

Widget _app(Widget home) {
  final client = ApiClient(baseUrl: 'http://test/', language: 'zh');
  final session = Session(
    client: client,
    baseUrl: 'http://test/',
    apiLevel: 1,
    configPath: '',
  );
  return ProviderScope(
    overrides: [sessionProvider.overrideWithValue(session)],
    child: MaterialApp(home: home),
  );
}

void main() {
  test('opens the session and reports progress on ticks', () async {
    final engine = FakePlayerEngine();
    final api = FakePlaybackClient();
    final c = _controller(engine, api);
    await c.start();
    expect(engine.openedPath, '/m.mkv');
    expect(engine.openedStart, 12);
    engine.emitPosition(const Duration(seconds: 20));
    engine.emitDuration(const Duration(seconds: 100));
    await Future<void>.delayed(const Duration(milliseconds: 35));
    expect(api.progressCalls, isNotEmpty);
    final last = api.progressCalls.last;
    expect(last['id'], 's1');
    expect(last['position'], 20.0);
    expect(last['duration'], 100.0);
    await c.close();
  });

  test('applies a skip action returned by progress', () async {
    final engine = FakePlayerEngine();
    final api = FakePlaybackClient()
      ..result = const PlaybackProgressResult(
        skip: PlaybackSkipAction(kind: 'intro', seekTo: 90, notify: '跳过片头'),
      );
    final c = _controller(engine, api);
    await c.start();
    await Future<void>.delayed(const Duration(milliseconds: 25));
    expect(engine.seeked, const Duration(seconds: 90));
    expect(c.notice, '跳过片头');
    await c.close();
  });

  test('close calls stop once and disposes the engine once', () async {
    final engine = FakePlayerEngine();
    final api = FakePlaybackClient();
    final c = _controller(engine, api);
    await c.start();
    await c.close();
    await c.close();
    expect(api.stopCalls, 1);
    expect(engine.disposeCalls, 1);
  });

  test('completion advances then closes when the queue is done', () async {
    final engine = FakePlayerEngine();
    final api = FakePlaybackClient();
    final c = _controller(engine, api);
    await c.start();
    engine.emitPosition(const Duration(seconds: 99));
    engine.emitDuration(const Duration(seconds: 100));
    engine.emitCompleted();
    await Future<void>.delayed(const Duration(milliseconds: 20));
    expect(api.advanceCalls.single['delta'], 1);
    expect(api.advanceCalls.single['position'], 100.0);
    expect(api.stopCalls, 1);
    expect(engine.disposeCalls, 1);
  });

  test('an open failure stores an error and settles the session', () async {
    final engine = FakePlayerEngine()..openFails = true;
    final api = FakePlaybackClient();
    final c = _controller(engine, api);
    await c.start();
    expect(c.error, contains('cannot open media'));
    expect(api.stopCalls, 1);
    expect(engine.disposeCalls, 1);
    await c.close();
    expect(api.stopCalls, 1);
  });

  test(
    'an engine error during open is reported and settles the session',
    () async {
      final engine = FakePlayerEngine()..emitErrorOnOpen = true;
      final api = FakePlaybackClient();
      final c = _controller(engine, api);
      await c.start();
      await Future<void>.delayed(const Duration(milliseconds: 20));
      expect(c.error, contains('cannot decode'));
      expect(api.stopCalls, 1);
      expect(engine.disposeCalls, 1);
      expect(c.closed, isTrue);
      await c.close();
      expect(api.stopCalls, 1);
    },
  );

  test(
    'an open that never completes times out and settles the session',
    () async {
      final engine = FakePlayerEngine()..openGate = Completer<void>();
      final api = FakePlaybackClient();
      final c = _controller(
        engine,
        api,
        openTimeout: const Duration(milliseconds: 10),
      );
      unawaited(c.start());
      await Future<void>.delayed(const Duration(milliseconds: 35));
      expect(c.error, contains('timed out'));
      expect(c.loading, isFalse);
      expect(api.stopCalls, 1);
      expect(engine.disposeCalls, 1);
      engine.openGate!.complete();
    },
  );

  test(
    'manual subtitle mount does not duplicate an existing sidecar',
    () async {
      final engine = FakePlayerEngine();
      final api = FakePlaybackClient()
        ..mountResult = const ExternalSubtitle(
          path: '/dir/Movie.zh.srt',
          cachePath: '/cache/movie.utf8.srt',
          language: 'zh',
        );
      final c = _controller(engine, api, session: _subtitleSession);
      await c.start();
      // The session already lists /dir/Movie.zh.srt as a sidecar.
      await c.mountSubtitle('/dir/Movie.zh.srt');
      expect(
        c.allExternalSubtitles
            .where((s) => s.path == '/dir/Movie.zh.srt')
            .length,
        1,
      );
      expect(c.mountedSubtitles, isEmpty);
      await c.close();
    },
  );

  test(
    'manual subtitle mount selects cached file and saves preference',
    () async {
      final engine = FakePlayerEngine();
      final api = FakePlaybackClient()
        ..mountResult = const ExternalSubtitle(
          path: '/manual/Movie.zh.srt',
          cachePath: '/cache/manual.utf8.srt',
          language: 'zh',
        );
      final c = _controller(engine, api);
      await c.start();
      final ok = await c.mountSubtitle('/manual/Movie.zh.srt');
      expect(ok, isTrue);
      expect(engine.externalSubtitle, '/cache/manual.utf8.srt');
      expect(
        c.allExternalSubtitles.any((s) => s.path == '/manual/Movie.zh.srt'),
        isTrue,
      );
      expect(api.savedSubtitlePrefs.last['kind'], 'external');
      await c.close();
    },
  );

  test(
    'subtitle track selection, delay and style update engine and prefs',
    () async {
      final engine = FakePlayerEngine();
      final api = FakePlaybackClient();
      final c = _controller(engine, api);
      await c.start();
      engine.emitSubtitleTracks(const [
        PlaybackSubtitleTrack(
          id: '3',
          title: 'English',
          language: 'en',
          codec: 'subrip',
          selected: true,
        ),
      ]);
      await Future<void>.delayed(const Duration(milliseconds: 5));
      await c.selectInternalSubtitle('3');
      expect(engine.selectedSubtitle, '3');
      expect(api.savedSubtitlePrefs.last['kind'], 'inner');
      await c.setSubtitleDelay(0.5);
      expect(engine.subtitleDelay, 0.5);
      expect(api.savedSubtitlePrefs.last['delayMs'], 500);
      await c.applySubtitleStyle(const SubtitleStyle(fontSize: 70, outline: 3));
      expect(engine.appliedSubtitleStyle?.fontSize, 70);
      await c.disableSubtitles();
      expect(engine.subtitleDisabled, isTrue);
      expect(api.savedSubtitlePrefs.last['kind'], 'off');
      await c.close();
    },
  );

  test('external subtitle selection uses the cached path', () async {
    final engine = FakePlayerEngine();
    final api = FakePlaybackClient();
    final c = _controller(engine, api, session: _subtitleSession);
    await c.start();
    expect(api.savedSubtitlePrefs, isEmpty);
    await c.selectExternalSubtitle(
      const ExternalSubtitle(
        path: '/dir/Movie.zh.srt',
        cachePath: '/cache/utf8.srt',
        language: 'zh',
      ),
    );
    expect(engine.externalSubtitle, '/cache/utf8.srt');
    expect(api.savedSubtitlePrefs.last['kind'], 'external');
    expect(api.savedSubtitlePrefs.last['key'], '/dir/Movie.zh.srt');
    expect(api.savedSeriesPrefs.last['language'], 'zh');
    await c.close();
  });

  testWidgets('player page renders the video and the title', (tester) async {
    final engine = FakePlayerEngine();
    final api = FakePlaybackClient();
    final c = _controller(engine, api);
    await tester.pumpWidget(_app(PlayerPage(controller: c)));
    await tester.pump();
    expect(find.byKey(const Key('fake-video')), findsOneWidget);
    expect(find.text('测试电影'), findsOneWidget);
    await tester.pumpWidget(const SizedBox());
  });

  testWidgets('player page shows an open error and settles the session', (
    tester,
  ) async {
    final failing = FakePlayerEngine()..openFails = true;
    final failingApi = FakePlaybackClient();
    final bad = _controller(failing, failingApi);
    await tester.pumpWidget(_app(PlayerPage(controller: bad)));
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 50));
    await tester.pump();
    expect(find.textContaining('cannot open media'), findsOneWidget);
    expect(failingApi.stopCalls, 1);
    await tester.pumpWidget(const SizedBox());
  });

  test('completion advances to the next queue item', () async {
    final engine = FakePlayerEngine();
    final api = FakePlaybackClient()..nextSession = _nextSession;
    final c = _controller(engine, api);
    await c.start();
    engine.emitPosition(const Duration(seconds: 99));
    engine.emitDuration(const Duration(seconds: 100));
    engine.emitCompleted();
    await Future<void>.delayed(const Duration(milliseconds: 30));
    expect(api.advanceCalls.single['delta'], 1);
    expect(api.advanceCalls.single['position'], 100.0);
    expect(c.session.queueIndex, 1);
    expect(c.session.title, '下一集');
    expect(engine.openedPath, '/n.mkv');
    expect(c.hasNext, isFalse);
    expect(c.hasPrevious, isTrue);
    expect(c.closed, isFalse);
    await c.close();
  });

  test('completion at the last item closes the session', () async {
    final engine = FakePlayerEngine();
    final api = FakePlaybackClient();
    final c = _controller(engine, api);
    await c.start();
    engine.emitPosition(const Duration(seconds: 100));
    engine.emitDuration(const Duration(seconds: 100));
    engine.emitCompleted();
    await Future<void>.delayed(const Duration(milliseconds: 25));
    expect(c.ended, isTrue);
    expect(c.closed, isTrue);
    expect(api.stopCalls, 1);
    expect(engine.disposeCalls, 1);
  });

  test('next and previous advance with the delta', () async {
    final engine = FakePlayerEngine();
    final api = FakePlaybackClient()..nextSession = _nextSession;
    final c = _controller(engine, api, session: _queueSession);
    await c.start();
    expect(c.hasPrevious, isFalse);
    await c.next();
    expect(c.session.queueIndex, 1);
    await c.previous();
    expect(api.advanceCalls.last['delta'], -1);
    await c.close();
  });

  test('manual skip seeks and shows the notice', () async {
    final engine = FakePlayerEngine();
    final api = FakePlaybackClient()
      ..skipResult = const PlaybackSkipAction(
        kind: 'intro',
        seekTo: 90,
        notify: '已跳过片头',
      );
    final c = _controller(engine, api);
    await c.start();
    await c.skip('intro');
    expect(engine.seeked, const Duration(seconds: 90));
    expect(c.notice, '已跳过片头');
    await c.close();
  });

  test('chapters resolve the current chapter and seek', () async {
    final engine = FakePlayerEngine();
    final api = FakePlaybackClient()..nextSession = _nextSession;
    final c = _controller(engine, api, session: _queueSession);
    await c.start();
    await c.next();
    engine.emitPosition(const Duration(seconds: 25));
    await Future<void>.delayed(const Duration(milliseconds: 5));
    expect(c.currentChapter, 1);
    await c.jumpToChapter(0);
    expect(engine.seeked, Duration.zero);
    await c.close();
  });

  test('unsupported TrueHD decoder switches to another audio track', () async {
    final engine = FakePlayerEngine();
    final api = FakePlaybackClient();
    final c = _controller(engine, api);
    await c.start();
    engine.emitAudioTracks(const [
      PlaybackAudioTrack(id: 1, title: '英语', codec: 'truehd', selected: true),
      PlaybackAudioTrack(id: 2, title: '英语 AC3', codec: 'ac3'),
    ]);
    await Future<void>.delayed(const Duration(milliseconds: 5));
    engine.emitError("Failed to initialize a decoder for codec 'truehd'.");
    await Future<void>.delayed(const Duration(milliseconds: 10));
    expect(engine.selectedAudio, 2);
    expect(c.closed, isFalse);
    expect(c.error, isNull);
    expect(c.notice, contains('英语 AC3'));
    await c.close();
  });

  test('audio tracks apply the initial ordinal and switch tracks', () async {
    final engine = FakePlayerEngine();
    final api = FakePlaybackClient()..nextSession = _nextSession;
    final c = _controller(engine, api, session: _queueSession);
    await c.start();
    await c.next();
    engine.emitAudioTracks(const [
      PlaybackAudioTrack(id: 1, title: 'English'),
      PlaybackAudioTrack(id: 2, title: 'Japanese'),
    ]);
    await Future<void>.delayed(const Duration(milliseconds: 5));
    expect(engine.selectedAudio, 2);
    await c.selectAudioTrack(1);
    expect(engine.selectedAudio, 1);
    expect(c.audioTracks.firstWhere((t) => t.id == 1).selected, isTrue);
    await c.close();
  });
}
