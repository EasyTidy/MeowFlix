import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:go_router/go_router.dart';
import 'package:material_ui/material_ui.dart';
import 'package:meowflix_ui/core/api/api_client.dart';
import 'package:meowflix_ui/core/i18n/i18n.dart';
import 'package:meowflix_ui/core/models/media.dart';
import 'package:meowflix_ui/core/providers.dart';
import 'package:meowflix_ui/core/theme/tokens.dart';
import 'package:meowflix_ui/features/shell/nav_items.dart';
import 'package:meowflix_ui/features/shell/side_nav.dart';
import 'package:meowflix_ui/features/watchlog/watchlog_page.dart';

class _FakeWatchlogClient extends ApiClient {
  _FakeWatchlogClient({List<Map<String, dynamic>>? watches})
    : watches = watches ?? [],
      super(baseUrl: 'http://test/', language: 'zh');

  List<Map<String, dynamic>> watches;
  final calls =
      <
        (String method, String path, Map<String, dynamic>? query, Object? body)
      >[];

  Map<String, dynamic> _envelope() => {
    'items': watches,
    'total': watches.length,
    'limit': 50,
    'offset': 0,
  };

  @override
  Future<T> request<T>(
    String method,
    String path, {
    Map<String, dynamic>? query,
    Object? body,
  }) async {
    calls.add((
      method,
      path,
      query == null ? null : Map<String, dynamic>.from(query),
      body,
    ));
    if (method == 'GET' && path == 'api/external-watches') {
      return _envelope() as T;
    }
    if (method == 'POST' && path == 'api/external-watches') {
      final b = Map<String, dynamic>.from(body! as Map);
      final rec = {
        'id': watches.isEmpty ? 1 : watches.length + 1,
        'title': b['title'],
        'watched_at': b['watched_at'] ?? '',
        'kind': b['kind'] ?? 'movie',
        'match_state': 'unmatched',
      };
      watches = [...watches, rec];
      return rec as T;
    }
    if (method == 'PATCH' && path.startsWith('api/external-watches/')) {
      final id = int.parse(path.split('/').last);
      final b = Map<String, dynamic>.from(body! as Map);
      watches = [
        for (final w in watches)
          if (w['id'] == id) {...w, ...b} else w,
      ];
      return (watches.firstWhere((w) => w['id'] == id)) as T;
    }
    if (method == 'DELETE' && path.startsWith('api/external-watches/')) {
      final id = int.parse(path.split('/').last);
      watches = watches.where((w) => w['id'] != id).toList();
      return {'deleted': true} as T;
    }
    throw StateError('unexpected $method $path');
  }
}

Map<String, dynamic> _dune() => {
  'id': 1,
  'title': 'Dune',
  'year': 2021,
  'kind': 'movie',
  'watched_at': '2026-12-01',
  'venue': '万达影城',
  'venue_kind': 'cinema',
  'rating': 8.5,
  'favorite': true,
  'match_state': 'matched',
};

Future<void> _pumpPage(WidgetTester tester, _FakeWatchlogClient client) async {
  tester.view.physicalSize = const Size(1200, 900);
  tester.view.devicePixelRatio = 1;
  addTearDown(tester.view.resetPhysicalSize);
  addTearDown(tester.view.resetDevicePixelRatio);
  await tester.pumpWidget(
    ProviderScope(
      overrides: [
        apiClientProvider.overrideWithValue(client),
        i18nProvider.overrideWithValue(I18n('zh')),
      ],
      child: MaterialApp(
        theme: meowTheme(MeowTheme.darkWarm),
        home: const Scaffold(body: WatchlogPage()),
      ),
    ),
  );
  await tester.pumpAndSettle();
}

void main() {
  testWidgets(
    'page lists watch records with title, year, date, venue, rating and favorite',
    (tester) async {
      await _pumpPage(tester, _FakeWatchlogClient(watches: [_dune()]));
      expect(find.text('Dune'), findsOneWidget);
      expect(find.text('2021'), findsOneWidget);
      expect(find.text('2026-12-01'), findsOneWidget);
      expect(find.text('万达影城'), findsOneWidget);
      expect(find.textContaining('8.5'), findsOneWidget);
      expect(find.byIcon(Icons.star_rounded), findsOneWidget);
    },
  );

  testWidgets('card shows the library badge when local matches exist', (
    tester,
  ) async {
    await _pumpPage(
      tester,
      _FakeWatchlogClient(
        watches: [
          {
            ..._dune(),
            'local_matches': [42],
          },
        ],
      ),
    );
    expect(find.text('库内已有'), findsOneWidget);
  });
  testWidgets('in-library badge opens the local item detail', (tester) async {
    final client = _FakeWatchlogClient(
      watches: [
        {
          ..._dune(),
          'local_matches': [42],
        },
      ],
    );
    final router = GoRouter(
      initialLocation: '/watchlog',
      routes: [
        GoRoute(
          path: '/watchlog',
          builder: (_, _) => const Scaffold(body: WatchlogPage()),
        ),
        GoRoute(
          path: '/item/:id',
          builder: (_, state) =>
              Scaffold(body: Text('item:${state.pathParameters['id']}')),
        ),
      ],
    );
    addTearDown(router.dispose);
    tester.view.physicalSize = const Size(1200, 900);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.resetPhysicalSize);
    addTearDown(tester.view.resetDevicePixelRatio);
    await tester.pumpWidget(
      ProviderScope(
        overrides: [
          apiClientProvider.overrideWithValue(client),
          i18nProvider.overrideWithValue(I18n('zh')),
        ],
        child: MaterialApp.router(
          theme: meowTheme(MeowTheme.darkWarm),
          routerConfig: router,
        ),
      ),
    );
    await tester.pumpAndSettle();
    expect(find.text('库内已有'), findsOneWidget);
    await tester.tap(find.byKey(const Key('watchlog-in-library-1')));
    await tester.pumpAndSettle();
    expect(find.text('item:42'), findsOneWidget);
  });

  testWidgets('add dialog posts title and date to api/external-watches', (
    tester,
  ) async {
    final client = _FakeWatchlogClient();
    await _pumpPage(tester, client);
    expect(find.text('还没有观影记录'), findsOneWidget);

    await tester.tap(find.byKey(const Key('watchlog-add')));
    await tester.pumpAndSettle();
    await tester.enterText(
      find.byKey(const Key('watchlog-form-title')),
      'Arrival',
    );
    await tester.enterText(
      find.byKey(const Key('watchlog-form-date')),
      '2026-12-20',
    );
    await tester.tap(find.byKey(const Key('watchlog-form-save')));
    await tester.pumpAndSettle();

    final post = client.calls.where((c) => c.$1 == 'POST').toList();
    expect(post, hasLength(1));
    expect(post.first.$2, 'api/external-watches');
    final body = post.first.$4! as Map;
    expect(body['title'], 'Arrival');
    expect(body['watched_at'], '2026-12-20');
  });

  testWidgets('favorite icon patches the record', (tester) async {
    final client = _FakeWatchlogClient(watches: [_dune()]);
    await _pumpPage(tester, client);

    await tester.tap(find.byKey(const Key('watchlog-favorite-1')));
    await tester.pumpAndSettle();
    final patch = client.calls.where((c) => c.$1 == 'PATCH').toList();
    expect(patch, hasLength(1));
    expect(patch.first.$2, 'api/external-watches/1');
    expect((patch.first.$4! as Map)['favorite'], false);
  });

  testWidgets('delete asks for confirmation before deleting', (tester) async {
    final client = _FakeWatchlogClient(watches: [_dune()]);
    await _pumpPage(tester, client);

    await tester.tap(find.byKey(const Key('watchlog-delete-1')));
    await tester.pumpAndSettle();
    expect(find.text('删除观影记录'), findsOneWidget);
    expect(client.calls.where((c) => c.$1 == 'DELETE'), isEmpty);

    await tester.tap(find.byKey(const Key('watchlog-delete-confirm')));
    await tester.pumpAndSettle();
    final del = client.calls.where((c) => c.$1 == 'DELETE').toList();
    expect(del, hasLength(1));
    expect(del.first.$2, 'api/external-watches/1');
  });

  testWidgets('search and filters send query parameters', (tester) async {
    final client = _FakeWatchlogClient(watches: [_dune()]);
    await _pumpPage(tester, client);
    client.calls.clear();

    await tester.enterText(find.byKey(const Key('watchlog-search')), 'dune');
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const Key('watchlog-filter-favorite')));
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const Key('watchlog-venue-cinema')));
    await tester.pumpAndSettle();

    final gets = client.calls.where((c) => c.$1 == 'GET').toList();
    expect(gets, isNotEmpty);
    final q = gets.last.$3!;
    expect(q['query'], 'dune');
    expect(q['favorite'], 'true');
    expect(q['venue_kind'], 'cinema');
  });

  testWidgets('navigation exposes the watchlog entry', (tester) async {
    tester.view.physicalSize = const Size(1200, 800);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.resetPhysicalSize);
    addTearDown(tester.view.resetDevicePixelRatio);
    final container = ProviderContainer(
      overrides: [
        i18nProvider.overrideWithValue(I18n('zh')),
        sourceCapsProvider.overrideWithValue(const SourceCapabilities()),
      ],
    );
    addTearDown(container.dispose);
    await tester.pumpWidget(
      UncontrolledProviderScope(
        container: container,
        child: MaterialApp(
          theme: meowTheme(MeowTheme.darkWarm),
          home: const Scaffold(body: _NavProbe()),
        ),
      ),
    );
    await tester.pumpAndSettle();
    expect(find.text('观影记录'), findsOneWidget);
  });
}

class _NavProbe extends ConsumerWidget {
  const _NavProbe();

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    return SideNav(items: navItems(ref), location: '/home');
  }
}
