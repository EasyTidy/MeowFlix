import 'dart:typed_data';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:go_router/go_router.dart';
import 'package:material_ui/material_ui.dart' hide Page;
import 'package:meowflix_ui/core/api/api_client.dart';
import 'package:meowflix_ui/core/i18n/i18n.dart';
import 'package:meowflix_ui/core/image/image_cache.dart' as app;
import 'package:meowflix_ui/core/models/emby_server.dart';
import 'package:meowflix_ui/core/models/media.dart';
import 'package:meowflix_ui/core/providers.dart';
import 'package:meowflix_ui/core/source/media_source.dart';
import 'package:meowflix_ui/core/theme/tokens.dart';
import 'package:meowflix_ui/features/search/search_page.dart';

class _SearchSource extends EmptyMediaSource {
  _SearchSource(this.label);

  final String label;
  final List<String> queries = [];
  final List<bool> byPerson = [];
  final List<Set<String>> kinds = [];

  @override
  Future<List<MediaItem>> search(
    String query, {
    bool byPerson = false,
    Set<String> kinds = allMediaKinds,
  }) async {
    queries.add(query);
    this.byPerson.add(byPerson);
    this.kinds.add(kinds);
    return const [
      MediaItem(id: '1', title: '星际穿越', type: 'movie', year: 2014),
    ];
  }

  @override
  Uri imageUrl(ImageRef ref, {int? width}) =>
      Uri.parse('http://test/${ref.path}');
}

/// No bytes: the poster cell paints its placeholder instead of dialling out.
class _EmptyCache extends app.ImageCache {
  _EmptyCache() : super(ApiClient(baseUrl: 'http://test/', language: 'zh'));

  @override
  Future<Uint8List?> load(Uri uri) async => null;
}

/// The real route minus the shell, so toggling a chip can rewrite the address
/// the way it does in the app.
GoRouter _router() => GoRouter(
      initialLocation: '/search',
      routes: [
        GoRoute(
          path: '/search',
          builder: (_, state) {
            final params = state.uri.queryParameters;
            return Scaffold(
              body: SearchPage(
                query: params['q'],
                byPerson: params['by'] == 'person',
                kinds: params['kind'],
                useServer: switch (params['src']) {
                  'server' => true,
                  'local' => false,
                  _ => null,
                },
              ),
            );
          },
        ),
      ],
    );

class _Harness {
  _Harness(this.local, this.server, this.router);

  final _SearchSource local;
  final _SearchSource server;
  final GoRouter router;
}

Future<_Harness> _pump(
  WidgetTester tester, {
  String location = '/search?q=星际',
}) async {
  tester.view.physicalSize = const Size(1200, 900);
  tester.view.devicePixelRatio = 1;
  addTearDown(tester.view.resetPhysicalSize);
  addTearDown(tester.view.resetDevicePixelRatio);

  final local = _SearchSource('local');
  final server = _SearchSource('server');
  final router = _router();
  addTearDown(router.dispose);
  router.go(location);

  await tester.pumpWidget(
    ProviderScope(
      overrides: [
        searchSourceProvider.overrideWith(
          (ref, useServer) => useServer ? server : local,
        ),
        embyServersProvider.overrideWith((ref) async => const EmbyServers()),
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
  return _Harness(local, server, router);
}

String _location(GoRouter router) =>
    router.routerDelegate.currentConfiguration.uri.toString();

void main() {
  testWidgets('shows a prompt before a query and renders matches',
      (tester) async {
    final h = await _pump(tester);
    expect(find.byType(TextField), findsOneWidget);
    expect(find.text('星际穿越'), findsOneWidget);
    expect(h.local.queries, ['星际']);

    // The field starts with the query from the address.
    final field = tester.widget<TextField>(find.byType(TextField));
    expect(field.controller!.text, '星际');
  });

  testWidgets('an empty query asks for input and makes no request',
      (tester) async {
    final h = await _pump(tester, location: '/search');
    expect(find.text('输入关键词开始搜索'), findsOneWidget);
    expect(h.local.queries, isEmpty);
  });

  testWidgets('starts on movies and series, leaving episodes out',
      (tester) async {
    final h = await _pump(tester);

    expect(h.local.kinds.single, {'movie', 'series'});
    expect(h.local.byPerson.single, isFalse);
  });

  testWidgets('ticking episodes widens the request and the address',
      (tester) async {
    final h = await _pump(tester);

    await tester.tap(find.text('集'));
    await tester.pumpAndSettle();

    expect(h.local.kinds.last, {'movie', 'series', 'episode'});
    expect(_location(h.router), contains('kind=episode%2Cmovie%2Cseries'));
  });

  testWidgets('unticking every type stops the search and says why',
      (tester) async {
    final h = await _pump(tester);

    // One type left: still a valid search, now limited to series.
    await tester.tap(find.text('影视'));
    await tester.pumpAndSettle();
    expect(h.local.kinds.last, {'series'});
    final afterFirst = h.local.queries.length;

    await tester.tap(find.text('剧'));
    await tester.pumpAndSettle();

    expect(find.text('至少选择一个类型'), findsOneWidget);
    // Nothing left to ask for, so no further request goes out.
    expect(h.local.queries.length, afterFirst);
  });

  testWidgets('the actor chip switches to name matching', (tester) async {
    final h = await _pump(tester);

    await tester.tap(find.text('演员'));
    await tester.pumpAndSettle();

    expect(h.local.byPerson.last, isTrue);
    expect(find.text('演职员：星际'), findsOneWidget);
    expect(_location(h.router), contains('by=person'));
  });

  testWidgets('the server chip searches the media server instead of the index',
      (tester) async {
    final h = await _pump(tester);
    expect(h.server.queries, isEmpty);

    await tester.tap(find.text('媒体服务器'));
    await tester.pumpAndSettle();

    expect(h.server.queries, ['星际']);
    expect(h.server.kinds.single, {'movie', 'series'});
    expect(_location(h.router), contains('src=server'));
  });
}
