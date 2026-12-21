import 'dart:typed_data';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:go_router/go_router.dart';
import 'package:material_ui/material_ui.dart';
import 'package:meowflix_ui/bootstrap/bootstrap.dart';
import 'package:meowflix_ui/core/api/api_client.dart';
import 'package:meowflix_ui/core/events/event_stream.dart';
import 'package:meowflix_ui/core/i18n/i18n.dart';
import 'package:meowflix_ui/core/image/image_cache.dart' as app;
import 'package:meowflix_ui/core/models/api_error.dart';
import 'package:meowflix_ui/core/models/config_doc.dart';
import 'package:meowflix_ui/core/models/media.dart';
import 'package:meowflix_ui/core/models/private.dart';
import 'package:meowflix_ui/core/providers.dart';
import 'package:meowflix_ui/core/source/media_source.dart';
import 'package:meowflix_ui/core/theme/tokens.dart';
import 'package:meowflix_ui/core/widgets/lumen.dart';
import 'package:meowflix_ui/features/detail/detail_page.dart';
import 'package:meowflix_ui/features/settings/private_page.dart';

/// Builds an EventStreamController over the container's overrides so a test
/// can push a `private` event through the real dispatch path.
final _eventControllerProvider = Provider<EventStreamController>(
  (ref) => EventStreamController(ref, ref.watch(sessionProvider)),
  dependencies: [sessionProvider, privateStatusProvider],
);

/// A fake daemon for the private-library settings page: serves the status,
/// records every POST and PUT, and returns the new status from lock/unlock.
class _FakePrivateClient extends ApiClient {
  _FakePrivateClient({required this.status})
      : super(baseUrl: 'http://test/', language: 'zh');

  Map<String, dynamic> status;
  final List<(String, Object?)> posts = [];
  final List<(String, Object?)> puts = [];
  final List<String> gets = [];
  final Map<String, ApiException> failures = {};

  @override
  Future<T> get<T>(String path, {Map<String, dynamic>? query}) async {
    gets.add(path);
    if (path == 'api/private/status') {
      return Map<String, dynamic>.from(status) as T;
    }
    throw StateError('unexpected GET $path');
  }

  @override
  Future<T> post<T>(String path, {Object? body}) async {
    posts.add((path, body));
    final failure = failures[path];
    if (failure != null) throw failure;
    switch (path) {
      case 'api/private/unlock':
        status = {...status, 'locked': false};
      case 'api/private/lock':
        status = {...status, 'locked': true};
      case 'api/private/password':
        status = {...status, 'locked': true};
      case 'api/private/reset':
        status = {...status, 'locked': true, 'hello_enabled': false};
      case 'api/private/hello':
        final enabled = body is Map ? body['enabled'] == true : false;
        status = {...status, 'hello_enabled': enabled};
    }
    return Map<String, dynamic>.from(status) as T;
  }

  @override
  Future<T> put<T>(String path, {Object? body}) async {
    puts.add((path, body));
    return {'status': 'ok'} as T;
  }
}

class _EmptyCache extends app.ImageCache {
  _EmptyCache() : super(ApiClient(baseUrl: 'http://test/', language: 'zh'));

  @override
  Future<Uint8List?> load(Uri uri) async => null;
}

class _PrivateDetailSource extends EmptyMediaSource {
  _PrivateDetailSource(this._detail);

  final MediaDetail _detail;

  @override
  Future<MediaDetail?> detail(String id) async => _detail;

  @override
  Uri imageUrl(ImageRef ref, {int? width}) =>
      Uri.parse('http://test/${ref.path}');
}

class _FailingDetailSource extends EmptyMediaSource {
  @override
  Future<MediaDetail?> detail(String id) async => throw ApiException(
        statusCode: 404,
        code: 'not_found',
        message: 'library not found',
      );
}

/// Counts how often the home feed is refetched after a lock-state change.
class _CountingSource extends EmptyMediaSource {
  int homeCalls = 0;

  @override
  Future<HomeFeed> home() async {
    homeCalls++;
    return HomeFeed.empty;
  }
}

class _FixedPrivateStatus extends PrivateStatusNotifier {
  _FixedPrivateStatus(this.value);

  final PrivateStatus value;

  @override
  PrivateStatus? build() => value;
}

ConfigDocument _config({bool enabled = true, int autoLock = 15}) =>
    ConfigDocument(
      config: {
        'private': {
          'enabled': enabled,
          'auto_lock_minutes': autoLock,
          'hide_when_locked': true,
        },
      },
      exists: true,
      revision: 'r1',
    );

Future<_FakePrivateClient> _pumpPrivatePage(
  WidgetTester tester, {
  required Map<String, dynamic> status,
  ConfigDocument? config,
}) async {
  tester.view.physicalSize = const Size(1200, 2400);
  tester.view.devicePixelRatio = 1;
  addTearDown(tester.view.resetPhysicalSize);
  addTearDown(tester.view.resetDevicePixelRatio);

  final client = _FakePrivateClient(status: status);
  final doc = config ?? _config();
  await tester.pumpWidget(
    ProviderScope(
      overrides: [
        apiClientProvider.overrideWithValue(client),
        i18nProvider.overrideWithValue(I18n('zh')),
        configProvider.overrideWith((ref) async => doc),
      ],
      child: MaterialApp(
        theme: meowTheme(MeowTheme.darkWarm),
        home: const Scaffold(body: PrivateSettingsPage()),
      ),
    ),
  );
  await tester.pumpAndSettle();
  return client;
}

Future<GoRouter> _pumpDetail(
  WidgetTester tester, {
  required PrivateStatus status,
  MediaSource? source,
}) async {
  tester.view.physicalSize = const Size(1200, 1400);
  tester.view.devicePixelRatio = 1;
  addTearDown(tester.view.resetPhysicalSize);
  addTearDown(tester.view.resetDevicePixelRatio);

  final router = GoRouter(
    initialLocation: '/item/1',
    routes: [
      GoRoute(
        path: '/home',
        builder: (_, _) => const Scaffold(body: Text('safe-home')),
      ),
      GoRoute(
        path: '/item/:id',
        builder: (_, state) =>
            Scaffold(body: DetailPage(id: state.pathParameters['id']!)),
      ),
      GoRoute(
        path: '/player',
        builder: (_, _) => const Scaffold(body: Text('player-route')),
      ),
    ],
  );
  addTearDown(router.dispose);

  final detailSource = source ??
      _PrivateDetailSource(
        const MediaDetail(
          item: MediaItem(
            id: '1',
            title: '秘密影片',
            type: 'movie',
            year: 2024,
            isPrivate: true,
          ),
        ),
      );
  await tester.pumpWidget(
    ProviderScope(
      overrides: [
        mediaSourceProvider.overrideWithValue(detailSource),
        privateStatusProvider.overrideWith(() => _FixedPrivateStatus(status)),
        app.imageCacheProvider.overrideWithValue(_EmptyCache()),
        i18nProvider.overrideWithValue(I18n('zh')),
      ],
      child: MaterialApp.router(
        theme: meowTheme(MeowTheme.darkWarm),
        routerConfig: router,
      ),
    ),
  );
  await tester.pumpAndSettle();
  return router;
}

void main() {
  testWidgets('locked state shows unlock controls and hides private actions', (
    tester,
  ) async {
    await _pumpPrivatePage(
      tester,
      status: {
        'enabled': true,
        'locked': true,
        'hello_available': true,
        'hello_enabled': true,
        'auto_lock_minutes': 15,
        'last_activity': 0,
      },
    );

    expect(find.text('已锁定'), findsOneWidget);
    expect(find.byKey(const Key('private-status-label')), findsOneWidget);
    expect(find.byKey(const Key('private-unlock-password')), findsOneWidget);
    expect(find.byKey(const Key('private-unlock-submit')), findsOneWidget);
    expect(find.byKey(const Key('private-hello-unlock')), findsOneWidget);
    expect(find.text('使用 Windows Hello'), findsOneWidget);

    // Locked: lock-now and reset are not offered (reset requires unlocked).
    expect(find.byKey(const Key('private-lock-now')), findsNothing);
    expect(find.byKey(const Key('private-reset')), findsNothing);
  });

  testWidgets('Windows Hello button follows hello_available', (tester) async {
    await _pumpPrivatePage(
      tester,
      status: {
        'enabled': true,
        'locked': true,
        'hello_available': false,
        'hello_enabled': false,
        'auto_lock_minutes': 15,
        'last_activity': 0,
      },
    );

    expect(find.byKey(const Key('private-unlock-submit')), findsOneWidget);
    expect(find.byKey(const Key('private-hello-unlock')), findsNothing);
  });

  testWidgets('unlocking with the password hides the unlock form', (
    tester,
  ) async {
    final client = await _pumpPrivatePage(
      tester,
      status: {
        'enabled': true,
        'locked': true,
        'hello_available': false,
        'hello_enabled': false,
        'auto_lock_minutes': 15,
        'last_activity': 0,
      },
    );

    await tester.enterText(
      find.byKey(const Key('private-unlock-password')),
      'secret1',
    );
    await tester.pump();
    await tester.tap(find.byKey(const Key('private-unlock-submit')));
    await tester.pumpAndSettle();

    expect(client.posts, hasLength(1));
    expect(client.posts.single.$1, 'api/private/unlock');
    expect(client.posts.single.$2, {
      'method': 'password',
      'password': 'secret1',
    });
    expect(find.text('已解锁'), findsOneWidget);
    expect(find.byKey(const Key('private-unlock-submit')), findsNothing);
    expect(find.byKey(const Key('private-lock-now')), findsOneWidget);
    expect(find.byKey(const Key('private-reset')), findsOneWidget);
  });

  testWidgets('locked private detail page returns to the safe page', (
    tester,
  ) async {
    final router = await _pumpDetail(
      tester,
      status: const PrivateStatus(enabled: true, locked: true),
    );

    expect(router.routerDelegate.currentConfiguration.uri.path, '/home');
    expect(find.text('safe-home'), findsOneWidget);
    expect(find.text('秘密影片'), findsNothing);
  });

  testWidgets('lock transition keeps a public detail page open', (tester) async {
    final router = await _pumpDetail(
      tester,
      status: const PrivateStatus(enabled: true, locked: false),
      source: _PrivateDetailSource(
        const MediaDetail(
          item: MediaItem(id: '1', title: '公共影片', type: 'movie', year: 2024),
        ),
      ),
    );
    expect(find.text('公共影片'), findsOneWidget);

    final container =
        ProviderScope.containerOf(tester.element(find.byType(DetailPage)));
    container.read(privateStatusProvider.notifier).applyLockEvent(true);
    await tester.pumpAndSettle();

    expect(router.routerDelegate.currentConfiguration.uri.path, '/item/1');
    expect(find.text('公共影片'), findsOneWidget);
    expect(find.text('safe-home'), findsNothing);
  });

  testWidgets('lock does not pop a route pushed above a private detail page', (
    tester,
  ) async {
    final router = await _pumpDetail(
      tester,
      status: const PrivateStatus(enabled: true, locked: false),
    );
    expect(find.text('秘密影片'), findsOneWidget);

    router.push('/player');
    await tester.pumpAndSettle();
    expect(find.text('player-route'), findsOneWidget);

    final container =
        ProviderScope.containerOf(tester.element(find.text('player-route')));
    container.read(privateStatusProvider.notifier).applyLockEvent(true);
    await tester.pumpAndSettle();

    // The detail page below must not replace the stack and pop the player.
    expect(find.text('player-route'), findsOneWidget);
    expect(find.text('safe-home'), findsNothing);
  });

  testWidgets('unlocked private detail page is shown', (tester) async {
    final router = await _pumpDetail(
      tester,
      status: const PrivateStatus(enabled: true, locked: false),
    );

    expect(router.routerDelegate.currentConfiguration.uri.path, '/item/1');
    expect(find.text('秘密影片'), findsOneWidget);
  });

  testWidgets('auto-lock input validates and writes the draft on save', (
    tester,
  ) async {
    final client = await _pumpPrivatePage(
      tester,
      status: {
        'enabled': true,
        'locked': true,
        'hello_available': false,
        'hello_enabled': false,
        'auto_lock_minutes': 15,
        'last_activity': 0,
      },
    );

    // Out of range: an inline error, no dirty draft.
    await tester.enterText(find.byKey(const Key('private-auto-lock')), '2000');
    await tester.pump();
    expect(find.text('请输入 0–1440 之间的整数'), findsOneWidget);
    expect(find.text('有未保存的修改'), findsNothing);

    // Valid value writes private.auto_lock_minutes into the draft.
    await tester.enterText(find.byKey(const Key('private-auto-lock')), '25');
    await tester.pump();
    expect(find.text('请输入 0–1440 之间的整数'), findsNothing);
    expect(find.text('有未保存的修改'), findsOneWidget);

    // Going invalid again blocks the save instead of writing back 25.
    await tester.enterText(find.byKey(const Key('private-auto-lock')), '2000');
    await tester.pump();
    expect(find.text('请输入 0–1440 之间的整数'), findsOneWidget);
    final save = find.widgetWithText(LumenButton, '保存');
    await tester.scrollUntilVisible(
      save,
      200,
      scrollable: find.byType(Scrollable).first,
    );
    await tester.tap(save);
    await tester.pumpAndSettle();
    expect(client.puts, isEmpty);
    // Let the "invalid value" SnackBar clear so it does not cover the bar.
    await tester.pump(const Duration(seconds: 5));
    await tester.pumpAndSettle();

    // Fixing the value lets the save through.
    await tester.enterText(find.byKey(const Key('private-auto-lock')), '25');
    await tester.pump();
    await tester.scrollUntilVisible(
      save,
      200,
      scrollable: find.byType(Scrollable).first,
    );
    await tester.tap(save);
    await tester.pumpAndSettle();

    expect(client.puts, hasLength(1));
    expect(client.puts.single.$1, 'api/config');
    final body = client.puts.single.$2! as Map<String, dynamic>;
    expect(body['revision'], 'r1');
    final section = body['private'] as Map<String, dynamic>;
    expect(section['auto_lock_minutes'], 25);
    expect(section['enabled'], isTrue);
    expect(section['hide_when_locked'], isTrue);
  });

  testWidgets('empty unlock password disables the button with a hint', (
    tester,
  ) async {
    await _pumpPrivatePage(
      tester,
      status: {
        'enabled': true,
        'locked': true,
        'hello_available': false,
        'hello_enabled': false,
        'auto_lock_minutes': 15,
        'last_activity': 0,
      },
    );

    LumenButton unlockButton() => tester.widget<LumenButton>(
          find.byKey(const Key('private-unlock-submit')),
        );
    expect(unlockButton().onPressed, isNull);
    expect(find.text('请输入密码'), findsOneWidget);

    await tester.enterText(
      find.byKey(const Key('private-unlock-password')),
      'secret1',
    );
    await tester.pump();
    expect(unlockButton().onPressed, isNotNull);
    expect(find.text('请输入密码'), findsNothing);
  });

  testWidgets('Windows Hello unlock button requires hello_enabled', (
    tester,
  ) async {
    await _pumpPrivatePage(
      tester,
      status: {
        'enabled': true,
        'locked': true,
        'hello_available': true,
        'hello_enabled': false,
        'auto_lock_minutes': 15,
        'last_activity': 0,
      },
    );

    expect(find.byKey(const Key('private-unlock-submit')), findsOneWidget);
    expect(find.byKey(const Key('private-hello-unlock')), findsNothing);
    expect(find.text('尚未启用 Windows Hello，可先在上方开启'), findsOneWidget);
  });

  testWidgets('first enable retries status once to pick up hello availability', (
    tester,
  ) async {
    final client = await _pumpPrivatePage(
      tester,
      status: {
        'enabled': true,
        'locked': true,
        'hello_available': false,
        'hello_enabled': false,
        'auto_lock_minutes': 15,
        'last_activity': 0,
      },
    );
    expect(find.text('Windows Hello 解锁'), findsNothing);
    expect(find.byKey(const Key('private-hello-unlock')), findsNothing);

    // The background probe finishes after the first status read.
    client.status = {...client.status, 'hello_available': true};
    await tester.pump(const Duration(milliseconds: 1600));
    await tester.pumpAndSettle();

    expect(
      client.gets.where((p) => p == 'api/private/status').length,
      greaterThanOrEqualTo(2),
    );
    expect(find.text('Windows Hello 解锁'), findsOneWidget);
    expect(find.text('尚未启用 Windows Hello，可先在上方开启'), findsOneWidget);
    expect(find.byKey(const Key('private-hello-unlock')), findsNothing);
  });

  testWidgets('hello_canceled and hello_failed use localized copy', (
    tester,
  ) async {
    final client = await _pumpPrivatePage(
      tester,
      status: {
        'enabled': true,
        'locked': true,
        'hello_available': true,
        'hello_enabled': true,
        'auto_lock_minutes': 15,
        'last_activity': 0,
      },
    );
    client.failures['api/private/unlock'] = ApiException(
      statusCode: 401,
      code: 'hello_canceled',
      message: 'windows hello verification was canceled',
    );
    await tester.tap(find.byKey(const Key('private-hello-unlock')));
    await tester.pumpAndSettle();
    expect(find.text('已取消 Windows Hello 验证'), findsOneWidget);
    expect(find.text('密码错误，请重试'), findsNothing);
    // Let the first SnackBar clear so the next one is shown immediately.
    await tester.pump(const Duration(seconds: 5));
    await tester.pumpAndSettle();

    client.failures['api/private/unlock'] = ApiException(
      statusCode: 401,
      code: 'hello_failed',
      message: 'windows hello verification failed',
    );
    await tester.tap(find.byKey(const Key('private-hello-unlock')));
    await tester.pumpAndSettle();
    expect(find.text('Windows Hello 验证失败，请重试或使用密码'), findsOneWidget);
    expect(find.text('密码错误，请重试'), findsNothing);
  });

  testWidgets('unlock_failed uses localized copy', (tester) async {
    final client = await _pumpPrivatePage(
      tester,
      status: {
        'enabled': true,
        'locked': true,
        'hello_available': false,
        'hello_enabled': false,
        'auto_lock_minutes': 15,
        'last_activity': 0,
      },
    );
    client.failures['api/private/unlock'] = ApiException(
      statusCode: 401,
      code: 'unlock_failed',
      message: 'invalid password',
    );
    await tester.enterText(
      find.byKey(const Key('private-unlock-password')),
      'wrong-pw',
    );
    await tester.pump();
    await tester.tap(find.byKey(const Key('private-unlock-submit')));
    await tester.pumpAndSettle();

    expect(find.text('密码错误，请重试'), findsOneWidget);
    expect(find.text('invalid password'), findsNothing);
  });

  testWidgets('hello_unavailable uses localized copy', (tester) async {
    final client = await _pumpPrivatePage(
      tester,
      status: {
        'enabled': true,
        'locked': true,
        'hello_available': true,
        'hello_enabled': true,
        'auto_lock_minutes': 15,
        'last_activity': 0,
      },
    );
    client.failures['api/private/unlock'] = ApiException(
      statusCode: 409,
      code: 'hello_unavailable',
      message: 'windows hello is unavailable',
    );
    await tester.tap(find.byKey(const Key('private-hello-unlock')));
    await tester.pumpAndSettle();

    expect(find.text('此设备未启用 Windows Hello 解锁'), findsOneWidget);
    expect(find.text('windows hello is unavailable'), findsNothing);
  });

  testWidgets('lock transition leaves a private detail page', (tester) async {
    final router = await _pumpDetail(
      tester,
      status: const PrivateStatus(enabled: true, locked: false),
    );
    expect(find.text('秘密影片'), findsOneWidget);

    final container =
        ProviderScope.containerOf(tester.element(find.byType(DetailPage)));
    container.read(privateStatusProvider.notifier).applyLockEvent(true);
    await tester.pumpAndSettle();

    expect(router.routerDelegate.currentConfiguration.uri.path, '/home');
    expect(find.text('safe-home'), findsOneWidget);
    expect(find.text('秘密影片'), findsNothing);
  });

  testWidgets('locked private deep link that 404s returns to the safe page', (
    tester,
  ) async {
    final router = await _pumpDetail(
      tester,
      status: const PrivateStatus(enabled: true, locked: true),
      source: _FailingDetailSource(),
    );

    expect(router.routerDelegate.currentConfiguration.uri.path, '/home');
    expect(find.text('safe-home'), findsOneWidget);
  });

  test('private events invalidate the home feed and bump library revision',
      () async {
    final client = _FakePrivateClient(
      status: {
        'enabled': true,
        'locked': false,
        'hello_available': false,
        'hello_enabled': false,
        'auto_lock_minutes': 10,
        'last_activity': 0,
      },
    );
    final source = _CountingSource();
    final session = Session(
      client: client,
      baseUrl: 'http://test/',
      apiLevel: 1,
      configPath: '',
    );
    final container = ProviderContainer(
      overrides: [
        sessionProvider.overrideWithValue(session),
        mediaSourceProvider.overrideWithValue(source),
      ],
    );
    addTearDown(container.dispose);
    await container.read(homeFeedProvider.future);
    expect(source.homeCalls, 1);
    expect(container.read(libraryRevisionProvider), 0);

    final controller = container.read(_eventControllerProvider);
    client.status = {...client.status, 'locked': true};
    controller.dispatch(
      const DaemonEvent('private', {'type': 'private', 'locked': true}),
    );
    await Future<void>.delayed(Duration.zero);
    expect(container.read(privateStatusProvider)?.locked, isTrue);
    expect(container.read(libraryRevisionProvider), 1);
    await container.read(homeFeedProvider.future);
    expect(source.homeCalls, 2);

    client.status = {...client.status, 'locked': false};
    controller.dispatch(
      const DaemonEvent('private', {'type': 'private', 'locked': false}),
    );
    await Future<void>.delayed(Duration.zero);
    expect(container.read(privateStatusProvider)?.locked, isFalse);
    expect(container.read(libraryRevisionProvider), 2);
    await container.read(homeFeedProvider.future);
    expect(source.homeCalls, 3);
  });

  test('refresh invalidates lists when the lock state changes', () async {
    final client = _FakePrivateClient(
      status: {
        'enabled': true,
        'locked': false,
        'hello_available': false,
        'hello_enabled': false,
        'auto_lock_minutes': 10,
        'last_activity': 0,
      },
    );
    final source = _CountingSource();
    final session = Session(
      client: client,
      baseUrl: 'http://test/',
      apiLevel: 1,
      configPath: '',
    );
    final container = ProviderContainer(
      overrides: [
        sessionProvider.overrideWithValue(session),
        mediaSourceProvider.overrideWithValue(source),
      ],
    );
    addTearDown(container.dispose);
    final notifier = container.read(privateStatusProvider.notifier);

    await notifier.refresh();
    expect(container.read(privateStatusProvider)?.locked, isFalse);
    final revision = container.read(libraryRevisionProvider);
    await container.read(homeFeedProvider.future);
    final homeCalls = source.homeCalls;

    client.status = {...client.status, 'locked': true};
    await notifier.refresh();
    expect(container.read(privateStatusProvider)?.locked, isTrue);
    expect(container.read(libraryRevisionProvider), revision + 1);
    await container.read(homeFeedProvider.future);
    expect(source.homeCalls, homeCalls + 1);
  });

  test('private_locked API errors invalidate lists and mark the lock', () async {
    final client = _FakePrivateClient(
      status: {
        'enabled': true,
        'locked': false,
        'hello_available': false,
        'hello_enabled': false,
        'auto_lock_minutes': 10,
        'last_activity': 0,
      },
    );
    final source = _CountingSource();
    final container = ProviderContainer(
      overrides: [
        apiClientProvider.overrideWithValue(client),
        mediaSourceProvider.overrideWithValue(source),
      ],
    );
    addTearDown(container.dispose);
    await container.read(homeFeedProvider.future);
    expect(source.homeCalls, 1);
    expect(container.read(libraryRevisionProvider), 0);

    final handled = container
        .read(privateStatusProvider.notifier)
        .handleLockedError(
          ApiException(
            statusCode: 403,
            code: 'private_locked',
            message: 'private library is locked',
          ),
        );
    expect(handled, isTrue);
    expect(container.read(privateStatusProvider)?.locked, isTrue);
    expect(container.read(libraryRevisionProvider), 1);
    await container.read(homeFeedProvider.future);
    expect(source.homeCalls, 2);
  });
}
