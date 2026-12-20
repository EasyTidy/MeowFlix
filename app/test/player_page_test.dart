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
  Future<void> stop(String id, {double position = 0, double duration = 0}) async {
    stopCalls++;
  }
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
}) =>
    BuiltinPlayerController(
      engine: engine,
      api: api,
      session: _session,
      tick: const Duration(milliseconds: 10),
      openTimeout: openTimeout,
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

  test('completion sends ended and closes the session', () async {
    final engine = FakePlayerEngine();
    final api = FakePlaybackClient();
    final c = _controller(engine, api);
    await c.start();
    engine.emitPosition(const Duration(seconds: 99));
    engine.emitDuration(const Duration(seconds: 100));
    engine.emitCompleted();
    await Future<void>.delayed(const Duration(milliseconds: 20));
    expect(api.progressCalls.any((call) => call['state'] == 'ended'), isTrue);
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

  test('an engine error during open is reported and settles the session',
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
  });

  test('an open that never completes times out and settles the session',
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

  testWidgets('player page shows an open error and settles the session',
      (tester) async {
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
}
