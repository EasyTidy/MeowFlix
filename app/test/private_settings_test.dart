import 'dart:typed_data';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:go_router/go_router.dart';
import 'package:material_ui/material_ui.dart';
import 'package:meowflix_ui/core/api/api_client.dart';
import 'package:meowflix_ui/core/i18n/i18n.dart';
import 'package:meowflix_ui/core/image/image_cache.dart' as app;
import 'package:meowflix_ui/core/models/config_doc.dart';
import 'package:meowflix_ui/core/models/media.dart';
import 'package:meowflix_ui/core/models/private.dart';
import 'package:meowflix_ui/core/providers.dart';
import 'package:meowflix_ui/core/source/media_source.dart';
import 'package:meowflix_ui/core/theme/tokens.dart';
import 'package:meowflix_ui/core/widgets/lumen.dart';
import 'package:meowflix_ui/features/detail/detail_page.dart';
import 'package:meowflix_ui/features/settings/private_page.dart';

/// A fake daemon for the private-library settings page: serves the status,
/// records every POST and PUT, and returns the new status from lock/unlock.
class _FakePrivateClient extends ApiClient {
  _FakePrivateClient({required this.status})
      : super(baseUrl: 'http://test/', language: 'zh');

  Map<String, dynamic> status;
  final List<(String, Object?)> posts = [];
  final List<(String, Object?)> puts = [];
  final List<String> gets = [];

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
    ],
  );
  addTearDown(router.dispose);

  final source = _PrivateDetailSource(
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
        mediaSourceProvider.overrideWithValue(source),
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

    final save = find.widgetWithText(LumenButton, '保存');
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
}
