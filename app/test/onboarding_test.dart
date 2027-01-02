import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:go_router/go_router.dart';
import 'package:material_ui/material_ui.dart';
import 'package:meowflix_ui/core/api/api_client.dart';
import 'package:meowflix_ui/core/models/api_error.dart';
import 'package:meowflix_ui/core/models/status.dart';
import 'package:meowflix_ui/core/providers.dart';
import 'package:meowflix_ui/core/source/media_source.dart';
import 'package:meowflix_ui/core/theme/tokens.dart';
import 'package:meowflix_ui/features/onboarding/onboarding_controller.dart';
import 'package:meowflix_ui/features/onboarding/onboarding_page.dart';

class _Client extends ApiClient {
  _Client({String lang = 'zh'})
    : super(baseUrl: 'http://test/', language: lang);
  String marker = 'pending';
  int checks = 0, discoveries = 0;
  bool failLogin = false, loseResponse = false;
  final saved = <Map<String, dynamic>>[];
  Map<String, dynamic>? patch;

  @override
  Future<T> get<T>(String path, {Map<String, dynamic>? query}) async {
    switch (path) {
      case 'api/onboarding':
        checks++;
        if (marker == 'error') throw TransportException('offline');
        return {'state': marker} as T;
      case 'api/emby/servers':
        return {'servers': saved, 'active_id': 1} as T;
      case 'api/config':
        return {
          'revision': 'fresh',
          'config': {
            'players': {'cast': 'auto'},
          },
        } as T;
      case 'api/emby/servers/discover':
        discoveries++;
        return {
          'servers': [
            {
              'address': 'http://nas',
              'name': 'My NAS',
              'type': 'emby',
              'no_auth_user': 'guest',
            },
          ],
        } as T;
      default:
        throw UnimplementedError(path);
    }
  }

  @override
  Future<T> post<T>(String path, {Object? body}) async {
    final map = Map<String, dynamic>.from(body! as Map);
    if (path == 'api/emby/servers/test') {
      if (failLogin) {
        throw ApiException(
          statusCode: 422,
          code: 'invalid',
          message: 'Invalid credentials',
        );
      }
      return {'type': 'jellyfin', 'name': 'Living Room', 'username': 'guest'}
          as T;
    }
    if (path == 'api/emby/servers') {
      saved.add({...map, 'id': 1});
      if (loseResponse) throw TransportException('response lost');
      return {'id': 1} as T;
    }
    throw UnimplementedError(path);
  }

  @override
  Future<T> put<T>(String path, {Object? body}) async {
    final map = Map<String, dynamic>.from(body! as Map);
    if (path == 'api/onboarding') {
      marker = map['state'] as String;
    } else if (path == 'api/config') {
      patch = map;
    } else {
      throw UnimplementedError(path);
    }
    return <String, dynamic>{} as T;
  }
}

DaemonStatus _status(
  int seq, {
  String result = 'started',
  int session = 1,
  bool ready = true,
}) => DaemonStatus.fromJson({
  'language': 'zh',
  'connected': true,
  'cast': {
    'session_id': session,
    'attempt_seq': seq,
    'result': result,
    'ready': ready,
    'device_name': 'MeowFlix-PC',
    'player_available': true,
    'player': 'vlc',
    'actual_player': 'vlc',
    'error_code': 'launch',
  },
});

Future<ProviderContainer> _pump(
  WidgetTester tester,
  _Client api, {
  double width = 800,
}) async {
  tester.view.physicalSize = Size(width, 900);
  tester.view.devicePixelRatio = 1;
  addTearDown(tester.view.resetPhysicalSize);
  addTearDown(tester.view.resetDevicePixelRatio);
  final router = GoRouter(
    initialLocation: '/onboarding',
    routes: [
      GoRoute(
        path: '/onboarding',
        builder: (_, _) => const Scaffold(body: OnboardingPage()),
      ),
      for (final path in ['/settings', '/settings/library', '/home'])
        GoRoute(path: path, builder: (_, _) => Text(path)),
    ],
  );
  addTearDown(router.dispose);
  final container = ProviderContainer(
    overrides: [
      apiClientProvider.overrideWithValue(api),
      mediaSourceProvider.overrideWithValue(const EmptyMediaSource()),
    ],
  );
  addTearDown(container.dispose);
  await tester.pumpWidget(
    UncontrolledProviderScope(
      container: container,
      child: MaterialApp.router(
        theme: meowTheme(MeowTheme.darkGold),
        routerConfig: router,
      ),
    ),
  );
  await tester.pumpAndSettle();
  return container;
}

void main() {
  test('only bootstrap home and settings are eligible; unavailable API leaves route alone', () async {
    final api = _Client();
    for (final route in ['/player?session=1', '/settings/agent', '/movies']) {
      expect(await onboardingRoute(api, route), route);
    }
    expect(api.checks, 0);
    expect(await onboardingRoute(api, '/settings'), '/onboarding');
    expect(await onboardingRoute(api, '/home'), '/onboarding?from=home');
    for (final marker in [
      'error',
      'inactive',
      'configured',
      'skipped',
      'local',
      'verified',
    ]) {
      api.marker = marker;
      expect(await onboardingRoute(api, '/settings'), '/settings');
    }
  });
  test('open only normal web URLs and retain the reverse proxy path', () {
    expect(serverWebUri('https://nas/emby/')?.path, '/emby/');
    for (final address in [
      'file:///tmp',
      'http://u:p@host',
      'https://nas/?token=1',
      'https://nas/#key',
    ]) {
      expect(serverWebUri(address), isNull);
    }
  });
  test(
    'manual Jellyfin, lost save response and a revision-checked player patch',
    () async {
      final api = _Client()..loseResponse = true;
      final controller = OnboardingController(api);
      for (var n = 0; n < 2; n++) {
        await controller.connect({'address': 'https://nas', 'type': ''});
      }
      expect(api.saved.single['type'], 'jellyfin');
      await controller.selectPlayer('vlc', '/opt/vlc');
      expect(api.patch, {
        'revision': 'fresh',
        'players': {
          'cast': 'vlc',
          'exe': {'vlc': '/opt/vlc'},
        },
      });
    },
  );
  testWidgets('local-only choice does not probe the LAN', (tester) async {
    final api = _Client();
    await _pump(tester, api);
    await tester.tap(find.text('仅使用本地媒体库'));
    await tester.pumpAndSettle();
    expect(api.discoveries, 0);
    expect(api.marker, 'local');
    expect(find.text('/settings/library'), findsOneWidget);
  });
  testWidgets('skip on a narrow English window', (tester) async {
    final api = _Client(lang: 'en');
    await _pump(tester, api, width: 430);
    await tester.ensureVisible(find.text('Set up later'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Set up later'));
    await tester.pumpAndSettle();
    expect(api.marker, 'skipped');
    expect(find.text('/settings'), findsOneWidget);
  });
  testWidgets(
    'manual login retains input on error and retries without duplicate',
    (tester) async {
      final api = _Client()..failLogin = true;
      await _pump(tester, api);
      await tester.enterText(find.byType(EditableText).first, 'nas:8096');
      await tester.tap(find.text('连接并开启投放'));
      await tester.pumpAndSettle();
      expect(find.text('Invalid credentials'), findsOneWidget);
      expect(api.saved, isEmpty);
      api.failLogin = false;
      await tester.tap(find.text('连接并开启投放'));
      await tester.pumpAndSettle();
      expect(api.saved.single['address'], 'http://nas:8096');
      expect(api.marker, 'configured');
    },
  );
  testWidgets(
    'passwordless discovery, failure, reconnect and genuine new remote launch',
    (tester) async {
      final api = _Client();
      final container = await _pump(tester, api);
      final status = container.read(statusProvider.notifier);
      status.apply(_status(1));
      await tester.pumpAndSettle();
      await tester.tap(find.text('自动发现服务器'));
      await tester.pumpAndSettle();
      await tester.tap(find.text('My NAS'));
      await tester.pumpAndSettle();
      expect(api.saved.single['username'], 'guest');
      expect(api.marker, 'configured');
      expect(find.textContaining('已收到投放'), findsNothing);
      status.apply(_status(2, result: 'failed'));
      await tester.pumpAndSettle();
      expect(find.textContaining('播放器启动失败'), findsOneWidget);
      status.apply(_status(0, ready: false));
      await tester.pumpAndSettle();
      status.apply(_status(1, session: 2));
      await tester.pumpAndSettle();
      expect(api.marker, 'configured');
      status.apply(_status(2, session: 2));
      await tester.pumpAndSettle();
      expect(api.marker, 'verified');
      expect(find.textContaining('已收到投放'), findsOneWidget);
    },
  );
}
