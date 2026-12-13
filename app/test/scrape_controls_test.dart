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

void main() {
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

  testWidgets('local cards expose identify and refresh metadata', (tester) async {
    final router = GoRouter(
      routes: [
        GoRoute(
          path: '/',
          builder: (_, _) => const Scaffold(
            body: Center(
              child: MediaCard(item: MediaItem(id: '5', title: '本地影片')),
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
  });

  testWidgets('scan bubble follows identify progress and opens scraper',
      (tester) async {
    final router = GoRouter(
      routes: [
        GoRoute(
          path: '/',
          builder: (_, _) => const Scaffold(
            body: Stack(
              children: [
                Center(child: Text('home page')),
                Positioned(
                  right: 16,
                  bottom: 16,
                  child: ScanBubble(),
                ),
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
            () => _FixedScrapeStatus(const ScrapeStatus(
              identifyRunning: true,
              identifyDone: 3,
              identifyTotal: 10,
              identifyCurrent: '星际穿越',
            )),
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
