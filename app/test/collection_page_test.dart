import 'dart:typed_data';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:meowflix_ui/core/api/api_client.dart';
import 'package:meowflix_ui/core/i18n/i18n.dart';
import 'package:meowflix_ui/core/image/image_cache.dart' as app;
import 'package:meowflix_ui/core/models/media.dart';
import 'package:meowflix_ui/core/providers.dart';
import 'package:meowflix_ui/core/source/media_source.dart';
import 'package:meowflix_ui/core/theme/tokens.dart';
import 'package:meowflix_ui/features/collections/collection_page.dart';

class _CollectionSource extends EmptyMediaSource {
  @override
  Future<MediaCollection?> collection(String id) async {
    return const MediaCollection(
      collection: MediaItem(
        id: '9',
        title: '速度与激情',
        type: 'collection',
        year: 2001,
      ),
      items: [
        MediaItem(id: '1', title: '速度与激情', type: 'movie', year: 2001),
        MediaItem(id: '2', title: '速度与激情2', type: 'movie', year: 2003),
      ],
    );
  }
}

/// A hand-built box set: the page must offer the editing controls.
class _EditableSource extends EmptyMediaSource {
  final calls = <String>[];

  @override
  SourceCapabilities get caps =>
      const SourceCapabilities(collections: true, collectionEdit: true);

  @override
  Future<MediaCollection?> collection(String id) async {
    return const MediaCollection(
      editable: true,
      collection: MediaItem(id: '1099511627777', title: '我的合集', type: 'collection'),
      items: [MediaItem(id: '1', title: '影片一', type: 'movie', year: 2001)],
    );
  }

  @override
  Future<void> renameCollection(String id, String name) async =>
      calls.add('rename $id $name');

  @override
  Future<void> deleteCollection(String id) async => calls.add('delete $id');

  @override
  Future<void> removeFromCollection(String id, String itemId) async =>
      calls.add('remove $id $itemId');
}

/// No bytes: poster cells paint their placeholder instead of dialling out.
class _EmptyCache extends app.ImageCache {
  _EmptyCache() : super(ApiClient(baseUrl: 'http://test/', language: 'zh'));

  @override
  Future<Uint8List?> load(Uri uri) async => null;
}

void main() {
  testWidgets('renders the collection title and its movies', (tester) async {
    await tester.pumpWidget(
      ProviderScope(
        overrides: [
          mediaSourceProvider.overrideWithValue(_CollectionSource()),
          app.imageCacheProvider.overrideWithValue(_EmptyCache()),
          i18nProvider.overrideWithValue(I18n('zh')),
        ],
        child: MaterialApp(
          theme: meowTheme(MeowTheme.darkWarm),
          home: const Scaffold(body: CollectionPage(id: '9')),
        ),
      ),
    );
    await tester.pumpAndSettle();

    // The header and the first movie share a title, so two occurrences.
    expect(find.text('速度与激情'), findsNWidgets(2));
    expect(find.text('速度与激情2'), findsOneWidget);
    // A franchise collection is rebuilt by the scraper, so it offers no edits.
    expect(find.text('添加影片'), findsNothing);
  });

  testWidgets('offers rename and delete only for hand-built collections',
      (tester) async {
    final source = _EditableSource();
    await tester.pumpWidget(
      ProviderScope(
        overrides: [
          mediaSourceProvider.overrideWithValue(source),
          app.imageCacheProvider.overrideWithValue(_EmptyCache()),
          i18nProvider.overrideWithValue(I18n('zh')),
        ],
        child: MaterialApp(
          theme: meowTheme(MeowTheme.darkWarm),
          home: const Scaffold(body: CollectionPage(id: '1099511627777')),
        ),
      ),
    );
    await tester.pumpAndSettle();

    expect(find.text('添加影片'), findsOneWidget);
    expect(find.byTooltip('重命名'), findsOneWidget);
    expect(find.byTooltip('删除合集'), findsOneWidget);
    expect(find.byTooltip('从合集移除'), findsOneWidget);

    await tester.tap(find.byTooltip('重命名'));
    await tester.pumpAndSettle();
    await tester.enterText(find.byType(EditableText), '新合集名');
    await tester.pumpAndSettle();
    await tester.tap(find.text('保存'));
    await tester.pumpAndSettle();

    expect(source.calls, ['rename 1099511627777 新合集名']);
  });
}
