import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:meowflix_ui/core/i18n/i18n.dart';
import 'package:meowflix_ui/core/models/scrape.dart';
import 'package:meowflix_ui/core/models/media.dart';
import 'package:meowflix_ui/core/providers.dart';
import 'package:meowflix_ui/core/theme/tokens.dart';
import 'package:meowflix_ui/core/widgets/lumen.dart';
import 'package:meowflix_ui/features/settings/scrape_page.dart';

class _FixedScrapeStatus extends ScrapeStatusNotifier {
  _FixedScrapeStatus(this.value);

  final ScrapeStatus value;

  @override
  ScrapeStatus? build() => value;
}

void main() {
  testWidgets('renders TMDB, library folders and scan state', (tester) async {
    // Tall viewport so the whole settings column is laid out in one pass.
    tester.view.physicalSize = const Size(1200, 2400);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.resetPhysicalSize);
    addTearDown(tester.view.resetDevicePixelRatio);

    await tester.pumpWidget(
      ProviderScope(
        overrides: [
          scrapeSettingsProvider.overrideWith(
            (ref) async => const ScrapeSettings(
              keySet: true,
              tmdbApi: 'https://api.themoviedb.org/3',
              tmdbLanguage: 'zh-CN',
            ),
          ),
          librariesProvider.overrideWith(
            (ref) async => const [
              LibraryFolder(
                id: 1,
                name: 'Movies',
                root: 'Z:\\Movies',
                kind: 'movies',
                enabled: true,
              ),
            ],
          ),
          scrapeItemsProvider('unmatched').overrideWith(
            (ref) async => const [
              UnmatchedItem(id: 5, title: '未识别影片', year: 2020),
            ],
          ),
          scrapeStatusProvider.overrideWith(
            () => _FixedScrapeStatus(
              const ScrapeStatus(
                tmdb: true,
                total: 10,
                done: 4,
                matched: 3,
                failed: 1,
                counts: {'movie': 10, 'series': 2, 'episode': 100},
              ),
            ),
          ),
          scrapeSearchProvider('未识别影片').overrideWith((ref) async => const []),
          detailProvider('5').overrideWith(
            (ref) async => const MediaDetail(
              item: MediaItem(
                id: '5',
                title: 'Movie',
                paths: ['/media/Actual.File.Name.mkv'],
              ),
            ),
          ),
          i18nProvider.overrideWithValue(I18n('zh')),
        ],
        child: MaterialApp(
          theme: meowTheme(MeowTheme.darkWarm),
          home: const Scaffold(body: ScrapeSettingsPage()),
        ),
      ),
    );
    await tester.pumpAndSettle();

    expect(find.text('TMDB 设置'), findsOneWidget);
    expect(find.text('Movies'), findsOneWidget);
    expect(find.textContaining('电影 10'), findsOneWidget);
    expect(find.text('扫描全部'), findsOneWidget);
    expect(find.text('未匹配条目'), findsOneWidget);
    expect(find.text('未识别影片'), findsOneWidget);
    await tester.ensureVisible(find.text('匹配'));
    await tester.tap(find.text('匹配'));
    await tester.pumpAndSettle();
    expect(find.text('/media/Actual.File.Name.mkv'), findsOneWidget);
  });

  testWidgets('match-state filter switches the item list', (tester) async {
    tester.view.physicalSize = const Size(1200, 2400);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.resetPhysicalSize);
    addTearDown(tester.view.resetDevicePixelRatio);

    await tester.pumpWidget(
      ProviderScope(
        overrides: [
          scrapeSettingsProvider.overrideWith(
            (ref) async => const ScrapeSettings(keySet: true),
          ),
          librariesProvider.overrideWith((ref) async => const []),
          scrapeItemsProvider('unmatched').overrideWith(
            (ref) async => const [UnmatchedItem(id: 5, title: '未识别影片')],
          ),
          scrapeItemsProvider('auto').overrideWith(
            (ref) async => const [
              UnmatchedItem(id: 6, title: '自动匹配影片', state: 'auto'),
            ],
          ),
          scrapeStatusProvider.overrideWith(
            () => _FixedScrapeStatus(const ScrapeStatus(tmdb: true)),
          ),
          i18nProvider.overrideWithValue(I18n('zh')),
        ],
        child: MaterialApp(
          theme: meowTheme(MeowTheme.darkWarm),
          home: const Scaffold(body: ScrapeSettingsPage()),
        ),
      ),
    );
    await tester.pumpAndSettle();
    expect(find.text('未识别影片'), findsOneWidget);

    // TMDB language, proxy mode, library kind, then the match-state filter.
    await tester.tap(find.byType(LumenSelect<String>).at(3));
    await tester.pumpAndSettle();
    await tester.tap(find.text('自动匹配'));
    await tester.pumpAndSettle();

    expect(find.text('自动匹配影片'), findsOneWidget);
  });
}
