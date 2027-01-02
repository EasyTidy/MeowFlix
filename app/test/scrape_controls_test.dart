import 'dart:async';
import 'dart:typed_data';
import 'dart:ui' show PointerDeviceKind;

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:go_router/go_router.dart';
import 'package:material_ui/material_ui.dart';

import 'package:meowflix_ui/core/api/api_client.dart';
import 'package:meowflix_ui/core/i18n/i18n.dart';
import 'package:meowflix_ui/core/image/image_cache.dart' as app;
import 'package:meowflix_ui/core/models/media.dart';
import 'package:meowflix_ui/core/models/scrape.dart';
import 'package:meowflix_ui/core/providers.dart';
import 'package:meowflix_ui/core/source/media_source.dart';
import 'package:meowflix_ui/core/theme/tokens.dart';
import 'package:meowflix_ui/core/widgets/lumen.dart';
import 'package:meowflix_ui/core/widgets/media_card.dart';
import 'package:meowflix_ui/features/settings/scrape_match_dialog.dart';
import 'package:meowflix_ui/features/shell/scan_bubble.dart';

class _FixedScrapeStatus extends ScrapeStatusNotifier {
  _FixedScrapeStatus(this.value);

  final ScrapeStatus value;

  @override
  ScrapeStatus? build() => value;
}

class _EmptyCache extends app.ImageCache {
  _EmptyCache() : super(ApiClient(baseUrl: 'http://test/', language: 'zh'));

  @override
  Future<Uint8List?> load(Uri uri) async => null;
}

Future<void> _openPathDialog(
  WidgetTester tester, {
  List<String> paths = const [],
  Future<MediaDetail?> Function()? loadDetail,
}) async {
  await tester.pumpWidget(
    ProviderScope(
      overrides: [
        i18nProvider.overrideWithValue(I18n('en')),
        scrapeSearchProvider('Movie').overrideWith((ref) async => const []),
        detailProvider('5').overrideWith((ref) {
          if (loadDetail == null) {
            throw StateError('Provided paths must not fetch item details');
          }
          return loadDetail();
        }),
      ],
      child: MaterialApp(
        home: Builder(
          builder: (context) => ElevatedButton(
            onPressed: () => showScrapeMatchDialog(
              context,
              title: 'Movie',
              itemId: '5',
              paths: paths,
            ),
            child: const Text('open match'),
          ),
        ),
      ),
    ),
  );
  await tester.tap(find.text('open match'));
  await tester.pumpAndSettle();
}

void main() {
  testWidgets('match dialog shows selectable complete paths without a fetch', (
    tester,
  ) async {
    final paths = [
      'Z:\\Movies\\${List.filled(15, 'long folder name').join('\\')}\\Movie.2022.2160p.mkv',
      '/media/movies/Movie.2022.directors-cut.mp4',
    ];
    await _openPathDialog(tester, paths: paths);

    final text = tester.widget<SelectableText>(find.byType(SelectableText));
    expect(find.text('File paths'), findsOneWidget);
    expect(text.data, paths.join('\n'));
    expect(text.maxLines, isNull);
    await tester.drag(
      find.byType(SingleChildScrollView).first,
      const Offset(0, -200),
    );
    await tester.pumpAndSettle();
    expect(tester.takeException(), isNull);
  });

  testWidgets('match dialog loads paths asynchronously from item details', (
    tester,
  ) async {
    final pending = Completer<MediaDetail?>();
    await _openPathDialog(tester, loadDetail: () => pending.future);
    expect(find.text('Loading file paths\u2026'), findsOneWidget);
    expect(find.byType(LumenTextField), findsNWidgets(2));

    const path = r'Z:\Movies\Actual.Movie.2022.1080p.mkv';
    pending.complete(
      const MediaDetail(
        item: MediaItem(id: '5', title: 'Movie', paths: [path]),
      ),
    );
    await tester.pumpAndSettle();
    expect(find.text(path), findsOneWidget);
    expect(find.text('Loading file paths\u2026'), findsNothing);
  });

  testWidgets('match dialog handles missing file paths', (tester) async {
    await _openPathDialog(tester, loadDetail: () async => null);
    expect(find.text('No file paths available'), findsOneWidget);
    expect(tester.takeException(), isNull);
  });

  testWidgets('failed path lookup does not block matching by id', (
    tester,
  ) async {
    await _openPathDialog(
      tester,
      loadDetail: () async => throw StateError('offline'),
    );
    expect(find.text('Could not load file paths'), findsOneWidget);
    await tester.enterText(find.byType(LumenTextField).at(1), '12345');
    await tester.tap(find.text('Match by ID'));
    await tester.pumpAndSettle();
    expect(find.byType(AlertDialog), findsNothing);
    expect(tester.takeException(), isNull);
  });

  testWidgets('manual match dialog accepts a typed TMDB id', (tester) async {
    int? picked;
    await tester.pumpWidget(
      ProviderScope(
        overrides: [
          i18nProvider.overrideWithValue(I18n('zh')),
          scrapeSearchProvider('影片').overrideWith((ref) async => const []),
        ],
        child: MaterialApp(
          home: Builder(
            builder: (context) => ElevatedButton(
              onPressed: () async =>
                  picked = await showScrapeMatchDialog(context, title: '影片'),
              child: const Text('open match'),
            ),
          ),
        ),
      ),
    );

    await tester.tap(find.text('open match'));
    await tester.pumpAndSettle();

    await tester.enterText(find.byType(LumenTextField).at(1), '12345');
    await tester.tap(find.text('按编号识别'));
    await tester.pumpAndSettle();

    expect(picked, 12345);
  });

  testWidgets('manual match dialog rejects a non-numeric id', (tester) async {
    await tester.pumpWidget(
      ProviderScope(
        overrides: [
          i18nProvider.overrideWithValue(I18n('zh')),
          scrapeSearchProvider('影片').overrideWith((ref) async => const []),
        ],
        child: MaterialApp(
          home: Builder(
            builder: (context) => ElevatedButton(
              onPressed: () => showScrapeMatchDialog(context, title: '影片'),
              child: const Text('open match'),
            ),
          ),
        ),
      ),
    );

    await tester.tap(find.text('open match'));
    await tester.pumpAndSettle();
    await tester.enterText(find.byType(LumenTextField).at(1), 'abc');
    await tester.tap(find.text('按编号识别'));
    await tester.pumpAndSettle();

    expect(find.text('请输入有效的 TMDB 编号'), findsOneWidget);
  });

  testWidgets('local cards expose identify and refresh metadata', (
    tester,
  ) async {
    final router = GoRouter(
      routes: [
        GoRoute(
          path: '/',
          builder: (_, _) => const Scaffold(
            body: Center(
              child: MediaCard(
                item: MediaItem(id: '5', title: '本地影片'),
              ),
            ),
          ),
        ),
      ],
    );
    await tester.pumpWidget(
      ProviderScope(
        overrides: [
          i18nProvider.overrideWithValue(I18n('zh')),
          app.imageCacheProvider.overrideWithValue(_EmptyCache()),
          mediaSourceProvider.overrideWithValue(const EmptyMediaSource()),
          scrapeSearchProvider('本地影片').overrideWith((ref) async => const []),
          detailProvider('5').overrideWith(
            (ref) async => const MediaDetail(
              item: MediaItem(
                id: '5',
                title: 'Movie',
                paths: [r'Z:\Movies\Real.File.Name.mkv'],
              ),
            ),
          ),
        ],
        child: MaterialApp.router(
          theme: meowTheme(MeowTheme.darkWarm),
          routerConfig: router,
        ),
      ),
    );
    await tester.pumpAndSettle();
    final mouse = await tester.createGesture(kind: PointerDeviceKind.mouse);
    await mouse.addPointer(location: tester.getCenter(find.byType(MediaCard)));
    await tester.pumpAndSettle();
    await tester.tap(find.byIcon(Icons.more_horiz));
    await tester.pumpAndSettle();

    expect(find.text('识别…'), findsOneWidget);
    expect(find.text('刷新元数据'), findsOneWidget);
    await tester.tap(find.text('识别…'));
    await tester.pumpAndSettle();
    expect(find.text(r'Z:\Movies\Real.File.Name.mkv'), findsOneWidget);
  });

  testWidgets('scan bubble follows identify progress and opens scraper', (
    tester,
  ) async {
    final router = GoRouter(
      routes: [
        GoRoute(
          path: '/',
          builder: (_, _) => const Scaffold(
            body: Stack(
              children: [
                Center(child: Text('home page')),
                Positioned(right: 16, bottom: 16, child: ScanBubble()),
              ],
            ),
          ),
        ),
        GoRoute(
          path: '/settings/scrape',
          builder: (_, _) =>
              const Scaffold(body: Center(child: Text('scraper page'))),
        ),
      ],
    );
    await tester.pumpWidget(
      ProviderScope(
        overrides: [
          i18nProvider.overrideWithValue(I18n('zh')),
          scrapeStatusProvider.overrideWith(
            () => _FixedScrapeStatus(
              const ScrapeStatus(
                identifyRunning: true,
                identifyDone: 3,
                identifyTotal: 10,
                identifyCurrent: '星际穿越',
              ),
            ),
          ),
        ],
        child: MaterialApp.router(routerConfig: router),
      ),
    );
    // The bubble runs looping motion, so pump fixed frames instead of
    // pumpAndSettle.
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 100));

    expect(find.text('正在识别'), findsOneWidget);
    expect(find.textContaining('3/10'), findsOneWidget);
    await tester.tap(find.text('正在识别'));
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 400));

    expect(find.text('scraper page'), findsOneWidget);
  });
}
