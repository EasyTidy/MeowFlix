import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:meowflix_ui/bootstrap/bootstrap.dart';
import 'package:meowflix_ui/core/api/api_client.dart';
import 'package:meowflix_ui/core/i18n/i18n.dart';
import 'package:meowflix_ui/core/player/playback_session.dart';
import 'package:meowflix_ui/core/providers.dart';
import 'package:meowflix_ui/features/player/builtin_player_controller.dart';
import 'package:meowflix_ui/features/player/player_page.dart';

import 'player_page_test.dart' as pt;

const _clipSession = PlaybackSession(
  id: 's1',
  itemId: 7,
  title: 'Trailer One',
  mediaUrl: '/trailer.mkv',
  position: 0,
  duration: 60,
  paused: false,
  player: 'builtin',
  queueLen: 1,
  queueIndex: 0,
  phase: 'preroll',
  preRoll: PlaybackPreRoll(
    index: 1,
    total: 2,
    title: 'Trailer One',
    kind: 'trailer',
    upcoming: PlaybackClip(
      source: 'local',
      id: '7',
      title: 'Main Movie',
      kind: 'movie',
    ),
  ),
);

const _mainSession = PlaybackSession(
  id: 's1',
  itemId: 7,
  title: 'Main Movie',
  mediaUrl: '/m.mkv',
  position: 0,
  duration: 100,
  paused: false,
  player: 'builtin',
  queueLen: 1,
  queueIndex: 0,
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
    overrides: [
      sessionProvider.overrideWithValue(session),
      i18nProvider.overrideWithValue(I18n('zh')),
    ],
    child: MaterialApp(home: home),
  );
}

void main() {
  testWidgets('OSD shows the pre-roll counter and skips to the feature', (
    tester,
  ) async {
    final engine = pt.FakePlayerEngine();
    final api = pt.FakePlaybackClient()..skipPreRollResult = _mainSession;
    final controller = BuiltinPlayerController(
      engine: engine,
      api: api,
      session: _clipSession,
      tick: const Duration(milliseconds: 10),
    );
    await controller.start();
    await tester.pumpWidget(_app(PlayerPage(controller: controller)));
    await tester.pump(const Duration(milliseconds: 50));

    expect(find.textContaining('预告/花絮 1/2'), findsOneWidget);
    expect(find.byKey(const Key('player-skip-preroll')), findsOneWidget);

    await tester.tap(find.byKey(const Key('player-skip-preroll')));
    await tester.pumpAndSettle();

    expect(api.skipPreRollCalls, 1);
    expect(controller.session.phase, isNot('preroll'));
    expect(controller.session.preRoll, isNull);
    expect(engine.openedPath, '/m.mkv');
    expect(find.textContaining('预告/花絮'), findsNothing);

    await controller.close();
  });

  testWidgets('player exposes the per-playback cinema override switch', (
    tester,
  ) async {
    final engine = pt.FakePlayerEngine();
    final api = pt.FakePlaybackClient();
    final controller = BuiltinPlayerController(
      engine: engine,
      api: api,
      session: _mainSession,
      tick: const Duration(milliseconds: 10),
    );
    await controller.start();
    await tester.pumpWidget(_app(PlayerPage(controller: controller)));
    await tester.pump(const Duration(milliseconds: 50));

    expect(find.byTooltip('影院模式：关'), findsOneWidget);
    await tester.tap(find.byKey(const Key('player-cinema-toggle')));
    await tester.pump();
    expect(find.byTooltip('影院模式：开'), findsOneWidget);
    // The quick switch is local to this playback; no HTTP call is made.
    expect(api.skipPreRollCalls, 0);

    await controller.close();
  });
}
