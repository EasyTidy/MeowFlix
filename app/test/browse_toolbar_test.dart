import 'dart:typed_data';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart' hide Page;
import 'package:meowflix_ui/core/api/api_client.dart';
import 'package:meowflix_ui/core/i18n/i18n.dart';
import 'package:meowflix_ui/core/image/image_cache.dart' as app;
import 'package:meowflix_ui/core/models/api_error.dart';
import 'package:meowflix_ui/core/models/media.dart';
import 'package:meowflix_ui/core/providers.dart';
import 'package:meowflix_ui/core/source/media_source.dart';
import 'package:meowflix_ui/core/theme/tokens.dart';
import 'package:meowflix_ui/features/browse/browse_page.dart';

class _NullCache extends app.ImageCache {
  _NullCache() : super(ApiClient(baseUrl: 'http://test/', language: 'zh'));

  @override
  Future<Uint8List?> load(Uri uri) async => null;
}

class _NotFoundClient extends ApiClient {
  _NotFoundClient() : super(baseUrl: 'http://test/', language: 'zh');

  @override
  Future<T> get<T>(String path, {Map<String, dynamic>? query}) async {
    throw ApiException(statusCode: 404, code: 'not_found', message: 'none');
  }
}

class _FakeSort extends BrowseSortNotifier {
  @override
  Future<String> build() async => 'title';

  @override
  Future<void> set(String sort) async {}
}

class _FakeSource extends EmptyMediaSource {
  final played = <String>[];

  @override
  Future<Page<MediaItem>> items(ItemQuery query) async => const Page(
        items: [
          MediaItem(id: '1', title: 'First'),
          MediaItem(id: '2', title: 'Second'),
        ],
        total: 2,
        offset: 0,
      );

  @override
  Future<void> play(
    String id, {
    bool fromStart = false,
    bool fromHere = false,
    String? playlistId,
    String? path,
    int audio = 0,
  }) async {
    played.add(id);
  }
}

Future<(ProviderContainer, _FakeSource)> _pump(
  WidgetTester tester, {
  SourceMode mode = SourceMode.local,
  String kind = 'movies',
  ApiClient? apiClient,
  double width = 1400,
}) async {
  tester.view.physicalSize = Size(width, 900);
  tester.view.devicePixelRatio = 1;
  addTearDown(tester.view.resetPhysicalSize);
  addTearDown(tester.view.resetDevicePixelRatio);
  final source = _FakeSource();
  final container = ProviderContainer(
    overrides: [
      i18nProvider.overrideWithValue(I18n('zh')),
      if (apiClient != null) apiClientProvider.overrideWithValue(apiClient),
      mediaSourceProvider.overrideWithValue(source),
      app.imageCacheProvider.overrideWithValue(_NullCache()),
      browseSortProvider.overrideWith(() => _FakeSort()),
      localGenresProvider.overrideWith((ref) async => ['动作']),
      sourceGenresProvider.overrideWith((ref) async => ['动作']),
      localCertificationsProvider.overrideWith((ref, kind) async => ['PG-13']),
      browseTotalProvider.overrideWith((ref, kind) async => 2),
    ],
  );
  addTearDown(container.dispose);
  container.read(sourceModeProvider.notifier).set(mode);
  await tester.pumpWidget(
    UncontrolledProviderScope(
      container: container,
      child: MaterialApp(
        theme: meowTheme(MeowTheme.darkWarm),
        home: Scaffold(
          body: BrowsePage(
            titleKey: kind == 'tv' ? 'page.tv' : 'page.movies',
            kind: kind,
          ),
        ),
      ),
    ),
  );
  await tester.pumpAndSettle();
  return (container, source);
}

void main() {
  testWidgets('the sort menu offers runtime and last played', (tester) async {
    await _pump(tester);
    await tester.tap(find.text('标题'));
    await tester.pumpAndSettle();
    expect(find.text('播放时长'), findsOneWidget);
    expect(find.text('播放日期'), findsOneWidget);
  });

  testWidgets('the filter dialog offers play status and certification',
      (tester) async {
    await _pump(tester);
    await tester.tap(find.text('筛选'));
    await tester.pumpAndSettle();
    expect(find.text('播放状态'), findsOneWidget);
    expect(find.text('分级'), findsOneWidget);
    expect(find.text('未看'), findsNothing); // closed select shows only "任何"
    expect(find.text('任何'), findsOneWidget);
  });

  testWidgets('media-server mode hides only the local-only sort and filter',
      (tester) async {
    await _pump(tester, mode: SourceMode.lib);
    await tester.tap(find.text('标题'));
    await tester.pumpAndSettle();
    expect(find.text('播放时长'), findsNothing);
    expect(find.text('播放日期'), findsNothing);
    // Close the sort menu by tapping the page background.
    await tester.tapAt(const Offset(10, 10));
    await tester.pumpAndSettle();
    await tester.tap(find.text('筛选'));
    await tester.pumpAndSettle();
    expect(find.text('播放状态'), findsOneWidget);
    expect(find.text('分级'), findsNothing);
  });

  testWidgets('TV pages do not offer the runtime sort', (tester) async {
    await _pump(tester, kind: 'tv');
    await tester.tap(find.text('标题'));
    await tester.pumpAndSettle();
    expect(find.text('播放时长'), findsNothing);
  });

  testWidgets('an empty local shuffle shows a friendly message',
      (tester) async {
    await _pump(tester, apiClient: _NotFoundClient());
    await tester.tap(find.byIcon(Icons.shuffle));
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 300));
    expect(find.text('当前筛选没有可播放的条目'), findsOneWidget);
  });

  testWidgets('shuffle plays one of the loaded items', (tester) async {
    final (_, source) = await _pump(tester, mode: SourceMode.lib);
    await tester.tap(find.byIcon(Icons.shuffle));
    await tester.pump(const Duration(milliseconds: 200));
    expect(source.played, hasLength(1));
    expect(source.played.single, anyOf('1', '2'));
  });

  testWidgets('a header as narrow as the side navigation keeps one row',
      (tester) async {
    // 800 logical px of page width stands in for a 1024-wide window with the
    // 224px side navigation: the toolbar used to fall to a second row here.
    await _pump(tester, width: 800);
    final titleY = tester.getCenter(find.text('电影')).dy;
    final shuffleY = tester.getCenter(find.byIcon(Icons.shuffle)).dy;
    expect((titleY - shuffleY).abs(), lessThan(4));
    // ...and the toolbar still hugs the page's right edge (24px padding).
    expect(tester.getTopRight(find.text('2 项')).dx, closeTo(800 - 24, 1));
  });

  testWidgets('TV headers keep the toolbar on the title row too', (tester) async {
    await _pump(tester, kind: 'tv', width: 800);
    final titleY = tester.getCenter(find.text('剧集')).dy;
    final shuffleY = tester.getCenter(find.byIcon(Icons.shuffle)).dy;
    expect((titleY - shuffleY).abs(), lessThan(4));
  });
}
