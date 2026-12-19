import 'dart:typed_data';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart' hide Page;
import 'package:meowflix_ui/core/api/api_client.dart';
import 'package:meowflix_ui/core/i18n/i18n.dart';
import 'package:meowflix_ui/core/image/image_cache.dart' as app;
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

class _FakeSort extends BrowseSortNotifier {
  @override
  Future<String> build() async => 'title';

  @override
  Future<void> set(String sort) async {}
}

/// Mutable library source: scan/identify results replace its rows in place.
class _MutableSource extends EmptyMediaSource {
  String title = 'Before scan';
  String detailTitle = 'Old detail';
  int itemCalls = 0;
  int detailCalls = 0;

  @override
  Future<Page<MediaItem>> items(ItemQuery query) async {
    itemCalls++;
    return Page(
      items: [MediaItem(id: '1', title: title)],
      total: 1,
      offset: 0,
    );
  }

  @override
  Future<MediaDetail?> detail(String id) async {
    detailCalls++;
    return MediaDetail(item: MediaItem(id: id, title: detailTitle));
  }
}

Widget _browseApp(ProviderContainer container, Widget home) {
  return UncontrolledProviderScope(
    container: container,
    child: MaterialApp(
      theme: meowTheme(MeowTheme.darkWarm),
      home: home,
    ),
  );
}

void main() {
  testWidgets(
    'a browse grid refreshes on remount after the library changed while '
    'the page was unmounted',
    (tester) async {
      tester.view.physicalSize = const Size(1400, 900);
      tester.view.devicePixelRatio = 1;
      addTearDown(tester.view.resetPhysicalSize);
      addTearDown(tester.view.resetDevicePixelRatio);

      final source = _MutableSource();
      final container = ProviderContainer(
        overrides: [
          i18nProvider.overrideWithValue(I18n('zh')),
          mediaSourceProvider.overrideWithValue(source),
          app.imageCacheProvider.overrideWithValue(_NullCache()),
          browseSortProvider.overrideWith(() => _FakeSort()),
          localGenresProvider.overrideWith((ref) async => const <String>[]),
          sourceGenresProvider.overrideWith((ref) async => const <String>[]),
          localCertificationsProvider.overrideWith(
            (ref, kind) async => const <String>[],
          ),
          browseTotalProvider.overrideWith((ref, kind) async => 1),
        ],
      );
      addTearDown(container.dispose);

      final page = Scaffold(
        body: BrowsePage(titleKey: 'page.movies', kind: 'movies'),
      );
      await tester.pumpWidget(_browseApp(container, page));
      await tester.pumpAndSettle();
      expect(find.text('Before scan'), findsOneWidget);
      expect(source.itemCalls, 1);

      // Navigate away (e.g. to the scrape settings page).
      await tester.pumpWidget(_browseApp(container, const Scaffold()));
      await tester.pumpAndSettle();

      // The scan finishes while the grid page is not mounted.
      source.title = 'After scan';
      container.read(libraryRevisionProvider.notifier).set(1);

      await tester.pumpWidget(_browseApp(container, page));
      await tester.pumpAndSettle();
      expect(find.text('After scan'), findsOneWidget);
      expect(find.text('Before scan'), findsNothing);
      expect(source.itemCalls, 2);

      // A later change while the page is mounted still refreshes in place.
      source.title = 'While mounted';
      container.read(libraryRevisionProvider.notifier).set(2);
      await tester.pumpAndSettle();
      expect(find.text('While mounted'), findsOneWidget);
      expect(source.itemCalls, 3);
    },
  );

  test('a detail page fetches fresh data after being unmounted', () async {
    final source = _MutableSource();
    final container = ProviderContainer(
      overrides: [mediaSourceProvider.overrideWithValue(source)],
    );
    addTearDown(container.dispose);

    final first = container.listen(detailProvider('1'), (_, _) {});
    await pumpEventQueue();
    var detail = await container.read(detailProvider('1').future);
    expect(detail?.item.title, 'Old detail');
    expect(source.detailCalls, 1);

    // Leave the detail page, scan the library, then reopen it.
    first.close();
    await pumpEventQueue();
    source.detailTitle = 'New detail';
    container.read(libraryRevisionProvider.notifier).set(1);

    final second = container.listen(detailProvider('1'), (_, _) {});
    addTearDown(second.close);
    detail = await container.read(detailProvider('1').future);
    expect(detail?.item.title, 'New detail');
    expect(source.detailCalls, 2);
  });
}
